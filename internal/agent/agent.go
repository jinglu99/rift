// Package agent defines the engine-neutral interface every Agent CLI adapter implements.
package agent

import (
	"context"
	"errors"

	"rift/internal/protocol"
)

var ErrNotImplemented = errors.New("not implemented")

type Adapter interface {
	Kind() protocol.AgentKind
	Detect(ctx context.Context) protocol.AgentInfo
	Start(ctx context.Context, spec SessionSpec) (Session, error)
}

type PermissionMode string

const (
	PermissionAsk  PermissionMode = "ask"
	PermissionAuto PermissionMode = "auto"
	PermissionAll  PermissionMode = "all"
)

type SessionSpec struct {
	SessionID  string
	Resume     bool
	Workdir    string
	Model      string
	Permission PermissionMode
	Prompt     string
}

type EventType string

const (
	EventText       EventType = "text"
	EventToolCall   EventType = "tool_call"
	EventToolResult EventType = "tool_result"
	EventPermission EventType = "permission_request"
	EventDone       EventType = "done"
	EventError      EventType = "error"
)

type Event struct {
	Seq       int64          `json:"seq"`
	Type      EventType      `json:"type"`
	Text      string         `json:"text,omitempty"`
	RequestID string         `json:"request_id,omitempty"`
	Tool      string         `json:"tool,omitempty"`
	Input     map[string]any `json:"input,omitempty"`
}

type PermissionDecision struct {
	RequestID string `json:"request_id"`
	Allow     bool   `json:"allow"`
	Always    bool   `json:"always,omitempty"`
	Message   string `json:"message,omitempty"`
}

type Session interface {
	Send(ctx context.Context, text string) error
	Events() <-chan Event
	Respond(ctx context.Context, d PermissionDecision) error
	Interrupt(ctx context.Context) error
	Close() error
}
