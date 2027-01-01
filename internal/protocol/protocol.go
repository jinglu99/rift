// Package protocol holds the wire types shared by riftd, rift-server and the clients.
package protocol

const (
	// Version is the latest protocol this build speaks; a change that devices not yet updated cannot follow raises it.
	Version = 4
	// MinVersion is the oldest protocol this build still speaks. It goes up only with the old ways taken out of the code,
	// and never past what CompatibleReleases asks for (decision 0256).
	MinVersion = 4
	// CompatibleReleases is how many releases back a device may be and still work with this one; the tests hold MinVersion to it.
	CompatibleReleases = 3
	Port               = 7443
)

type Info struct {
	DeviceID string `json:"device_id"`
	// ServerURL is the rift-server this device joined; empty until it joins.
	ServerURL    string `json:"server_url,omitempty"`
	Name         string `json:"name"`
	Owner        string `json:"owner"`
	Platform     string `json:"platform"`
	RiftdVersion string `json:"riftd_version"`
	// Protocol is the oldest protocol this device speaks: releases up to 0.1.8 connect only if it equals their own (decision 0256).
	Protocol int `json:"protocol"`
	// ProtocolLatest is the latest one it speaks; absent from releases up to 0.1.8, which speak only Protocol.
	ProtocolLatest int         `json:"protocol_latest,omitempty"`
	Agents         []AgentInfo `json:"agents"`
	Workdirs       []string    `json:"workdirs"`
	Load           Load        `json:"load"`
	// Service says how this device's riftd is installed (decision 0111).
	Service ServiceInfo `json:"service"`
	// Addresses are this device's own addresses, tailnet ones first; absent while it has none (decision 0121).
	Addresses []DeviceAddress `json:"addresses,omitempty"`
	// ProviderSharing says this riftd follows ProviderConfig.Sharing; one from before hands a provider's key to every device (decision 0200).
	ProviderSharing bool `json:"provider_sharing,omitempty"`
	// Hub says this riftd takes work from tasks on the account's other devices (decision 0208).
	Hub bool `json:"hub,omitempty"`
	// BossAsks means that bosses on it can be asked for help by others.
	BossAsks bool `json:"boss_asks,omitempty"`
	// TodoAsks means that bosses on it can be told what the user said of something major that another device keeps.
	TodoAsks bool `json:"todo_asks,omitempty"`
	// Cleans means that it cleans up what a boss's tasks are done with.
	Cleans bool `json:"cleans,omitempty"`
	// CutNotes means that it takes word of work that was cut off (decision 0223).
	CutNotes bool `json:"cut_notes,omitempty"`
	// Steers means that a boss's message can be said into a turn on it, and taken back (decision 0243).
	Steers bool `json:"steers,omitempty"`
	// ModelLimits means that it keeps to which models a boss may use (decision 0268).
	ModelLimits bool `json:"model_limits,omitempty"`
	// TellsAskers means that a report from another device gets to the conversation it names (decision 0259).
	TellsAskers bool `json:"tells_askers,omitempty"`
	// TellsProjects means that it tells a boss on another device which projects it has for it (decision 0260).
	TellsProjects bool `json:"tells_projects,omitempty"`
	// MakesProjects means that a boss can have a new project made on it (decision 0261).
	MakesProjects bool `json:"makes_projects,omitempty"`
	// SwitchesAgent means that another agent can go on with a task on it (decision 0267).
	SwitchesAgent bool `json:"switches_agent,omitempty"`
	// Queues means that it keeps what a boss gives away while there is no room, and makes a task under the id it is told
	// (decision 0270).
	Queues bool `json:"queues,omitempty"`
	// SharesProjects means that it goes by what the user said of a project on their other devices (decision 0272).
	SharesProjects bool `json:"shares_projects,omitempty"`
	// Settles means that a boss on another device can take away what it keeps by the user's words (decision 0271).
	Settles bool `json:"settles,omitempty"`
	// ClearsTodos means that it knows what goes when the user has the board cleared (decision 0287).
	ClearsTodos bool `json:"clears_todos,omitempty"`
	// SharesMemories means that it has the memories of a project where the project is, by itself, and lets a boss on
	// another device look into those of its projects (decision 0277).
	SharesMemories bool `json:"shares_memories,omitempty"`
	// MovesTodos means that something on the board comes to it as it is, under the same id (decision 0278).
	MovesTodos bool `json:"moves_todos,omitempty"`
	// RefersTodos means that what it keeps can be ended for something another device keeps (decision 0280).
	RefersTodos bool `json:"refers_todos,omitempty"`
	// HandsTodos means that others can have what is on its board for the asking (decision 0281).
	HandsTodos bool `json:"hands_todos,omitempty"`
	// EditsRules means that the rules of its project groups can be read and written (decision 0283).
	EditsRules bool `json:"edits_rules,omitempty"`
	// Merges means that one message takes the place of those its sender wrote before that were not seen yet (decision 0291).
	Merges bool `json:"merges,omitempty"`
	// TellsWork means that it says which tasks it was given it is still at (decision 0284).
	TellsWork bool `json:"tells_work,omitempty"`
	// HearsCleaned means that it cleans in the background, and shows in its boss's conversation what was cleaned on
	// another device (decision 0289).
	HearsCleaned bool `json:"hears_cleaned,omitempty"`
	// KeepsWorks means that it keeps works, and lets only one task at a time change a folder of one (decision 0296).
	KeepsWorks bool `json:"keeps_works,omitempty"`
}

// DeviceAddress is one address of a device: its tailnet address, or an address of one of its network interfaces (decision 0121).
type DeviceAddress struct {
	// Kind says which of the two it is.
	Kind AddressKind `json:"kind"`
	// IP is the address, without a prefix or a port.
	IP string `json:"ip"`
	// Interface names the network interface a lan address is on; empty for a tailnet address.
	Interface string `json:"interface,omitempty"`
}

// AddressKind is where a DeviceAddress comes from.
type AddressKind string

const (
	AddressLAN     AddressKind = "lan"
	AddressTailnet AddressKind = "tailnet"
)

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
	// SendsTo is set when the login's conversations do not go to the agent's maker, or this device cannot tell
	// (decision 0265). Nil is the maker, or a device too old to say.
	SendsTo *Recipient `json:"sends_to,omitempty"`
	// Card is what the agent says of itself; without one nothing is known of it.
	Card *AgentCard `json:"card,omitempty"`
}

// Recipient is who gets a conversation, for showing: a host or a cloud's name; an empty To is not known.
type Recipient struct {
	To string `json:"to,omitempty"`
}

// Load: percentages are 0–100 and memory is in GiB (decision 0016).
type Load struct {
	CPU          float64 `json:"cpu"`
	MemUsedGB    float64 `json:"mem_used"`
	MemTotalGB   float64 `json:"mem_total"`
	Disk         float64 `json:"disk"`
	RunningTasks int     `json:"running_tasks"`
}
