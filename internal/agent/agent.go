// Package agent defines the engine-neutral interface every Agent CLI adapter implements.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"rift/internal/policy"
	"rift/internal/protocol"
)

var (
	// ErrNotInstalled is in the error of a Start for want of the agent's program.
	ErrNotInstalled   = errors.New("not installed")
	ErrNotImplemented = errors.New("not implemented")
	ErrUnknownRequest = errors.New("no pending permission request with this id")
	ErrClosed         = errors.New("agent session closed")
	// ErrNoAnswer means the agent finished a side question without an answer.
	ErrNoAnswer = errors.New("no answer")
)

type Adapter interface {
	Kind() protocol.AgentKind
	Detect(ctx context.Context) protocol.AgentInfo
	Start(ctx context.Context, spec SessionSpec) (Session, error)
	// Commands lists the slash commands the engine accepts in workdir; ErrNotImplemented if it has none to offer.
	Commands(ctx context.Context, workdir string) ([]protocol.SlashCommand, error)
}

// EnvCommandLister is an optional interface for adapters that accept a prepared base environment for Commands.
type EnvCommandLister interface {
	CommandsWithEnv(ctx context.Context, workdir string, baseEnv []string) ([]protocol.SlashCommand, error)
}

// ProxyEnv is what an agent signed in with its own account needs in its environment, which is env, to go out as the user
// set it; nil when it needs nothing. release ends it once the process has.
type ProxyEnv func(env []string) (vars []string, release func())

type SessionSpec struct {
	// SessionID is the agent-side conversation id; Resume continues it instead of creating it.
	SessionID string
	Resume    bool
	// ForkFrom starts SessionID as a copy of this conversation, cut after the agent message ForkAt.
	ForkFrom string
	ForkAt   string
	Workdir  string
	Model    string
	// Effort is the reasoning effort; empty leaves it to the agent.
	Effort protocol.Effort
	// Plan starts the agent in plan mode; false starts it in its normal mode, also when resuming.
	Plan bool
	// ToolsConfig is an MCP config file with riftd's agent tools; empty starts the agent without them.
	ToolsConfig string
	// RiftTools has ToolsConfig's server tell which variables there are and keep memories, for agents not given that
	// server otherwise.
	RiftTools bool
	// Brief is a file for the agent's system prompt: its place among other tasks, how to remember with ToolsConfig's
	// server and what there is. With OwnMemoryOff the agent's own memory is off.
	Brief        string
	OwnMemoryOff bool
	// AskCommands are commands the agent asks about before running, whatever its user's own settings allow.
	AskCommands []string
	// Guard names files the agent may not open, whatever its user's own settings allow; nil names none.
	Guard *policy.Guard
	// DisallowedTools disables built-in CLI tools (used when tools execute remotely via MCP).
	DisallowedTools []string
	// MCPConfig is passed via --mcp-config: a JSON string or the path of a JSON file (e.g. the loopback rift_exec tunnel).
	MCPConfig string
	// StrictMCPConfig loads only servers declared in MCPConfig.
	StrictMCPConfig bool
	// BaseEnv replaces the inherited process environment when non-nil (prepared by agent startup env scripts, decision 0114).
	BaseEnv []string
	// Proxy is set by the adapter: what sends the agent through this device's proxy entry (decision 0202).
	Proxy []string
	// Env carries extra environment variables for non-OAuth provider runs (never for OAuth subscription).
	Env []string
	// CustomProvider marks a non-OAuth provider run (M5-B); false means OAuth subscription where ANTHROPIC_BASE_URL is strictly forbidden (decision 0071).
	CustomProvider bool
	// Extensions are the skills and MCP servers Rift gives the task; nil leaves the agent's own setup untouched.
	Extensions *Extensions
	// OnProcess is told of each process started that runs commands for the agent; what it returns is called once that
	// has ended. Nil is fine, see Began.
	OnProcess func(pid int) (gone func())
	// AgentHome is the agent's config folder for this task when it is not the agent's own (agy's --gemini-dir).
	AgentHome string
}

// Began tells OnProcess of a process and returns what to call once it has ended.
func (s SessionSpec) Began(pid int) (gone func()) {
	if s.OnProcess == nil {
		return func() {}
	}
	return s.OnProcess(pid)
}

// Extensions is what a task loads besides its project's own skills and MCP servers (plan agent-extensions).
type Extensions struct {
	// HostAllowed also loads what the agents installed on this device themselves.
	HostAllowed bool
	Skills      []SkillDir
	// MCP maps a server name to its config in Claude Code's mcpServers form.
	MCP map[string]json.RawMessage
	// Skipped says, for the task's log, which entries could not be loaded this time.
	Skipped []string
	// ClaudePlugins and ClaudeSkills are what Claude Code installed here, to switch off when HostAllowed is false.
	ClaudePlugins []string
	ClaudeSkills  []string
}

// SkillDir is one skill folder, named as the agents will address it.
type SkillDir struct {
	Name string
	Dir  string
}

// Carded is implemented by adapters that say what their agent can do and keeps to (decision 0267).
type Carded interface {
	Card() protocol.AgentCard
}

// CardOf is what a says of its agent: nothing, which is the careful answer to everything, when it says nothing.
func CardOf(a Adapter) protocol.AgentCard {
	if c, ok := a.(Carded); ok {
		return c.Card()
	}
	return protocol.AgentCard{}
}

// PlanController is implemented by sessions that can enter and leave plan mode while running.
type PlanController interface {
	SetPlanMode(ctx context.Context, on bool) error
}

