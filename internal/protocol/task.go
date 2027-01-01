package protocol

import "encoding/json"

type PermissionMode string

const (
	PermissionAsk  PermissionMode = "ask"
	PermissionAuto PermissionMode = "auto"
	PermissionAll  PermissionMode = "all"
)

func (m PermissionMode) Valid() bool {
	return m == PermissionAsk || m == PermissionAuto || m == PermissionAll
}

type TaskStatus string

const (
	TaskRunning     TaskStatus = "running"
	TaskWaiting     TaskStatus = "waiting"
	TaskIdle        TaskStatus = "idle"
	TaskError       TaskStatus = "error"
	TaskInterrupted TaskStatus = "interrupted"
)

// CutCause is what cut a turn off.
type CutCause string

const (
	CutSleep CutCause = "sleep"
	// CutRestart is a restart of riftd or of the computer.
	CutRestart CutCause = "restart"
	// CutUnknown says only that the turn did not get to its end.
	CutUnknown CutCause = ""
)

// CutOff says that a task was cut off at its work and waits for the user to have it go on (decision 0223).
type CutOff struct {
	// ID names this one, so that of several clients only the first has it go on.
	ID    string   `json:"id"`
	Cause CutCause `json:"cause,omitempty"`
	At    string   `json:"at"`
	// Break is the same for all tasks one sleep or restart cut off: the user is told of them once.
	Break string `json:"break"`
	// Later means that the user does not want to be reminded.
	Later bool `json:"later,omitempty"`
	// Going means that it goes on as soon as the network is back.
	Going bool `json:"going,omitempty"`
	// Failed is why it could not go on when the user last wanted it to.
	Failed string `json:"failed,omitempty"`
	// HeldQueue means that the queue was only paused by this.
	HeldQueue bool `json:"held_queue,omitempty"`
	// Noted means that the one who gave the task its work has been told.
	Noted bool `json:"noted,omitempty"`
}

// ContinueTaskRequest names the CutOff the user looked at.
type ContinueTaskRequest struct {
	CutOffID string `json:"cut_off_id"`
}

type Task struct {
	ID             string         `json:"id"`
	Title          string         `json:"title"`
	Agent          AgentKind      `json:"agent"`
	Workdir        string         `json:"workdir"`
	PermissionMode PermissionMode `json:"permission_mode"`
	Status         TaskStatus     `json:"status"`
	AgentSessionID string         `json:"agent_session_id"`
	Model          string         `json:"model"`
	CreatedAt      string         `json:"created_at"`
	UpdatedAt      string         `json:"updated_at"`
	LastSeq        int64          `json:"last_seq"`
	LastError      string         `json:"last_error"`
	// Archived tasks are hidden from task lists by default (decision 0055).
	Archived bool `json:"archived"`
	// PlanMode is true while the agent only plans and waits for the user to approve the plan.
	PlanMode bool `json:"plan_mode,omitempty"`
	// CreatedBy is the user ID of whoever this device was shared with; empty for the device owner.
	CreatedBy     string `json:"created_by,omitempty"`
	CreatedByName string `json:"created_by_name,omitempty"`
	// Chat tasks run in a folder riftd made for them instead of a project (decision 0070).
	Chat bool `json:"chat,omitempty"`
	// AgentDeviceID is the server device ID hosting the agent process; empty means this execution device.
	AgentDeviceID string `json:"agent_device_id,omitempty"`
	// ProviderID selects a model provider (reserved for M5-B); empty uses the agent's default login.
	ProviderID string `json:"provider_id,omitempty"`
	// Effort is the reasoning effort the agent runs with; empty is the agent's default (decision 0090).
	Effort Effort `json:"effort,omitempty"`
	// ForkedFromTaskID and ForkedFromSeq say which task and turn_done this task was forked from.
	ForkedFromTaskID string `json:"forked_from_task_id,omitempty"`
	ForkedFromSeq    int64  `json:"forked_from_seq,omitempty"`
	// WorktreeOf is the project a task in a riftd-made git worktree belongs to; Branch is the worktree's branch.
	WorktreeOf string `json:"worktree_of,omitempty"`
	Branch     string `json:"branch,omitempty"`
	// WorktreeBase is the branch Branch started from; empty means the project's HEAD, or a task older than the field.
	WorktreeBase string `json:"worktree_base,omitempty"`
	// WorktreeRepos are the repositories with a worktree in Workdir when WorktreeOf is a project group (decision 0138).
	WorktreeRepos []TaskRepo `json:"worktree_repos,omitempty"`
	// ContextTokens of ContextMaxTokens is the context the agent used when its last turn ended; 0 means not known.
	ContextTokens    int64 `json:"context_tokens,omitempty"`
	ContextMaxTokens int64 `json:"context_max_tokens,omitempty"`
	// AgentHome is the config folder the agent runs with when it is not the agent's own; kept so a resume finds the conversation.
	AgentHome string `json:"-"`
	// PinnedAt is when the task's creator pinned it to the top of task lists; empty means not pinned (decision 0130).
	PinnedAt string `json:"pinned_at,omitempty"`
	// ActiveAt is when the user last sent something or a turn last ended, which task lists go by (decision 0150).
	ActiveAt string `json:"active_at,omitempty"`
	// SeenAt is the UpdatedAt of the task as its creator last looked at it, and OpenedAt when they last had it open, on
	// whichever client (decision 0191).
	SeenAt   string `json:"seen_at,omitempty"`
	OpenedAt string `json:"opened_at,omitempty"`
	// ReadTo is up to when the user has read the conversation of a boss, on whichever client, and Unread how many of its
	// answers came after that; no other task has them (decision 0235).
	ReadTo string `json:"read_to,omitempty"`
	Unread int    `json:"unread,omitempty"`
	// BackgroundRunning is how many commands and sub-agents run in the background, also after a turn ended; Status
	// does not follow it (decision 0162). It is not stored: they end with the agent's process.
	BackgroundRunning int `json:"background_running,omitempty"`
	// Waits is set while all the task does is wait for commands, for a minute and longer (decision 0282). It is not stored.
	Waits *TaskWait `json:"waits,omitempty"`
	// KeptBy are the bosses, by category, whose limit on models holds for it, whether they have one now or not; none for
	// what the user began themselves (decision 0268).
	KeptBy []string `json:"kept_by,omitempty"`
	// ParentTaskID is the task whose agent started this one; Role is what the task is for (decision 0204).
	ParentTaskID string `json:"parent_task_id,omitempty"`
	// ParentDeviceID is the device that task is on when it is another one, and ParentRole then what it is for.
	ParentDeviceID string   `json:"parent_device_id,omitempty"`
	ParentRole     TaskRole `json:"parent_role,omitempty"`
	Role           TaskRole `json:"role,omitempty"`
	// CategoryID is the category a boss looks after. A task has it when it works for another boss than the one its project
	// belongs to; for any other the project says it.
	CategoryID string `json:"category_id,omitempty"`
	// Hushed means that what the task has just come to is no reason to notify the user (decision 0204).
	Hushed bool `json:"hushed,omitempty"`
	// Passing is set with Hushed when that is only because the last turn of a boss had nothing for the user in it. What it
	// said before may still be news to a client that was away (decision 0290).
	Passing bool `json:"passing,omitempty"`
	// CutOff is set while Status is interrupted because something other than the user cut the turn off.
	CutOff *CutOff `json:"cut_off,omitempty"`
	// LineStop is what keeps what waits for this boss from beginning, for the user to be told; it is left out in the boss's
	// quiet hours (decision 0270).
	LineStop *QueueStop `json:"line_stop,omitempty"`
	// Work is the work the task belongs to. WaitsFor is what its messages wait for, and Holds that others wait, or would, for
	// it (decision 0296). None of them is stored.
	Work     *WorkRef   `json:"work,omitempty"`
	WaitsFor *PlaceWait `json:"waits_for,omitempty"`
	Holds    *PlaceHold `json:"holds,omitempty"`
}

