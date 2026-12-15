package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/protocol"
)

func TestArchiveAndUnarchive(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	before := e.wait(t, task.ID, protocol.TaskIdle)

	got, err := e.m.SetArchived(ctx, task.ID, true, false)
	if err != nil || !got.Archived {
		t.Fatalf("archive: %+v %v", got, err)
	}
	if got.UpdatedAt != before.UpdatedAt {
		t.Fatalf("archiving moved updated_at %s → %s", before.UpdatedAt, got.UpdatedAt)
	}
	if again, err := e.m.SetArchived(ctx, task.ID, true, false); err != nil || !again.Archived {
		t.Fatalf("archive twice: %+v %v", again, err)
	}
	list, _ := e.m.Tasks(ctx)
	if len(list) != 1 || !list[0].Archived {
		t.Fatalf("list %+v", list)
	}
	if _, err := e.m.SetArchived(ctx, "t_nope", true, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}

	// The flag survives a restart.
	if got, err := e.newManager(t).Task(ctx, task.ID); err != nil || !got.Archived {
		t.Fatalf("after restart %+v %v", got, err)
	}

	got, err = e.m.SetArchived(ctx, task.ID, false, false)
	if err != nil || got.Archived || got.UpdatedAt != before.UpdatedAt {
		t.Fatalf("unarchive: %+v %v", got, err)
	}
}

func TestArchiveRefusesActiveTasks(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	waiting := e.create(t, protocol.PermissionAsk, "[[bash make deploy]]")
	e.wait(t, waiting.ID, protocol.TaskWaiting)
	if _, err := e.m.SetArchived(ctx, waiting.ID, true, false); !errors.Is(err, ErrArchiveWaiting) {
		t.Fatalf("waiting: %v", err)
	}
	running := e.create(t, protocol.PermissionAsk, "[[slow]]")
	e.wait(t, running.ID, protocol.TaskRunning)
	if _, err := e.m.SetArchived(ctx, running.ID, true, false); !errors.Is(err, ErrArchiveRunning) {
		t.Fatalf("running: %v", err)
	}
	for _, id := range []string{waiting.ID, running.ID} {
		if got, _ := e.m.Task(ctx, id); got.Archived {
			t.Fatalf("%s archived anyway", id)
		}
	}
	// Refusing never stops the task.
	if got, _ := e.m.Task(ctx, running.ID); got.Status != protocol.TaskRunning {
		t.Fatalf("running task became %s", got.Status)
	}
}

func TestSendingUnarchives(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.m.SetArchived(ctx, task.ID, true, false); err != nil {
		t.Fatal(err)
	}
	e.send(t, task.ID, "again")
	got := e.wait(t, task.ID, protocol.TaskIdle)
	if got.Archived {
		t.Fatal("task that ran again stayed archived")
	}
	if stored, _ := e.st.Task(ctx, task.ID); stored.Archived {
		t.Fatal("unarchive not saved")
	}
}

func TestArchiveWorkdirOnlyTouchesFinishedTasks(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	other := filepath.Join(filepath.Dir(e.workdir), "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wd.Add(other); err != nil {
		t.Fatal(err)
	}
	done := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, done.ID, protocol.TaskIdle)
	stopped := e.create(t, protocol.PermissionAsk, "[[slow]]")
	e.wait(t, stopped.ID, protocol.TaskRunning)
	if err := e.m.Interrupt(ctx, stopped.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, stopped.ID, protocol.TaskInterrupted)
	waiting := e.create(t, protocol.PermissionAsk, "[[bash make deploy]]")
	e.wait(t, waiting.ID, protocol.TaskWaiting)
	running := e.create(t, protocol.PermissionAsk, "[[slow]]")
	e.wait(t, running.ID, protocol.TaskRunning)
	msgN++
	elsewhere, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: other, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, elsewhere.ID, protocol.TaskIdle)

	ids, err := e.m.ArchiveWorkdir(ctx, e.workdir)
	want := []string{done.ID, stopped.ID}
	slices.Sort(want)
	if err != nil || !slices.Equal(ids, want) {
		t.Fatalf("archived %v %v, want %v", ids, err, want)
	}
	for id, archived := range map[string]bool{done.ID: true, stopped.ID: true, waiting.ID: false, running.ID: false, elsewhere.ID: false} {
		if got, _ := e.m.Task(ctx, id); got.Archived != archived {
			t.Errorf("%s archived=%v, want %v", id, got.Archived, archived)
		}
	}
	if ids, err := e.m.ArchiveWorkdir(ctx, e.workdir); err != nil || len(ids) != 0 {
		t.Fatalf("second run archived %v %v", ids, err)
	}
	var ue *UserError
	if _, err := e.m.ArchiveWorkdir(ctx, "  "); !errors.As(err, &ue) {
		t.Fatalf("empty workdir: %v", err)
	}
}
