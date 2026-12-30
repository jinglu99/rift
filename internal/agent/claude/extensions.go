package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// prepared holds the files generated for one Claude process from its Extensions; cleanup removes them.
type prepared struct {
	pluginDir string
	mcpFile   string
	// settingsFile holds the settings when they name the proxy entry or repeat values of the environment: its token and
	// those must stay off the command line.
	settingsFile string
	kept         kept
	cleanup      func()

	// route and env are set for a process: what is done about the project's settings, and its environment.
	route route
	env   []string
}

func (p prepared) settings(spec agent.SessionSpec) string {
	if p.settingsFile != "" {
		return p.settingsFile
	}
	return settingsWith(spec, p.kept)
}

// LoginSettings are the arguments that have Claude Code sign in with vars, whatever proxies the user's settings.json
// names; cleanup removes the file they point at.
func LoginSettings(vars []string) (args []string, cleanup func(), err error) {
	p, err := prepare(agent.SessionSpec{Proxy: vars})
	if err != nil || p.settingsFile == "" {
		return nil, p.cleanup, err
	}
	return []string{"--settings", p.settingsFile}, p.cleanup, nil
}

// prepare is the files for one process with spec, which it gives a way out through the user's proxy when Claude Code
// uses its own login; path is the program and base the environment to make its own from.
func (a *Adapter) prepare(spec *agent.SessionSpec, path string, base []string) (prepared, error) {
	release := func() {}
	if a.Proxy != nil && !spec.CustomProvider {
		spec.Proxy, release = a.Proxy(base)
	}
	env, err := BuildEnv(base, *spec)
	if err != nil {
		release()
		return prepared{}, err
	}
	r, names := a.routeOf(*spec, path, env)
	p, err := prepareWith(*spec, r.kept)
	if err != nil {
		release()
		return p, err
	}
	p.route, p.env = r, append(env, names)
	files := p.cleanup
	p.cleanup = func() { files(); release() }
	return p, nil
}

// hidesHost is true when Claude must not load what it installed on this device itself.
func hidesHost(spec agent.SessionSpec) bool {
	return spec.Extensions != nil && !spec.Extensions.HostAllowed
}

// prepare writes Rift's skills as a plugin folder of links and its MCP servers as a 0600 file: a file, not argv,
// because other local users can read process arguments and a server's env may hold a key.
func prepare(spec agent.SessionSpec) (prepared, error) { return prepareWith(spec, kept{}) }

func prepareWith(spec agent.SessionSpec, k kept) (prepared, error) {
	p := prepared{cleanup: func() {}, kept: k}
	x := spec.Extensions
	if x == nil {
		x = &agent.Extensions{}
	}
	if len(x.Skills) == 0 && len(x.MCP) == 0 && len(spec.Proxy) == 0 && !k.private() {
		return p, nil
	}
	dir, err := os.MkdirTemp("", "rift-claude-")
	if err != nil {
		return p, fmt.Errorf("create extensions dir: %w", err)
	}
	p.cleanup = func() { _ = os.RemoveAll(dir) }
	fail := func(err error) (prepared, error) {
		p.cleanup()
		return prepared{cleanup: func() {}}, err
	}
	if len(spec.Proxy) > 0 || k.private() {
		p.settingsFile = filepath.Join(dir, "settings.json")
		if err := os.WriteFile(p.settingsFile, []byte(settingsWith(spec, k)), 0o600); err != nil {
			return fail(fmt.Errorf("write claude settings: %w", err))
		}
	}
	if len(x.Skills) > 0 {
		plugin := filepath.Join(dir, "plugin")
		if err := os.MkdirAll(filepath.Join(plugin, ".claude-plugin"), 0o700); err != nil {
			return fail(fmt.Errorf("create plugin dir: %w", err))
		}
		manifest := `{"name":"rift","version":"1.0.0","description":"Rift 为这台设备配置的技能"}`
		if err := os.WriteFile(filepath.Join(plugin, ".claude-plugin", "plugin.json"), []byte(manifest), 0o600); err != nil {
			return fail(fmt.Errorf("write plugin manifest: %w", err))
		}
		if err := os.MkdirAll(filepath.Join(plugin, "skills"), 0o700); err != nil {
			return fail(fmt.Errorf("create plugin skills: %w", err))
		}
		for _, s := range x.Skills {
			if err := os.Symlink(s.Dir, filepath.Join(plugin, "skills", s.Name)); err != nil {
				return fail(fmt.Errorf("link skill %s: %w", s.Name, err))
			}
		}
		p.pluginDir = plugin
	}
	if len(x.MCP) > 0 {
		b, err := json.Marshal(map[string]any{"mcpServers": x.MCP})
		if err != nil {
			return fail(err)
		}
		p.mcpFile = filepath.Join(dir, "mcp.json")
		if err := os.WriteFile(p.mcpFile, b, 0o600); err != nil {
			return fail(fmt.Errorf("write mcp config: %w", err))
		}
	}
	return p, nil
}

