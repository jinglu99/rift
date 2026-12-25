package tasks

import (
	"context"
	"errors"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestPinTask(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.create(t, protocol.PermissionAsk, "hi").ID
	before := e.wait(t, id, protocol.TaskIdle)
	ch, stop := e.m.Subscribe(8)
	defer stop()

	got, err := e.m.SetPinned(ctx, id, true)
	if err != nil || got.PinnedAt == "" || got.UpdatedAt != before.UpdatedAt {
		t.Fatalf("pin: %+v %v, want a pin time and updated_at still %s", got, err, before.UpdatedAt)
	}
	// What the turn still had to say once it was over may come first.
	for heard, late := false, time.After(5*time.Second); !heard; {
		select {
		case n := <-ch:
			heard = n.Task != nil && n.Task.ID == id && n.Task.PinnedAt == got.PinnedAt
		case <-late:
			t.Fatal("other clients did not hear of the pin")
		}
	}
	// Pinning it once more must not move it above tasks pinned since.
	if again, err := e.m.SetPinned(ctx, id, true); err != nil || again.PinnedAt != got.PinnedAt {
		t.Fatalf("pin twice: %q %v, want %q", again.PinnedAt, err, got.PinnedAt)
	}

	for _, archived := range []bool{true, false} {
		if task, err := e.m.SetArchived(ctx, id, archived, false); err != nil || task.PinnedAt != got.PinnedAt {
			t.Fatalf("archived=%v: pinned_at %q %v, want it kept", archived, task.PinnedAt, err)
		}
	}
	if task, err := e.newManager(t).Task(ctx, id); err != nil || task.PinnedAt != got.PinnedAt {
		t.Fatalf("after a restart: pinned_at %q %v", task.PinnedAt, err)
	}

	if off, err := e.m.SetPinned(ctx, id, false); err != nil || off.PinnedAt != "" || off.UpdatedAt != before.UpdatedAt {
		t.Fatalf("unpin: %+v %v", off, err)
	}
	if _, err := e.m.SetPinned(ctx, "t_nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}
}
