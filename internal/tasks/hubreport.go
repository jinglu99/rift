package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"rift/internal/protocol"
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
	var parent string
	var word protocol.MessageFrom
	if err == nil && m.atRest(t) {
		parent, word, err = m.report(ctx, t)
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
	if parent == "" {
		return
	}
	m.aside(ctx, parent, word)
	m.bringReported(m.cloneCtx, parent)
	p, err := m.lock(parent)
	if err != nil {
		return
	}
	defer p.mu.Unlock()
	if err := m.tell(ctx, p); err != nil {
		log.Printf("task %s: tell it what became of its work: %v", parent, err)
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

// report writes down what became of the work t was given and is finished with, and returns whom to tell. Caller holds
// t.mu.
func (m *Manager) report(ctx context.Context, t *task) (parent string, from protocol.MessageFrom, err error) {
	if t.kin.parent == "" {
		return "", from, nil
	}
	since, owed, err := m.opt.Store.OwesSince(ctx, t.t.ID)
	if err != nil || !owed {
		return "", from, err
	}
	from = protocol.MessageFrom{TaskID: t.t.ID, Title: t.t.Title, Kind: protocol.MessageDone}
	talk, err := m.opt.Store.ReportTalk(ctx, t.t.ID)
	if err != nil {
		return "", from, err
	}
	text := reportText(talk, since)
	more := false
	if t.t.Status == protocol.TaskIdle && !t.paused {
		q, err := m.opt.Store.Queue(ctx, t.t.ID)
		if err != nil {
			return "", from, err
		}
		more = len(q) > 0
	}
	from.Waits = t.backgroundRunning() && t.t.Status == protocol.TaskIdle
	from.More = more || from.Waits
	if text == "" && from.More && !from.Waits {
		// The next round will say something; keep owing and wait for it.
		return "", from, nil
	}
	switch t.t.Status {
	case protocol.TaskError:
		from.Kind, text = protocol.MessageFailed, "原因："+orElse(t.t.LastError, "不清楚")+"\n\n"+text
	case protocol.TaskInterrupted:
		from.Kind, text = protocol.MessageStopped, orElse(t.t.LastError, "用户停下了它")+"\n\n"+text
	default:
		if text == "" && from.Waits {
			text = "它还没有写结论，后台还在跑。"
		} else {
			text = orElse(text, "它没有写结论，用 read_task 看看它做了什么。")
		}
	}
	device, to := m.hears(t.kin)
	if device != "" {
		ok, err := m.opt.Store.ReportAway(ctx, "r_"+randHex(12), device, to, from, clippedShowing(text, reportLen), from.More)
		t.told = t.told || ok
		if ok && err == nil {
			m.pumps.Go(func() { m.sendOut(context.Background()) })
		}
		return "", from, err
	}
	ok, err := m.opt.Store.Report(ctx, to, from, clippedShowing(text, reportLen), from.More)
	t.told = t.told || ok
	if !ok || err != nil {
		return "", from, err
	}
	return to, from, nil
}

// reportText is everything the task's agent said since it began to owe this report, with the images and files it
// handed over that the words do not name. An empty since is from before the record was kept: only the last answer.
func reportText(talk []protocol.Event, since string) string {
	cut, _ := time.Parse(time.RFC3339Nano, since)
	var parts []string
	var refs []protocol.AttachmentRef
	var urls []string
	for _, ev := range talk {
		if since != "" && ev.TS != "" {
			if at, err := time.Parse(time.RFC3339Nano, ev.TS); err == nil && at.Before(cut) {
				continue
			}
		}
		if ev.ParentToolUseID != "" {
			continue
		}
		switch ev.Type {
		case protocol.EventAssistantText:
			if s := strings.TrimSpace(ev.Text); s != "" {
				parts = append(parts, s)
			}
			urls = append(urls, attachmentURL.FindAllString(ev.Text, -1)...)
			refs = append(refs, ev.Attachments...)
		case protocol.EventToolResult:
			urls = append(urls, attachmentURL.FindAllString(ev.Text, -1)...)
			refs = append(refs, ev.Attachments...)
		}
	}
	text := strings.Join(parts, "\n\n")
	if text == "" && since == "" {
		for i := len(talk) - 1; i >= 0; i-- {
			if talk[i].Type == protocol.EventAssistantText && strings.TrimSpace(talk[i].Text) != "" {
				text = talk[i].Text
				break
			}
		}
	}
	seen := map[string]bool{}
	add := func(url, name string) {
		id := strings.TrimPrefix(url, protocol.AttachmentURLPrefix)
		if id == "" || seen[id] || strings.Contains(text, url) {
			return
		}
		seen[id] = true
		if strings.TrimSpace(name) == "" {
			name = "图"
		}
		text += "\n\n![" + strings.NewReplacer("[", "（", "]", "）").Replace(name) + "](" + url + ")"
	}
	for _, url := range urls {
		add(url, "")
	}
	var files []string
	seenFile := map[string]bool{}
	for _, r := range refs {
		if r.Kind == protocol.AttachmentFile {
			if !seenFile[r.ID] {
				seenFile[r.ID] = true
				files = append(files, "- "+r.Name+"（"+protocol.AttachmentURLPrefix+r.ID+"）")
			}
			continue
		}
		add(protocol.AttachmentURLPrefix+r.ID, r.Name)
	}
	if len(files) > 0 {
		text += "\n\n## 附的文件\n" + strings.Join(files, "\n")
	}
	return strings.TrimSpace(text)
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
	if t.t.Status != protocol.TaskIdle || t.paused || t.userStopped() || t.firstPending || t.t.Archived {
		return nil
	}
	all, err := m.opt.Store.Reports(ctx, t.t.ID)
	if err != nil || len(all) == 0 {
		return err
	}
	if !m.wake(ctx, t) {
		return nil
	}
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
			word = "还没做完，后台还在跑"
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
	owed, err := m.opt.Store.Owed(ctx)
	if err != nil {
		return err
	}
	waiting, err := m.opt.Store.ReportedTo(ctx)
	if err != nil {
		return err
	}
	for _, id := range append(owed, waiting...) {
		m.rested(id)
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
	stops, err := m.opt.Store.Stops(ctx)
	if err != nil {
		return err
	}
	for id, by := range stops {
		if by.Wanted {
			m.pumps.Go(func() { m.stillWanted(id) })
		}
	}
	// Another device may have taken over from a boss here just before.
	m.pumps.Go(func() { m.replaced(context.Background()) })
	return nil
}
