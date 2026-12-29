package protocol

// Device kinds (accounts-and-devices.md 3): computers and servers run riftd and tasks; phones only operate.
const (
	KindComputer = "computer"
	KindServer   = "server"
	KindPhone    = "phone"
)

// WebGatewayDeviceID is what the web gateway presents as its device; it acts as the owner but holds no keys (decision 0076).
const WebGatewayDeviceID = "web-gateway"

// LoginDevice describes the device that is logging in; the kind decides its tailnet tag.
type LoginDevice struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Platform string `json:"platform"`
	// Pubkey is the base64url Ed25519 device public key; set once at login (decision 0048).
	Pubkey string `json:"pubkey"`
}

// LoginRequest carries a login and password, or a one-time login code instead.
type LoginRequest struct {
	Login    string      `json:"login,omitempty"`
	Password string      `json:"password,omitempty"`
	Code     string      `json:"code,omitempty"`
	Device   LoginDevice `json:"device"`
	// RequireUser makes the server refuse with 409, spending nothing, when the login is for another account.
	RequireUser string `json:"require_user,omitempty"`
}

type Account struct {
	UserID             string `json:"user_id"`
	Login              string `json:"login"`
	DisplayName        string `json:"display_name"`
	IsAdmin            bool   `json:"is_admin"`
	MustChangePassword bool   `json:"must_change_password"`
}

// LoginResponse is the same for every kind of device; AuthKey is empty when the server has no tailnet.
type LoginResponse struct {
	DeviceID         string  `json:"device_id"`
	DeviceCredential string  `json:"device_credential"`
	AuthKey          string  `json:"auth_key,omitempty"`
	ServerPubkey     string  `json:"server_pubkey"`
	Account          Account `json:"account"`
}

// AcceptInviteRequest creates the account; with a device it also logs that device in.
type AcceptInviteRequest struct {
	Login    string       `json:"login"`
	Password string       `json:"password"`
	Device   *LoginDevice `json:"device,omitempty"`
}

// AcceptInviteResponse has Login only when a device was given.
type AcceptInviteResponse struct {
	Account Account        `json:"account"`
	Login   *LoginResponse `json:"login,omitempty"`
}

// Share is one user's access to one device: the workdirs they may use there.
type Share struct {
	UserID      string   `json:"user_id"`
	Login       string   `json:"login"`
	DisplayName string   `json:"display_name"`
	Workdirs    []string `json:"workdirs"`
	CreatedAt   string   `json:"created_at"`
}

type PutShareRequest struct {
	UserID string `json:"user_id"`
	// Workdirs defaults to ~/Rift/<login>.
	Workdirs []string `json:"workdirs,omitempty"`
}

// Trust is what a device checks remote requests against; riftd refreshes it every minute (decision 0062).
type Trust struct {
	OwnerID string  `json:"owner_id"`
	Shares  []Share `json:"shares"`
	// RemovedDevices covers the last token lifetime, so a token of a removed device is rejected until it expires anyway.
	RemovedDevices []string `json:"removed_devices"`
	DisabledUsers  []string `json:"disabled_users"`
	// Delegations lists who may currently run agents on this device through which execution device (decision 0072).
	Delegations []DelegationGrant `json:"delegations"`
	// IssuedAtMS is the server's clock (Unix milliseconds) when it built this snapshot.
	IssuedAtMS int64 `json:"issued_at_ms"`
}

// DelegationGrant says UserID may drive agents on the agent device through ExecDeviceID.
type DelegationGrant struct {
	UserID       string `json:"user_id"`
	ExecDeviceID string `json:"exec_device_id"`
}

// CreateDelegationRequest is sent by the user's own device: let ExecDeviceID use AgentDeviceID on my behalf.
type CreateDelegationRequest struct {
	ExecDeviceID  string `json:"exec_device_id"`
	AgentDeviceID string `json:"agent_device_id"`
}

// DelegationTokenRequest is sent by the execution device to act for UserID on AgentDeviceID.
type DelegationTokenRequest struct {
	UserID        string `json:"user_id"`
	AgentDeviceID string `json:"agent_device_id"`
}

type DelegationTokenResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
	// Agent is how to reach and pin the agent device, which the execution device may not otherwise know.
	Agent AccessibleDevice `json:"agent"`
}