// WaitKind is what a task waits for; one a client does not know reads like WaitCommand.
type WaitKind string

const (
	// WaitChecks are checks that run elsewhere, as on GitHub.
	WaitChecks WaitKind = "checks"
	WaitTests  WaitKind = "tests"
	WaitBuild  WaitKind = "build"
	// WaitCommand is any other command, and several that wait for different things.
	WaitCommand WaitKind = "command"
)

// TaskWait is what a task waits for and since when.
type TaskWait struct {
	Kind  WaitKind `json:"kind"`
	Since string   `json:"since"`
	// Background is whether its turn is over: what is sent to it then is seen at once.
	Background bool `json:"background,omitempty"`
	// LetsIn is from when on a message that is queued goes in, with the command left to go on in the background; empty when
	// it waits for the end of the turn.
	LetsIn string `json:"lets_in,omitempty"`
}

// TaskRepo is one repository of a project group a task works in: its folder name, and the branch its worktree started from.
type TaskRepo struct {
	Name string `json:"name"`
	Base string `json:"base,omitempty"`
}

type EventType string

const (
	EventUserMessage        EventType = "user_message"
	EventTextDelta          EventType = "text_delta"
	EventAssistantText      EventType = "assistant_text"
	EventToolCall           EventType = "tool_call"
	EventToolResult         EventType = "tool_result"
	EventPermissionRequest  EventType = "permission_request"
	EventPermissionResolved EventType = "permission_resolved"
	EventTurnDone           EventType = "turn_done"
	EventStatus             EventType = "status"
	EventError              EventType = "error"
	EventRaw                EventType = "raw"
	// EventTitle records a rename; Text is the new title.
	EventTitle EventType = "title"
	// EventQueue carries the task's whole message queue after every change.
	EventQueue EventType = "queue"
	// EventTaskStarted says a tool call (ToolUseID) runs as agent task AgentTaskID; it is sent
	// again with Background set when the step moves to the background.
	EventTaskStarted EventType = "task_started"
	// EventTaskFinished ends an agent task with StepStatus; Text is the agent's summary.
	EventTaskFinished EventType = "task_finished"
	// EventInitScriptStart opens a project init script run; Text is the first message waiting for the agent.
	EventInitScriptStart EventType = "init_script_start"
	// EventInitScriptOutput carries a chunk of the script's combined stdout and stderr in Text.
	EventInitScriptOutput EventType = "init_script_output"
	// EventInitScriptDone ends the run; on failure IsError is set and Text says why.
	EventInitScriptDone EventType = "init_script_done"
	// EventPlanMode says the agent entered or left plan mode; PlanMode is the new state.
	EventPlanMode EventType = "plan_mode"
	// EventModel records a runtime model switch; Model is the new model ID.
	EventModel EventType = "model"
	// EventEffort records a runtime reasoning effort change; Effort is the new level, empty for the default.
	EventEffort EventType = "effort"
	// EventAPIRetry says a model request failed and the agent will retry it; only the Retry fields and
	// HTTPStatus are set, never the error text (decision 0085).
	EventAPIRetry EventType = "api_retry"
	// EventThinkingDelta streams the agent's thinking in Text; models that keep their thinking private send none.
	EventThinkingDelta EventType = "thinking_delta"
	// EventThinking closes one stretch of thinking with its whole Text, which replaces the deltas.
	EventThinking EventType = "thinking"
	// EventForked follows the history a forked task copied; Text is the source task's title.
	EventForked EventType = "forked"
	// EventRewound records a rewind to the user_message Rewind.ToSeq; Text is that message's text.
	EventRewound EventType = "rewound"
	// EventAnswer is another task's own answer, From it, to the user's Question in this conversation.
	EventAnswer EventType = "answer"
	// EventNotice is a line riftd adds to the task's log for the user, such as a skill that could not be loaded; Text says it.
	EventNotice EventType = "notice"
	// EventMemory: the agent changed what it remembers.
	EventMemory EventType = "memory_saved"
	// EventLegacyMemory: the agent goes on with memories of its own until the user has imported or skipped them.
	EventLegacyMemory EventType = "legacy_memory"
	// EventAsked notes, in the conversation of a boss, which words of the user led to the work it just gave away
	// (Asked). Clients do not show it (decision 0257).
	EventAsked EventType = "asked"
	// EventSettled says, in the conversation of a boss, what it just took from the board by the user's words (Settled).
	EventSettled EventType = "settled"
	// EventWork says, in the conversation of a boss, what became of a work (Work).
	EventWork EventType = "work"
)

// TurnWord says how a turn a boss was woken for reaches the user. Without one, or with one a client does not know, it is
// shown like any other (decision 0290).
type TurnWord string

