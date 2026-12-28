package protocol

// AutoClean has Rift put away by itself what a boss's tasks are done with (decision 0222).
type AutoClean struct {
	On bool `json:"on"`
	// AfterHours is how long what changed no code stays once it is done.
	AfterHours int `json:"after_hours"`
	// Since is when it was turned on: what was done before is left for the user to clean.
	Since string `json:"since,omitempty"`
}

// CleanChange changes some of it; what is missing stays.
type CleanChange struct {
	On         *bool `json:"on,omitempty"`
	AfterHours *int  `json:"after_hours,omitempty"`
}

// CleanRule is what the user's devices tell each other of it; the one with the higher N counts.
type CleanRule struct {
	N   int64     `json:"n"`
	How AutoClean `json:"how"`
}

// CleanState says what a finished task's cleaning takes.
type CleanState string

const (
	// CleanReady loses nothing. CleanOpen loses nothing either, but the user may not be done with it. CleanCareful has
	// what is not merged or would be gone for good. CleanBusy cannot be cleaned now.
	CleanReady   CleanState = "ready"
	CleanOpen    CleanState = "open"
	CleanCareful CleanState = "careful"
	CleanBusy    CleanState = "busy"
)

// CleanItem is one finished task of a boss on this device.
type CleanItem struct {
	TaskID     string     `json:"task_id"`
	Title      string     `json:"title"`
	Project    string     `json:"project,omitempty"`
	Branch     string     `json:"branch,omitempty"`
	FinishedAt string     `json:"finished_at"`
	State      CleanState `json:"state"`
	// Why says what keeps it from being ready.
	Why []string `json:"why"`
	// Loses is what would be gone for good; Unmerged what is not in the main branch, whose branch stays.
	Loses    []string `json:"loses"`
	Unmerged []string `json:"unmerged"`
	// Folder is the one that goes with it, and Bytes about how much that holds; empty when only the conversation goes.
	Folder string `json:"folder,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
	// Seen stands for what the user is shown of it: cleaning what loses something takes this back.
	Seen string `json:"seen"`
}

// CleanList answers GET /v1/categories/{id}/cleanup: what is done, the latest first, and what was cleaned.
type CleanList struct {
	Items   []CleanItem   `json:"items"`
	Records []CleanRecord `json:"records"`
}

// CleanRequest cleans the tasks the user picked (POST /v1/categories/{id}/cleanup).
type CleanRequest struct {
	Tasks []CleanPick `json:"tasks"`
}

// CleanPick is one of them. Lose is the user's word that what Seen stands for may go.
type CleanPick struct {
	TaskID string `json:"task_id"`
	Lose   bool   `json:"lose,omitempty"`
	Seen   string `json:"seen,omitempty"`
}

// CleanOutcome is what came of one; Why says why it was left alone.
type CleanOutcome struct {
	TaskID string `json:"task_id"`
	Title  string `json:"title"`
	Done   bool   `json:"done"`
	Why    string `json:"why,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
}

type CleanResponse struct {
	Outcomes []CleanOutcome `json:"outcomes"`
}

// CleanedBy is who had a task cleaned.
type CleanedBy string

const (
	CleanedByRift CleanedBy = "rift"
	CleanedByBoss CleanedBy = "boss"
	CleanedByUser CleanedBy = "user"
)

// CleanRecord is what is kept of one that was cleaned.
type CleanRecord struct {
	ID         string    `json:"id"`
	TaskID     string    `json:"task_id"`
	CategoryID string    `json:"category_id"`
	Title      string    `json:"title"`
	Project    string    `json:"project,omitempty"`
	Folder     string    `json:"folder,omitempty"`
	Branch     string    `json:"branch,omitempty"`
	BranchKept bool      `json:"branch_kept,omitempty"`
	At         string    `json:"at"`
	By         CleanedBy `json:"by"`
	Bytes      int64     `json:"bytes,omitempty"`
	// Lost is what went for good, as the user agreed.
	Lost       []string `json:"lost,omitempty"`
	RestoredAt string   `json:"restored_at,omitempty"`
}
