package integration

import (
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// startRelayOnlyServer runs rift-server with no Tailscale OAuth credentials at all (decision 0047).
// startRelayOnlyServer runs a rift-server without tailnet and returns the base URL of one started fresh.
func startRelayOnlyServer(t *testing.T) string {
	t.Helper()
	base, _, _ := startRelayOnlyServerDir(t)
	return base
}

// startRelayOnlyServerDir is startRelayOnlyServer for a test that also needs the server's files and what it logged.
func startRelayOnlyServerDir(t *testing.T) (base, data string, logged *lockedBuffer) {
	t.Helper()
	// Strip any TS_OAUTH_* env vars from parent environment to prove zero Tailscale dependency.
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "TS_OAUTH_") && !strings.HasPrefix(kv, "TS_API_URL=") {
			env = append(env, kv)
		}
	}
	return startReleaseServer(t, env)
}

// startReleaseServer runs the rift-server people run, with env as its environment.
func startReleaseServer(t *testing.T, env []string) (base, data string, logged *lockedBuffer) {
	t.Helper()
	bin := buildVersioned(t, "rift/cmd/rift-server", "rift-server")
	data = t.TempDir()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	base = "http://" + addr

	initCmd := exec.Command(bin, "init", "--admin", adminLogin, "--data-dir", data, "--public-url", base)
	initCmd.Stdin = strings.NewReader(adminPassword + "\n" + adminPassword + "\n")
	initCmd.Env = append(os.Environ(), testIters)
	if out, err := initCmd.CombinedOutput(); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "serve", "--addr", addr, "--data-dir", data, "--public-url", base)
	cmd.Env = append(slices.Clone(env), testIters)
	logged = &lockedBuffer{}
	cmd.Stdout, cmd.Stderr = logged, logged
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	eventually(t, "relay-only rift-server answers", func() bool {
		resp, err := http.Get(base + "/healthz")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 200
	})
	return base, data, logged
}

func TestPureRelayServerAndTwoDevices(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "rifttest")
	fast := "--trust-refresh=200ms"

	// Neither riftd gets --fake-tailnet; all peer traffic goes through rift-server's relay in TLS 1.3.
	a := prepareRiftd(t, b, []string{"--name", "desk", fast})
	a.start()
	stA := login(t, a, base)
	if stA.Tailnet || stA.ServerTailnet || !stA.ServerRelay {
		t.Fatalf("A account = %+v", stA)
	}

	bd := prepareRiftd(t, b, []string{"--name", "box", fast})
	bd.start()
	stB := login(t, bd, base)
	if stB.Tailnet || stB.ServerTailnet || !stB.ServerRelay {
		t.Fatalf("B account = %+v", stB)
	}

	var bInfo protocol.Info
	bd.do("GET", "/v1/info", nil, &bInfo)

	eventually(t, "A sees B online over server relay", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Path == protocol.PathServerRelay && d.Info.Name == "box"
	})

	workdir := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir on B: %d", code)
	}

	viaA := "/v1/devices/" + bInfo.DeviceID
	stream, cancel := sse(t, a, viaA+"/v1/events")
	defer cancel()

	var task protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks", protocol.CreateTaskRequest{
		Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[bash go test ./...]]", ClientMsgID: "r1",
	}, &task); code != 200 {
		t.Fatalf("create task via relay: %d", code)
	}
	bd.wait(task.ID, protocol.TaskWaiting)
	var evs []protocol.Event
	if code := a.do("GET", viaA+"/v1/tasks/"+task.ID+"/events", nil, &evs); code != 200 {
		t.Fatalf("events via relay: %d", code)
	}
	rid := lastOf(evs, protocol.EventPermissionRequest).RequestID
	if code := a.do("POST", viaA+"/v1/tasks/"+task.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve via relay: %d", code)
	}
	waitLine(t, stream, `"type":"permission_resolved"`)
	bd.wait(task.ID, protocol.TaskIdle)

	// Kill B and restart it: saved device.key + relay reconnect brings it back online.
	bd.kill()
	eventually(t, "A sees B offline after kill", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && !d.Online
	})
	bd.start()
	eventually(t, "A sees B online over relay after restart", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Path == protocol.PathServerRelay
	})
}

func TestTailnetFailoverToRelayAndDirectToggle(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	fast := "--trust-refresh=200ms"

	a := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk", fast})
	a.start()
	login(t, a, base)
	bd := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box", fast})
	bd.start()
	login(t, bd, base)

	var bInfo protocol.Info
	bd.do("GET", "/v1/info", nil, &bInfo)

	eventually(t, "A connects to B over direct tailnet", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Path == protocol.PathDirect
	})

	workdir := filepath.Join(bd.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bd.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir on B: %d", code)
	}

	// Simulate tailnet path failure; traffic should seamlessly fail over to server relay.
	blockFile := filepath.Join(tn, "blocked")
	if err := os.WriteFile(blockFile, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	viaA := "/v1/devices/" + bInfo.DeviceID
	var task protocol.Task
	if code := a.do("POST", viaA+"/v1/tasks", protocol.CreateTaskRequest{
		Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hello failover", ClientMsgID: "f1",
	}, &task); code != 200 {
		t.Fatalf("create task during tailnet outage: %d", code)
	}
	bd.wait(task.ID, protocol.TaskIdle)
	eventually(t, "A reports B on server_relay during tailnet outage", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Path == protocol.PathServerRelay
	})

	// Unblock tailnet and test the user-facing try_direct toggle off -> on.
	if err := os.Remove(blockFile); err != nil {
		t.Fatal(err)
	}
	var acc protocol.LocalAccount
	if code := a.do("PUT", "/v1/account/direct", protocol.SetDirectRequest{TryDirect: false}, &acc); code != 200 || acc.Tailnet || acc.TryDirect {
		t.Fatalf("direct off = %d %+v", code, acc)
	}
	if code := a.do("PUT", "/v1/account/direct", protocol.SetDirectRequest{TryDirect: true}, &acc); code != 200 || !acc.Tailnet || !acc.TryDirect {
		t.Fatalf("direct on = %d %+v", code, acc)
	}
	// On a busy machine the relay can win the first dial, and then direct is not tried again for 30 seconds.
	patiently(t, "A switches B back to direct after re-enabling try_direct", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Path == protocol.PathDirect
	})
}

