// Package protocol holds the wire types shared by riftd, rift-server and the clients.
package protocol

const (
	Version = 3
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
	// Service says how this device's riftd is installed (decision 0111).
	Service ServiceInfo `json:"service"`
}

// ServiceInfo is how riftd runs on its device: bundled with the desktop app, installed as a service by the install script, or started by hand.
type ServiceInfo struct {
	Installed bool   `json:"installed"`
	ManagedBy string `json:"managed_by"`
}

const (
	ManagedByDesktop = "desktop"
	ManagedByScript  = "script"
	ManagedByManual  = "manual"
)

type AgentKind string

const (
	AgentClaudeCode  AgentKind = "claude-code"
	AgentAntigravity AgentKind = "agy"
)

// Valid reports whether k is a supported AgentKind.
func (k AgentKind) Valid() bool {
	return k == AgentClaudeCode || k == AgentAntigravity
}

// ModelInfo describes one selectable model exposed by an agent or provider.
type ModelInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
}

type AgentInfo struct {
	Kind           AgentKind   `json:"kind"`
	Installed      bool        `json:"installed"`
	Version        string      `json:"version,omitempty"`
	LoggedIn       bool        `json:"logged_in"`
	TokenExpiresAt string      `json:"token_expires_at,omitempty"`
	Models         []ModelInfo `json:"models,omitempty"`
}

// Load: percentages are 0–100 and memory is in GiB (decision 0016).
type Load struct {
	CPU          float64 `json:"cpu"`
	MemUsedGB    float64 `json:"mem_used"`
	MemTotalGB   float64 `json:"mem_total"`
	Disk         float64 `json:"disk"`
	RunningTasks int     `json:"running_tasks"`
}
