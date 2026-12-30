package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	titleTimeout = time.Minute
	// titleTurns is how many of the latest turns a title is found from, besides the first message.
	titleTurns     = 3
	maxTitlePart   = 1000
	maxTitlePaste  = 200
	maxAutoTitle   = 60
	maxTitleAnswer = 100
)

// titleDue says whether the title is looked at again after this many turns.
func titleDue(turns int) bool { return turns == 1 || turns%10 == 3 }

// autoTitle has the agent name the task beside its work, unless the user has named it (decision 0193): after the first
// message, and with turnDone after the turns titleDue says. Caller holds t.mu.
func (m *Manager) autoTitle(t *task, sess agent.Session, turnDone bool) {
	titler, ok := sess.(agent.Titler)
	// A boss goes by the name the user gave it.
	if !ok || t.kin.role == protocol.RoleBoss {
		return
	}
	id, upTo := t.t.ID, t.t.LastSeq
	m.pumps.Go(func() {
		// One at a time and in order: a first turn may end before the title of its message is there.
		t.titling.Lock()
		defer t.titling.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), titleTimeout)
		defer cancel()
		if err := m.retitle(ctx, t, sess, titler, upTo, turnDone); err != nil &&
			!errors.Is(err, agent.ErrNoAnswer) && !errors.Is(err, agent.ErrClosed) && !errors.Is(err, ErrNotFound) {
			log.Printf("task %s: find a title: %v", id, err)
		}
	})
}

func (m *Manager) retitle(ctx context.Context, t *task, sess agent.Session, titler agent.Titler, upTo int64, turnDone bool) error {
	if err := t.lock(); err != nil {
		return err
	}
	id, kind, now := t.t.ID, t.t.Agent, t.t.Title
	t.mu.Unlock()
	if renamed, err := m.opt.Store.Renamed(ctx, id); err != nil || renamed {
		return err
	}
	talk, err := m.opt.Store.Talk(ctx, id)
	if err != nil {
		return err
	}
	ended, later := 0, false
	for _, ev := range talk {
		if ev.Type == protocol.EventTurnDone && ev.ParentToolUseID == "" {
			if ev.Seq <= upTo {
				ended++
			} else {
				later = true
			}
		}
	}
	untitled := now == firstTitle(talk)
	switch {
	case !turnDone:
		// A fork has turns already, agy names a new conversation by itself, and a turn that has ended since says more
		// than its message.
		if ended > 0 || later || kind == protocol.AgentAntigravity {
			return nil
		}
	case !titleDue(ended):
		return nil
	case ended == 1 && kind == protocol.AgentAntigravity && !untitled:
		return nil
	}
	if untitled {
		now = ""
	}
	found, err := titler.Title(ctx, titleContent(now, talk))
	if err != nil {
		return err
	}
	if err := t.lock(); err != nil {
		return err
	}
	defer t.mu.Unlock()
	// A rewind took the process off the task, and with it what the title was found from.
	if t.sess != sess {
		return nil
	}
	return m.setAutoTitle(context.Background(), t, found)
}

// pushedTitle takes a title the agent found by itself, while the task still goes by its first message: agy says its
// first one again when it resumes a conversation. Caller holds t.mu.
func (m *Manager) pushedTitle(ctx context.Context, t *task, title string) error {
	// One that goes on for another agent names what it was told of the conversation, not the conversation.
	if switches, err := m.opt.Store.Switches(ctx, t.t.ID); err != nil || len(switches) > 0 {
		return err
	}
	talk, err := m.opt.Store.Talk(ctx, t.t.ID)
	if err != nil {
		return err
	}
	if t.t.Title != firstTitle(talk) || hasHan(t.t.Title) && !hasHan(title) {
		return nil
	}
	return m.setAutoTitle(ctx, t, title)
}

// setAutoTitle writes no event: one would make a task the user has looked at look new, and a title event is what says
// that the user named the task. Caller holds t.mu.
func (m *Manager) setAutoTitle(ctx context.Context, t *task, title string) error {
	title = cleanTitle(m.hide(title))
	if title == "" || title == t.t.Title {
		return nil
	}
	if renamed, err := m.opt.Store.Renamed(ctx, t.t.ID); err != nil || renamed {
		return err
	}
	saved, err := m.opt.Store.SetTitle(ctx, t.t.ID, title)
	if err != nil {
		return err
	}
	m.stored(t, saved)
	return nil
}

// firstTitle is the title a task gets from its first message.
func firstTitle(talk []protocol.Event) string {
	for _, ev := range talk {
		if ev.Type != protocol.EventUserMessage {
			continue
		}
		files := make([]store.AttachmentRecord, len(ev.Attachments))
		for i, a := range ev.Attachments {
			files[i] = store.AttachmentRecord{Name: a.Name, Kind: a.Kind}
		}
		return taskTitle(ev.Text, files)
	}
	return ""
}

// titleContent is what a title is found from: the title now, if it is worth keeping, the first message, and the latest
// turns with the last thing the agent said in each.
func titleContent(now string, talk []protocol.Event) string {
	type turn struct {
		asked  []string
		answer string
	}
	turns := []turn{{}}
	for _, ev := range visibleEvents(talk) {
		last := &turns[len(turns)-1]
		switch {
		case ev.ParentToolUseID != "":
		case ev.Type == protocol.EventUserMessage:
			last.asked = append(last.asked, "用户："+saidByUser(ev))
		case ev.Type == protocol.EventAssistantText:
			last.answer = "助手：" + clip(ev.Text, maxTitlePart)
		case ev.Type == protocol.EventTurnDone:
			turns = append(turns, turn{})
		}
	}
	if last := turns[len(turns)-1]; len(last.asked) == 0 && last.answer == "" {
		turns = turns[:len(turns)-1]
	}
	var lines []string
	if now != "" {
		lines = append(lines, fmt.Sprintf("（这段对话现在的标题是「%s」。如果它已经具体说出了这段对话在做什么，就原样返回；如果太笼统、单看标题认不出是哪段对话，或者主题已经变了，就起新的。）\n", now))
	}
	from := max(0, len(turns)-titleTurns)
	if from > 0 && len(turns[0].asked) > 0 {
		lines = append(lines, turns[0].asked[0])
	}
	for _, x := range turns[from:] {
		lines = append(lines, x.asked...)
		if x.answer != "" {
			lines = append(lines, x.answer)
		}
	}
	return strings.Join(lines, "\n")
}

func saidByUser(ev protocol.Event) string {
	text, pastes := protocol.SplitMessage(ev.Text)
	parts := []string{clip(text, maxTitlePart)}
	if len(pastes) > 0 {
		parts = append(parts, "（粘贴的文本："+clip(strings.TrimSpace(pastes[0]), maxTitlePaste)+"）")
	}
	for _, a := range ev.Attachments {
		parts = append(parts, "（附件："+a.Name+"）")
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// cleanTitle makes a title of what an agent answered; "" when that is none.
func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for _, q := range []string{"「」", "“”", "《》", `""`, "``"} {
		r := []rune(q)
		if in, ok := strings.CutPrefix(s, string(r[0])); ok {
			if in, ok := strings.CutSuffix(in, string(r[1])); ok {
				s = strings.TrimSpace(in)
			}
		}
	}
	// agy tells about a failed request in an answer that begins like this.
	if strings.HasPrefix(s, "⚠") || utf8.RuneCountInString(s) > maxTitleAnswer {
		return ""
	}
	if utf8.RuneCountInString(s) > maxAutoTitle {
		return string([]rune(s)[:maxAutoTitle-1]) + "…"
	}
	return s
}

func hasHan(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) })
}
