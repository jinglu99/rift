package protocol

// What ends on the board without the user's own click: a boss takes it away by what they said (decision 0271).

// SettledBy is what a thing was taken away by.
type SettledBy string

const (
	// SettledBySaid is the user's own words to a boss, which riftd found in the conversation.
	SettledBySaid SettledBy = "said"
	// SettledBySeen is that there was nothing in it but something to read, and the user had read it: Rift does so by itself.
	SettledBySeen SettledBy = "seen"
	// SettledBySwept is the same for what they read before Rift did that: they had all of it taken away at once. With Words
	// they told a boss to clear the board (decision 0287).
	SettledBySwept SettledBy = "swept"
)

// Clearing is what the user wants gone when they tell a boss to clear the board, without saying anything about one thing.
type Clearing string

const (
	// ClearRepeats is what the board asks to replace by another, ClearRead what is only there to be read.
	ClearRepeats Clearing = "repeats"
	ClearRead    Clearing = "read"
	ClearAll     Clearing = "all"
)

// TodoRead is what becomes of a thing that waits for the user and is only there to be read.
type TodoRead string

const (
	// ReadGoes is that Rift takes it away a while after they have read it.
	ReadGoes TodoRead = "goes"
	// ReadLong is that they read it before Rift did so: it goes when they say so, with all others like it.
	ReadLong TodoRead = "long"
)

// ReadOf is what the device of a boss knows of how the user heard what came of a task. The device that keeps the thing
// asks for it, and decides.
type ReadOf struct {
	TaskID string `json:"task_id"`
	// Shown means that all the boss said about it was on their screen as a whole, and what it said after they last wrote;
	// Long that they had the conversation open after that, as far as was noted before there was Shown.
	Shown bool `json:"shown,omitempty"`
	Long  bool `json:"long,omitempty"`
	// Asks means that something the boss said there waits for an answer, Busy that it has yet to answer them.
	Asks bool `json:"asks,omitempty"`
	Busy bool `json:"busy,omitempty"`
	// Mark is another one each time they write to the boss.
	Mark string `json:"mark"`
}

// TodoWords are words of the user in a conversation with a boss, found there by riftd.
type TodoWords struct {
	// Text is the part that counts, letter for letter, and Message all they wrote then, cut when it is long.
	Text    string `json:"text"`
	Message string `json:"message,omitempty"`
	Seq     int64  `json:"seq"`
	TS      string `json:"ts"`
	// ChatID is that conversation, on DeviceID when that is another device than the one that keeps the thing.
	ChatID   string `json:"chat_id"`
	Chat     string `json:"chat,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
	// Untried is why they do not say that the user tried something and is content; empty when they do. It is only for the
	// device that keeps the thing, which alone knows whether there was anything to try.
	Untried string `json:"untried,omitempty"`
	// Plain means that they are about the thing itself: they name it or say that the user tried it, and are no answer to
	// whether another may be done instead. Only for that device as well; without it that question stays.
	Plain bool `json:"plain,omitempty"`
	// Clears is set when they are about the board and not about this one thing, and Wrote is when they were written if they
	// then waited for a turn to end. Both are only for that device too.
	Clears Clearing `json:"clears,omitempty"`
	Wrote  string   `json:"wrote,omitempty"`
}

// TodoSettled is how a thing that is done or put aside was taken away without the user's own click.
type TodoSettled struct {
	By SettledBy `json:"by"`
	// Boss is who did it, and Words what it went by, with SettledBySaid and when the user had the board cleared.
	Boss  string     `json:"boss,omitempty"`
	Words *TodoWords `json:"words,omitempty"`
	// Ready and Note are as they were before, for when the user takes it back.
	Ready string `json:"ready,omitempty"`
	Note  string `json:"note,omitempty"`
	// State is where it goes then, when that is not where taking it back always leads.
	State TodoState `json:"state,omitempty"`
}

// UserAgreed is whether t is done and the user said so, by a click or in words: having read it, or having the board cleared, is not that. What waits
// for the user's word on t goes by it.
func (t Todo) UserAgreed() bool {
	return t.State == TodoDone && (t.Settled == nil || t.Settled.By == SettledBySaid)
}

// SettledNote says in the conversation of a boss what it just took away there. How the thing is now, the board tells.
type SettledNote struct {
	ID string `json:"id"`
	// DeviceID keeps the thing when that is another device than the one this is read on.
	DeviceID string    `json:"device_id,omitempty"`
	Title    string    `json:"title"`
	State    TodoState `json:"state"`
	Words    TodoWords `json:"words"`
}
