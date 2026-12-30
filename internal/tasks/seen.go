package tasks

import (
	"context"
	"time"

	"rift/internal/protocol"
)

// mostShown is how many replies a client may say at once that the user has seen.
const mostShown = 100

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
	read := t.t.ReadTo
	if t.kin.bossy() {
		if read, err = later(read, orElse(req.ReadTo, req.SeenAt), t.t.UpdatedAt); err != nil {
			return protocol.Task{}, err
		}
	}
	saved := t.t
	if seen != saved.SeenAt || opened != saved.OpenedAt {
		if saved, err = m.opt.Store.SetSeen(ctx, id, seen, opened); err != nil {
			return protocol.Task{}, err
		}
	}
	if read != saved.ReadTo {
		if saved, err = m.opt.Store.SetRead(ctx, id, read); err != nil {
			return protocol.Task{}, err
		}
	}
	if len(req.Shown) > 0 {
		if len(req.Shown) > mostShown {
			return protocol.Task{}, &UserError{"一次说得太多"}
		}
		if err := m.opt.Store.AddShown(ctx, id, req.Shown); err != nil {
			return protocol.Task{}, err
		}
		m.readSoon()
	}
	if saved.SeenAt != t.t.SeenAt || saved.OpenedAt != t.t.OpenedAt || saved.ReadTo != t.t.ReadTo {
		m.stored(t, saved)
	}
	return t.t, nil
}

// countUnread counts again what a boss has said that the user has not read; the change of status that follows tells the
// clients. Caller holds t.mu.
func (m *Manager) countUnread(ctx context.Context, t *task) error {
	if !t.kin.bossy() {
		return nil
	}
	saved, err := m.opt.Store.SetRead(ctx, t.t.ID, t.t.ReadTo)
	if err == nil {
		t.t.Unread = saved.Unread
	}
	return err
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
