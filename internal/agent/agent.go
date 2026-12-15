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

// StepController is implemented by sessions that can stop or background one running step.
type StepController interface {
	// StopTask stops the agent task with this id.
	StopTask(ctx context.Context, taskID string) error
	// BackgroundTask moves the running tool call to the background; false means the agent did not move it.
	BackgroundTask(ctx context.Context, toolUseID string) (bool, error)
}

// RefusedError carries the agent's own reason for rejecting a control request.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

// Session is one running agent process. Events carry only the type-specific fields;
// the task manager assigns TaskID, Seq and TS.
type Session interface {
	Send(ctx context.Context, text string) error
	Events() <-chan protocol.Event
	// Respond settles a permission request; on allow a non-nil updatedInput replaces the tool input.
	Respond(ctx context.Context, requestID string, d protocol.Decision, message string, updatedInput map[string]any) error
	Interrupt(ctx context.Context) error
	// Done is closed once the process has exited and Events has been closed.
	Done() <-chan struct{}
	Close() error
}
