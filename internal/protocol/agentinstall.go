package protocol

// InstallStatus is where an agent install on a device stands (decision 0095).
type InstallStatus string

const (
	InstallIdle    InstallStatus = "idle"
	InstallRunning InstallStatus = "running"
	InstallDone    InstallStatus = "done"
	InstallFailed  InstallStatus = "failed"
)

// AgentInstallState is the latest install of one agent on a device; it lives in memory and resets with riftd.
type AgentInstallState struct {
	Agent     AgentKind     `json:"agent"`
	Status    InstallStatus `json:"status"`
	StartedAt string        `json:"started_at,omitempty"`
	EndedAt   string        `json:"ended_at,omitempty"`
	// Error says in the user's words why it failed.
	Error string `json:"error,omitempty"`
	// ManualCommand is what to run by hand when the device cannot fetch the installer.
	ManualCommand string `json:"manual_command,omitempty"`
	// Output is the tail of the installer's output.
	Output string `json:"output,omitempty"`
}