// ModelController is implemented by sessions that can switch models while running.
type ModelController interface {
	SetModel(ctx context.Context, model string) error
}

// EffortController is implemented by sessions that can change reasoning effort while running; empty is the agent's default.
type EffortController interface {
	SetEffort(ctx context.Context, effort protocol.Effort) error
}

// DetectForgetter is implemented by adapters that cache Detect; an install or a sign-in calls it.
type DetectForgetter interface {
	ForgetDetect()
}

// DetectRenewer is implemented by adapters whose Detect may give an answer from before: with it the next is of now.
type DetectRenewer interface {
	RenewDetect(ctx context.Context)
}

// RecordDeleter is implemented by adapters whose agent keeps its conversations in the home riftd runs it with: once a
// task is deleted nobody can continue them there (decision 0129).
type RecordDeleter interface {
	// DeleteRecord deletes conversation sessionID and those of its sub-agents from home; one that is not there is no error.
	DeleteRecord(ctx context.Context, home, sessionID string) error
}

// RecordFinder is implemented by adapters that can tell whether their agent has a conversation without starting it.
type RecordFinder interface {
	// HasRecord is whether the agent, started as spec says, has conversation spec.SessionID.
	HasRecord(spec SessionSpec) (bool, error)
	// ReadRecord is which of the messages ids that conversation has. One whose agent was ended right at its beginning
	// can be there with no message at all, and some is false then: it cannot be gone on with, and its id is taken.
	ReadRecord(spec SessionSpec, ids ...string) (held map[string]bool, some bool, err error)
}

// SessionIDProvider is implemented by sessions whose agent assigns its own conversation ID (e.g. agy ACP).
type SessionIDProvider interface {
	SessionID() string
}

// StepController is implemented by sessions that can stop or background one running step.
type StepController interface {
	// StopTask stops the agent task with this id.
	StopTask(ctx context.Context, taskID string) error
	// BackgroundTask moves the running tool call to the background; false means the agent did not move it.
	BackgroundTask(ctx context.Context, toolUseID string) (bool, error)
}

// OutputReader is implemented by sessions that can read the output of a background command.
type OutputReader interface {
	TaskOutput(ctx context.Context, taskID string) (protocol.StepOutput, error)
}

// SideExchange is an earlier side question and its answer, sent as history with the next one.
type SideExchange struct {
	Question string
	Answer   string
}

// SideAsker is implemented by sessions that can answer a question beside the conversation without entering it.
type SideAsker interface {
	SideQuestion(ctx context.Context, question string, history []SideExchange) (string, error)
}

// Titler is implemented by sessions that can name their conversation beside it, without entering it.
type Titler interface {
	// Title names the conversation content is taken from; ErrNoAnswer when the agent finds no name.
	Title(ctx context.Context, content string) (string, error)
}

// ContextReader is implemented by sessions that can say how much of the model's context the conversation takes up.
type ContextReader interface {
	ContextUsage(ctx context.Context) (protocol.ContextUsage, error)
}

// FileRewinder is implemented by sessions whose agent keeps a checkpoint of the files it changes for each user message.
type FileRewinder interface {
	// RewindFiles puts the files the agent changed back to how they were when userMsgID was sent; dryRun only says which.
	RewindFiles(ctx context.Context, userMsgID string, dryRun bool) (FileRewind, error)
}

// FileRewind is what putting files back changes or would change; CanRewind false comes with the agent's Reason.
type FileRewind struct {
	CanRewind  bool
	Reason     string
	Files      []string
	Insertions int
	Deletions  int
}

// RefusedError carries the agent's own reason for rejecting a control request.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

// Attachment is one file attached to a user message on the execution device.
type Attachment struct {
	ID   string
	Name string
	MIME string
	Size int64
	Kind protocol.AttachmentKind
	Path string
}

// UserInput is one user turn sent to an agent session.
type UserInput struct {
	// ID is the message's id in the agent, given by riftd; empty lets the agent pick one.
	ID          string
	Text        string
	Attachments []Attachment
}

// TextWithFiles lists the attachments by path after the text, for agents that read files with their own tools.
func TextWithFiles(in UserInput) string {
	if len(in.Attachments) == 0 {
		return in.Text
	}
	var b strings.Builder
	if in.Text != "" {
		b.WriteString(in.Text)
		b.WriteString("\n\n")
	}
	b.WriteString("[附带文件]")
	for _, f := range in.Attachments {
		fmt.Fprintf(&b, "\n- %s (%s): %s", f.Name, f.MIME, f.Path)
	}
	return b.String()
}

// Session is one running agent process. Events carry only the type-specific fields;
// the task manager assigns TaskID, Seq and TS.
type Session interface {
	Send(ctx context.Context, in UserInput) error
	Events() <-chan protocol.Event
	// Respond settles a permission request; on allow a non-nil updatedInput replaces the tool input.
	Respond(ctx context.Context, requestID string, d protocol.Decision, message string, updatedInput map[string]any) error
	Interrupt(ctx context.Context) error
	// Done is closed once the process has exited and Events has been closed.
	Done() <-chan struct{}
	Close() error
}

type sharedUserKey struct{}

// WithSharedUser marks ctx as acting for a user the device is shared with, not its owner.
func WithSharedUser(ctx context.Context) context.Context {
	return context.WithValue(ctx, sharedUserKey{}, true)
}

// SharedUser reports whether ctx acts for a user the device is shared with.
func SharedUser(ctx context.Context) bool {
	v, _ := ctx.Value(sharedUserKey{}).(bool)
	return v
}
