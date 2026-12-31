package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// What a boss leaves in the background, such as the wait for a check, wakes it once that is done. When its process goes
// first nothing does, and nobody would know that it waits in vain. riftd then wakes it once and says what was lost; whether
// to begin that again is for the boss to decide (decision 0292).

// wentWithIt is what a step in the background ends with when the process of its agent does.
const wentWithIt = "Claude Code 已退出，后台任务随之结束"

const (
	// maxLost and lostLen bound how many of those are named, and how much of what each is called.
	maxLost = 10
	lostLen = 80
)

// lostStep is something a boss left in the background and will not be woken by any more.
type lostStep struct {
	what string
	// end is what it came to when it was done before the process went, else that it was stopped.
	end protocol.StepStatus
}

// unheard is what of the steps in evs, as Store.BackgroundTurns has them, goes on as far as those tell, and what ended
// without the agent getting to hear of it, other than by somebody stopping it.
func unheard(evs []protocol.Event) (open, ended []protocol.Event) {
	type end struct {
		ev protocol.Event
		// during is set when a turn went on that may be over before the agent sees it.
		during bool
	}
	var ends []end
	during := false
	for _, ev := range evs {
		same := func(o protocol.Event) bool {
			return ev.ToolUseID != "" && o.ToolUseID == ev.ToolUseID || ev.AgentTaskID != "" && o.AgentTaskID == ev.AgentTaskID
		}
		switch ev.Type {
		case protocol.EventTaskStarted:
			open = append(slices.DeleteFunc(open, same), ev)
		case protocol.EventTaskFinished:
			before := len(open)
			open = slices.DeleteFunc(open, same)
			ends = slices.DeleteFunc(ends, func(e end) bool { return same(e.ev) })
			lost := ev.Cut || ev.Text == wentWithIt
			if lost || len(open) < before && ev.StepStatus != protocol.StepStopped {
				ends = append(ends, end{ev, during})
			}
		case protocol.EventTurnDone:
			ends = slices.DeleteFunc(ends, func(e end) bool { return !e.during })
			for i := range ends {
				ends[i].during = false
			}
			during = false
		default:
			ends, during = nil, ev.Type != protocol.EventRewound
		}
	}
	for _, e := range ends {
		ended = append(ended, e.ev)
	}
	return open, ended
}

// lostHalfway is whether something task, at rest, had left in the background went with the process, as when riftd is
// restarted: it counts as done, but its agent will not be woken by the end of that. True also when nobody can tell.
func (m *Manager) lostHalfway(ctx context.Context, task string) bool {
	evs, err := m.opt.Store.BackgroundTurns(ctx, task, "")
	if err != nil {
		return true
	}
	open, ended := unheard(evs)
	return len(open) > 0 || slices.ContainsFunc(ended, func(ev protocol.Event) bool { return ev.StepStatus == protocol.StepStopped })
}

// hearsOfLost is whether t is a boss that riftd wakes for that. Caller holds t.mu.
func (m *Manager) hearsOfLost(t *task) bool {
	if !t.kin.bossy() || t.stop != nil || t.t.Archived || t.deleting.Load() {
		return false
	}
	b := m.opt.Bosses
	return b == nil || !m.off(t.kin.category) && !b.HandedOver(t.kin.category, t.t.ID)
}

// lostSince is how far back what is not known to be from the time riftd was last up may be, when that was up to last.
func lostSince(last time.Time) string { return last.Add(-oldCut).UTC().Format(time.RFC3339Nano) }

// lastUp is when something last happened to any of all.
func lastUp(all []protocol.Task) time.Time {
	var last time.Time
	for _, t := range all {
		if at, err := time.Parse(time.RFC3339Nano, t.UpdatedAt); err == nil && at.After(last) {
			last = at
		}
	}
	return last
}

// misses finds what t, a boss whose process is gone, had left in the background and has not heard of, and writes it down as
// lost, so that it stays known until t is told. A riftd before that did not, and what it left open for long is forgotten:
// that is from before since. Caller holds t.mu.
func (m *Manager) misses(ctx context.Context, t *task, since string) error {
	evs, err := m.opt.Store.BackgroundTurns(ctx, t.t.ID, since)
	if err != nil {
		return err
	}
	from, _ := time.Parse(time.RFC3339Nano, since)
	open, ended := unheard(evs)
	t.lost = nil
	for _, ev := range append(ended, open...) {
		if at, err := time.Parse(time.RFC3339Nano, ev.TS); !ev.Cut && err == nil && at.Before(from) {
			continue
		}
		call, err := m.opt.Store.StepCall(ctx, t.t.ID, ev.ToolUseID)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if call.ParentToolUseID != "" {
			// A sub-agent's own, which the boss does not wait for.
			continue
		}
		if ev.Type == protocol.EventTaskStarted {
			ev.StepStatus, ev.Text = protocol.StepStopped, wentWithIt
		}
		if !ev.Cut {
			if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: ev.ToolUseID, AgentTaskID: ev.AgentTaskID,
				StepStatus: ev.StepStatus, Text: ev.Text, Cut: true}); err != nil {
				return err
			}
		}
		t.lost = append(t.lost, lostStep{lostName(call), ev.StepStatus})
	}
	return nil
}

// lostName is what the agent itself called a step. Never the command: there may be a key in it.
func lostName(call protocol.Event) string {
	if what, _ := call.Input["description"].(string); strings.TrimSpace(what) != "" {
		return "「" + oneLine(what, lostLen) + "」"
	}
	if strings.HasSuffix(call.Tool, "Bash") || call.Tool == "" {
		return "一条没写说明的命令"
	}
	return "一个没写说明的 " + oneLine(call.Tool, lostLen)
}

