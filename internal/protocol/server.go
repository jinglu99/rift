package protocol

// Tailnet tags (device-discovery.md 3.2).
const (
	TagDevice = "tag:rift-device"
	TagClient = "tag:rift-client"
	// TagServer is only on rift-server's OAuth client; it owns the other two so the client can issue either key.
	TagServer = "tag:rift-server"
)

type RegisterDeviceRequest struct {
	NodeID   string `json:"node_id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

type TokenResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

type PubkeyResponse struct {
	Pubkey string `json:"pubkey"`
}

// ConnectionPath reports how this device currently reaches another device (decision 0051).
type ConnectionPath string

const (
	PathDirect       ConnectionPath = "direct"
	PathTailnetRelay ConnectionPath = "tailnet_relay"
	PathServerRelay  ConnectionPath = "server_relay"
)

// ServerInfo is returned by GET /v1/server-info so clients know which transports the server supports.
type ServerInfo struct {
	Protocol int  `json:"protocol"`
	Tailnet  bool `json:"tailnet"`
	Relay    bool `json:"relay"`
}

// TailnetKeyResponse carries a single-use tailnet auth key issued after the server gained Tailscale credentials.
type TailnetKeyResponse struct {
	AuthKey string `json:"auth_key"`
}

// RelayControl is a JSON text frame sent from rift-server to riftd on GET /v1/relay/listen (decision 0050).
type RelayControl struct {
	Type   string `json:"type"`
	Stream string `json:"stream,omitempty"`
}

// Device is one entry of a riftd's device directory, including itself.
type Device struct {
	Info     Info   `json:"info"`
	Online   bool   `json:"online"`
	LastSeen string `json:"last_seen,omitempty"`
	Local    bool   `json:"local"`
	Error    string `json:"error,omitempty"`
	// Kind, OwnerID, OwnerName and Mine come from rift-server's accessible-devices list.
	Kind      string         `json:"kind,omitempty"`
	OwnerID   string         `json:"owner_id,omitempty"`
	OwnerName string         `json:"owner_name,omitempty"`
	Mine      bool           `json:"mine"`
	Path      ConnectionPath `json:"path,omitempty"`
	// PathSince is when Path last changed (RFC3339); RTTMs is the last heartbeat's round trip in milliseconds, 0 when offline.
	PathSince string `json:"path_since,omitempty"`
	RTTMs     int    `json:"rtt_ms,omitempty"`
	// DirectAddr is the peer's address in use while Path is direct, as ip:port; absent otherwise (decision 0121).
	DirectAddr string `json:"direct_addr,omitempty"`
}

// DeviceSettings are this device's own settings, changed from any of the owner's devices (decision 0116). In a change a
// missing field is left as it is, and RelayProviders changes only the providers it names.
type DeviceSettings struct {
	// HostExtensions lets tasks also load the skills, plugins and MCP servers the agents installed here; nil means no.
	// It is on when it is on for any agent; HostExtensionsAgents says which (decision 0123). Writing it sets every agent.
	HostExtensions *bool `json:"host_extensions,omitempty"`
	// HostExtensionsAgents is the switch per agent; a change names only the agents it changes.
	HostExtensionsAgents map[AgentKind]bool `json:"host_extensions_agents,omitempty"`
	// RelayProviders says per provider id whether this device forwards model requests for the other devices; a missing id means yes.
	RelayProviders map[string]bool `json:"relay_providers,omitempty"`
	// RemoteTerminal allows the account's other devices and the web to open terminals here; nil means yes.
	RemoteTerminal *bool `json:"remote_terminal,omitempty"`
	// RemotePorts allows other devices and the web to open pages served on this device's loopback addresses; nil means yes.
	RemotePorts *bool `json:"remote_ports,omitempty"`
	// AutoUpdate lets riftd install a new version by itself once the device has nothing to do; nil means yes.
	AutoUpdate *bool `json:"auto_update,omitempty"`
	// KeepAwake keeps the device from sleeping on its own while it is plugged in; nil when read means it cannot.
	KeepAwake *bool `json:"keep_awake,omitempty"`
	// Memory has the owner's agents here remember with Rift's tools instead of their own; nil means yes.
	Memory *bool `json:"memory,omitempty"`
	// MemoryDevices are the other devices a project here shares its memories with from its first one on; nil means none.
	MemoryDevices *[]string `json:"memory_devices,omitempty"`
	// Tools are what the user says this device has beside what Rift can see; a change replaces the list.
	Tools *[]OwnTool `json:"tools,omitempty"`
	// Proxies are how this device reaches what models come from, by provider ID or ProxyAgentPrefix and an agent for its
	// own account; a missing one follows the environment. A change names only those it changes. Always written out, so a
	// riftd from before it can be told (decision 0202).
	Proxies map[string]ProxySetting `json:"proxies"`
}

// ProxyMode is how requests to one source of models leave a device.
type ProxyMode string

const (
	// ProxyFollow leaves it to the agent's startup environment, as before there was a choice.
	ProxyFollow ProxyMode = "follow"
	ProxyNone   ProxyMode = "none"
	ProxyCustom ProxyMode = "custom"
)

// ProxyAgentPrefix goes before an agent's kind to name the account it is signed in with.
const ProxyAgentPrefix = "agent:"

// ProxySetting is one source's proxy on one device.
type ProxySetting struct {
	Mode ProxyMode `json:"mode"`
	// URL is the proxy's address with ProxyCustom. A password in it is only ever written: what is read back has
	// HasPassword instead, and writing the same address without one keeps it.
	URL         string `json:"url,omitempty"`
	HasPassword bool   `json:"has_password,omitempty"`
}

// ProxyTestRequest tries a proxy for an agent's own account without its sign-in; a provider has its own test.
type ProxyTestRequest struct {
	Source string       `json:"source"`
	Proxy  ProxySetting `json:"proxy"`
}

// ProxyTestResult says whether the way there works; a failure is a normal result.
type ProxyTestResult struct {
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms,omitempty"`
	Message   string `json:"message,omitempty"`
}

