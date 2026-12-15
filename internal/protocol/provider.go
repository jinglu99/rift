package protocol

// ProviderKind is a model provider configured by the user; Claude Code and agy logins need no entry (decision 0071).
type ProviderKind string

const (
	// ProviderAnthropic is an Anthropic Messages compatible endpoint with an API key.
	ProviderAnthropic ProviderKind = "api_anthropic"
	// ProviderLocal is a model served on its home device's loopback address (e.g. Ollama).
	ProviderLocal ProviderKind = "local_model"
)

func (k ProviderKind) Valid() bool { return k == ProviderAnthropic || k == ProviderLocal }

// RouteMode is how one device reaches a provider.
type RouteMode string

const (
	RouteDirect RouteMode = "direct"
	RouteVia    RouteMode = "via"
	RouteOff    RouteMode = "off"
)

func (m RouteMode) Valid() bool { return m == RouteDirect || m == RouteVia || m == RouteOff }

// ProviderConfig is the non-secret part of a provider, synced through rift-server; keys never leave the device that holds them.
type ProviderConfig struct {
	ID      string       `json:"id"`
	Kind    ProviderKind `json:"kind"`
	Name    string       `json:"name"`
	BaseURL string       `json:"base_url"`
	Models  []ModelInfo  `json:"models"`
	// HomeDeviceID is where the provider was set up (and its key saved); other devices go via it by default.
	HomeDeviceID string `json:"home_device_id"`
	// Revision is the optimistic lock: a write must name the revision it read, 0 to create.
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// ProviderDeviceRoute is an explicit choice for one device; without one the mode is derived from HomeDeviceID.
type ProviderDeviceRoute struct {
	ProviderID  string    `json:"provider_id"`
	DeviceID    string    `json:"device_id"`
	Mode        RouteMode `json:"mode"`
	ViaDeviceID string    `json:"via_device_id,omitempty"`
	UpdatedAt   string    `json:"updated_at,omitempty"`
}

// ProvidersResponse is rift-server's GET /v1/providers: every provider of the account and its explicit routes.
type ProvidersResponse struct {
	Providers []ProviderConfig      `json:"providers"`
	Routes    []ProviderDeviceRoute `json:"routes"`
}

// ProviderDeviceState is how one device reaches a provider after derivation.
type ProviderDeviceState struct {
	DeviceID    string    `json:"device_id"`
	Mode        RouteMode `json:"mode"`
	ViaDeviceID string    `json:"via_device_id,omitempty"`
	// Explicit is set when the user chose the mode; otherwise it was derived.
	Explicit bool `json:"explicit"`
	// Ready says whether a task could start now; Reason explains why not.
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitempty"`
}

// ProviderView is one provider as a device sees it: HasKey and Self are about that device only.
type ProviderView struct {
	Provider ProviderConfig        `json:"provider"`
	HasKey   bool                  `json:"has_key"`
	Self     ProviderDeviceState   `json:"self"`
	Devices  []ProviderDeviceState `json:"devices"`
}

// ProvidersView is riftd's GET /v1/providers; Synced is false when the server was unreachable and this is the last copy.
type ProvidersView struct {
	Providers    []ProviderView `json:"providers"`
	Synced       bool           `json:"synced"`
	SelfDeviceID string         `json:"self_device_id,omitempty"`
}

// SaveProviderRequest creates or edits a provider on the local socket; APIKey stays on this device.
type SaveProviderRequest struct {
	Kind     ProviderKind `json:"kind"`
	Name     string       `json:"name"`
	BaseURL  string       `json:"base_url"`
	Models   []ModelInfo  `json:"models"`
	APIKey   string       `json:"api_key,omitempty"`
	ClearKey bool         `json:"clear_key,omitempty"`
	Revision int64        `json:"revision"`
}
