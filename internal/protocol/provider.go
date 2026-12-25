package protocol

import "slices"

// ProviderKind is a model provider configured by the user; Claude Code and agy logins need no entry (decision 0071).
type ProviderKind string

const (
	// ProviderAnthropic is an Anthropic Messages compatible endpoint with an API key.
	ProviderAnthropic ProviderKind = "api_anthropic"
	// ProviderLocal is a model served on its home device's loopback address (e.g. Ollama).
	ProviderLocal ProviderKind = "local_model"
)

func (k ProviderKind) Valid() bool { return k == ProviderAnthropic || k == ProviderLocal }

// KeyHeader is which request header carries a provider's key; gateways differ in what they take (decision 0189).
type KeyHeader string

const (
	// KeyHeaderBoth sends both, as Claude Code does with apiKeyHelper (decision 0083).
	KeyHeaderBoth   KeyHeader = ""
	KeyHeaderAPIKey KeyHeader = "x_api_key"
	KeyHeaderBearer KeyHeader = "authorization"
)

func (h KeyHeader) Valid() bool {
	return h == KeyHeaderBoth || h == KeyHeaderAPIKey || h == KeyHeaderBearer
}

// ModelProtocol is an API a provider's address speaks. Requests are passed on as they are, never translated (decision 0071).
type ModelProtocol string

const (
	ProtocolAnthropic ModelProtocol = "anthropic"
	// ProtocolResponses is OpenAI's Responses API, which Codex uses (decision 0212).
	ProtocolResponses ModelProtocol = "openai_responses"
)

func (p ModelProtocol) Valid() bool { return p == ProtocolAnthropic || p == ProtocolResponses }

// Speaks says whether p is among list; an empty list is a provider that speaks Anthropic Messages only.
func Speaks(list []ModelProtocol, p ModelProtocol) bool {
	return len(list) == 0 && p == ProtocolAnthropic || slices.Contains(list, p)
}

// Sharing is which of the account's computers and servers can use a provider, and so which of them get its key (decision 0200).
type Sharing string

const (
	// SharingUnset is a provider from before there was a choice: each device goes by its route or DirectDefault, and all get the key.
	SharingUnset Sharing = ""
	// SharingPrivate leaves the provider to its home device.
	SharingPrivate Sharing = "private"
	// SharingShared has every device go direct.
	SharingShared Sharing = "shared"
	// SharingRelay has the other devices go through the home device.
	SharingRelay Sharing = "relay"
	// SharingCustom goes by each device's route; one without a route does not use the provider.
	SharingCustom Sharing = "custom"
)

func (s Sharing) Valid() bool {
	return s.PerDevice() || s == SharingPrivate || s == SharingShared || s == SharingRelay
}

