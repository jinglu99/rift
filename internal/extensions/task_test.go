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
			if _, err := lib.SetEnabled(ctx, e.ID, false); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.RemoveAll(filepath.Join(home, ".agents", "skills", "find-skills")); err != nil {
		t.Fatal(err)
	}

	x, err := lib.ForTask(ctx, home, false)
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
	if !slices.Equal(x.ClaudePlugins, []string{"superpowers@official"}) || !slices.Equal(x.ClaudeSkills, []string{".hidden", "broken", "feishu"}) {
		t.Fatalf("host claude plugins %v skills %v", x.ClaudePlugins, x.ClaudeSkills)
	}

	on, err := lib.ForTask(ctx, home, true)
	if err != nil {
		t.Fatal(err)
	}
	if !on.HostAllowed || len(on.ClaudePlugins) != 0 || len(on.ClaudeSkills) != 0 || len(on.Skills) != 1 {
		t.Fatalf("with host allowed: %+v", on)
	}
}

func TestSettings(t *testing.T) {
	s := OpenSettings(filepath.Join(t.TempDir(), "device-settings.json"))
	got, err := s.Get()
	if err != nil || got.HostExtensions {
		t.Fatalf("default %+v, %v", got, err)
	}
	if err := s.Put(protocol.DeviceSettings{HostExtensions: true}); err != nil {
		t.Fatal(err)
	}
	again := OpenSettings(s.path)
	if got, err := again.Get(); err != nil || !got.HostExtensions {
		t.Fatalf("after put %+v, %v", got, err)
	}
	if st, _ := os.Stat(s.path); st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", st.Mode())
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
