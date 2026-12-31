package tasks

import (
	"context"
	"log"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"rift/internal/protocol"
)

// What a boss says of a piece of work shows the words of the user that led to it (decision 0257). Which those are is
// written down as the work is given away, in the boss's own conversation. No agent gets to see or say any of it.

// askedLen bounds, in characters, what is kept of a message of the user.
const askedLen = 4000

// asked keeps which messages of the user the turn is about, now that ev began it or, with into, was said into it.
// Caller holds t.mu.
func (t *task) asked(ev protocol.Event, into bool) {
	if ev.Resumed {
		return
	}
	at := t.t.LastSeq
	if !into {
		t.turnFrom = at
	}
	if !byUser(ev.From) {
		t.asks, t.given = nil, false
		return
	}
	// What was given away before came from what was said before.
	if !into || t.given {
		t.asks, t.given = nil, false
	}
	t.asks = append(slices.Clone(t.asks), wordsOf(ev, at, t.t.UpdatedAt))
}

// askedAgain is asked for a turn that goes on after it was cut off; msg is what it was about. Caller holds t.mu.
func (t *task) askedAgain(msg protocol.Event) {
	t.asks, t.given, t.turnFrom = nil, false, msg.Seq
	if msg.Seq > 0 && byUser(msg.From) {
		t.asks = []protocol.AskedWords{wordsOf(msg, msg.Seq, msg.TS)}
	}
}

func wordsOf(ev protocol.Event, seq int64, ts string) protocol.AskedWords {
	text, pastes := protocol.SplitMessage(ev.Text)
	if text = strings.TrimSpace(text); text == "" {
		var has []string
		if len(pastes) > 0 {
			has = append(has, "粘贴的文本")
		}
		for _, a := range ev.Attachments {
			kind := "附件"
			if a.Kind == protocol.AttachmentImage {
				kind = "图片"
			}
			has = append(has, kind+"："+a.Name)
		}
		text = strings.Join(has, "\n")
	}
	w := protocol.AskedWords{Seq: seq, TS: ts, Text: text}
	if n := utf8.RuneCountInString(text); n > askedLen {
		w.Text, w.Chars = string([]rune(text)[:askedLen]), n
	}
	return w
}

// noteAsked writes down that words led to what t's agent just gave away with req, or without any that nobody asked for it;
// out is what it was told of that.
func (m *Manager) noteAsked(ctx context.Context, t *task, words []protocol.AskedWords, req protocol.AgentHubRequest, out string) {
	a := protocol.AskedFor{TaskID: req.TaskID, Words: words}
	if req.Action == protocol.HubStart {
		if got := handed.FindStringSubmatch(out); got != nil {
			a.TaskID = got[1]
		} else {
			// It begins once the user approves, or once there is room.
			a.TodoID = req.TodoID
			if got := queued.FindStringSubmatch(out); got != nil {
				a.TodoID = got[1]
			}
		}
	}
	if a.TaskID == "" && a.TodoID == "" || t.lock() != nil {
		return
	}
	defer t.mu.Unlock()
	if len(words) > 0 && len(t.asks) > 0 && t.asks[0].Seq == words[0].Seq {
		// More may have been said meanwhile: that has yet to lead to anything.
		if t.asks = t.asks[len(words):]; len(t.asks) == 0 {
			t.asks, t.given = words, true
		}
	}
	if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventAsked, Asked: []protocol.AskedFor{a}}); err != nil {
		log.Printf("task %s: note what the user asked for: %v", t.t.ID, err)
	}
}

// isResult is whether f tells what became of work given away.
func isResult(f protocol.MessageFrom) bool {
	switch f.Kind {
	case protocol.MessageDone, protocol.MessageFailed, protocol.MessageStopped, protocol.MessageCut:
		return true
	}
	return false
}

func resultsIn(from []protocol.MessageFrom) []string {
	var ids []string
	for _, f := range from {
		if isResult(f) {
			ids = append(ids, f.TaskID)
		}
	}
	return ids
}

var (
	headingLine = regexp.MustCompile(`(?m)^ {0,3}#{1,6}[ \t].*$`)
	taskNamed   = regexp.MustCompile(`rift-task:([\w-]+)`)
)

// askedAbout is askedFor for the tasks that the headings of what t's boss says name. What the user said in this very
// turn is right above, so it is left out. Caller holds t.mu.
func (m *Manager) askedAbout(ctx context.Context, t *task, text string) []protocol.AskedFor {
	var ids []string
	for _, h := range headingLine.FindAllString(text, -1) {
		for _, id := range taskNamed.FindAllStringSubmatch(h, -1) {
			ids = append(ids, id[1])
		}
	}
	return slices.DeleteFunc(m.askedFor(ctx, t, ids), func(a protocol.AskedFor) bool {
		return len(a.Words) > 0 && !slices.ContainsFunc(a.Words, func(w protocol.AskedWords) bool { return w.ChatID != "" || w.Seq < t.turnFrom })
	})
}

