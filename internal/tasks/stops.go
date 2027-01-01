package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"rift/internal/protocol"
	"rift/internal/store"
)

// oldQueued is all that a riftd up to 0.1.6 answers for a message it did not start on, whatever keeps it waiting.
const oldQueued = "已经排队，它这一轮结束后就会看到。"

// stopBy is the note on a stop by the task from.
func (m *Manager) stopBy(from protocol.Task, me kin) store.Stop {
	by := store.Stop{ByTask: from.ID, Title: from.Title}
	if me.bossy() {
		by.Category = m.categoryOf(me)
	}
	return by
}

// userStopped is whether the user stopped t and has not had it go on since. Caller holds t.mu.
func (t *task) userStopped() bool { return t.stop != nil && t.stop.ByTask == "" }

// stoppedBy is whether who stopped t, or the boss whose place it has taken. Caller holds t.mu.
func (t *task) stoppedBy(who store.Stop) bool {
	return t.stop != nil && who.ByTask != "" && t.stop.ByTask != "" &&
		(t.stop.ByTask == who.ByTask || who.Category != "" && t.stop.Category == who.Category)
}

// stopWord is what the user reads of a stop, empty for their own.
func stopWord(by store.Stop) string {
	if by.ByTask == "" {
		return ""
	}
	return "由任务「" + by.Title + "」停下"
}

// whyStopped is what whoever gave t its work is told of its being interrupted. Caller holds t.mu.
func (t *task) whyStopped() string {
	why := strings.TrimSpace(t.t.LastError)
	switch {
	case t.stop != nil:
		return orElse(why, orElse(stopWord(*t.stop), "用户停下了它"))
	case why == "":
		// From before it was noted who stopped a task.
		return "中断了，没有记下原因"
	}
	return "意外中断了，不是用户停下的。原因：" + why
}

// stopping is whether t was told to stop and has not come to rest yet. Caller holds t.mu.
func (t *task) stopping() bool {
	return active(t) && (t.interrupting || t.scriptCancel != nil && t.stop != nil)
}

// noteStop writes down who stops t. The user's stop outweighs that of a task, which must not undo it later by having t
// go on; nor does a task answer for a turn that something else is already ending. Caller holds t.mu.
func (m *Manager) noteStop(ctx context.Context, t *task, by store.Stop) error {
	if by.ByTask != "" && (t.userStopped() || t.stop == nil && t.interrupting) {
		return nil
	}
	if by.ByTask != "" {
		t.interruptWhy = stopWord(by)
	} else if t.stop != nil && t.stop.ByTask != "" {
		t.interruptWhy = ""
	}
	return m.setStop(ctx, t, &by)
}

func (m *Manager) setStop(ctx context.Context, t *task, by *store.Stop) error {
	if err := m.opt.Store.SetStop(ctx, t.t.ID, *by); err != nil {
		return err
	}
	t.stop = by
	return nil
}

// unstop forgets who stopped t: it has something to do again. Until the stop is through it still counts. Caller holds
// t.mu.
func (m *Manager) unstop(ctx context.Context, t *task) error {
	if t.stop == nil || t.stopping() {
		return nil
	}
	if err := m.opt.Store.ClearStop(ctx, t.t.ID); err != nil {
		return err
	}
	t.stop, t.interruptWhy = nil, ""
	return nil
}

// stopped has t, whose turn was just ended by a stop, go on when whoever stopped it, or the user, has already said with
// what; otherwise what is queued waits. Caller holds t.mu.
func (m *Manager) stopped(ctx context.Context, t *task) error {
	next := t.next
	t.next = nil
	if t.deleting.Load() || m.closing.Load() {
		return m.pauseQueue(ctx, t)
	}
	wanted := t.stop != nil && t.stop.Wanted
	if len(next) == 0 && wanted {
		return m.takeUp(ctx, t)
	}
	if !wanted {
		if err := m.pauseQueue(ctx, t); err != nil {
			return err
		}
	}
	for _, id := range next {
		q, err := m.opt.Store.Queued(ctx, t.t.ID, id)
		if errors.Is(err, store.ErrNotFound) {
			continue // withdrawn
		}
		if err == nil {
			err = m.deliverQueued(ctx, t, q)
		}
		if err != nil {
			return err
		}
	}
	if wanted && !active(t) {
		return m.takeUp(ctx, t)
	}
	return nil
}

// takeUp has a task at rest take up its queue again, first what it was made for if it never got to that. Caller holds
// t.mu.
func (m *Manager) takeUp(ctx context.Context, t *task) error {
	t.paused = false
	if err := m.unstop(ctx, t); err != nil {
		return err
	}
	if t.firstPending {
		return m.beginFirst(ctx, t)
	}
	return m.advance(ctx, t)
}

// stillWanted has the tasks go on that riftd did not get to before it last stopped.
func (m *Manager) stillWanted(id string) {
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	if m.closing.Load() || t.t.Status != protocol.TaskInterrupted || t.stop == nil || !t.stop.Wanted {
		return
	}
	ctx := context.Background()
	err = m.restoreInit(ctx, t)
	if err == nil {
		err = m.takeUp(ctx, t)
	}
	if err != nil {
		log.Printf("task %s: go on after it was stopped: %v", id, err)
	}
}

