package protocol

// TodoPlace is the project a thing is about when the device that keeps the thing does not have it (decision 0279): its
// repository, or for a folder in none the one place it is at. Name is only for showing.
type TodoPlace struct {
	Name    string `json:"name"`
	Repo    string `json:"repo,omitempty"`
	RepoDir string `json:"repo_dir,omitempty"`
	// DeviceID and Path are where it was seen, Group how the user has it told from others there, as in Project.
	DeviceID string       `json:"device_id"`
	Path     string       `json:"path"`
	Group    ProjectGroup `json:"group"`
	// On is what the devices that have it are called, and Away that none of them is there now; both are worked out when it
	// is read.
	On   []string `json:"on,omitempty"`
	Away bool     `json:"away,omitempty"`
}
