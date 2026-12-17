package tasks

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

// A project with a task that is running or waiting on someone cannot be taken off the list (decision 0111); the check
// sees the folder through a link too, the way removing does.
func TestRunningIn(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	if busy, err := e.m.RunningIn(ctx, e.workdir); err != nil || busy {
		t.Fatalf("with no tasks: busy=%v err=%v", busy, err)
	}
	task := e.create(t, protocol.PermissionAsk, "[[ask]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(e.workdir, link); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	for dir, want := range map[string]bool{e.workdir: true, e.workdir + "/": true, link: true, other: false, "": false} {
		if busy, err := e.m.RunningIn(ctx, dir); err != nil || busy != want {
			t.Fatalf("while waiting, %q: busy=%v err=%v, want %v", dir, busy, err, want)
		}
	}
	if err := e.m.Interrupt(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskInterrupted)
	if busy, err := e.m.RunningIn(ctx, e.workdir); err != nil || busy {
		t.Fatalf("once interrupted: busy=%v err=%v", busy, err)
	}
}
