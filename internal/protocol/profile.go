package protocol

// Effort is how hard the agent thinks; empty leaves it to the agent (decision 0090).
type Effort string

const (
	EffortLow    Effort = "low"
	EffortMedium Effort = "medium"
	EffortHigh   Effort = "high"
	EffortXHigh  Effort = "xhigh"
	EffortMax    Effort = "max"
)

// Valid accepts the levels Claude Code knows and empty; Claude Code silently takes anything, so callers must check.
func (e Effort) Valid() bool {
	switch e {
	case "", EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax:
		return true
	}
	return false
}

// AgentProfile is one saved agent + quota + model + default effort combination, synced per account (decision 0090).
type AgentProfile struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Agent AgentKind `json:"agent"`
	// ProviderID is empty for the agent's own login, else a model provider of the account.
	ProviderID string `json:"provider_id"`
	// Model is empty for the agent's default.
	Model  string `json:"model"`
	Effort Effort `json:"effort"`
	// Revision is the optimistic lock: an update or delete must name the revision it read.
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// AgentProfilesResponse is rift-server's GET /v1/agent-profiles.
type AgentProfilesResponse struct {
	Profiles []AgentProfile `json:"profiles"`
}

// SaveAgentProfileRequest creates (POST /v1/agent-profiles) or updates (PUT /v1/agent-profiles/{id}, with the revision read) a profile.
type SaveAgentProfileRequest struct {
	Name       string    `json:"name"`
	Agent      AgentKind `json:"agent"`
	ProviderID string    `json:"provider_id"`
	Model      string    `json:"model"`
	Effort     Effort    `json:"effort"`
	Revision   int64     `json:"revision"`
}
