package agy

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"rift/internal/policy"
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

func TestProbeHome(t *testing.T) {
	home, dir := loggedInHome(t), t.TempDir()
	if err := probeHome(dir, home); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "antigravity-cli", tokenFile)); err != nil || target != filepath.Join(home, ".gemini", "antigravity-cli", tokenFile) {
		t.Fatalf("login = %q %v", target, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "antigravity-cli", "settings.json")); string(b) != `{"model":"m"}` {
		t.Fatalf("settings %q", b)
	}
	// Signed in by the system's keyring there is no file, and agy is still asked.
	dir = t.TempDir()
	if err := probeHome(dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "antigravity-cli")); err != nil || len(ents) != 0 {
		t.Fatalf("home without a login has %v %v", ents, err)
	}
}

func TestPrepareHome(t *testing.T) {
	home := loggedInHome(t)
	skill := filepath.Join(t.TempDir(), "feishu")
	write(t, filepath.Join(skill, "SKILL.md"), "---\nname: feishu\n---\n")
	dir := filepath.Join(t.TempDir(), "agents", "agy")

	if err := prepareHome(dir, home, &agent.Extensions{Skills: []agent.SkillDir{{Name: "feishu", Dir: skill}, {Name: "old", Dir: skill}}}, nil); err != nil {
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
	if err := prepareHome(dir, home, &agent.Extensions{Skills: []agent.SkillDir{{Name: "feishu", Dir: skill}}}, nil); err != nil {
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
	if err := prepareHome(dir, home, x, nil); err != nil {
		t.Fatal(err)
	}
	link := func(rel string) string {
		target, _ := os.Readlink(filepath.Join(dir, rel))
		return target
	}
	read := func(rel string) string {
		b, _ := os.ReadFile(filepath.Join(dir, rel))
		return string(b)
	}
	// The library's copy wins over agy's own skill of the same name.
	write(t, filepath.Join(lib, "SKILL.md"), "---\nname: own\ndescription: library\n---\n")
	if err := prepareHome(dir, home, x, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read("config/skills/own/SKILL.md"), "library") || !strings.Contains(read("config/skills/shared/SKILL.md"), "name: shared") {
		t.Fatalf("skills own=%q shared=%q", read("config/skills/own/SKILL.md"), read("config/skills/shared/SKILL.md"))
	}
	if link("config/plugins") != filepath.Join(home, ".gemini", "config", "plugins") || link("config/mcp_config.json") != filepath.Join(home, ".gemini", "config", "mcp_config.json") {
		t.Fatalf("plugins %q mcp %q", link("config/plugins"), link("config/mcp_config.json"))
	}
	before, _ := os.Lstat(filepath.Join(dir, "config", "skills", "own"))

	// Switching off later takes the host's away again, and leaves what did not change in place for running tasks.
	x.HostAllowed = false
	if err := prepareHome(dir, home, x, nil); err != nil {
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
		t.Fatal("an unchanged skill was copied again")
	}
}

// agy refuses a skill whose real path is in a hidden folder under home, so Rift's skills are copies, not links;
// a copy is redone only when its source changed (decision 0115).
func TestPrepareHomeCopiesSkills(t *testing.T) {
	home := loggedInHome(t)
	src := filepath.Join(home, ".discovery_hotspot_expert", "hotspot-expert")
	write(t, filepath.Join(src, "SKILL.md"), "---\nname: hotspot-expert\n---\nv1\n")
	write(t, filepath.Join(src, "refs", "flows.md"), "flows")
	write(t, filepath.Join(src, ".git", "HEAD"), "ref")
	lib := filepath.Join(t.TempDir(), "hotspot-expert")
	if err := os.Symlink(src, lib); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "agy")
	x := &agent.Extensions{Skills: []agent.SkillDir{{Name: "hotspot-expert", Dir: lib}}}
	if err := prepareHome(dir, home, x, nil); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(dir, "config", "skills", "hotspot-expert")
	if fi, err := os.Lstat(skill); err != nil || !fi.IsDir() {
		t.Fatalf("skill is not a plain folder: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(filepath.Join(skill, "refs", "flows.md")); string(b) != "flows" {
		t.Fatalf("nested file %q", b)
	}
	if _, err := os.Stat(filepath.Join(skill, ".git")); !os.IsNotExist(err) {
		t.Fatalf(".git copied: %v", err)
	}
	before, _ := os.Stat(filepath.Join(skill, "SKILL.md"))
	if err := prepareHome(dir, home, x, nil); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(filepath.Join(skill, "SKILL.md")); !os.SameFile(before, after) {
		t.Fatal("an unchanged skill was copied again")
	}
	write(t, filepath.Join(src, "SKILL.md"), "---\nname: hotspot-expert\n---\nversion two\n")
	if err := prepareHome(dir, home, x, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(skill, "SKILL.md")); !strings.Contains(string(b), "version two") {
		t.Fatalf("changed source not copied: %q", b)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "config", "skills"))
	if len(ents) != 1 {
		t.Fatalf("leftovers next to the skill: %v", ents)
	}
}

func TestPrepareHomeWithoutLogin(t *testing.T) {
	if err := prepareHome(filepath.Join(t.TempDir(), "agy"), t.TempDir(), &agent.Extensions{}, nil); err == nil {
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

// What the user lets agy run without asking still asks when it hands out variables; the rest of the settings stay.
func TestPrepareHomeAsksFirst(t *testing.T) {
	home := loggedInHome(t)
	own := filepath.Join(home, ".gemini", "antigravity-cli", "settings.json")
	for name, tc := range map[string]struct{ have, want string }{
		"allowed before": {`{"model":"m","permissions":{"allow":["command(*)"],"ask":["command(rm)"]}}`, `{"model":"m","permissions":{"allow":["command(*)"],"ask":["command(rm)","command(rift-env)"]}}`},
		"no permissions": {`{"model":"m"}`, `{"model":"m","permissions":{"ask":["command(rift-env)"]}}`},
		"no settings":    {``, `{"permissions":{"ask":["command(rift-env)"]}}`},
		"cannot be read": {`{"model"`, `{"permissions":{"ask":["command(rift-env)"]}}`},
	} {
		if err := os.Remove(own); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if tc.have != "" {
			write(t, own, tc.have)
		}
		dir := filepath.Join(t.TempDir(), "agy")
		if err := prepareHome(dir, home, &agent.Extensions{}, rules(agent.SessionSpec{AskCommands: []string{"rift-env"}})); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(filepath.Join(dir, "antigravity-cli", "settings.json"))
		if string(got) != tc.want {
			t.Errorf("%s: %s\nwant %s", name, got, tc.want)
		}
		if b, _ := os.ReadFile(own); string(b) != tc.have {
			t.Errorf("%s: the user's own settings changed to %s", name, b)
		}
	}
}

func TestStartOffersRiftsTools(t *testing.T) {
	conf := filepath.Join(t.TempDir(), "t.json")
	write(t, conf, `{"mcpServers":{"rift":{"type":"stdio","command":"/x/riftd","args":["mcp","--socket","/s"],"env":{"RIFT_AGENT_TOKEN":"tok"}}}}`)
	lib := map[string]json.RawMessage{"rift": json.RawMessage(`{"command":"/not/ours"}`), "other": json.RawMessage(`{"command":"/o"}`)}
	got, _ := json.Marshal(servers(agent.SessionSpec{ToolsConfig: conf, RiftTools: true, Extensions: &agent.Extensions{MCP: lib}}))
	if want := `[{"name":"other","command":"/o"},{"name":"rift","command":"/x/riftd","args":["mcp","--socket","/s","--only","list_env,request_env,save_memory,read_memory,search_memory,delete_memory"],"env":[{"name":"RIFT_AGENT_TOKEN","value":"tok"}]}]`; string(got) != want {
		t.Errorf("servers = %s\nwant      %s", got, want)
	}
	if got := servers(agent.SessionSpec{ToolsConfig: conf}); len(got) != 0 {
		t.Errorf("a task without them gets %+v", got)
	}
	if got := servers(agent.SessionSpec{ToolsConfig: "/gone", RiftTools: true}); len(got) != 0 {
		t.Errorf("without its config = %+v", got)
	}
}

func TestOwnToolGetsItsArguments(t *testing.T) {
	tool, input := normalizeTool("call_mcp_tool", "execute", map[string]any{"ServerName": "rift", "ToolName": "request_env",
		"Arguments": map[string]any{"name": "KEY", "note": "部署"}})
	if tool != policy.RequestEnv || input["name"] != "KEY" || input["note"] != "部署" {
		t.Errorf("= %q %v", tool, input)
	}
}

func TestOwnToolIsNamedLikeClaudes(t *testing.T) {
	call := func(server string) map[string]any {
		return map[string]any{"ServerName": server, "ToolName": "list_env", "Arguments": map[string]any{}}
	}
	// agy 1.6.4 sends MCP calls with the kind it gives to shell commands.
	for _, kind := range []string{"execute", "other", ""} {
		if tool, _ := normalizeTool("call_mcp_tool", kind, call("rift")); tool != policy.ListEnv {
			t.Errorf("rift's own, kind %q = %q", kind, tool)
		}
		if tool, _ := normalizeTool("call_mcp_tool", kind, call("other")); tool != "call_mcp_tool" {
			t.Errorf("another server's, kind %q = %q", kind, tool)
		}
	}
}

func TestSettingsKeepFilesShut(t *testing.T) {
	home := loggedInHome(t)
	write(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{"permissions":{"allow":["read_file(*)"],"deny":["command(sudo)"]}}`)
	dir := filepath.Join(t.TempDir(), "agy")
	spec := agent.SessionSpec{Guard: policy.NewGuard(home, filepath.Join(home, ".rift"))}
	if err := prepareHome(dir, home, &agent.Extensions{}, rules(spec)); err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct{ Allow, Ask, Deny []string }
	}
	b, _ := os.ReadFile(filepath.Join(dir, "antigravity-cli", "settings.json"))
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(home, ".rift", "device.key")
	for _, want := range []string{"command(sudo)", "read_file(" + key + ")", "write_file(" + key + ")", "read_file(" + filepath.Join(home, ".rift", "agent-tools") + ")"} {
		if !slices.Contains(s.Permissions.Deny, want) {
			t.Errorf("%s is missing in %v", want, s.Permissions.Deny)
		}
	}
	if len(s.Permissions.Allow) != 1 || len(s.Permissions.Ask) != 0 {
		t.Errorf("permissions %+v", s.Permissions)
	}
}

// Whoever reads the settings while another task starts gets all of them, the old or the new.
func TestSettingsAreReplacedAsAWhole(t *testing.T) {
	home := loggedInHome(t)
	dir := filepath.Join(t.TempDir(), "agy")
	prepare := func() {
		t.Helper()
		if err := prepareHome(dir, home, &agent.Extensions{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	prepare()
	path := filepath.Join(dir, "antigravity-cli", "settings.json")
	reading, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reading.Close()
	write(t, filepath.Join(home, ".gemini", "antigravity-cli", "settings.json"), `{"model":"another"}`)
	prepare()
	if b, _ := io.ReadAll(reading); string(b) != `{"model":"m"}` {
		t.Errorf("who was reading got %q", b)
	}
	if b, _ := os.ReadFile(path); string(b) != `{"model":"another"}` {
		t.Errorf("now %q", b)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", fi, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".settings*")); len(left) != 0 {
		t.Errorf("left behind %v", left)
	}
}
