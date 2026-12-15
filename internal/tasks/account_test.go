package tasks

import (
	"context"
	"errors"
	"testing"

	"rift/internal/protocol"
)

func TestPurge(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	done := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, done.ID, protocol.TaskIdle)
	waiting := e.create(t, protocol.PermissionAsk, "[[bash go test ./...]]")
	e.wait(t, waiting.ID, protocol.TaskWaiting)

	if err := e.m.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if list, err := e.m.Tasks(ctx); err != nil || len(list) != 0 {
		t.Fatalf("tasks after purge = %+v %v", list, err)
	}
	if _, err := e.m.Task(ctx, waiting.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("purged task err = %v", err)
	}
	if evs, err := e.st.Events(ctx, done.ID, 0, 0); err != nil || len(evs) != 0 {
		t.Fatalf("events after purge = %d %v", len(evs), err)
	}
	// A restarted riftd sees nothing either.
	if list, _ := e.newManager(t).Tasks(ctx); len(list) != 0 {
		t.Fatalf("tasks after restart = %+v", list)
	}
	fresh := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, fresh.ID, protocol.TaskIdle)
}
