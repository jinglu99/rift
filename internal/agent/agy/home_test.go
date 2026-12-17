package agy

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

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// loggedInHome is a HOME where agy signed in and installed a plugin and a skill of its own.
func loggedInHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	write(t, filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token"), `{"token":"t"}`)
	write(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{"model":"m"}`)
	write(t, filepath.Join(home, ".gemini", "config", "skills", "own", "SKILL.md"), "---\nname: own\n---\n")
	return home
}

func TestPrepareHome(t *testing.T) {
	home := loggedInHome(t)
	skill := filepath.Join(t.TempDir(), "feishu")
	write(t, filepath.Join(skill, "SKILL.md"), "---\nname: feishu\n---\n")
	dir := filepath.Join(t.TempDir(), "agents", "agy")

	if err := prepareHome(dir, home, &agent.Extensions{Skills: []agent.SkillDir{{Name: "feishu", Dir: skill}, {Name: "old", Dir: skill}}}); err != nil {
		t.Fatal(err)
	}
	// Signing in again later must reach the isolated folder: the token is a link, not a copy.
	tok := filepath.Join(dir, "antigravity-cli", "antigravity-oauth-token")
	if target, err := os.Readlink(tok); err != nil || target != filepath.Join(home, ".gemini", "antigravity-cli", "antigravity-oauth-token") {
		t.Fatalf("token link %q %v", target, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "antigravity-cli", "settings.json")); string(b) != `{"model":"m"}` {
		t.Fatalf("settings %q", b)
	}
	// A second start with fewer skills drops the ones no longer in the library.
	if err := prepareHome(dir, home, &agent.Extensions{Skills: []agent.SkillDir{{Name: "feishu", Dir: skill}}}); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "config", "skills"))
	if len(ents) != 1 || ents[0].Name() != "feishu" {
		t.Fatalf("skills %v", ents)
	}
	if _, err := os.Stat(filepath.Join(dir, "config", "skills", "feishu", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "config", "skills", "own", "SKILL.md")); err != nil {
		t.Fatalf("agy's own skills touched: %v", err)
	}
}

func TestPrepareHomeWithHostAllowed(t *testing.T) {
	home := loggedInHome(t)
	write(t, filepath.Join(home, ".agents", "skills", "shared", "SKILL.md"), "---\nname: shared\n---\n")
	write(t, filepath.Join(home, ".gemini", "config", "plugins", "p", "skills", "x", "SKILL.md"), "---\nname: x\n---\n")
	write(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"), `{"mcpServers":{}}`)
	lib := filepath.Join(t.TempDir(), "own")
	write(t, filepath.Join(lib, "SKILL.md"), "---\nname: own\n---\n")
	dir := filepath.Join(t.TempDir(), "agy")
	x := &agent.Extensions{HostAllowed: true, Skills: []agent.SkillDir{{Name: "own", Dir: lib}}}
	if err := prepareHome(dir, home, x); err != nil {
		t.Fatal(err)
	}
	link := func(rel string) string {
		target, _ := os.Readlink(filepath.Join(dir, rel))
		return target
	}
	// The library's copy wins over agy's own skill of the same name.
	if link("config/skills/own") != lib || link("config/skills/shared") != filepath.Join(home, ".agents", "skills", "shared") {
		t.Fatalf("skills own=%q shared=%q", link("config/skills/own"), link("config/skills/shared"))
	}
	if link("config/plugins") != filepath.Join(home, ".gemini", "config", "plugins") || link("config/mcp_config.json") != filepath.Join(home, ".gemini", "config", "mcp_config.json") {
		t.Fatalf("plugins %q mcp %q", link("config/plugins"), link("config/mcp_config.json"))
	}
	before, _ := os.Lstat(filepath.Join(dir, "config", "skills", "own"))

	// Switching off later takes the host's away again, and leaves what did not change in place for running tasks.
	x.HostAllowed = false
	if err := prepareHome(dir, home, x); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "config", "skills"))
	if len(ents) != 1 || ents[0].Name() != "own" {
		t.Fatalf("skills after switching off %v", ents)
	}
	for _, rel := range []string{"config/plugins", "config/mcp_config.json"} {
		if _, err := os.Lstat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Fatalf("%s left after switching off: %v", rel, err)
		}
	}
	if after, _ := os.Lstat(filepath.Join(dir, "config", "skills", "own")); !os.SameFile(before, after) {
		t.Fatal("an unchanged skill link was recreated")
	}
}

func TestPrepareHomeWithoutLogin(t *testing.T) {
	if err := prepareHome(filepath.Join(t.TempDir(), "agy"), t.TempDir(), &agent.Extensions{}); err == nil {
		t.Fatal("prepared a home with no login to link")
	}
}

func TestACPServers(t *testing.T) {
	got := acpServers(map[string]json.RawMessage{
		"local":  json.RawMessage(`{"command":"npx","args":["-y","x"],"env":{"K":"v"}}`),
		"remote": json.RawMessage(`{"type":"http","url":"https://x/mcp","headers":{"Authorization":"Bearer t"}}`),
		"broken": json.RawMessage(`[1]`),
	})
	b, _ := json.Marshal(got)
	want := `[{"name":"local","command":"npx","args":["-y","x"],"env":[{"name":"K","value":"v"}]},` +
		`{"name":"remote","type":"http","url":"https://x/mcp","headers":[{"name":"Authorization","value":"Bearer t"}]}]`
	if string(b) != want {
		t.Fatalf("got  %s\nwant %s", b, want)
	}
}

func TestStartIsolatedHomeAndMCP(t *testing.T) {
	home := loggedInHome(t)
	t.Setenv("HOME", home)
	agentHome := filepath.Join(t.TempDir(), "agents", "agy")
	spec := agent.SessionSpec{Workdir: t.TempDir(), AgentHome: agentHome, Extensions: &agent.Extensions{
		MCP: map[string]json.RawMessage{"context7": json.RawMessage(`{"command":"npx"}`)}}}
	s, err := (&Adapter{Bin: fakeAgyBin}).Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	argv, _ := os.ReadFile(filepath.Join(home, ".fakeagy", "argv.log"))
	if !strings.Contains(string(argv), "acp --gemini-dir "+agentHome) {
		t.Fatalf("argv %q", argv)
	}
	sessions, _ := os.ReadFile(filepath.Join(home, ".fakeagy", "sessions.log"))
	if !strings.Contains(string(sessions), `"name":"context7"`) {
		t.Fatalf("session/new without Rift's MCP: %s", sessions)
	}
}

func TestStartFallsBackWithoutLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	spec := agent.SessionSpec{Workdir: t.TempDir(), AgentHome: filepath.Join(t.TempDir(), "agy"), Extensions: &agent.Extensions{}}
	s, err := (&Adapter{Bin: fakeAgyBin}).Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	argv, _ := os.ReadFile(filepath.Join(home, ".fakeagy", "argv.log"))
	if strings.Contains(string(argv), "--gemini-dir") {
		t.Fatalf("isolated without a login to link: %q", argv)
	}
	select {
	case ev := <-s.Events():
		if ev.Type != protocol.EventNotice || !strings.Contains(ev.Text, "宿主机") {
			t.Fatalf("first event %+v", ev)
		}
	default:
		t.Fatal("no notice that agy loaded the host's skills")
	}
}

func TestCommandsComeFromAThrowawaySession(t *testing.T) {
	home := loggedInHome(t)
	t.Setenv("HOME", home)
	skill := filepath.Join(t.TempDir(), "feishu")
	write(t, filepath.Join(skill, "SKILL.md"), "---\nname: feishu\n---\n")
	var asked []bool
	a := &Adapter{Bin: fakeAgyBin, Extensions: func(ctx context.Context) *agent.Extensions {
		asked = append(asked, agent.SharedUser(ctx))
		return &agent.Extensions{Skills: []agent.SkillDir{{Name: "feishu", Dir: skill}}}
	}}
	got, err := a.Commands(agent.WithSharedUser(context.Background()), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got {
		names = append(names, c.Name)
	}
	// Rift's skill is there, agy's own is not: the menu matches what a task loads.
	if !slices.Contains(names, "compact") || !slices.Contains(names, "feishu") || slices.Contains(names, "own") {
		t.Fatalf("commands %v", names)
	}
	if len(asked) != 1 || !asked[0] {
		t.Fatalf("extensions asked %v", asked)
	}
	argv, _ := os.ReadFile(filepath.Join(home, ".fakeagy", "argv.log"))
	dir := strings.TrimSpace(strings.TrimPrefix(string(argv), "acp --gemini-dir "))
	if !strings.HasPrefix(string(argv), "acp --gemini-dir ") {
		t.Fatalf("argv %q", argv)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("probe home %s left behind: %v", dir, err)
	}
}

func TestCommandsWithoutLogin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := (&Adapter{Bin: fakeAgyBin}).Commands(context.Background(), t.TempDir()); err == nil {
		t.Fatal("listed commands with no agy login")
	}
}
