package tasks

import (
	"context"
	"strings"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// hasBegun is whether the agent has a conversation to go on with. One nobody spoke in was never written down, and what was
// said last may not have got there. Only when nothing at all came from the agent is it looked for: one that did answer
// and is gone since has to fail, not to begin again as if nothing were missing. Caller holds t.mu.
func (m *Manager) hasBegun(ctx context.Context, t *task, ad agent.Adapter, spec agent.SessionSpec) (bool, error) {
	if spoke, err := m.opt.Store.AgentSpoke(ctx, t.t.ID); err != nil || spoke {
		return true, err
	}
	// What a fork or a rewind left it to begin from goes before.
	if from, _, err := m.opt.Store.PendingFork(ctx, t.t.ID); err != nil || from != "" {
		return true, err
	}
	talk, err := m.opt.Store.Talk(ctx, t.t.ID)
	if err != nil {
		return true, err
	}
	var said []protocol.Event
	for _, ev := range visibleEvents(talk) {
		if ev.Type == protocol.EventUserMessage {
			said = append(said, ev)
		}
	}
	if len(said) == 0 {
		return false, nil
	}
	finder, ok := ad.(agent.RecordFinder)
	if !ok || t.t.AgentDeviceID != "" {
		return true, nil
	}
	if has, err := finder.HasRecord(spec); err != nil || has {
		return true, err
	}
	if knew, err := m.knewTheBoss(ctx, t.t); err != nil || knew {
		return true, err
	}
	t.unsaid = said
	return false, nil
}

// knewTheBoss is whether a talk beside a boss was to begin with what the boss knew, which a new conversation would lack.
func (m *Manager) knewTheBoss(ctx context.Context, t protocol.Task) (bool, error) {
	if t.Role != protocol.RoleBossChat {
		return false, nil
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
			return false, err
		}
		for _, ev := range talk {
			if ev.Type == protocol.EventTurnDone && ev.AgentMsgID != "" && ev.TS < t.CreatedAt {
				return true, nil
			}
		}
	}
	return false, nil
}

// withUnsaid puts what the agent never got before what it is told now. Caller holds t.mu.
func (t *task) withUnsaid(text string, files []protocol.AttachmentRef) (string, []protocol.AttachmentRef) {
	if len(t.unsaid) == 0 {
		return text, files
	}
	var b strings.Builder
	b.WriteString("【来自 Rift】这段对话之前没能开始，下面这些话你还没有收到过：\n\n")
	var all []protocol.AttachmentRef
	for _, ev := range t.unsaid {
		if byUser(ev.From) {
			b.WriteString(protocol.QuotesForAgent(ev.Text))
		} else {
			b.WriteString(protocol.NoQuotes(ev.Text))
		}
		b.WriteString("\n\n")
		all = append(all, ev.Attachments...)
	}
	return b.String() + "【下面是这次的消息】\n" + text, append(all, files...)
}
