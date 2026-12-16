package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// turnEnds are the seqs of the task's main-thread turn_done events, oldest first.
func (e *env) turnEnds(t *testing.T, id string) []int64 {
	t.Helper()
	var out []int64
	for _, ev := range find(e.events(t, id), protocol.EventTurnDone) {
		if ev.ParentToolUseID == "" {
			out = append(out, ev.Seq)
		}
	}
	return out
}

func (e *env) fork(t *testing.T, id string, at int64) protocol.Task {
	t.Helper()
	msgN++
	f, err := e.m.Fork(context.Background(), Creator{}, id, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: fmt.Sprint("f", msgN)})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// ask sends text and returns the agent's reply once the turn is over.
func (e *env) ask(t *testing.T, id, text string) string {
	t.Helper()
	e.send(t, id, text)
	e.wait(t, id, protocol.TaskIdle)
	return lastText(e.events(t, id))
}

func (e *env) threeTurns(t *testing.T) protocol.Task {
	t.Helper()
	task := e.create(t, protocol.PermissionAuto, "一")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.ask(t, task.ID, "二")
	e.ask(t, task.ID, "三")
	return task
}

func TestForkCopiesHistoryAndResumesAtTheTurn(t *testing.T) {
	e := setup(t)
	src := e.threeTurns(t)
	if _, err := e.m.SetPlanMode(context.Background(), src.ID, true); err != nil {
		t.Fatal(err)
	}
	ends := e.turnEnds(t, src.ID)
	if len(ends) != 3 {
		t.Fatalf("turn ends %v", ends)
	}
	f := e.fork(t, src.ID, ends[1])
	if f.Status != protocol.TaskIdle || f.Title != "一（分叉）" || f.ForkedFromTaskID != src.ID || f.ForkedFromSeq != ends[1] ||
		f.Workdir != src.Workdir || f.PermissionMode != protocol.PermissionAuto || f.PlanMode || f.AgentSessionID == src.AgentSessionID {
		t.Fatalf("fork = %+v", f)
	}
	srcEvents, forkEvents := e.events(t, src.ID), e.events(t, f.ID)
	if len(forkEvents) == 0 || forkEvents[len(forkEvents)-1].Type != protocol.EventForked || forkEvents[len(forkEvents)-1].Text != "一" {
		t.Fatalf("fork events end with %+v", forkEvents[len(forkEvents)-1])
	}
	for i, ev := range forkEvents[:len(forkEvents)-1] {
		if ev.Seq != srcEvents[i].Seq || ev.Type != srcEvents[i].Type || ev.Text != srcEvents[i].Text || ev.Seq > ends[1] {
			t.Fatalf("event %d = %+v, source %+v", i, ev, srcEvents[i])
		}
	}
	if got, _ := e.m.Task(context.Background(), f.ID); got.LastSeq != ends[1]+1 {
		t.Fatalf("last seq %d", got.LastSeq)
	}

	// A fork of a fork that has not run yet starts from the conversation the turn happened in.
	ff := e.fork(t, f.ID, ends[0])
	if got := e.ask(t, ff.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork of a fork remembers %q", got)
	}
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一 | 二" {
		t.Fatalf("fork remembers %q", got)
	}
	// From the second message on it is an ordinary task resuming its own conversation.
	e.m.Close()
	e.m = e.newManager(t)
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一 | 二 | [[history]]" {
		t.Fatalf("fork after restart remembers %q", got)
	}
	if got := e.ask(t, src.ID, "[[history]]"); got != "历史：一 | 二 | 三" {
		t.Fatalf("source remembers %q", got)
	}
}

func TestForkWhileTheSourceRuns(t *testing.T) {
	e := setup(t)
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	e.send(t, src.ID, "[[slow 3000]]")
	e.wait(t, src.ID, protocol.TaskRunning)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork remembers %q", got)
	}
}

