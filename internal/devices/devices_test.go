package devices

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
)

func TestDirectory(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := NewDirectory(func() time.Time { return now })
	d.Offline(protocol.Info{DeviceID: "d_B", Name: "box"}, Meta{}, "")
	if dev, _ := d.Get("d_B"); dev.Online || dev.Info.Name != "box" || dev.LastSeen != "" || dev.Path != "" {
		t.Fatalf("never seen = %+v", dev)
	}
	d.Online(protocol.Info{DeviceID: "d_B", Name: "box", Protocol: protocol.Version, Load: protocol.Load{RunningTasks: 2}},
		Meta{Kind: "server", OwnerName: "Bob", Path: protocol.PathServerRelay})
	if dev, _ := d.Get("d_B"); dev.Kind != "server" || dev.OwnerName != "Bob" || dev.Mine || dev.Path != protocol.PathServerRelay {
		t.Fatalf("meta = %+v", dev)
	}
	now = now.Add(time.Minute)
	d.Offline(protocol.Info{DeviceID: "d_B", Name: "renamed"}, Meta{}, "连不上")
	dev, _ := d.Get("d_B")
	if dev.Online || dev.Path != "" || dev.Info.Load.RunningTasks != 2 || dev.LastSeen != "2027-01-15T08:00:00Z" || dev.Error != "连不上" || dev.Kind != "" || dev.OwnerName != "" {
		t.Fatalf("went offline = %+v", dev)
	}
	d.Online(protocol.Info{DeviceID: "d_C", Name: "old", Protocol: protocol.Version + 1}, Meta{Path: protocol.PathDirect})
	if dev, _ := d.Get("d_C"); !dev.Online || dev.Error == "" || dev.Path != protocol.PathDirect {
		t.Fatalf("incompatible = %+v", dev)
	}
	// One that has moved on but still speaks our protocol works as before.
	d.Online(protocol.Info{DeviceID: "d_C", Name: "old", Protocol: protocol.Version, ProtocolLatest: protocol.Version + 1}, Meta{})
	if dev, _ := d.Get("d_C"); !dev.Online || dev.Error != "" {
		t.Fatalf("newer but compatible = %+v", dev)
	}
	if l := d.List(); len(l) != 2 || l[0].Info.Name != "old" || l[1].Info.Name != "renamed" {
		t.Fatalf("list = %+v", l)
	}
	d.Retain(map[string]bool{"d_C": true})
	if _, ok := d.Get("d_B"); ok || len(d.List()) != 1 {
		t.Fatal("retain kept a removed device")
	}

	// The address in use is kept only while the way is a direct one, and not past going offline (decision 0121).
	d.Online(protocol.Info{DeviceID: "d_D", Protocol: protocol.Version}, Meta{Path: protocol.PathDirect, DirectAddr: "10.0.0.2:41641"})
	if dev, _ := d.Get("d_D"); dev.DirectAddr != "10.0.0.2:41641" {
		t.Fatalf("direct = %+v", dev)
	}
	d.Online(protocol.Info{DeviceID: "d_D", Protocol: protocol.Version}, Meta{Path: protocol.PathTailnetRelay, DirectAddr: "10.0.0.2:41641"})
	if dev, _ := d.Get("d_D"); dev.DirectAddr != "" {
		t.Fatalf("kept while relayed = %+v", dev)
	}
	d.Online(protocol.Info{DeviceID: "d_D", Protocol: protocol.Version}, Meta{Path: protocol.PathDirect, DirectAddr: "10.0.0.2:41641"})
	d.Offline(protocol.Info{DeviceID: "d_D"}, Meta{}, "")
	if dev, _ := d.Get("d_D"); dev.Online || dev.DirectAddr != "" {
		t.Fatalf("kept while offline = %+v", dev)
	}
}

