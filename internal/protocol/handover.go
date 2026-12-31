package protocol

// A thing on the board goes to the device that is to do it as it is, under the same id (decision 0278). The device it goes
// to fetches it from the board it is on: what the request says of it counts for nothing.

// TodoMove is set on a thing while it goes to another device, until it is known to be there or not. Nobody changes or
// begins it meanwhile.
type TodoMove struct {
	DeviceID string `json:"device_id"`
	// TaskID is the id the task that does it there is to have, or only that of this move when one that is there already takes
	// it, or nobody does it yet. From is the conversation here that gave it away; empty when the user or the other device
	// asked for it.
	TaskID string `json:"task_id"`
	From   string `json:"from,omitempty"`
	At     string `json:"at"`
	// Agreed means that the user agreed to it with this very move: when nothing comes of that, they have not.
	Agreed bool `json:"agreed,omitempty"`
	// Later means that they had put it aside until this move.
	Later bool `json:"later,omitempty"`
	// ByUser means that they handed it over themselves, to begin it there.
	ByUser bool `json:"by_user,omitempty"`
	// Given means that the other device has fetched it. Unsure means that nobody heard what became of it: riftd looks.
	Given  bool `json:"given,omitempty"`
	Unsure bool `json:"unsure,omitempty"`
	// Device is what the other one is called, worked out when it is read.
	Device string `json:"device,omitempty"`
}

// TodoBegin is what the user asked for when they began a thing on another device than the one that kept it. That device
// keeps it until the task is there, and goes on with it when it was stopped before.
type TodoBegin struct {
	Request CreateTaskRequest `json:"request"`
	At      string            `json:"at"`
	// Agreed and Later are as in TodoMove.
	Agreed bool `json:"agreed,omitempty"`
	Later  bool `json:"later,omitempty"`
	// Again is set before it is gone on with, which happens once.
	Again bool `json:"again,omitempty"`
}

// HandoverAsk is what a device wants of another about a thing that moves.
type HandoverAsk string

const (
	// HandoverMove goes with a start: the thing Request.TodoID names is to be fetched from the caller, and done.
	HandoverMove HandoverAsk = "move"
	// HandoverGive fetches it, HandoverCame asks whether it arrived.
	HandoverGive HandoverAsk = "give"
	HandoverCame HandoverAsk = "came"
	// HandoverLook only asks what a thing is called and how it stands, for one done instead of another (decision 0280).
	HandoverLook HandoverAsk = "look"
	// HandoverTake is for what an agent there wants to do, or a boss there to have wait in line: it is handed over if it is
	// free, and given at once. HandoverDone says that something arrived (decision 0281).
	HandoverTake HandoverAsk = "take"
	HandoverDone HandoverAsk = "done"
)

// TodoHand hands a thing to another device, where the user begins it (POST /v1/todos/{id}/hand): the answer has the id its
// task is to have. Without a DeviceID it is found out at once what became of that.
type TodoHand struct {
	Version  int64  `json:"version,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
}

// TodoHandover is that question; TaskID is the one of the move.
type TodoHandover struct {
	Ask    HandoverAsk `json:"ask"`
	TodoID string      `json:"todo_id"`
	TaskID string      `json:"task_id,omitempty"`
}

// TodoCame is where a thing is that was to arrive.
type TodoCame string

const (
	// CameNot is that it did not, and will not unless it is fetched yet; CameSoon that it is just being taken in.
	CameNot  TodoCame = "no"
	CameSoon TodoCame = "soon"
	CameHere TodoCame = "here"
	// CameLeft is that it was there, and was deleted or went on to another device since.
	CameLeft TodoCame = "left"
)

// TodoHanded answers a TodoHandover.
type TodoHanded struct {
	// Todo and Talk answer HandoverGive and HandoverTake; of what HandoverLook asks about Todo has the title, the state and
	// the project, as Place.
	Todo *Todo      `json:"todo,omitempty"`
	Talk []TodoTalk `json:"talk,omitempty"`
	// Came answers HandoverCame, TaskID with the task that does it there, if one does.
	Came   TodoCame `json:"came,omitempty"`
	TaskID string   `json:"task_id,omitempty"`
}
