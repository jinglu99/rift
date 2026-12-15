//go:build rifttest

package mobilenode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/servertest"
	"rift/internal/tailnet"
	"rift/internal/tailnet/fake"
)

// noListen records any attempt to listen on the tailnet; the phone must never accept tailnet connections.
type noListen struct {
	*fake.Network
	listens atomic.Int32
}

func (n *noListen) Listen(int) (net.Listener, error) {
	n.listens.Add(1)
	return nil, errors.New("phone must not listen on the tailnet")
}

var _ tailnet.Network = (*noListen)(nil)

type rig struct {
	srv     *servertest.Rig
	tailnet string
	desktop string
	auth    chan string
}

// newRig runs a real rift-server and a desktop riftd stand-in that reports the Authorization it receives.
func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	srv := servertest.New(t)
	// macOS caps unix socket paths at 104 bytes, too short for t.TempDir().
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	r := &rig{srv: srv, tailnet: tn, auth: make(chan string, 16)}

	login := srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindComputer)
	nw := fake.New(r.tailnet, t.TempDir())
	if err := nw.Up(ctx, login.AuthKey, "mac"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nw.Close() })
	r.desktop = nw.Self().NodeID
	if err := srv.Server.Register(ctx, login.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: r.desktop}); err != nil {
		t.Fatal(err)
	}
	ln, err := nw.Listen(protocol.Port)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.Info{Name: "mac", Platform: "darwin/arm64", Protocol: protocol.Version})
	})
	mux.HandleFunc("GET /v1/tasks", func(w http.ResponseWriter, req *http.Request) {
		r.auth <- req.Header.Get("Authorization")
		_, _ = io.WriteString(w, "[]")
	})
	desk := &http.Server{Handler: mux}
	go func() { _ = desk.Serve(ln) }()
	t.Cleanup(func() { desk.Close() })
	return r
}

func (r *rig) phone(dataDir string) (*noListen, Options) {
	nw := &noListen{Network: fake.New(r.tailnet, dataDir+"/ts")}
	return nw, Options{DataDir: dataDir, Name: "phone", Platform: "android/arm64",
		NewNetwork: func(string) tailnet.Network { return nw }}
}

