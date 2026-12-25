package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"unicode/utf8"

	"rift/internal/agent"
	"rift/internal/boss"
	"rift/internal/policy"
	"rift/internal/protocol"
)

const maxAsk = 2000

// hubAsk passes the user's question on to the task that knows, whose answer the user reads in the asking conversation as
// it is. A running agent answers beside its work; for one that is gone a copy of its conversation answers and is dropped.
func (m *Manager) hubAsk(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (string, error) {
	q := strings.TrimSpace(req.Text)
	switch {
	case q == "":
		return "", &UserError{"请写清楚要问什么"}
	case utf8.RuneCountInString(q) > maxAsk:
		return "", &UserError{fmt.Sprintf("问题太长，最多 %d 字", maxAsk)}
	case req.TaskID == from.ID:
		return "", &UserError{"不能问自己"}
	}
	if _, err := m.ownersTask(ctx, me, req.TaskID); err != nil {
		return "", err
	}
	o, err := m.lock(req.TaskID)
	if err != nil {
		return "", err
	}
	defer o.mu.Unlock()
	if o.sideBusy.Load() {
		return "", &UserError{"它正在回答别的问题，稍后再问"}
	}
	var answer func(context.Context) (string, error)
	if o.sess != nil {
		asker, ok := o.sess.(agent.SideAsker)
		if !ok {
			return "", &UserError{"这个任务的 Agent 不能直接回答，用 read_task 看它做了什么"}
		}
		answer = func(ctx context.Context) (string, error) { return asker.SideQuestion(ctx, q, nil) }
	} else {
		if answer, err = m.askCopy(ctx, o, q); err != nil {
			return "", err
		}
	}
	o.sideBusy.Store(true)
	who := protocol.MessageFrom{TaskID: o.t.ID, Title: o.t.Title, Kind: protocol.MessageAnswer}
	m.pumps.Go(func() {
		ctx, cancel := context.WithTimeout(m.cloneCtx, m.opt.SideTimeout)
		defer cancel()
		text, err := answer(ctx)
		o.sideBusy.Store(false)
		if m.closing.Load() {
			return
		}
		m.answered(from.ID, who, q, text, err)
	})
	return "已转给「" + o.t.Title + "」，它的回答会直接显示给用户，不用你转述。现在可以结束这一轮。", nil
}

// askCopy starts a copy of t's conversation that may only look, to answer q and be dropped. Caller holds t.mu, and t has
// no agent running.
func (m *Manager) askCopy(ctx context.Context, t *task, q string) (func(context.Context) (string, error), error) {
	session, at, err := m.lastTurn(ctx, t.t)
	if err != nil {
		return nil, err
	}
	if at == "" {
		return nil, &UserError{"它还没有做完过一轮，或者它的 Agent 不能回头回答。用 read_task 看它做了什么"}
	}
	ad, err := m.adapterOf(ctx, t.t.Agent, t.t.AgentDeviceID, t.t.CreatedBy)
	if err != nil {
		return nil, err
	}
	spec, release, err := m.spec(ctx, t, false)
	if err != nil {
		return nil, err
	}
	if err := m.withExtensions(ctx, t, &spec, true); err != nil {
		release()
		return nil, err
	}
	spec.SessionID, spec.Resume, spec.ForkFrom, spec.ForkAt, spec.Plan = newUUID(), false, session, at, false
	spec.DisallowedTools = bossNever
	return func(ctx context.Context) (string, error) {
		defer release()
		sess, err := ad.Start(ctx, spec)
		if err != nil {
			return "", err
		}
		defer sess.Close()
		if err := sess.Send(ctx, agent.UserInput{Text: "（用户在别处问你下面这个问题。只回答，不要改任何东西，也不要继续之前的工作。）\n\n" + q}); err != nil {
			return "", err
		}
		return m.listen(ctx, t, sess)
	}, nil
}

// listen reads sess until its turn ends and returns the last thing it said. It may look at what t may; nothing else.
func (m *Manager) listen(ctx context.Context, t *task, sess agent.Session) (string, error) {
	said := ""
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case ev, ok := <-sess.Events():
			switch {
			case !ok:
				return "", agent.ErrClosed
			case ev.Type == protocol.EventAssistantText && ev.ParentToolUseID == "" && strings.TrimSpace(ev.Text) != "":
				said = ev.Text
			case ev.Type == protocol.EventPermissionRequest:
				d := protocol.DecisionDeny
				if p, ok := policy.ToolPath(ev.Tool, ev.Input); ok && policy.ReadOnly(ev.Tool) && t.lock() == nil {
					if p == "" || m.toolAllows(t, ev.Tool, p) {
						d = protocol.DecisionAllow
					}
					t.mu.Unlock()
				}
				if err := sess.Respond(ctx, ev.RequestID, d, "现在只回答问题", nil); err != nil {
					return "", err
				}
			case ev.Type == protocol.EventTurnDone && ev.ParentToolUseID == "":
				if ev.IsError {
					return "", errors.New(orElse(ev.Text, "模型没有回答"))
				}
				if said == "" {
					return "", agent.ErrNoAnswer
				}
				return said, nil
			}
		}
	}
}