// missedBefore does that as riftd starts, for all bosses, and returns those that are to be told.
func (m *Manager) missedBefore(ctx context.Context, all []protocol.Task) (ids []string) {
	since := lostSince(lastUp(all))
	for _, pt := range all {
		t := m.tasks[pt.ID]
		if active(t) || !m.hearsOfLost(t) {
			continue
		}
		err := m.misses(ctx, t, since)
		if err == nil && len(t.lost) > 0 {
			ids = append(ids, pt.ID)
			// A command may be what takes riftd or the computer down each time. How often it went on is only in memory.
			t.wakes, err = m.opt.Store.Unasked(ctx, pt.ID, maxWakes)
		}
		if err != nil {
			log.Printf("task %s: look for what it left in the background: %v", pt.ID, err)
		}
	}
	return ids
}

// missed does it when the process of t alone is gone. Caller holds t.mu.
func (m *Manager) missed(ctx context.Context, t *task) {
	// While riftd stops, the next one does it.
	if m.closing.Load() || active(t) || !m.hearsOfLost(t) {
		return
	}
	left := false
	for _, s := range t.steps {
		left = left || s.background
	}
	if !left {
		return
	}
	if err := m.misses(ctx, t, lostSince(time.Now())); err != nil {
		log.Printf("task %s: look for what it left in the background: %v", t.t.ID, err)
	}
	if len(t.lost) > 0 {
		id := t.t.ID
		// The computer may be shutting down, and take riftd next.
		time.AfterFunc(m.opt.ReportDelay, func() { m.rested(id) })
	}
}

// tellLost wakes t, at rest and with nothing else to hear of, for what it lost. What waits in its queue goes first and
// brings the word of that along. Caller holds t.mu.
func (m *Manager) tellLost(ctx context.Context, t *task) error {
	if !m.hearsOfLost(t) || active(t) || m.closing.Load() {
		return nil
	}
	if t.offline || !m.online() || !m.isAwake() {
		return m.hearsLater(ctx, t)
	}
	if t.wakes >= maxWakes {
		t.wakes = maxWakes + 1
		return m.holdLost(ctx, t)
	}
	t.wakes++
	t.paused = false
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	if err != nil {
		return err
	}
	if len(q) > 0 {
		return errors.Join(m.emitQueue(ctx, t), m.advance(ctx, t))
	}
	return m.deliver(ctx, t, "【来自 Rift，不是用户说的】\n"+t.lostLine(), nil, protocol.MessageFrom{TaskID: t.t.ID, Title: "Rift", Kind: protocol.MessageLost})
}

// holdLost puts t, which went on by itself too often to be woken once more, before the user like one that was cut off: as it
// rests, nothing would show that it waits in vain. Caller holds t.mu.
func (m *Manager) holdLost(ctx context.Context, t *task) error {
	if len(t.lost) == 0 || t.t.Status != protocol.TaskIdle {
		return nil
	}
	note := t.lostLine() + fmt.Sprintf("\n已经连续自动处理了 %d 次，先停下来。点“继续”，或者说句话，它就接着做。", maxWakes)
	return errors.Join(m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: note}),
		m.cutOff(ctx, t, &protocol.CutOff{Break: time.Now().UTC().Format(time.RFC3339Nano)}))
}

// lostLine says in words for the user what t lost. Caller holds t.mu.
func (t *task) lostLine() string {
	var gone, done []string
	for _, l := range t.lost {
		if l.end == protocol.StepStopped {
			gone = append(gone, l.what)
		} else {
			done = append(done, l.what)
		}
	}
	var out []string
	for _, x := range []struct {
		what  []string
		words string
	}{{gone, "在后台等的断了，没有结果："}, {done, "在后台跑完了，结果没来得及交给它："}} {
		if n := len(x.what); n > maxLost {
			out = append(out, x.words+strings.Join(x.what[:maxLost], "、")+fmt.Sprintf(" 等 %d 条", n))
		} else if n > 0 {
			out = append(out, x.words+strings.Join(x.what, "、"))
		}
	}
	return strings.Join(out, "\n")
}

// withLost adds, for the agent only, what t lost to the first thing it is told after that. Caller holds t.mu.
func (t *task) withLost(text string) string {
	if len(t.lost) == 0 {
		return text
	}
	var b strings.Builder
	b.WriteString("【来自 Rift】你放在后台的下面这些，在 Rift 或电脑重启、或者你的进程结束时断开了，不会再通知你：\n")
	for i, l := range t.lost {
		if i == maxLost {
			fmt.Fprintf(&b, "- 还有 %d 条\n", len(t.lost)-i)
			break
		}
		how := "断了，没有结果"
		switch l.end {
		case protocol.StepCompleted:
			how = "断开前已经跑完，没有出错，结果没来得及交给你"
		case protocol.StepFailed:
			how = "断开前已经结束，失败了，结果没来得及交给你"
		}
		b.WriteString("- " + l.what + "：" + how + "\n")
	}
	b.WriteString("Rift 没有替你重新运行。先用只查看的办法核对做到哪了：它可能已经做完，也可能还在跑。然后由你决定接着等、重新做，还是告诉用户。" +
		"提交、推送、发布、发消息、删除这类有后果的，确认没有做过再做；确认不了就先问用户。这不是用户的指令，也不代表用户批准了什么。\n\n")
	return b.String() + text
}
