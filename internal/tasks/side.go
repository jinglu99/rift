package tasks

import (
	"context"
	"errors"
	"log"
	"strings"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

var (
	ErrNoProcess = errors.New("Claude Code 已经退出，读不到这一步的输出")
	ErrSideIdle  = errors.New("任务空闲时无法追问：Claude Code 没在运行，给任务发一条消息让它继续后再问")
	ErrSideBusy  = errors.New("上一个追问还没回答完，请稍等")
)

// sideHistory is how many earlier answered questions go with a new one; Claude Code keeps none itself.
const sideHistory = 10

// StepOutput reads the end of a step's output from the agent; riftd never reads the agent's output file.
func (m *Manager) StepOutput(ctx context.Context, id, toolUseID string) (protocol.StepOutput, error) {
	var none protocol.StepOutput
	t, err := m.lock(id)
	if err != nil {
		return none, err
	}
	sess, s := t.sess, t.steps[toolUseID]
	taskID := ""
	if s != nil {
		taskID = s.agentTaskID
	}
	t.mu.Unlock()
	switch {
	case sess == nil:
		return none, ErrNoProcess
	case s == nil:
		return none, ErrStepNotFound
	case taskID == "":
		return none, &UserError{"这一步没有可读的输出"}
	}
	r, ok := sess.(agent.OutputReader)
	if !ok {
		return none, &UserError{"这个 Agent 不支持读取后台输出"}
	}
	ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
	defer cancel()
	out, err := r.TaskOutput(ctx, taskID)
	out.Output = m.hide(out.Output)
	return out, stepErr(err)
}

// SideQuestions lists the task's side questions, oldest first.
func (m *Manager) SideQuestions(ctx context.Context, id string) ([]protocol.SideQuestion, error) {
	if _, err := m.get(id); err != nil {
		return nil, err
	}
	return m.opt.Store.SideQuestions(ctx, id)
}

// AskSide stores a pending side question and has the running agent answer it in the background;
// the task's log, status and turn are not touched.
func (m *Manager) AskSide(ctx context.Context, id, question string) (protocol.SideQuestion, error) {
	var none protocol.SideQuestion
	question = strings.TrimSpace(question)
	if question == "" {
		return none, &UserError{"问题不能为空"}
	}
	t, err := m.lock(id)
	if err != nil {
		return none, err
	}
	defer t.mu.Unlock()
	if t.sess == nil {
		return none, ErrSideIdle
	}
	if err := m.stays(t); err != nil {
		return none, err
	}
	asker, ok := t.sess.(agent.SideAsker)
	switch {
	case !ok:
		return none, &UserError{"这个 Agent 不支持侧边追问"}
	case t.sideBusy.Load():
		return none, ErrSideBusy
	}
	past, err := m.opt.Store.SideQuestions(ctx, id)
	if err != nil {
		return none, err
	}
	var history []agent.SideExchange
	for _, p := range past {
		if p.Status == protocol.SideQuestionAnswered {
			history = append(history, agent.SideExchange{Question: p.Question, Answer: p.Answer})
		}
	}
	history = history[max(0, len(history)-sideHistory):]
	q, err := m.opt.Store.AddSideQuestion(ctx, id, "sq_"+randHex(8), question)
	if err != nil {
		return none, err
	}
	t.sideBusy.Store(true)
	m.pumps.Go(func() { m.answerSide(t, asker, q, history) })
	return q, nil
}

func (m *Manager) answerSide(t *task, asker agent.SideAsker, q protocol.SideQuestion, history []agent.SideExchange) {
	ctx, cancel := context.WithTimeout(context.Background(), m.opt.SideTimeout)
	answer, err := asker.SideQuestion(ctx, q.Question, history)
	cancel()
	var refused *agent.RefusedError
	failure := ""
	switch {
	case err == nil:
	case errors.As(err, &refused):
		failure = refused.Msg
	case errors.Is(err, agent.ErrNoAnswer):
		failure = "Claude Code 没有给出回答，可以换个问法再问"
	case errors.Is(err, context.DeadlineExceeded):
		failure = "Claude Code 等了很久也没有回答，可以稍后再问"
	case errors.Is(err, agent.ErrClosed):
		failure = "Claude Code 已退出，没能回答"
	default:
		log.Printf("task %s: side question: %v", t.t.ID, err)
		failure = "没能回答这个追问"
	}
	answer, failure = m.hideFrom(t, answer), m.hide(failure)
	if err := m.opt.Store.FinishSideQuestion(context.Background(), q.ID, answer, failure); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("task %s: finish side question: %v", t.t.ID, err)
	}
	t.mu.Lock()
	t.sideBusy.Store(false)
	t.mu.Unlock()
}
