package devices

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestDirectory(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	d := NewDirectory(func() time.Time { return now })
	d.Offline(protocol.Info{DeviceID: "nB", Name: "box"}, Meta{}, "")
	if dev, _ := d.Get("nB"); dev.Online || dev.Info.Name != "box" || dev.LastSeen != "" {
		t.Fatalf("never seen = %+v", dev)
	}
	d.Online(protocol.Info{DeviceID: "nB", Name: "box", Protocol: protocol.Version, Load: protocol.Load{RunningTasks: 2}}, Meta{Kind: "server", OwnerName: "Bob"})
	if dev, _ := d.Get("nB"); dev.Kind != "server" || dev.OwnerName != "Bob" || dev.Mine {
		t.Fatalf("meta = %+v", dev)
	}
	now = now.Add(time.Minute)
	d.Offline(protocol.Info{DeviceID: "nB", Name: "renamed"}, Meta{}, "连不上")
	dev, _ := d.Get("nB")
	if dev.Online || dev.Info.Load.RunningTasks != 2 || dev.LastSeen != "2027-01-15T08:00:00Z" || dev.Error != "连不上" || dev.Kind != "" || dev.OwnerName != "" {
		t.Fatalf("went offline = %+v", dev)
	}
	d.Online(protocol.Info{DeviceID: "nC", Name: "old", Protocol: protocol.Version + 1}, Meta{})
	if dev, _ := d.Get("nC"); !dev.Online || dev.Error == "" {
		t.Fatalf("incompatible = %+v", dev)
	}
	if l := d.List(); len(l) != 2 || l[0].Info.Name != "box" {
		t.Fatalf("list = %+v", l)
	}
	d.Retain(map[string]bool{"nC": true})
	if _, ok := d.Get("nB"); ok || len(d.List()) != 1 {
		t.Fatal("retain kept a removed device")
	}
}

// remote is another device's riftd reachable through a fake dialer.
func remote(t *testing.T, h http.Handler) (Dialer, *string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	dialed := new(string)
	return Dialer{
		Dial: func(ctx context.Context, nodeID string, port int) (net.Conn, error) {
			*dialed = nodeID
			var d net.Dialer
			return d.DialContext(ctx, "tcp", strings.TrimPrefix(srv.URL, "http://"))
		},
		Token: func(context.Context) (string, error) { return "tok-1", nil },
	}, dialed
}

func TestProxy(t *testing.T) {
	var seen *http.Request
	var body string
	dialer, dialed := remote(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "nB", Protocol: protocol.Version}, Meta{})
	dir.Offline(protocol.Info{DeviceID: "nOff"}, Meta{}, "")
	dir.Online(protocol.Info{DeviceID: "nOld", Protocol: 0}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, dialer.Transport()))

	req := httptest.NewRequest(http.MethodPost, "/v1/devices/nB/v1/tasks?x=1", strings.NewReader(`{"prompt":"hi"}`))
	req.Header.Set("Authorization", "Rift from-the-desktop")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 201 || rec.Body.String() != `{"ok":true}` {
		t.Fatalf("forward = %d %s", rec.Code, rec.Body)
	}
	if *dialed != "nB" || seen.URL.Path != "/v1/tasks" || seen.URL.RawQuery != "x=1" || body != `{"prompt":"hi"}` || seen.Header.Get("Authorization") != "Rift tok-1" {
		t.Fatalf("remote saw %s %s?%s auth=%q body=%q dialed=%s", seen.Method, seen.URL.Path, seen.URL.RawQuery, seen.Header.Get("Authorization"), body, *dialed)
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/devices/nB/v1/commands?agent=claude-code&workdir=%2Fp", nil))
	if rec.Code != 201 || seen.URL.Path != "/v1/commands" || seen.URL.Query().Get("workdir") != "/p" {
		t.Fatalf("commands forward = %d, remote saw %s?%s", rec.Code, seen.URL.Path, seen.URL.RawQuery)
	}

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/v1/devices/nB/v1/projects", strings.NewReader(`{}`)))
		if rec.Code != 201 || seen.URL.Path != "/v1/projects" || seen.Method != method {
			t.Fatalf("projects %s forward = %d, remote saw %s %s", method, rec.Code, seen.Method, seen.URL.Path)
		}
	}

	for _, c := range []struct {
		method, path string
		want         int
	}{
		{http.MethodGet, "/v1/devices/nOff/v1/info", 502},
		{http.MethodGet, "/v1/devices/nOld/v1/info", 502},
		{http.MethodGet, "/v1/devices/nNope/v1/info", 404},
		{http.MethodPost, "/v1/devices/nB/v1/workdirs", 404},
		{http.MethodDelete, "/v1/devices/nB/v1/workdirs", 404},
		{http.MethodGet, "/v1/devices/nB/v1/devices", 404},
		{http.MethodPost, "/v1/devices/nB/v1/devices/join-command", 404},
		{http.MethodPost, "/v1/devices/nB/v1/commands", 404},
		{http.MethodPost, "/v1/devices/nB/v1/projects", 404},
		{http.MethodDelete, "/v1/devices/nB/v1/projects", 404},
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
	dialer, _ := remote(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = true }))
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "nB", Protocol: protocol.Version}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, dialer.Transport()))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/devices/nB/v1/tasks/../../../v1/devices", nil))
	if reached || rec.Code/100 == 2 {
		t.Fatalf("status %d, reached remote %v", rec.Code, reached)
	}
}

func TestProxyStreams(t *testing.T) {
	release := make(chan struct{})
	dialer, _ := remote(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: first\n\n"))
		w.(http.Flusher).Flush()
		<-release
	}))
	dir := NewDirectory(nil)
	dir.Online(protocol.Info{DeviceID: "nB", Protocol: protocol.Version}, Meta{})
	mux := http.NewServeMux()
	mux.Handle("/v1/devices/{id}/{rest...}", Proxy(dir, dialer.Transport()))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	defer close(release)

	resp, err := http.Get(srv.URL + "/v1/devices/nB/v1/events")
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

// staleConn mimics a pooled tailnet connection whose peer riftd restarted: reads fail with a reset.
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
	var hits int
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = io.WriteString(w, "{}")
	}))
	defer remote.Close()
	var conns []*bool
	d := Dialer{
		Dial: func(ctx context.Context, _ string, _ int) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, "tcp", remote.Listener.Addr().String())
			dead := new(bool)
			conns = append(conns, dead)
			return staleConn{c, dead}, err
		},
		Token: func(context.Context) (string, error) { return "tok", nil },
	}
	c := &http.Client{Transport: d.Transport()}
	for _, m := range []string{"GET", "POST"} {
		resp, err := c.Do(mustReq(t, "GET", "http://nB/v1/info", ""))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		for _, dead := range conns {
			*dead = true
		}
		resp, err = c.Do(mustReq(t, m, "http://nB/v1/tasks", `{"prompt":"x"}`))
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
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "{}")
	}))
	defer remote.Close()
	dials := 0
	d := Dialer{
		Dial: func(ctx context.Context, _ string, _ int) (net.Conn, error) {
			dials++
			return (&net.Dialer{}).DialContext(ctx, "tcp", remote.Listener.Addr().String())
		},
		Token: func(context.Context) (string, error) { return "tok", nil },
	}
	c := &http.Client{Transport: d.Transport()}
	get := func() {
		resp, err := c.Do(mustReq(t, "GET", "http://nB/v1/info", ""))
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