const (
	// WordProgress asks nothing of the user: it goes into one line with those beside it, and neither counts nor notifies.
	WordProgress TurnWord = "progress"
	// WordDecide has something for them to decide, WordReady something to try, WordRead something to read.
	WordDecide TurnWord = "decide"
	WordReady  TurnWord = "ready"
	WordRead   TurnWord = "read"
	// WordStuck is that the boss cannot get on by itself, WordFailed that work broke down and nobody goes on with it.
	WordStuck  TurnWord = "stuck"
	WordFailed TurnWord = "failed"
	// WordAsked is what the user wanted to be told of.
	WordAsked TurnWord = "asked"
)

// StepStatus is how an agent task ended.
type StepStatus string

const (
	StepCompleted StepStatus = "completed"
	StepFailed    StepStatus = "failed"
	StepStopped   StepStatus = "stopped"
)

type Decision string

const (
	DecisionAllow Decision = "allow"
	DecisionDeny  Decision = "deny"
)

// ResolveReason says who settled a permission request.
type ResolveReason string

const (
	ResolvedByUser      ResolveReason = "user"
	ResolvedByPolicy    ResolveReason = "auto"
	ResolvedByCancel    ResolveReason = "cancelled"
	ResolvedByExpiry    ResolveReason = "expired"
	ResolvedByInterrupt ResolveReason = "interrupt"
)

// Event is one entry of a task's append-only log; which fields are set depends on Type.
type Event struct {
	TaskID          string         `json:"task_id"`
	Seq             int64          `json:"seq"`
	TS              string         `json:"ts"`
	Type            EventType      `json:"type"`
	Text            string         `json:"text,omitempty"`
	RequestID       string         `json:"request_id,omitempty"`
	Tool            string         `json:"tool,omitempty"`
	ToolUseID       string         `json:"tool_use_id,omitempty"`
	Input           map[string]any `json:"input,omitempty"`
	IsError         bool           `json:"is_error,omitempty"`
	Decision        Decision       `json:"decision,omitempty"`
	Reason          ResolveReason  `json:"reason,omitempty"`
	SuggestedPrefix string         `json:"suggested_prefix,omitempty"`
	// SuggestedReadDir is set on a request to read outside the allowlist: the folder "always allow" would remember.
	SuggestedReadDir string `json:"suggested_read_dir,omitempty"`
	// EnvVars is set on a request to run a command that uses variables of the account (decision 0180).
	EnvVars []EnvVarRef `json:"env_vars,omitempty"`
	// EnvSaves is set on a request to run a command that saves a variable; HasValue means it replaces the value here.
	EnvSaves []EnvVarRef `json:"env_saves,omitempty"`
	// Work is set on work.
	Work *WorkNote `json:"work,omitempty"`
	// NewProject is what a permission_request would make, and where; the user agrees to just that.
	NewProject *ProjectPlan `json:"new_project,omitempty"`
	// Auto is set on a permission_request riftd settles itself: nobody is asked.
	Auto bool `json:"auto,omitempty"`
	// Answers is set on a permission_resolved that answered AskUserQuestion.
	Answers  map[string]any `json:"answers,omitempty"`
	PlanMode bool           `json:"plan_mode,omitempty"`
	Model    string         `json:"model,omitempty"`
	Effort   Effort         `json:"effort,omitempty"`
	// ParentToolUseID is set on events a sub-agent produced: the Agent tool call they belong to.
	ParentToolUseID string     `json:"parent_tool_use_id,omitempty"`
	Status          TaskStatus `json:"status,omitempty"`
	AgentTaskID     string     `json:"agent_task_id,omitempty"`
	Background      bool       `json:"background,omitempty"`
	StepStatus      StepStatus `json:"step_status,omitempty"`
	CostUSD         float64    `json:"cost_usd,omitempty"`
	// AgentMsgID on turn_done is the agent's id of the turn's last top-level message, where a fork resumes; on
	// user_message it is the message's own id, which the agent keeps its file checkpoint under.
	AgentMsgID string `json:"agent_msg_id,omitempty"`
	// Rewind is set on rewound events.
	Rewind *RewindInfo `json:"rewind,omitempty"`
	// RetryAttempt of RetryMax comes with api_retry, the next try RetryDelayMS later; HTTPStatus 0 means no response.
	RetryAttempt int             `json:"retry_attempt,omitempty"`
	RetryMax     int             `json:"retry_max,omitempty"`
	RetryDelayMS int64           `json:"retry_delay_ms,omitempty"`
	HTTPStatus   int             `json:"http_status,omitempty"`
	Raw          json.RawMessage `json:"raw,omitempty"`
	// Queue and QueuePaused are set on queue events; an empty queue is omitted.
	Queue       []QueuedMessage `json:"queue,omitempty"`
	QueuePaused bool            `json:"queue_paused,omitempty"`
	// Attachments carries lightweight metadata on user_message, init_script_start and tool_result events.
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	// ForkedTurns is the number of source turns before a fork; absent on forks made before it existed.
	ForkedTurns int `json:"forked_turns,omitempty"`
	// Memory is set on memory_saved events.
	Memory *MemoryNote `json:"memory,omitempty"`
	// From is set on a user_message the user did not write: the tasks it comes from.
	From []MessageFrom `json:"from,omitempty"`
	// Askers is set on a user_message of work given away: who is to hear what comes of the turn (decision 0259).
	Askers []Asker `json:"askers,omitempty"`
	// Asked is which words of the user led to the work of the tasks that a report, or what a boss says, is about; on asked
	// events, to the work just given away. It is for the user to see, and riftd alone writes it.
	Asked []AskedFor `json:"asked,omitempty"`
	// Switched is set on the notice from where on another agent goes on with the conversation (decision 0267).
	Switched *AgentSwitch `json:"switched,omitempty"`
	// Handover is set on the first user_message after that: what the agent was told of the conversation so far, and the
	// whole of it.
	Handover []AttachmentRef `json:"handover,omitempty"`
	// LimitOf is the boss, by its category, whose limit on models (decision 0268) an event is about: a notice of what was
	// not given away, an error that ended a turn, or a request to write to a task outside it, whose Text then says what a
	// yes means.
	LimitOf string `json:"limit_of,omitempty"`
	// CleanJob is what the user had cleaned that a notice in the boss's conversation is about.
	CleanJob string `json:"clean_job,omitempty"`
	// Settled is set on settled events.
	Settled *SettledNote `json:"settled,omitempty"`
	// Question is set on answer events.
	Question string `json:"question,omitempty"`
	// Carried marks an event from before the latest page that came with it because it still holds: the queue, and what
	// started each run still in the background (decision 0176). It is never stored.
	Carried bool `json:"carried,omitempty"`
	// Cut is set on the status event of a turn that was cut off, which Text says why; see Task.CutOff. On a turn_done it says
	// that the turn did not end well although the agent does not say so, on a task_finished that the process of the agent
	// went, or was going, before it could hear of that end (decision 0292).
	Cut bool `json:"cut,omitempty"`
	// Resumed is set on the user_message that has a cut off task go on: the user pressed a button and wrote nothing.
	Resumed bool `json:"resumed,omitempty"`
	// Word is set on the turn_done of a turn a boss was woken for: how it reaches the user.
	Word TurnWord `json:"word,omitempty"`
	// Broke is how an adapter tells the task manager that an error means the agent is gone or was lost; never serialized.
	Broke Broke `json:"-"`
	// Images hands a tool result's images from the agent adapter to the task manager, which stores
	// them as attachments; never serialized (decision 0065).
	Images []InlineImage `json:"-"`
}

