package claude

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func flagValue(args []string, name string) string {
	i := slices.Index(args, name)
	if i < 0 || i+1 >= len(args) {
		return ""
	}
	return args[i+1]
}

func mcpConfigs(args []string) []string {
	i := slices.Index(args, "--mcp-config")
	if i < 0 {
		return nil
	}
	var out []string
	for _, a := range args[i+1:] {
		if strings.HasPrefix(a, "--") {
			break
		}
		out = append(out, a)
	}
	return out
}

func settingsOf(t *testing.T, args []string) map[string]any {
	t.Helper()
	var s map[string]any
	if err := json.Unmarshal([]byte(flagValue(args, "--settings")), &s); err != nil {
		t.Fatalf("settings %q: %v", flagValue(args, "--settings"), err)
	}
	return s
}

func skillFolder(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+name+"\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestNoExtensionsLeavesClaudeAlone(t *testing.T) {
	p, err := prepare(agent.SessionSpec{Workdir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer p.cleanup()
	args := buildArgs(agent.SessionSpec{SessionID: "a"}, p)
	s := settingsOf(t, args)
	if _, ok := s["enabledPlugins"]; ok || slices.Contains(args, "--plugin-dir") || slices.Contains(args, "--strict-mcp-config") || slices.Contains(args, "--mcp-config") {
		t.Fatalf("args changed without extensions: %v", args)
	}
}

func TestExtensionsHideHostAndAddRift(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, ".mcp.json"), []byte(`{"mcpServers":{"proj":{"command":"p"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	feishu := skillFolder(t, "feishu")
	spec := agent.SessionSpec{SessionID: "a", Workdir: work, ToolsConfig: "/d/agent-tools/t.json", Extensions: &agent.Extensions{
		Skills:        []agent.SkillDir{{Name: "feishu", Dir: feishu}},
		MCP:           map[string]json.RawMessage{"context7": json.RawMessage(`{"command":"npx","env":{"K":"secret"}}`)},
		ClaudePlugins: []string{"superpowers@official"},
		ClaudeSkills:  []string{"meego", ".hidden"},
	}}
	p, err := prepare(spec)
	if err != nil {
		t.Fatal(err)
	}
	args := buildArgs(spec, p)

	s := settingsOf(t, args)
	if s["useAutoModeDuringPlan"] != false {
		t.Errorf("lost useAutoModeDuringPlan: %v", s)
	}
	if ep, _ := s["enabledPlugins"].(map[string]any); len(ep) != 1 || ep["superpowers@official"] != false {
		t.Errorf("enabledPlugins %v", s["enabledPlugins"])
	}
	if so, _ := s["skillOverrides"].(map[string]any); len(so) != 2 || so["meego"] != "off" || so[".hidden"] != "off" {
		t.Errorf("skillOverrides %v", s["skillOverrides"])
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Error("host MCP servers not shut out")
	}
	if strings.Contains(strings.Join(args, " "), "secret") {
		t.Error("an MCP env value is on the command line")
	}

	dir := flagValue(args, "--plugin-dir")
	b, err := os.ReadFile(filepath.Join(dir, "skills", "feishu", "SKILL.md"))
	if err != nil || !strings.Contains(string(b), "name: feishu") {
		t.Fatalf("plugin skill: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude-plugin", "plugin.json")); err != nil {
		t.Fatalf("plugin manifest: %v", err)
	}

	cfgs := mcpConfigs(args)
	if len(cfgs) != 3 || cfgs[0] != "/d/agent-tools/t.json" || cfgs[2] != filepath.Join(work, ".mcp.json") {
		t.Fatalf("mcp configs %v", cfgs)
	}
	st, err := os.Stat(cfgs[1])
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("rift mcp file %v %v", st, err)
	}
	raw, _ := os.ReadFile(cfgs[1])
	var m struct {
		MCPServers map[string]struct{ Command string } `json:"mcpServers"`
	}
	if json.Unmarshal(raw, &m) != nil || m.MCPServers["context7"].Command != "npx" {
		t.Fatalf("rift mcp file %s", raw)
	}

	p.cleanup()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("generated files left after cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(feishu, "SKILL.md")); err != nil {
		t.Fatalf("cleanup touched the library: %v", err)
	}
}

func TestHostAllowedKeepsHostSetup(t *testing.T) {
	spec := agent.SessionSpec{SessionID: "a", Workdir: t.TempDir(), Extensions: &agent.Extensions{HostAllowed: true,
		Skills: []agent.SkillDir{{Name: "feishu", Dir: skillFolder(t, "feishu")}}}}
	p, err := prepare(spec)
	if err != nil {
		t.Fatal(err)
	}
	defer p.cleanup()
	args := buildArgs(spec, p)
	s := settingsOf(t, args)
	if _, ok := s["enabledPlugins"]; ok || slices.Contains(args, "--strict-mcp-config") {
		t.Fatalf("host setup switched off while allowed: %v", args)
	}
	if !slices.Contains(args, "--plugin-dir") {
		t.Fatal("rift skills not added")
	}
}

func TestExtensionsNeverSetBaseURLForOAuth(t *testing.T) {
	spec := agent.SessionSpec{SessionID: "a", Workdir: t.TempDir(), Extensions: &agent.Extensions{ClaudePlugins: []string{"x@y"}}}
	p, err := prepare(spec)
	if err != nil {
		t.Fatal(err)
	}
	defer p.cleanup()
	if strings.Contains(strings.Join(buildArgs(spec, p), " "), "ANTHROPIC_BASE_URL") {
		t.Fatal("ANTHROPIC_BASE_URL on an OAuth run")
	}
}

func TestCommandsProbeUsesTheSameExtensions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	feishu := skillFolder(t, "feishu")
	a := &Adapter{Bin: fakeBin, Extensions: func(context.Context) *agent.Extensions {
		return &agent.Extensions{Skills: []agent.SkillDir{{Name: "feishu", Dir: feishu}}, ClaudePlugins: []string{"superpowers@official"}}
	}}
	if _, err := a.Commands(context.Background(), home); err != nil {
		t.Fatal(err)
	}
	argv, err := os.ReadFile(filepath.Join(home, ".fakeclaude", "argv.log"))
	if err != nil {
		t.Fatal(err)
	}
	line := string(argv)
	for _, want := range []string{"--plugin-dir", "--strict-mcp-config", `"superpowers@official":false`} {
		if !strings.Contains(line, want) {
			t.Errorf("probe argv lacks %s: %s", want, line)
		}
	}
}

func TestOldClaudeThatIgnoresSkillOverridesIsNoted(t *testing.T) {
	for _, c := range []struct {
		name   string
		ignore bool
		want   int
	}{{"honoured", false, 0}, {"ignored", true, 1}} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, ".claude", "skills", "meego"), 0o700); err != nil {
				t.Fatal(err)
			}
			if c.ignore {
				t.Setenv("FAKECLAUDE_IGNORE_SKILL_OVERRIDES", "1")
			}
			s := start(t, home, agent.SessionSpec{Workdir: t.TempDir(), Extensions: &agent.Extensions{ClaudeSkills: []string{"meego"}}})
			send(t, s, "hi")
			evs := until(t, s, protocol.EventTurnDone)
			send(t, s, "again")
			evs = append(evs, until(t, s, protocol.EventTurnDone)...)
			n := 0
			for _, ev := range evs {
				if ev.Type == protocol.EventNotice && strings.Contains(ev.Text, "版本太旧") {
					n++
				}
			}
			if n != c.want {
				t.Fatalf("notices %d, want %d: %+v", n, c.want, evs)
			}
		})
	}
}
