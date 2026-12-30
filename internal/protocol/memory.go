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
	// Picked says that the user had it put in by hand, which also counts where devices would wait for that (MemoryStand.Was).
	Picked bool `json:"picked,omitempty"`
}

// MemoryLimit is whose a project is, by category, and which devices may have to do with it: any of them unless Limited.
type MemoryLimit struct {
	Whose   []string `json:"whose,omitempty"`
	Limited bool     `json:"limited,omitempty"`
	Devices []string `json:"devices,omitempty"`
}

// MemoryStand is how a device stands to a scope. Text only goes between two that both know whose it is and say the same
// of it (decision 0277).
type MemoryStand struct {
	// Has is whether the project is on the device; so for what is about no project. Without it no text comes in.
	Has bool `json:"has,omitempty"`
	// Sure is whether the device knows every boss that Limit is about.
	Sure  bool        `json:"sure,omitempty"`
	Limit MemoryLimit `json:"limit"`
	// Off says that the user does not want the scope on the device.
	Off bool `json:"off,omitempty"`
	// Was is the limit from before the project went to a boss that may use more devices, as long as those wait for the user.
	Was *MemoryLimit `json:"was,omitempty"`
	// What follows only goes with MemoryPlaces. Out are the devices the user left out before they had anything, by how
	// often that was changed: an odd number is out. Name and Count are what the user is shown before the sharing begins.
	Out   map[string]int64 `json:"out,omitempty"`
	Name  string           `json:"name,omitempty"`
	Count int              `json:"count,omitempty"`
}

// MemoryPlaces is how a device stands to each scope it has to do with, and as the answer the same of the other
// (POST /v1/memory-places).
type MemoryPlaces struct {
	Places map[string]MemoryStand `json:"places"`
	// Begun is whether the user has let the memories of projects be shared, on whichever device.
	Begun bool `json:"begun,omitempty"`
}

// MemoryPlan is where the memories of all projects go once the user lets them be shared, as far as can be seen from here
// (GET /v1/memory-plan); posting to it begins that.
type MemoryPlan struct {
	Begun    bool                `json:"begun"`
	Projects []MemoryPlanProject `json:"projects"`
}

type MemoryPlanProject struct {
	Scope   string             `json:"scope"`
	Name    string             `json:"name"`
	Bosses  []string           `json:"bosses,omitempty"`
	Limited bool               `json:"limited,omitempty"`
	Devices []MemoryPlanDevice `json:"devices"`
}

// MemoryPlanDevice has Count memories of a project now, and is to have all of them unless Why says otherwise.
type MemoryPlanDevice struct {
	DeviceID string    `json:"device_id"`
	Count    int       `json:"count"`
	Why      MemoryWhy `json:"why,omitempty"`
	// Picked is that the user had put it in by hand before, so that it goes on meanwhile.
	Picked bool `json:"picked,omitempty"`
}

// MemoryMark says which content of a memory a device has, without the text.
type MemoryMark struct {
	ID    string      `json:"id"`
	Clock MemoryClock `json:"clock"`
	N     int64       `json:"n"`
	By    string      `json:"by"`
	// Deleted tells also a device that gets no text any more what to drop.
	Deleted bool `json:"deleted,omitempty"`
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
	// Stand is that of the sender; a Rift from before says nothing.
	Stand *MemoryStand `json:"stand,omitempty"`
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
	// Stand is that of this device. Held says that no text may go between the two now: Want is only what to drop.
	Stand *MemoryStand `json:"stand,omitempty"`
	Held  bool         `json:"held,omitempty"`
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

// MemoryWhy is why a device does not have a project's memories, or gets nothing new any more.
type MemoryWhy string

const (
	MemoryNoProject MemoryWhy = "no_project"
	// MemoryNotAllowed: the boss of the project may not use the device.
	MemoryNotAllowed MemoryWhy = "not_allowed"
	// MemoryOff: the user took the device off.
	MemoryOff MemoryWhy = "off"
	// MemoryAsk: it may have them only since the project changed hands, and waits for the user.
	MemoryAsk MemoryWhy = "ask"
	// MemoryAskThere is the same seen from one that waits: the user says so on a device that had them before.
	MemoryAskThere MemoryWhy = "ask_there"
	// MemoryApart: the two devices do not say the same of whose the project is, or one does not know.
	MemoryApart MemoryWhy = "apart"
	// MemoryUnseen: it has not said whether it has the project.
	MemoryUnseen MemoryWhy = "unseen"
	MemoryOld    MemoryWhy = "old"
	// MemorySoon: it is to have them, and gets them once it is there.
	MemorySoon MemoryWhy = "soon"
	// MemoryPaused: it is to have them once the user lets the memories of projects be shared.
	MemoryPaused MemoryWhy = "paused"
)

type MemoryDevice struct {
	DeviceID string            `json:"device_id"`
	State    MemoryDeviceState `json:"state"`
	Why      MemoryWhy         `json:"why,omitempty"`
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
	// SameTitles is how many have the title of another, as when two devices each noted it before they shared.
	SameTitles int  `json:"same_titles,omitempty"`
	Shareable  bool `json:"shareable"`
	// JoinScope is set on what a folder remembered before it became part of a repository whose memories other devices
	// share: the scope it goes to once the user agrees.
	JoinScope string         `json:"join_scope,omitempty"`
	Devices   []MemoryDevice `json:"devices"`
	// Auto means that the devices follow from where the project is; Elsewhere are then the user's others, with Why each
	// does not have it. Clients from before Auto show Devices only.
	Auto bool `json:"auto,omitempty"`
	// Paused is that this has not begun: only what the user picked by hand before goes on.
	Paused    bool           `json:"paused,omitempty"`
	Elsewhere []MemoryDevice `json:"elsewhere,omitempty"`
	// Bosses are the names of those the project belongs to, Limited whether that leaves out devices, and WereBosses whose
	// it was while devices wait for the user.
	Bosses     []string `json:"bosses,omitempty"`
	Limited    bool     `json:"limited,omitempty"`
	WereBosses []string `json:"were_bosses,omitempty"`
}

// SetMemoryDevicesRequest picks the devices that share a scope. Agreed are those of an answer's Unmerged, with their
// Others, that the user agreed to mix memories with.
type SetMemoryDevicesRequest struct {
	Scope     string   `json:"scope"`
	DeviceIDs []string `json:"device_ids"`
	// TakeOff are those to take off a project's memories. Devices come in there by themselves, so that DeviceIDs only adds:
	// one the user has not seen yet is not taken off for being missing.
	TakeOff []string `json:"take_off,omitempty"`
	// LeaveOut are devices without any of a project's memories that are not to get them either; TakeBack are those the
	// user said so of before.
	LeaveOut []string `json:"leave_out,omitempty"`
	TakeBack []string `json:"take_back,omitempty"`
	Agreed   []string `json:"agreed,omitempty"`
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
