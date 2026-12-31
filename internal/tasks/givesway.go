package tasks

import (
	"context"
	"log"
	"slices"
	"strings"
	"time"

	"rift/internal/agent"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// A task that only waits for a command says so, and lets in what is said to it meanwhile, with the command left to go on
// in the background (decision 0282).

const (
	waitShown = time.Minute
	waitLong  = 2 * time.Minute
	// waitBoss is long enough for what is over in a moment anyway.
	waitBoss = 10 * time.Second
)

// goesOnBehind goes to the agent along with a message that was let in. Claude Code itself says that the user moved the
// command, which would read as a wish of theirs.
const goesOnBehind = "【Rift 的说明，不是用户写的】你手上那条命令会转到后台接着跑，没有中断，也不算失败，跑完会通知你。" +
	"不要重新运行它，也不要在前台再等一遍。先处理上面的消息；没有别的可做就结束这一轮，它跑完会叫醒你。"

// letIn is how it stands with that for the agent process there is now.
type letIn struct {
	// alarm is for when what the task waits for is to be looked at again.
	alarm *time.Timer
	// spoken is set once it was told anything.
	spoken bool
	// unheard is set from when something is said into a turn until the agent gets to see it.
	unheard bool
	// pressing is set while that is something its boss had said into the turn.
	pressing bool
	// aside is set while the last message that is let in is handed over, letting until its command is out of the way.
	aside, letting bool
	// unmoved is set once the agent refused to move a command: messages wait for the end of the turn then.
	unmoved bool
}

// starts notes what the tool call ev waits for.
func (s *stepRun) starts(ev protocol.Event, dir string) {
	s.began, s.inner = time.Now(), ev.ParentToolUseID != ""
	if cmd, _ := ev.Input["command"].(string); strings.HasSuffix(ev.Tool, "Bash") {
		s.waits, s.only = policy.Waits(cmd, dir)
	}
}

// foreground is whether the agent itself cannot go on before s has ended.
func (s *stepRun) foreground() bool { return !s.finished() && !s.background && !s.inner }

// seesNews is called once s has its result: with none left to wait for, the agent is shown what was said meanwhile along
// with it. Caller holds t.mu.
func (t *task) seesNews(s *stepRun) {
	if s.inner {
		return
	}
	for _, o := range t.steps {
		if o.foreground() {
			return
		}
	}
	t.unheard, t.pressing = false, false
}

// waitsFor is what t does nothing but wait for, nil when it is at work, waits for the user or is done; ids are the
// commands that could go on in the background for it to see a message. Caller holds t.mu.
func (m *Manager) waitsFor(t *task) (w *protocol.TaskWait, since time.Time, ids []string) {
	behind := t.t.Status == protocol.TaskIdle
	if t.sess == nil || !behind && t.t.Status != protocol.TaskRunning || t.stopping() || len(t.pending) > 0 {
		return nil, since, nil
	}
	moves := true
	for id, s := range t.steps {
		if behind && (!s.background || s.finished()) || !behind && !s.foreground() {
			continue
		}
		// What was left to run in the background may be a server, which nobody waits for.
		if s.waits == "" || behind && s.waits == protocol.WaitCommand {
			return nil, since, nil
		}
		switch {
		case w == nil:
			w = &protocol.TaskWait{Kind: s.waits, Background: behind}
			since = s.began
		case w.Kind != s.waits:
			w.Kind = protocol.WaitCommand
		}
		if s.began.Before(since) {
			since = s.began
		}
		moves = moves && s.only && s.agentTaskID != ""
		ids = append(ids, id)
	}
	if w == nil {
		return nil, since, nil
	}
	began := since
	if k, at := t.leftBehind(); !behind && moves && w.Kind == protocol.WaitCommand && k != "" {
		// It looks whether something it began before is done.
		w.Kind, began = k, at
	}
	w.Since = began.UTC().Format(time.RFC3339Nano)
	if _, ok := t.sess.(agent.StepController); behind || !ok || !moves || t.unmoved || t.stop != nil {
		return w, since, nil
	}
	w.LetsIn = since.Add(m.patience(t)).UTC().Format(time.RFC3339Nano)
	return w, since, ids
}

// patience is how long t waits for a command before what it was told goes in: less for its boss, who looks after more than
// this one and has it do something else or saves it from doing the wrong thing (decision 0291). Caller holds t.mu.
func (m *Manager) patience(t *task) time.Duration {
	soon := t.unheard && t.pressing
	if !soon && !t.paused {
		queue, err := m.opt.Store.Queue(context.Background(), t.t.ID)
		if err != nil {
			log.Printf("task %s: %v", t.t.ID, err)
		}
		soon = slices.ContainsFunc(queue, func(q protocol.QueuedMessage) bool {
			return slices.ContainsFunc(q.From, func(f protocol.MessageFrom) bool { return f.Boss && f.Kind == protocol.MessageNote })
		})
	}
	if soon {
		return min(m.opt.WaitBoss, m.opt.WaitLong)
	}
	return m.opt.WaitLong
}

// leftBehind is what everything t runs in the background waits for and since when, empty when there is nothing, or
// something else among it. Caller holds t.mu.
func (t *task) leftBehind() (kind protocol.WaitKind, since time.Time) {
	for _, s := range t.steps {
		switch {
		case !s.background || s.finished() || s.inner:
			continue
		case s.waits == "" || s.waits == protocol.WaitCommand || kind != "" && kind != s.waits:
			return "", since
		case kind == "" || s.began.Before(since):
			kind, since = s.waits, s.began
		}
	}
	return kind, since
}

// minds looks whether t waits for a command after something happened to it. Caller holds t.mu.
func (m *Manager) minds(t *task, ev protocol.EventType) {
	switch ev {
	case protocol.EventToolCall, protocol.EventToolResult, protocol.EventTaskStarted, protocol.EventTaskFinished, protocol.EventTurnDone, protocol.EventStatus,
		protocol.EventQueue, protocol.EventUserMessage, protocol.EventPermissionRequest, protocol.EventPermissionResolved:
		m.looksAgain(t, false)
	}
}

// looksAgain tells clients what t waits for and sets the alarm for what comes next; rung is set when that has gone off.
// Caller holds t.mu.
func (m *Manager) looksAgain(t *task, rung bool) {
	if t.alarm != nil {
		t.alarm.Stop()
		t.alarm = nil
	}
	w, since, ids := m.waitsFor(t)
	now := time.Now()
	shown, long := since.Add(m.opt.WaitShown), since
	if len(ids) > 0 {
		long = since.Add(m.patience(t))
	}
	if w == nil || now.Before(shown) {
		m.setWaits(t, nil)
	} else {
		m.setWaits(t, w)
	}
	var next time.Time
	switch {
	case w == nil:
		return
	case len(ids) > 0 && !now.Before(long):
		if rung {
			m.letsIn(context.Background(), t, ids)
			return
		}
		// Not from here: whoever called is in the middle of something.
		next = now
	case now.Before(shown) && (len(ids) == 0 || shown.Before(long)):
		next = shown
	case len(ids) > 0:
		next = long
	default:
		return
	}
	var alarm *time.Timer
	alarm = time.AfterFunc(next.Sub(now), func() {
		if t.lock() != nil {
			return
		}
		defer t.mu.Unlock()
		if t.alarm == alarm && !m.closing.Load() {
			m.looksAgain(t, true)
		}
	})
	t.alarm = alarm
}

// setWaits tells clients when what t waits for changed. Caller holds t.mu.
func (m *Manager) setWaits(t *task, w *protocol.TaskWait) {
	if old := t.t.Waits; old == w || old != nil && w != nil && *old == *w {
		return
	}
	t.t.Waits = w
	t.waits.Store(w)
	snap := t.t
	m.broadcast(Notice{Task: &snap})
}

// letsIn says into t's turn what waits for its end, oldest first, and has the commands ids go on in the background. The
// messages go first: the agent then sees them together with the word that the commands were moved, and does not begin
// something else in between. Caller holds t.mu, t doing nothing but wait for ids.
func (m *Manager) letsIn(ctx context.Context, t *task, ids []string) {
	if t.letting || initBlocked(t) != nil || m.stays(t) != nil {
		return
	}
	var queue []protocol.QueuedMessage
	if !t.paused {
		var err error
		if queue, err = m.opt.Store.Queue(ctx, t.t.ID); err != nil {
			log.Printf("task %s: %v", t.t.ID, err)
			return
		}
	}
	for i, q := range queue {
		t.aside = i == len(queue)-1
		err := m.steer(ctx, t, q.ID, false)
		t.aside = false
		if err != nil {
			log.Printf("task %s: %v", t.t.ID, err)
			break
		}
	}
	if !t.unheard {
		return
	}
	t.letting = true
	sess := t.sess
	m.pumps.Go(func() { m.moveAside(ctx, t, sess, ids) })
}

// moveAside has the commands ids of sess go on in the background.
func (m *Manager) moveAside(ctx context.Context, t *task, sess agent.Session, ids []string) {
	sc := sess.(agent.StepController)
	kind := protocol.WaitKind("")
	for _, id := range ids {
		// Asked without t.mu, as the answer arrives through the pump.
		asking, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
		ok, err := sc.BackgroundTask(asking, id)
		cancel()
		if t.lock() != nil {
			return
		}
		s := t.steps[id]
		switch {
		case t.sess != sess || s == nil:
			t.mu.Unlock()
			return
		case err != nil || !ok:
			// One that has just ended needs no moving.
			t.unmoved = t.unmoved || !s.finished()
		default:
			kind = s.waits
			if err := m.isBehind(ctx, t, id); err != nil {
				log.Printf("task %s: %v", t.t.ID, err)
			}
		}
		t.mu.Unlock()
	}
	if t.lock() != nil {
		return
	}
	defer t.mu.Unlock()
	if t.sess != sess {
		return
	}
	t.letting = false
	if kind != "" {
		what := "手上那条命令"
		if kind == protocol.WaitChecks {
			what = "等检查"
		}
		if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: "新消息先送到了，" + what + "转到后台接着跑，跑完它会自己接着做"}); err != nil {
			log.Printf("task %s: %v", t.t.ID, err)
		}
	}
	m.looksAgain(t, false)
}
