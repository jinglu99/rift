package integration

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// TestProviderTaskRelaysThroughTheHomeDevice: box's (B) Claude Code runs on box and sends its model requests through
// desk (A), which holds the key. B's riftd comes to hold the same key by itself (decision 0108), but the process it
// starts for the task only ever gets a token for it (decision 0107).
func TestProviderTaskRelaysThroughTheHomeDevice(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	a := prepareRiftd(t, b, []string{"--name", "desk", "--trust-refresh=200ms"})
	a.start()
	login(t, a, base)
	bd := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=200ms"})
	bd.start()
	login(t, bd, base)
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	seesA := func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	}
	eventually(t, "B sees A online", seesA)

	up, seen := startFakeAnthropic(t, "sk-home-secret", "claude-sonnet-fake")
	var view protocol.ProviderView
	if code := a.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱",
		BaseURL: up, Models: []protocol.ModelInfo{{ID: "claude-sonnet-fake"}}, APIKey: "sk-home-secret"}, &view); code != 200 {
		t.Fatalf("create provider = %d", code)
	}
	id := view.Provider.ID

	proj := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	// A gateway key in A's own Claude Code settings must not replace the provider's key.
	if err := os.MkdirAll(filepath.Join(a.home(), ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.home(), ".claude", "settings.json"), []byte(`{"env":{"ANTHROPIC_API_KEY":"sk-user-gw"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	ask := func(prompt, msgID string) (protocol.Task, string) {
		t.Helper()
		var task protocol.Task
		if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
			Prompt: prompt, ClientMsgID: msgID, ProviderID: id, Model: "claude-sonnet-fake"}, &task); code/100 != 2 {
			t.Fatalf("create task %q = %d", prompt, code)
		}
		if task.AgentDeviceID != "" || !strings.HasPrefix(task.Workdir, bd.home()) {
			t.Fatalf("task = %+v", task)
		}
		bd.wait(task.ID, protocol.TaskIdle)
		return task, lastText(bd.events(task.ID))
	}

	// B's Claude Code runs on B, in the project, pointed at a loopback entry with a token for the key.
	_, env := ask("[[env]]", "pv1")
	if !strings.Contains(env, "ANTHROPIC_BASE_URL=http://127.0.0.1:") || !relayToken.MatchString(env) {
		t.Fatalf("agent env on B = %q", env)
	}
	if strings.Contains(env, "sk-home-secret") || strings.Contains(env, "sk-user-gw") {
		t.Fatalf("a key reached B's Claude Code: %q", env)
	}
	if _, cwd := ask("[[pwd]]", "pv1b"); cwd != "cwd: "+proj && cwd != "cwd: "+realOf(proj) {
		t.Fatalf("Claude Code's cwd on B = %q, want %q", cwd, proj)
	}
	eventually(t, "B holds the key by itself", func() bool { return keyHeldBy(bd, id) == "sk-home-secret" })

	// A model request from B's Claude Code arrives at the provider carrying A's key, never B's token.
	if _, got := ask("[[apimessage]]", "pv2"); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("relayed model request on B = %q", got)
	}
	arrived, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(arrived)), "\n")
	if len(lines) != 1 || lines[0] != "sk-home-secret" {
		t.Fatalf("keys the provider saw = %q", lines)
	}

	// With the forwarding device gone the task fails, and says what to do about it.
	a.kill()
	if _, got := ask("[[apimessage]]", "pv3"); !strings.Contains(got, "转发设备 desk 不在线；可以在设置里把这台改成本机直连") {
		t.Fatalf("model request without the forwarding device = %q", got)
	}

	// Deleting the provider on A takes the choice away from B.
	a.start()
	eventually(t, "B sees A online again", seesA)
	if code := a.do("DELETE", fmt.Sprintf("/v1/providers/%s?revision=%d", id, view.Provider.Revision), nil, nil); code/100 != 2 {
		t.Fatalf("delete provider = %d", code)
	}
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "pv4", ProviderID: id}, nil); code/100 == 2 {
		t.Fatalf("task with a deleted provider = %d", code)
	}
}

// realOf is path with its symlinks resolved (/var and /private/var on macOS).
func realOf(path string) string {
	real, _ := filepath.EvalSymlinks(path)
	return real
}

// relayToken is what stands in for the key in a relayed task's environment: 32 random bytes in hex.
var relayToken = regexp.MustCompile(`ANTHROPIC_API_KEY=[0-9a-f]{64} `)

// TestAddProjectOnAnotherDevice: box (B) browses desk's (A) folders through its device proxy and adds one as a project there.
func TestAddProjectOnAnotherDevice(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	a := prepareRiftd(t, b, []string{"--name", "desk"})
	a.start()
	login(t, a, base)
	bd := prepareRiftd(t, b, []string{"--name", "box"})
	bd.start()
	login(t, bd, base)
	var aInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	})
	proj := filepath.Join(a.home(), "site")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(proj)
	via := "/v1/devices/" + aInfo.DeviceID

	var list protocol.FolderList
	if code := bd.do("GET", via+"/v1/folders?path="+url.QueryEscape(a.home()), nil, &list); code != 200 || !slices.ContainsFunc(list.Dirs, func(f protocol.Folder) bool { return f.Path == real }) {
		t.Fatalf("A's folders through B = %d %+v", code, list)
	}
	if code := bd.do("POST", via+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add A's project through B = %d", code)
	}
	var dirs []string
	a.do("GET", "/v1/workdirs", nil, &dirs)
	if !slices.Contains(dirs, real) {
		t.Fatalf("A's workdirs = %v", dirs)
	}
	// Removing goes the same way, now that nothing runs in the project (decision 0111).
	if code := bd.do("DELETE", via+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("remove A's project through B = %d", code)
	}
	a.do("GET", "/v1/workdirs", nil, &dirs)
	if slices.Contains(dirs, real) {
		t.Fatalf("A's workdirs still hold the removed project: %v", dirs)
	}
}
