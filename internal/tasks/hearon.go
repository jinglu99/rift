package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"rift/internal/protocol"
)

const (
	// maxRetries is how often in a row a boss goes on by itself after a turn that did not end well.
	maxRetries = 3
	// awake is how long a computer has to be up after a nap before that: at night it wakes for moments only.
	awake = 2 * time.Minute
	// steady is for how many looks in a row, a second apart, there has to be a network once there was none.
	steady = 5
)

// hearsOn is whether t is a boss that hears of the work it gave away although its last turn did not end well: a sleep or a
// restart cut it off, riftd was restarted while it waited for the user, or it failed. Everyone would wait for the other otherwise, as only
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
			return !c.Going || t.hearing
		}
		return t.t.LastError == askGone
	}
	return false
}

// barred is whether t, cut off by c if by anything, must not hear on before the user does something: another boss is to
// hear of it, or its queue was held already before that turn ended. Caller holds t.mu.
func (m *Manager) barred(ctx context.Context, t *task, c *protocol.CutOff) (bool, error) {
	if b := m.opt.Bosses; b != nil && (m.off(t.kin.category) || b.HandedOver(t.kin.category, t.t.ID)) {
		return true, nil
	}
	if !t.paused {
		return false, nil
	}
	if c != nil {
		return !c.HeldQueue, nil
	}
	evs, err := m.opt.Store.Events(ctx, t.t.ID, 0, 0)
	return err != nil || !heldByEnd(evs), err
}

// willHearOn is whether t, about to be cut off by c, goes on by itself, at once or when there is a network: the user is
// not to be asked to have it go on then. Caller holds t.mu.
func (m *Manager) willHearOn(ctx context.Context, t *task, c *protocol.CutOff) bool {
	if !t.kin.bossy() || t.stop != nil || t.t.Archived || t.firstPending || t.retries >= maxRetries || t.wakes >= maxWakes || t.inVain() || !m.ready.Load() || m.closing.Load() {
		return false
	}
	if barred, err := m.barred(ctx, t, c); err != nil || barred {
		return false
	}
	all, err := m.opt.Store.Reports(ctx, t.t.ID)
	return err == nil && len(all) > 0
}

// mayHearOn is whether t may do so now. Caller holds t.mu, and something waits to be told.
func (m *Manager) mayHearOn(ctx context.Context, t *task) (bool, error) {
	if barred, err := m.barred(ctx, t, t.t.CutOff); err != nil || barred {
		return false, errors.Join(err, m.hearsNot(ctx, t))
	}
	if t.retries >= maxRetries {
		var err error
		if t.retries == maxRetries {
			t.retries++
			err = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: fmt.Sprintf("收结果时连续 %d 次没做完，先停下来，没看的结果都留着。原因：%s。你说句话，它就接着收", maxRetries, t.failure())})
		}
		return false, errors.Join(err, m.hearsNot(ctx, t))
	}
	if t.offline || !m.online() || !m.isAwake() {
		return false, m.hearsLater(ctx, t)
	}
	return true, nil
}

// isAwake is whether the computer is up for good, as far as can be told.
func (m *Manager) isAwake() bool {
	up, nap, slept := m.naps.Look()
	return !slept || up-nap.Woke >= awake
}

// hearsNot has the user reminded again of what t was cut off from, if they were not since it was to go on by itself.
// Caller holds t.mu.
func (m *Manager) hearsNot(ctx context.Context, t *task) error {
	c := t.t.CutOff
	if !t.hearing || c == nil {
		return nil
	}
	t.hearing = false
	next := *c
	next.Going, next.Later = false, t.dismissed
	return m.setCut(ctx, t, &next)
}

// hearsLater looks again once there is a network and the computer is up for good; until then t shows as about to go on.
// Caller holds t.mu.
func (m *Manager) hearsLater(ctx context.Context, t *task) error {
	if c := t.t.CutOff; c != nil && !c.Going {
		if !t.hearing {
			t.hearing, t.dismissed = true, c.Later
		}
		next := *c
		next.Going, next.Later = true, true
		if err := m.setCut(ctx, t, &next); err != nil {
			return err
		}
	}
	if t.offline {
		return nil
	}
	t.offline = true
	id := t.t.ID
	// Not one of the pumps: this may take days, and Purge waits for those.
	m.cleanWG.Go(func() {
		tick := time.NewTicker(min(time.Second, m.opt.OnlineWait/10))
		defer tick.Stop()
		for seen := 0; seen < steady; {
			select {
			case <-m.stopClean:
				return
			case <-tick.C:
			}
			if seen++; !m.online() || !m.isAwake() {
				seen = 0
			}
		}
		t.mu.Lock()
		t.offline = false
		t.mu.Unlock()
		m.rested(id)
	})
	return nil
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
