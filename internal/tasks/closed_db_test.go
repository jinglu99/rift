package tasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// Every call that needs the store says so when it is gone: none may look like success, and the
// reason must be the database, not a refusal that tells the user to change something.
func TestManagerWithoutItsDatabase(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if err := e.st.Close(); err != nil {
		t.Fatal(err)
	}
	msgN++
	send := protocol.SendMessageRequest{Text: "再来", ClientMsgID: fmt.Sprint("m", msgN)}
	purge := func() error { return e.m.Purge(ctx) }
	for name, call := range map[string]func() error{
		"list tasks": func() error { _, err := e.m.Tasks(ctx); return err },
		"events":     func() error { _, err := e.m.Events(ctx, task.ID, 0, 0); return err },
		"create task": func() error {
			msgN++
			_, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
				PermissionMode: protocol.PermissionAsk, Prompt: "又一个", ClientMsgID: fmt.Sprint("c", msgN)})
			return err
		},
		"send":                func() error { _, err := e.m.Send(ctx, task.ID, send); return err },
		"edit queued":         func() error { return e.m.EditQueued(ctx, task.ID, "q_x", "x") },
		"withdraw queued":     func() error { return e.m.WithdrawQueued(ctx, task.ID, "q_x") },
		"steer queued":        func() error { return e.m.SteerQueued(ctx, task.ID, "q_x") },
		"set permission mode": func() error { _, err := e.m.SetPermissionMode(ctx, task.ID, protocol.PermissionAuto); return err },
		"set plan mode":       func() error { _, err := e.m.SetPlanMode(ctx, task.ID, true); return err },
		"set title":           func() error { _, err := e.m.SetTitle(ctx, task.ID, "新名字"); return err },
		"set archived":        func() error { _, err := e.m.SetArchived(ctx, task.ID, true, false); return err },
		"archive workdir":     func() error { _, err := e.m.ArchiveWorkdir(ctx, e.workdir); return err },
		"upload staging": func() error {
			_, err := e.m.UploadStaging(ctx, Creator{}, "a.txt", "text/plain", strings.NewReader("x"))
			return err
		},
		"upload to task": func() error {
			_, err := e.m.UploadTaskAttachment(ctx, task.ID, Creator{}, "a.txt", "text/plain", strings.NewReader("x"))
			return err
		},
		"open attachment": func() error { _, _, err := e.m.OpenAttachment(ctx, task.ID, "a_x"); return err },
		"projects":        func() error { _, err := e.m.Projects(ctx); return err },
		"side questions":  func() error { _, err := e.m.SideQuestions(ctx, task.ID); return err },
		"search":          func() error { _, err := e.m.Search(ctx, Creator{}, "词", "", 10); return err },
		"purge":           purge,
	} {
		err := call()
		if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrQueuedGone) {
			t.Errorf("%s without the database gave %v", name, err)
		}
		var ue *UserError
		if errors.As(err, &ue) {
			t.Errorf("%s without the database blames the user: %v", name, err)
		}
	}
}
