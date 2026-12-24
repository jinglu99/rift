package store

import (
	"slices"

	"rift/internal/protocol"
)

// history collects a task's events for clients. Once the whole text of a reply or thought arrives, the deltas it was
// streamed in are dropped except the first, whose seq is what clients know the block by.
type history struct {
	evs []*protocol.Event
	// Per sub-agent ("" is the main agent), the deltas not yet followed by their whole text.
	open map[string]*deltas
}

type deltas struct{ text, thinking []int }

func (h *history) add(ev protocol.Event) {
	at := len(h.evs)
	h.evs = append(h.evs, &ev)
	if h.open == nil {
		h.open = map[string]*deltas{}
	}
	d := h.open[ev.ParentToolUseID]
	if d == nil {
		d = &deltas{}
		h.open[ev.ParentToolUseID] = d
	}
	// Where clients start a new block, the deltas before stay: nothing later repeats them.
	switch ev.Type {
	case protocol.EventThinkingDelta:
		d.thinking = append(d.thinking, at)
	case protocol.EventThinking:
		h.drop(d.thinking)
		d.thinking = nil
	case protocol.EventTextDelta:
		d.text = append(d.text, at)
		d.thinking = nil
	case protocol.EventAssistantText:
		h.drop(d.text)
		*d = deltas{}
	case protocol.EventToolCall:
		*d = deltas{}
	case protocol.EventUserMessage, protocol.EventTurnDone, protocol.EventStatus:
		clear(h.open)
	}
}

func (h *history) drop(at []int) {
	for i, n := range at {
		if i > 0 {
			h.evs[n] = nil
		}
	}
}

func (h *history) events(limit int) []protocol.Event {
	out := []protocol.Event{}
	for _, ev := range h.evs {
		if ev == nil {
			continue
		}
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, *ev)
	}
	return out
}

func (h *history) tailBefore(before int64, limit int) []protocol.Event {
	out := []protocol.Event{}
	for i := len(h.evs) - 1; i >= 0 && (limit <= 0 || len(out) < limit); i-- {
		ev := h.evs[i]
		if ev == nil || before > 0 && ev.Seq >= before {
			continue
		}
		out = append(out, *ev)
	}
	slices.Reverse(out)
	return out
}
