package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"

	"rift/internal/agent"
	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/workdirs"
)

// Extensions supplies the skills and MCP servers a task loads, and the folders those let it read.
type Extensions interface {
	// ForTask is for a task of kind the device owner (owner) or a shared user started.
	ForTask(ctx context.Context, kind protocol.AgentKind, owner bool) (*agent.Extensions, error)
	ReadRoots(x *agent.Extensions) []string
}

// withExtensions puts what the task loads into spec; an agent hosted elsewhere loads that device's own.
// A new agy task's home is set on t.t for the caller to store. Caller holds t.mu.
func (m *Manager) withExtensions(ctx context.Context, t *task, spec *agent.SessionSpec, resume bool) error {
	t.extRoots = nil
	if m.opt.Extensions == nil || t.t.AgentDeviceID != "" {
		return nil
	}
	x, err := m.opt.Extensions.ForTask(ctx, t.t.Agent, t.t.CreatedBy == "")
	if err != nil {
		return fmt.Errorf("read skills and MCP: %w", err)
	}
	m.only(t, x)
	spec.Extensions = x
	t.extRoots = m.opt.Extensions.ReadRoots(x)
	// agy keeps conversations under its home, so a task stays in the home it started in. Each shared user gets a
	// home of their own: the skills linked into one would otherwise reach another user's agy.
	if t.t.Agent == protocol.AgentAntigravity && !resume && t.t.AgentHome == "" && m.opt.DataDir != "" {
		t.t.AgentHome = filepath.Join(m.opt.DataDir, "agents", "agy")
		if t.t.CreatedBy != "" {
			sum := sha256.Sum256([]byte(t.t.CreatedBy))
			t.t.AgentHome = filepath.Join(m.opt.DataDir, "agents", "agy-users", hex.EncodeToString(sum[:8]))
		}
	}
	spec.AgentHome = t.t.AgentHome
	return nil
}

// noteSkipped records each library entry this start could not load. Caller holds t.mu.
func (m *Manager) noteSkipped(ctx context.Context, t *task, x *agent.Extensions) {
	if x == nil {
		return
	}
	for _, s := range x.Skipped {
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: s})
	}
}

// toolAllows checks a path tool wants: the task's own folders, or read-only, the skills it loaded and the owner's
// read-only folders. Caller holds t.mu.
func (m *Manager) toolAllows(t *task, tool, p string) bool {
	if m.taskAllows(t, p) {
		return true
	}
	if tool == "Read" && m.allowedTaskAttachment(t.t.ID, p, t.t.Workdir) {
		return true
	}
	if !policy.ReadOnly(tool) {
		return false
	}
	if m.ownAgent(t) && m.opt.Workdirs.Readable(p, t.t.Workdir) {
		return true
	}
	return len(t.extRoots) > 0 && workdirs.Within(p, t.t.Workdir, t.extRoots)
}
