package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func lastText(evs []protocol.Event) string {
	return lastOf(evs, protocol.EventAssistantText).Text
}

// anyFileNamed reports whether a file called name exists anywhere under root.
func anyFileNamed(root, name string) bool {
	found := false
	_ = filepath.Walk(root, func(_ string, fi os.FileInfo, err error) error {
		if err == nil && fi.Name() == name {
			found = true
		}
		return nil
	})
	return found
}

// eventsVia reads a task's events through prefix, e.g. as the shared user who may read them.
func eventsVia(t *testing.T, r *riftd, prefix, id string) []protocol.Event {
	t.Helper()
	var evs []protocol.Event
	if code := r.do("GET", prefix+"/v1/tasks/"+id+"/events", nil, &evs); code != 200 {
		t.Fatalf("events: %d", code)
	}
	return evs
}

func send(t *testing.T, r *riftd, prefix, id, text, msgID string) {
	t.Helper()
	if code := r.do("POST", prefix+"/v1/tasks/"+id+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: msgID}, nil); code/100 != 2 {
		t.Fatalf("send %q = %d", text, code)
	}
}

// TestRemoteAgentAcrossOwnDevices: desk (A) runs the task on its own project with box's (B) Claude Code.
func TestRemoteAgentAcrossOwnDevices(t *testing.T) {
	for _, path := range []string{"relay", "tailnet"} {
		t.Run(path, func(t *testing.T) {
			b := buildRiftd(t, "rifttest")
			var base string
			extra := []string{"--trust-refresh=200ms"}
			if path == "relay" {
				base = startRelayOnlyServer(t)
			} else {
				base = startRiftServer(t)
				tn, err := os.MkdirTemp("", "tn")
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.RemoveAll(tn) })
				extra = append(extra, "--fake-tailnet", tn)
			}
			a := prepareRiftd(t, b, append([]string{"--name", "desk"}, extra...))
			a.start()
			login(t, a, base)
			bd := prepareRiftd(t, b, append([]string{"--name", "box"}, extra...))
			bd.start()
			login(t, bd, base)
			var bInfo protocol.Info
			bd.do("GET", "/v1/info", nil, &bInfo)
			wantPath := protocol.PathServerRelay
			if path == "tailnet" {
				wantPath = protocol.PathDirect
			}
			eventually(t, "A sees B online over "+path, func() bool {
				var list []protocol.Device
				a.do("GET", "/v1/devices", nil, &list)
				d, ok := device(list, bInfo.DeviceID)
				return ok && d.Online && (d.Path == wantPath || path == "tailnet" && d.Path == protocol.PathTailnetRelay)
			})

			proj := filepath.Join(a.home(), "proj")
			if err := os.Mkdir(proj, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(proj, "CLAUDE.md"), []byte("桌面项目的说明\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if code := a.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
				t.Fatalf("add workdir: %d", code)
			}
			bProj := filepath.Join(bd.home(), "bproj")
			if err := os.MkdirAll(bProj, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(bProj, "keep.txt"), []byte("B 的文件"), 0o644); err != nil {
				t.Fatal(err)
			}

			var task protocol.Task
			if code := a.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
				Prompt: "[[shadow]]", ClientMsgID: "ra1", AgentDeviceID: bInfo.DeviceID}, &task); code != 200 {
				t.Fatalf("create = %d", code)
			}
			if task.AgentDeviceID != bInfo.DeviceID {
				t.Fatalf("task = %+v", task)
			}
			a.wait(task.ID, protocol.TaskIdle)
			if got := lastText(a.events(task.ID)); got != "影子内容：桌面项目的说明" {
				t.Fatalf("shadow = %q", got)
			}

			// The command asks for approval on A and runs in A's project.
			send(t, a, "", task.ID, "[[bash echo from-agent > out.txt]]", "ra2")
			a.wait(task.ID, protocol.TaskWaiting)
			req := lastOf(a.events(task.ID), protocol.EventPermissionRequest)
			if req.Tool != "Bash" {
				t.Fatalf("permission request = %+v", req)
			}
			if code := a.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
				t.Fatalf("approve = %d", code)
			}
			a.wait(task.ID, protocol.TaskIdle)
			if b, err := os.ReadFile(filepath.Join(proj, "out.txt")); err != nil || string(b) != "from-agent\n" {
				t.Fatalf("out.txt on A = %q %v", b, err)
			}

			var switched protocol.Task
			if code := a.do("PUT", "/v1/tasks/"+task.ID+"/model", protocol.SetModelRequest{Model: "claude-opus-4-6"}, &switched); code != 200 || switched.Model != "claude-opus-4-6" {
				t.Fatalf("set model = %d %+v", code, switched)
			}
			send(t, a, "", task.ID, "[[model]]", "ra3")
			a.wait(task.ID, protocol.TaskIdle)
			if got := lastText(a.events(task.ID)); got != "模型：claude-opus-4-6" {
				t.Fatalf("after switch = %q", got)
			}

			// Task and events live on A only; B's own files are untouched and nothing of A's landed on B.
			var bTasks []protocol.Task
			bd.do("GET", "/v1/tasks", nil, &bTasks)
			if len(bTasks) != 0 {
				t.Fatalf("B has tasks: %+v", bTasks)
			}
			if b, _ := os.ReadFile(filepath.Join(bProj, "keep.txt")); string(b) != "B 的文件" || anyFileNamed(bd.home(), "out.txt") {
				t.Fatal("B's files were touched")
			}
			argv, _ := os.ReadFile(filepath.Join(bd.home(), ".fakeclaude", "argv.log"))
			if !strings.Contains(string(argv), "--disallowedTools Bash,Read,Write") || !strings.Contains(string(argv), "--mcp-config") {
				t.Fatalf("B's claude argv = %s", argv)
			}
		})
	}
}

