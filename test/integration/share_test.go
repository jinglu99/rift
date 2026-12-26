package integration

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"rift/internal/protocol"
)

// Amy, invited by the admin, uses the admin's shared server from her own laptop; revoking the share stops her.
func TestSharedDevice(t *testing.T) {
	base := startRiftServer(t)
	b := buildRiftd(t, "rifttest")
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	fast := "--trust-refresh=200ms"

	desk := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "desk", fast})
	desk.start()
	login(t, desk, base)
	box := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "box", fast})
	box.start()
	login(t, box, base)

	var inv protocol.InviteResponse
	if code := desk.do("POST", "/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Amy"}, &inv); code != 200 || inv.Link == "" {
		t.Fatalf("invite = %d %+v", code, inv)
	}
	laptop := prepareRiftd(t, b, []string{"--fake-tailnet", tn, "--name", "laptop", fast})
	laptop.start()
	var st protocol.LocalAccount
	if code := laptop.do("POST", "/v1/login", protocol.LocalLoginRequest{InviteLink: inv.Link, Login: "amy", Password: "amy's password"}, &st); code != 200 ||
		st.Account == nil || st.Account.Login != "amy" {
		t.Fatalf("amy accepts the invite = %d %+v", code, st)
	}

	var boxInfo, laptopInfo protocol.Info
	box.do("GET", "/v1/info", nil, &boxInfo)
	laptop.do("GET", "/v1/info", nil, &laptopInfo)
	boxPub := deviceKey(t, box).Public().(ed25519.PublicKey)
	laptopKey := deviceKey(t, laptop)
	boxNode := nodeIDOf(t, desk, boxInfo.DeviceID)
	laptopNode := nodeIDOf(t, laptop, laptopInfo.DeviceID)
	if got := rawRemoteTLS(t, tn, boxNode, boxPub, laptopNode, laptopKey, "GET", "/v1/info", "Rift "+savedToken(t, laptop), ""); got != 403 {
		t.Fatalf("amy reaches the box before it is shared: %d", got)
	}

	share := filepath.Join(box.home(), "Rift", "amy")
	own := filepath.Join(box.home(), "proj")
	for _, d := range []string{share, own} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if code := box.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: own}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var ownerTask protocol.Task
	if code := box.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: own, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "o1"}, &ownerTask); code != 200 {
		t.Fatalf("owner task: %d", code)
	}
	box.wait(ownerTask.ID, protocol.TaskIdle)

	var devs []protocol.AccountDevice
	desk.do("GET", "/v1/account/server/devices", nil, &devs)
	i := slices.IndexFunc(devs, func(d protocol.AccountDevice) bool { return d.Name == "box" })
	var users []protocol.UserSummary
	desk.do("GET", "/v1/account/server/users", nil, &users)
	j := slices.IndexFunc(users, func(u protocol.UserSummary) bool { return u.Login == "amy" })
	if i < 0 || j < 0 {
		t.Fatalf("devices %+v users %+v", devs, users)
	}
	shares := "/v1/account/server/devices/" + devs[i].DeviceID + "/shares"
	if code := desk.do("PUT", shares, protocol.PutShareRequest{UserID: users[j].UserID}, nil); code != 200 {
		t.Fatalf("share = %d", code)
	}

	via := "/v1/devices/" + boxInfo.DeviceID
	eventually(t, "amy sees the shared box", func() bool {
		var list []protocol.Device
		laptop.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, boxInfo.DeviceID)
		return ok && d.Online && !d.Mine && d.OwnerName != ""
	})
	var info protocol.Info
	eventually(t, "the box trusts amy", func() bool {
		return laptop.do("GET", via+"/v1/info", nil, &info) == 200
	})
	if !slices.Equal(info.Workdirs, []string{share}) {
		t.Fatalf("amy's view of the box workdirs = %v, want only %s", info.Workdirs, share)
	}
	// Where the box sits on its own network is its owner's business: Amy gets none of its interface addresses (decision 0121).
	if slices.ContainsFunc(info.Addresses, func(a protocol.DeviceAddress) bool { return a.Kind == protocol.AddressLAN }) {
		t.Fatalf("amy sees where the box sits on its network: %+v", info.Addresses)
	}
	if len(boxInfo.Addresses) == 0 {
		t.Log("this machine has no IPv4 interface address, so there was nothing to hide from amy")
	}

	create := func(dir, prompt, cid string) (protocol.Task, int) {
		var task protocol.Task
		code := laptop.do("POST", via+"/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: cid}, &task)
		return task, code
	}
	if _, code := create(own, "hi", "a1"); code != 400 {
		t.Fatalf("amy creates in the owner's directory = %d, want 400", code)
	}
	amys, code := create(share, "[[slow]]", "a2")
	if code != 200 || amys.CreatedBy != users[j].UserID {
		t.Fatalf("amy creates in her directory = %d %+v", code, amys)
	}
	var list []protocol.Task
	if laptop.do("GET", via+"/v1/tasks", nil, &list); len(list) != 1 || list[0].ID != amys.ID {
		t.Fatalf("amy's task list on the box = %+v", list)
	}
	if code := laptop.do("GET", via+"/v1/tasks/"+ownerTask.ID+"/events", nil, nil); code != 404 {
		t.Fatalf("amy reads the owner's task = %d, want 404", code)
	}
	if code := laptop.do("GET", via+"/v1/todos", nil, nil); code != 403 {
		t.Fatalf("amy reads the owner's board = %d, want 403", code)
	}
	if box.do("GET", "/v1/tasks", nil, &list); len(list) != 2 {
		t.Fatalf("owner's task list = %+v", list)
	}
	if code := box.do("GET", "/v1/tasks/"+amys.ID+"/events", nil, nil); code != 403 {
		t.Fatalf("owner reads amy's events = %d, want 403", code)
	}

	// Revoking the share interrupts Amy's running task and shuts her out.
	if code := desk.do("DELETE", shares+"?user_id="+users[j].UserID, nil, nil); code != 200 {
		t.Fatalf("revoke = %d", code)
	}
	box.wait(amys.ID, protocol.TaskInterrupted)
	eventually(t, "amy is refused after the revoke", func() bool {
		return rawRemoteTLS(t, tn, boxNode, boxPub, laptopNode, laptopKey, "GET", "/v1/tasks", "Rift "+savedToken(t, laptop), "") == 403
	})
}
