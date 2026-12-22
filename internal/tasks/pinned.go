package tasks

import (
	"context"

	"rift/internal/protocol"
)

// SetPinned pins a task to the top of task lists or takes it down; pinning a pinned task again keeps its place
// (decision 0130).
func (m *Manager) SetPinned(ctx context.Context, id string, pinned bool) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if (t.t.PinnedAt != "") == pinned {
		return t.t, nil
	}
	saved, err := m.opt.Store.SetPinned(ctx, id, pinned)
	if err != nil {
		return protocol.Task{}, err
	}
	t.t = saved
	snap := saved
	m.broadcast(Notice{Task: &snap})
	return saved, nil
}