// OpenPortRequest asks this device to make a port of another device reachable here (decision 0167).
type OpenPortRequest struct {
	DeviceID string `json:"device_id"`
	Port     int    `json:"port"`
	// TaskID is the task there whose page this is, HTTPS whether the page is; both only say so in the list.
	TaskID string `json:"task_id,omitempty"`
	HTTPS  bool   `json:"https,omitempty"`
	// Manual is for one the user asked for by its number rather than by opening a page.
	Manual bool `json:"manual,omitempty"`
}

// PortGrant lets someone the device is shared with open the pages on one of its ports (decision 0169).
type PortGrant struct {
	Port      int    `json:"port"`
	UserID    string `json:"user_id"`
	UserName  string `json:"user_name"`
	ExpiresAt string `json:"expires_at"`
}

// PortGrants is all of them for the owner, together with who one can be given to, even when that is
// nobody; anyone else gets their own.
type PortGrants struct {
	Grants []PortGrant  `json:"grants"`
	People []PortPerson `json:"people,omitzero"`
}

type PortPerson struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
}

type PutPortGrantRequest struct {
	Port   int    `json:"port"`
	UserID string `json:"user_id"`
}

// CreatePreviewRequest asks rift-server to show a page served on a device under its own address (decision 0168).
type CreatePreviewRequest struct {
	DeviceID string `json:"device_id"`
	Port     int    `json:"port"`
	// Path is where on the page's server to begin, with its query; it starts with a slash.
	Path string `json:"path"`
}

// Preview is where that page is: Path goes after the address the person reaches rift-server at. Whoever has it can open
// the page until it ends.
type Preview struct {
	Path      string `json:"path"`
	ExpiresAt string `json:"expires_at"`
}

// PortMap is a port of another device reachable here on LocalPort, which differs from Port when that was taken.
type PortMap struct {
	ID        string `json:"id"`
	DeviceID  string `json:"device_id"`
	Port      int    `json:"port"`
	LocalPort int    `json:"local_port"`
	TaskID    string `json:"task_id,omitempty"`
	HTTPS     bool   `json:"https,omitempty"`
	Manual    bool   `json:"manual,omitempty"`
	// Connected is how many connections are open now. With none the port closes at ClosesAt; an older riftd tells neither.
	Connected int    `json:"connected,omitempty"`
	ClosesAt  string `json:"closes_at,omitempty"`
	// Error is why the latest connection did not come about.
	Error string `json:"error,omitempty"`
}
