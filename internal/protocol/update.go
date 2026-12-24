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
	UpdateReady       UpdateState = "ready"
	UpdateFailed      UpdateState = "failed"
)

// UpdateStatus is the answer of GET /v1/update.
type UpdateStatus struct {
	State UpdateState `json:"state"`
	// Latest is the newer release's version, and Size its package's size in bytes.
	Latest string `json:"latest,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Error  string `json:"error,omitempty"`
	// File is the downloaded package; other devices are never told it.
	File string `json:"file,omitempty"`
}
