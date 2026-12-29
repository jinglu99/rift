package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay/relaytest"
)

// often is how often the ends of a connection let each other hear from them in these tests, and gone how long silence
// may last then.
const (
	often = 200 * time.Millisecond
	gone  = quietPings * often
)

// beatServer is a rift-server for devices dA and dB; an old one knows nothing of beats, like those before decision 0244.
func beatServer(t *testing.T, old bool, ping time.Duration) (*Hub, *httptest.Server) {
	t.Helper()
	hub := NewHub(HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			if id, ok := strings.CutPrefix(cred, "cred"); ok {
				return Caller{DeviceID: "d" + id, UserID: "u1", Kind: protocol.KindComputer}, nil
			}
			return Caller{}, errors.New("bad cred")
		},
		AuthorizeDial: func(context.Context, Caller, string) (string, bool, error) { return "u1", true, nil },
		PingInterval:  ping,
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/relay/listen", hub.ServeListen)
	mux.HandleFunc("GET /v1/relay/dial", hub.ServeDial)
	mux.HandleFunc("GET /v1/relay/accept", hub.ServeAccept)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if old {
			r.Header.Del(beatHeader)
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
	})
	return hub, srv
}

func pathTo(t *testing.T, srv *httptest.Server) *relaytest.Path {
	return relaytest.New(t, srv.Listener.Addr().String())
}

func (h *Hub) control(id string) *controlConn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.controls[id]
}

func (h *Hub) streamCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.streams)
}

// device keeps dB online through url and counts how often it lost its control connection.
func device(t *testing.T, hub *Hub, url string, quiet time.Duration) (*Listener, *atomic.Int32) {
	t.Helper()
	lost := &atomic.Int32{}
	ln := Listen(context.Background(), ListenerOptions{ServerURL: url, Credential: "credB", BackoffBase: 20 * time.Millisecond, Quiet: quiet,
		OnOnline: func(on bool) {
			if !on {
				lost.Add(1)
			}
		}})
	t.Cleanup(func() { ln.Close() })
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") && ln.Online() })
	return ln, lost
}

func TestBrokenControlConnectionIsReplaced(t *testing.T) {
	t.Parallel()
	for _, old := range []bool{false, true} {
		t.Run(map[bool]string{false: "server with beats", true: "server from before beats"}[old], func(t *testing.T) {
			t.Parallel()
			hub, srv := beatServer(t, old, often)
			path := pathTo(t, srv)
			ln, lost := device(t, hub, path.URL, gone)
			time.Sleep(2 * often)
			before := hub.control("dB")

			if path.Break() == 0 {
				t.Fatal("nothing to break")
			}
			began := time.Now()
			waitUntil(t, "dB back online", func() bool {
				now := hub.control("dB")
				return now != nil && now != before && ln.Online()
			})
			if took := time.Since(began); took < gone/2 {
				t.Fatalf("gave up after %s, before the silence allowed", took)
			}
			go func() {
				if c, err := ln.Accept(); err == nil {
					_, _ = c.Write([]byte("hi"))
				}
			}()
			c, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
			if err != nil {
				t.Fatalf("dial after the reconnect: %v", err)
			}
			defer c.Close()
			if _, err := io.ReadFull(c, make([]byte, 2)); err != nil {
				t.Fatalf("read after the reconnect: %v", err)
			}
			n := lost.Load()
			time.Sleep(2 * gone)
			if lost.Load() != n {
				t.Fatal("the new connection was given up too")
			}
		})
	}
}

// A rift-server that never pings leaves a device with what it had before: it stays connected, and a broken connection
// is up to the system. This is also what shows that Break does what happened to devbox.
func TestServerThatNeverPingsIsNotGivenUp(t *testing.T) {
	t.Parallel()
	hub, srv := beatServer(t, true, time.Hour)
	path := pathTo(t, srv)
	ln, lost := device(t, hub, path.URL, gone)
	time.Sleep(3 * gone)
	if lost.Load() != 0 {
		t.Fatal("a silent but working connection was given up")
	}
	path.Break()
	time.Sleep(3 * gone)
	if lost.Load() != 0 || !ln.Online() {
		t.Fatal("noticed a broken connection without anything to go by")
	}
}

