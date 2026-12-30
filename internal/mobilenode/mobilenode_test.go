//go:build rifttest

package mobilenode

import (
	"context"
	"crypto/ed25519"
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

	"github.com/coder/websocket"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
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
	mux     *http.ServeMux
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

	deskKey, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	login, err := srv.Server.Login(ctx, protocol.LoginRequest{
		Login: servertest.AdminLogin, Password: servertest.AdminPassword,
		Device: protocol.LoginDevice{
			Name: "mac", Kind: protocol.KindComputer, Platform: "darwin/arm64",
			Pubkey: peerlink.EncodePubkey(deskKey.Public().(ed25519.PublicKey)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	nw := fake.New(r.tailnet, t.TempDir())
	if err := nw.Up(ctx, login.AuthKey, "mac"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nw.Close() })
	r.desktop = login.DeviceID
	if err := srv.Server.Register(ctx, login.DeviceCredential, protocol.RegisterDeviceRequest{NodeID: nw.Self().NodeID}); err != nil {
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
	r.mux = mux
	desk := &http.Server{Handler: mux, ConnContext: peerlink.ConnContext}
	go func() { _ = desk.Serve(peerlink.NewTLSListener(ln, peerlink.ServerTLS(deskKey, nil))) }()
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
	if code, body := get(t, n.URL()+"/v1/port-maps", auth); code != http.StatusOK || strings.TrimSpace(body) != "[]" {
		t.Fatalf("port maps = %d %s", code, body)
	}
	if code, _ := call(t, "POST", n.URL()+"/v1/port-maps", auth, `{"device_id":"box","port":3000}`); code != http.StatusConflict {
		t.Fatalf("open a port logged out = %d", code)
	}
	// Resuming before the first login has nothing to refresh and must not fail.
	n.Resume()
	for _, bad := range []string{"", "Local wrong", "Rift " + n.Secret(), auth + "x"} {
		for _, path := range []string{"/v1/devices", "/v1/account", "/v1/account/server/devices", "/v1/port-maps"} {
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
		for _, d := range l {
			if d.Info.DeviceID == r.desktop && d.Online && d.Mine && d.Path == protocol.PathDirect {
				return true
			}
		}
		return false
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
	waitDevices(t, n, auth, func(l []protocol.Device) bool {
		for _, d := range l {
			if d.Info.DeviceID == r.desktop && d.Online {
				return true
			}
		}
		return false
	})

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

func TestPhonePureRelayWithoutTailnet(t *testing.T) {
	ctx := context.Background()
	srv := servertest.NewRelayOnly(t)
	deskKey, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	login, err := srv.Server.Login(ctx, protocol.LoginRequest{
		Login: servertest.AdminLogin, Password: servertest.AdminPassword,
		Device: protocol.LoginDevice{
			Name: "mac-relay", Kind: protocol.KindComputer, Platform: "darwin/arm64",
			Pubkey: peerlink.EncodePubkey(deskKey.Public().(ed25519.PublicKey)),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rl := relay.Listen(ctx, relay.ListenerOptions{ServerURL: srv.URL, Credential: login.DeviceCredential})
	t.Cleanup(func() { _ = rl.Close() })
	deadline := time.Now().Add(3 * time.Second)
	for !rl.Online() && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if !rl.Online() {
		t.Fatal("desktop relay listener did not come online")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.Info{Name: "mac-relay", Platform: "darwin/arm64", Protocol: protocol.Version})
	})
	mux.HandleFunc("GET /v1/tasks", func(w http.ResponseWriter, req *http.Request) {
		_, _ = io.WriteString(w, `[{"id":"t1"}]`)
	})
	mux.HandleFunc("GET /v1/tasks/t1/terminal", func(w http.ResponseWriter, req *http.Request) {
		c, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		_ = c.Write(req.Context(), websocket.MessageText, []byte("hello"))
		c.Close(websocket.StatusNormalClosure, "")
	})
	desk := &http.Server{Handler: mux, ConnContext: peerlink.ConnContext}
	go func() { _ = desk.Serve(peerlink.NewTLSListener(rl, peerlink.ServerTLS(deskKey, nil))) }()
	t.Cleanup(func() { _ = desk.Close() })

	// Phone starts with NewNetwork: nil (no tailnet at all).
	n, err := Start(ctx, Options{DataDir: t.TempDir(), Name: "phone", Platform: "android/arm64"})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	auth := "Local " + n.Secret()
	body := `{"server_url":"` + srv.URL + `","login":"admin","password":"` + servertest.AdminPassword + `"}`
	if c, b := call(t, "POST", n.URL()+"/v1/login", auth, body); c != 200 || !strings.Contains(b, `"logged_in":true`) {
		t.Fatalf("phone login = %d %s", c, b)
	}
	waitDevices(t, n, auth, func(l []protocol.Device) bool {
		return len(l) == 1 && l[0].Info.DeviceID == login.DeviceID && l[0].Online && l[0].Path == protocol.PathServerRelay
	})
	if c, b := get(t, n.URL()+"/v1/devices/"+login.DeviceID+"/v1/tasks", auth); c != 200 || b != `[{"id":"t1"}]` {
		t.Fatalf("relay forward = %d %s", c, b)
	}

	// React Native names the loopback address as the Origin of every WebSocket, which is never the device's own host.
	c, _, err := websocket.Dial(ctx, n.URL()+"/v1/devices/"+login.DeviceID+"/v1/tasks/t1/terminal", &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {auth}, "Origin": {n.URL()}},
	})
	if err != nil {
		t.Fatalf("terminal: %v", err)
	}
	defer c.CloseNow()
	if _, b, err := c.Read(ctx); err != nil || string(b) != "hello" {
		t.Fatalf("terminal said %q, %v", b, err)
	}
}