// ActiveAt is when the activity happened that ev tells of, or empty when it tells of none (decision 0150).
func (ev Event) ActiveAt() string {
	switch {
	case ev.ParentToolUseID != "":
	case ev.Type == EventUserMessage, ev.Type == EventTurnDone,
		ev.Type == EventStatus && (ev.Status == TaskError || ev.Status == TaskInterrupted),
		ev.Type == EventPermissionResolved && len(ev.Answers) > 0:
		return ev.TS
	case ev.Type == EventQueue && len(ev.Queue) > 0:
		return ev.Queue[len(ev.Queue)-1].CreatedAt
	}
	return ""
}

// Broke is what became of the agent when an error event says so.
type Broke int

const (
	// BrokeExit means that the agent's process ended by itself, BrokeLink that the device it runs on was lost.
	BrokeExit Broke = iota + 1
	BrokeLink
)

// InlineImage is one decoded image an agent returned inside a tool result.
type InlineImage struct {
	MIME string
	Data []byte
}

// AttachmentKind distinguishes images from other files attached to a message.
type AttachmentKind string

const (
	AttachmentImage AttachmentKind = "image"
	AttachmentFile  AttachmentKind = "file"
)

// AttachmentRef is the lightweight metadata stored in events and queues; file bytes are fetched on demand.
type AttachmentRef struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	MIME string         `json:"mime"`
	Size int64          `json:"size"`
	Kind AttachmentKind `json:"kind"`
}

// PublishImageRequest is sent by riftd's agent tool to hand an image file to the user.
type PublishImageRequest struct {
	Path string `json:"path"`
}

// PublishImageResponse gives the address the agent embeds in its reply (decision 0066).
type PublishImageResponse struct {
	URL        string        `json:"url"`
	Attachment AttachmentRef `json:"attachment"`
}

// AttachmentURLPrefix starts the address of an image an agent published to its task.
const AttachmentURLPrefix = "rift-attachment://"

// QueuedMessage is a message riftd holds until the current turn ends.
type QueuedMessage struct {
	ID          string          `json:"id"`
	Text        string          `json:"text"`
	CreatedAt   string          `json:"created_at"`
	Attachments []AttachmentRef `json:"attachments,omitempty"`
	// From is set when the user did not write it: the tasks it comes from.
	From []MessageFrom `json:"from,omitempty"`
}

// SendMode says how a message sent during a turn is delivered.
type SendMode string

const (
	// SendQueue holds the message in riftd until the turn ends normally.
	SendQueue SendMode = "queue"
	// SendSteer hands the message to the running turn at once; the empty mode means the same.
	SendSteer SendMode = "steer"
)

type CreateTaskRequest struct {
	Workdir        string         `json:"workdir"`
	Agent          AgentKind      `json:"agent"`
	PermissionMode PermissionMode `json:"permission_mode"`
	Prompt         string         `json:"prompt"`
	Model          string         `json:"model,omitempty"`
	ClientMsgID    string         `json:"client_msg_id"`
	// SkipInitScript starts the agent without running the project's init script.
	SkipInitScript bool `json:"skip_init_script,omitempty"`
	// Plan starts the agent in plan mode: it writes a plan for the user to approve before changing anything.
	Plan bool `json:"plan,omitempty"`
	// AttachmentIDs claims staging attachments previously uploaded to POST /v1/attachments.
	AttachmentIDs []string `json:"attachment_ids,omitempty"`
	// Chat starts a conversation in a new folder of its own; Workdir must then be empty.
	Chat bool `json:"chat,omitempty"`
	// AgentDeviceID asks another device to host the agent process while files and commands stay here.
	AgentDeviceID string `json:"agent_device_id,omitempty"`
	// ProviderID selects a model provider (reserved for M5-B).
	ProviderID string `json:"provider_id,omitempty"`
	Effort     Effort `json:"effort,omitempty"`
	// ProfileID is ignored: desktops before decision 0123 still send it, and requests are decoded strictly.
	ProfileID string `json:"profile_id,omitempty"`
	// Worktree runs the task in a new git worktree of Workdir on a new branch.
	Worktree *NewWorktree `json:"worktree,omitempty"`
	// TodoID is the thing on the board the task is to do. One that TodoDeviceID keeps was handed to this device first, for a
	// task with the id TodoTaskID (decision 0281).
	TodoID       string `json:"todo_id,omitempty"`
	TodoDeviceID string `json:"todo_device_id,omitempty"`
	TodoTaskID   string `json:"todo_task_id,omitempty"`
}

// NewWorktree asks for a new task to run in a new git worktree on a new branch.
type NewWorktree struct {
	Branch string `json:"branch"`
	// Base is the local or remote-tracking branch (such as origin/dev) the new branch starts from; empty is HEAD.
	Base string `json:"base,omitempty"`
	// CarryChanges copies the project's uncommitted changes; only when Base is empty or the current branch.
	CarryChanges bool `json:"carry_changes,omitempty"`
	// Repos picks the repositories of a project group; none means every one that can, each from its default branch.
	Repos []NewWorktreeRepo `json:"repos,omitempty"`
}