// A restart of the device a task is on cuts it off like any other, though its agent is on another one, which hears that
// it is no longer needed.
func TestARestartCutsOffABorrowedAgent(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	devs := map[string]*riftd{}
	for _, name := range []string{"desk", "box"} {
		devs[name] = prepareRiftd(t, b, []string{"--name", name, "--trust-refresh=200ms"})
		devs[name].start()
		login(t, devs[name], base)
	}
	desk, box := devs["desk"], devs["box"]
	var info protocol.Info
	box.do("GET", "/v1/info", nil, &info)
	seesBox := func() bool {
		var list []protocol.Device
		desk.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, info.DeviceID)
		return ok && d.Online
	}
	eventually(t, "desk sees box", seesBox)
	var task protocol.Task
	if code := desk.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: desk.addProject(), Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
		Prompt: "记住 42", ClientMsgID: "rc1", AgentDeviceID: info.DeviceID}, &task); code != 200 {
		t.Fatalf("create = %d", code)
	}
	desk.wait(task.ID, protocol.TaskIdle)
	send(t, desk, "", task.ID, "[[slow 60000]]", "rc2")
	eventually(t, "it is at it", func() bool { return lastOf(desk.events(task.ID), protocol.EventTextDelta).Text != "" })

	desk.stop()
	logs := filepath.Join(box.home(), ".rift", "remote-runs", "logs")
	eventually(t, "box drops the hosted run", func() bool {
		entries, _ := os.ReadDir(logs)
		return len(entries) == 0
	})
	desk.start()
	got := desk.wait(task.ID, protocol.TaskInterrupted)
	if got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
		t.Fatalf("%+v", got)
	}
	eventually(t, "desk sees box again", seesBox)
	if code := desk.do("POST", "/v1/tasks/"+task.ID+"/continue", protocol.ContinueTaskRequest{CutOffID: got.CutOff.ID}, &task); code != 200 || task.CutOff != nil {
		t.Fatalf("go on: %d %+v", code, task)
	}
	desk.wait(task.ID, protocol.TaskIdle)
}

