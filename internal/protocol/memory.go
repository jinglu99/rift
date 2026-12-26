package protocol

// MemoryClock counts how many times each device, by its id, has changed a memory.
type MemoryClock map[string]int64

// Memory is something agents remember about a project or its user. A deleted one stays as an empty marker, so a device
// that was offline cannot bring it back.
type Memory struct {
	ID      string      `json:"id"`
	Scope   string      `json:"scope"`
	Title   string      `json:"title"`
	Summary string      `json:"summary"`
	Body    string      `json:"body"`
	Deleted bool        `json:"deleted,omitempty"`
	Clock   MemoryClock `json:"clock"`
	// N is the sum of Clock when this content was written: above that of every version its writer had seen.
	N         int64  `json:"n"`
	By        string `json:"by"`
	UpdatedAt string `json:"updated_at"`
	// TaskID is empty when the user wrote it in the settings.
	TaskID    string `json:"task_id,omitempty"`
	TaskTitle string `json:"task_title,omitempty"`
	// Conflict is set on a device holding another version, written at the same time, that the user has not looked at.
	Conflict bool `json:"conflict,omitempty"`
	// Version names this content in requests that change it; set for the user interface only.
	Version string `json:"version,omitempty"`
}

type MemoryAction string

const (
	MemorySave   MemoryAction = "save"
	MemoryRead   MemoryAction = "read"
	MemorySearch MemoryAction = "search"
	MemoryDelete MemoryAction = "delete"
)

// Where an agent may save: its project's memories, those of the category the project is in, or its user's own, which
// every project gets.
const (
	MemoryScopeProject  = "project"
	MemoryScopeCategory = "category"
	MemoryScopeUser     = "user"
)

// AgentMemoryRequest is one call of a memory tool, sent with the task's token. Changing a memory takes the Version it
// was read at, so nobody overwrites what they have not seen.
type AgentMemoryRequest struct {
	Action  MemoryAction `json:"action"`
	ID      string       `json:"id,omitempty"`
	Version string       `json:"version,omitempty"`
	Scope   string       `json:"scope,omitempty"`
	// Project names the project to save for, by a boss, who is in none itself.
	Project string `json:"project,omitempty"`
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
	Body    string `json:"body,omitempty"`
	Query   string `json:"query,omitempty"`
}

// AgentMemoryResponse is what the agent reads.
type AgentMemoryResponse struct {
	Text string `json:"text"`
}

type MemoryChange string

const (
	MemoryCreated MemoryChange = "created"
	MemoryUpdated MemoryChange = "updated"
	MemoryDeleted MemoryChange = "deleted"
	// MemoryUndone: the user took back the change that made Version.
	MemoryUndone MemoryChange = "undone"
)

// MemoryNote is what a conversation keeps of a change its agent made: enough to find the memory, never its text.
type MemoryNote struct {
	ID     string       `json:"id"`
	Scope  string       `json:"scope"`
	Title  string       `json:"title"`
	Change MemoryChange `json:"change"`
	// Version is what the change made, for taking it back.
	Version string `json:"version"`
}

// SaveMemoryRequest is the user adding a memory to Scope, or changing the one named by ID as of Version. NotASecret
// says that what looks like a credential is none.
type SaveMemoryRequest struct {
	ID         string `json:"id,omitempty"`
	Version    string `json:"version,omitempty"`
	Scope      string `json:"scope"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	Body       string `json:"body"`
	NotASecret bool   `json:"not_a_secret,omitempty"`
}

// MemoryVersionRequest names a version to restore, or whose making to take back.
type MemoryVersionRequest struct {
	Version string `json:"version"`
	// TaskID is the conversation a change is taken back in; it keeps a note of that.
	TaskID string `json:"task_id,omitempty"`
}

// LegacyMemory is one Claude Code kept by itself before Rift did. Problem, when set, says why it cannot be imported.
type LegacyMemory struct {
	File    string `json:"file"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	// Scope is where it would go: MemoryScopeProject or MemoryScopeUser.
	Scope   string `json:"scope"`
	Problem string `json:"problem,omitempty"`
}

// LegacyProject is a project with such memories; Done is set once the user has imported or skipped them.
type LegacyProject struct {
	Path     string         `json:"path"`
	Name     string         `json:"name"`
	Done     bool           `json:"done"`
	Memories []LegacyMemory `json:"memories"`
}

// ImportMemoriesRequest settles the legacy memories of the project at Path: Files are copied, the others skipped.
type ImportMemoriesRequest struct {
	Path  string   `json:"path"`
	Files []string `json:"files"`
}

type ImportMemoriesResponse struct {
	Imported int            `json:"imported"`
	Refused  []LegacyMemory `json:"refused"`
}

// MemoryMember is a device in, or taken out of, those that share a scope. The entry with the higher N holds; between
// equals, the one taking the device out.
type MemoryMember struct {
	DeviceID string `json:"device_id"`
	KeyHash  string `json:"key_hash"`
	In       bool   `json:"in"`
	N        int64  `json:"n"`
	// Gone is set once a device taken out has handed over what only it had, and dropped the scope.
	Gone bool `json:"gone,omitempty"`
}

