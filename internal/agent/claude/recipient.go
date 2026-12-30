package claude

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// officialHost is where Claude Code's own login belongs.
const officialHost = "api.anthropic.com"

// settingsSource is one of the settings Claude Code says it runs with; only addresses and switches are looked at.
type settingsSource struct {
	Source   string `json:"source"`
	Settings struct {
		Env map[string]json.RawMessage `json:"env"`
	} `json:"settings"`
}

// clouds are the providers Claude Code names in its account, with the variable that gives each another address.
var clouds = map[string]struct{ name, address string }{
	"bedrock":              {"Amazon Bedrock", "ANTHROPIC_BEDROCK_BASE_URL"},
	"mantle":               {"Amazon Bedrock", "ANTHROPIC_BEDROCK_MANTLE_BASE_URL"},
	"vertex":               {"Google Cloud", "ANTHROPIC_VERTEX_BASE_URL"},
	"foundry":              {"Microsoft Foundry", "ANTHROPIC_FOUNDRY_BASE_URL"},
	"anthropicAws":         {"Amazon AWS", "ANTHROPIC_AWS_BASE_URL"},
	"anthropicGoogleCloud": {"Google Cloud", "ANTHROPIC_GOOGLE_CLOUD_BASE_URL"},
	"gateway":              {"", "ANTHROPIC_BASE_URL"},
}

// picksCloud is true for a startup script that may have Claude Code talk to someone else; what it does to
// ANTHROPIC_BASE_URL never reaches a login (decision 0071).
func picksCloud(script string) bool {
	for n := range cloudNames {
		if strings.Contains(script, n) {
			return true
		}
	}
	return strings.Contains(script, "ANTHROPIC_UNIX_SOCKET")
}

// recipientOf is who gets what the user's Claude Code is told, nil for its maker: by the organization's settings, then
// Rift's, the user's and env. A project's do not count, as they are held off.
func recipientOf(provider string, sources []settingsSource, env []string) *protocol.Recipient {
	get := func(name string) string {
		for _, from := range []string{"policySettings", "flagSettings", "userSettings"} {
			i := slices.IndexFunc(sources, func(s settingsSource) bool { return s.Source == from })
			if i < 0 {
				continue
			}
			raw, ok := sources[i].Settings.Env[name]
			if !ok {
				continue
			}
			var v any
			if json.Unmarshal(raw, &v) != nil || v == nil {
				return ""
			}
			return fmt.Sprint(v)
		}
		return lookup(env, name)
	}
	// An older Claude Code does not name its provider.
	if provider == "" {
		if onCloud(get) {
			return &protocol.Recipient{}
		}
		provider = "firstParty"
	}
	if provider == "firstParty" {
		addr := get("ANTHROPIC_BASE_URL")
		switch host := hostOf(addr); {
		case get("ANTHROPIC_UNIX_SOCKET") != "":
			return &protocol.Recipient{}
		case addr == "" || host == officialHost:
			return nil
		default:
			return &protocol.Recipient{To: host}
		}
	}
	c := clouds[provider]
	if addr := get(c.address); c.address != "" && addr != "" {
		return &protocol.Recipient{To: hostOf(addr)}
	}
	return &protocol.Recipient{To: c.name}
}
