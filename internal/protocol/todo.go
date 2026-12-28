package protocol

// TodoState is what is to become of one thing on the board.
type TodoState string

const (
	TodoNext  TodoState = "next"
	TodoDoing TodoState = "doing"
	// TodoLater is put aside until the user takes it back; TodoDropped is not to be done, and is kept so that nobody
	// brings it up again.
	TodoLater   TodoState = "later"
	TodoDone    TodoState = "done"
	TodoDropped TodoState = "dropped"
)

// TodoColumn is where a thing shows. TodoYou has what waits for the user, whatever its state.
type TodoColumn string

const (
	ColumnYou   TodoColumn = "you"
	ColumnNow   TodoColumn = "now"
	ColumnNext  TodoColumn = "next"
	ColumnLater TodoColumn = "later"
	ColumnDone  TodoColumn = "done"
)

// TodoWait is why a thing waits for the user.
type TodoWait string

const (
	WaitMajor   TodoWait = "major"
	WaitAsk     TodoWait = "ask"
	WaitTest    TodoWait = "test"
	WaitStopped TodoWait = "stopped"
	WaitRemind  TodoWait = "remind"
)

// Todo is one thing to be done, kept by the device it was added on: with no task until someone does it, then with the
// one that does (decision 0206).
type Todo struct {
	ID string `json:"id"`
	// Title, Text and Why are for the user to read: what it is, and what for.
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
	Why   string `json:"why,omitempty"`
	// Project is the path of the project it is about; empty for none.
	Project string    `json:"project,omitempty"`
	State   TodoState `json:"state"`
	// Major is why the user has to approve it before anyone starts; empty for an ordinary one.
	Major    string `json:"major,omitempty"`
	Approved bool   `json:"approved,omitempty"`
	// AddedBy is the task whose agent added it; missing when the user did.
	AddedBy *MessageFrom `json:"added_by,omitempty"`
	// Auto means Rift began it by itself, which it does once; Gen is how many times in a row such work has led to more.
	Auto bool `json:"auto,omitempty"`
	Gen  int  `json:"gen,omitempty"`
	// TaskID is the task that does it.
	TaskID string `json:"task_id,omitempty"`
	// Ready is how the user can try what was done; set, it waits for them to.
	Ready string `json:"ready,omitempty"`
	// Result is what came of it.
	Result string `json:"result,omitempty"`
	// Note is why it was put aside or dropped, RemindAt the day to ask about it again, as 2026-12-31.
	Note      string `json:"note,omitempty"`
	RemindAt  string `json:"remind_at,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	DoneAt    string `json:"done_at,omitempty"`
	Version   int64  `json:"version"`

	// What follows is worked out when it is read.
	CategoryID string     `json:"category_id,omitempty"`
	Column     TodoColumn `json:"column"`
	Wait       TodoWait   `json:"wait,omitempty"`
	// Card is what the agent that does it says about its work.
	Card *TaskCard `json:"card,omitempty"`
	// Clash names the files another task is changing as well.
	Clash []TodoClash `json:"clash,omitempty"`

	// Ask is where a boss asked for the user's yes, while that is open or has yet to be passed on; kept with the thing.
	Ask *TodoAsk `json:"ask,omitempty"`
}

// TodoAsk is how a boss brought something major to the user: its card shows in that conversation too, not only on the
// board (decision 0221).
type TodoAsk struct {
	// TaskID is that conversation, on DeviceID when that is another device than the one that keeps the thing.
	TaskID   string `json:"task_id"`
	DeviceID string `json:"device_id,omitempty"`
	// Answered means the user has said what is to become of it, and the boss has yet to be told.
	Answered bool `json:"answered,omitempty"`
	// Start is the work the boss was refused to give away before the user agreed: it begins in these words then.
	Start *KeptStart `json:"start,omitempty"`
}

// KeptStart is a call of start_task kept until the user agrees.
type KeptStart struct {
	Caller  HubCaller       `json:"caller"`
	Request AgentHubRequest `json:"request"`
	// Tried is set before it begins, which happens once.
	Tried bool `json:"tried,omitempty"`
}

// TodoSaid is what the user said when asked about something major.
type TodoSaid string

const (
	SaidYes     TodoSaid = "yes"
	SaidLater   TodoSaid = "later"
	SaidNo      TodoSaid = "no"
	SaidDone    TodoSaid = "done"
	SaidDeleted TodoSaid = "deleted"
)

// TodoAnswer tells the conversation that asked what the user said and what came of it.
type TodoAnswer struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Said  TodoSaid `json:"said"`
	// Note is the user's reason, or, when it Failed to begin, why.
	Note   string `json:"note,omitempty"`
	Failed bool   `json:"failed,omitempty"`
	// TaskID is the task that does it now, on DeviceID when that is another device than the one this is read on.
	TaskID   string `json:"task_id,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
}

// TodoClash is a file that two tasks at work are both changing.
type TodoClash struct {
	File   string `json:"file"`
	TaskID string `json:"task_id"`
	Title  string `json:"title"`
}

// TodoList answers GET /v1/todos: all that is not over, and a page of what is done, the latest first.
type TodoList struct {
	Todos []Todo `json:"todos"`
	// MoreDone means there are older ones that are done.
	MoreDone bool `json:"more_done,omitempty"`
}

// TodoChange adds a thing (POST /v1/todos) or changes one (PATCH /v1/todos/{id}); what is missing stays. Version has
// to be the one that was read.
type TodoChange struct {
	Version  int64      `json:"version,omitempty"`
	Title    *string    `json:"title,omitempty"`
	Text     *string    `json:"text,omitempty"`
	Why      *string    `json:"why,omitempty"`
	Project  *string    `json:"project,omitempty"`
	State    *TodoState `json:"state,omitempty"`
	Major    *string    `json:"major,omitempty"`
	Approved *bool      `json:"approved,omitempty"`
	Ready    *string    `json:"ready,omitempty"`
	Result   *string    `json:"result,omitempty"`
	Note     *string    `json:"note,omitempty"`
	RemindAt *string    `json:"remind_at,omitempty"`
}

// TodoText is what the user writes about a thing: what is still wrong with it (POST /v1/todos/{id}/back), or a question
// (POST /v1/todos/{id}/talk).
type TodoText struct {
	Text string `json:"text"`
}

// TodoStart begins a thing at once (POST /v1/todos/{id}/start). Version is the one the user looked at; a client from
// before sends none.
type TodoStart struct {
	Version int64 `json:"version,omitempty"`
}

// TodoTalk is one question about a thing and its answer.
type TodoTalk struct {
	Seq      int64  `json:"seq"`
	Question string `json:"question"`
	// Answer is empty until there is one.
	Answer string `json:"answer,omitempty"`
	Failed bool   `json:"failed,omitempty"`
	// From is the task whose agent answers; missing when a new one was asked.
	From *MessageFrom `json:"from,omitempty"`
	At   string       `json:"at"`
}
