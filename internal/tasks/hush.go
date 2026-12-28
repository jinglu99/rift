package tasks

import (
	"rift/internal/boss"
	"rift/internal/protocol"
)

// hushed is whether what t has just come to is no reason to disturb the user: who gave it the work hears that it is done
// and tells them, and in the quiet hours of its boss only the boss's own questions and what went wrong get through. It
// takes no lock of a task, so any may be held.
func (m *Manager) hushed(t protocol.Task) bool {
	given := false
	if t.ParentTaskID != "" {
		k := kinOf(t)
		_, given = m.givenBy(k)
		given = given && !m.leaderless(k)
	}
	switch t.Status {
	case protocol.TaskIdle:
		return given || m.quietHours(t)
	case protocol.TaskWaiting:
		return given && m.quietHours(t)
	}
	return false
}

// quietHours is whether the boss t belongs to is to leave the user alone now.
func (m *Manager) quietHours(t protocol.Task) bool {
	if m.opt.Bosses == nil {
		return false
	}
	k := kinOf(t)
	for up := 0; up < maxDepth && !k.bossy() && k.parent != ""; up++ {
		if k.parentDevice != "" {
			// Its boss is on another device, with the same quiet hours.
			c, ok := m.opt.Bosses.Get(m.categoryOf(k))
			return ok && k.parentRole.Bossy() && boss.Quiet(c.Ways, m.now())
		}
		var ok bool
		if k, ok = m.kinship(k.parent); !ok {
			return false
		}
	}
	c, ok := m.opt.Bosses.Get(k.category)
	return ok && k.bossy() && boss.Quiet(c.Ways, m.now())
}

// maxDepth is how far work is given on: from a boss to a task to its helpers.
const maxDepth = 3
