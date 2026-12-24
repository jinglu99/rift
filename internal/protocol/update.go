package protocol

// UpdateState is where a device stands with the newest release.
type UpdateState string

const (
	// UpdateOff is a build or install that never updates itself.
	UpdateOff UpdateState = "off"
	// UpdateChecking is also the state before the first check.
	UpdateChecking UpdateState = "checking"
	UpdateCurrent  UpdateState = "current"
	// UpdateAvailable waits for the user to allow the download.
	UpdateAvailable   UpdateState = "available"
	UpdateDownloading UpdateState = "downloading"
	// UpdateReady waits for the user; UpdateWaiting installs by itself once the device has nothing to do.
	UpdateReady      UpdateState = "ready"
	UpdateWaiting    UpdateState = "waiting"
	UpdateInstalling UpdateState = "installing"
	UpdateFailed     UpdateState = "failed"
)

// UpdateBusy counts what restarting riftd would cut off.
type UpdateBusy struct {
	// Tasks are running, or waiting for the user.
	Tasks int `json:"tasks,omitempty"`
	// Background is what the agents of tasks that are done with their turn still run.
	Background    int `json:"background,omitempty"`
	SideQuestions int `json:"side_questions,omitempty"`
	// Hosted are agents other devices borrow, and Relays model requests forwarded for them.
	Hosted    int `json:"hosted,omitempty"`
	Relays    int `json:"relays,omitempty"`
	Installs  int `json:"installs,omitempty"`
	Clones    int `json:"clones,omitempty"`
	Terminals int `json:"terminals,omitempty"`
}

// UpdateStatus is the answer of GET /v1/update.
type UpdateStatus struct {
	State UpdateState `json:"state"`
	// Version is the one running now.
	Version string `json:"version,omitempty"`
	// Latest is the newer release's version, and Size its package's size in bytes.
	Latest string `json:"latest,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Error  string `json:"error,omitempty"`
	// File is the downloaded package; other devices are never told it.
	File string `json:"file,omitempty"`
	// Busy says what a package that is ready is waiting for; absent when nothing is.
	Busy *UpdateBusy `json:"busy,omitempty"`
}
