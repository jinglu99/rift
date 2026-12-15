package protocol

// Device kinds (accounts-and-devices.md 3): computers and servers run riftd and tasks; phones only operate.
const (
	KindComputer = "computer"
	KindServer   = "server"
	KindPhone    = "phone"
)

// LoginDevice describes the device that is logging in; the kind decides its tailnet tag.
type LoginDevice struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Platform string `json:"platform"`
}

// LoginRequest carries a login and password, or a one-time login code instead.
type LoginRequest struct {
	Login    string      `json:"login,omitempty"`
	Password string      `json:"password,omitempty"`
	Code     string      `json:"code,omitempty"`
	Device   LoginDevice `json:"device"`
}

type Account struct {
	UserID             string `json:"user_id"`
	Login              string `json:"login"`
	DisplayName        string `json:"display_name"`
	IsAdmin            bool   `json:"is_admin"`
	MustChangePassword bool   `json:"must_change_password"`
}

// LoginResponse is the same for every kind of device; the auth key is single-use.
type LoginResponse struct {
	DeviceID         string  `json:"device_id"`
	DeviceCredential string  `json:"device_credential"`
	AuthKey          string  `json:"auth_key"`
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

// Trust is what a device checks remote requests against; riftd refreshes it every minute (decision 0038).
type Trust struct {
	OwnerID string  `json:"owner_id"`
	Shares  []Share `json:"shares"`
	// RemovedDevices covers the last token lifetime, so a token of a removed device is rejected until it expires anyway.
	RemovedDevices []string `json:"removed_devices"`
	DisabledUsers  []string `json:"disabled_users"`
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

// AccessibleDevice is a device I can run tasks on: mine, or shared with me (then Workdirs is my access).
type AccessibleDevice struct {
	DeviceID  string   `json:"device_id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	Platform  string   `json:"platform"`
	NodeID    string   `json:"node_id"`
	OwnerID   string   `json:"owner_id"`
	OwnerName string   `json:"owner_name"`
	Mine      bool     `json:"mine"`
	Workdirs  []string `json:"workdirs"`
}

type ChangePasswordRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

// LoginCodeResponse carries the install command with a one-time login code for adding a server.
type LoginCodeResponse struct {
	Command string `json:"command"`
	// Link is "<server URL>#<code>", for `riftd login --code` on a server that already has riftd.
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
