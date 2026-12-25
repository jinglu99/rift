package tasks

import (
	"context"
	"time"

	"rift/internal/protocol"
)

// SetSeen records what the task's creator has looked at, for all their clients. It only moves forward, and never past
// how the task is now: a mark that comes late or from a clock that is ahead must not hide what is new (decision 0191).
func (m *Manager) SetSeen(ctx context.Context, id string, req protocol.SetSeenRequest) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	seen, err := later(t.t.SeenAt, req.SeenAt, t.t.UpdatedAt)
	if err != nil {
		return protocol.Task{}, err
	}
	opened, err := later(t.t.OpenedAt, req.OpenedAt, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return protocol.Task{}, err
	}
	if seen == t.t.SeenAt && opened == t.t.OpenedAt {
		return t.t, nil
	}
	saved, err := m.opt.Store.SetSeen(ctx, id, seen, opened)
	if err != nil {
		return protocol.Task{}, err
	}
	m.stored(t, saved)
	return t.t, nil
}

// later is next, but at most limit, or old when that is not before it. Times are compared as such: RFC3339Nano leaves
// out trailing zeros, so its text does not sort.
func later(old, next, limit string) (string, error) {
	if next == "" {
		return old, nil
	}
	n, err := time.Parse(time.RFC3339Nano, next)
	if err != nil {
		return "", &UserError{"时间格式不对"}
	}
	if l, err := time.Parse(time.RFC3339Nano, limit); err == nil && n.After(l) {
		next, n = limit, l
	}
	if o, err := time.Parse(time.RFC3339Nano, old); err == nil && !n.After(o) {
		return old, nil
	}
	return next, nil
}