// remote starts a mutual-TLS-1.3 peer server and returns a peerlink Transport pointing at it.
func remote(t *testing.T, deviceID string, h http.Handler) (http.RoundTripper, *string) {
	t.Helper()
	srvKey, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	cliKey, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := peerlink.NewTLSListener(rawLn, peerlink.ServerTLS(srvKey, nil))
	srv := &http.Server{Handler: h, ConnContext: peerlink.ConnContext}
	go func() { _ = srv.Serve(tlsLn) }()
	t.Cleanup(func() { _ = srv.Close() })

	dialed := new(string)
	d := peerlink.NewDialer(peerlink.DialerOptions{
		Key: cliKey,
		DialRelay: func(ctx context.Context, id string) (net.Conn, error) {
			*dialed = id
			var nd net.Dialer
			return nd.DialContext(ctx, "tcp", rawLn.Addr().String())
		},
	})
	d.SetTargets([]peerlink.Target{{
		DeviceID:    deviceID,
		Pubkey:      peerlink.EncodePubkey(srvKey.Public().(ed25519.PublicKey)),
		RelayOnline: true,
	}}, false, false, false)
	return d.Transport(func(context.Context) (string, error) { return "tok-1", nil }), dialed
}

func TestProxy(t *testing.T) {
	var seen *http.Request
	var body string
	rt, dialed := remote(t, "d_B", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "d_B", Protocol: protocol.Version}, Meta{Path: protocol.PathServerRelay})
	dir.Offline(protocol.Info{DeviceID: "d_Off"}, Meta{}, "")
	dir.Online(protocol.Info{DeviceID: "d_Old", Protocol: 0}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, rt, nil))

	req := httptest.NewRequest(http.MethodPost, "/v1/devices/d_B/v1/tasks?x=1", strings.NewReader(`{"prompt":"hi"}`))
	req.Header.Set("Authorization", "Rift from-the-desktop")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 201 || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("forward = %d %s", rec.Code, rec.Body)
	}
	if *dialed != "d_B" || seen.URL.Path != "/v1/tasks" || seen.URL.RawQuery != "x=1" || body != `{"prompt":"hi"}` || seen.Header.Get("Authorization") != "Rift tok-1" {
		t.Fatalf("remote saw %s %s?%s auth=%q body=%q dialed=%s", seen.Method, seen.URL.Path, seen.URL.RawQuery, seen.Header.Get("Authorization"), body, *dialed)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/devices/d_B/v1/commands?agent=claude-code&workdir=%2Fp", nil))
	if rec.Code != 201 || seen.URL.Path != "/v1/commands" || seen.URL.Query().Get("workdir") != "/p" {
		t.Fatalf("commands forward = %d, remote saw %s?%s", rec.Code, seen.URL.Path, seen.URL.RawQuery)
	}

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/v1/devices/d_B/v1/projects", strings.NewReader(`{}`)))
		if rec.Code != 201 || seen.URL.Path != "/v1/projects" || seen.Method != method {
			t.Fatalf("projects %s forward = %d, remote saw %s %s", method, rec.Code, seen.Method, seen.URL.Path)
		}
	}

	// Staged attachments are uploaded to the device that will run the task; reading them is not a route of its own.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/devices/d_B/v1/attachments", strings.NewReader("file bytes")))
	if rec.Code != 201 || seen.URL.Path != "/v1/attachments" || body != "file bytes" {
		t.Fatalf("attachments forward = %d, remote saw %s %s %q", rec.Code, seen.Method, seen.URL.Path, body)
	}

	// Withdrawing a queued message and deleting a task, whose choices are in the query.
	for _, uri := range []string{"/v1/tasks/t_1/queue/q_1", "/v1/tasks/t_1?delete_worktree=1&keep_dirty=1&stop_background=1"} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/v1/devices/d_B"+uri, nil))
		if rec.Code != 201 || seen.Method != http.MethodDelete || seen.URL.RequestURI() != uri {
			t.Fatalf("DELETE %s forward = %d, remote saw %s %s", uri, rec.Code, seen.Method, seen.URL.RequestURI())
		}
	}

	// Installing and signing in an agent on another device of the account (decision 0099).
	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/v1/agents/claude-code/install"},
		{http.MethodGet, "/v1/agents/agy/install"},
		{http.MethodGet, "/v1/agents/claude-code/login"},
		// New tasks read the providers as the execution device sees them (decision 0073).
		{http.MethodGet, "/v1/providers"},
		{http.MethodGet, "/v1/env-vars"},
		// The owner picks a folder there and adds it as a project (decision 0105).
		{http.MethodGet, "/v1/folders"},
		{http.MethodPost, "/v1/workdirs"},
		// The owner manages the skill and MCP library of their other devices.
		{http.MethodGet, "/v1/extensions"},
		{http.MethodGet, "/v1/extensions/scan"},
		{http.MethodPost, "/v1/extensions/import"},
		{http.MethodPost, "/v1/extensions/import-from-device"},
		{http.MethodPatch, "/v1/extensions/x_1"},
		{http.MethodDelete, "/v1/extensions/x_1"},
		{http.MethodGet, "/v1/device-settings"},
		{http.MethodPut, "/v1/device-settings"},
		// The owner sees and removes the read-only folders of their other devices; adding needs an approval there.
		{http.MethodGet, "/v1/read-dirs"},
		{http.MethodDelete, "/v1/read-dirs"},
		// The owner looks after that device from here: its projects, chat folder and switches (decision 0111).
		{http.MethodDelete, "/v1/workdirs"},
		{http.MethodGet, "/v1/chat-root"},
		{http.MethodPut, "/v1/chat-root"},
		{http.MethodGet, "/v1/worktree-root"},
		{http.MethodPut, "/v1/worktree-root"},
		{http.MethodGet, "/v1/worktree-options"},
		{http.MethodGet, "/v1/worktree-branches"},
		{http.MethodPost, "/v1/project-repos"},
		{http.MethodDelete, "/v1/project-repos"},
		{http.MethodGet, "/v1/project-rules"},
		{http.MethodPut, "/v1/project-rules"},
		// The owner sets up a provider there from another computer (decision 0199).
		{http.MethodPost, "/v1/providers"},
		// The owner edits a saved provider there and probes it with the key kept there (decision 0110).
		{http.MethodPut, "/v1/providers/p_1"},
		{http.MethodDelete, "/v1/providers/p_1"},
		{http.MethodPut, "/v1/providers/p_1/route"},
		{http.MethodPost, "/v1/providers/models"},
		{http.MethodPost, "/v1/providers/test"},
	} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, "/v1/devices/d_B"+c.path, nil))
		if rec.Code != 201 || seen.Method != c.method || seen.URL.Path != c.path {
			t.Fatalf("%s %s forward = %d, remote saw %s %s", c.method, c.path, rec.Code, seen.Method, seen.URL.Path)
		}
	}

	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/v1/devices/d_Off/v1/info", 502},
		{http.MethodGet, "/v1/devices/d_Old/v1/info", 502},
		{http.MethodGet, "/v1/devices/d_Nope/v1/info", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/chat-root", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/chat-root", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/worktree-root", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/worktree-options", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/worktree-branches", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/project-repos", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/project-rules", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/device-settings", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/device-settings", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/folders", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/folders/x", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/devices", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/devices/join-command", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/commands", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/projects", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/projects", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/remote-agent", 404},

		{http.MethodDelete, "/v1/devices/d_B/v1/workdirs/x", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/events", 404},
		{http.MethodPatch, "/v1/devices/d_B/v1/tasks/t_1/queue/q_1", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/attachments", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/attachments", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/agents/claude-code/login", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/agents/claude-code/install", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/agents/claude-code/other", 404},
		{http.MethodPut, "/v1/devices/d_B/v1/providers", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/providers/p_1", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/providers/p_1", 404},
		// An export carries MCP secrets; it goes device to device only, never through a client's proxy.
		{http.MethodGet, "/v1/devices/d_B/v1/extensions/x_1/export", 404},
		{http.MethodPut, "/v1/devices/d_B/v1/extensions/x_1", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/extensions/x_1", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/device-settings", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/read-dirs", 404},
		{http.MethodGet, "/v1/devices/d_B/v1/providers/models", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/providers/test", 404},
		{http.MethodDelete, "/v1/devices/d_B/v1/providers/p_1/route", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/providers/p_1/route", 404},
		{http.MethodPut, "/v1/devices/d_B/v1/providers/p_1/models", 404},
		// Keys and model requests travel from device to device, never through a forward (decisions 0107, 0108).
		{http.MethodPut, "/v1/devices/d_B/v1/provider-key/p_1", 404},
		{http.MethodPost, "/v1/devices/d_B/v1/provider-relay/p_1/v1/messages", 404},
	} {
		seen = nil
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.want || seen != nil {
			t.Fatalf("%s %s = %d (reached remote: %v), want %d", c.method, c.path, rec.Code, seen != nil, c.want)
		}
	}
}

func TestProxyDotDotNeverForwarded(t *testing.T) {
	reached := false
	rt, _ := remote(t, "d_B", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "d_B", Protocol: protocol.Version}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, rt, nil))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/devices/d_B/v1/tasks/../../../v1/devices", nil))
	if reached || rec.Code/100 == 2 {
		t.Fatalf("status %d, reached remote %v", rec.Code, reached)
	}
}

func TestProxyStreams(t *testing.T) {
	release := make(chan struct{})
	rt, _ := remote(t, "d_B", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: first\n\n"))
		w.(http.Flusher).Flush()
		<-release
	}))
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "d_B", Protocol: protocol.Version}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, rt, nil))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer close(release)

	resp, err := http.Get(srv.URL + "/v1/devices/d_B/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 64)
	done := make(chan string, 1)
	go func() {
		n, _ := resp.Body.Read(buf)
		done <- string(buf[:n])
	}()
	select {
	case got := <-done:
		if got != "data: first\n\n" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("event was buffered instead of streamed")
	}
}

