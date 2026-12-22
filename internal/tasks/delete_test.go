package tasks

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

// Once a task is being deleted, everything that reads or changes it finds no such task: a write that still got through
// would leave rows and files behind for a task nobody can see any more.
func TestNothingReachesATaskBeingDeleted(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.create(t, protocol.PermissionAsk, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	at := e.turnEnds(t, id)[0]
	before := e.events(t, id)
	tk, err := e.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	tk.deleting.Store(true)

	msgN++
	send := protocol.SendMessageRequest{Text: "再来", ClientMsgID: fmt.Sprint("m", msgN)}
	allow := protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}
	for name, call := range map[string]func() error{
		"task":                func() error { _, err := e.m.Task(ctx, id); return err },
		"events":              func() error { _, err := e.m.Events(ctx, id, 0, 0); return err },
		"send":                func() error { _, err := e.m.Send(ctx, id, send); return err },
		"edit queued":         func() error { return e.m.EditQueued(ctx, id, "q_x", "x") },
		"withdraw queued":     func() error { return e.m.WithdrawQueued(ctx, id, "q_x") },
		"steer queued":        func() error { return e.m.SteerQueued(ctx, id, "q_x") },
		"resume queue":        func() error { return e.m.ResumeQueue(ctx, id) },
		"respond":             func() error { _, err := e.m.Respond(ctx, id, "r_x", allow); return err },
		"interrupt":           func() error { return e.m.Interrupt(ctx, id) },
		"relay failed":        func() error { return e.m.RelayFailed(ctx, id, "x") },
		"stop step":           func() error { return e.m.StopStep(ctx, id, "toolu_x") },
		"background step":     func() error { return e.m.BackgroundStep(ctx, id, "toolu_x") },
		"step output":         func() error { _, err := e.m.StepOutput(ctx, id, "toolu_x"); return err },
		"ask side":            func() error { _, err := e.m.AskSide(ctx, id, "问一下"); return err },
		"side questions":      func() error { _, err := e.m.SideQuestions(ctx, id); return err },
		"context":             func() error { _, err := e.m.Context(ctx, id); return err },
		"set permission mode": func() error { _, err := e.m.SetPermissionMode(ctx, id, protocol.PermissionAuto); return err },
		"set plan mode":       func() error { _, err := e.m.SetPlanMode(ctx, id, true); return err },
		"set model":           func() error { _, err := e.m.SetModel(ctx, id, "opus"); return err },
		"set effort":          func() error { _, err := e.m.SetEffort(ctx, id, protocol.EffortHigh); return err },
		"set title":           func() error { _, err := e.m.SetTitle(ctx, id, "新名字"); return err },
		"set pinned":          func() error { _, err := e.m.SetPinned(ctx, id, true); return err },
		"archive":             func() error { _, err := e.m.SetArchived(ctx, id, true, false); return err },
		"unarchive":           func() error { _, err := e.m.SetArchived(ctx, id, false, false); return err },
		"archive with worktree": func() error {
			_, err := e.m.ArchiveWithWorktree(ctx, id)
			return err
		},
		"worktree status": func() error { _, err := e.m.WorktreeStatus(ctx, id); return err },
		"retry init":      func() error { return e.m.RetryInitScript(ctx, id) },
		"fork options":    func() error { _, err := e.m.ForkOptions(ctx, Creator{}, id); return err },
		"fork": func() error {
			_, err := e.m.Fork(ctx, Creator{}, id, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: "f_deleting"})
			return err
		},
		"upload": func() error {
			_, err := e.m.UploadTaskAttachment(ctx, id, Creator{}, "a.txt", "text/plain", strings.NewReader("x"))
			return err
		},
		"list files":   func() error { _, err := e.m.ListFiles(ctx, id, ""); return err },
		"read file":    func() error { _, err := e.m.ReadFile(ctx, id, "a.txt"); return err },
		"terminal dir": func() error { _, err := e.m.TerminalDir(ctx, id); return err },
	} {
		if err := call(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s = %v, want %v", name, err, ErrNotFound)
		}
	}
	if ids, err := e.m.ArchiveWorkdir(ctx, e.workdir); err != nil || len(ids) != 0 {
		t.Errorf("archiving its project took %v %v", ids, err)
	}

	after, err := e.st.Events(ctx, id, 0, 0)
	if err != nil || len(after) != len(before) {
		t.Errorf("%d events now, %d before (%v)", len(after), len(before), err)
	}
	if q, err := e.st.Queue(ctx, id); err != nil || len(q) != 0 {
		t.Errorf("queued %v %v", q, err)
	}
	if qs, err := e.st.SideQuestions(ctx, id); err != nil || len(qs) != 0 {
		t.Errorf("side questions %v %v", qs, err)
	}
	if row, err := e.st.Task(ctx, id); err != nil || row.Title != "hi" || row.PinnedAt != "" || row.Archived {
		t.Errorf("stored task changed: %+v %v", row, err)
	}
	if all, err := e.st.Tasks(ctx); err != nil || len(all) != 1 {
		t.Errorf("%d tasks stored, want 1 (%v)", len(all), err)
	}
	if _, err := os.Stat(filepath.Join(e.opt.DataDir, "attachments", id)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its attachment folder: %v", err)
	}
}