func call(t *testing.T, method, url, auth, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func get(t *testing.T, url, auth string) (int, string) { return call(t, http.MethodGet, url, auth, "") }

func waitDevices(t *testing.T, n *Node, auth string, want func([]protocol.Device) bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, body := get(t, n.URL()+"/v1/devices", auth)
		var list []protocol.Device
		_ = json.Unmarshal([]byte(body), &list)
		if want(list) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("devices = %s", body)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLoginListForwardRestartLogout(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	dataDir := t.TempDir()
	nw, opts := r.phone(dataDir)

	n, err := Start(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(n.URL(), "http://127.0.0.1:") || len(n.Secret()) < 40 {
		t.Fatalf("url = %q secret len = %d", n.URL(), len(n.Secret()))
	}
	auth := "Local " + n.Secret()
	for _, bad := range []string{"", "Local wrong", "Rift " + n.Secret(), auth + "x"} {
		for _, path := range []string{"/v1/devices", "/v1/account", "/v1/account/server/devices"} {
			if code, _ := get(t, n.URL()+path, bad); code != http.StatusUnauthorized {
				t.Fatalf("auth %q %s code = %d", bad, path, code)
			}
		}
		if code, _ := call(t, "POST", n.URL()+"/v1/login", bad, `{}`); code != http.StatusUnauthorized {
			t.Fatalf("login with auth %q = %d", bad, code)
		}
	}
	if code, _ := get(t, n.URL()+"/v1/info", auth); code != http.StatusNotFound {
		t.Fatalf("unknown route code = %d", code)
	}
	if code, body := get(t, n.URL()+"/v1/account", auth); code != 200 || !strings.Contains(body, `"logged_in":false`) {
		t.Fatalf("account before login = %d %s", code, body)
	}
	if code, body := get(t, n.URL()+"/v1/devices", auth); code != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("devices before login = %d %s", code, body)
	}
	if code, _ := get(t, n.URL()+"/v1/devices/"+r.desktop+"/v1/tasks", auth); code != http.StatusConflict {
		t.Fatalf("forward before login = %d", code)
	}

	bad := `{"server_url":"` + r.srv.URL + `","login":"admin","password":"wrong"}`
	if code, body := call(t, "POST", n.URL()+"/v1/login", auth, bad); code != 401 || !strings.Contains(body, "登录名或密码不对") {
		t.Fatalf("wrong password = %d %s", code, body)
	}
	code, err2 := r.srv.Server.LoginCode(ctx, r.srv.Device(t, "admin", servertest.AdminPassword, protocol.KindServer).DeviceCredential)
	if err2 != nil {
		t.Fatal(err2)
	}
	if c, body := call(t, "POST", n.URL()+"/v1/login", auth, `{"code_link":"`+code.Link+`"}`); c != 400 {
		t.Fatalf("phone with login code = %d %s", c, body)
	}
	good := `{"server_url":"` + r.srv.URL + `","login":"admin","password":"` + servertest.AdminPassword + `","kind":"server"}`
	if c, body := call(t, "POST", n.URL()+"/v1/login", auth, good); c != 200 || !strings.Contains(body, `"logged_in":true`) {
		t.Fatalf("login = %d %s", c, body)
	}
	if !nw.Self().HasTag(protocol.TagClient) {
		t.Fatalf("phone tags = %v", nw.Self())
	}
	if c, body := get(t, n.URL()+"/v1/account/server/devices", auth); c != 200 || !strings.Contains(body, `"kind":"phone"`) {
		t.Fatalf("forwarded devices = %d %s", c, body)
	}

	waitDevices(t, n, auth, func(l []protocol.Device) bool {
		return len(l) == 1 && l[0].Info.DeviceID == r.desktop && l[0].Online && l[0].Mine
	})
	if c, body := get(t, n.URL()+"/v1/devices/"+r.desktop+"/v1/tasks", auth); c != http.StatusOK || body != "[]" {
		t.Fatalf("forward = %d %s", c, body)
	}
	if got := <-r.auth; !strings.HasPrefix(got, "Rift ") || strings.Contains(got, n.Secret()) {
		t.Fatalf("desktop saw Authorization %q", got)
	}
	n.Resume()
	if c, _ := get(t, n.URL()+"/v1/devices/"+r.desktop+"/v1/tasks", auth); c != http.StatusOK {
		t.Fatalf("forward after resume = %d", c)
	}
	<-r.auth
	old := n.Secret()
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	n, err = Start(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	auth = "Local " + n.Secret()
	if n.Secret() == old {
		t.Fatal("secret reused across launches")
	}
	if c, _ := get(t, n.URL()+"/v1/devices", "Local "+old); c != http.StatusUnauthorized {
		t.Fatalf("old secret code = %d", c)
	}
	if c, body := get(t, n.URL()+"/v1/account", auth); c != 200 || !strings.Contains(body, `"logged_in":true`) {
		t.Fatalf("account after restart = %d %s", c, body)
	}
	waitDevices(t, n, auth, func(l []protocol.Device) bool { return len(l) == 1 && l[0].Online })

	if c, body := call(t, "POST", n.URL()+"/v1/logout", auth, ""); c != 200 || !strings.Contains(body, `"logged_in":false`) {
		t.Fatalf("logout = %d %s", c, body)
	}
	if c, body := get(t, n.URL()+"/v1/devices", auth); c != 200 || strings.TrimSpace(body) != "[]" {
		t.Fatalf("devices after logout = %d %s", c, body)
	}
	if _, err := os.Stat(dataDir + "/account.json"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("account.json kept after logout")
	}
	if nw.listens.Load() != 0 {
		t.Fatalf("listened on tailnet %d times", nw.listens.Load())
	}
}
