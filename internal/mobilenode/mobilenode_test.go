//go:build rifttest

package mobilenode

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server"
	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
	"rift/internal/serverclient"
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
	srv       *server.Server
	url       string
	tailnet   string
	desktop   string
	auth      chan string
	phoneLink func() string
}

// newRig runs a real rift-server and a desktop riftd stand-in that reports the Authorization it receives.
func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	keys := tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)
	if _, err := server.EnsurePolicy(ctx, keys); err != nil {
		t.Fatal(err)
	}
	var h http.Handler
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { h.ServeHTTP(w, req) }))
	t.Cleanup(hs.Close)
	s, err := server.Open(ctx, server.Options{DataDir: t.TempDir(), PublicURL: hs.URL, Keys: keys})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	h = s.Handler()
	// macOS caps unix socket paths at 104 bytes, too short for t.TempDir().
	tn, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tn) })
	r := &rig{srv: s, url: hs.URL, tailnet: tn, auth: make(chan string, 16)}

	jc, err := s.Init(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	_, code, _ := strings.Cut(strings.TrimSuffix(jc.Command, "'"), "#")
	id, key, err := serverclient.Join(ctx, nil, hs.URL, code)
	if err != nil {
		t.Fatal(err)
	}
	nw := fake.New(r.tailnet, t.TempDir())
	if err := nw.Up(ctx, key, "mac"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { nw.Close() })
	r.desktop = nw.Self().NodeID
	if err := serverclient.New(id, nil).Register(ctx, protocol.RegisterDeviceRequest{NodeID: r.desktop, Name: "mac", Platform: "darwin/arm64"}); err != nil {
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

	r.phoneLink = func() string {
		t.Helper()
		jc, err := serverclient.New(id, nil).JoinCommand(ctx, protocol.JoinKindClient)
		if err != nil {
			t.Fatal(err)
		}
		return jc.Link
	}
	return r
}

func (r *rig) phone(t *testing.T, dataDir string) (*noListen, Options) {
	nw := &noListen{Network: fake.New(r.tailnet, dataDir+"/ts")}
	return nw, Options{DataDir: dataDir, Name: "phone", Platform: "android/arm64", Network: nw}
}

func get(t *testing.T, url, auth string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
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

func TestJoinListForwardAndRestart(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	dataDir := t.TempDir()
	nw, opts := r.phone(t, dataDir)

	if _, err := Start(ctx, opts, ""); !errors.Is(err, ErrNotJoined) {
		t.Fatalf("start without link err = %v", err)
	}
	if _, err := Start(ctx, opts, "https://example.com/not-a-link"); err == nil || Joined(dataDir) {
		t.Fatalf("bad link err = %v joined = %v", err, Joined(dataDir))
	}
	n, err := Start(ctx, opts, r.phoneLink())
	if err != nil {
		t.Fatal(err)
	}
	if !Joined(dataDir) || !nw.Self().HasTag(protocol.TagClient) {
		t.Fatalf("joined = %v tags = %v", Joined(dataDir), nw.Self())
	}
	if !strings.HasPrefix(n.URL(), "http://127.0.0.1:") || len(n.Secret()) < 40 {
		t.Fatalf("url = %q secret len = %d", n.URL(), len(n.Secret()))
	}
	auth := "Local " + n.Secret()

	for _, bad := range []string{"", "Local wrong", "Rift " + n.Secret(), auth + "x"} {
		if code, _ := get(t, n.URL()+"/v1/devices", bad); code != http.StatusUnauthorized {
			t.Fatalf("auth %q code = %d", bad, code)
		}
	}
	if code, _ := get(t, n.URL()+"/v1/info", auth); code != http.StatusNotFound {
		t.Fatalf("unknown route code = %d", code)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		_, body := get(t, n.URL()+"/v1/devices", auth)
		var list []protocol.Device
		_ = json.Unmarshal([]byte(body), &list)
		if len(list) == 1 && list[0].Info.DeviceID == r.desktop && list[0].Online {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("devices = %s", body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, body := get(t, n.URL()+"/v1/devices/"+r.desktop+"/v1/tasks", auth); code != http.StatusOK || body != "[]" {
		t.Fatalf("forward = %d %s", code, body)
	}
	if got := <-r.auth; !strings.HasPrefix(got, "Rift ") || strings.Contains(got, n.Secret()) {
		t.Fatalf("desktop saw Authorization %q", got)
	}
	n.Resume()
	if code, _ := get(t, n.URL()+"/v1/devices/"+r.desktop+"/v1/tasks", auth); code != http.StatusOK {
		t.Fatalf("forward after resume = %d", code)
	}
	<-r.auth
	old := n.Secret()
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := Start(ctx, opts, r.phoneLink()); err == nil {
		t.Fatal("joined twice")
	}
	n, err = Start(ctx, opts, "")
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	if n.Secret() == old {
		t.Fatal("secret reused across launches")
	}
	if code, _ := get(t, n.URL()+"/v1/devices", "Local "+old); code != http.StatusUnauthorized {
		t.Fatalf("old secret code = %d", code)
	}
	if nw.listens.Load() != 0 {
		t.Fatalf("listened on tailnet %d times", nw.listens.Load())
	}
}

func TestJoinFailuresLeavePhoneUnjoined(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	dataDir := t.TempDir()
	_, opts := r.phone(t, dataDir)
	link := r.phoneLink()
	if _, err := Start(ctx, opts, strings.Replace(link, "code=", "code=x", 1)); err == nil || !strings.Contains(err.Error(), "加入码无效或已过期") {
		t.Fatalf("forged code err = %v", err)
	}
	down := strings.Replace(link, url.QueryEscape(r.url), url.QueryEscape("http://127.0.0.1:1"), 1)
	if _, err := Start(ctx, opts, down); err == nil || !strings.Contains(err.Error(), "连不上服务端 http://127.0.0.1:1") {
		t.Fatalf("server down err = %v", err)
	}
	if Joined(dataDir) {
		t.Fatal("identity saved after failed join")
	}
}