// pass puts a message the user did not write in o's queue, has o start on it if it may, and says how it stands with it.
// held means that nothing comes of it before the user has o go on. who is the stop the sender would make; it is empty
// when no task sends this. Caller holds o.mu.
func (m *Manager) pass(ctx context.Context, o *task, who store.Stop, from protocol.MessageFrom, body string, images ...protocol.AttachmentRef) (text string, held bool, err error) {
	return m.passing(ctx, o, who, func() (string, error) { return m.place(ctx, o, nil, from, body, images) })
}

// passing is pass for what put adds to the queue. Caller holds o.mu.
func (m *Manager) passing(ctx context.Context, o *task, who store.Stop, put func() (string, error)) (text string, held bool, err error) {
	if err := m.restoreInit(ctx, o); err != nil {
		return "", false, err
	}
	if _, err := put(); err != nil {
		return "", false, err
	}
	if o.stopping() && o.stop == nil {
		// Nobody told it to: something else ends the turn, and that holds the queue, however it comes to rest.
		if err := m.emitQueue(ctx, o); err != nil {
			return "", false, err
		}
		return m.heldText(ctx, o, "它正在停下，原因："+orElse(o.interruptWhy, "不清楚")), true, nil
	}
	why, mine := "", o.stoppedBy(who)
	switch {
	case o.userStopped():
		why = "这是用户停下的"
	case o.t.CutOff != nil:
		// Before what it may do for the one who stopped it once: only the user has it go on.
		why = "它做到一半" + wasCut
	case mine && o.t.Status != protocol.TaskError:
	case o.stop != nil && (o.stopping() || o.t.Status == protocol.TaskInterrupted):
		why = "它是被任务「" + o.stop.Title + "」停下的"
	case o.t.Status == protocol.TaskInterrupted:
		why = "它现在停着，原因：" + orElse(o.t.LastError, "不清楚")
	case o.t.Status == protocol.TaskError:
		why = "它上一轮出错了，原因：" + orElse(o.t.LastError, "不清楚")
	case o.paused:
		why = "它排队的消息暂停着"
	}
	if why != "" {
		if c := o.t.CutOff; c != nil && !o.paused {
			// It is held by its having been cut off, so that having it go on lets this go too.
			next := *c
			next.HeldQueue = true
			if err := m.setCut(ctx, o, &next); err != nil {
				return "", false, err
			}
		}
		o.paused = true
		if err := m.emitQueue(ctx, o); err != nil {
			return "", false, err
		}
		return m.heldText(ctx, o, why), true, nil
	}
	if mine {
		o.paused = false
	}
	if err := m.emitQueue(ctx, o); err != nil {
		return "", false, err
	}
	switch {
	case o.stopping():
		if !m.wake(ctx, o) {
			break
		}
		by := *o.stop
		by.Wanted = true
		if err := m.setStop(ctx, o, &by); err != nil {
			return "", false, err
		}
		return "已经排队。它正在停下，停稳后会自己接着做，不用再发一遍。", false, nil
	case o.t.Status == protocol.TaskWaiting:
		return "已经排队。它在等用户处理，用户处理完、它做完这一轮才会看到。", false, nil
	case active(o):
		return "已经排队，它做完这一轮就会看到。", false, nil
	case o.firstPending && !mine:
		return "已经排队。它还没有开始，开始后做完第一轮才会看到。", false, nil
	case m.wake(ctx, o):
		q, err := m.opt.Store.Queue(ctx, o.t.ID)
		if err != nil {
			return "", false, err
		}
		text := "已送到，它开始处理了。"
		if o.firstPending {
			text = "已送到。它还没有开始过，会先做最初的要求，再看这一条。"
		} else if len(q) > 1 {
			text = fmt.Sprintf("已送到，它开始处理了。前面还有 %d 条没处理的，按顺序先做那些。", len(q)-1)
		}
		if err := m.takeUp(ctx, o); err != nil {
			return "", false, &UserError{"它没能开始：" + err.Error() + "。这条消息还排着，不用再发一遍"}
		}
		if w := m.opt.Works.WaitOf(o.t.ID); o.waitsPlace && w != nil {
			return "已经排队：" + (&heldError{m.placeWait(ctx, *w)}).Error() + "。轮到它就自动开始，不用再发一遍。", false, nil
		}
		return text, false, nil
	}
	return "已经排队。它连续自动处理了很多次，要等用户说话才会继续。", true, nil
}

// heldText says that o does not start on what was just queued, why, and what can be done about it. Caller holds o.mu.
func (m *Manager) heldText(ctx context.Context, o *task, why string) string {
	click := "继续"
	if o.firstPending && o.t.CutOff == nil {
		click = "重新运行初始化脚本"
	}
	text := "没有开始：" + why + "。要不要接着做得先问用户；用户同意的话，请他在那个任务里点“" + click + "”。这条消息已经存着，不用再发一遍"
	if q, err := m.opt.Store.Queue(ctx, o.t.ID); err == nil && len(q) > 1 {
		text += fmt.Sprintf("；现在一共排着 %d 条，会按顺序做", len(q))
	}
	return text + "。"
}

// heldNote tells an agent that reads about id what message_task would run into.
func (m *Manager) heldNote(ctx context.Context, id string) string {
	t, err := m.lock(id)
	if err != nil {
		return ""
	}
	defer t.mu.Unlock()
	out := ""
	if t.userStopped() && !active(t) {
		out = "这是用户停下的，要接着做先问用户\n"
	}
	if q, err := m.opt.Store.Queue(ctx, id); err == nil && len(q) > 0 {
		out += fmt.Sprintf("还有 %d 条消息排着没处理", len(q))
		if t.paused {
			out += "，暂停着"
		}
		out += "\n"
	}
	return out
}
