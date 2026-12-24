package tasks

import (
	"context"
	"testing"
	"time"

	"rift/internal/protocol"
)

// waitBackground waits until a task notice says n steps run in the background, and checks that asking says the same.
func (e *env) waitBackground(t *testing.T, ch <-chan Notice, id string, n int) protocol.Task {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case got, ok := <-ch:
			if !ok {
				t.Fatal("subscription dropped")
			}
			if got.Task == nil || got.Task.ID != id || got.Task.BackgroundRunning != n {
				continue
			}
			if one := e.background(t, id); one != n {
				t.Fatalf("the notice says %d in the background, asking says %d", n, one)
			}
			return *got.Task
		case <-timeout:
			t.Fatalf("no notice of %d in the background; events %v", n, e.types(t, id))
		}
	}
}

// background is how many steps run in the background as the task and the task list say it.
func (e *env) background(t *testing.T, id string) int {
	t.Helper()
	ctx := context.Background()
	one, err := e.m.Task(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	all, err := e.m.Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range all {
		if task.ID == id && task.BackgroundRunning != one.BackgroundRunning {
			t.Fatalf("the list says %d in the background, the task %d", task.BackgroundRunning, one.BackgroundRunning)
		}
	}
	return one.BackgroundRunning
}

func TestTaskSaysWhatRunsInBackground(t *testing.T) {
	for _, c := range []struct{ name, prompt string }{
		{"started there", "[[longtask bash 10000 bg]]"},
		{"moved there by the agent", "[[longtask bash 10000 autobg]]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			ctx := context.Background()
			ch, stop := e.m.Subscribe(1000)
			defer stop()
			task := e.create(t, protocol.PermissionAll, c.prompt)
			e.waitBackground(t, ch, task.ID, 1)
			// The turn ends as before, and the task is stored and pinned without losing what still runs.
			if idle := e.wait(t, task.ID, protocol.TaskIdle); idle.BackgroundRunning != 1 {
				t.Fatalf("%d in the background after the turn, want 1", idle.BackgroundRunning)
			}
			pinned, err := e.m.SetPinned(ctx, task.ID, true)
			if err != nil || pinned.BackgroundRunning != 1 {
				t.Fatalf("pinned = %d in the background, %v", pinned.BackgroundRunning, err)
			}
			archived, err := e.m.SetArchived(ctx, task.ID, true, false)
			if err != nil || archived.BackgroundRunning != 1 {
				t.Fatalf("archived = %d in the background, %v", archived.BackgroundRunning, err)
			}
			started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
			if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); err != nil {
				t.Fatal(err)
			}
			if done := e.waitBackground(t, ch, task.ID, 0); done.Status != protocol.TaskIdle {
				t.Fatalf("status %s after the last one ended, want idle", done.Status)
			}
		})
	}
}

func TestStepInForegroundIsNotInBackground(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	ch, stop := e.m.Subscribe(1000)
	defer stop()
	task := e.create(t, protocol.PermissionAll, "[[longtask agent 10000]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	if n := e.background(t, task.ID); n != 0 {
		t.Fatalf("%d in the background, want none", n)
	}
	if err := e.m.BackgroundStep(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	e.waitBackground(t, ch, task.ID, 1)
}

func TestNothingInBackgroundOnceTheProcessIsGone(t *testing.T) {
	e := setup(t)
	ch, stop := e.m.Subscribe(1000)
	defer stop()
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 bg]]")
	e.waitBackground(t, ch, task.ID, 1)
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[crash]]")
	e.waitBackground(t, ch, task.ID, 0)

	other := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 bg]]")
	e.wait(t, other.ID, protocol.TaskIdle)
	e.m.Close()
	e.m = e.newManager(t)
	if n := e.background(t, other.ID); n != 0 {
		t.Fatalf("%d in the background after riftd restarted, want none", n)
	}
}