// NewWorktreeRepo is one repository of a project group to make a worktree of; an empty Base is its default branch.
type NewWorktreeRepo struct {
	Name         string `json:"name"`
	Base         string `json:"base,omitempty"`
	CarryChanges bool   `json:"carry_changes,omitempty"`
}

// WorktreeRepoOption says whether one repository of a project group can get a worktree, and from where by default.
type WorktreeRepoOption struct {
	Name       string `json:"name"`
	Reason     string `json:"reason,omitempty"`
	Current    string `json:"current,omitempty"`
	Base       string `json:"base,omitempty"`
	HasChanges bool   `json:"has_changes"`
	// NoDefault means the repository lacks the group's default branch, so Base is another one.
	NoDefault bool `json:"no_default,omitempty"`
}

// WorktreeOptions says whether a new task in a project can get a new worktree (GET /v1/worktree-options).
type WorktreeOptions struct {
	OK            bool   `json:"ok"`
	Reason        string `json:"reason,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	// Current is the branch the project is on; empty when its HEAD is detached.
	Current string `json:"current,omitempty"`
	// Branches lists local branches, then remote-tracking ones.
	Branches   []string `json:"branches,omitempty"`
	HasChanges bool     `json:"has_changes"`
	// Root is the folder the worktree will be made under.
	Root string `json:"root,omitempty"`
	// Repos lists a project group's repositories; Current, Branches and HasChanges are not used then.
	Repos []WorktreeRepoOption `json:"repos,omitempty"`
}

// WorktreeBranches are the branches a new worktree can start from that match a search
// (GET /v1/worktree-branches?workdir=&q=&sort=), in the order BranchSort names.
type WorktreeBranches struct {
	Branches []WorktreeBranch `json:"branches"`
	// More means there are others; a longer search finds them.
	More bool `json:"more"`
}

// BranchSort is how found branches are ordered; empty is BranchShared.
type BranchSort string

const (
	// BranchShared puts those of most repositories first, then the latest worked on.
	BranchShared BranchSort = "shared"
	BranchRecent BranchSort = "recent"
	BranchName   BranchSort = "name"
)

// WorktreeBranch is a local or remote-tracking branch; Repos names the project group's repositories that have it.
type WorktreeBranch struct {
	Name  string   `json:"name"`
	Repos []string `json:"repos,omitempty"`
}

type SendMessageRequest struct {
	Text          string   `json:"text"`
	ClientMsgID   string   `json:"client_msg_id"`
	Mode          SendMode `json:"mode,omitempty"`
	AttachmentIDs []string `json:"attachment_ids,omitempty"`
}

// SendMessageResponse carries the queued message when the send was queued.
type SendMessageResponse struct {
	Queued *QueuedMessage `json:"queued,omitempty"`
}

type EditQueuedRequest struct {
	Text string `json:"text"`
}

type PermissionDecisionRequest struct {
	Decision     Decision `json:"decision"`
	AlwaysPrefix string   `json:"always_prefix,omitempty"`
	// AlwaysReadDir remembers the request's suggested_read_dir as a read-only directory of this device.
	AlwaysReadDir string `json:"always_read_dir,omitempty"`
	// AlwaysRiftAPI lets the task's agent call riftd's own interface from now on, on a rift_api request.
	AlwaysRiftAPI bool   `json:"always_rift_api,omitempty"`
	Message       string `json:"message,omitempty"`
	// Answers replies to AskUserQuestion: question text → chosen label or the user's own words, a list for multiSelect.
	Answers map[string]any `json:"answers,omitempty"`
}

// ReadDirs lists the directories the device owner let tasks read without making them projects.
type ReadDirs struct {
	Dirs []string `json:"dirs"`
}

type PermissionDecisionResponse struct {
	Decision Decision      `json:"decision"`
	Reason   ResolveReason `json:"reason"`
}

type SetPermissionModeRequest struct {
	PermissionMode PermissionMode `json:"permission_mode"`
}

type SetPlanModeRequest struct {
	Plan bool `json:"plan"`
}

type SetModelRequest struct {
	Model string `json:"model"`
}

// SetTaskProviderRequest switches a task to a model of another provider (PUT /v1/tasks/{id}/provider).
type SetTaskProviderRequest struct {
	ProviderID string `json:"provider_id"`
	Model      string `json:"model"`
}

// SetTaskAgentRequest has another agent go on with a task (PUT /v1/tasks/{id}/agent).
type SetTaskAgentRequest struct {
	Agent      AgentKind `json:"agent"`
	ProviderID string    `json:"provider_id,omitempty"`
	Model      string    `json:"model,omitempty"`
	Effort     Effort    `json:"effort,omitempty"`
}

// SetEffortRequest changes a task's reasoning effort; empty goes back to the agent's default.
type SetEffortRequest struct {
	Effort Effort `json:"effort"`
}

type SetTitleRequest struct {
	Title string `json:"title"`
}

// SetPinnedRequest pins a task to the top of task lists or takes it down again (decision 0130).
type SetPinnedRequest struct {
	Pinned bool `json:"pinned"`
}

// SetSeenRequest says what the task's creator has looked at; an empty time leaves its field alone (decision 0191). A
// client that knows nothing of ReadTo has read all it has seen (decision 0235).
type SetSeenRequest struct {
	SeenAt   string `json:"seen_at,omitempty"`
	OpenedAt string `json:"opened_at,omitempty"`
	ReadTo   string `json:"read_to,omitempty"`
	// Shown are the replies all of which has been on their screen, by the event each ended with. It says more than the
	// others, which also move on when they only want nothing marked as new any more (decision 0271).
	Shown []int64 `json:"shown,omitempty"`
}

// ArchiveTaskRequest is the optional body of POST /v1/tasks/{id}/archive. A chat is archived only with
// DeleteChatFolder, so a client that does not know archiving deletes the chat's folder cannot do it unasked.
type ArchiveTaskRequest struct {
	DeleteChatFolder bool `json:"delete_chat_folder,omitempty"`
	// DeleteWorktree also deletes a worktree task's worktree, and its branch when that is merged.
	DeleteWorktree bool `json:"delete_worktree,omitempty"`
}

// TaskGit is where a task's folder stands in git (GET /v1/tasks/{id}/git); all empty outside a repository.
type TaskGit struct {
	// Branch is the branch checked out now; Commit is set instead when HEAD is on none.
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
	// Worktree means the folder is in a linked worktree, whoever made it.
	Worktree bool `json:"worktree"`
	// Repos says it for each repository of a project group's task instead.
	Repos []RepoGit `json:"repos,omitempty"`
}

// RepoGit is the branch, or else the commit, one repository of a project group's task is on now.
type RepoGit struct {
	Name   string `json:"name"`
	Branch string `json:"branch,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// WorktreeStatus is what deleting a worktree task's worktree would lose (GET /v1/tasks/{id}/worktree-status).
type WorktreeStatus struct {
	Exists     bool   `json:"exists"`
	HasChanges bool   `json:"has_changes"`
	Branch     string `json:"branch,omitempty"`
	// BranchMerged means the branch is part of the project's HEAD, of origin's main branch or of the branch it started
	// from, and goes with the worktree.
	BranchMerged bool `json:"branch_merged"`
	// Blocker says why the worktree cannot be deleted now.
	Blocker string `json:"blocker,omitempty"`
	// Repos says it for each repository of a project group's task; HasChanges and BranchMerged then sum them up.
	Repos []RepoWorktreeStatus `json:"repos,omitempty"`
	// ExtraFiles are what else is in a project group task's folder, neither a repository nor a link to the group.
	ExtraFiles []string `json:"extra_files,omitempty"`
}

// RepoWorktreeStatus is what deleting one repository's worktree would lose.
type RepoWorktreeStatus struct {
	Name         string `json:"name"`
	HasChanges   bool   `json:"has_changes"`
	BranchMerged bool   `json:"branch_merged"`
}

// FolderState is what became of a folder when its task was deleted.
type FolderState string

const (
	FolderDeleted FolderState = "deleted"
	FolderKept    FolderState = "kept"
	FolderFailed  FolderState = "failed"
)

// FolderOutcome is what became of a deleted task's folder; Reason says why it is still there.
type FolderOutcome struct {
	State  FolderState `json:"state"`
	Reason string      `json:"reason,omitempty"`
}

// DeleteTaskResponse answers DELETE /v1/tasks/{id} (decision 0129): ChatFolder is set when a chat's folder was still
// there, Worktree when the request asked for the worktree to go too.
type DeleteTaskResponse struct {
	ChatFolder *FolderOutcome `json:"chat_folder,omitempty"`
	Worktree   *FolderOutcome `json:"worktree,omitempty"`
}

// TaskRemoved is the event stream's removed frame: the task was deleted.
type TaskRemoved struct {
	ID string `json:"id"`
}

// ArchiveTasksRequest archives every finished task in one project (POST /v1/tasks/archive).
type ArchiveTasksRequest struct {
	Workdir string `json:"workdir"`
}

// ArchiveTasksResponse lists the tasks this request archived.
type ArchiveTasksResponse struct {
	TaskIDs []string `json:"task_ids"`
}

// SlashCommand is one entry of GET /v1/commands; Name has no leading slash.
type SlashCommand struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	ArgumentHint string `json:"argument_hint"`
}

