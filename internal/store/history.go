package store

import (
	"slices"
	"strings"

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

// tailBefore takes the latest limit events before seq. A run of deltas counts as one: a thought being written would fill
// page after page otherwise. It comes as its first delta, whose seq clients know the block by, and one with the rest of
// the text at the seq of its last, where the event stream goes on.
func (h *history) tailBefore(before int64, limit int) []protocol.Event {
	out := []protocol.Event{}
	var run []*protocol.Event // the oldest run, latest delta first
	n := 0
	flush := func() {
		if len(run) > 1 {
			rest := *run[0]
			var text strings.Builder
			for _, ev := range slices.Backward(run[:len(run)-1]) {
				text.WriteString(ev.Text)
			}
			rest.Text = text.String()
			out = append(out, rest)
		}
		if len(run) > 0 {
			out = append(out, *run[len(run)-1])
		}
		run = run[:0]
	}
	for _, ev := range slices.Backward(h.evs) {
		if ev == nil || before > 0 && ev.Seq >= before {
			continue
		}
		if len(run) == 0 || !sameRun(ev, run[0]) {
			if limit > 0 && n == limit {
				break
			}
			flush()
			n++
		}
		run = append(run, ev)
	}
	flush()
	slices.Reverse(out)
	return out
}

func sameRun(a, b *protocol.Event) bool {
	return a.Type == b.Type && a.ParentToolUseID == b.ParentToolUseID &&
		(a.Type == protocol.EventThinkingDelta || a.Type == protocol.EventTextDelta)
}
