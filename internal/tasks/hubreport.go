package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	// reportLen bounds, in characters, what one report takes over of an answer.
	reportLen = 20000
	// saidLen bounds the user's words with what they quoted, which goes along whole.
	saidLen = 60_000
	// reportsLen bounds all that one message carries.
	reportsLen = 60000
)

// rested has id looked at once it has come to rest: it may owe word on its work, or have word of others waiting.
func (m *Manager) rested(id string) {
	if !m.ready.Load() || m.closing.Load() {
		return
	}
	m.pumps.Go(func() { m.settle(context.Background(), id) })
}

func (m *Manager) settle(ctx context.Context, id string) {
	if m.closing.Load() {
		return
	}
	m.bringReported(m.cloneCtx, id)
	t, err := m.lock(id)
	if err != nil {
		return
	}
	done, err := m.finished(ctx, t)
	var told []store.Copy
	if err == nil && m.atRest(t) {
		told, err = m.report(ctx, t, false)
	}
	if err == nil && done {
		err = m.todoRests(ctx, t)
	}
	if err == nil {
		err = m.tell(ctx, t)
	}
	boss := t.kin.bossy()
	cut := t.t.CutOff != nil && !active(t)
	if cut && err == nil {
		err = m.owesCut(ctx, t)
	}
	t.mu.Unlock()
	if done || cut {
		m.letGo(ctx, id)
	}
	if done && boss {
		m.handOver(ctx, id)
	}
	if done && err == nil {
		err = m.showOnlyRead(ctx, id)
	}
	if err != nil {
		log.Printf("task %s: pass on what became of its work: %v", id, err)
	}
	for _, c := range told {
		m.hearOf(ctx, c)
	}
}

// atRest is whether t has come to rest and may report now, even with more work to come in the background or the queue.
// Caller holds t.mu.
func (m *Manager) atRest(t *task) bool {
	return !active(t) && t.t.CutOff == nil && !(t.firstPending && t.t.Status == protocol.TaskIdle)
}

// finished is whether t is really done with what it was at, with nothing going on in the background and nothing left to
// start on. Caller holds t.mu.
func (m *Manager) finished(ctx context.Context, t *task) (bool, error) {
	// What was cut off is not done: the user decides whether it goes on.
	if !m.atRest(t) || t.backgroundRunning() {
		return false, nil
	}
	if t.t.Status == protocol.TaskIdle && !t.paused {
		q, err := m.opt.Store.Queue(ctx, t.t.ID)
		return err == nil && len(q) == 0, err
	}
	return true, nil
}

// report writes down what became of the work t was given and is finished with, for everyone who asked for it, and returns
// what is for conversations here. With next it is about to be at something for others. Caller holds t.mu.
func (m *Manager) report(ctx context.Context, t *task, next bool) ([]store.Copy, error) {
	if t.kin.parent == "" {
		return nil, nil
	}
	since, owed, err := m.opt.Store.OwesSince(ctx, t.t.ID)
	if err != nil || !owed {
		return nil, err
	}
	from := protocol.MessageFrom{TaskID: t.t.ID, Title: m.boardTitle(ctx, t.t), Kind: protocol.MessageDone}
	talk, err := m.opt.Store.ReportTalk(ctx, t.t.ID)
	if err != nil {
		return nil, err
	}
	text := reportText(talk, since)
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	if err != nil {
		return nil, err
	}
	goesOn := next || t.t.Status == protocol.TaskIdle && !t.paused
	from.Waits = t.backgroundRunning() && t.t.Status == protocol.TaskIdle
	more := goesOn && len(q) > 0 || from.Waits
	if text == "" && (from.Waits || more && !next) {
		// Nothing new to tell, and more is to come: it goes on owing.
		return nil, nil
	}
	switch t.t.Status {
	case protocol.TaskError:
		from.Kind, text = protocol.MessageFailed, "原因："+orElse(t.t.LastError, "不清楚")+"\n\n"+text
	case protocol.TaskInterrupted:
		from.Kind, text = protocol.MessageStopped, t.whyStopped()+"\n\n"+text
	default:
		text = orElse(text, "它没有写新的结论，用 read_task 看看它做了什么。")
	}
	to, err := m.hearers(ctx, t, !goesOn)
	if err != nil {
		return nil, err
	}
	copies := copiesFor(to, "r_"+randHex(12), from, clippedShowing(text, reportLen))
	for i, h := range to {
		// What others have queued is not for this one to wait for.
		copies[i].From.More = from.Waits || goesOn && slices.ContainsFunc(q, func(x protocol.QueuedMessage) bool {
			by := t.askersIn(x.From)
			return len(by) == 0 || slices.Contains(by, h.Asker)
		})
	}
	ok, err := m.opt.Store.Report(ctx, t.t.ID, more, copies...)
	if err != nil {
		return nil, err
	}
	t.told = t.told || ok
	if t.askers = nil; from.Waits {
		for _, h := range to {
			t.askers = append(t.askers, h.Asker)
		}
	}
	if !ok {
		return nil, nil
	}
	return m.sendAll(copies), nil
}