// PerDevice says whether the routes chosen for single devices count.
func (s Sharing) PerDevice() bool { return s == SharingUnset || s == SharingCustom }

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
	// KeyHeader is left out for the default, which servers and devices from before it understand.
	KeyHeader KeyHeader `json:"key_header,omitempty"`
	// HomeDeviceID is where the provider was set up (and its key saved).
	HomeDeviceID string `json:"home_device_id"`
	// DirectDefault has other devices go direct too unless told otherwise; the server sets it on creation and ignores it
	// in writes, so providers from before keep going via their home (decision 0192).
	DirectDefault bool `json:"direct_default,omitempty"`
	// Sharing is left out for a provider from before it; a write without it keeps what is stored.
	Sharing Sharing `json:"sharing,omitempty"`
	// Protocols left out means Anthropic Messages only; a write without it keeps what is stored.
	Protocols []ModelProtocol `json:"protocols,omitempty"`
	// Revision is the optimistic lock: a write must name the revision it read, 0 to create.
	Revision int64 `json:"revision"`
	// KeyRevision counts key changes; the server stores only this number, never the key (decision 0108).
	KeyRevision int64 `json:"key_revision"`
	// KeyCleared means the key was cleared everywhere at KeyRevision.
	KeyCleared bool   `json:"key_cleared,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

// ProviderStrictError is rift-server's answer to a provider with a field it does not know: a key, or one from a newer riftd.
const ProviderStrictError = "请求格式不对，供应商配置里不能带密钥字段"

// ProviderKeyPush is the body of PUT /v1/provider-key/{id} between two devices of one account.
type ProviderKeyPush struct {
	APIKey      string `json:"api_key"`
	KeyRevision int64  `json:"key_revision"`
	// BaseURL is the address the key was saved for; a device only ever sends the key there.
	BaseURL string `json:"base_url"`
}

// ProviderDeviceRoute is an explicit choice for one device; without one the mode is derived from the provider.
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
	Kind      ProviderKind `json:"kind"`
	Name      string       `json:"name"`
	BaseURL   string       `json:"base_url"`
	Models    []ModelInfo  `json:"models"`
	KeyHeader KeyHeader    `json:"key_header,omitempty"`
	// Sharing left out keeps the one the provider has; a new provider is private.
	Sharing Sharing `json:"sharing,omitempty"`
	// Protocols left out keeps what the provider has.
	Protocols []ModelProtocol `json:"protocols,omitempty"`
	APIKey    string          `json:"api_key,omitempty"`
	ClearKey  bool            `json:"clear_key,omitempty"`
	Revision  int64           `json:"revision"`
}

// ProbeProviderRequest is a provider to list models of or test on the local socket: form values not saved yet, or a saved provider's id for its key.
type ProbeProviderRequest struct {
	// ProviderID names a saved provider whose key on this device is used when APIKey is empty and the address is unchanged.
	ProviderID string       `json:"provider_id,omitempty"`
	Kind       ProviderKind `json:"kind"`
	BaseURL    string       `json:"base_url"`
	KeyHeader  KeyHeader    `json:"key_header,omitempty"`
	// APIKey typed into the form wins over the saved one; it stays in this request's memory.
	APIKey string `json:"api_key,omitempty"`
	// Protocol is the API a test asks; empty means Anthropic Messages.
	Protocol ModelProtocol `json:"protocol,omitempty"`
	// Model is only for a test.
	Model string `json:"model,omitempty"`
	// Proxy is the form's, for a provider not saved yet; without it the one saved for ProviderID is used.
	Proxy *ProxySetting `json:"proxy,omitempty"`
}

// ProviderModelsResponse is what a provider says it serves, in its own order; Name is its display name or empty.
type ProviderModelsResponse struct {
	Models []ModelInfo `json:"models"`
	// Truncated is set when the provider had more than riftd reads.
	Truncated bool `json:"truncated,omitempty"`
	// Unsupported is set when the provider has no model list, so models are typed in by hand.
	Unsupported bool `json:"unsupported,omitempty"`
}

// ProviderTestReason classifies a failed provider test.
type ProviderTestReason string

const (
	TestKeyRejected   ProviderTestReason = "key_rejected"
	TestModelNotFound ProviderTestReason = "model_not_found"
	TestNotFound      ProviderTestReason = "not_found"
	TestRateLimited   ProviderTestReason = "rate_limited"
	TestServerError   ProviderTestReason = "server_error"
	TestUnreachable   ProviderTestReason = "unreachable"
	TestTimeout       ProviderTestReason = "timeout"
	TestBadResponse   ProviderTestReason = "bad_response"
)

// ProviderTestResult is one short request to a provider; a failure is a normal result, not an HTTP error.
type ProviderTestResult struct {
	OK        bool               `json:"ok"`
	LatencyMS int64              `json:"latency_ms,omitempty"`
	Reason    ProviderTestReason `json:"reason,omitempty"`
	// Message is one Chinese sentence for the user; a second line may quote the provider, with the key masked and cut short.
	Message string `json:"message,omitempty"`
}
