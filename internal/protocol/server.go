package protocol

// Tailnet tags (device-discovery.md 3.2).
const (
	TagDevice = "tag:rift-device"
	TagClient = "tag:rift-client"
	// TagServer is only on rift-server's OAuth client; it owns the other two so the client can issue either key.
	TagServer = "tag:rift-server"
)

type JoinRequest struct {
	Code string `json:"code"`
}

type JoinResponse struct {
	AuthKey          string `json:"auth_key"`
	DeviceCredential string `json:"device_credential"`
	ServerPubkey     string `json:"server_pubkey"`
	UserID           string `json:"user_id"`
	UserName         string `json:"user_name"`
}

type RegisterDeviceRequest struct {
	NodeID   string `json:"node_id"`
	Name     string `json:"name"`
	Platform string `json:"platform"`
}

type TokenResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
}

// ServerDevice is a device as rift-server knows it: who owns it, not whether it is online.
type ServerDevice struct {
	DeviceID     string `json:"device_id"`
	Name         string `json:"name"`
	OwnerID      string `json:"owner_id"`
	Platform     string `json:"platform"`
	RegisteredAt string `json:"registered_at"`
}

// Join code kinds: a device runs riftd and tasks; a client (the phone app) only operates other devices.
const (
	JoinKindDevice = "device"
	JoinKindClient = "client"
)

type JoinCommandRequest struct {
	// Kind defaults to JoinKindDevice.
	Kind string `json:"kind,omitempty"`
}

// JoinServerRequest asks the local riftd to join a rift-server while running; link is "<server URL>#<join code>".
type JoinServerRequest struct {
	Link string `json:"link"`
}

// JoinCommandResponse carries a shell command for devices, or a rift://join link for clients.
type JoinCommandResponse struct {
	Command   string `json:"command"`
	Link      string `json:"link,omitempty"`
	ExpiresAt string `json:"expires_at"`
}

type PubkeyResponse struct {
	Pubkey string `json:"pubkey"`
}

// Device is one entry of a riftd's device directory, including itself.
type Device struct {
	Info     Info   `json:"info"`
	Online   bool   `json:"online"`
	LastSeen string `json:"last_seen,omitempty"`
	Local    bool   `json:"local"`
	Error    string `json:"error,omitempty"`
}
