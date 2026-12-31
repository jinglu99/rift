package tasks

import (
	"context"
	"log"
	"slices"
	"time"

	"rift/internal/protocol"
)

// That a turn ended is written down before the task itself is, with other things in between. A riftd that is gone by then
// leaves a task that looks as if it were still at work; the next one goes by what was written down (decision 0288).

// nextFor is how long after a turn what was queued behind it still goes out by itself once riftd is back.
const nextFor = 10 * time.Minute

// ending is how the last turn of a task ended.
type ending struct {
	status protocol.TaskStatus
	why    string
	// told is set when the conversation has the status already.
	told bool
	// at is where in the conversation the turn ended, when that is when; both only for one that ended well.
	at   int
	when string
}

// howItEnded is how the last turn in evs did, the conversation of a task with an agent of that kind. ok is false when it had
// not ended or that is in doubt, as after an error: the user is asked then. told is whether its agent is told anyway of what
// it had left running in the background.
func howItEnded(evs []protocol.Event, kind protocol.AgentKind, told bool) (end ending, ok bool) {
	for i, ev := range slices.Backward(evs) {
		if ev.ParentToolUseID != "" {
			continue
		}
		switch ev.Type {
		case protocol.EventUserMessage, protocol.EventInitScriptStart, protocol.EventForked, protocol.EventRewound:
			return ending{}, false
		case protocol.EventStatus:
			switch {
			case ev.Status == protocol.TaskRunning, ev.Status == protocol.TaskWaiting, ev.Cut:
				return ending{}, false
			case ev.Status != protocol.TaskIdle:
				return ending{status: ev.Status, why: ev.Text, told: true}, true
			}
			end.told = true
		case protocol.EventTurnDone:
			end.status, end.at, end.when = protocol.TaskIdle, i, ev.TS
			return end, !ev.IsError && !ev.Cut && heardAll(evs[:i], kind) && (told || !leftRunning(evs))
		}
	}
	return ending{}, false
}

// heardAll is whether the turn that ends evs went without an error and was about everything said in it. Claude Code sees what
// is said into a turn along with the next result of a tool; without one that is for a turn of its own, as always with
// Antigravity.
func heardAll(evs []protocol.Event, kind protocol.AgentKind) bool {
	saw := false
	for i, ev := range slices.Backward(evs) {
		switch {
		case ev.Type == protocol.EventError:
			return false
		case ev.ParentToolUseID != "":
		case ev.Type == protocol.EventToolResult:
			saw = kind == protocol.AgentClaudeCode
		case ev.Type == protocol.EventUserMessage:
			return saw || beginsTurn(evs[:i])
		case turnEnded(ev):
			return true
		}
	}
	return true
}

// leftRunning is whether something was still running in the background as evs end. It went with riftd, and the agent will
// not be woken by its end.
func leftRunning(evs []protocol.Event) bool {
	runs := map[string]bool{}
	for _, ev := range evs {
		switch {
		case ev.Type == protocol.EventTaskStarted && ev.Background:
			runs[ev.ToolUseID] = true
		case ev.Type == protocol.EventTaskFinished:
			delete(runs, ev.ToolUseID)
		}
	}
	return len(runs) > 0
}

// beginsTurn is whether a message that comes after evs begins a turn, rather than being said into one.
func beginsTurn(evs []protocol.Event) bool {
	for _, ev := range slices.Backward(evs) {
		switch {
		case ev.ParentToolUseID != "":
		case turnEnded(ev), ev.Type == protocol.EventInitScriptDone, ev.Type == protocol.EventForked, ev.Type == protocol.EventRewound:
			return true
		case ev.Type == protocol.EventUserMessage, ev.Type == protocol.EventStatus:
			return false
		}
	}
	return true
}

// endedBefore writes down on t, whose conversation is evs, that its last turn ended as end says. New calls it.
func (m *Manager) endedBefore(ctx context.Context, t *task, evs []protocol.Event, end ending) error {
	if end.status == protocol.TaskIdle {
		if err := m.countUnread(ctx, t); err != nil {
			return err
		}
		if err := m.opt.Store.ClearPendingFork(ctx, t.t.ID); err != nil {
			return err
		}
		m.holdNext(t, evs, end)
	}
	if !end.told {
		return m.setStatus(ctx, t, end.status, end.why)
	}
	t.t.Status, t.t.LastError = end.status, end.why
	return m.saveTask(ctx, t)
}

// holdNext settles whether what is queued for t, whose last turn ended well, still waits. It was about to be sent when nobody
// held it by then; what has waited for long since is left to the user, who may have thought better of it.
func (m *Manager) holdNext(t *task, evs []protocol.Event, end ending) {
	t.overdue = t.paused && !t.t.Archived && t.stop == nil && !queuePaused(evs[:end.at])
	if t.overdue && !queuePaused(evs) && m.since(end.when) < nextFor {
		t.paused, t.overdue = false, false
	}
}

// sendNext sends t what was due as the riftd before this one was gone.
func (m *Manager) sendNext(id string) {
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	if m.closing.Load() || t.t.Status != protocol.TaskIdle {
		return
	}
	if err := m.advance(context.Background(), t); err != nil {
		log.Printf("task %s: send what is queued: %v", id, err)
	}
}