// MemoryMark says which content of a memory a device has, without the text.
type MemoryMark struct {
	ID    string      `json:"id"`
	Clock MemoryClock `json:"clock"`
	N     int64       `json:"n"`
	By    string      `json:"by"`
}

// MemorySync goes from one device of the account to another, over mutual TLS only. With Have the other compares, with
// Memories it stores.
type MemorySync struct {
	Scope string `json:"scope"`
	// Group is the same on all devices that share a scope; two that began to share it apart have different ones.
	Group   string         `json:"group"`
	Members []MemoryMember `json:"members"`
	// Agreed are the devices the user knew of when agreeing to mix the memories of two groups. Were there others by now,
	// the user has to be asked again.
	Agreed []string `json:"agreed,omitempty"`
	// Probe only asks what a merge would mix; nothing changes.
	Probe    bool         `json:"probe,omitempty"`
	Compare  bool         `json:"compare,omitempty"`
	Have     []MemoryMark `json:"have,omitempty"`
	Memories []Memory     `json:"memories,omitempty"`
}

type MemorySyncReply struct {
	Group   string         `json:"group"`
	Members []MemoryMember `json:"members"`
	// Want are the memories the sender should send; Memories are those it lacks, and More that some did not fit.
	Want     []string `json:"want,omitempty"`
	Memories []Memory `json:"memories,omitempty"`
	More     bool     `json:"more,omitempty"`
	// Unmerged says this device has Count memories of its own in the scope that the user has not agreed to mix.
	Unmerged bool `json:"unmerged,omitempty"`
	Count    int  `json:"count,omitempty"`
	// Keeps says that this device stays and, once it wants nothing, has all the sender has: one that leaves may drop it.
	Keeps bool `json:"keeps,omitempty"`
	// Gone says this device has no part in the scope.
	Gone bool `json:"gone,omitempty"`
}

type MemoryDeviceState string

const (
	MemoryDeviceSelf   MemoryDeviceState = "self"
	MemoryDeviceSynced MemoryDeviceState = "synced"
	// MemoryDeviceWaiting has not taken everything yet: offline, or about to.
	MemoryDeviceWaiting MemoryDeviceState = "waiting"
	// MemoryDeviceUnmerged has memories of its own, and nothing goes either way until the user agrees to mix them.
	MemoryDeviceUnmerged MemoryDeviceState = "unmerged"
	// MemoryDeviceRemoving is taken out, but has not confirmed that it dropped the scope.
	MemoryDeviceRemoving MemoryDeviceState = "removing"
	MemoryDeviceOutdated MemoryDeviceState = "outdated"
	// MemoryDeviceAbsent is not among the account's devices now: logged out, or removed for good.
	MemoryDeviceAbsent MemoryDeviceState = "absent"
	// MemoryDeviceOutside: the project's category is not for it any more, so nothing goes there.
	MemoryDeviceOutside MemoryDeviceState = "outside"
)

type MemoryDevice struct {
	DeviceID string            `json:"device_id"`
	State    MemoryDeviceState `json:"state"`
	// Count is, of an unmerged device, how many memories it has, and Others which more devices they would all go to.
	Count  int      `json:"count,omitempty"`
	Others []string `json:"others,omitempty"`
}

// MemoryScopeView is a project's or the user's own memories as the settings show them.
type MemoryScopeView struct {
	Scope string `json:"scope"`
	// Name and Path are of the project here; both are empty when this device has none for the scope.
	Name      string `json:"name,omitempty"`
	Path      string `json:"path,omitempty"`
	Count     int    `json:"count"`
	Conflicts int    `json:"conflicts"`
	Shareable bool   `json:"shareable"`
	// JoinScope is set on what a folder remembered before it became part of a repository whose memories other devices
	// share: the scope it goes to once the user agrees.
	JoinScope string         `json:"join_scope,omitempty"`
	Devices   []MemoryDevice `json:"devices"`
}

// SetMemoryDevicesRequest picks the devices that share a scope. Agreed are those of an answer's Unmerged, with their
// Others, that the user agreed to mix memories with.
type SetMemoryDevicesRequest struct {
	Scope     string   `json:"scope"`
	DeviceIDs []string `json:"device_ids"`
	Agreed    []string `json:"agreed,omitempty"`
}

// JoinMemoryScopeRequest puts what the folder of Scope remembered into the scope of its project.
type JoinMemoryScopeRequest struct {
	Scope string `json:"scope"`
}

// SetMemoryDevicesResponse is the scope afterwards. With Unmerged, nothing was changed: the user has to agree first.
type SetMemoryDevicesResponse struct {
	Scope    MemoryScopeView `json:"scope"`
	Unmerged []MemoryDevice  `json:"unmerged,omitempty"`
}

// MemoryVersion is what a memory said before.
type MemoryVersion struct {
	Memory   Memory `json:"memory"`
	SavedAt  string `json:"saved_at"`
	Conflict bool   `json:"conflict,omitempty"`
}
