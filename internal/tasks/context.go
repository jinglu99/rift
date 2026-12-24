package tasks

import (
	"context"
	"errors"
	"log"

	"rift/internal/agent"
	"rift/internal/protocol"
)

var ErrContextUnsupported = errors.New("只有在这台设备上运行的 Claude Code 能查看上下文用量")

// Context reads the usage from the running agent, or returns what was read when the last turn ended.
func (m *Manager) Context(ctx context.Context, id string) (protocol.ContextUsage, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.ContextUsage{}, err
	}
	snap, sess := t.t, t.sess
	t.mu.Unlock()
	if snap.Agent != protocol.AgentClaudeCode || snap.AgentDeviceID != "" {
		return protocol.ContextUsage{}, ErrContextUnsupported
	}
	if r, ok := sess.(agent.ContextReader); ok {
		if u, err := m.readContext(ctx, snap.ID, t, r); err == nil {
			return u, nil
		}
	}
	u := protocol.ContextUsage{Tokens: snap.ContextTokens, MaxTokens: snap.ContextMaxTokens}
	if u.MaxTokens > 0 {
		u.Percent = float64(u.Tokens) * 100 / float64(u.MaxTokens)
	}
	return u, nil
}

// readContext asks the agent and keeps the numbers on the task; a failed read leaves the last ones in place.
func (m *Manager) readContext(ctx context.Context, id string, t *task, r agent.ContextReader) (protocol.ContextUsage, error) {
	ctx, cancel := context.WithTimeout(ctx, m.opt.StepTimeout)
	u, err := r.ContextUsage(ctx)
	cancel()
	if err != nil {
		log.Printf("task %s: read context usage: %v", id, err)
		return u, err
	}
	if err := t.lock(); err != nil {
		return u, err
	}
	defer t.mu.Unlock()
	if t.t.ContextTokens == u.Tokens && t.t.ContextMaxTokens == u.MaxTokens {
		return u, nil
	}
	saved, err := m.opt.Store.SetContext(context.Background(), t.t.ID, u.Tokens, u.MaxTokens)
	if err != nil {
		log.Printf("task %s: save context usage: %v", id, err)
		return u, nil
	}
	t.t.ContextTokens, t.t.ContextMaxTokens = saved.ContextTokens, saved.ContextMaxTokens
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	return u, nil
}