// askedFor is what the user said that led to what each of the tasks did last; nil when nothing is known of any of them.
// Caller holds t.mu, where t is the boss that tells of them.
// from is the word on them that t is about to be told, if that is it.
func (m *Manager) askedFor(ctx context.Context, t *task, ids []string, from ...protocol.MessageFrom) []protocol.AskedFor {
	var out []protocol.AskedFor
	known := false
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			continue
		}
		by := ""
		for _, f := range from {
			if f.TaskID == id && isResult(f) {
				by = f.AskedBy
			}
		}
		words, err := m.wordsFor(ctx, t, id, by)
		if err != nil {
			log.Printf("task %s: look for what the user asked of %s: %v", t.t.ID, id, err)
		}
		known = known || len(words) > 0
		out = append(out, protocol.AskedFor{TaskID: id, Words: words})
	}
	if !known {
		return nil
	}
	return out
}

// wordsFor looks in the conversation by, for which t stands in, or else in t's own.
func (m *Manager) wordsFor(ctx context.Context, t *task, id, by string) (words []protocol.AskedWords, err error) {
	if by == "" {
		if words, by, err = m.wordsIn(ctx, t.t.ID, id); err != nil || len(words) > 0 {
			return words, err
		}
	}
	if by == "" {
		// Another conversation with the boss may have given it away: one beside this, or the one before.
		k, ok := m.kinship(id)
		if !ok || k.parent == "" || k.parent == t.t.ID || k.parentDevice != "" {
			return nil, nil
		}
		by = k.parent
	}
	if p, ok := m.kinship(by); !ok || !p.bossy() || p.category != t.kin.category {
		return nil, nil
	}
	chat, err := m.opt.Store.Task(ctx, by)
	if err != nil {
		return nil, err
	}
	words, _, err = m.wordsIn(ctx, chat.ID, id)
	for i := range words {
		words[i].ChatID, words[i].Chat = chat.ID, chat.Title
	}
	return words, err
}

// askedNoted is whether it was written down who wanted the work f tells of, in chat or in the conversation that gave it
// away: only then does it say something that no words of the user are known.
func (m *Manager) askedNoted(ctx context.Context, chat string, f protocol.MessageFrom) (bool, error) {
	chats := []string{chat}
	if k, ok := m.kinship(f.TaskID); ok && k.parent != "" && k.parent != chat && k.parentDevice == "" {
		chats = append(chats, k.parent)
	}
	if f.AskedBy != "" {
		// Who had asked for it is another one, which may have words this one has not.
		return false, nil
	}
	for _, c := range chats {
		if noted, err := m.notedIn(ctx, c, f.TaskID); err != nil || noted {
			return noted, err
		}
	}
	return false, nil
}

// notedIn is whether chat says of the task or the thing id what words led to it, if any.
func (m *Manager) notedIn(ctx context.Context, chat, id string) (bool, error) {
	evs, err := m.opt.Store.AskedOf(ctx, chat, id)
	return slices.ContainsFunc(evs, func(ev protocol.Event) bool {
		return ev.Type == protocol.EventAsked && slices.ContainsFunc(ev.Asked, func(a protocol.AskedFor) bool { return a.TaskID == id || a.TodoID == id })
	}), err
}

// wordsIn is what the user said in the conversation chat for the task id since it last reported there, or before that
// when they said nothing more. When that last report was of what another conversation had asked for, there are none, and
// by is that.
func (m *Manager) wordsIn(ctx context.Context, chat, id string) (words []protocol.AskedWords, by string, err error) {
	evs, err := m.opt.Store.AskedOf(ctx, chat, id)
	if err != nil {
		return nil, "", err
	}
	names := []string{id}
	for _, ev := range slices.Clone(evs) {
		for _, f := range ev.From {
			if f.Answer == nil || f.Answer.TaskID != id || slices.Contains(names, f.Answer.ID) {
				continue
			}
			names = append(names, f.Answer.ID)
			more, err := m.opt.Store.AskedOf(ctx, chat, f.Answer.ID)
			if err != nil {
				return nil, "", err
			}
			evs = append(evs, more...)
		}
	}
	slices.SortFunc(evs, func(a, b protocol.Event) int { return int(a.Seq - b.Seq) })
	told := false
	for _, ev := range evs {
		if ev.Type != protocol.EventAsked {
			for _, f := range ev.From {
				if f.TaskID == id && isResult(f) {
					told, by = true, f.AskedBy
				}
			}
			continue
		}
		for _, a := range ev.Asked {
			if !slices.Contains(names, a.TaskID) && !slices.Contains(names, a.TodoID) {
				continue
			}
			if told {
				words, told, by = nil, false, ""
			}
			for _, w := range a.Words {
				if !slices.ContainsFunc(words, func(o protocol.AskedWords) bool { return o.Seq == w.Seq }) {
					words = append(words, w)
				}
			}
		}
	}
	if by != "" {
		return nil, by, nil
	}
	return words, "", nil
}
