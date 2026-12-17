package integration

import (
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestRenameDevice: desk (A) renames box (B) over its local socket. A's list shows the new name at once and keeps it
// while B still calls itself by its hostname; B takes the name from rift-server on its next refresh and after a
// restart, and falls back to --name only once it is logged out (decision 0109).
func TestRenameDevice(t *testing.T) {
	b := buildRiftd(t, "rifttest")
	base := startRelayOnlyServer(t)
	a := prepareRiftd(t, b, []string{"--name", "desk", "--trust-refresh=200ms"})
	a.start()
	login(t, a, base)
	// B hardly ever refreshes, so it keeps reporting its hostname until it is restarted.
	bd := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=10m"})
	bd.start()
	login(t, bd, base)
	var aInfo, bInfo protocol.Info
	a.do("GET", "/v1/info", nil, &aInfo)
	bd.do("GET", "/v1/info", nil, &bInfo)
	eventually(t, "A sees B online", func() bool {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, ok := device(list, bInfo.DeviceID)
		return ok && d.Online && d.Info.Name == "box"
	})

	var got protocol.AccountDevice
	if code := a.do("PATCH", "/v1/account/server/devices/"+bInfo.DeviceID, protocol.RenameDeviceRequest{Name: "家里的 4090"}, &got); code != 200 || got.Name != "家里的 4090" {
		t.Fatalf("rename B from A = %d %+v", code, got)
	}
	nameOnA := func() (string, bool) {
		var list []protocol.Device
		a.do("GET", "/v1/devices", nil, &list)
		d, _ := device(list, bInfo.DeviceID)
		return d.Info.Name, d.Online
	}
	if name, _ := nameOnA(); name != "家里的 4090" {
		t.Fatalf("A's list right after the rename = %q", name)
	}

	// B still says "box" about itself; A's refreshes must not take it back.
	time.Sleep(800 * time.Millisecond)
	var bReported protocol.Info
	if code := a.do("GET", "/v1/devices/"+bInfo.DeviceID+"/v1/info", nil, &bReported); code != 200 || bReported.Name != "box" {
		t.Fatalf("B's own /v1/info before its refresh = %d %+v", code, bReported)
	}
	if name, online := nameOnA(); name != "家里的 4090" || !online {
		t.Fatalf("A's list after refreshing against B's hostname = %q online=%v", name, online)
	}

	// A restart is a refresh: B now reports the name rift-server has, and keeps it.
	bd.kill()
	bd.start()
	eventually(t, "B reports its new name", func() bool {
		var info protocol.Info
		bd.do("GET", "/v1/info", nil, &info)
		return info.Name == "家里的 4090"
	})

	// A renames itself and hears about it the same way.
	if code := a.do("PATCH", "/v1/account/server/devices/"+aInfo.DeviceID, protocol.RenameDeviceRequest{Name: "办公桌"}, &got); code != 200 || got.Name != "办公桌" {
		t.Fatalf("rename A from A = %d %+v", code, got)
	}
	eventually(t, "A reports its new name", func() bool {
		var info protocol.Info
		a.do("GET", "/v1/info", nil, &info)
		return info.Name == "办公桌"
	})

	// rift-server's refusal comes back to the caller.
	if code := a.do("PATCH", "/v1/account/server/devices/"+bInfo.DeviceID, protocol.RenameDeviceRequest{Name: "办公桌"}, nil); code != 409 {
		t.Fatalf("duplicate name = %d", code)
	}

	// Logged out, B is not on rift-server's list and goes back to --name.
	if code := bd.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("logout B = %d", code)
	}
	eventually(t, "B falls back to --name", func() bool {
		var info protocol.Info
		bd.do("GET", "/v1/info", nil, &info)
		return info.Name == "box"
	})
}
