package protocol

// Of a ProjectMark.Field: MarkName is the name the user gave the project, empty for that of its folder; MarkMuted whether
// they want to hear nothing of it, "1" or "0"; MarkBoss the category it belongs to, empty for none. MarkAlso, followed by
// a category, is whether its boss looks after the project as well, "1" or "0".
const (
	MarkName  = "name"
	MarkMuted = "muted"
	MarkBoss  = "boss"
	MarkAlso  = "also:"
)

// ProjectMark is one setting of a project that goes for all of the user's devices (decision 0272).
type ProjectMark struct {
	// Project is repo:<address>#<folder in it>, or dir:<device>:<path> for a folder that is known by nothing else.
	Project string `json:"project"`
	Field   string `json:"field"`
	// Seen is how far the changes made on each device are known; Said is what was said last, several only where nobody
	// who said one knew of the others.
	Seen map[string]int64 `json:"seen"`
	Said []MarkSaid       `json:"said"`
}

// MarkSaid is one word on it: By and N tell which, At is when by the clock there, in milliseconds.
type MarkSaid struct {
	By   string `json:"by"`
	N    int64  `json:"n"`
	At   int64  `json:"at"`
	Text string `json:"text"`
	// Early is said of what a device had before devices told each other: any word since counts for more.
	Early bool `json:"early,omitempty"`
}

// ProjectSync is what one device knows of them (POST /v1/project-sync); the answer is what both know then. A phone gives
// and gets only MarkName and MarkMuted.
type ProjectSync struct {
	Marks []ProjectMark `json:"marks"`
	// Where asks what projects at these paths of the device asked go by, and Found says so; it leaves out one it cannot
	// tell now, and has "" for what is no project.
	Where []string          `json:"where,omitempty"`
	Found map[string]string `json:"found,omitempty"`
}

// ProjectMarkView is what clients go by for one project (GET /v1/project-marks). What is missing the user has not said:
// each client and device goes by its own then. Of two devices the one with the higher Rev knows more.
type ProjectMarkView struct {
	Project string  `json:"project"`
	Muted   *bool   `json:"muted,omitempty"`
	Name    *string `json:"name,omitempty"`
	Rev     int64   `json:"rev"`
}

// MuteProjectsRequest is whether the user wants to hear of these projects, on any device (PUT /v1/project-marks).
type MuteProjectsRequest struct {
	Projects []string `json:"projects"`
	Muted    bool     `json:"muted"`
}