func TestShareRevokeOverPureRelay(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "rifttest")
	// Use a long trust-refresh on box so revocation MUST come from the immediate relay trust_changed push!
	desk := prepareRiftd(t, b, []string{"--name", "desk", "--trust-refresh=200ms"})
	desk.start()
	login(t, desk, base)
	box := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=10m"})
	box.start()
	login(t, box, base)

	var inv protocol.InviteResponse
	if code := desk.do("POST", "/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Amy"}, &inv); code != 200 || inv.Link == "" {
		t.Fatalf("invite = %d %+v", code, inv)
	}
	laptop := prepareRiftd(t, b, []string{"--name", "laptop", "--trust-refresh=200ms"})
	laptop.start()
	var st protocol.LocalAccount
	if code := laptop.do("POST", "/v1/login", protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "amy's password"}, &st); code != 200 {
		t.Fatalf("amy login = %d", code)
	}

	shareDir := filepath.Join(box.home(), "Rift", "amy")
	if err := os.MkdirAll(shareDir, 0o700); err != nil {
		t.Fatal(err)
	}
	var boxInfo protocol.Info
	box.do("GET", "/v1/info", nil, &boxInfo)
	var users []protocol.UserSummary
	desk.do("GET", "/v1/account/server/users", nil, &users)
	j := slices.IndexFunc(users, func(u protocol.UserSummary) bool { return u.Login == "amy" })
	if j < 0 {
		t.Fatalf("amy not in users: %+v", users)
	}
	shares := "/v1/account/server/devices/" + boxInfo.DeviceID + "/shares"
	if code := desk.do("PUT", shares, protocol.PutShareRequest{UserID: users[j].UserID}, nil); code != 200 {
		t.Fatalf("share = %d", code)
	}

	via := "/v1/devices/" + boxInfo.DeviceID
	eventually(t, "amy sees box online over pure relay", func() bool {
		var list []protocol.Device
		laptop.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, boxInfo.DeviceID)
		return ok && d.Online && d.Path == protocol.PathServerRelay
	})

	var amys protocol.Task
	if code := laptop.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{
		Workdir: shareDir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[slow]]", ClientMsgID: "sr1",
	}, &amys); code != 200 {
		t.Fatalf("amy create task over relay = %d", code)
	}

	// Revoking share kicks relay streams and pushes trust_changed -> box immediately interrupts Amy's task.
	if code := desk.do("DELETE", shares+"?user_id="+users[j].UserID, nil, nil); code != 200 {
		t.Fatalf("revoke = %d", code)
	}
	box.wait(amys.ID, protocol.TaskInterrupted)
}

// Logging out and in again on one device leaves it the device it was, and the others deal with it at once: the released
// build reads the trust snapshot only every minute, so this also shows that the server tells them (decision 0159).
func TestLoginAgainIsTheSameDeviceForTheOthers(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "")
	desk := prepareRiftd(t, b, []string{"--name", "desk"})
	desk.start()
	deskID := login(t, desk, base).DeviceID
	box := prepareRiftd(t, b, []string{"--name", "box"})
	box.start()
	boxID := login(t, box, base).DeviceID
	reach := func(from *riftd, id, name string) func() bool {
		return func() bool {
			var info protocol.Info
			return from.do("GET", "/v1/devices/"+id+"/v1/info", nil, &info) == 200 && info.Name == name
		}
	}
	eventually(t, "box reaches desk", reach(box, deskID, "desk"))
	if code := desk.do("PATCH", "/v1/account/server/devices/"+boxID, protocol.RenameDeviceRequest{Name: "Work"}, nil); code != 200 {
		t.Fatalf("rename = %d", code)
	}

	if code := box.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("logout = %d", code)
	}
	var devs []protocol.AccountDevice
	if desk.do("GET", "/v1/account/server/devices", nil, &devs); len(devs) != 1 {
		t.Fatalf("devices while box is logged out = %+v", devs)
	}
	if got := login(t, box, base).DeviceID; got != boxID {
		t.Fatalf("box is now %s, was %s", got, boxID)
	}
	if desk.do("GET", "/v1/account/server/devices", nil, &devs); len(devs) != 2 || devs[1].Name != "Work" {
		t.Fatalf("devices after the login = %+v", devs)
	}
	eventually(t, "box reaches desk again", reach(box, deskID, "desk"))
	// desk lists devices every minute; a restart does it now, and keeps the key it remembers for box.
	desk.kill()
	desk.start()
	eventually(t, "desk reaches box again", reach(desk, boxID, "Work"))
}
