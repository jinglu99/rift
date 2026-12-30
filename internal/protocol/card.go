package protocol

import "slices"

// AgentCard is what each agent has to say of itself before another can hand a conversation over to it (decision 0267).
// The zero value of every field is the careful answer: what is left out counts as cannot, does not keep to it, or is
// not known.
type AgentCard struct {
	Name string `json:"name,omitempty"`
	// Company gets what is said to the agent when it uses its own login.
	Company string `json:"company,omitempty"`
	// TalksOnly means that it neither touches files nor runs commands.
	TalksOnly bool `json:"talks_only,omitempty"`
	// Resumes means that it can go on with a conversation of its own, AcrossSources also with a model from elsewhere.
	Resumes       bool `json:"resumes,omitempty"`
	AcrossSources bool `json:"across_sources,omitempty"`
	// HandoverChars is how much it takes at once of what was said before; 0 means DefaultHandoverChars.
	HandoverChars int `json:"handover_chars,omitempty"`
	// OpensFiles means that it reads a file riftd names to it.
	OpensFiles bool `json:"opens_files,omitempty"`
	// RuleFiles are the files with a project's rules that it reads by itself.
	RuleFiles []string `json:"rule_files,omitempty"`
	// Asks is what it asks riftd about first in each permission mode. PermissionAll is left out: there nothing has to be.
	Asks map[PermissionMode][]AgentAct `json:"asks,omitempty"`
	// KeepsKeys means that it stays out of the files riftd keeps credentials in, whatever the mode (decision 0230).
	KeepsKeys bool `json:"keeps_keys,omitempty"`
	Rewinds   bool `json:"rewinds,omitempty"`
	Forks     bool `json:"forks,omitempty"`
	Efforts   bool `json:"efforts,omitempty"`
}

// DefaultHandoverChars is how much of a conversation goes along in full.
const DefaultHandoverChars = 8000

// AgentAct is something an agent may ask about before it does it.
type AgentAct string

const (
	ActCommand     AgentAct = "command"
	ActWrite       AgentAct = "write"
	ActWriteTemp   AgentAct = "write_temp" // in the system's folder for temporary files
	ActReadOutside AgentAct = "read_outside"
	ActWeb         AgentAct = "web"
	ActMCP         AgentAct = "mcp"
)

// AllActs is what an agent that asks about everything asks about.
var AllActs = []AgentAct{ActCommand, ActWrite, ActWriteTemp, ActReadOutside, ActWeb, ActMCP}

// TakesOver is whether conversations may be handed over to the agent at all.
func (c AgentCard) TakesOver() bool { return c.Name != "" && (c.TalksOnly || c.KeepsKeys) }

// AsksEnough is whether the agent can do the work of a task in this mode without having more leave than the user gave.
func (c AgentCard) AsksEnough(mode PermissionMode) bool {
	return c.TalksOnly || mode == PermissionAll || slices.Contains(c.Asks[mode], ActCommand) && slices.Contains(c.Asks[mode], ActWrite)
}

// AgentSwitch says which agent hands a conversation over to which.
type AgentSwitch struct {
	From AgentRecord `json:"from"`
	To   AgentRecord `json:"to"`
}

// AgentRecord is the conversation an agent keeps of its own part of a task.
type AgentRecord struct {
	Agent      AgentKind `json:"agent"`
	Name       string    `json:"name"`
	ProviderID string    `json:"provider_id,omitempty"`
	Model      string    `json:"model,omitempty"`
	Effort     Effort    `json:"effort,omitempty"`
	SessionID  string    `json:"session_id"`
	// Resumable means that the agent can go on with it; Knows is the last event it knows of.
	Resumable bool  `json:"resumable,omitempty"`
	Knows     int64 `json:"knows,omitempty"`
}
