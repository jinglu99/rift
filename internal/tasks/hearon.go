package tasks

import (
	"context"
	"fmt"
	"slices"
	"time"

	"rift/internal/protocol"
)

// maxRetries is how often in a row a boss goes on by itself after a turn that failed.
const maxRetries = 3

// hearsOn is whether t is a boss that hears of the work it gave away although its last turn did not end well: riftd was
// restarted in it, or while it waited for the user, or it failed. Everyone would wait for the other otherwise, as only
// the boss tells the user what came of the work (decision 0252). Caller holds t.mu.
func (m *Manager) hearsOn(t *task) bool {
	if !t.kin.bossy() || t.stop != nil {
		return false
	}
	switch t.t.Status {
	case protocol.TaskError:
		return true
	case protocol.TaskInterrupted:
		if c := t.t.CutOff; c != nil {
			return c.Cause == protocol.CutRestart && !c.Going
		}
		return t.t.LastError == askGone
	}
	return false
}

// mayHearOn is whether it may do so now, and lifts the pause that only the end of that turn put on its queue. Caller
// holds t.mu, and something waits to be told.
func (m *Manager) mayHearOn(ctx context.Context, t *task) (bool, error) {
	if b := m.opt.Bosses; b != nil && (m.off(t.kin.category) || b.HandedOver(t.kin.category, t.t.ID)) {
		// Another one is to hear of it.
		return false, nil
	}
	if t.paused {
		if c := t.t.CutOff; c != nil && !c.HeldQueue {
			return false, nil
		} else if c == nil {
			evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
			if err != nil || !heldByEnd(evs) {
				return false, err
			}
		}
	}
	if !m.online() {
		m.hearOnline(t)
		return false, nil
	}
	if t.t.Status == protocol.TaskError {
		if t.retries >= maxRetries {
			if t.retries == maxRetries {
				t.retries++
				return false, m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: fmt.Sprintf("收结果时连续 %d 次出错，先停下来，没看的结果都留着。原因：%s。你说句话，它就接着收", maxRetries, orElse(t.t.LastError, "不清楚"))})
			}
			return false, nil
		}
		t.retries++
	}
	t.paused = false
	return true, nil
}

// hearOnline looks again once there is a network. Caller holds t.mu.
func (m *Manager) hearOnline(t *task) {
	if t.offline {
		return
	}
	t.offline = true
	id := t.t.ID
	// Not one of the pumps: this may take days, and Purge waits for those.
	m.cleanWG.Go(func() {
		tick := time.NewTicker(min(time.Second, m.opt.OnlineWait/10))
		defer tick.Stop()
		for {
			select {
			case <-m.stopClean:
				return
			case <-tick.C:
			}
			if m.online() {
				break
			}
		}
		t.mu.Lock()
		t.offline = false
		t.mu.Unlock()
		m.rested(id)
	})
}

// heldByEnd is whether the queue was paused only by how the last turn ended, not before.
func heldByEnd(evs []protocol.Event) bool {
	for i, ev := range slices.Backward(evs) {
		if ev.Type == protocol.EventStatus && (ev.Status == protocol.TaskError || ev.Status == protocol.TaskInterrupted) {
			return !queuePaused(evs[:i])
		}
	}
	return false
}

// unfinished is what a boss is told of its last turn when it goes on by itself after one that did not end well; empty
// after one that did. Caller holds t.mu.
func (t *task) unfinished() string {
	if !t.kin.bossy() {
		return ""
	}
	switch {
	case t.t.CutOff != nil:
		return "【来自 Rift】上一轮里用户要你做的，核对后接着做完。打断前在等用户批准的都不算批准，还需要就重新请用户批准。"
	case t.t.Status == protocol.TaskInterrupted && t.t.LastError == askGone:
		return "【来自 Rift】上一轮在等用户处理时 Rift 重启了，那次请求已经失效：用户没有批准，也没有回答。还需要就重新问用户，不要当成已经同意。"
	case t.t.Status == protocol.TaskError:
		return "【来自 Rift】上一轮出错了，没有做完（原因：" + orElse(t.t.LastError, "不清楚") + "）。那一轮里用户的话和别的任务的结果可能还没处理，先看一遍，没处理的接着处理，再看下面这次的消息。"
	}
	return ""
}
