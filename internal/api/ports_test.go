package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/portmap"
	"rift/internal/protocol"
)

func asCaller(p auth.Principal, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), p)))
	})
}

func TestPortConnectIsForTheOwnerAndCanBeTurnedOff(t *testing.T) {
	page := httptest.NewServer(http.NotFoundHandler())
	defer page.Close()
	port := page.Listener.Addr().(*net.TCPAddr).Port
	settings := &fakeSettings{}
	host := portmap.NewHost(func(p int) bool { return p == 17443 })
	defer host.CloseAll()
	svc := Services{Remote: true, DeviceSettings: settings, Ports: host}
	try := func(svc Services, p auth.Principal, port any) (int, string) {
		t.Helper()
		srv := httptest.NewServer(asCaller(p, Handler(infoOnly, svc)))
		defer srv.Close()
		ws, resp, err := websocket.Dial(t.Context(), fmt.Sprintf("%s/v1/ports/%v/connect", srv.URL, port), nil)
		if err == nil {
			_ = ws.CloseNow()
			return resp.StatusCode, ""
		}
		if resp == nil {
			t.Fatal(err)
		}
		var e protocol.ErrorResponse
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return resp.StatusCode, e.Error
	}
	owner := auth.Principal{UserID: "u", Owner: true, Device: "d"}
	if code, msg := try(svc, owner, port); code != http.StatusSwitchingProtocols {
		t.Fatalf("owner = %d %q", code, msg)
	}
	for name, p := range map[string]auth.Principal{
		"shared":    {UserID: "u_guest", Device: "d2", Workdirs: []string{"/w"}},
		"delegated": {UserID: "u", Owner: true, Device: "d", Delegated: true},
	} {
		if code, msg := try(svc, p, port); code != http.StatusForbidden || msg != portsNotYours {
			t.Errorf("%s = %d %q", name, code, msg)
		}
	}
	for _, c := range []struct {
		port any
		code int
	}{{17443, 403}, {"x", 400}, {0, 400}, {99999, 400}} {
		if code, _ := try(svc, owner, c.port); code != c.code {
			t.Errorf("port %v = %d, want %d", c.port, code, c.code)
		}
	}
	off := false
	settings.cur.RemotePorts = &off
	if code, msg := try(svc, owner, port); code != http.StatusForbidden || msg != remotePortsOff {
		t.Fatalf("turned off = %d %q", code, msg)
	}
	settings.cur.RemotePorts = nil
	svc.Remote = false
	if code, _ := try(svc, owner, port); code != http.StatusNotFound {
		t.Fatalf("on the local socket = %d", code)
	}
}

// The web gateway and a desktop's forwarding use the same list; neither may reach a port through it.
func TestPortsAreNotForwarded(t *testing.T) {
	dir := devices.NewDirectory(nil)
	h := http.NewServeMux()
	h.Handle("/v1/devices/{id}/{rest...}", devices.Proxy(dir, http.DefaultTransport, nil))
	for _, p := range []string{"ports/3000/connect", "port-maps"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/devices/box/v1/"+p, nil))
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "不支持转发") {
			t.Errorf("%s = %d %s", p, rec.Code, rec.Body)
		}
	}
}