// boardTitle is what the board calls the work of t, which is how the user knows it, or else its own title.
func (m *Manager) boardTitle(ctx context.Context, t protocol.Task) string {
	if todo, err := m.opt.Store.TodoOf(ctx, t.ID); err == nil {
		return orElse(todo.Title, t.Title)
	}
	return t.Title
}

// reportText is all the agent said since it began to owe this report, with the images it handed over and did not show in
// its words. What it only looked at itself stays out (decision 0225). An empty since is from before that was kept: then
// it is the last answer alone, not the whole conversation.
func reportText(talk []protocol.Event, since string) string {
	cut, _ := time.Parse(time.RFC3339Nano, since)
	var parts, images []string
	sends := map[string]bool{}
	for _, ev := range visibleEvents(talk) {
		if at, err := time.Parse(time.RFC3339Nano, ev.TS); err == nil && at.Before(cut) {
			continue
		}
		switch ev.Type {
		case protocol.EventAssistantText:
			if s := strings.TrimSpace(ev.Text); s != "" {
				parts = append(parts, s)
			}
		case protocol.EventToolCall:
			sends[ev.ToolUseID] = ev.Tool == policy.SendImage
		case protocol.EventToolResult:
			if img := shownImage.FindString(ev.Text); img != "" && sends[ev.ToolUseID] && !ev.IsError {
				images = append(images, img)
			}
		}
	}
	if since == "" && len(parts) > 0 {
		parts, images = parts[len(parts)-1:], nil
	}
	text := conclusionFirst(parts)
	for _, img := range images {
		if !strings.Contains(text, imagesIn(img)[0]) {
			text += "\n\n" + img
		}
	}
	return strings.TrimSpace(text)
}

// conclusionFirst puts together what an agent said, one after the other, or when that is long with what it came to first:
// that is what has to be read, and what is cut is cut from the end.
func conclusionFirst(parts []string) string {
	all := strings.Join(parts, "\n\n")
	if utf8.RuneCountInString(all) <= gistOver || len(parts) < 2 {
		return all
	}
	// A last word such as "that has ended as well" is not all it came to.
	last, n := len(parts)-1, utf8.RuneCountInString(parts[len(parts)-1])
	for last > 0 && n < 300 {
		last--
		n += utf8.RuneCountInString(parts[last])
	}
	if last == 0 {
		return all
	}
	return strings.Join(parts[last:], "\n\n") + "\n\n" + saidBefore + "\n\n" + strings.Join(parts[:last], "\n\n")
}

func orElse(s, other string) string {
	if strings.TrimSpace(s) == "" {
		return other
	}
	return s
}

var kindWords = map[protocol.MessageKind]string{
	protocol.MessageDone: "这一轮做完了", protocol.MessageFailed: "出错了", protocol.MessageStopped: "被停下了", protocol.MessageGone: "被删除了",
	protocol.MessageCut: "被打断了，等用户决定",
}