// AccountDevice is one device logged in to my account.
type AccountDevice struct {
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Platform   string `json:"platform"`
	NodeID     string `json:"node_id"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at"`
	Current    bool   `json:"current"`
}

// RenameDeviceRequest is the body of PATCH /v1/devices/{id}: a new name for one of the caller's own devices (decision 0109).
type RenameDeviceRequest struct {
	Name string `json:"name"`
}

// AccessibleDevice is a device I can run tasks on: mine, or shared with me (then Workdirs is my access).
type AccessibleDevice struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Platform string `json:"platform"`
	NodeID   string `json:"node_id"`
	Pubkey   string `json:"pubkey"`
	// Protocol is the oldest protocol the device speaks, as it last reported; 0 until it does (decision 0256).
	Protocol    int      `json:"protocol"`
	RelayOnline bool     `json:"relay_online"`
	OwnerID     string   `json:"owner_id"`
	OwnerName   string   `json:"owner_name"`
	Mine        bool     `json:"mine"`
	Workdirs    []string `json:"workdirs"`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// LoginCodeResponse carries the install command with a one-time login code for adding a server.
type LoginCodeResponse struct {
	Command string `json:"command"`
	// Link is "<server URL>#<code>", for `riftd login <link>` on a server that already has riftd.
	Link      string `json:"link"`
	ExpiresAt string `json:"expires_at"`
}

type UserSummary struct {
	UserID      string `json:"user_id"`
	Login       string `json:"login"`
	DisplayName string `json:"display_name"`
}

type AdminUser struct {
	UserID             string `json:"user_id"`
	Login              string `json:"login"`
	DisplayName        string `json:"display_name"`
	IsAdmin            bool   `json:"is_admin"`
	Disabled           bool   `json:"disabled"`
	MustChangePassword bool   `json:"must_change_password"`
	Devices            int    `json:"devices"`
	CreatedAt          string `json:"created_at"`
}

type CreateInviteRequest struct {
	DisplayName string `json:"display_name"`
}

type InviteResponse struct {
	Link      string `json:"link"`
	ExpiresAt string `json:"expires_at"`
}

type ResetPasswordResponse struct {
	TemporaryPassword string `json:"temporary_password"`
}

// LocalLoginRequest is the local socket's login: a password, an invite link (with the new login and password), or a login link.
type LocalLoginRequest struct {
	ServerURL  string `json:"server_url,omitempty"`
	Login      string `json:"login,omitempty"`
	Password   string `json:"password,omitempty"`
	InviteLink string `json:"invite_link,omitempty"`
	// CodeLink is "<server URL>#<login code>".
	CodeLink string `json:"code_link,omitempty"`
	// ConfirmSwitch allows logging in as an account other than the last one, which clears this device's task history.
	ConfirmSwitch bool `json:"confirm_switch,omitempty"`
	// Kind is server only for `riftd login` on a server; the desktop leaves it empty (computer).
	Kind string `json:"kind,omitempty"`
}

// LocalAccount is this device's login state as riftd or the phone node sees it.
type LocalAccount struct {
	LoggedIn           bool     `json:"logged_in"`
	ServerURL          string   `json:"server_url,omitempty"`
	Account            *Account `json:"account,omitempty"`
	DeviceID           string   `json:"device_id,omitempty"`
	ServerOnline       bool     `json:"server_online"`
	ServerOfflineSince string   `json:"server_offline_since,omitempty"`
	TokenExpiresAt     string   `json:"token_expires_at,omitempty"`
	// Tailnet is true when this device has joined the server's tailnet (decision 0047).
	Tailnet bool `json:"tailnet,omitempty"`
	// RelayOnline is true while this device holds an active relay control connection to rift-server.
	RelayOnline   bool `json:"relay_online,omitempty"`
	ServerTailnet bool `json:"server_tailnet,omitempty"`
	ServerRelay   bool `json:"server_relay,omitempty"`
	TryDirect     bool `json:"try_direct,omitempty"`
}

// SetDirectRequest toggles whether this device tries direct tailnet connections (decision 0047).
type SetDirectRequest struct {
	TryDirect bool `json:"try_direct"`
}

// SwitchAccountResponse is the 409 body when logging in as a different account needs confirmation.
type SwitchAccountResponse struct {
	Error      string `json:"error"`
	SwitchFrom string `json:"switch_from"`
}
