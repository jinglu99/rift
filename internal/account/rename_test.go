package account

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/server/servertest"
)

// A rename rift-server accepted reaches the directory at once and asks for a refresh; a refused one does neither (decision 0109).
func TestForwardRenameNotifiesTheDirectory(t *testing.T) {
	r := newRig(t)
	var renamed []string
	r.opt.Renamed = func(deviceID, name string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		renamed = append(renamed, deviceID+"="+name)
	}
	m := r.open(t)
	ctx := context.Background()
	if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	sess := m.Session()
	other := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)

	do := func(method, rest string, req any) (int, string, protocol.AccountDevice) {
		t.Helper()
		body := ""
		if req != nil {
			b, _ := json.Marshal(req)
			body = string(b)
		}
		hreq := httptest.NewRequest(method, "/v1/account/server/"+rest, strings.NewReader(body))
		hreq.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		m.Forward(rec, hreq, rest)
		var dev protocol.AccountDevice
		_ = json.Unmarshal(rec.Body.Bytes(), &dev)
		return rec.Code, rec.Body.String(), dev
	}

	code, _, dev := do(http.MethodPatch, "devices/"+other.DeviceID, protocol.RenameDeviceRequest{Name: "家里的 4090"})
	if code != http.StatusOK || dev.DeviceID != other.DeviceID || dev.Name != "家里的 4090" {
		t.Fatalf("rename = %d %+v", code, dev)
	}
	if len(renamed) != 1 || renamed[0] != other.DeviceID+"=家里的 4090" {
		t.Fatalf("renamed hook = %v", renamed)
	}
	select {
	case <-sess.Changes():
	default:
		t.Fatal("no refresh asked for after a rename")
	}

	// rift-server's own refusal comes back unchanged and is not a rename.
	code, body, _ := do(http.MethodPatch, "devices/"+other.DeviceID, protocol.RenameDeviceRequest{Name: "mac"})
	if code != http.StatusConflict || !strings.Contains(body, "已经有一台设备叫这个名字") {
		t.Fatalf("duplicate name = %d %s", code, body)
	}
	if code, _, _ = do(http.MethodGet, "devices", nil); code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if len(renamed) != 1 {
		t.Fatalf("a refusal or a read counted as a rename: %v", renamed)
	}
	select {
	case <-sess.Changes():
		t.Fatal("a refresh was asked for without a rename")
	default:
	}
}

// A rename that cannot reach rift-server is worded for the user and tells the directory nothing.
func TestForwardRenameUnreachable(t *testing.T) {
	r := newRig(t)
	called := false
	r.opt.Renamed = func(string, string) { called = true }
	m := r.open(t)
	if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
		t.Fatal(err)
	}
	other := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
	r.srv.HTTP.Close()

	rec := httptest.NewRecorder()
	m.Forward(rec, httptest.NewRequest(http.MethodPatch, "/v1/account/server/devices/"+other.DeviceID,
		strings.NewReader(`{"name":"家里的 4090"}`)), "devices/"+other.DeviceID)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "服务端暂时连不上") {
		t.Fatalf("unreachable = %d %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("an unreachable rename counted as done")
	}
}
