// Package claude drives Claude Code through its stream-json CLI protocol.
package claude

import (
	"context"

	"rift/internal/agent"
	"rift/internal/protocol"
)

type Adapter struct {
	Bin string
}

func New() *Adapter { return &Adapter{Bin: "claude"} }

func (a *Adapter) Kind() protocol.AgentKind { return protocol.AgentClaudeCode }

func (a *Adapter) Detect(ctx context.Context) protocol.AgentInfo {
	v, ok := agent.CLIVersion(ctx, a.Bin)
	return protocol.AgentInfo{Kind: a.Kind(), Installed: ok, Version: v}
}

// Start will spawn: claude -p --input-format stream-json --output-format stream-json
// --permission-prompt-tool stdio --session-id/--resume <id>  (prototype A).
func (a *Adapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	return nil, agent.ErrNotImplemented
}
