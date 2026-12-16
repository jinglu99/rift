package integration

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// TestProviderTaskBorrowsTheHomeDevice: box (B) has no key, so a provider task on B runs its agent on desk (A), which holds the key.
func TestProviderTaskBorrowsTheHomeDevice(t *testing.T) {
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
	eventually(t, "B sees A online", func() bool {
		var list []protocol.Device
		bd.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, aInfo.DeviceID)
		return ok && d.Online
	})

	var view protocol.ProviderView
	if code := a.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "公司网关",
		BaseURL: "https://gw.example.com", Models: []protocol.ModelInfo{{ID: "claude-sonnet"}}, APIKey: "sk-int-secret"}, &view); code != 200 {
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
	var task protocol.Task
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[env]]", ClientMsgID: "pv1", ProviderID: id, Model: "claude-sonnet"}, &task); code != 200 {
		t.Fatalf("create task = %d", code)
	}
	if task.AgentDeviceID != aInfo.DeviceID || task.ProviderID != id {
		t.Fatalf("task = %+v", task)
	}
	bd.wait(task.ID, protocol.TaskIdle)
	got := lastText(bd.events(task.ID))
	if !strings.Contains(got, "ANTHROPIC_BASE_URL=https://gw.example.com") || !strings.Contains(got, "ANTHROPIC_API_KEY=sk-int-secret") {
		t.Fatalf("agent env on A = %q", got)
	}
	if anyFileNamed(bd.home(), "provider-secrets.json") {
		t.Fatal("the key was copied to B")
	}

	// A chat on B borrows the provider too: the agent runs on A, while its files and commands stay in B's chat folder.
	var chat protocol.Task
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll,
		Prompt: `[[mcp Write {"file_path":"note.txt","content":"from desk"}]]`, ClientMsgID: "pv3", ProviderID: id, Model: "claude-sonnet"}, &chat); code != 200 {
		t.Fatalf("create chat = %d", code)
	}
	if !chat.Chat || chat.AgentDeviceID != aInfo.DeviceID || !strings.HasPrefix(chat.Workdir, bd.home()) {
		t.Fatalf("chat = %+v", chat)
	}
	bd.wait(chat.ID, protocol.TaskIdle)
	if got, err := os.ReadFile(filepath.Join(chat.Workdir, "note.txt")); err != nil || string(got) != "from desk" {
		t.Fatalf("note.txt in B's chat folder = %q %v", got, err)
	}
	send(t, bd, "", chat.ID, "[[bash touch ran.txt]]", "pv4")
	bd.wait(chat.ID, protocol.TaskIdle)
	if _, err := os.Stat(filepath.Join(chat.Workdir, "ran.txt")); err != nil {
		t.Fatalf("command did not run in B's chat folder: %v; last = %q", err, lastText(bd.events(chat.ID)))
	}
	if anyFileNamed(a.home(), "ran.txt") || anyFileNamed(a.home(), "note.txt") {
		t.Fatal("the chat's files landed on A")
	}

	if code := a.do("DELETE", fmt.Sprintf("/v1/providers/%s?revision=%d", id, view.Provider.Revision), nil, nil); code/100 != 2 {
		t.Fatalf("delete provider = %d", code)
	}
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "pv2", ProviderID: id}, nil); code/100 == 2 {
		t.Fatalf("task with a deleted provider = %d", code)
	}
}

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
	if code := bd.do("DELETE", via+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 404 {
		t.Fatalf("remove A's project through B = %d", code)
	}
}
