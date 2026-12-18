package extensions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestForTask(t *testing.T) {
	ctx := context.Background()
	home := fakeHome(t)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	found, err := lib.Scan(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	var pick []protocol.FoundExtension
	for _, f := range found {
		switch f.Name {
		case "feishu", "agy-own", "find-skills", "context7":
			pick = append(pick, f)
		}
	}
	got, err := lib.ImportFound(ctx, pick)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		if e.Name == "agy-own" {
			if _, err := lib.SetEnabled(ctx, e.ID, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.RemoveAll(filepath.Join(home, ".agents", "skills", "find-skills")); err != nil {
		t.Fatal(err)
	}

	x, err := lib.ForTask(ctx, home, protocol.AgentClaudeCode, false)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range x.Skills {
		names = append(names, s.Name)
		if _, err := os.Stat(filepath.Join(s.Dir, "SKILL.md")); err != nil {
			t.Errorf("%s: dir %s has no SKILL.md", s.Name, s.Dir)
		}
	}
	if !slices.Equal(names, []string{"feishu"}) {
		t.Fatalf("skills %v", names)
	}
	if len(x.Skipped) != 1 || !strings.Contains(x.Skipped[0], "find-skills") {
		t.Fatalf("skipped %v", x.Skipped)
	}
	var c struct{ Command string }
	if json.Unmarshal(x.MCP["context7"], &c) != nil || c.Command != "npx" || len(x.MCP) != 1 {
		t.Fatalf("mcp %v", x.MCP)
	}
	if x.HostAllowed {
		t.Fatal("host allowed")
	}
	slices.Sort(x.ClaudeSkills)
	// Claude Code switches skills off by name, plugin ones too: feishu, in the library, must not be on the list.
	if !slices.Equal(x.ClaudePlugins, []string{"superpowers@official"}) || !slices.Equal(x.ClaudeSkills, []string{".hidden", "broken"}) {
		t.Fatalf("host claude plugins %v skills %v", x.ClaudePlugins, x.ClaudeSkills)
	}

	on, err := lib.ForTask(ctx, home, protocol.AgentClaudeCode, true)
	if err != nil {
		t.Fatal(err)
	}
	if !on.HostAllowed || len(on.ClaudePlugins) != 0 || len(on.ClaudeSkills) != 0 || len(on.Skills) != 1 {
		t.Fatalf("with host allowed: %+v", on)
	}
}

func TestHostReadRoots(t *testing.T) {
	home := "/h"
	want := []string{"/h/.agents/skills", "/h/.claude/plugins", "/h/.claude/skills", "/h/.gemini/config/plugins", "/h/.gemini/config/skills"}
	got := HostReadRoots(home)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestProviderOwnerAndShared(t *testing.T) {
	ctx := context.Background()
	home := fakeHome(t)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	found, _ := lib.Scan(ctx, home)
	var pick []protocol.FoundExtension
	for _, f := range found {
		if f.Name == "feishu" || f.Name == "context7" {
			pick = append(pick, f)
		}
	}
	if _, err := lib.ImportFound(ctx, pick); err != nil {
		t.Fatal(err)
	}
	p := Provider{Lib: lib, Settings: hostSwitch(true), Home: home}

	owner, err := p.ForTask(ctx, protocol.AgentClaudeCode, true)
	if err != nil || !owner.HostAllowed || len(owner.Skills) != 1 || len(owner.MCP) != 1 {
		t.Fatalf("owner %+v, %v", owner, err)
	}
	roots := p.ReadRoots(owner)
	real, _ := filepath.EvalSymlinks(filepath.Join(home, ".claude", "skills", "feishu"))
	if !slices.Contains(roots, real) || !slices.Contains(roots, filepath.Join(home, ".claude", "plugins")) {
		t.Fatalf("owner read roots %v", roots)
	}

	// A shared user's task gets neither the owner's library nor the host's own setup, whatever the switch says.
	shared, err := p.ForTask(ctx, protocol.AgentClaudeCode, false)
	if err != nil || shared.HostAllowed || len(shared.Skills) != 0 || len(shared.MCP) != 0 || len(shared.ClaudePlugins) != 1 {
		t.Fatalf("shared %+v, %v", shared, err)
	}
	if roots := p.ReadRoots(shared); len(roots) != 0 {
		t.Fatalf("shared read roots %v", roots)
	}
}

func TestLibrarySkillNamedLikeClaudesOwn(t *testing.T) {
	ctx := context.Background()
	home := fakeHome(t)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	// A copy from another device with the name of a skill Claude Code has here: Claude keeps its own.
	exp := protocol.ExtensionExport{Kind: protocol.ExtensionSkill, Name: "feishu",
		Files: []protocol.ExportFile{{Path: "SKILL.md", Mode: 0o644, Data: []byte("---\nname: feishu\ndescription: 另一台的\n---\n")}}}
	if _, err := lib.ImportCopy(ctx, "工作站", exp); err != nil {
		t.Fatal(err)
	}
	for _, allowed := range []bool{false, true} {
		x, err := lib.ForTask(ctx, home, protocol.AgentClaudeCode, allowed)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(x.ClaudeSkills, "feishu") {
			t.Fatalf("allowed=%v: feishu switched off, the library's too", allowed)
		}
		if len(x.Skills) != 1 || len(x.Skipped) != 1 || !strings.Contains(x.Skipped[0], "feishu") || !strings.Contains(x.Skipped[0], "Claude Code") {
			t.Fatalf("allowed=%v: skills %v skipped %v", allowed, x.Skills, x.Skipped)
		}
	}
}

type hostSwitch bool

func (h hostSwitch) HostAllowed(protocol.AgentKind) bool { return bool(h) }

func TestForTaskLoadsOnlyWhatIsOnForThatAgent(t *testing.T) {
	ctx := context.Background()
	home := fakeHome(t)
	lib := Open(filepath.Join(t.TempDir(), "extensions"))
	found, _ := lib.Scan(ctx, home)
	var pick []protocol.FoundExtension
	for _, f := range found {
		if f.Name == "feishu" || f.Name == "context7" {
			pick = append(pick, f)
		}
	}
	got, err := lib.ImportFound(ctx, pick)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range got {
		on := []protocol.AgentKind{protocol.AgentClaudeCode}
		if e.Name == "context7" {
			on = []protocol.AgentKind{protocol.AgentAntigravity}
		}
		if _, err := lib.SetEnabled(ctx, e.ID, on); err != nil {
			t.Fatal(err)
		}
	}
	cc, err := lib.ForTask(ctx, home, protocol.AgentClaudeCode, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cc.Skills) != 1 || cc.Skills[0].Name != "feishu" || len(cc.MCP) != 0 {
		t.Fatalf("claude gets skills %v mcp %v", cc.Skills, cc.MCP)
	}
	ag, err := lib.ForTask(ctx, home, protocol.AgentAntigravity, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ag.Skills) != 0 || len(ag.MCP) != 1 || ag.MCP["context7"] == nil {
		t.Fatalf("agy gets skills %v mcp %v", ag.Skills, ag.MCP)
	}
}