func TestForkRefusals(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	end := e.turnEnds(t, src.ID)[0]
	user := find(e.events(t, src.ID), protocol.EventUserMessage)[0].Seq
	// A turn that ended before forking existed has no message to resume at.
	old, err := e.st.AppendEvent(ctx, protocol.Event{TaskID: src.ID, Type: protocol.EventTurnDone})
	if err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	for _, tc := range []struct {
		name string
		by   Creator
		id   string
		req  protocol.ForkTaskRequest
		ok   func(error) bool
	}{
		{"no client id", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end}, func(err error) bool { return errors.As(err, &ue) }},
		{"unknown task", Creator{}, "t_missing", protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "r1"}, func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"another user's task", Creator{UserID: "u_amy", Name: "Amy"}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "r2"},
			func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"not a turn end", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: user, ClientMsgID: "r3"},
			func(err error) bool { return errors.As(err, &ue) && strings.Contains(ue.Msg, "一轮回答结束") }},
		{"no such seq", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: 999, ClientMsgID: "r4"},
			func(err error) bool { return errors.As(err, &ue) && strings.Contains(ue.Msg, "一轮回答结束") }},
		{"turn before forking existed", Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: old.Seq, ClientMsgID: "r5"},
			func(err error) bool { return errors.As(err, &ue) && strings.Contains(ue.Msg, "早于分叉功能") }},
	} {
		if _, err := e.m.Fork(ctx, tc.by, tc.id, tc.req); !tc.ok(err) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	e.fork(t, src.ID, end)
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: fmt.Sprint("f", msgN)}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("same client id twice = %v", err)
	}
	// A refused fork leaves its client id free for another try.
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "r3"}); err != nil {
		t.Fatalf("retry with a refused id = %v", err)
	}

	agy := &specAdapter{kind: protocol.AgentAntigravity}
	a := setup(t, agy)
	at, err := a.m.Create(ctx, protocol.CreateTaskRequest{Workdir: a.workdir, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "agy-fork"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.m.Fork(ctx, Creator{}, at.ID, protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "agy-f"}); !errors.Is(err, ErrForkUnsupported) {
		t.Fatalf("agy = %v", err)
	}
	remote, err := e.st.CreateTask(ctx, protocol.Task{ID: "t_remote", Workdir: e.workdir, Agent: protocol.AgentClaudeCode, AgentDeviceID: "dev_other",
		Status: protocol.TaskIdle, PermissionMode: protocol.PermissionAsk, Title: "远端"})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.Fork(ctx, Creator{}, remote.ID, protocol.ForkTaskRequest{AtSeq: 1, ClientMsgID: "remote-f"}); !errors.Is(err, ErrForkUnsupported) {
		t.Fatalf("remote agent = %v", err)
	}
}

// A fork whose agent cannot start keeps waiting to start from the fork point.
func TestForkFirstStartFailureKeepsTheForkPoint(t *testing.T) {
	e := setup(t)
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	conv := filepath.Join(os.Getenv("HOME"), ".fakeclaude", src.AgentSessionID)
	saved, err := os.ReadFile(conv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(conv); err != nil {
		t.Fatal(err)
	}
	e.send(t, f.ID, "[[history]]")
	e.wait(t, f.ID, protocol.TaskError)
	if err := os.WriteFile(conv, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("retry remembers %q", got)
	}
}

func TestForkCopiesAttachments(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	staged, err := e.m.UploadStaging(ctx, Creator{}, "note.txt", "text/plain", strings.NewReader("附件内容"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "看附件", ClientMsgID: "att-src", AttachmentIDs: []string{staged.ID}})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, src.ID, protocol.TaskIdle)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	msg := find(e.events(t, f.ID), protocol.EventUserMessage)[0]
	if len(msg.Attachments) != 1 || msg.Attachments[0].ID == staged.ID {
		t.Fatalf("fork message attachments %+v", msg.Attachments)
	}
	read := func(task, id string) string {
		_, rc, err := e.m.OpenAttachment(ctx, task, id)
		if err != nil {
			t.Fatalf("open %s/%s: %v", task, id, err)
		}
		defer rc.Close()
		b, _ := io.ReadAll(rc)
		return string(b)
	}
	if read(f.ID, msg.Attachments[0].ID) != "附件内容" || read(src.ID, staged.ID) != "附件内容" {
		t.Fatal("attachment content differs")
	}
	if _, _, err := e.m.OpenAttachment(ctx, f.ID, staged.ID); !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatalf("fork opens the source's attachment: %v", err)
	}
}

// A shared user forks their own task in the shared directory, and loses that once the share is withdrawn.
func TestSharedUserForks(t *testing.T) {
	e, share, granted := sharedEnv(t)
	ctx := context.Background()
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	src, err := e.createAs(amy, share, protocol.PermissionAsk, "一")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, src.ID, protocol.TaskIdle)
	end := e.turnEnds(t, src.ID)[0]
	f, err := e.m.Fork(ctx, amy, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "amy-f1"})
	if err != nil {
		t.Fatal(err)
	}
	if f.CreatedBy != "u_amy" || f.CreatedByName != "Amy" || f.Workdir != share {
		t.Fatalf("fork = %+v", f)
	}
	if _, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "owner-f"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner forks amy's task: %v", err)
	}
	granted.Store(false)
	var ue *UserError
	if _, err := e.m.Fork(ctx, amy, src.ID, protocol.ForkTaskRequest{AtSeq: end, ClientMsgID: "amy-f2"}); !errors.As(err, &ue) {
		t.Fatalf("after the share is withdrawn: %v", err)
	}
}