// staleConn mimics a pooled connection whose peer riftd restarted: reads fail with a reset.
type staleConn struct {
	net.Conn
	dead *bool
}

func (c staleConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if *c.dead {
		return 0, syscall.ECONNRESET
	}
	return n, err
}

func TestWritesSurvivePeerRestart(t *testing.T) {
	srvKey, _ := peerlink.GenerateKey()
	cliKey, _ := peerlink.GenerateKey()
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "{}")
	})}
	go func() { _ = srv.Serve(peerlink.NewTLSListener(rawLn, peerlink.ServerTLS(srvKey, nil))) }()
	t.Cleanup(func() { _ = srv.Close() })

	var conns []*bool
	d := peerlink.NewDialer(peerlink.DialerOptions{
		Key: cliKey,
		DialRelay: func(ctx context.Context, _ string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", rawLn.Addr().String())
			if err != nil {
				return nil, err
			}
			dead := new(bool)
			conns = append(conns, dead)
			return staleConn{c, dead}, nil
		},
	})
	d.SetTargets([]peerlink.Target{{
		DeviceID:    "d_B",
		Pubkey:      peerlink.EncodePubkey(srvKey.Public().(ed25519.PublicKey)),
		RelayOnline: true,
	}}, false, false, false)

	c := &http.Client{Transport: d.Transport(func(context.Context) (string, error) { return "tok", nil })}
	for _, m := range []string{"GET", "POST"} {
		resp, err := c.Do(mustReq(t, "GET", "https://d_B/v1/info", ""))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		for _, dead := range conns {
			*dead = true
		}
		resp, err = c.Do(mustReq(t, m, "https://d_B/v1/tasks", `{"prompt":"x"}`))
		if err != nil {
			t.Fatalf("%s after the peer restarted: %v", m, err)
		}
		resp.Body.Close()
	}
}

