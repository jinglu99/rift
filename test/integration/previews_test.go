package integration

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

// A page served on a device opens under rift-server's own address, for the web app and for a phone's browser, until the
// login that opened it ends or the device says no (decision 0168).
func TestPreviewThroughTheServer(t *testing.T) {
	base := startRelayOnlyServer(t)
	b := buildRiftd(t, "rifttest")
	box := prepareRiftd(t, b, []string{"--name", "box", "--trust-refresh=200ms"})
	box.start()
	login(t, box, base)
	var info protocol.Info
	box.do("GET", "/v1/info", nil, &info)
	desk := prepareRiftd(t, b, []string{"--name", "desk", "--trust-refresh=200ms"})
	desk.start()
	login(t, desk, base)

	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hot" {
			c, err := websocket.Accept(w, r, nil)
			if err == nil {
				_, _, _ = c.Read(context.Background())
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<img src="/logo.png">%s %s`, r.Host, r.RequestURI)
	}))
	defer page.Close()
	port := page.Listener.Addr().(*net.TCPAddr).Port
	req := protocol.CreatePreviewRequest{DeviceID: info.DeviceID, Port: port, Path: "/a?b=1"}

	web := newBrowser(t, base)
	if code := web.do("POST", "/v1/account/server/previews", req, nil); code != 401 {
		t.Fatalf("not logged in = %d", code)
	}
	web.login(adminLogin, adminPassword)
	eventually(t, "the web app sees box", func() bool { return web.online(info.DeviceID) })
	var pv protocol.Preview
	if code := web.do("POST", "/v1/account/server/previews", req, &pv); code != 200 {
		t.Fatalf("open = %d", code)
	}
	// No cookie: in the sandbox the browser sends none, and the address alone opens it.
	get := func(path string) (int, string) {
		resp, err := http.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "same-origin") {
			t.Fatalf("%s is not confined: %q", path, csp)
		}
		return resp.StatusCode, string(body)
	}
	root := strings.TrimSuffix(pv.Path, "/a?b=1")
	code, body := get(pv.Path)
	if code != 200 || !strings.Contains(body, `src="`+root+`/logo.png"`) || !strings.Contains(body, fmt.Sprintf("localhost:%d /a?b=1", port)) {
		t.Fatalf("page = %d %s", code, body)
	}
	// rift-server's own paths are as before.
	if resp, err := http.Get(base + "/healthz"); err != nil || resp.StatusCode != 200 {
		t.Fatalf("healthz = %v %v", resp, err)
	}

	for name, bad := range map[string]struct {
		req  protocol.CreatePreviewRequest
		code int
	}{
		"nothing there":  {protocol.CreatePreviewRequest{DeviceID: info.DeviceID, Port: 1, Path: "/"}, 502},
		"unknown device": {protocol.CreatePreviewRequest{DeviceID: "d_nobody", Port: port, Path: "/"}, 404},
		"bad path":       {protocol.CreatePreviewRequest{DeviceID: info.DeviceID, Port: port, Path: "@evil.test/"}, 400},
	} {
		if code := web.do("POST", "/v1/account/server/previews", bad.req, nil); code != bad.code {
			t.Errorf("%s = %d, want %d", name, code, bad.code)
		}
	}

	// From an app: with the device's credential, through the account routes it already has.
	var fromDesk protocol.Preview
	if code := desk.do("POST", "/v1/account/server/previews", req, &fromDesk); code != 200 || fromDesk.Path == pv.Path {
		t.Fatalf("from desk = %d %+v", code, fromDesk)
	}

	ws, _, err := websocket.Dial(t.Context(), base+root+"/hot", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	if code := web.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("web logout = %d", code)
	}
	if code, body := get(root + "/"); code != 410 {
		t.Fatalf("after the web logout = %d %s", code, body)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if _, _, err := ws.Read(ctx); ctx.Err() != nil {
		t.Fatalf("the open socket outlived the login: %v", err)
	}
	desksRoot := strings.TrimSuffix(fromDesk.Path, "/a?b=1")
	if code, body := get(desksRoot + "/"); code != 200 {
		t.Fatalf("desk's own after the web logout = %d %s", code, body)
	}

	off := false
	if code := box.do("PUT", "/v1/device-settings", protocol.DeviceSettings{RemotePorts: &off}, nil); code != 200 {
		t.Fatalf("turn off = %d", code)
	}
	if code, body := get(desksRoot + "/"); code != 502 || !strings.Contains(body, "不允许从其他设备打开本机网页") {
		t.Fatalf("after it was turned off = %d %s", code, body)
	}
	on := true
	box.do("PUT", "/v1/device-settings", protocol.DeviceSettings{RemotePorts: &on}, nil)
	if code, _ := get(desksRoot + "/"); code != 200 {
		t.Fatalf("turned on again = %d", code)
	}
	if code := desk.do("POST", "/v1/logout", nil, nil); code != 200 {
		t.Fatalf("logout = %d", code)
	}
	if code, _ := get(desksRoot + "/"); code != 410 {
		t.Fatalf("after desk's logout = %d", code)
	}
}
