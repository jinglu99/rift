package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SettingsProxies are the proxies the user's settings.json gives Claude Code, which it prefers to those in its environment.
func SettingsProxies(home string) []string {
	b, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		return nil
	}
	var s struct {
		Env map[string]any `json:"env"`
	}
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	var out []string
	for k, v := range s.Env {
		if text, ok := v.(string); ok && text != "" && slices.Contains([]string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY"}, strings.ToUpper(k)) {
			out = append(out, k+"="+text)
		}
	}
	return out
}
