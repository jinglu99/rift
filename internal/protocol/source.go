package protocol

import (
	"net/url"
	"slices"
	"strings"
)

// ModelSource is who gets what is said to a model: login:<agent> for the agent's own login, provider:<id> for a model
// provider (decision 0268). It goes by ID, as names may change.
type ModelSource string

const (
	loginSource    = "login:"
	providerSource = "provider:"
)

// SourceOf is where the models of an agent are when it uses a provider, or its own login without one.
func SourceOf(agent AgentKind, providerID string) ModelSource {
	if providerID != "" {
		return ModelSource(providerSource + providerID)
	}
	return ModelSource(loginSource + string(agent))
}

// Provider is the ID of the provider; empty for a login.
func (s ModelSource) Provider() string {
	id, _ := strings.CutPrefix(string(s), providerSource)
	if id == string(s) {
		return ""
	}
	return id
}

// Login is the agent whose login it is; empty for a provider.
func (s ModelSource) Login() AgentKind {
	kind, ok := strings.CutPrefix(string(s), loginSource)
	if !ok {
		return ""
	}
	return AgentKind(kind)
}

// UnknownHost is where a login goes when its device cannot tell: no limit allows that.
const UnknownHost = "?"

// LoginHost is who gets what is said to an agent's own login on the device that says info of it: a host or a cloud's
// name, empty for the agent's maker, UnknownHost when that is not known.
func LoginHost(info AgentInfo) string {
	switch {
	case info.SendsTo != nil && info.SendsTo.To != "":
		return info.SendsTo.To
	case info.SendsTo != nil, info.Kind == AgentClaudeCode && !info.LoggedIn:
		return UnknownHost
	}
	return ""
}

// AllowedSource is a source a boss may use. Host is the server a provider had when the user allowed it; with another one
// it is somebody else, and has to be allowed anew. Empty means it was not known. For a login it is what LoginHost says:
// one source is there once for each that may get it, as it differs between devices.
type AllowedSource struct {
	Source ModelSource `json:"source"`
	Host   string      `json:"host,omitempty"`
}

// ModelLimit is which models the work of a boss may use: any while it is not on.
type ModelLimit struct {
	On      bool            `json:"on"`
	Sources []AllowedSource `json:"sources"`
}

// Allows is whether a source may be used while its server is host; an empty host of a provider is not compared.
func (l ModelLimit) Allows(s ModelSource, host string) bool {
	if !l.On {
		return true
	}
	for _, a := range l.Sources {
		if a.Source == s && host != UnknownHost && (host == a.Host || s.Login() == "" && (host == "" || a.Host == "")) {
			return true
		}
	}
	return false
}

// Names is whether a source may be used at all, wherever it goes: for a login that is up to the device.
func (l ModelLimit) Names(s ModelSource) bool {
	return !l.On || slices.ContainsFunc(l.Sources, func(a AllowedSource) bool { return a.Source == s })
}

// Within is whether whatever l allows, other allows as well.
func (l ModelLimit) Within(other ModelLimit) bool {
	if !other.On {
		return true
	}
	if !l.On {
		return false
	}
	for _, a := range l.Sources {
		if !other.Allows(a.Source, a.Host) {
			return false
		}
	}
	return true
}

// ModelChoice is a model with the agent that uses it. Without an agent it is no choice.
type ModelChoice struct {
	Agent      AgentKind `json:"agent,omitempty"`
	ProviderID string    `json:"provider_id,omitempty"`
	Model      string    `json:"model,omitempty"`
	Effort     Effort    `json:"effort,omitempty"`
}

// ModelLimitRule and WorkerModelRule are what the user's devices tell each other of those; the one with the higher N
// counts.
type ModelLimitRule struct {
	N     int64      `json:"n"`
	Limit ModelLimit `json:"limit"`
}

type WorkerModelRule struct {
	N      int64       `json:"n"`
	Choice ModelChoice `json:"choice"`
}

// HostOf is the server of a provider's address; empty when that cannot be read.
func HostOf(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}
