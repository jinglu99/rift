package tasks

import (
	"context"
	"errors"
	"sync"
	"testing"

	"rift/internal/protocol"
)

type goneReader struct{}

func (goneReader) ContextUsage(context.Context) (protocol.ContextUsage, error) {
	return protocol.ContextUsage{}, errors.New("agent session closed")
}

// The usage is read beside the turn that saves the task; the race detector sees a read that does not take the task's lock.
func TestFailedContextReadBesideASave(t *testing.T) {
	e := setup(t)
	id := e.create(t, protocol.PermissionAuto, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	tk, err := e.m.lock(id)
	if err != nil {
		t.Fatal(err)
	}
	tk.mu.Unlock()
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 50 {
			_, _ = e.m.readContext(context.Background(), id, tk, goneReader{})
		}
	})
	for range 50 {
		tk.mu.Lock()
		if err := e.m.saveTask(context.Background(), tk); err != nil {
			t.Error(err)
		}
		tk.mu.Unlock()
	}
	wg.Wait()
}
