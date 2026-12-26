package protocol

// TaskRole says what a task is for; empty is an ordinary one.
type TaskRole string

// RoleBoss is a task that hands work to others, sees to what they need and tells the user how it goes (decision 0204).
const RoleBoss TaskRole = "boss"

// RoleBossChat is a conversation of the user with a boss about one thing, beside the boss's own.
const RoleBossChat TaskRole = "boss_chat"

// MessageKind is why one task writes to another.
type MessageKind string

const (
	// MessageNote is something its agent wants the other to know or do.
	MessageNote MessageKind = "note"
	// MessageDone, MessageFailed, MessageStopped and MessageGone are riftd's own word on work a task had given away.
	MessageDone    MessageKind = "done"
	MessageFailed  MessageKind = "failed"
	MessageStopped MessageKind = "stopped"
	MessageGone    MessageKind = "gone"
	// MessageAnswer is a task's own answer to the user, on an answer event.
	MessageAnswer MessageKind = "answer"
	// MessageAgreed is what the user settled with a boss in a conversation beside its own, and confirmed.
	MessageAgreed MessageKind = "agreed"
)

// MessageFrom is the task a message comes from, on messages the user did not write.
type MessageFrom struct {
	TaskID string      `json:"task_id"`
	Title  string      `json:"title"`
	Kind   MessageKind `json:"kind"`
}

// TaskCard is what a task's agent says about its work, for the user and for other agents. riftd does not check it.
type TaskCard struct {
	// Did lists what is finished, oldest first.
	Did     []string `json:"did,omitempty"`
	Doing   string   `json:"doing,omitempty"`
	Next    string   `json:"next,omitempty"`
	Blocked string   `json:"blocked,omitempty"`
	// UpdatedAt is when the agent last wrote it.
	UpdatedAt string `json:"updated_at,omitempty"`
}

// HubAction is one of the tools with which an agent sees and reaches other tasks.
type HubAction string

const (
	HubList    HubAction = "list"
	HubRead    HubAction = "read"
	HubStart   HubAction = "start"
	HubMessage HubAction = "message"
	HubStop    HubAction = "stop"
	HubStatus  HubAction = "status"
	// HubClaim takes the turn at what a project has only one of, such as merging; HubRelease ends it.
	HubClaim   HubAction = "claim"
	HubRelease HubAction = "release"
	// HubWays reads or changes how the calling boss works.
	HubWays HubAction = "ways"
	// HubAsk has another task answer the user; HubHandOver gives a boss what was settled beside its conversation.
	HubAsk      HubAction = "ask"
	HubHandOver HubAction = "hand_over"
	// HubTodos, HubTodoAdd, HubTodoChange and HubTodoTake are for the board: list it, add to it, change one, do one.
	HubTodos      HubAction = "todos"
	HubTodoAdd    HubAction = "todo_add"
	HubTodoChange HubAction = "todo_change"
	HubTodoTake   HubAction = "todo_take"
)

// AgentHubRequest is a call of such a tool (POST /v1/agent/hub); which fields apply depends on Action.
type AgentHubRequest struct {
	Action HubAction `json:"action"`
	// TaskID is the task to read, write to or stop.
	TaskID string `json:"task_id,omitempty"`
	// Query and Project narrow list down; Project also says where start works.
	Query   string `json:"query,omitempty"`
	Project string `json:"project,omitempty"`
	// Text is the message, what the new task is to do, or what the turn is for.
	Text  string    `json:"text,omitempty"`
	Agent AgentKind `json:"agent,omitempty"`
	Model string    `json:"model,omitempty"`
	// Branch has the new task work on a new branch in a worktree of its own, started from Base.
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	// Did adds one line to the finished part of the card; the others replace what is there.
	Did     string  `json:"did,omitempty"`
	Doing   *string `json:"doing,omitempty"`
	Next    *string `json:"next,omitempty"`
	Blocked *string `json:"blocked,omitempty"`
	// TodoID is the thing on the board to change, take or have the new task do; Todo is what to add or change.
	TodoID string      `json:"todo_id,omitempty"`
	Todo   *TodoChange `json:"todo,omitempty"`
	// Title says on the board, for the user, what a new task is to do; OffBoard keeps it off, as for a check or a merge.
	Title    string `json:"title,omitempty"`
	OffBoard bool   `json:"off_board,omitempty"`
	// Ways is what a boss changes about itself; nil only reads.
	Ways *WaysChange `json:"ways,omitempty"`
}

// AgentHubResponse is what the agent reads.
type AgentHubResponse struct {
	Text string `json:"text"`
}
