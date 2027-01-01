package protocol

// A work is a conversation with a boss, the folders of a few projects, and the tasks that are done in them (decision 0296).
// The device the folders are on keeps it; the boss may live on another one.

// WorkHow is how a project got into a work.
type WorkHow string

const (
	// WorkCopy is a git worktree of its own: nothing reaches the project before it is merged.
	WorkCopy WorkHow = "copy"
	// WorkLook is a link to the project itself, which the tasks of the work are only to look at.
	WorkLook WorkHow = "look"
	// WorkDirect is a link to a folder that is no repository, which they change right there.
	WorkDirect WorkHow = "direct"
)

// WorkPlaceState is what is the matter with the folder of a place; empty when nothing is.
type WorkPlaceState string

const (
	WorkPlaceFine WorkPlaceState = ""
	// WorkPlaceAway is a folder on a disk that is not connected.
	WorkPlaceAway WorkPlaceState = "away"
	// WorkPlaceGone is a folder that was deleted. It is made again for the next task that needs it, when nothing is lost by
	// that; else Why says what was.
	WorkPlaceGone WorkPlaceState = "gone"
	// WorkPlaceLost is a place whose project is no longer where it was, or is none any more.
	WorkPlaceLost WorkPlaceState = "lost"
)

// WorkColumn is where a work stands as a whole. One a client does not know reads like WorkNow.
type WorkColumn string

const (
	// WorkYou waits for the user, whom Wait says what for.
	WorkYou WorkColumn = "you"
	WorkNow WorkColumn = "now"
	// WorkChecking is that all tasks are through and the boss has yet to say how the user can try it.
	WorkChecking WorkColumn = "checking"
	// WorkEmpty has no task yet, or none that is still to be done.
	WorkEmpty WorkColumn = "empty"
	// WorkEnded is that the user said it is right.
	WorkEnded WorkColumn = "ended"
)

// Work is one of them (GET /v1/works).
type Work struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Version is that of what the user and the boss change; a change names the one it was made on.
	Version    int64  `json:"version"`
	CategoryID string `json:"category_id"`
	// Talk is the conversation with the boss.
	Talk      Asker  `json:"talk"`
	CreatedAt string `json:"created_at"`
	// ActiveAt is when something last happened in it, which lists go by.
	ActiveAt string `json:"active_at"`
	// Root is the folder that holds those of the places.
	Root   string      `json:"root"`
	Places []WorkPlace `json:"places"`
	Tasks  []WorkTask  `json:"tasks"`
	Record WorkRecord  `json:"record"`
	// EndedAt is when the user said that it is right, ArchivedAt when its folders were done away with.
	EndedAt    string `json:"ended_at,omitempty"`
	ArchivedAt string `json:"archived_at,omitempty"`
	// Left are the folders that are still there although it is archived, and why.
	Left []WorkFate `json:"left,omitempty"`

	// What follows is worked out when it is read.
	Stand WorkStand `json:"stand"`
}

// WorkStand is where a work stands as a whole, by what each of its tasks is at.
type WorkStand struct {
	Column WorkColumn `json:"column"`
	// Wait says with WorkYou what for, and TaskIDs and TodoIDs whom or what the user is to see to; all of them with
	// WaitTest.
	Wait    TodoWait `json:"wait,omitempty"`
	TaskIDs []string `json:"task_ids,omitempty"`
	TodoIDs []string `json:"todo_ids,omitempty"`
	// Ready is how the user can try it.
	Ready string `json:"ready,omitempty"`
	// Doing, Waiting and Done count its tasks: at work, yet to begin, and through.
	Doing   int `json:"doing,omitempty"`
	Waiting int `json:"waiting,omitempty"`
	Done    int `json:"done,omitempty"`
}

// WorkPlace is one project in a work.
type WorkPlace struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	How  WorkHow `json:"how"`
	// Project is the path of the project, Dir where the work has it: a folder of its own for WorkCopy, else a link.
	Project string `json:"project"`
	Dir     string `json:"dir"`
	// Branch is the branch of a copy, and Base what that started from.
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	// MergedAt is when riftd saw that all there is in a copy is in its project; empty while that is not so or not known.
	MergedAt string `json:"merged_at,omitempty"`
	// State and Why are worked out when it is read, as is TaskID, the task that may change it now.
	State  WorkPlaceState `json:"state,omitempty"`
	Why    string         `json:"why,omitempty"`
	TaskID string         `json:"task_id,omitempty"`
}

// WorkTask is one task of a work, or what is to become one once there is room for it. What it is at is for the task and
// the thing on the board to say.
type WorkTask struct {
	// TaskID is missing for one that has yet to begin, TodoID for one that is not on the board.
	TaskID string `json:"task_id,omitempty"`
	TodoID string `json:"todo_id,omitempty"`
	Title  string `json:"title"`
	// Changes are the places it may change: none, or one by now.
	Changes []string `json:"changes"`
}

// WorkRecord is what is settled about a work, for the user, its boss and each task that begins in it.
type WorkRecord struct {
	Goal    string        `json:"goal,omitempty"`
	Decided []WorkDecided `json:"decided"`
	// Order are the places in the order in which they are to be merged into their projects.
	Order []string `json:"order"`
}

// WorkDecided is something the user settled: in a line, and in their own words when riftd found those.
type WorkDecided struct {
	Text string `json:"text"`
	At   string `json:"at"`
	Said string `json:"said,omitempty"`
	// Seq is where they said so in the conversation TaskID.
	TaskID string `json:"task_id,omitempty"`
	Seq    int64  `json:"seq,omitempty"`
}

