package integration

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

// TestDeviceSettingsFromAnotherDevice: the owner at desk (A) looks after box (B) from there (decision 0111). A project
// with a task still in it stays on B's list; a finished one comes off. The chat folder moves, and terminals from other
// devices can be turned off and on again while B's own goes on working. A riftd started by hand says so, and the
// device list tells how each device is reached and for how long.
func TestDeviceSettingsFromAnotherDevice(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	start := func(name string) *riftd {
		r := prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		r.start()
		return r
	}
	a, bd := start("desk"), start("box")
	for _, r := range []*riftd{a, bd} {
		login(t, r, base)
	}
	var aInfo, bInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	bd.do("GET", "/v1/info", nil, &bInfo)
	manual := protocol.ServiceInfo{ManagedBy: protocol.ManagedByManual}
	if aInfo.Service != manual || bInfo.Service != manual {
		t.Fatalf("a riftd started by hand should say it runs by hand: %+v %+v", aInfo.Service, bInfo.Service)
	}
	viaA := "/v1/devices/" + bInfo.DeviceID
	var list []protocol.Device
	eventually(t, "A sees B online and how it is reached", func() bool {
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Path != "" && d.PathSince != "" && d.RTTMs > 0
	})
	first, _ := device(list, bInfo.DeviceID)
	// Several refreshes later the same connection goes on from when it started.
	time.Sleep(time.Second)
	a.do("GET", "/v1/devices", nil, &list)
	if again, _ := device(list, bInfo.DeviceID); again.Path != first.Path || again.PathSince != first.PathSince || again.RTTMs <= 0 {
		t.Fatalf("the same connection started over:\nfirst %+v\nagain %+v", first, again)
	}

	// A project with a task still waiting in it stays; once the task is over A takes it off B's list.
	proj := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add project on B: %d", code)
	}
	var task protocol.Task
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[ask]]", ClientMsgID: "ds1"}, &task); code/100 != 2 {
		t.Fatalf("create on B: %d", code)
	}
	bd.wait(task.ID, protocol.TaskWaiting)
	var e protocol.ErrorResponse
	if code := a.do("DELETE", viaA+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, &e); code != 409 || e.Error == "" {
		t.Fatalf("remove a busy project from A: %d %+v", code, e)
	}
	if code := bd.do("POST", "/v1/tasks/"+task.ID+"/interrupt", nil, nil); code != 202 {
		t.Fatalf("interrupt: %d", code)
	}
	bd.wait(task.ID, protocol.TaskInterrupted)
	if code := a.do("DELETE", viaA+"/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("remove a finished project from A: %d", code)
	}
	bd.do("GET", "/v1/info", nil, &bInfo)
	if slices.Contains(bInfo.Workdirs, proj) {
		t.Fatalf("the project is still on B's list: %v", bInfo.Workdirs)
	}

	// Where B puts new chat folders moves from A's side.
	chats := filepath.Join(bd.home(), "elsewhere", "chats")
	if err := os.MkdirAll(chats, 0o700); err != nil {
		t.Fatal(err)
	}
	var root protocol.ChatRoot
	if code := a.do("PUT", viaA+"/v1/chat-root", protocol.SetChatRootRequest{Path: chats}, &root); code != 200 || root.Path != chats || root.Default {
		t.Fatalf("move the chat folder from A: %d %+v", code, root)
	}
	if code := bd.do("GET", "/v1/chat-root", nil, &root); code != 200 || root.Path != chats {
		t.Fatalf("B still uses the old chat folder: %d %+v", code, root)
	}
	// So does where B puts new worktrees.
	treesDir := filepath.Join(bd.home(), "elsewhere", "trees")
	if err := os.MkdirAll(treesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var trees protocol.WorktreeRoot
	if code := a.do("PUT", viaA+"/v1/worktree-root", protocol.SetWorktreeRootRequest{Path: treesDir}, &trees); code != 200 || trees.Path != treesDir || trees.Default {
		t.Fatalf("move the worktree folder from A: %d %+v", code, trees)
	}
	if code := bd.do("GET", "/v1/worktree-root", nil, &trees); code != 200 || trees.Path != treesDir {
		t.Fatalf("B still uses the old worktree folder: %d %+v", code, trees)
	}
	// A folder B cannot write into is refused on the spot with the reason; the setting stays where it was.
	if os.Geteuid() != 0 {
		locked := filepath.Join(bd.home(), "locked")
		if err := os.Mkdir(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		if code := a.do("PUT", viaA+"/v1/chat-root", protocol.SetChatRootRequest{Path: locked}, &e); code != 400 || !strings.Contains(e.Error, "不能写入") {
			t.Fatalf("move the chat folder somewhere unwritable from A: %d %+v", code, e)
		}
		if code := bd.do("GET", "/v1/chat-root", nil, &root); code != 200 || root.Path != chats {
			t.Fatalf("a refused chat folder was kept on B: %d %+v", code, root)
		}
	}

	// Terminals from other devices can be turned off from one of them; B's own terminal goes on working.
	termProj := filepath.Join(bd.home(), "term")
	if err := os.Mkdir(termProj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: termProj}, nil); code != 200 {
		t.Fatalf("add project on B: %d", code)
	}
	var shell protocol.Task
	if code := bd.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: termProj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "ds2"}, &shell); code != 200 {
		t.Fatalf("create on B: %d", code)
	}
	echoes := func(t *testing.T, r *riftd, path string) bool {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		c, _, err := websocket.Dial(ctx, "ws://riftd"+path, &websocket.DialOptions{HTTPClient: r.client})
		if err != nil {
			return false
		}
		defer c.CloseNow()
		if c.Write(ctx, websocket.MessageBinary, []byte("echo N=$((40+2))\n")) != nil {
			return false
		}
		for {
			typ, data, err := c.Read(ctx)
			if err != nil {
				return false
			}
			if typ == websocket.MessageBinary && strings.Contains(string(data), "N=42") {
				return true
			}
		}
	}
	remote := viaA + "/v1/tasks/" + shell.ID + "/terminal?cols=90&rows=20"
	own := "/v1/tasks/" + shell.ID + "/terminal?cols=90&rows=20"
	if !echoes(t, a, remote) {
		t.Fatalf("A cannot open B's terminal while it is allowed")
	}
	var settings protocol.DeviceSettings
	if code := a.do("GET", viaA+"/v1/device-settings", nil, &settings); code != 200 || settings.RemoteTerminal != nil ||
		settings.HostExtensions == nil || *settings.HostExtensions {
		t.Fatalf("read B's settings from A: %d %+v", code, settings)
	}
	if code := a.do("PUT", viaA+"/v1/device-settings", protocol.DeviceSettings{RemoteTerminal: new(false)}, &settings); code != 200 || settings.RemoteTerminal == nil || *settings.RemoteTerminal {
		t.Fatalf("turn terminals from other devices off on B: %d %+v", code, settings)
	}
	// The skills and MCP section sends only its own switch; the terminal switch stays off (decision 0116).
	var mixed protocol.DeviceSettings
	if code := a.do("PUT", viaA+"/v1/device-settings", protocol.DeviceSettings{HostExtensions: new(true)}, &mixed); code != 200 ||
		mixed.HostExtensions == nil || !*mixed.HostExtensions || mixed.RemoteTerminal == nil || *mixed.RemoteTerminal {
		t.Fatalf("switch on the host's skills on B from A: %d %+v", code, mixed)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://riftd"+remote, nil)
	for k, v := range map[string]string{"Upgrade": "websocket", "Connection": "Upgrade", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="} {
		req.Header.Set(k, v)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(string(body), "不允许从其他设备打开终端") {
		t.Fatalf("A's terminal on B with it turned off: %d %s", resp.StatusCode, body)
	}
	if !echoes(t, bd, own) {
		t.Fatalf("B's own terminal stopped working")
	}
	// A fresh variable: decoding into the old one would keep the fields the reply leaves out.
	var back protocol.DeviceSettings
	if code := a.do("PUT", viaA+"/v1/device-settings", protocol.DeviceSettings{RemoteTerminal: new(true)}, &back); code != 200 || back.RemoteTerminal != nil ||
		back.RelayProviders != nil || back.HostExtensions == nil || !*back.HostExtensions {
		t.Fatalf("turn terminals from other devices on again: %d %+v", code, back)
	}
	if !echoes(t, a, remote) {
		t.Fatalf("A cannot open B's terminal again after it was turned back on")
	}

	// Offline, B no longer has a connection to describe.
	bd.kill()
	// Each read goes into a fresh list: decoding into an old one keeps what the reply leaves out.
	seen := func() (protocol.Device, bool) {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		return device(list, bInfo.DeviceID)
	}
	eventually(t, "A sees B offline", func() bool {
		d, ok := seen()
		return ok && !d.Online
	})
	if d, _ := seen(); d.Path != "" || d.PathSince != "" || d.RTTMs != 0 {
		t.Fatalf("an offline device still shows a connection: %+v", d)
	}
}