// lastTurn is where a copy of t's conversation can start: the agent's session, and its message that ended the last
// finished turn; at is empty when there is none.
func (m *Manager) lastTurn(ctx context.Context, t protocol.Task) (session, at string, err error) {
	if t.Agent != protocol.AgentClaudeCode || t.AgentDeviceID != "" {
		return "", "", nil
	}
	evs, err := m.opt.Store.Events(ctx, t.ID, 0, 0)
	if err != nil {
		return "", "", err
	}
	evs = visibleEvents(evs)
	for i := len(evs) - 1; i >= 0; i-- {
		if ev := evs[i]; ev.Type == protocol.EventTurnDone && ev.ParentToolUseID == "" && ev.AgentMsgID != "" {
			session, err := m.sessionAt(ctx, t, ev.Seq)
			return session, ev.AgentMsgID, err
		}
	}
	return "", "", nil
}

// answered shows an answer in the conversation that asked, and has its agent know of it by the next message.
func (m *Manager) answered(id string, who protocol.MessageFrom, q, text string, err error) {
	ev := protocol.Event{Type: protocol.EventAnswer, Question: q, Text: text, From: []protocol.MessageFrom{who}}
	if err != nil {
		log.Printf("task %s: answer for %s: %v", who.TaskID, id, err)
		ev.IsError, ev.Text = true, "它没能回答，可以换个问法再问，或者打开它的会话直接问"
	}
	t, lerr := m.lock(id)
	if lerr != nil {
		return
	}
	defer t.mu.Unlock()
	if err := m.emit(context.Background(), t, ev); err != nil {
		log.Printf("task %s: show an answer: %v", id, err)
	}
	if err == nil {
		t.heard = append(t.heard, fmt.Sprintf("「%s」（%s）直接回答了用户的问题「%s」：\n%s", who.Title, who.TaskID, q, clipped(text, reportLen)))
	}
}

// withHeard adds, for the agent only, what others answered the user in this conversation since it last had a word.
// Caller holds t.mu.
func (t *task) withHeard(text string) string {
	if len(t.heard) == 0 {
		return text
	}
	out := "【来自 Rift，用户已经看到下面的回答】\n" + strings.Join(t.heard, "\n\n") + "\n\n【下面是这次的消息】\n" + text
	t.heard = nil
	return out
}

// quoted puts the user's own words before what a boss makes of them, so that nothing is lost on the way.
func quoted(said, text string) string {
	if said == "" {
		return text
	}
	return "## 用户的原话\n" + clipped(said, reportLen) + "\n\n## 总管的说明\n" + text
}

// StartBossChat opens a conversation with the category's boss about one thing, beside its own: nothing else comes up in
// it, and it hands nothing out. It knows what the boss knew when it began.
func (m *Manager) StartBossChat(ctx context.Context, category string) (protocol.Task, error) {
	main, err := m.StartBoss(ctx, category, protocol.StartBossRequest{})
	if err != nil {
		return protocol.Task{}, err
	}
	c, ok := m.opt.Bosses.Get(category)
	if !ok {
		return protocol.Task{}, boss.ErrNotFound
	}
	session, at, err := m.lastTurn(ctx, main)
	if err != nil {
		return protocol.Task{}, err
	}
	t := &task{pending: map[string]pendingReq{}, t: protocol.Task{
		ID: "t_" + randHex(12), Title: "和" + c.Ways.Name + "聊", Agent: main.Agent, Workdir: main.Workdir, PermissionMode: protocol.PermissionAuto,
		Status: protocol.TaskIdle, AgentSessionID: newUUID(), Role: protocol.RoleBossChat, CategoryID: category,
		Model: main.Model, ProviderID: main.ProviderID, Effort: main.Effort,
	}}
	if t.t, err = m.opt.Store.CreateTask(ctx, t.t); err != nil {
		return protocol.Task{}, err
	}
	if at != "" {
		if err := m.opt.Store.SetPendingFork(ctx, t.t.ID, session, at); err != nil {
			return protocol.Task{}, err
		}
	}
	m.know(t)
	m.mu.Lock()
	m.tasks[t.t.ID] = t
	m.mu.Unlock()
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	return snap, nil
}

// hubHandOver gives the boss what the user and it settled in a conversation of their own, which the user confirmed.
func (m *Manager) hubHandOver(ctx context.Context, from protocol.Task, req protocol.AgentHubRequest) (string, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" || utf8.RuneCountInString(text) > hubMessage {
		return "", &UserError{fmt.Sprintf("请写 1 到 %d 字的结论", hubMessage)}
	}
	main, err := m.StartBoss(ctx, from.CategoryID, protocol.StartBossRequest{})
	if err != nil {
		return "", err
	}
	o, err := m.lock(main.ID)
	if err != nil {
		return "", err
	}
	defer o.mu.Unlock()
	body := fmt.Sprintf("【用户和你在会话「%s」（%s）里聊定、并且点了确认的结论，照这个安排】\n\n%s", from.Title, from.ID, text)
	who := []protocol.MessageFrom{{TaskID: from.ID, Title: from.Title, Kind: protocol.MessageAgreed}}
	if _, err := m.opt.Store.EnqueueFrom(ctx, main.ID, "q_"+randHex(8), body, who); err != nil {
		return "", err
	}
	// The user has just had their say.
	o.wakes = 0
	if err := m.emitQueue(ctx, o); err != nil {
		return "", err
	}
	if o.t.Status == protocol.TaskIdle && !o.paused {
		if err := m.advance(ctx, o); err != nil {
			return "", err
		}
	}
	return "已交给主会话去安排。这段会话留着，用户还可以接着聊。", nil
}

// byUser is whether what a turn is about comes from the user, if only by confirming it.
func byUser(from []protocol.MessageFrom) bool {
	return !slices.ContainsFunc(from, func(f protocol.MessageFrom) bool { return f.Kind != protocol.MessageAgreed })
}
