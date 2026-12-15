// Package agent defines the engine-neutral interface every Agent CLI adapter implements.
package agent

import (
	"context"
	"errors"

	"rift/internal/protocol"
)

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrUnknownRequest = errors.New("no pending permission request with this id")
	ErrClosed         = errors.New("agent session closed")
)

type Adapter interface {
	Kind() protocol.AgentKind
	Detect(ctx context.Context) protocol.AgentInfo
	Start(ctx context.Context, spec SessionSpec) (Session, error)
	// Commands lists the slash commands the engine accepts in workdir; ErrNotImplemented if it has none to offer.
	Commands(ctx context.Context, workdir string) ([]protocol.SlashCommand, error)
}

type SessionSpec struct {
	// SessionID is the agent-side conversation id; Resume continues it instead of creating it.
	SessionID string
	Resume    bool
	Workdir   string
	Model     string
}

// Session is one running agent process. Events carry only the type-specific fields;
// the task manager assigns TaskID, Seq and TS.
type Session interface {
	Send(ctx context.Context, text string) error
	Events() <-chan protocol.Event
	Respond(ctx context.Context, requestID string, d protocol.Decision, message string) error
	Interrupt(ctx context.Context) error
	// Done is closed once the process has exited and Events has been closed.
	Done() <-chan struct{}
	Close() error
}