// Devices from before beats answer pings on their control connection, so rift-server alone can tell that they are gone.
func TestServerNoticesABrokenDevice(t *testing.T) {
	t.Parallel()
	hub, srv := beatServer(t, false, often)
	path := pathTo(t, srv)
	ws, _, err := websocket.Dial(context.Background(), wsEndpoint(path.URL, "/v1/relay/listen"),
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer credB"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	go func() { _, _, _ = ws.Read(context.Background()) }()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
	time.Sleep(3 * gone)
	if !hub.IsOnline("dB") {
		t.Fatal("a device that answers was given up")
	}
	path.Break()
	waitUntil(t, "dB offline", func() bool { return !hub.IsOnline("dB") })
}

// openStream opens one from dA to dB, each through its own way to rift-server. An old end is a device from before beats.
func openStream(t *testing.T, hub *Hub, srv, a, b string, oldA, oldB bool) (from, to net.Conn) {
	t.Helper()
	accepted := make(chan net.Conn, 1)
	if oldB {
		ws, _, err := websocket.Dial(context.Background(), wsEndpoint(srv, "/v1/relay/listen"),
			&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer credB"}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ws.CloseNow() })
		go func() {
			for {
				_, data, err := ws.Read(context.Background())
				if err != nil {
					return
				}
				var msg protocol.RelayControl
				if json.Unmarshal(data, &msg) == nil && msg.Type == "incoming" {
					accepted <- oldStream(t, b, "/v1/relay/accept?stream="+url.QueryEscape(msg.Stream), "credB")
				}
			}
		}()
		waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
	} else {
		ln, _ := device(t, hub, b, gone)
		go func() {
			if c, err := ln.Accept(); err == nil {
				accepted <- c
			}
		}()
	}
	if oldA {
		from = oldStream(t, a, "/v1/relay/dial?device=dB", "credA")
	} else {
		var err error
		if from, err = Dial(context.Background(), nil, a, "credA", "dB"); err != nil {
			t.Fatal(err)
		}
	}
	to = <-accepted
	if from == nil || to == nil {
		t.FailNow()
	}
	t.Cleanup(func() { from.Close(); to.Close() })
	echo(t, from, to)
	echo(t, to, from)
	return from, to
}

// oldStream opens an end of a stream as devices did before decision 0244.
func oldStream(t *testing.T, server, path, cred string) net.Conn {
	ws, _, err := websocket.Dial(context.Background(), wsEndpoint(server, path),
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + cred}}})
	if err != nil {
		t.Errorf("open a stream the old way: %v", err)
		return nil
	}
	return streamConn(ws, "old")
}

func echo(t *testing.T, from, to net.Conn) {
	t.Helper()
	go func() { _, _ = from.Write([]byte("ping")) }()
	buf := make([]byte, 4)
	_ = to.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(to, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("got %q, %v", buf, err)
	}
	_ = to.SetReadDeadline(time.Time{})
}

func TestBrokenStreamEndsAtBothEnds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		breakA     bool
		oldA, oldB bool
	}{
		{"caller lost", true, false, false},
		{"target lost", false, false, false},
		{"caller lost, target from before beats", true, false, true},
		{"target lost, caller from before beats", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hub, srv := beatServer(t, false, often)
			a, b := pathTo(t, srv), pathTo(t, srv)
			from, to := openStream(t, hub, srv.URL, a.URL, b.URL, tc.oldA, tc.oldB)
			ended := make(chan string, 2)
			for name, c := range map[string]net.Conn{"caller": from, "target": to} {
				go func() {
					_, _ = c.Read(make([]byte, 1))
					ended <- name
				}()
			}
			time.Sleep(2 * gone)
			if len(ended) != 0 {
				t.Fatalf("the %s end of a working stream was closed", <-ended)
			}
			if tc.breakA {
				a.Break()
			} else {
				b.Break()
			}
			for range 2 {
				select {
				case <-ended:
				case <-time.After(5 * time.Second):
					t.Fatal("an end still waits for a stream that is broken")
				}
			}
			waitUntil(t, "stream released", func() bool { return hub.streamCount() == 0 })
		})
	}
}

// The web gateway's end is inside rift-server, so only the device's end can break.
func TestBrokenStreamOfTheGatewayEnds(t *testing.T) {
	t.Parallel()
	hub, srv := beatServer(t, false, often)
	path := pathTo(t, srv)
	ln, _ := device(t, hub, path.URL, gone)
	go func() {
		if c, err := ln.Accept(); err == nil {
			_, _ = io.Copy(io.Discard, c)
		}
	}()
	c, err := hub.DialInternal(context.Background(), Caller{DeviceID: "web-gateway", UserID: "u1"}, "dB")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	path.Break()
	assertEnds(t, c)
}

func assertEnds(t *testing.T, c net.Conn) {
	t.Helper()
	ended := make(chan error, 1)
	go func() {
		_, err := c.Read(make([]byte, 1))
		ended <- err
	}()
	select {
	case err := <-ended:
		if err == nil {
			t.Fatal("read something from a broken stream")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still waits for a stream that is broken")
	}
}

// Where either end does not know beats, streams go on as they did: a quiet one is left alone and stays usable.
func TestQuietStreamWithAnOldEndStaysUsable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                  string
		oldServer, oldA, oldB bool
	}{
		{"old server", true, false, false},
		{"old caller", false, true, false},
		{"old target", false, false, true},
		{"old devices", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hub, srv := beatServer(t, tc.oldServer, often)
			from, to := openStream(t, hub, srv.URL, srv.URL, srv.URL, tc.oldA, tc.oldB)
			time.Sleep(4 * gone)
			echo(t, from, to)
			echo(t, to, from)
		})
	}
}

