package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// patchDevice sends PATCH /v1/devices/{id} with a device credential and returns the status and body.
func patchDevice(t *testing.T, srv *httptest.Server, cred, id, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPatch, srv.URL+"/v1/devices/"+id, bytes.NewBufferString(body))
	req.Header.Set("Authorization", "Bearer "+cred)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.String()
}

func deviceNamed(t *testing.T, r *providerRig, id string) protocol.AccountDevice {
	t.Helper()
	list, err := r.s.Devices(context.Background(), r.mac.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list, func(d protocol.AccountDevice) bool { return d.DeviceID == id })
	if i < 0 {
		t.Fatalf("device %s is not in the account: %+v", id, list)
	}
	return list[i]
}

func TestRenameDevice(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	id := r.box.DeviceID
	st, body := patchDevice(t, srv, r.mac.DeviceCredential, id, `{"name":"  家里的 4090  "}`)
	if st != http.StatusOK {
		t.Fatalf("rename = %d %s", st, body)
	}
	var got protocol.AccountDevice
	if err := json.Unmarshal([]byte(body), &got); err != nil || got.DeviceID != id || got.Name != "家里的 4090" || got.Kind != protocol.KindServer {
		t.Fatalf("renamed = %s (%v)", body, err)
	}
	if d := deviceNamed(t, r, id); d.Name != "家里的 4090" {
		t.Fatalf("listed as %q", d.Name)
	}
	// Registering again with its hostname keeps the custom name and still updates the platform.
	if err := r.s.Register(ctx, r.box.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nBox", Name: "ip-10-0-3-17", Platform: "linux/amd64"}); err != nil {
		t.Fatal(err)
	}
	if d := deviceNamed(t, r, id); d.Name != "家里的 4090" || d.Platform != "linux/amd64" {
		t.Fatalf("after register = %+v", d)
	}
	// A device nobody renamed still follows its hostname.
	if err := r.s.Register(ctx, r.mac.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: "nMac", Name: "新主机名", Platform: "darwin/arm64"}); err != nil {
		t.Fatal(err)
	}
	if d := deviceNamed(t, r, r.mac.DeviceID); d.Name != "新主机名" {
		t.Fatalf("mac = %+v", d)
	}
	// The old name is free again: the rig logs box in as "my server".
	if st, body := patchDevice(t, srv, r.mac.DeviceCredential, r.phone.DeviceID, `{"name":"my server"}`); st != http.StatusOK {
		t.Fatalf("take the released name = %d %s", st, body)
	}
}

func TestRenameDeviceRefused(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	mac, box := r.mac.DeviceCredential, r.box.DeviceID
	cases := []struct {
		name, cred, id, body string
		status               int
	}{
		{"blank", mac, box, `{"name":"   "}`, http.StatusBadRequest},
		{"41 characters", mac, box, `{"name":"` + strings.Repeat("字", 41) + `"}`, http.StatusBadRequest},
		{"control character", mac, box, `{"name":"a\u0000b"}`, http.StatusBadRequest},
		{"line break inside", mac, box, `{"name":"a\nb"}`, http.StatusBadRequest},
		{"duplicate in another case", mac, box, `{"name":"MY COMPUTER"}`, http.StatusConflict},
		{"shared but not mine", r.laptop.DeviceCredential, box, `{"name":"别人的"}`, http.StatusNotFound},
		{"no credential", "", box, `{"name":"x"}`, http.StatusUnauthorized},
		{"unknown field", mac, box, `{"name":"x","owner":"y"}`, http.StatusBadRequest},
		{"no such device", mac, "d_nope", `{"name":"x"}`, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if st, body := patchDevice(t, srv, tc.cred, tc.id, tc.body); st != tc.status {
				t.Fatalf("status = %d %s, want %d", st, body, tc.status)
			}
		})
	}
	if d := deviceNamed(t, r, box); d.Name != "my server" {
		t.Fatalf("a refused rename changed the name to %q", d.Name)
	}
	// Forty characters are allowed.
	if st, body := patchDevice(t, srv, mac, box, `{"name":"`+strings.Repeat("字", 40)+`"}`); st != http.StatusOK {
		t.Fatalf("40 characters = %d %s", st, body)
	}
	// A removed device cannot be renamed.
	if err := r.s.RemoveDevice(ctx, mac, box); err != nil {
		t.Fatal(err)
	}
	if st, _ := patchDevice(t, srv, mac, box, `{"name":"x"}`); st != http.StatusNotFound {
		t.Fatalf("removed device = %d, want 404", st)
	}
}

func TestWebRenameDevice(t *testing.T) {
	r := newProviderRig(t)
	_, newClient := r.web(t)
	c := newClient()
	c.login("admin", adminPass)
	path := "/web/api/v1/account/server/devices/" + r.box.DeviceID
	st, body, _ := c.do(http.MethodPatch, path, protocol.RenameDeviceRequest{Name: "网页改的"})
	if st != http.StatusOK || !strings.Contains(body, `"name":"网页改的"`) {
		t.Fatalf("web rename = %d %s", st, body)
	}
	if d := deviceNamed(t, r, r.box.DeviceID); d.Name != "网页改的" {
		t.Fatalf("listed as %q", d.Name)
	}
	// mom has box shared with her, but it is not hers to rename.
	mom := newClient()
	mom.login("mom", "longenough")
	if st, _, _ := mom.do(http.MethodPatch, path, protocol.RenameDeviceRequest{Name: "妈妈改的"}); st != http.StatusNotFound {
		t.Fatalf("shared user rename = %d, want 404", st)
	}
	if st, _, _ := mom.do(http.MethodPatch, "/web/api/v1/account/server/devices", protocol.RenameDeviceRequest{Name: "x"}); st != http.StatusNotFound {
		t.Fatalf("PATCH devices = %d, want 404 (not forwardable)", st)
	}
}