func mustReq(t *testing.T, method, url, body string) *http.Request {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestCloseIdleConnectionsRedials(t *testing.T) {
	srvKey, _ := peerlink.GenerateKey()
	cliKey, _ := peerlink.GenerateKey()
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "{}")
	})}
	go func() { _ = srv.Serve(peerlink.NewTLSListener(rawLn, peerlink.ServerTLS(srvKey, nil))) }()
	t.Cleanup(func() { _ = srv.Close() })

	dials := 0
	d := peerlink.NewDialer(peerlink.DialerOptions{
		Key: cliKey,
		DialRelay: func(ctx context.Context, _ string) (net.Conn, error) {
			dials++
			return (&net.Dialer{}).DialContext(ctx, "tcp", rawLn.Addr().String())
		},
	})
	d.SetTargets([]peerlink.Target{{
		DeviceID:    "d_B",
		Pubkey:      peerlink.EncodePubkey(srvKey.Public().(ed25519.PublicKey)),
		RelayOnline: true,
	}}, false, false, false)

	c := &http.Client{Transport: d.Transport(func(context.Context) (string, error) { return "tok", nil })}
	get := func() {
		resp, err := c.Do(mustReq(t, "GET", "https://d_B/v1/info", ""))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	get()
	get()
	if dials != 1 {
		t.Fatalf("dials before closing idle = %d, want the pooled connection reused", dials)
	}
	c.CloseIdleConnections()
	get()
	if dials != 2 {
		t.Fatalf("dials after closing idle = %d, want a fresh connection", dials)
	}
}