func TestPortMapsOnlyHere(t *testing.T) {
	m := portmap.NewMapper()
	defer m.CloseAll()
	reach := PortReach{}
	svc := Services{PortMaps: m, PortReach: func() PortReach { return reach }}
	post := func(svc Services, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		asCaller(auth.Principal{Owner: true, Local: true}, Handler(infoOnly, svc)).ServeHTTP(rec, httptest.NewRequest("POST", "/v1/port-maps", strings.NewReader(body)))
		return rec
	}
	if rec := post(svc, `{"device_id":"box","port":3000}`); rec.Code != http.StatusConflict {
		t.Fatalf("logged out = %d", rec.Code)
	}
	reach = PortReach{Devices: devices.NewDirectory(nil), Dial: func(context.Context, string, int) (*websocket.Conn, error) {
		t.Error("dialed a device that is not in the list")
		return nil, context.Canceled
	}}
	if rec := post(svc, `{"device_id":"box","port":3000}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown device = %d", rec.Code)
	}
	if rec := post(svc, `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d", rec.Code)
	}
	svc.Remote = true
	if rec := post(svc, `{"device_id":"box","port":3000}`); rec.Code != http.StatusNotFound {
		t.Fatalf("from another device = %d", rec.Code)
	}
	for _, c := range [][2]string{{"GET", "/v1/port-maps"}, {"DELETE", "/v1/port-maps/abc"}} {
		rec := httptest.NewRecorder()
		asCaller(auth.Principal{Owner: true}, Handler(infoOnly, svc)).ServeHTTP(rec, httptest.NewRequest(c[0], c[1], nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s from another device = %d", c[0], rec.Code)
		}
	}
}

func TestPortsOpenedToPeople(t *testing.T) {
	page := httptest.NewServer(http.NotFoundHandler())
	defer page.Close()
	port := page.Listener.Addr().(*net.TCPAddr).Port
	grants, err := portmap.OpenGrants(filepath.Join(t.TempDir(), "g.json"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	host := portmap.NewHost(nil)
	defer host.CloseAll()
	svc := Services{Remote: true, Ports: host, PortGrants: grants, DeviceSettings: &fakeSettings{},
		SharedWith: func() map[string]string { return map[string]string{"u_amy": "Amy", "u_bo": "Bo"} }}
	owner := auth.Principal{UserID: "u", Owner: true, Device: "d"}
	amy := auth.Principal{UserID: "u_amy", Device: "d_amy", Workdirs: []string{"/w"}}
	bo := auth.Principal{UserID: "u_bo", Device: "d_bo", Workdirs: []string{"/w"}}
	call := func(p auth.Principal, method, path, body string) (int, protocol.PortGrants) {
		rec := httptest.NewRecorder()
		asCaller(p, Handler(infoOnly, svc)).ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		var g protocol.PortGrants
		_ = json.Unmarshal(rec.Body.Bytes(), &g)
		return rec.Code, g
	}
	srvOf := func(p auth.Principal) string {
		srv := httptest.NewServer(asCaller(p, Handler(infoOnly, svc)))
		t.Cleanup(func() { host.CloseAll(); srv.Close() })
		return fmt.Sprintf("%s/v1/ports/%d/connect", srv.URL, port)
	}
	status := func(p auth.Principal) (*websocket.Conn, int) {
		ws, resp, err := websocket.Dial(t.Context(), srvOf(p), nil)
		if resp == nil {
			t.Fatal(err)
		}
		return ws, resp.StatusCode
	}

	if _, code := status(amy); code != 403 {
		t.Fatalf("before = %d", code)
	}
	// Empty lists, never null: the apps go through them as they are.
	for want, p := range map[string]auth.Principal{
		`{"grants":[],"people":[{"user_id":"u_amy","name":"Amy"},{"user_id":"u_bo","name":"Bo"}]}`: owner,
		`{"grants":[]}`: amy,
	} {
		rec := httptest.NewRecorder()
		asCaller(p, Handler(infoOnly, svc)).ServeHTTP(rec, httptest.NewRequest("GET", "/v1/port-grants", nil))
		if got := strings.TrimSpace(rec.Body.String()); got != want {
			t.Fatalf("nothing opened yet = %s, want %s", got, want)
		}
	}
	put := fmt.Sprintf(`{"port":%d,"user_id":"u_amy"}`, port)
	for _, p := range []auth.Principal{amy, {UserID: "u", Owner: true, Device: "d", Delegated: true}} {
		if code, _ := call(p, "PUT", "/v1/port-grants", put); code != 403 {
			t.Fatalf("%+v opened a port: %d", p, code)
		}
	}
	for _, bad := range []string{`{"port":3000,"user_id":"u_stranger"}`, `{"port":0,"user_id":"u_amy"}`, `{`} {
		if code, _ := call(owner, "PUT", "/v1/port-grants", bad); code != 400 {
			t.Errorf("%s = %d", bad, code)
		}
	}
	code, g := call(owner, "PUT", "/v1/port-grants", put)
	if code != 200 || len(g.Grants) != 1 || g.Grants[0].UserName != "Amy" || len(g.People) != 2 || g.People[0].Name != "Amy" {
		t.Fatalf("open = %d %+v", code, g)
	}
	ws, code := status(amy)
	if code != 101 {
		t.Fatalf("amy = %d", code)
	}
	if _, code := status(bo); code != 403 {
		t.Fatalf("bo = %d", code)
	}
	if _, g := call(amy, "GET", "/v1/port-grants", ""); len(g.Grants) != 1 || g.People != nil {
		t.Fatalf("amy sees %+v", g)
	}
	if _, g := call(bo, "GET", "/v1/port-grants", ""); len(g.Grants) != 0 || g.People != nil {
		t.Fatalf("bo sees %+v", g)
	}
	drop := fmt.Sprintf("/v1/port-grants/%d/u_amy", port)
	if code, _ := call(amy, "DELETE", drop, ""); code != 403 {
		t.Fatalf("amy's delete = %d", code)
	}
	if code, g := call(owner, "DELETE", drop, ""); code != 200 || len(g.Grants) != 0 {
		t.Fatalf("take back = %d %+v", code, g)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("amy's connection went on: %v", err)
	}
	if _, code := status(amy); code != 403 {
		t.Fatalf("afterwards = %d", code)
	}
}
