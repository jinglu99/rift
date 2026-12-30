package protocol

// A thing on the board goes to the device that is to do it as it is, under the same id (decision 0278). The device it goes
// to fetches it from the board it is on: what the request says of it counts for nothing.

// TodoMove is set on a thing while it goes to another device, until it is known to be there or not. Nobody changes or
// begins it meanwhile.
type TodoMove struct {
	DeviceID string `json:"device_id"`
	// TaskID is the id the task that does it there is to have, and From the conversation here that gave it away.
	TaskID string `json:"task_id"`
	From   string `json:"from,omitempty"`
	At     string `json:"at"`
	// Given means that the other device has fetched it. Unsure means that nobody heard what became of it: riftd looks.
	Given  bool `json:"given,omitempty"`
	Unsure bool `json:"unsure,omitempty"`
	// Device is what the other one is called, worked out when it is read.
	Device string `json:"device,omitempty"`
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
)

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
	// Todo and Talk answer HandoverGive; of what HandoverLook asks about Todo has the title and the state.
	Todo *Todo      `json:"todo,omitempty"`
	Talk []TodoTalk `json:"talk,omitempty"`
	// Came answers HandoverCame, TaskID with the task that does it there, if one does.
	Came   TodoCame `json:"came,omitempty"`
	TaskID string   `json:"task_id,omitempty"`
}
