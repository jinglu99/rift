package protocol

// ModelRef names one model under one quota: ProviderID empty is the agent's own login on whichever device runs it.
type ModelRef struct {
	ProviderID string `json:"provider_id"`
	Model      string `json:"model"`
}

// AgentPrefs is one agent's account-wide model settings, synced through rift-server; nothing secret (decision 0123).
type AgentPrefs struct {
	Agent             AgentKind `json:"agent"`
	DefaultProviderID string    `json:"default_provider_id"`
	// DefaultModel is empty for the agent's own default.
	DefaultModel  string `json:"default_model"`
	DefaultEffort Effort `json:"default_effort"`
	// HiddenModels are left out of the composer's model menu.
	HiddenModels []ModelRef `json:"hidden_models"`
	// Revision is the optimistic lock: a write must name the revision it read, 0 the first time.
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// AgentPrefsResponse is rift-server's GET /v1/agent-prefs: only agents that were ever saved.
type AgentPrefsResponse struct {
	Prefs []AgentPrefs `json:"prefs"`
}

// SaveAgentPrefsRequest is PUT /v1/agent-prefs/{agent}, with the revision read.
type SaveAgentPrefsRequest struct {
	DefaultProviderID string     `json:"default_provider_id"`
	DefaultModel      string     `json:"default_model"`
	DefaultEffort     Effort     `json:"default_effort"`
	HiddenModels      []ModelRef `json:"hidden_models"`
	Revision          int64      `json:"revision"`
}

// LocalSettings is GET /v1/local-settings: what this device keeps from being used without an account, for the user to
// add to the one logged in now (decision 0187).
type LocalSettings struct {
	// Providers are names only.
	Providers []string    `json:"providers"`
	Agents    []AgentKind `json:"agents"`
}
