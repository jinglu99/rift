package protocol

// WebGatewayDeviceID is the device ID rift-server's web gateway presents to riftd; it is not a real device (decision 0076).
const WebGatewayDeviceID = "web-gateway"

// ExtensionKind is what a library entry gives the agent.
type ExtensionKind string

const (
	ExtensionSkill ExtensionKind = "skill"
	ExtensionMCP   ExtensionKind = "mcp"
)

// ExtensionOrigin says whether an entry follows its source on this device or is a copy from another device.
type ExtensionOrigin string

const (
	OriginLink ExtensionOrigin = "link"
	OriginCopy ExtensionOrigin = "copy"
)

// ExtensionStatus is whether an entry can be loaded now.
type ExtensionStatus string

const (
	ExtensionOK      ExtensionStatus = "ok"
	ExtensionMissing ExtensionStatus = "missing"
	ExtensionInvalid ExtensionStatus = "invalid"
)

// ExtensionSource is where a linked entry lives on this device.
type ExtensionSource struct {
	// Agent is the agent that installed it; empty is the directory several agents share (~/.agents/skills).
	Agent AgentKind `json:"agent,omitempty"`
	Path  string    `json:"path"`
	// Plugin is the plugin the skill or MCP server came with, if any.
	Plugin string `json:"plugin,omitempty"`
	// Server is the MCP server's name inside the file at Path.
	Server string `json:"server,omitempty"`
}

// MCPSummary describes an MCP server without the values of its environment variables or headers.
type MCPSummary struct {
	// Type is stdio, http or sse.
	Type       string   `json:"type"`
	Command    string   `json:"command,omitempty"`
	URL        string   `json:"url,omitempty"`
	EnvKeys    []string `json:"env_keys,omitempty"`
	HeaderKeys []string `json:"header_keys,omitempty"`
}

// Extension is one skill or MCP server in this device's Rift library.
type Extension struct {
	ID          string          `json:"id"`
	Kind        ExtensionKind   `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Origin      ExtensionOrigin `json:"origin"`
	// Source is set for a linked entry.
	Source *ExtensionSource `json:"source,omitempty"`
	// CopiedFrom is the name of the device a copied entry came from.
	CopiedFrom string `json:"copied_from,omitempty"`
	Enabled    bool   `json:"enabled"`
	// Status and StatusText are worked out on every read.
	Status     ExtensionStatus `json:"status"`
	StatusText string          `json:"status_text,omitempty"`
	MCP        *MCPSummary     `json:"mcp,omitempty"`
	// Agents are the agents that can load it.
	Agents []AgentKind `json:"agents"`
}

// FoundExtension is a skill or MCP server an agent installed on this device, as a scan finds it.
type FoundExtension struct {
	// ID stays the same between scans, so the client can import what it was shown.
	ID          string          `json:"id"`
	Agent       AgentKind       `json:"agent,omitempty"`
	Kind        ExtensionKind   `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Path        string          `json:"path"`
	Plugin      string          `json:"plugin,omitempty"`
	MCP         *MCPSummary     `json:"mcp,omitempty"`
	Imported    bool            `json:"imported"`
	Status      ExtensionStatus `json:"status"`
	StatusText  string          `json:"status_text,omitempty"`
}

type ExtensionsResponse struct {
	Items []Extension `json:"items"`
}

type ScanExtensionsResponse struct {
	Found []FoundExtension `json:"found"`
}

type ImportExtensionsRequest struct {
	IDs []string `json:"ids"`
}

type ImportFromDeviceRequest struct {
	DeviceID string   `json:"device_id"`
	IDs      []string `json:"ids"`
}

// SetExtensionRequest changes only whether an entry is loaded.
type SetExtensionRequest struct {
	Enabled *bool `json:"enabled"`
}

// ExportFile is one file of an exported skill, its path relative to the skill's folder.
type ExportFile struct {
	Path string `json:"path"`
	Mode uint32 `json:"mode"`
	Data []byte `json:"data"`
}

// ExtensionExport is an entry as one of the owner's other devices copies it; MCPConfig keeps the env values.
type ExtensionExport struct {
	Kind        ExtensionKind `json:"kind"`
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Files       []ExportFile  `json:"files,omitempty"`
	MCPConfig   []byte        `json:"mcp_config,omitempty"`
}

// DeviceSettings are this device's own settings, changed from any of the owner's devices.
type DeviceSettings struct {
	// HostExtensions lets tasks also load the skills, plugins and MCP servers the agents installed here themselves.
	HostExtensions bool `json:"host_extensions"`
}