// AgentStartupEnv holds one agent's project-level startup environment settings (decision 0114).
type AgentStartupEnv struct {
	Script string `json:"script,omitempty"`
	// NoInherit skips the device-level default startup script when true.
	NoInherit bool `json:"no_inherit,omitempty"`
}

// DeviceAgentEnv holds a device's default startup environment scripts keyed by AgentKind.
type DeviceAgentEnv struct {
	Agents map[AgentKind]string `json:"agents"`
}

// AgentEnvScope chooses whether POST /v1/agent-env/test runs a device default or a project script.
type AgentEnvScope string

const (
	AgentEnvScopeDevice  AgentEnvScope = "device"
	AgentEnvScopeProject AgentEnvScope = "project"
)

// TestAgentEnvRequest tests an unsaved startup environment script without persisting it.
type TestAgentEnvRequest struct {
	Agent       AgentKind     `json:"agent"`
	Scope       AgentEnvScope `json:"scope"`
	ProjectPath string        `json:"project_path,omitempty"`
	Script      string        `json:"script"`
	NoInherit   bool          `json:"no_inherit,omitempty"`
}

// TestAgentEnvResponse reports sanitized test results (variable names only, never values).
type TestAgentEnvResponse struct {
	OK        bool     `json:"ok"`
	ExitCode  int      `json:"exit_code"`
	TimedOut  bool     `json:"timed_out,omitempty"`
	Error     string   `json:"error,omitempty"`
	Added     []string `json:"added,omitempty"`
	Changed   []string `json:"changed,omitempty"`
	Removed   []string `json:"removed,omitempty"`
	Warnings  []string `json:"warnings,omitempty"`
	Stderr    string   `json:"stderr,omitempty"`
	ElapsedMS int64    `json:"elapsed_ms,omitempty"`
}

// GroupMode is how a project finds its group among the projects of every device (decision 0130).
type GroupMode string

const (
	// GroupAuto goes by the repository, then by name.
	GroupAuto  GroupMode = "auto"
	GroupAlone GroupMode = "alone"
	// GroupWith is the group of the project DeviceID and Path name.
	GroupWith GroupMode = "with"
)

// ProjectGroup says which projects task lists show this one together with.
type ProjectGroup struct {
	Mode     GroupMode `json:"mode"`
	DeviceID string    `json:"device_id,omitempty"`
	Path     string    `json:"path,omitempty"`
}

// Project is an allowlisted directory with its settings (decision 0040).
type Project struct {
	Path string `json:"path"`
	// Name is the alias, or the last path segment when DefaultName is set.
	Name        string `json:"name"`
	DefaultName bool   `json:"default_name"`
	InitScript  string `json:"init_script"`
	// AgentStartupEnv holds per-agent startup environment overrides for this project (decision 0114).
	AgentStartupEnv map[AgentKind]AgentStartupEnv `json:"agent_startup_env,omitempty"`
	// LastUsedAt is when the latest task in this directory was created; empty if none.
	LastUsedAt string `json:"last_used_at,omitempty"`
	// Repo is the project's git origin without scheme, credentials, port or .git, such as github.com/x/y; RepoDir is the
	// project's folder inside the repository, empty at its root. riftd reads both; they cannot be set.
	Repo    string       `json:"repo,omitempty"`
	RepoDir string       `json:"repo_dir,omitempty"`
	Group   ProjectGroup `json:"group"`
	// MultiRepo marks a project group: a folder that is no repository itself and holds several (decision 0138).
	MultiRepo bool          `json:"multi_repo,omitempty"`
	Repos     []ProjectRepo `json:"repos,omitempty"`
	// DefaultBranch is the branch a project group's new worktrees start from where a repository has it.
	DefaultBranch string `json:"default_branch,omitempty"`
}