// WorkRef says of a task or a thing on the board that it belongs to a work.
type WorkRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// DeviceID keeps the work when that is another device than the one this is read on.
	DeviceID string `json:"device_id,omitempty"`
	// Changes are the places it may change, and Names what those are called.
	Changes []string `json:"changes,omitempty"`
	Names   []string `json:"names,omitempty"`
	// Talk is set on the conversation of the work, which is none of its tasks.
	Talk bool `json:"talk,omitempty"`
}

// PlaceWait is what something waits for that is to change a folder another task is changing: TaskID is that one.
type PlaceWait struct {
	WorkID string `json:"work_id"`
	// Place is the folder as the user knows it, by the name of its project.
	Place  string `json:"place"`
	TaskID string `json:"task_id"`
	Title  string `json:"title"`
	// Halfway means that the other one stopped half way, so that nothing goes on before the user sees to it.
	Halfway bool `json:"halfway,omitempty"`
}

// PlaceHold is set on a task that keeps others from changing a folder of a work.
type PlaceHold struct {
	WorkID string `json:"work_id"`
	Place  string `json:"place"`
	// Waiting is how many wait for it, and Halfway that it stopped half way: the user may let the others go first.
	Waiting int  `json:"waiting,omitempty"`
	Halfway bool `json:"halfway,omitempty"`
}

// WorkList answers GET /v1/works; ?archived=1 adds those that are archived.
type WorkList struct {
	Works []Work `json:"works"`
	// Broken says why what was kept of works could not be read; nothing of them can be changed or cleaned up then.
	Broken string `json:"broken,omitempty"`
}

// ChangeWorkRequest changes a work for the user (PATCH /v1/works/{id}).
type ChangeWorkRequest struct {
	Version int64   `json:"version"`
	Title   *string `json:"title,omitempty"`
}

// EndWorkRequest says that what a work made is right (POST /v1/works/{id}/end): all of it is over then.
type EndWorkRequest struct {
	Version int64 `json:"version"`
}

// ArchiveWorkRequest does away with the folders of a work (POST /v1/works/{id}/archive). Without Confirm nothing changes
// and the answer says what would become of each.
type ArchiveWorkRequest struct {
	Version int64 `json:"version"`
	Confirm bool  `json:"confirm,omitempty"`
}

// WorkFateKind is what becomes of a folder when its work is archived.
type WorkFateKind string

const (
	// WorkFateGoes has nothing that is not in its project, and is deleted; WorkFateStays has, or may have.
	WorkFateGoes  WorkFateKind = "goes"
	WorkFateStays WorkFateKind = "stays"
	// WorkFateLink is the project itself, of which only the link goes.
	WorkFateLink WorkFateKind = "link"
)

// WorkFate is that of one place.
type WorkFate struct {
	PlaceID string       `json:"place_id"`
	Name    string       `json:"name"`
	Kind    WorkFateKind `json:"kind"`
	// Why is what would be lost, in the user's words, and Dir where the folder is, for one that stays.
	Why string `json:"why,omitempty"`
	Dir string `json:"dir,omitempty"`
	// TaskIDs are the tasks that changed it.
	TaskIDs []string `json:"task_ids,omitempty"`
}

// ArchiveWorkResponse answers ArchiveWorkRequest. Busy says why it cannot be archived now.
type ArchiveWorkResponse struct {
	Work  Work       `json:"work"`
	Fates []WorkFate `json:"fates"`
	Busy  string     `json:"busy,omitempty"`
}

// WorkNote is what a line in the conversation of a boss says of a work.
type WorkNote struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Did   WorkNoteDid `json:"did"`
	// DeviceID keeps the work when that is another device than the one this is read on. Talk is its conversation.
	DeviceID string `json:"device_id,omitempty"`
	TalkID   string `json:"talk_id,omitempty"`
}

// WorkNoteDid is what happened to it.
type WorkNoteDid string

const (
	WorkMade     WorkNoteDid = "made"
	WorkArchived WorkNoteDid = "archived"
)

// WorkAsk is what a boss wants of a work, or a task in it; which fields apply depends on the action.
type WorkAsk struct {
	// ID is the work; for HubMakeWork the one it is to have, which riftd says, never the agent.
	ID string `json:"id,omitempty"`
	// Title, Goal and Places are for a new one, Title also for one to be renamed.
	Title  string         `json:"title,omitempty"`
	Goal   string         `json:"goal,omitempty"`
	Places []WorkAskPlace `json:"places,omitempty"`
	// Anyway means that the user was told how little space is left, and wants it made all the same.
	Anyway bool `json:"anyway,omitempty"`
	// Change is the project the new task is to change, by its name in the work; without it the task only looks, and works in
	// Look if that is given.
	Change string `json:"change,omitempty"`
	Look   string `json:"look,omitempty"`
	// Decided are things the user settled, each in a line, to be added to the record; Order replaces the one there is.
	Decided []string `json:"decided,omitempty"`
	Order   []string `json:"order,omitempty"`
	// Said are the user's words Decided goes by: riftd says so, never the agent.
	Said []AskedWords `json:"said,omitempty"`
	// Talk is the conversation the work is to have: riftd says so, never the agent.
	Talk string `json:"talk,omitempty"`
}

// WorkAskPlace is a project to put in a work.
type WorkAskPlace struct {
	// Project is its name or path as the boss knows it, Place the same for a device where it goes by another.
	Project string    `json:"project"`
	Place   *HubPlace `json:"place,omitempty"`
	How     WorkHow   `json:"how"`
	// Base is the branch a copy starts from; empty for the project's usual one.
	Base string `json:"base,omitempty"`
}
