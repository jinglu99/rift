package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/protocol"
)

// Scan lists the skills and MCP servers the agents installed globally under home, marking those already in the library.
func (l *Library) Scan(ctx context.Context, home string) ([]protocol.FoundExtension, error) {
	var found []protocol.FoundExtension
	found = append(found, scanClaude(home)...)
	found = append(found, scanAgy(home)...)
	found = append(found, skillsIn("", filepath.Join(home, ".agents", "skills"), "")...)
	l.mu.Lock()
	ix, err := l.load()
	l.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for i := range found {
		found[i].Imported = imported(ix, found[i])
	}
	return found, nil
}

func imported(ix index, f protocol.FoundExtension) bool {
	for _, e := range ix.Items {
		if e.Kind != f.Kind || e.Source == nil || e.Source.Path != f.Path {
			continue
		}
		if f.Kind == protocol.ExtensionSkill || e.Source.Server == f.Name {
			return true
		}
	}
	return false
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

// ClaudePlugins are the plugins enabled in Claude Code's user settings, by their settings key, with their folders.
func ClaudePlugins(home string) map[string]string {
	var settings struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	var installed struct {
		Plugins map[string][]struct {
			InstallPath string `json:"installPath"`
		} `json:"plugins"`
	}
	readJSON(filepath.Join(home, ".claude", "settings.json"), &settings)
	readJSON(filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), &installed)
	out := map[string]string{}
	for key, on := range settings.EnabledPlugins {
		if !on {
			continue
		}
		dir := ""
		if inst := installed.Plugins[key]; len(inst) > 0 {
			dir = inst[0].InstallPath
		}
		out[key] = dir
	}
	return out
}

func scanClaude(home string) []protocol.FoundExtension {
	agent := protocol.AgentClaudeCode
	out := skillsIn(agent, filepath.Join(home, ".claude", "skills"), "")
	plugins := ClaudePlugins(home)
	keys := make([]string, 0, len(plugins))
	for k := range plugins {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var pluginMCP []protocol.FoundExtension
	for _, key := range keys {
		dir := plugins[key]
		if dir == "" {
			continue
		}
		name, _, _ := strings.Cut(key, "@")
		out = append(out, skillsIn(agent, filepath.Join(dir, "skills"), name)...)
		pluginMCP = append(pluginMCP, serversIn(agent, filepath.Join(dir, ".mcp.json"), name)...)
	}
	out = append(out, serversIn(agent, filepath.Join(home, ".claude.json"), "")...)
	return append(out, pluginMCP...)
}

func scanAgy(home string) []protocol.FoundExtension {
	agent := protocol.AgentAntigravity
	cfg := filepath.Join(home, ".gemini", "config")
	out := skillsIn(agent, filepath.Join(cfg, "skills"), "")
	var conf struct {
		Plugins map[string]struct {
			Enabled *bool `json:"enabled"`
		} `json:"plugins"`
	}
	readJSON(filepath.Join(cfg, "config.json"), &conf)
	for _, name := range dirs(filepath.Join(cfg, "plugins")) {
		// agy lists a plugin as enabled unless its config turns it off.
		if p, ok := conf.Plugins[name]; ok && p.Enabled != nil && !*p.Enabled {
			continue
		}
		out = append(out, skillsIn(agent, filepath.Join(cfg, "plugins", name, "skills"), name)...)
	}
	return append(out, serversIn(agent, filepath.Join(cfg, "mcp_config.json"), "")...)
}

// dirs lists the visible folders in dir, following links, sorted.
func dirs(dir string) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && st.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func idOf(agent protocol.AgentKind, kind protocol.ExtensionKind, path string) string {
	a := string(agent)
	if a == "" {
		a = "shared"
	}
	return a + ":" + string(kind) + ":" + path
}

// skillsIn lists the skills in dir; the agents address a skill by its folder name.
func skillsIn(agent protocol.AgentKind, dir, plugin string) []protocol.FoundExtension {
	var out []protocol.FoundExtension
	for _, name := range dirs(dir) {
		p := filepath.Join(dir, name)
		f := protocol.FoundExtension{ID: idOf(agent, protocol.ExtensionSkill, p), Agent: agent, Kind: protocol.ExtensionSkill,
			Name: name, Path: p, Plugin: plugin, Status: protocol.ExtensionOK}
		if meta, err := readSkill(p); err != nil {
			f.Status, f.StatusText = protocol.ExtensionInvalid, "无法读取："+err.Error()
		} else {
			f.Description = meta.Description
		}
		out = append(out, f)
	}
	return out
}

func serversIn(agent protocol.AgentKind, path, plugin string) []protocol.FoundExtension {
	servers, err := readServers(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []protocol.FoundExtension{{ID: idOf(agent, protocol.ExtensionMCP, path), Agent: agent, Kind: protocol.ExtensionMCP,
			Name: filepath.Base(path), Path: path, Plugin: plugin, Status: protocol.ExtensionInvalid, StatusText: "无法读取：" + err.Error()}}
	}
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	slices.Sort(names)
	var out []protocol.FoundExtension
	for _, n := range names {
		f := protocol.FoundExtension{ID: idOf(agent, protocol.ExtensionMCP, path) + "#" + n, Agent: agent, Kind: protocol.ExtensionMCP,
			Name: n, Path: path, Plugin: plugin, Status: protocol.ExtensionOK}
		if s, err := summarize(servers[n]); err != nil {
			f.Status, f.StatusText = protocol.ExtensionInvalid, err.Error()
		} else {
			f.MCP = s
		}
		out = append(out, f)
	}
	return out
}
