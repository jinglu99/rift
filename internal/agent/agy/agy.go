// Package agy drives Antigravity through `agy acp` (Agent Client Protocol).
package agy

import (
	"context"

	"rift/internal/agent"
	"rift/internal/protocol"
)

type Adapter struct {
	Bin string
}

func New() *Adapter { return &Adapter{Bin: "agy"} }

func (a *Adapter) Kind() protocol.AgentKind { return protocol.AgentAntigravity }

func (a *Adapter) Detect(ctx context.Context) protocol.AgentInfo {
	v, ok := agent.CLIVersion(ctx, a.Bin)
	return protocol.AgentInfo{Kind: a.Kind(), Installed: ok, Version: v}
}

// Start will speak ACP over the stdio of `agy acp` (prototype B).
func (a *Adapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	return nil, agent.ErrNotImplemented
}

func (a *Adapter) Commands(ctx context.Context, workdir string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
