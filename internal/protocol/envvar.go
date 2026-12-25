package protocol

// EnvVarKind is empty for a secret, as every variable was before there were kinds. A variable never changes its kind:
// one of the same name takes its place instead.
type EnvVarKind string

// EnvVarPlain is a variable that is no secret: all the account's computers and servers have it and agents see its value.
const EnvVarPlain EnvVarKind = "plain"

// EnvVarMeta is all rift-server keeps about a variable: never its value (decision 0180).
type EnvVarMeta struct {
	ID   string     `json:"id"`
	Name string     `json:"name"`
	Note string     `json:"note"`
	Kind EnvVarKind `json:"kind,omitempty"`
	// DeviceIDs is empty for a plain variable. For a secret it is for showing and for a device to see it was taken off; the devices holding the value go by their own list.
	DeviceIDs []string `json:"device_ids"`
	Revision  int64    `json:"revision"`
	// WriteID is random per write, so a device whose write got no answer can tell whether it went through.
	WriteID string `json:"write_id"`
	// Held maps a device to the revision it last reported holding.
	Held      map[string]int64 `json:"held,omitempty"`
	UpdatedAt string           `json:"updated_at,omitempty"`
}

type EnvVarsResponse struct {
	Vars []EnvVarMeta `json:"vars"`
}

// EnvVarHeld replaces what the calling device reported before: variable ID to the revision it holds.
type EnvVarHeld struct {
	Held map[string]int64 `json:"held"`
}

// EnvVarDevice is a device the user picked, with the hash of its public key at that time.
type EnvVarDevice struct {
	DeviceID string `json:"device_id"`
	KeyHash  string `json:"key_hash"`
}

// EnvVarPush carries a variable with its value from one device holding it to another the user picked.
type EnvVarPush struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Note     string         `json:"note"`
	Kind     EnvVarKind     `json:"kind,omitempty"`
	Value    string         `json:"value"`
	Devices  []EnvVarDevice `json:"devices"`
	Revision int64          `json:"revision"`
	WriteID  string         `json:"write_id"`
}

// SaveEnvVarRequest creates or edits a variable; an empty Value on an edit keeps the one there is.
type SaveEnvVarRequest struct {
	Name      string     `json:"name"`
	Note      string     `json:"note"`
	Kind      EnvVarKind `json:"kind,omitempty"`
	Value     string     `json:"value,omitempty"`
	DeviceIDs []string   `json:"device_ids"`
	Revision  int64      `json:"revision"`
	// PlainOK is set once the user has been told that the value of a plain variable looks like a credential.
	PlainOK bool `json:"plain_ok,omitempty"`
}

type EnvVarState string

const (
	EnvVarReady EnvVarState = "ready"
	// EnvVarWaiting is a picked device that has not received the current value.
	EnvVarWaiting EnvVarState = "waiting"
	// EnvVarRemoving is a device taken off that has not yet reported its value gone.
	EnvVarRemoving EnvVarState = "removing"
)

type EnvVarDeviceState struct {
	DeviceID string      `json:"device_id"`
	State    EnvVarState `json:"state"`
	// NeedsUpdate is set when that device's Rift is too old to receive variables.
	NeedsUpdate bool `json:"needs_update,omitempty"`
}

type EnvVarView struct {
	Var EnvVarMeta `json:"var"`
	// HasValue is whether the device answering holds the value.
	HasValue bool `json:"has_value"`
	// Value is there for a plain variable only.
	Value   string              `json:"value,omitempty"`
	Devices []EnvVarDeviceState `json:"devices"`
	// Picked is where this device itself recorded the value may go; an edit starts from it, never from Var.DeviceIDs,
	// which is only the server's word.
	Picked []string `json:"picked,omitempty"`
	// Unconfirmed is set when Picked arrived with the value from another device and nobody has looked at it here.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
	// Behind is set when the value here is not the latest.
	Behind bool `json:"behind,omitempty"`
}

type EnvVarsView struct {
	Vars []EnvVarView `json:"vars"`
	// Synced is false when rift-server could not be asked and this is the last known list.
	Synced       bool   `json:"synced"`
	SelfDeviceID string `json:"self_device_id"`
	// Codes are the check codes of this device and the others a value may go to, by device ID, for the user to compare with
	// what that device says of itself: the first time one is picked, its key is known on the server's word only.
	Codes map[string]string `json:"codes,omitempty"`
}

// EnvVarRef is what an agent and an approval card see of a variable.
type EnvVarRef struct {
	Name     string     `json:"name"`
	Note     string     `json:"note,omitempty"`
	Kind     EnvVarKind `json:"kind,omitempty"`
	HasValue bool       `json:"has_value"`
	// Value is there for a plain variable only.
	Value string `json:"value,omitempty"`
	// Behind is set when the value here is not the latest.
	Behind bool `json:"behind,omitempty"`
	// Devices names the devices that have the value.
	Devices []string `json:"devices,omitempty"`
	// SendsTo names the other devices a new value saved here goes to.
	SendsTo []string `json:"sends_to,omitempty"`
}

// EnvVarsSole counts the values no other device is known to hold: logging out here loses them.
type EnvVarsSole struct {
	Count int `json:"count"`
}

type AgentEnvRequest struct {
	Names []string `json:"names"`
}

// AgentEnvResponse is the only answer of riftd that carries the values of secrets: to a running task, for names approved
// in it.
type AgentEnvResponse struct {
	Values map[string]string `json:"values"`
	// Plain names those that need no hiding in what the command prints.
	Plain []string `json:"plain,omitempty"`
}

// AgentSaveEnvRequest is a running task saving a credential it found on the device; the value never passes the conversation.
type AgentSaveEnvRequest struct {
	Name  string `json:"name"`
	Note  string `json:"note,omitempty"`
	Value string `json:"value"`
}

type AgentEnvList struct {
	Vars []EnvVarRef `json:"vars"`
}
