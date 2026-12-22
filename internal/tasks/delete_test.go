package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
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
