package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"slices"
	"strings"
	"unicode"

	"rift/internal/envrun"
	"rift/internal/protocol"
)

// stars stand where a key was.
func stars(string) string { return "***" }

// stream is a text that comes in pieces: one kind of delta of the agent or of one of its sub-agents.
type stream struct {
	kind   protocol.EventType
	parent string
}

// hidden are the keys kept on this device, read anew each time: one may just have been saved.
func (m *Manager) hidden() envrun.Hidden {
	if m.opt.Keys == nil {
		return nil
	}
	keys, err := m.opt.Keys()
	if err == nil {
		m.keysUnread.Store(false)
	} else if !m.keysUnread.Swap(true) {
		log.Printf("tasks: not every key is kept out of conversations, as some cannot be read: %v", err)
	}
	return envrun.Hide(keys, telling)
}

// telling is whether a key looks like nothing people write otherwise. A conversation has all kinds of text, and one that
// calls a word a key hides it everywhere and warns of nothing: "production", a date, or the first line of any PEM file.
func telling(s string, line bool) bool {
	const long = 16
	if line {
		return len(s) >= long && !strings.ContainsAny(s, " \t")
	}
	var lower, upper, digit, sign int
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			digit = 1
		case unicode.IsUpper(r):
			upper = 1
		case unicode.IsLetter(r):
			lower = 1
		default:
			sign = 1
		}
	}
	return len(s) >= long || digit == 1 && lower+upper > 0 || lower+upper+digit+sign >= 3
}

// hide is text as others may see it.
func (m *Manager) hide(text string) string {
	out, _, _ := m.hidden().Replace([]byte(text), true, stars)
	return string(out)
}

// hideFrom is hide for what t's agent said outside its conversation; that says so when there was a key in it.
func (m *Manager) hideFrom(t *task, text string) string {
	out, _, found := m.hidden().Replace([]byte(text), true, stars)
	if len(found) == 0 || t.lock() != nil {
		return string(out)
	}
	defer t.mu.Unlock()
	if err := m.warn(context.Background(), t, found); err != nil {
		log.Printf("task %s: %v", t.t.ID, err)
	}
	return string(out)
}

// hideRequest is what an agent sends to other tasks and the board, without keys.
func (m *Manager) hideRequest(req protocol.AgentHubRequest) protocol.AgentHubRequest {
	h := m.hidden()
	if len(h) == 0 {
		return req
	}
	var b bytes.Buffer
	// Escaped for HTML, a key with an & in it would not be found.
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(req) != nil {
		return req
	}
	out, _, found := h.Replace(b.Bytes(), true, stars)
	var clean protocol.AgentHubRequest
	if len(found) == 0 || json.Unmarshal(out, &clean) != nil {
		return req
	}
	return clean
}

// warn tells the user once per task and key that it has been in the conversation. Hiding it does not undo that: whoever
// runs the model has it. Caller holds t.mu.
func (m *Manager) warn(ctx context.Context, t *task, found []string) error {
	for _, name := range found {
		if t.warned[name] {
			continue
		}
		if t.warned == nil {
			t.warned = map[string]bool{}
		}
		t.warned[name] = true
		if err := m.record(ctx, t, protocol.Event{Type: protocol.EventNotice,
			Text: name + "出现在对话里，已经换成星号。模型供应商可能已经收到了它，建议尽快换一个新的，再把旧的作废"}); err != nil {
			return err
		}
	}
	return nil
}

// byTheUser is whether ev repeats what the user wrote: they put a key there on purpose, and get their words back to
// change or send them again.
func byTheUser(ev protocol.Event) bool {
	switch ev.Type {
	case protocol.EventUserMessage:
		return byUser(ev.From)
	case protocol.EventInitScriptStart, protocol.EventRewound, protocol.EventPermissionResolved, protocol.EventTitle:
		return true
	}
	return false
}

// veil is what to record for ev, without the keys kept here, and which there were. A piece of a text is held back as far
// as it may be the beginning of one, until the next piece or the end of that text. Caller holds t.mu.
func (m *Manager) veil(t *task, ev protocol.Event) (evs []protocol.Event, found []string) {
	if byTheUser(ev) {
		return []protocol.Event{ev}, nil
	}
	h := m.hidden()
	switch ev.Type {
	case protocol.EventTextDelta, protocol.EventThinkingDelta, protocol.EventInitScriptOutput:
		s := stream{ev.Type, ev.ParentToolUseID}
		out, rest, found := h.Replace(append(t.held[s], ev.Text...), false, stars)
		if delete(t.held, s); len(rest) > 0 {
			if t.held == nil {
				t.held = map[stream][]byte{}
			}
			t.held[s] = slices.Clone(rest)
		}
		if len(out) == 0 && ev.Text != "" {
			return nil, found
		}
		ev.Text = string(out)
		return []protocol.Event{ev}, found
	}
	evs = t.letGo(ev, h)
	if len(h) == 0 {
		return append(evs, ev), nil
	}
	clean := func(s string) string {
		out, _, in := h.Replace([]byte(s), true, stars)
		for _, name := range in {
			if !slices.Contains(found, name) {
				found = append(found, name)
			}
		}
		if len(in) == 0 {
			return s
		}
		return string(out)
	}
	ev.Text = clean(ev.Text)
	if len(ev.Queue) > 0 {
		ev.Queue = slices.Clone(ev.Queue)
		for i, q := range ev.Queue {
			if !byUser(q.From) {
				ev.Queue[i].Text = clean(q.Text)
			}
		}
	}
	if len(ev.Raw) > 0 {
		ev.Raw = json.RawMessage(clean(string(ev.Raw)))
	}
	if len(ev.Input) > 0 {
		// The task goes on with the input as it is; only the record is without the key.
		ev.Input = cleaned(ev.Input, clean).(map[string]any)
	}
	if clean(ev.SuggestedPrefix) != ev.SuggestedPrefix {
		ev.SuggestedPrefix = ""
	}
	return append(evs, ev), found
}

// letGo is what was held back of the texts that end with ev. A whole text repeats its pieces, so nothing is left of
// them then. Caller holds t.mu.
func (t *task) letGo(ev protocol.Event, h envrun.Hidden) []protocol.Event {
	if len(t.held) == 0 {
		return nil
	}
	over := func(s stream) bool { return s.parent == ev.ParentToolUseID }
	switch ev.Type {
	case protocol.EventAssistantText, protocol.EventThinking, protocol.EventToolCall:
	case protocol.EventTurnDone, protocol.EventInitScriptDone:
		over = func(s stream) bool { return ev.ParentToolUseID == "" || s.parent == ev.ParentToolUseID }
	case protocol.EventStatus:
		if ev.Status == protocol.TaskRunning || ev.Status == protocol.TaskWaiting {
			return nil
		}
		over = func(stream) bool { return true }
	default:
		return nil
	}
	var out []protocol.Event
	for s, held := range t.held {
		if !over(s) {
			continue
		}
		delete(t.held, s)
		if ev.Type == protocol.EventAssistantText && s.kind == protocol.EventTextDelta || ev.Type == protocol.EventThinking && s.kind == protocol.EventThinkingDelta {
			continue
		}
		text, _, _ := h.Replace(held, true, stars)
		out = append(out, protocol.Event{Type: s.kind, ParentToolUseID: s.parent, Text: string(text)})
	}
	return out
}

// cleaned is a copy of what an agent passed a tool, with clean done to every text in it.
func cleaned(v any, clean func(string) string) any {
	switch v := v.(type) {
	case string:
		return clean(v)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = cleaned(x, clean)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = cleaned(x, clean)
		}
		return out
	}
	return v
}
