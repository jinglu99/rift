package agy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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

	if err := prepareHome(dir, home, []agent.SkillDir{{Name: "feishu", Dir: skill}, {Name: "old", Dir: skill}}); err != nil {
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
	if err := prepareHome(dir, home, []agent.SkillDir{{Name: "feishu", Dir: skill}}); err != nil {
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

func TestPrepareHomeWithoutLogin(t *testing.T) {
	if err := prepareHome(filepath.Join(t.TempDir(), "agy"), t.TempDir(), nil); err == nil {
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
