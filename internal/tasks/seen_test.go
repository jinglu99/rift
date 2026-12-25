package tasks

import (
	"context"
	"errors"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestSetSeen(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.create(t, protocol.PermissionAsk, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	// What the turn still had to say once it was over may move updated_at on.
	before, err := e.m.SetTitle(ctx, id, "looked at")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := time.Parse(time.RFC3339Nano, before.UpdatedAt)
	if err != nil {
		t.Fatal(err)
	}
	at := func(d time.Duration) string { return updated.Add(d).UTC().Format(time.RFC3339Nano) }
	set := func(seen, opened string) protocol.Task {
		t.Helper()
		got, err := e.m.SetSeen(ctx, id, protocol.SetSeenRequest{SeenAt: seen, OpenedAt: opened})
		if err != nil {
			t.Fatalf("seen %q opened %q: %v", seen, opened, err)
		}
		if got.UpdatedAt != before.UpdatedAt || got.ActiveAt != before.ActiveAt {
			t.Fatalf("looking at a task moved it: %+v, want the times of %+v", got, before)
		}
		return got
	}
	want := func(got protocol.Task, seen, opened string) {
		t.Helper()
		if got.SeenAt != seen || got.OpenedAt != opened {
			t.Fatalf("seen_at %q opened_at %q, want %q and %q", got.SeenAt, got.OpenedAt, seen, opened)
		}
	}
	ch, stop := e.m.Subscribe(8)
	defer stop()

	want(set(at(-time.Minute), ""), at(-time.Minute), "")
	for heard, late := false, time.After(5*time.Second); !heard; {
		select {
		case n := <-ch:
			heard = n.Task != nil && n.Task.ID == id && n.Task.SeenAt == at(-time.Minute)
		case <-late:
			t.Fatal("other clients did not hear of it")
		}
	}
	want(set(before.UpdatedAt, at(-time.Hour)), before.UpdatedAt, at(-time.Hour))
	// One that comes late takes nothing back.
	want(set(at(-time.Second), at(-2*time.Hour)), before.UpdatedAt, at(-time.Hour))
	want(set("", ""), before.UpdatedAt, at(-time.Hour))

	// A client whose clock is ahead cannot mark what is still to come.
	got := set(at(time.Hour), at(24*time.Hour))
	opened, err := time.Parse(time.RFC3339Nano, got.OpenedAt)
	if got.SeenAt != before.UpdatedAt || err != nil || opened.After(time.Now()) {
		t.Fatalf("from the future: seen_at %q opened_at %q %v", got.SeenAt, got.OpenedAt, err)
	}

	if after, err := e.newManager(t).Task(ctx, id); err != nil || after.SeenAt != got.SeenAt || after.OpenedAt != got.OpenedAt {
		t.Fatalf("after a restart: %+v %v", after, err)
	}
	var bad *UserError
	if _, err := e.m.SetSeen(ctx, id, protocol.SetSeenRequest{SeenAt: "yesterday"}); !errors.As(err, &bad) {
		t.Fatalf("not a time: %v", err)
	}
	if _, err := e.m.SetSeen(ctx, id, protocol.SetSeenRequest{OpenedAt: "1"}); !errors.As(err, &bad) {
		t.Fatalf("not a time: %v", err)
	}
	if _, err := e.m.SetSeen(ctx, "t_nope", protocol.SetSeenRequest{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}
}
