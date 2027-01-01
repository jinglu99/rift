package protocol

// TodoQueue is work a boss gave away while there was no room for more: it begins by itself, in the boss's words, as soon
// as there is (decision 0270).
type TodoQueue struct {
	// At is its place: the lowest goes first.
	At       int64  `json:"at"`
	QueuedAt string `json:"queued_at"`
	// Start is what the boss wrote.
	Start KeptStart `json:"start"`
	// Off means the user took it out of the line; what the boss wrote stays for when they begin it.
	Off bool `json:"off,omitempty"`
	// Stuck is why it could not begin when its turn came, for the user to read. Those behind it go on.
	Stuck string `json:"stuck,omitempty"`
	// TaskID is the id the task that does it is to have, settled before it is made, and DeviceID the other device that was
	// asked to make it at AskedAt: riftd looks whether that happened. Unsure means nobody can tell.
	TaskID   string `json:"task_id,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	AskedAt  string `json:"asked_at,omitempty"`
	Unsure   bool   `json:"unsure,omitempty"`

	// Ahead is how many go before it, worked out when it is read.
	Ahead int `json:"ahead,omitempty"`
	// WaitsFor is set while it waits for another task to be done with a folder of a work, room or not (decision 0296).
	WaitsFor *PlaceWait `json:"waits_for,omitempty"`
}

// QueueMove is what the user does with something in the line.
type QueueMove string

const (
	QueueFirst QueueMove = "first"
	QueueUp    QueueMove = "up"
	QueueDown  QueueMove = "down"
	// QueueOff takes it out, QueueOn puts it back at the end.
	QueueOff QueueMove = "off"
	QueueOn  QueueMove = "on"
)

// MoveTodoRequest changes the place of a thing in the line (POST /v1/todos/{id}/queue). Version, unless 0, is the one the
// user looked at.
type MoveTodoRequest struct {
	Version int64     `json:"version,omitempty"`
	Move    QueueMove `json:"move"`
}

// SetQueueRequest has the line of a boss stop or go on (POST /v1/categories/{id}/queue).
type SetQueueRequest struct {
	On bool `json:"on"`
}

// BossHands is how much a boss has at work, told by the device it lives on; the board, the page beside its conversation
// and riftd itself all go by this (decision 0270).
type BossHands struct {
	CategoryID string `json:"category_id"`
	// Limit is how many may be at work at a time.
	Limit int `json:"limit"`
	// Busy are the tasks at work, those that are no thing on the board as well. There may be more than Limit: what the
	// user begins does not wait.
	Busy []HandTask `json:"busy"`
	// Asking is how many stopped half way for the user. They take no place, but as many of them as Limit hold up the line.
	Asking int `json:"asking,omitempty"`
	// Waiting is how many are in the line.
	Waiting int `json:"waiting,omitempty"`
	// Stops are why nothing begins by itself; one with an Agent is for what goes to that agent's own login alone.
	Stops []QueueStop `json:"stops,omitempty"`
}

// HandTask is a task at work, on DeviceID when that is another device than the one that tells.
type HandTask struct {
	TaskID   string `json:"task_id"`
	DeviceID string `json:"device_id,omitempty"`
	Title    string `json:"title"`
}

// QueueStopWhy is what stopped a line.
type QueueStopWhy string

const (
	// StopUser is the user's own switch.
	StopUser QueueStopWhy = "user"
	// StopSpent is that an agent's account has nothing left for now.
	StopSpent QueueStopWhy = "spent"
	// StopFailing is that one after the other broke down right after it began.
	StopFailing QueueStopWhy = "failing"
)

// QueueStop holds up a line until the user has it go on.
type QueueStop struct {
	Why QueueStopWhy `json:"why"`
	At  string       `json:"at,omitempty"`
	// Agent is whose login has nothing left.
	Agent AgentKind `json:"agent,omitempty"`
	// Until is when that ends, as far as it said so in a way riftd can read; Resets is what it said.
	Until  string `json:"until,omitempty"`
	Resets string `json:"resets,omitempty"`
	// Tasks are those that broke down.
	Tasks []HandTask `json:"tasks,omitempty"`
}

// QueueRule is what the user's devices tell each other of the user's switch; the one with the higher N counts.
type QueueRule struct {
	N   int64 `json:"n"`
	Off bool  `json:"off"`
}