// TestDelegatedRemoteAgent: X shares box with amy; amy runs a task on box with the Claude Code on her own laptop (decision 0072).
func TestDelegatedRemoteAgent(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "rifttest")
	fast := "--trust-refresh=200ms"
	desk := prepareRiftd(t, b, []string{"--name", "desk", fast})
	desk.start()
	login(t, desk, base)
	box := prepareRiftd(t, b, []string{"--name", "box", fast})
	box.start()
	login(t, box, base)

	var inv protocol.InviteResponse
	if code := desk.do("POST", "/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Amy"}, &inv); code != 200 {
		t.Fatalf("invite = %d", code)
	}
	laptop := prepareRiftd(t, b, []string{"--name", "laptop", fast})
	laptop.start()
	var st protocol.LocalAccount
	if code := laptop.do("POST", "/v1/login", protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "amy's password"}, &st); code != 200 {
		t.Fatalf("amy login = %d", code)
	}
	var boxInfo, deskInfo, laptopInfo protocol.Info
	box.do("GET", "/v1/info", nil, &boxInfo)
	desk.do("GET", "/v1/info", nil, &deskInfo)
	laptop.do("GET", "/v1/info", nil, &laptopInfo)
	var users []protocol.UserSummary
	desk.do("GET", "/v1/account/server/users", nil, &users)
	j := slices.IndexFunc(users, func(u protocol.UserSummary) bool { return u.Login == "amy" })
	if j < 0 {
		t.Fatalf("users = %+v", users)
	}
	amyID := users[j].UserID
	shareDir := filepath.Join(box.home(), "Rift", "amy")
	if err := os.MkdirAll(shareDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shareDir, "CLAUDE.md"), []byte("amy 在 box 上的说明\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	shares := "/v1/account/server/devices/" + boxInfo.DeviceID + "/shares"
	if code := desk.do("PUT", shares, protocol.PutShareRequest{UserID: amyID}, nil); code != 200 {
		t.Fatalf("share = %d", code)
	}
	via := "/v1/devices/" + boxInfo.DeviceID
	eventually(t, "amy sees box", func() bool {
		var list []protocol.Device
		laptop.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, boxInfo.DeviceID)
		return ok && d.Online && !d.Mine && d.OwnerID != "" && d.OwnerID != amyID
	})

	var task protocol.Task
	if code, body := laptop.doRaw("POST", via+"/v1/tasks", protocol.CreateTaskRequest{Workdir: shareDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll,
		Prompt: "[[shadow]]", ClientMsgID: "d1", AgentDeviceID: laptopInfo.DeviceID}, &task); code != 200 {
		t.Fatalf("amy create delegated task = %d %s", code, body)
	}
	if task.CreatedBy != amyID || task.AgentDeviceID != laptopInfo.DeviceID {
		t.Fatalf("task = %+v", task)
	}
	box.wait(task.ID, protocol.TaskIdle)
	if got := lastText(eventsVia(t, laptop, via, task.ID)); got != "影子内容：amy 在 box 上的说明" {
		t.Fatalf("shadow = %q", got)
	}
	// The agent ran on amy's own laptop, as its owner: her quota, her session directory.
	if !anyFileNamed(filepath.Join(laptop.home(), ".rift", "remote-runs", "owner"), "CLAUDE.md") {
		t.Fatal("no shadow workspace on amy's laptop")
	}

	// Files land on box inside amy's share; commands stay forbidden for her on box even in the "all" mode.
	send(t, laptop, via, task.ID, `[[mcp Write {"file_path":"note.txt","content":"by amy"}]]`, "d2")
	box.wait(task.ID, protocol.TaskIdle)
	if b, err := os.ReadFile(filepath.Join(shareDir, "note.txt")); err != nil || string(b) != "by amy" {
		t.Fatalf("note.txt on box = %q %v", b, err)
	}
	send(t, laptop, via, task.ID, "[[bash touch pwned.txt]]", "d3")
	box.wait(task.ID, protocol.TaskIdle)
	if got := lastText(eventsVia(t, laptop, via, task.ID)); !strings.Contains(got, "分享给你的设备上不能运行命令") || anyFileNamed(shareDir, "pwned.txt") {
		t.Fatalf("shared bash = %q", got)
	}

	// amy may not borrow X's other device through box, and X cannot reach amy's laptop for his own tasks.
	var e protocol.ErrorResponse
	if code := laptop.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{Workdir: shareDir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "d4", AgentDeviceID: deskInfo.DeviceID}, &e); code != 403 {
		t.Fatalf("amy borrowing desk = %d %+v", code, e)
	}
	ownProj := filepath.Join(box.home(), "own")
	if err := os.Mkdir(ownProj, 0o700); err != nil {
		t.Fatal(err)
	}
	box.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: ownProj}, nil)
	if code := box.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: ownProj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "d5", AgentDeviceID: laptopInfo.DeviceID}, &e); code != 400 {
		t.Fatalf("X using amy's laptop = %d %+v", code, e)
	}

	// Revoking the share ends the delegation at once: box interrupts the task and the laptop drops the hosted run.
	send(t, laptop, via, task.ID, "[[slow]]", "d6")
	box.wait(task.ID, protocol.TaskRunning)
	if code := desk.do("DELETE", shares+"?user_id="+amyID, nil, nil); code != 200 {
		t.Fatalf("revoke = %d", code)
	}
	box.wait(task.ID, protocol.TaskInterrupted)
	logs := filepath.Join(laptop.home(), ".rift", "remote-runs", "logs")
	eventually(t, "laptop drops the hosted run", func() bool {
		entries, _ := os.ReadDir(logs)
		return len(entries) == 0
	})
}

// doRaw is do that also returns the raw body, for failure messages.
func (r *riftd) doRaw(method, path string, body, out any) (int, string) {
	r.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, "http://riftd"+path, &buf)
	resp, err := r.client.Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out)
	}
	return resp.StatusCode, string(raw)
}