// heard empties what a subscriber got so far.
func heard(ch <-chan Notice) []Notice {
	var out []Notice
	for {
		select {
		case n := <-ch:
			out = append(out, n)
		default:
			return out
		}
	}
}

func (e *env) delete(t *testing.T, id string, opt DeleteOptions) protocol.DeleteTaskResponse {
	t.Helper()
	resp, err := e.m.Delete(context.Background(), id, opt)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := e.m.Task(context.Background(), id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("task after its deletion: %v", err)
	}
	if _, err := e.st.Task(context.Background(), id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stored task after its deletion: %v", err)
	}
	return resp
}

func (e *env) restart(t *testing.T) {
	t.Helper()
	e.m.Close()
	e.m = e.newManager(t)
}

func (e *env) keptDirs(t *testing.T) []string {
	t.Helper()
	list, err := e.st.KeptDirs(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, d := range list {
		dirs = append(dirs, d.Path)
	}
	return dirs
}

func exists(t *testing.T, p string) bool {
	t.Helper()
	_, err := os.Lstat(p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

func TestDeleteTask(t *testing.T) {
	e, _ := toolsEnv(t, "")
	ctx := context.Background()
	doomed, other := e.create(t, protocol.PermissionAsk, "要删的"), e.create(t, protocol.PermissionAsk, "留着的")
	for _, id := range []string{doomed.ID, other.ID} {
		e.wait(t, id, protocol.TaskIdle)
		if _, err := e.m.UploadTaskAttachment(ctx, id, Creator{}, "a.txt", "text/plain", strings.NewReader("附件")); err != nil {
			t.Fatal(err)
		}
	}
	own := func(id string) []string {
		return []string{filepath.Join(e.opt.DataDir, "attachments", id), filepath.Join(e.opt.DataDir, "agent-tools", id+".json")}
	}
	token := tokenOf(t, e, doomed.ID)
	writeFile(t, filepath.Join(e.workdir, "code.go"), "package main\n")
	ch, stop := e.m.Subscribe(64)
	defer stop()

	// The worktree options mean nothing for a task that is not in one.
	if resp := e.delete(t, doomed.ID, DeleteOptions{Worktree: true, KeepDirty: true}); resp != (protocol.DeleteTaskResponse{}) {
		t.Fatalf("answer %+v", resp)
	}
	for _, p := range own(doomed.ID) {
		if exists(t, p) {
			t.Errorf("%s is still there", p)
		}
	}
	for _, p := range append(own(other.ID), filepath.Join(e.workdir, "code.go")) {
		if !exists(t, p) {
			t.Errorf("%s went too", p)
		}
	}
	if _, err := e.m.PublishImage(ctx, token, "a.png"); !errors.Is(err, ErrAgentToken) || e.m.taskByToken(token) != nil {
		t.Errorf("its agent's token is still known: %v", err)
	}
	got := heard(ch)
	if last := got[len(got)-1]; last.Removed == nil || last.Removed.ID != doomed.ID || last.Removed.Title != "要删的" {
		t.Errorf("clients heard %+v last", last)
	}
	if _, err := e.m.Delete(ctx, doomed.ID, DeleteOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleting it again: %v", err)
	}
	if kept := e.keptDirs(t); len(kept) != 0 {
		t.Errorf("keeps the project folder in mind: %v", kept)
	}
	e.restart(t)
	if list, err := e.m.Tasks(ctx); err != nil || len(list) != 1 || list[0].ID != other.ID {
		t.Errorf("after a restart: %+v %v", list, err)
	}
}

func TestDeleteRefusesActiveTasks(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	waiting := e.create(t, protocol.PermissionAsk, "[[bash make deploy]]")
	e.wait(t, waiting.ID, protocol.TaskWaiting)
	running := e.create(t, protocol.PermissionAsk, "[[slow]]")
	e.wait(t, running.ID, protocol.TaskRunning)
	for _, opt := range []DeleteOptions{{}, {StopBackground: true}} {
		if _, err := e.m.Delete(ctx, waiting.ID, opt); !errors.Is(err, ErrDeleteWaiting) {
			t.Errorf("waiting, %+v: %v", opt, err)
		}
		if _, err := e.m.Delete(ctx, running.ID, opt); !errors.Is(err, ErrDeleteRunning) {
			t.Errorf("running, %+v: %v", opt, err)
		}
	}
	// A refused task goes on as if nothing had happened.
	req := find(e.events(t, waiting.ID), protocol.EventPermissionRequest)[0]
	if _, err := e.m.Respond(ctx, waiting.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, waiting.ID, protocol.TaskIdle)
	e.delete(t, waiting.ID, DeleteOptions{})
}

// A turn that is over may have left a command running in the background; deleting the task ends it, so that takes a
// second yes.
func TestDeleteWithBackgroundWork(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	id := e.create(t, protocol.PermissionAll, "hi").ID
	sess := ad.sess
	sess.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "toolu_bg", AgentTaskID: "at_1", Background: true}
	sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	e.wait(t, id, protocol.TaskIdle)

	var ce *ConflictError
	if _, err := e.m.Delete(context.Background(), id, DeleteOptions{}); !errors.As(err, &ce) || ce.Code != protocol.ErrorBackgroundRunning {
		t.Fatalf("delete = %v", err)
	}
	select {
	case <-sess.done:
		t.Fatal("a refused deletion ended the agent")
	default:
	}
	e.wait(t, id, protocol.TaskIdle)
	e.delete(t, id, DeleteOptions{StopBackground: true})
	select {
	case <-sess.done:
	default:
		t.Fatal("the agent outlived its task")
	}
}

// lingeringSession takes its time to end, and its last words come after that; a side question it was asked fails even later.
type lingeringSession struct {
	stubSession
	closing chan struct{}
	finish  chan struct{}
	giveUp  chan struct{}
}

func (s *lingeringSession) SideQuestion(context.Context, string, []agent.SideExchange) (string, error) {
	<-s.giveUp
	return "", agent.ErrClosed
}

func (s *lingeringSession) Close() error {
	s.once.Do(func() {
		close(s.closing)
		<-s.finish
		close(s.done)
		time.AfterFunc(50*time.Millisecond, func() {
			s.events <- protocol.Event{Type: protocol.EventAssistantText, Text: "最后一句"}
			close(s.events)
		})
	})
	<-s.done
	return nil
}

// Between the start of a deletion and its end nothing more is written about the task, whoever is still at it, and a
// client that hangs up does not leave it half deleted.
func TestDeleteWaitsForTheAgent(t *testing.T) {
	bg := context.Background()
	sess := &lingeringSession{stubSession: stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})},
		closing: make(chan struct{}), finish: make(chan struct{}), giveUp: make(chan struct{})}
	e := setup(t, &startAdapter{start: func(context.Context, agent.SessionSpec) (agent.Session, error) { return sess, nil }})
	id := e.create(t, protocol.PermissionAsk, "hi").ID
	// When the agent stops, riftd writes down that this ended with it.
	sess.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "toolu_bg", AgentTaskID: "at_1", Background: true}
	sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	e.wait(t, id, protocol.TaskIdle)
	if _, err := e.m.AskSide(bg, id, "问一下"); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	ch, stop := e.m.Subscribe(64)
	defer stop()

	ctx, hangUp := context.WithCancel(bg)
	terminals := 0
	done := make(chan error, 1)
	go func() {
		_, err := e.m.Delete(ctx, id, DeleteOptions{StopBackground: true, StopTerminals: func() {
			terminals++
			if _, err := e.m.TerminalDir(bg, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("a new terminal could still start: %v", err)
			}
		}})
		done <- err
	}()
	<-sess.closing
	hangUp()
	msgN++
	if _, err := e.m.Send(bg, id, protocol.SendMessageRequest{Text: "等等", ClientMsgID: fmt.Sprint("m", msgN)}); !errors.Is(err, ErrNotFound) {
		t.Errorf("send meanwhile: %v", err)
	}
	if _, err := e.m.Delete(bg, id, DeleteOptions{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a second deletion meanwhile: %v", err)
	}
	select {
	case err := <-done:
		t.Fatalf("done before the agent had stopped: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(sess.finish)
	if err := <-done; err != nil || terminals != 1 {
		t.Fatalf("delete: %v, terminals ended %d times", err, terminals)
	}
	got := heard(ch)
	if last := got[len(got)-1]; last.Removed == nil {
		t.Errorf("clients heard %+v last", last)
	}
	for _, n := range got {
		if n.Event != nil && n.Event.Text == "最后一句" {
			t.Error("the agent's last words still reached clients")
		}
	}
	close(sess.giveUp)
	e.m.Close()
	if evs, err := e.st.Events(bg, id, 0, 0); err != nil || len(evs) != 0 {
		t.Errorf("events left: %+v %v", evs, err)
	}
	if qs, err := e.st.SideQuestions(bg, id); err != nil || len(qs) != 0 {
		t.Errorf("side questions left: %+v %v", qs, err)
	}
	if strings.Contains(logged.String(), id) {
		t.Errorf("riftd complained about a deleted task: %s", logged.String())
	}
}

// When the database refuses, nothing is lost: the task is back for everyone and its files are untouched.
func TestDeleteThatCannotBeStored(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.create(t, protocol.PermissionAsk, "一").ID
	e.wait(t, id, protocol.TaskIdle)
	if _, err := e.m.UploadTaskAttachment(ctx, id, Creator{}, "a.txt", "text/plain", strings.NewReader("附件")); err != nil {
		t.Fatal(err)
	}
	before := len(e.events(t, id))
	db, err := sql.Open("sqlite", filepath.Join(e.opt.DataDir, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER stuck BEFORE DELETE ON tasks BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	ch, stop := e.m.Subscribe(64)
	defer stop()
	if _, err := e.m.Delete(ctx, id, DeleteOptions{}); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("delete = %v", err)
	}
	if got := heard(ch); len(got) != 1 || got[0].Task == nil || got[0].Task.ID != id {
		t.Errorf("clients heard %+v", got)
	}
	if n := len(e.events(t, id)); n != before {
		t.Errorf("%d events of %d left", n, before)
	}
	if ents := entries(t, filepath.Join(e.opt.DataDir, "attachments", id)); len(ents) != 1 {
		t.Errorf("attachments %v", ents)
	}
	if got := e.ask(t, id, "[[history]]"); got != "历史：一" {
		t.Errorf("the task remembers %q", got)
	}
	if _, err := db.Exec(`DROP TRIGGER stuck`); err != nil {
		t.Fatal(err)
	}
	e.delete(t, id, DeleteOptions{})
}