// RepoState is how far a project group's repository is.
type RepoState string

const (
	RepoReady   RepoState = "ready"
	RepoCloning RepoState = "cloning"
	RepoFailed  RepoState = "failed"
)

// ProjectRepo is a repository of a project group; URL and Error are only there until it is ready.
type ProjectRepo struct {
	Name  string    `json:"name"`
	State RepoState `json:"state"`
	URL   string    `json:"url,omitempty"`
	Error string    `json:"error,omitempty"`
}

// AddReposRequest clones repositories into the project group at Path (POST /v1/project-repos). Without Path a new group
// is made first: the folder Name in Parent, which when empty is riftd's own place for them.
type AddReposRequest struct {
	Path          string   `json:"path,omitempty"`
	Parent        string   `json:"parent,omitempty"`
	Name          string   `json:"name,omitempty"`
	DefaultBranch string   `json:"default_branch,omitempty"`
	URLs          []string `json:"urls"`
}

// RemoveRepoRequest drops a repository that is not downloaded yet (DELETE /v1/project-repos).
type RemoveRepoRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// RuleFileState says whether a rules file is there and can be edited.
type RuleFileState string

const (
	RuleFileMissing RuleFileState = "missing"
	RuleFileReady   RuleFileState = "ready"
	// RuleFileBlocked is one riftd neither reads nor writes; Problem says why.
	RuleFileBlocked RuleFileState = "blocked"
)

// The rules files a project group's top folder may have (decision 0283); no other name is accepted.
const (
	RulesAgents = "AGENTS.md"
	RulesClaude = "CLAUDE.md"
)

// RuleFile is one of them; Version tells its content apart from any other and is empty while there is no file.
type RuleFile struct {
	Name    string        `json:"name"`
	State   RuleFileState `json:"state"`
	Text    string        `json:"text,omitempty"`
	Version string        `json:"version,omitempty"`
	// ChangedAt is when the file was last written.
	ChangedAt string `json:"changed_at,omitempty"`
	Problem   string `json:"problem,omitempty"`
}

// AgentsUse is what a CLAUDE.md makes of the AGENTS.md next to it.
type AgentsUse string

const (
	// UseOnly is a CLAUDE.md that does nothing but name AGENTS.md; new tasks with worktrees go without it, as Claude Code
	// then reads AGENTS.md itself, while it does not follow what is named outside a task's folder.
	UseOnly AgentsUse = "only"
	// UseAlso is one with rules of its own that names it as well.
	UseAlso AgentsUse = "also"
	// UseSame is a link to it.
	UseSame AgentsUse = "same"
)

// ProjectRules are the rules files of a project group (GET /v1/project-rules?path=).
type ProjectRules struct {
	Path   string   `json:"path"`
	Agents RuleFile `json:"agents"`
	Claude RuleFile `json:"claude"`
	// ClaudeUses is empty when CLAUDE.md has nothing to do with AGENTS.md, or is not there.
	ClaudeUses AgentsUse `json:"claude_uses,omitempty"`
}

// SaveRulesRequest writes one of them (PUT /v1/project-rules); Version is that of the content the user was shown, and
// anything else there by now is left alone.
type SaveRulesRequest struct {
	Path    string `json:"path"`
	File    string `json:"file"`
	Text    string `json:"text"`
	Version string `json:"version"`
	// Clear is the user's word that the file is to be left empty.
	Clear bool `json:"clear,omitempty"`
}

// ChatRoot is where this device makes new chat folders; Default is true when the settings name none.
type ChatRoot struct {
	Path    string `json:"path"`
	Default bool   `json:"default"`
}

// SetChatRootRequest moves where new chat folders go; an empty Path restores the default.
type SetChatRootRequest struct {
	Path string `json:"path"`
}

// WorktreeRoot is where this device makes new git worktrees; Default is true when the settings name none.
type WorktreeRoot struct {
	Path    string `json:"path"`
	Default bool   `json:"default"`
}

// SetWorktreeRootRequest moves where new git worktrees go; an empty Path restores the default.
type SetWorktreeRootRequest struct {
	Path string `json:"path"`
}

// UpdateProjectRequest replaces a project's settings; an empty Name restores the default.
// A nil AgentStartupEnv, Group or DefaultBranch keeps what the project has, since older clients send neither.
type UpdateProjectRequest struct {
	Path string `json:"path"`
	Name string `json:"name"`
	// NameWas is the name as the client read it: with the same in Name the project keeps the one it has by now.
	NameWas         *string                       `json:"name_was,omitempty"`
	InitScript      string                        `json:"init_script"`
	AgentStartupEnv map[AgentKind]AgentStartupEnv `json:"agent_startup_env,omitempty"`
	Group           *ProjectGroup                 `json:"group,omitempty"`
	DefaultBranch   *string                       `json:"default_branch,omitempty"`
}

type WorkdirRequest struct {
	Path string `json:"path"`
}

// FolderList is one folder on a device and the folders directly inside it, for picking a project there.
type FolderList struct {
	Path string `json:"path"`
	// Parent is empty at the filesystem root.
	Parent string   `json:"parent"`
	Dirs   []Folder `json:"dirs"`
}

type Folder struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// ErrorCode names an error a client acts on instead of only showing it.
type ErrorCode string

// ErrorBackgroundRunning refuses to delete a task whose background work still runs; stop_background=1 deletes it anyway.
const ErrorBackgroundRunning ErrorCode = "background_running"

// ErrorLooksSecret refuses a plain variable whose value looks like a credential; plain_ok saves it anyway.
const ErrorLooksSecret ErrorCode = "looks_secret"

// ErrorRulesChanged refuses to save a rules file that is not as the user was shown it any more.
const ErrorRulesChanged ErrorCode = "rules_changed"

// ErrorRulesEmpty refuses to empty a rules file; clear does it anyway.
const ErrorRulesEmpty ErrorCode = "rules_empty"

type ErrorResponse struct {
	Error string    `json:"error"`
	Code  ErrorCode `json:"code,omitempty"`
}

