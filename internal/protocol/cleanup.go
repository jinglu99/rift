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

// CleanMore has more be cleaned than usual (decision 0241). What was over before the user said so is never cleaned by
// itself for it: the two Since say when that was.
type CleanMore struct {
	// IdleHours is how long what is merged stays while the user has not said that it is right; 0 is until they do.
	IdleHours int    `json:"idle_hours"`
	IdleSince string `json:"idle_since,omitempty"`
	// Match takes a branch for merged when the main branch has the very same changes in other commits.
	Match      bool   `json:"match"`
	MatchSince string `json:"match_since,omitempty"`
}

// CleanMoreChange changes some of it; what is missing stays.
type CleanMoreChange struct {
	IdleHours *int  `json:"idle_hours,omitempty"`
	Match     *bool `json:"match,omitempty"`
}

// CleanMoreRule is what the user's devices tell each other of it. It has an N of its own: a Rift that does not know of it
// passes CleanRule on without it.
type CleanMoreRule struct {
	N   int64     `json:"n"`
	How CleanMore `json:"how"`
}

// CleanState says what a finished task's cleaning takes.
type CleanState string

const (
	// CleanReady loses nothing. CleanOpen loses nothing either, but the user may not be done with it. CleanCareful has
	// what is not merged or would be gone for good. CleanBusy cannot be cleaned now. CleanChecking is not known yet, and
	// only told to who asked with live=1.
	CleanReady    CleanState = "ready"
	CleanOpen     CleanState = "open"
	CleanCareful  CleanState = "careful"
	CleanBusy     CleanState = "busy"
	CleanChecking CleanState = "checking"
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
	// BranchUnmerged means that some of that is on its own branch, which the user may have deleted as well.
	BranchUnmerged bool `json:"branch_unmerged,omitempty"`
	// Matched says which commits of the main branch have the same changes, where only that shows that it is merged.
	Matched []string `json:"matched,omitempty"`
	// Idle means that it is merged and only waits for the user to say that it is right; AutoAt is when it is cleaned all
	// the same.
	Idle   bool   `json:"idle,omitempty"`
	AutoAt string `json:"auto_at,omitempty"`
	// LeftNothing means that it is CleanOpen only because another thing took its place, and that all of it is merged and
	// nothing left behind.
	LeftNothing bool `json:"left_nothing,omitempty"`
	// Folder is the one that goes with it, and Bytes about how much that holds; empty when only the conversation goes.
	Folder string `json:"folder,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
	// Sizing means that Bytes is still being worked out and there when the list is read again.
	Sizing bool `json:"sizing,omitempty"`
	// Seen stands for what the user is shown of it: cleaning what loses something takes this back.
	Seen string `json:"seen"`
}

// CleanList answers GET /v1/categories/{id}/cleanup: what is done, the latest first, and what was cleaned.
//
// With live=1 it does not wait for the folders: those not looked into yet are CleanChecking. Since goes back with the
// next question, so that it goes on from there.
type CleanList struct {
	Items   []CleanItem   `json:"items"`
	Records []CleanRecord `json:"records"`
	Since   int64         `json:"since,omitempty"`
	// Job is what the user had cleaned last, or is having cleaned.
	Job *CleanJob `json:"job,omitempty"`
}

// CleanStep is how far one of the tasks of a job is, and CleanEnd how the job ended: CleanEndCut when riftd stopped.
type (
	CleanStep string
	CleanEnd  string
)

const (
	CleanWaiting  CleanStep = "waiting"
	CleanCleaning CleanStep = "cleaning"
	CleanCleaned  CleanStep = "cleaned"
	CleanLeft     CleanStep = "left"
	// CleanUntouched is one that had not had its turn when the job ended.
	CleanUntouched CleanStep = "untouched"

	CleanEndDone    CleanEnd = "done"
	CleanEndStopped CleanEnd = "stopped"
	CleanEndCut     CleanEnd = "cut"
)

// CleanJob is what the user had cleaned in one go. It goes on by itself: GET /v1/categories/{id}/cleanup?job=1 tells how far
// it is (CleanJobReply), and a CleanRequest with Stop leaves what it has not come to. Only a riftd whose Info says that it
// hears of what was cleaned knows of that.
type CleanJob struct {
	ID      string         `json:"id"`
	At      string         `json:"at"`
	Ended   CleanEnd       `json:"ended,omitempty"`
	EndedAt string         `json:"ended_at,omitempty"`
	Items   []CleanJobItem `json:"items"`
}

// CleanJobItem is one of its tasks; Why says why it was left.
type CleanJobItem struct {
	TaskID  string    `json:"task_id"`
	Title   string    `json:"title"`
	Project string    `json:"project,omitempty"`
	State   CleanStep `json:"state"`
	Why     string    `json:"why,omitempty"`
	Bytes   int64     `json:"bytes,omitempty"`
}

// CleanedNote sums up a job for the conversation of the boss whose tasks they were.
type CleanedNote struct {
	CategoryID string   `json:"category_id"`
	Job        string   `json:"job"`
	Ended      CleanEnd `json:"ended"`
	Cleaned    int      `json:"cleaned"`
	Left       int      `json:"left"`
	Bytes      int64    `json:"bytes,omitempty"`
}

// CleanJobReply has no Job where the user has cleaned nothing yet.
type CleanJobReply struct {
	Job *CleanJob `json:"job,omitempty"`
}

// CleanRequest cleans the tasks the user picked (POST /v1/categories/{id}/cleanup).
//
// With Background it answers at once with a Job; a riftd that does not know that answers when all are cleaned.
type CleanRequest struct {
	Tasks      []CleanPick `json:"tasks"`
	Background bool        `json:"background,omitempty"`
	Stop       bool        `json:"stop,omitempty"`
}

// CleanPick is one of them. Lose is the user's word that what Seen stands for may go, and DropBranch that its branch goes
// with it although not all of that is merged.
type CleanPick struct {
	TaskID     string `json:"task_id"`
	Lose       bool   `json:"lose,omitempty"`
	Seen       string `json:"seen,omitempty"`
	DropBranch bool   `json:"drop_branch,omitempty"`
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
	Job      *CleanJob      `json:"job,omitempty"`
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
	// KeptUntil is how long what was on the deleted branch can still be brought back, where the main branch may not have it.
	KeptUntil string `json:"kept_until,omitempty"`
	// Matched and Idle say which of the rules in CleanMore let it go.
	Matched bool `json:"matched,omitempty"`
	Idle    bool `json:"idle,omitempty"`
}
