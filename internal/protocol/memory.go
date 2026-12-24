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

// MemoryVersion is what a memory said before.
type MemoryVersion struct {
	Memory   Memory `json:"memory"`
	SavedAt  string `json:"saved_at"`
	Conflict bool   `json:"conflict,omitempty"`
}
