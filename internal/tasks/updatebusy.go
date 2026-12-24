package tasks

import (
	"context"

	"rift/internal/protocol"
)

// Busy counts what stopping riftd now would cut off. It takes no task's lock, which may be held for a while.
func (m *Manager) Busy(ctx context.Context) (protocol.UpdateBusy, error) {
	// First, so that a task is counted here until it is in the list.
	b := protocol.UpdateBusy{Tasks: int(m.making.Load())}
	list, err := m.Tasks(ctx)
	if err != nil {
		return b, err
	}
	for _, t := range list {
		if t.Status == protocol.TaskRunning || t.Status == protocol.TaskWaiting {
			b.Tasks++
		} else {
			b.Background += t.BackgroundRunning
		}
	}
	m.mu.Lock()
	for _, t := range m.tasks {
		if t.sideBusy.Load() {
			b.SideQuestions++
		}
	}
	m.mu.Unlock()
	m.cloneMu.Lock()
	defer m.cloneMu.Unlock()
	for _, jobs := range m.clones {
		for _, j := range jobs {
			// A failed one stays listed until it is tried again or removed.
			select {
			case <-j.done:
			default:
				b.Clones++
			}
		}
	}
	return b, nil
}
