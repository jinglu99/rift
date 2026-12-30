package protocol

// What ends on the board without the user's own click: a boss takes it away by what they said (decision 0271).

// SettledBy is what a thing was taken away by.
type SettledBy string

const (
	// SettledBySaid is the user's own words to a boss, which riftd found in the conversation.
	SettledBySaid SettledBy = "said"
	// SettledBySeen is for what was only there to be read, once the user had. Nothing does so yet.
	SettledBySeen SettledBy = "seen"
)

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
}

// TodoSettled is how a thing that is done or put aside was taken away without the user's own click.
type TodoSettled struct {
	By SettledBy `json:"by"`
	// Boss is who did it, and Words what it went by, both with SettledBySaid.
	Boss  string     `json:"boss,omitempty"`
	Words *TodoWords `json:"words,omitempty"`
	// Ready and Note are as they were before, for when the user takes it back.
	Ready string `json:"ready,omitempty"`
	Note  string `json:"note,omitempty"`
}

// UserAgreed is whether t is done and the user said so, by a click or in words: having read it is not that. What waits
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
