package extensions

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/protocol"
)

// fakeHome lays out what Claude Code 2.1 and agy 1.5 install, as found on a real machine.
func fakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	skillDir(t, filepath.Join(home, ".claude", "skills"), "feishu", "飞书文档")
	writeFile(t, filepath.Join(home, ".claude", "skills", "broken", "SKILL.md"), "no frontmatter")
	skillDir(t, filepath.Join(home, ".claude", "skills"), ".hidden", "隐藏")
	writeFile(t, filepath.Join(home, ".claude", "settings.json"),
		`{"enabledPlugins":{"superpowers@official":true,"off@official":false},"env":{"X":"1"}}`)
	sp := filepath.Join(home, ".claude", "plugins", "cache", "official", "superpowers", "7.0.2")
	off := filepath.Join(home, ".claude", "plugins", "cache", "official", "off", "1.0.0")
	writeFile(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"),
		`{"version":2,"plugins":{"superpowers@official":[{"scope":"user","installPath":"`+sp+`"}],"off@official":[{"scope":"user","installPath":"`+off+`"}]}}`)
	skillDir(t, filepath.Join(sp, "skills"), "brainstorming", "先问清楚")
	writeFile(t, filepath.Join(sp, ".mcp.json"), `{"playwright":{"command":"npx","args":["@playwright/mcp"]}}`)
	skillDir(t, filepath.Join(off, "skills"), "disabled-skill", "插件没启用")
	writeFile(t, filepath.Join(home, ".claude.json"),
		`{"numStartups":3,"mcpServers":{"context7":{"command":"npx","env":{"K":"v"}},"remote":{"type":"http","url":"https://x/mcp","headers":{"Authorization":"Bearer t"}}}}`)

	skillDir(t, filepath.Join(home, ".gemini", "config", "skills"), "agy-own", "agy 自己的")
	skillDir(t, filepath.Join(home, ".gemini", "config", "plugins", "adeck", "skills"), "verifying", "先证明")
	skillDir(t, filepath.Join(home, ".gemini", "config", "plugins", "swarm", "skills"), "swarm-skill", "被关掉的插件")
	writeFile(t, filepath.Join(home, ".gemini", "config", "config.json"), `{"plugins":{"swarm":{"enabled":false}}}`)
	writeFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), "")

	skillDir(t, filepath.Join(home, ".agents", "skills"), "find-skills", "找技能")
	return home
}

type key struct {
	agent  protocol.AgentKind
	kind   protocol.ExtensionKind
	name   string
	plugin string
}

func TestScanFindsWhatAgentsInstalled(t *testing.T) {
	home := fakeHome(t)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	found, err := lib.Scan(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	var got []key
	status := map[string]protocol.ExtensionStatus{}
	for _, f := range found {
		got = append(got, key{f.Agent, f.Kind, f.Name, f.Plugin})
		status[f.Name] = f.Status
	}
	want := []key{
		{protocol.AgentClaudeCode, protocol.ExtensionSkill, "broken", ""},
		{protocol.AgentClaudeCode, protocol.ExtensionSkill, "feishu", ""},
		{protocol.AgentClaudeCode, protocol.ExtensionSkill, "brainstorming", "superpowers"},
		{protocol.AgentClaudeCode, protocol.ExtensionMCP, "context7", ""},
		{protocol.AgentClaudeCode, protocol.ExtensionMCP, "remote", ""},
		{protocol.AgentClaudeCode, protocol.ExtensionMCP, "playwright", "superpowers"},
		{protocol.AgentAntigravity, protocol.ExtensionSkill, "agy-own", ""},
		{protocol.AgentAntigravity, protocol.ExtensionSkill, "verifying", "adeck"},
		{"", protocol.ExtensionSkill, "find-skills", ""},
	}
	slices.SortFunc(got, cmpKey)
	slices.SortFunc(want, cmpKey)
	if !slices.Equal(got, want) {
		t.Fatalf("found\n%v\nwant\n%v", got, want)
	}
	if status["broken"] != protocol.ExtensionInvalid || status["feishu"] != protocol.ExtensionOK {
		t.Fatalf("status %v", status)
	}
	for _, f := range found {
		if f.Name == "remote" && (f.MCP == nil || f.MCP.Type != "http" || !slices.Equal(f.MCP.HeaderKeys, []string{"Authorization"})) {
			t.Fatalf("remote summary %+v", f.MCP)
		}
	}
}

func cmpKey(a, b key) int {
	for _, c := range [][2]string{{string(a.agent), string(b.agent)}, {string(a.kind), string(b.kind)}, {a.name, b.name}} {
		if c[0] != c[1] {
			if c[0] < c[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func TestScanEmptyHome(t *testing.T) {
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	found, err := lib.Scan(context.Background(), t.TempDir())
	if err != nil || len(found) != 0 {
		t.Fatalf("found %v, %v", found, err)
	}
}

func TestScanMarksImportedAndIDsStay(t *testing.T) {
	ctx := context.Background()
	home := fakeHome(t)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	first, err := lib.Scan(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	var pick []protocol.FoundExtension
	for _, f := range first {
		if f.Name == "feishu" || f.Name == "context7" {
			pick = append(pick, f)
		}
	}
	if _, err := lib.ImportFound(ctx, pick); err != nil {
		t.Fatal(err)
	}
	second, err := lib.Scan(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range second {
		if f.ID != first[i].ID {
			t.Fatalf("id changed between scans: %s → %s", first[i].ID, f.ID)
		}
		if want := f.Name == "feishu" || f.Name == "context7"; f.Imported != want {
			t.Errorf("%s imported = %v", f.Name, f.Imported)
		}
	}
	if err := os.RemoveAll(filepath.Join(home, ".claude")); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Scan(ctx, home); err != nil {
		t.Fatalf("scan after the agent was removed: %v", err)
	}
}