// StepOutput is the end of a background command's output, as Claude Code reports it (at most the last 8 KiB).
type StepOutput struct {
	Output     string `json:"output"`
	TotalBytes int64  `json:"total_bytes"`
	Truncated  bool   `json:"truncated"`
}

// SideQuestionStatus is where a side question stands.
type SideQuestionStatus string

const (
	SideQuestionPending  SideQuestionStatus = "pending"
	SideQuestionAnswered SideQuestionStatus = "answered"
	SideQuestionFailed   SideQuestionStatus = "failed"
)

// SideQuestion is one question asked beside a task; it never enters the task's conversation.
type SideQuestion struct {
	ID         string             `json:"id"`
	Question   string             `json:"question"`
	Answer     string             `json:"answer"`
	Status     SideQuestionStatus `json:"status"`
	Error      string             `json:"error"`
	CreatedAt  string             `json:"created_at"`
	AnsweredAt string             `json:"answered_at"`
}

type AskSideQuestionRequest struct {
	Question string `json:"question"`
}

// FileKind is what a directory entry or a read file turned out to be.
type FileKind string

const (
	FileDir      FileKind = "dir"
	FileRegular  FileKind = "file"
	FileOther    FileKind = "other"
	FileText     FileKind = "text"
	FileImage    FileKind = "image"
	FileBinary   FileKind = "binary"
	FileTooLarge FileKind = "too_large"
)

// FileEntry is one item of a project directory; kind is dir, file or other (unreadable links, sockets).
type FileEntry struct {
	Name string   `json:"name"`
	Kind FileKind `json:"kind"`
	Size int64    `json:"size"`
}

// DirListing is a project directory, folders first; truncated means entries were left out.
type DirListing struct {
	Path      string      `json:"path"`
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated"`
}

// FileContent is a project file read for preview; text and image carry content, binary and too_large do not.
type FileContent struct {
	Path string   `json:"path"`
	Size int64    `json:"size"`
	Kind FileKind `json:"kind"`
	Text string   `json:"text,omitempty"`
	Mime string   `json:"mime,omitempty"`
	Data string   `json:"data,omitempty"`
}

// TaskSearchHit is one task found by GET /v1/tasks/search.
type TaskSearchHit struct {
	Task       Task `json:"task"`
	TitleMatch bool `json:"title_match"`
	// Seq is the first matching message's event; 0 when only the title matched.
	Seq     int64  `json:"seq"`
	Snippet string `json:"snippet"`
	// Matches counts the task's matching messages.
	Matches int `json:"matches"`
}

// TerminalMessageType names a terminal WebSocket text message (decision 0058); terminal bytes go in binary messages.
type TerminalMessageType string

const (
	TerminalResize TerminalMessageType = "resize"
	TerminalClose  TerminalMessageType = "close"
	TerminalHello  TerminalMessageType = "hello"
	TerminalExit   TerminalMessageType = "exit"
)

// TerminalMessage is a control message on GET /v1/tasks/{id}/terminal; which fields apply depends on Type.
type TerminalMessage struct {
	Type TerminalMessageType `json:"type"`
	Cols int                 `json:"cols,omitempty"`
	Rows int                 `json:"rows,omitempty"`
	// SessionID, Offset, Restarted and Truncated come with hello; Offset is where the replay starts.
	SessionID string `json:"session_id,omitempty"`
	Offset    int64  `json:"offset,omitempty"`
	Restarted bool   `json:"restarted,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	// Code comes with exit.
	Code int `json:"code,omitempty"`
}

// ContextUsage is how much of the model's context the conversation takes up.
type ContextUsage struct {
	Tokens     int64                  `json:"tokens"`
	MaxTokens  int64                  `json:"max_tokens"`
	Percent    float64                `json:"percent"`
	Categories []ContextUsageCategory `json:"categories,omitempty"`
	// Live is false when the agent is not running and this is what was read when its last turn ended.
	Live bool `json:"live"`
}

// ContextUsageCategory is one part of the context, such as the system prompt, tools or messages.
type ContextUsageCategory struct {
	Name   string `json:"name"`
	Tokens int64  `json:"tokens"`
}

// ForkOptions says what forking a task may do.
type ForkOptions struct {
	WorktreeOK     bool   `json:"worktree_ok"`
	WorktreeReason string `json:"worktree_reason,omitempty"`
	DefaultBranch  string `json:"default_branch,omitempty"`
	// Dirty is true when the task's directory has changes that are not committed.
	Dirty bool `json:"dirty,omitempty"`
}

// ForkTaskRequest forks a task at the end of one turn: AtSeq is that turn's turn_done.
type ForkTaskRequest struct {
	AtSeq       int64         `json:"at_seq"`
	Worktree    *ForkWorktree `json:"worktree,omitempty"`
	ClientMsgID string        `json:"client_msg_id"`
}

// RewindInfo says what a rewind went back on; with Conversation the events from ToSeq up to the rewound event are hidden.
type RewindInfo struct {
	ToSeq        int64 `json:"to_seq"`
	Conversation bool  `json:"conversation,omitempty"`
	Code         bool  `json:"code,omitempty"`
	// Turns is how many turns the conversation went back on.
	Turns int `json:"turns,omitempty"`
	// Files are the files put back, relative to the task's directory when inside it.
	Files []string `json:"files,omitempty"`
}

// RewindOptions says whether a task can go back to one of its messages, and which files that would put back.
type RewindOptions struct {
	ConversationOK     bool     `json:"conversation_ok"`
	ConversationReason string   `json:"conversation_reason,omitempty"`
	CodeOK             bool     `json:"code_ok"`
	CodeReason         string   `json:"code_reason,omitempty"`
	Files              []string `json:"files,omitempty"`
	Insertions         int      `json:"insertions,omitempty"`
	Deletions          int      `json:"deletions,omitempty"`
}

// RewindRequest goes back to the user_message AtSeq: its conversation, the files the agent changed since, or both.
type RewindRequest struct {
	AtSeq        int64 `json:"at_seq"`
	Conversation bool  `json:"conversation"`
	Code         bool  `json:"code"`
}

// ForkWorktree asks for the fork to run in a new git worktree on a new branch.
type ForkWorktree struct {
	Branch string `json:"branch"`
	// CarryChanges copies the uncommitted changes of the task's directory into the worktree.
	CarryChanges bool `json:"carry_changes,omitempty"`
}