// While the receiver does not read, the sender's bytes pile up all the way back and rift-server cannot hear it. That may
// last longer than silence may, and than the 5 seconds a WebSocket allows for answering a ping.
func TestSlowReceiverKeepsItsStream(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		oldA, oldB bool
	}{{"devices with beats", false, false}, {"sender from before beats", true, false}, {"receiver from before beats", false, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hub, srv := beatServer(t, false, often)
			from, to := openStream(t, hub, srv.URL, srv.URL, srv.URL, tc.oldA, tc.oldB)
			sent := make([]byte, 32<<20)
			_, _ = rand.Read(sent)
			wrote := make(chan error, 1)
			go func() {
				_, err := from.Write(sent)
				wrote <- err
			}()
			select {
			case err := <-wrote:
				t.Fatalf("the sender was not held up (%v)", err)
			case <-time.After(6500 * time.Millisecond):
			}
			got := make([]byte, len(sent))
			if _, err := io.ReadFull(to, got); err != nil {
				t.Fatalf("receive: %v", err)
			}
			if err := <-wrote; err != nil {
				t.Fatalf("send: %v", err)
			}
			if !bytes.Equal(sent, got) {
				t.Fatal("what arrived is not what was sent")
			}
			echo(t, to, from)
		})
	}
}

// One message takes longer than silence may last, but its bytes keep coming.
func TestSlowNetworkKeepsItsConnections(t *testing.T) {
	t.Parallel()
	hub, srv := beatServer(t, false, often)
	path := pathTo(t, srv)
	from, to := openStream(t, hub, srv.URL, path.URL, path.URL, false, false)
	control := hub.control("dB")
	path.Slow(40 << 10)
	sent := make([]byte, 150<<10)
	began := time.Now()
	go func() { _, _ = from.Write(sent) }()
	if _, err := io.ReadFull(to, make([]byte, len(sent))); err != nil {
		t.Fatalf("receive: %v", err)
	}
	if took := time.Since(began); took < 3*gone {
		t.Fatalf("took only %s, too fast to show anything", took)
	}
	if hub.control("dB") != control {
		t.Fatal("the control connection was given up")
	}
}

// Connections that end right after they were made are tried less and less often.
func TestConnectionsThatDoNotLastAreRetriedLessOften(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if ws, err := websocket.Accept(w, r, nil); err == nil {
			_ = ws.Close(websocket.StatusGoingAway, "")
		}
	}))
	defer srv.Close()
	ln := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 20 * time.Millisecond})
	defer ln.Close()
	time.Sleep(1500 * time.Millisecond)
	if n := asked.Load(); n < 3 || n > 9 {
		t.Fatalf("connected %d times, want about 7", n)
	}
}

// What was under way on a broken connection fails; a request that may have been carried out is not sent again.
func TestRequestOnABrokenConnectionFailsOnce(t *testing.T) {
	t.Parallel()
	hub, srv := beatServer(t, false, often)
	path := pathTo(t, srv)
	ln, _ := device(t, hub, srv.URL, gone)
	keyA, _ := peerlink.GenerateKey()
	keyB, _ := peerlink.GenerateKey()
	var began atomic.Int32
	web := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/warm" {
			return
		}
		began.Add(1)
		if r.URL.Path == "/half" {
			_, _ = io.WriteString(w, "half of the answer")
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	})}
	defer web.Close()
	go func() { _ = web.Serve(peerlink.NewTLSListener(ln, peerlink.ServerTLS(keyB, nil))) }()
	d := peerlink.NewDialer(peerlink.DialerOptions{Key: keyA, DialRelay: func(ctx context.Context, id string) (net.Conn, error) {
		return Dial(ctx, nil, path.URL, "credA", id)
	}})
	d.SetTargets([]peerlink.Target{{DeviceID: "dB", Pubkey: peerlink.EncodePubkey(keyB.Public().(ed25519.PublicKey)), RelayOnline: true}}, false, false, false)
	token := func(context.Context) (string, error) { return "tok", nil }

	for _, tc := range []struct {
		name string
		rt   http.RoundTripper
		path string
	}{
		{"write", d.Transport(token), "/write"},
		{"model request on a connection used before", d.StreamTransport(token), "/model"},
		{"half an answer", d.StreamTransport(token), "/half"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hc := &http.Client{Transport: tc.rt}
			if resp, err := hc.Post("https://dB/warm", "text/plain", strings.NewReader("x")); err != nil {
				t.Fatal(err)
			} else {
				resp.Body.Close()
			}
			began.Store(0)
			done := make(chan error, 1)
			go func() {
				resp, err := hc.Post("https://dB"+tc.path, "text/plain", strings.NewReader("do it"))
				if err == nil {
					_, err = io.ReadAll(resp.Body)
					resp.Body.Close()
				}
				done <- err
			}()
			waitUntil(t, "the request arrives", func() bool { return began.Load() == 1 })
			time.Sleep(often)
			path.Break()
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("a request cut off in the middle counts as answered")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the request still waits for an answer")
			}
			time.Sleep(gone)
			if n := began.Load(); n != 1 {
				t.Fatalf("the request was carried out %d times", n)
			}
		})
	}
}
