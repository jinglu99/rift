// Package protocol holds the wire types shared by riftd, rift-server and the clients.
package protocol

const (
	Version = 1
	Port    = 7443
)

type Info struct {
	DeviceID string `json:"device_id"`
	// ServerURL is the rift-server this device joined; empty until it joins.
	ServerURL    string      `json:"server_url,omitempty"`
	Name         string      `json:"name"`
	Owner        string      `json:"owner"`
	Platform     string      `json:"platform"`
	RiftdVersion string      `json:"riftd_version"`
	Protocol     int         `json:"protocol"`
	Agents       []AgentInfo `json:"agents"`
	Workdirs     []string    `json:"workdirs"`
	Load         Load        `json:"load"`
}

type AgentKind string

const (
	AgentClaudeCode  AgentKind = "claude-code"
	AgentAntigravity AgentKind = "agy"
)

type AgentInfo struct {
	Kind           AgentKind `json:"kind"`
	Installed      bool      `json:"installed"`
	Version        string    `json:"version,omitempty"`
	LoggedIn       bool      `json:"logged_in"`
	TokenExpiresAt string    `json:"token_expires_at,omitempty"`
}

// Load: percentages are 0–100 and memory is in GiB (decision 0016).
type Load struct {
	CPU          float64 `json:"cpu"`
	MemUsedGB    float64 `json:"mem_used"`
	MemTotalGB   float64 `json:"mem_total"`
	Disk         float64 `json:"disk"`
	RunningTasks int     `json:"running_tasks"`
}