// hostOverrides switches off, by name, the plugins and user skills Claude installed here.
func hostOverrides(s map[string]any, spec agent.SessionSpec) {
	if !hidesHost(spec) {
		return
	}
	if len(spec.Extensions.ClaudePlugins) > 0 {
		off := map[string]bool{}
		for _, k := range spec.Extensions.ClaudePlugins {
			off[k] = false
		}
		s["enabledPlugins"] = off
	}
	if len(spec.Extensions.ClaudeSkills) > 0 {
		off := map[string]string{}
		for _, n := range spec.Extensions.ClaudeSkills {
			off[n] = "off"
		}
		s["skillOverrides"] = off
	}
}

// extensionMCP lists the configs Rift adds to --mcp-config; with host servers shut out by --strict-mcp-config,
// the project's own .mcp.json is passed explicitly so it still loads.
func extensionMCP(spec agent.SessionSpec, p prepared) []string {
	var out []string
	if p.mcpFile != "" {
		out = append(out, p.mcpFile)
	}
	if hidesHost(spec) && spec.Workdir != "" {
		proj := filepath.Join(spec.Workdir, ".mcp.json")
		if st, err := os.Stat(proj); err == nil && st.Mode().IsRegular() {
			out = append(out, proj)
		}
	}
	return out
}

// hiddenSkills are the user skills hostOverrides switches off, less those the project itself has under the same name.
func hiddenSkills(spec agent.SessionSpec) map[string]bool {
	if !hidesHost(spec) || len(spec.Extensions.ClaudeSkills) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, n := range spec.Extensions.ClaudeSkills {
		if _, err := os.Stat(filepath.Join(spec.Workdir, ".claude", "skills", n)); err != nil {
			out[n] = true
		}
	}
	return out
}

// staleOverrides notices, once, an init that still lists a switched-off skill: a Claude Code too old for skillOverrides.
func (s *session) staleOverrides(line []byte) (protocol.Event, bool) {
	if len(s.hostSkills) == 0 || s.staleWarned || !bytes.Contains(line, []byte(`"init"`)) {
		return protocol.Event{}, false
	}
	var m struct {
		Type    string   `json:"type"`
		Subtype string   `json:"subtype"`
		Skills  []string `json:"skills"`
	}
	if json.Unmarshal(line, &m) != nil || m.Type != "system" || m.Subtype != "init" {
		return protocol.Event{}, false
	}
	for _, n := range m.Skills {
		if s.hostSkills[n] {
			s.staleWarned = true
			return protocol.Event{Type: protocol.EventNotice,
				Text: "这台设备的 Claude Code 版本太旧，宿主机上 Claude Code 自己装的技能仍会加载，请升级 Claude Code"}, true
		}
	}
	return protocol.Event{}, false
}
