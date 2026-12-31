package tasks

import (
	"context"
	"errors"
	"strings"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

// hasBegun is whether the agent has a conversation to go on with. One nobody spoke in was never written down, and what was
// said last may not have got there. Only when nothing at all came from the agent is it looked for: one that did answer
// and is gone since has to fail, not to begin again as if nothing were missing. Caller holds t.mu.
func (m *Manager) hasBegun(ctx context.Context, t *task, ad agent.Adapter, spec *agent.SessionSpec) (bool, error) {
	finder, ok := ad.(agent.RecordFinder)
	ok = ok && t.t.AgentDeviceID == ""
	from, at, err := m.opt.Store.PendingFork(ctx, t.t.ID)
	if err != nil {
		return true, err
	}
	if from == "" && ok {
		if from, at, err = m.forgottenStart(ctx, t.t, finder, *spec); err != nil {
			return true, err
		}
	}
	if from != "" {
		if !ok {
			return true, nil
		}
		return true, m.copied(ctx, t, finder, spec, at)
	}
	if spoke, err := m.opt.Store.AgentSpoke(ctx, t.t.ID); err != nil || spoke {
		return true, err
	}
	talk, err := m.opt.Store.Talk(ctx, t.t.ID)
	if err != nil {
		return true, err
	}
	said := saidAfter(talk, "")
	if len(said) == 0 {
		return false, nil
	}
	if !ok {
		return true, nil
	}
	has, err := finder.HasRecord(*spec)
	if err != nil {
		return true, err
	}
	if has {
		if _, some, err := finder.ReadRecord(*spec); err != nil || some {
			return true, err
		}
	}
	if boss, _, err := m.knownBefore(ctx, t.t); err != nil || boss.ID != "" {
		return true, err
	}
	if has {
		renew(t, spec)
	}
	t.unsaid = said
	return false, nil
}

// copied looks how far a conversation got that begins as a copy of another one up to its message at, or anew without
// one, and whose first turn has not ended well yet. Claude Code writes all of the copy down together with the first
// message, a moment after it took the id. With the copy there it goes on; otherwise it is made again, under another id
// when that one is taken. Caller holds t.mu.
func (m *Manager) copied(ctx context.Context, t *task, finder agent.RecordFinder, spec *agent.SessionSpec, at string) error {
	talk, err := m.opt.Store.Talk(ctx, t.t.ID)
	if err != nil {
		return err
	}
	said := saidAfter(talk, at)
	has, err := finder.HasRecord(*spec)
	if err != nil {
		return err
	}
	if !has {
		t.unsaid = said
		return nil
	}
	ids := []string{at}
	for _, ev := range said {
		ids = append(ids, ev.AgentMsgID)
	}
	held, some, err := finder.ReadRecord(*spec, ids...)
	if err != nil {
		return err
	}
	if !some || at != "" && !held[at] {
		renew(t, spec)
		t.unsaid = said
		return nil
	}
	t.copied = true
	// What came before a message that got there was told with it.
	next := 0
	for i, ev := range said {
		if ev.AgentMsgID == "" || held[ev.AgentMsgID] {
			next = i + 1
		}
	}
	t.unsaid = said[next:]
	return nil
}

// renew gives a conversation another id. Caller holds t.mu.
func renew(t *task, spec *agent.SessionSpec) {
	t.t.AgentSessionID = newUUID()
	spec.SessionID = t.t.AgentSessionID
}

// saidAfter is what was said to the agent after the turn that ended with its message at; all of it when there is none.
func saidAfter(talk []protocol.Event, at string) []protocol.Event {
	var said []protocol.Event
	for _, ev := range visibleEvents(talk) {
		switch {
		case ev.ParentToolUseID != "":
		case ev.Type == protocol.EventTurnDone && at != "" && ev.AgentMsgID == at:
			said = nil
		case ev.Type == protocol.EventUserMessage && !ev.Resumed:
			said = append(said, ev)
		}
	}
	return said
}

// forgottenStart finds again what a fork or a talk beside a boss was to begin from. Riftd up to 0.1.8 forgot it when that
// was not there at the first message. A rewind left nothing to find it by.
func (m *Manager) forgottenStart(ctx context.Context, t protocol.Task, finder agent.RecordFinder, spec agent.SessionSpec) (from, at string, err error) {
	if t.ForkedFromTaskID == "" && t.Role != protocol.RoleBossChat {
		return "", "", nil
	}
	if has, err := finder.HasRecord(spec); err != nil || has {
		return "", "", err
	}
	source, end, err := m.knownBefore(ctx, t)
	if err != nil || source.ID == "" {
		return "", "", err
	}
	if spec.SessionID, err = m.sessionAt(ctx, source, end.Seq); err != nil {
		var gone *UserError
		if errors.As(err, &gone) {
			err = nil
		}
		return "", "", err
	}
	if held, _, err := finder.ReadRecord(spec, end.AgentMsgID); err != nil || !held[end.AgentMsgID] {
		return "", "", err
	}
	return spec.SessionID, end.AgentMsgID, m.opt.Store.SetPendingFork(ctx, t.ID, spec.SessionID, end.AgentMsgID)
}

// knownBefore is the task whose conversation t was to begin with, and the end of the last turn of it that t knows; no task
// when it was to begin with none, or its agent has done something since.
func (m *Manager) knownBefore(ctx context.Context, t protocol.Task) (source protocol.Task, end protocol.Event, err error) {
	talk, err := m.opt.Store.Talk(ctx, t.ID)
	if err != nil {
		return source, end, err
	}
	var last protocol.Event
	for _, ev := range visibleEvents(talk) {
		switch {
		case ev.ParentToolUseID != "":
		case ev.Type == protocol.EventAssistantText && ev.Seq > t.ForkedFromSeq, ev.Type == protocol.EventTurnDone && !ev.IsError && ev.Seq > t.ForkedFromSeq:
			return source, end, nil
		case ev.Type == protocol.EventTurnDone && ev.AgentMsgID != "":
			last = ev
		}
	}
	if t.ForkedFromTaskID != "" {
		if last.AgentMsgID == "" {
			return source, end, nil
		}
		source, err = m.opt.Store.Task(ctx, t.ForkedFromTaskID)
		if errors.Is(err, store.ErrNotFound) {
			err = nil
		}
		return source, last, err
	}
	if t.Role != protocol.RoleBossChat {
		return source, end, nil
	}
	m.kinMu.Lock()
	var bosses []string
	for id, k := range m.kins {
		if k.role == protocol.RoleBoss && k.category == t.CategoryID {
			bosses = append(bosses, id)
		}
	}
	m.kinMu.Unlock()
	for _, id := range bosses {
		talk, err := m.opt.Store.Talk(ctx, id)
		if err != nil {
			return source, end, err
		}
		for _, ev := range talk {
			if ev.Type == protocol.EventTurnDone && ev.AgentMsgID != "" && ev.TS < t.CreatedAt && ev.TS >= end.TS {
				source.ID, end = id, ev
			}
		}
	}
	if source.ID != "" {
		source, err = m.opt.Store.Task(ctx, source.ID)
	}
	return source, end, err
}

// withUnsaid puts what the agent never got before what it is told now, the user's words as check has them. Caller holds
// t.mu.
func (t *task) withUnsaid(text string, files []protocol.AttachmentRef, check func(string) string) (string, []protocol.AttachmentRef) {
	if len(t.unsaid) == 0 {
		return text, files
	}
	var b strings.Builder
	b.WriteString("【来自 Rift】下面这些话之前没能送到，你还没有收到过：\n\n")
	var all []protocol.AttachmentRef
	for _, ev := range t.unsaid {
		if byUser(ev.From) {
			b.WriteString(protocol.QuotesForAgent(check(ev.Text)))
		} else {
			b.WriteString(protocol.NoQuotes(shorter(ev.From, ev.Text)))
		}
		b.WriteString("\n\n")
		all = append(all, ev.Attachments...)
	}
	return b.String() + "【下面是这次的消息】\n" + text, append(all, files...)
}