func TestProxyDelegatesForeignTaskWithRemoteAgent(t *testing.T) {
	var bodies []string
	rt, _ := remote(t, "d_E", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.WriteHeader(200)
	}))
	type call struct{ exec, agent string }
	var calls []call
	refuse := false
	delegate := func(_ context.Context, exec, agent string) error {
		calls = append(calls, call{exec, agent})
		if refuse {
			return errors.New("你不能使用这台设备")
		}
		return nil
	}
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "d_E", Protocol: protocol.Version}, Meta{OwnerID: "u_x", Mine: false})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, rt, delegate))
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/devices/d_E/v1/tasks", strings.NewReader(body)))
		return rec
	}
	withAgent := `{"prompt":"hi","agent_device_id":"d_G"}`
	if rec := post(withAgent); rec.Code != 200 || len(bodies) != 1 || bodies[0] != withAgent {
		t.Fatalf("forward = %d bodies=%q", rec.Code, bodies)
	}
	if len(calls) != 1 || calls[0] != (call{"d_E", "d_G"}) {
		t.Fatalf("delegations = %+v", calls)
	}
	// No agent device, or the execution device itself: nothing to delegate.
	for _, b := range []string{`{"prompt":"hi"}`, `{"prompt":"hi","agent_device_id":"d_E"}`} {
		if rec := post(b); rec.Code != 200 {
			t.Fatalf("%s = %d", b, rec.Code)
		}
	}
	if len(calls) != 1 {
		t.Fatalf("delegated without a foreign agent: %+v", calls)
	}
	refuse = true
	if rec := post(withAgent); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "你不能使用这台设备") || len(bodies) != 3 {
		t.Fatalf("refused = %d %s, forwarded %d", rec.Code, rec.Body, len(bodies))
	}
}

