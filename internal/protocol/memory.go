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
}

type MemoryAction string

const (
	MemorySave   MemoryAction = "save"
	MemoryRead   MemoryAction = "read"
	MemorySearch MemoryAction = "search"
	MemoryDelete MemoryAction = "delete"
)

// Where an agent may save: its project's memories, or its user's own, which every project gets.
const (
	MemoryScopeProject = "project"
	MemoryScopeUser    = "user"
)

// AgentMemoryRequest is one call of a memory tool, sent with the task's token. Changing a memory takes the Version it
// was read at, so nobody overwrites what they have not seen.
type AgentMemoryRequest struct {
	Action  MemoryAction `json:"action"`
	ID      string       `json:"id,omitempty"`
	Version string       `json:"version,omitempty"`
	Scope   string       `json:"scope,omitempty"`
	Title   string       `json:"title,omitempty"`
	Summary string       `json:"summary,omitempty"`
	Body    string       `json:"body,omitempty"`
	Query   string       `json:"query,omitempty"`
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
)

// MemoryNote is what a conversation keeps of a change its agent made: enough to find the memory, never its text.
type MemoryNote struct {
	ID     string       `json:"id"`
	Scope  string       `json:"scope"`
	Title  string       `json:"title"`
	Change MemoryChange `json:"change"`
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

// MemoryVersion is what a memory said before.
type MemoryVersion struct {
	Memory   Memory `json:"memory"`
	SavedAt  string `json:"saved_at"`
	Conflict bool   `json:"conflict,omitempty"`
}