// tell wakes t with the reports waiting for it, all in one message. While it works, waits for the user or was stopped
// by them, they wait: the next time it comes to rest looks again. Caller holds t.mu.
func (m *Manager) tell(ctx context.Context, t *task) error {
	well := t.t.Status == protocol.TaskIdle && (!t.paused || t.overdue && t.kin.bossy())
	if !well && !m.hearsOn(t) || t.userStopped() || t.firstPending || t.t.Archived {
		return nil
	}
	all, err := m.opt.Store.Reports(ctx, t.t.ID)
	if err != nil {
		return err
	}
	if t.inVain() {
		// Whatever it is woken for, it would hear of the loss as well and most likely begin that again.
		if well {
			return m.holdLost(ctx, t)
		}
		return m.hearsNot(ctx, t)
	}
	if len(all) == 0 {
		if well && len(t.lost) > 0 {
			return m.tellLost(ctx, t)
		}
		return m.hearsNot(ctx, t)
	}
	if !well {
		if ok, err := m.mayHearOn(ctx, t); err != nil || !ok {
			return err
		}
	}
	if !m.wake(ctx, t) {
		return errors.Join(m.hearsNot(ctx, t), m.holdLost(ctx, t))
	}
	if !well {
		t.retries++
	}
	t.paused = false
	if bossWord(all[0].From.Kind) {
		return m.tellOfBoss(ctx, t, all[0])
	}
	if all[0].From.Answer != nil {
		return m.tellOfAnswers(ctx, t, all)
	}
	var b strings.Builder
	b.WriteString("【来自 Rift，不是用户说的】你派出的任务有结果了。\n")
	var from []protocol.MessageFrom
	at := map[string]int{}
	last, used := int64(0), 0
	for _, r := range all {
		if used += len([]rune(r.Text)); used > reportsLen && len(from) > 0 || bossWord(r.From.Kind) || r.From.Answer != nil {
			break
		}
		where := ""
		if r.From.DeviceID != "" {
			where = "，在「" + m.deviceName(r.From.DeviceID) + "」上"
		}
		word := kindWords[r.From.Kind]
		if r.From.Waits {
			word = stillAtIt
		}
		fmt.Fprintf(&b, "\n## 「%s」（%s%s）%s\n%s\n", r.From.Title, r.From.TaskID, where, word, m.pointed(ctx, t.t.ID, strings.TrimSpace(r.Text)))
		if i, ok := at[r.From.TaskID]; ok {
			from[i] = r.From
		} else {
			at[r.From.TaskID] = len(from)
			from = append(from, r.From)
		}
		last = r.Seq
	}
	b.WriteString("\n" + notOrders)
	if err := m.opt.Store.QueueReports(ctx, t.t.ID, last, "q_"+randHex(8), b.String(), from); err != nil {
		return err
	}
	return errors.Join(m.emitQueue(ctx, t), m.advance(ctx, t))
}

// wake counts one more time that t goes on without a word from the user; false means it has to wait for one. Caller
// holds t.mu.
func (m *Manager) wake(ctx context.Context, t *task) bool {
	if t.wakes >= maxWakes {
		if t.wakes == maxWakes {
			t.wakes++
			_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: fmt.Sprintf("已经连续自动处理了 %d 次，先停下来。你说句话，它就接着做。", maxWakes)})
		}
		return false
	}
	t.wakes++
	return true
}

// backgroundEnded looks again a moment after the last background step of a resting task ended: its agent often has
// something to say about that first.
func (m *Manager) backgroundEnded(t *task) {
	if t.kin.parent == "" || active(t) || t.backgroundRunning() {
		return
	}
	id := t.t.ID
	time.AfterFunc(m.opt.ReportDelay, func() { m.rested(id) })
}

// catchUp passes on what riftd did not get to before it last stopped.
func (m *Manager) catchUp(ctx context.Context) error {
	m.forgetBosses()
	stops, err := m.opt.Store.Stops(ctx)
	if err != nil {
		return err
	}
	owed, err := m.opt.Store.Owed(ctx)
	if err != nil {
		return err
	}
	waiting, err := m.opt.Store.ReportedTo(ctx)
	if err != nil {
		return err
	}
	for _, id := range append(owed, waiting...) {
		if !stops[id].Wanted {
			m.rested(id)
		}
	}
	if err := m.answeredBefore(ctx); err != nil {
		return err
	}
	// What was at rest before riftd knew where that belongs, or as it stopped.
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	for _, t := range open {
		m.lookAgain(ctx, t)
	}
	for id, by := range stops {
		if by.Wanted {
			m.pumps.Go(func() {
				m.stillWanted(id)
				// Only what did not go on is at rest and has something to report.
				m.rested(id)
			})
		}
	}
	// Another device may have taken over from a boss here just before.
	m.pumps.Go(func() { m.replaced(context.Background()) })
	return nil
}