// The reason a request did not go through is in the answer, in words the desktop can show as they are.
func TestProxySaysWhy(t *testing.T) {
	rt, dialed := remote(t, "d_B", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	dir := NewDirectory(nil)
	// A device whose handshake failed is offline as far as forwarding goes; why is for the device list to show.
	dir.Offline(protocol.Info{DeviceID: "d_Off", Protocol: protocol.Version}, Meta{}, "")
	dir.Offline(protocol.Info{DeviceID: "d_Refused", Protocol: protocol.Version}, Meta{}, "对方拒绝了请求（403）")
	dir.Online(protocol.Info{DeviceID: "d_Old", Protocol: protocol.Version - 1}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, rt, nil))
	for _, c := range []struct{ method, path, want string }{
		{http.MethodGet, "/v1/devices/d_Off/v1/info", "这台设备现在离线"},
		{http.MethodGet, "/v1/devices/d_Refused/v1/info", "这台设备现在离线"},
		{http.MethodGet, "/v1/devices/d_Old/v1/info", "那台设备上的 Rift 太旧"},
		{http.MethodGet, "/v1/devices/d_Nope/v1/info", "没有这台设备"},
		{http.MethodPost, "/v1/devices/d_Off/v1/chat-root", "不支持转发这个请求"},
	} {
		*dialed = ""
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		var e protocol.ErrorResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusBadGateway || !strings.Contains(e.Error, c.want) || *dialed != "" {
			t.Errorf("%s %s = %d %q, want %q and no dial", c.method, c.path, rec.Code, e.Error, c.want)
		}
	}
}

// A device that was online a moment ago may be gone now; the answer says that it could not be reached.
func TestProxyReportsAPeerThatIsGone(t *testing.T) {
	key, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	d := peerlink.NewDialer(peerlink.DialerOptions{
		Key: key,
		DialRelay: func(context.Context, string) (net.Conn, error) {
			return nil, syscall.ECONNREFUSED
		},
	})
	d.SetTargets([]peerlink.Target{{DeviceID: "d_Gone", Pubkey: peerlink.EncodePubkey(key.Public().(ed25519.PublicKey)), RelayOnline: true}}, false, false, false)
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "d_Gone", Protocol: protocol.Version}, Meta{Path: protocol.PathServerRelay})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, d.Transport(func(context.Context) (string, error) { return "tok", nil }), nil))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/devices/d_Gone/v1/info", nil))
	var e protocol.ErrorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &e)
	if rec.Code != http.StatusBadGateway || !strings.HasPrefix(e.Error, "连不上这台设备：") || e.Error == "连不上这台设备：" {
		t.Fatalf("gone peer = %d %q", rec.Code, e.Error)
	}
}

// Names follow rift-server: one it just accepted shows at once, and a device found offline is renamed too (decision 0109).
func TestDirectoryFollowsServerNames(t *testing.T) {
	d := NewDirectory(nil)
	d.Online(protocol.Info{DeviceID: "d_B", Name: "host-192.local", Protocol: protocol.Version, Load: protocol.Load{RunningTasks: 2}}, Meta{})
	d.Rename("d_B", "家里的 4090")
	if b, _ := d.Get("d_B"); b.Info.Name != "家里的 4090" || !b.Online || b.Info.Load.RunningTasks != 2 {
		t.Fatalf("after a rename = %+v", b)
	}
	d.Rename("d_never_seen", "x")
	if l := d.List(); len(l) != 1 {
		t.Fatalf("a rename invented a device: %+v", l)
	}

	d.Offline(protocol.Info{DeviceID: "d_B", Name: "又改了"}, Meta{}, "连不上")
	if b, _ := d.Get("d_B"); b.Online || b.Info.Name != "又改了" || b.Info.Load.RunningTasks != 2 {
		t.Fatalf("offline after a rename = %+v", b)
	}

	d.SetSelfName("我的 Mac")
	if d.SelfName() != "我的 Mac" {
		t.Fatalf("self name = %q", d.SelfName())
	}
	d.SetSelfName("")
	if d.SelfName() != "" {
		t.Fatalf("self name = %q", d.SelfName())
	}
}

