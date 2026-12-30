package tasks

import (
	"context"
	"errors"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// apiAnswer is what became of a request riftd made itself.
type apiAnswer struct {
	allowed bool
	message string
}

// APIDeniedError says why an agent's own call to riftd's interface was not let through; the agent reads it.
type APIDeniedError struct{ Msg string }

func (e *APIDeniedError) Error() string { return e.Msg }

// AgentCalls asks the user whether a command of task id's agent may call riftd's interface, where it would count as the
// user. call is what the card shows. It returns nil once the user, now or earlier in this task, has said yes.
func (m *Manager) AgentCalls(ctx context.Context, id string, call map[string]any) error {
	t, err := m.lock(id)
	if err != nil {
		return &APIDeniedError{"这个任务已经不在了，不能操作 Rift"}
	}
	switch {
	case t.t.CreatedBy != "":
		t.mu.Unlock()
		return &APIDeniedError{"分享给你的设备上不能操作 Rift"}
	case t.apiOK:
		t.mu.Unlock()
		return nil
	case t.sess == nil || !active(t) || t.interrupting:
		t.mu.Unlock()
		return &APIDeniedError{"这一轮已经结束，没法请用户批准。请在对话进行中再操作 Rift"}
	}
	rid := "api_" + randHex(12)
	answer := make(chan apiAnswer, 1)
	err = m.emit(ctx, t, protocol.Event{Type: protocol.EventPermissionRequest, RequestID: rid, Tool: policy.RiftAPI, Input: call})
	if err == nil {
		t.pending[rid] = pendingReq{tool: policy.RiftAPI, input: call, answer: answer}
		err = m.setStatus(ctx, t, protocol.TaskWaiting, "")
	}
	t.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case a := <-answer:
		return a.err()
	case <-ctx.Done():
	}
	if err := t.lock(); err != nil {
		return ctx.Err()
	}
	defer t.mu.Unlock()
	if _, open := t.pending[rid]; !open {
		return (<-answer).err()
	}
	// The command gave up waiting: the card would approve something nobody does any more.
	ctx = context.WithoutCancel(ctx)
	if err := m.expire(ctx, t, rid); err != nil {
		return err
	}
	if len(t.pending) == 0 && t.t.Status == protocol.TaskWaiting {
		return errors.Join(context.Canceled, m.setStatus(ctx, t, protocol.TaskRunning, ""))
	}
	return context.Canceled
}

func (a apiAnswer) err() error {
	switch {
	case a.allowed:
		return nil
	case a.message != "":
		return &APIDeniedError{"用户没有批准这次操作：" + a.message}
	}
	return &APIDeniedError{"用户没有批准这次操作"}
}

// answer passes the decision on a request to whoever waits for it. Caller holds t.mu.
func (t *task) answer(ctx context.Context, rid string, p pendingReq, d protocol.Decision, message string, updated map[string]any) error {
	if p.answer == nil {
		return t.sess.Respond(ctx, rid, d, message, updated)
	}
	p.answer <- apiAnswer{allowed: d == protocol.DecisionAllow, message: message}
	return nil
}

// dropPending forgets the open requests of a process that is gone. Caller holds t.mu.
func (t *task) dropPending() {
	for _, p := range t.pending {
		if p.answer != nil {
			p.answer <- apiAnswer{message: "任务已经停下"}
		}
	}
	t.pending = map[string]pendingReq{}
	// What the user agreed to have made was for that process to make.
	t.projectOK, t.looking = nil, nil
}

// expireAll settles the open requests of a process that is gone. Caller holds t.mu.
func (m *Manager) expireAll(ctx context.Context, t *task) error {
	open := t.pending
	t.dropPending()
	var err error
	for rid := range open {
		t.lostAsk = true
		err = errors.Join(err, m.expire(ctx, t, rid))
	}
	return err
}

// expire settles a request of riftd's own that nobody can answer any more. Caller holds t.mu.
func (m *Manager) expire(ctx context.Context, t *task, rid string) error {
	delete(t.pending, rid)
	return m.emit(ctx, t, protocol.Event{Type: protocol.EventPermissionResolved, RequestID: rid, Decision: protocol.DecisionDeny,
		Reason: protocol.ResolvedByExpiry})
}

// expireAPI does so for all of them. Caller holds t.mu.
func (m *Manager) expireAPI(ctx context.Context, t *task) error {
	for rid, p := range t.pending {
		if p.answer == nil {
			continue
		}
		p.answer <- apiAnswer{message: "这一轮已经结束"}
		if err := m.expire(ctx, t, rid); err != nil {
			return err
		}
	}
	return nil
}