// The directory says since when a device is reached the way it is, and how long the latest handshake took: what the
// connection view of the device's owner is drawn from.
func TestDirectoryRemembersPathAndLatency(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := NewDirectory(func() time.Time { return now })
	online := func(path protocol.ConnectionPath, ms int) {
		d.Online(protocol.Info{DeviceID: "d_B", Protocol: protocol.Version}, Meta{Path: path, RTTMS: ms})
	}
	online(protocol.PathServerRelay, 80)
	if dev, _ := d.Get("d_B"); dev.PathSince != "2027-01-15T08:00:00Z" || dev.RTTMs != 80 {
		t.Fatalf("first seen = %+v", dev)
	}
	// The same path goes on from when it started; the latency is always the latest one.
	now = now.Add(time.Minute)
	online(protocol.PathServerRelay, 40)
	if dev, _ := d.Get("d_B"); dev.PathSince != "2027-01-15T08:00:00Z" || dev.RTTMs != 40 {
		t.Fatalf("same path a minute on = %+v", dev)
	}
	now = now.Add(time.Minute)
	online(protocol.PathDirect, 12)
	if dev, _ := d.Get("d_B"); dev.PathSince != "2027-01-15T08:02:00Z" || dev.Path != protocol.PathDirect || dev.RTTMs != 12 {
		t.Fatalf("path changed = %+v", dev)
	}
	d.Offline(protocol.Info{DeviceID: "d_B"}, Meta{}, "")
	if dev, _ := d.Get("d_B"); dev.RTTMs != 0 || dev.PathSince != "" {
		t.Fatalf("offline = %+v", dev)
	}
}

func TestForwardableAgentEnvRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/agent-env", true},
		{http.MethodPut, "/v1/agent-env", true},
		{http.MethodDelete, "/v1/agent-env", false},
		{http.MethodPost, "/v1/agent-env/test", true},
		{http.MethodGet, "/v1/agent-env/test", false},
		{http.MethodGet, "/v1/env-vars", true},
		{http.MethodPost, "/v1/env-vars", false},
		{http.MethodPut, "/v1/env-vars/ev_1", false},
		{http.MethodDelete, "/v1/env-vars/ev_1", false},
		{http.MethodPost, "/v1/env-vars/ev_1/replace", false},
		{http.MethodPut, "/v1/env-var/ev_1", false},
		{http.MethodGet, "/v1/env-vars-sole", false},
		{http.MethodPost, "/v1/agent/env", false},
		{"GET", "/v1/works", true},
		{"POST", "/v1/works", false},
		{"GET", "/v1/works/w_1", true},
		{"PATCH", "/v1/works/w_1", true},
		{"DELETE", "/v1/works/w_1", false},
		{"POST", "/v1/works/w_1/end", true},
		{"POST", "/v1/works/w_1/archive", true},
		{"GET", "/v1/works/w_1/archive", false},
		{"POST", "/v1/works//archive", false},
		{"POST", "/v1/tasks/t_1/let-others", true},
	} {
		if got := forwardable(tc.method, tc.path); got != tc.want {
			t.Errorf("forwardable(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestForwardableMemoryRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/memory-scopes", true},
		{http.MethodPut, "/v1/memory-scopes", false},
		{http.MethodGet, "/v1/memory-plan", true},
		{http.MethodPost, "/v1/memory-plan", false},
		{http.MethodPost, "/v1/memory-sync", false},
		{http.MethodPost, "/v1/memory-scopes/join", false},
		{http.MethodPost, "/v1/agent/memories", false},
		{http.MethodGet, "/v1/memories", true},
		{http.MethodPost, "/v1/memories", true},
		{http.MethodDelete, "/v1/memories", false},
		{http.MethodDelete, "/v1/memories/m_1", true},
		{http.MethodGet, "/v1/memories/m_1", false},
		{http.MethodGet, "/v1/memories/m_1/versions", true},
		{http.MethodPost, "/v1/memories/m_1/versions", false},
		{http.MethodPost, "/v1/memories/m_1/restore", true},
		{http.MethodPost, "/v1/memories/m_1/keep", true},
		{http.MethodPost, "/v1/memories/m_1/undo", true},
		{http.MethodPost, "/v1/memories/m_1/other", false},
		{http.MethodPost, "/v1/memories//undo", false},
		{http.MethodGet, "/v1/legacy-memories", true},
		{http.MethodPost, "/v1/legacy-memories", true},
	} {
		if got := forwardable(tc.method, tc.path); got != tc.want {
			t.Errorf("forwardable(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestForwardableCategoryRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/categories", true},
		{http.MethodPost, "/v1/categories", true},
		{http.MethodDelete, "/v1/categories", false},
		{http.MethodPut, "/v1/categories/work", true},
		{http.MethodGet, "/v1/categories/work", false},
		{http.MethodPut, "/v1/categories/", false},
		{http.MethodPost, "/v1/categories/work/undo", true},
		{http.MethodPost, "/v1/categories/work/boss", true},
		{http.MethodPost, "/v1/categories/work/chats", true},
		{http.MethodPost, "/v1/categories//boss", false},
		{http.MethodPost, "/v1/categories/work/other", false},
		{http.MethodPost, "/v1/categories/work/boss/x", false},
		{http.MethodGet, "/v1/categories/work/cleanup", true},
		{http.MethodPost, "/v1/categories/work/cleanup", true},
		{http.MethodDelete, "/v1/categories/work/cleanup", false},
		{http.MethodGet, "/v1/categories//cleanup", false},
		{http.MethodPost, "/v1/categories/work/cleanup/clean_1/restore", true},
		{http.MethodGet, "/v1/categories/work/cleanup/clean_1/restore", false},
		{http.MethodPost, "/v1/categories/work/cleanup//restore", false},
		{http.MethodPost, "/v1/categories/work/cleanup/clean_1", false},
		{http.MethodPost, "/v1/agent/hub", false},
	} {
		if got := forwardable(tc.method, tc.path); got != tc.want {
			t.Errorf("forwardable(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestForwardableBoardRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/todos", true},
		{http.MethodPost, "/v1/todos", true},
		{http.MethodDelete, "/v1/todos", false},
		{http.MethodPatch, "/v1/todos/todo_1", true},
		{http.MethodDelete, "/v1/todos/todo_1", true},
		{http.MethodGet, "/v1/todos/todo_1", false},
		{http.MethodPatch, "/v1/todos/", false},
		{http.MethodGet, "/v1/todos/todo_1/talk", true},
		{http.MethodPost, "/v1/todos/todo_1/talk", true},
		{http.MethodPost, "/v1/todos/todo_1/back", true},
		{http.MethodGet, "/v1/todos/todo_1/back", false},
		{http.MethodPost, "/v1/todos//back", false},
		{http.MethodPost, "/v1/todos/todo_1/start", true},
		{http.MethodGet, "/v1/todos/todo_1/start", false},
		{http.MethodPost, "/v1/todos//start", false},
		{http.MethodPost, "/v1/todos/todo_1/queue", true},
		{http.MethodGet, "/v1/todos/todo_1/queue", false},
		{http.MethodPost, "/v1/todos/todo_1/hand", true},
		{http.MethodGet, "/v1/todos/todo_1/hand", false},
		{http.MethodPost, "/v1/categories/work/queue", true},
		{http.MethodGet, "/v1/categories/work/queue", false},
		{http.MethodPost, "/v1/todos/todo_1/other", false},
	} {
		if got := forwardable(tc.method, tc.path); got != tc.want {
			t.Errorf("forwardable(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestForwardableUpdateRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{http.MethodGet, "/v1/update", true},
		{http.MethodPost, "/v1/update", false},
		{http.MethodPost, "/v1/update/check", true},
		{http.MethodGet, "/v1/update/check", false},
		{http.MethodPost, "/v1/update/install", true},
		{http.MethodGet, "/v1/update/install", false},
		{http.MethodPost, "/v1/update/other", false},
	} {
		if got := forwardable(tc.method, tc.path); got != tc.want {
			t.Errorf("forwardable(%s, %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}
