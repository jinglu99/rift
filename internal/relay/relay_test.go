package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
)

func testHubServer(t *testing.T, opt HubOptions) (*Hub, *httptest.Server) {
	t.Helper()
	h := NewHub(opt)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/relay/listen", h.ServeListen)
	mux.HandleFunc("GET /v1/relay/dial", h.ServeDial)
	mux.HandleFunc("GET /v1/relay/accept", h.ServeAccept)
	srv := httptest.NewServer(mux)
	t.Cleanup(func() {
		h.Close()
		srv.Close()
	})
	return h, srv
}

func waitUntil(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !cond(); time.Sleep(15 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", desc)
		}
	}
}

func TestRelayEndToEndCiphertextAndUsage(t *testing.T) {
	var (
		mu       sync.Mutex
		seenWire bytes.Buffer
		usageUp  int64
		usageDn  int64
		usageUID string
	)
	callers := map[string]Caller{
		"credA": {DeviceID: "dA", UserID: "u1", Kind: protocol.KindComputer},
		"credB": {DeviceID: "dB", UserID: "u1", Kind: protocol.KindServer},
	}
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			c, ok := callers[cred]
			if !ok {
				return Caller{}, errors.New("bad cred")
			}
			return c, nil
		},
		AuthorizeDial: func(_ context.Context, caller Caller, target string) (string, bool, error) {
			return "u1", target == "dB", nil
		},
		RecordUsage: func(uid string, up, down int64) {
			mu.Lock()
			usageUID = uid
			usageUp += up
			usageDn += down
			mu.Unlock()
		},
		ObserveRelayed: func(b []byte) {
			mu.Lock()
			seenWire.Write(b)
			mu.Unlock()
		},
	})

	keyA, _ := peerlink.GenerateKey()
	keyB, _ := peerlink.GenerateKey()
	pubB := keyB.Public().(ed25519.PublicKey)

	ln := Listen(context.Background(), ListenerOptions{
		ServerURL:   srv.URL,
		Credential:  "credB",
		BackoffBase: 20 * time.Millisecond,
	})
	defer ln.Close()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") && ln.Online() })

	// Run a real mutual TLS 1.3 HTTP server behind the relay listener.
	const secretReply = "SUPER_SECRET_PLAINTEXT_PAYLOAD_999"
	const secretHeader = "Rift SECRET_IDENTITY_TOKEN_777"
	httpSrv := &http.Server{
		ConnContext: peerlink.ConnContext,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if peerlink.SourceFromContext(r.Context()) != peerlink.SourceRelay {
				http.Error(w, "expected relay source", 500)
				return
			}
			if r.Header.Get("Authorization") != secretHeader {
				http.Error(w, "bad auth", 403)
				return
			}
			_, _ = io.WriteString(w, secretReply)
		}),
	}
	defer httpSrv.Close()
	go func() { _ = httpSrv.Serve(peerlink.NewTLSListener(ln, peerlink.ServerTLS(keyB, nil))) }()

	d := peerlink.NewDialer(peerlink.DialerOptions{
		Key: keyA,
		DialRelay: func(ctx context.Context, devID string) (net.Conn, error) {
			return Dial(ctx, nil, srv.URL, "credA", devID)
		},
	})
	d.SetTargets([]peerlink.Target{{DeviceID: "dB", Pubkey: peerlink.EncodePubkey(pubB), RelayOnline: true}}, false, false, false)

	hc := &http.Client{Transport: d.Transport(func(context.Context) (string, error) { return "SECRET_IDENTITY_TOKEN_777", nil })}
	resp, err := hc.Get("https://dB/v1/info")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	hc.CloseIdleConnections()
	if resp.StatusCode != 200 || string(body) != secretReply {
		t.Fatalf("resp = %d %q", resp.StatusCode, body)
	}

	// Wait for splice cleanup & usage callback.
	waitUntil(t, "usage recorded", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return usageUp > 0 && usageDn > 0
	})

	mu.Lock()
	wire := seenWire.String()
	uid, up, dn := usageUID, usageUp, usageDn
	mu.Unlock()
	if uid != "u1" || up == 0 || dn == 0 {
		t.Fatalf("usage = (%s, %d, %d)", uid, up, dn)
	}
	if strings.Contains(wire, secretReply) || strings.Contains(wire, "SECRET_IDENTITY_TOKEN_777") {
		t.Fatal("plaintext or token leaked through relay server")
	}
}

func TestRelayAuthErrorsLimitsAndSingleUse(t *testing.T) {
	callers := map[string]Caller{
		"credA":     {DeviceID: "dA", UserID: "u1", Kind: protocol.KindComputer},
		"credB":     {DeviceID: "dB", UserID: "u1", Kind: protocol.KindServer},
		"credPhone": {DeviceID: "dP", UserID: "u1", Kind: protocol.KindPhone},
	}
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			c, ok := callers[cred]
			if !ok {
				return Caller{}, errors.New("bad")
			}
			return c, nil
		},
		AuthorizeDial: func(_ context.Context, caller Caller, target string) (string, bool, error) {
			return "u1", target == "dB", nil
		},
		MaxPendingPerTarget: 1,
		PendingWait:         30 * time.Millisecond,
		AcceptTimeout:       120 * time.Millisecond,
	})

	// Bad cred -> 401 before upgrade.
	for _, path := range []string{"/v1/relay/listen", "/v1/relay/dial?device=dB", "/v1/relay/accept?stream=abc"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without cred = %d, want 401", path, resp.StatusCode)
		}
	}

	// Phone cannot listen -> 403.
	req, _ := http.NewRequest("GET", srv.URL+"/v1/relay/listen", nil)
	req.Header.Set("Authorization", "Bearer credPhone")
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("phone listen = %d, want 403", resp.StatusCode)
	}

	// Unauthorized target -> 403.
	if _, err := Dial(context.Background(), nil, srv.URL, "credA", "dForbidden"); err == nil || !strings.Contains(err.Error(), "没有权限") {
		t.Fatalf("unauthorized dial err = %v", err)
	}

	// Offline target -> 404.
	_, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusNotFound {
		t.Fatalf("offline dial err = %v, want 404", err)
	}

	// Online target that never accepts -> 504; second concurrent pending -> 429.
	wsB, err := dialWS(context.Background(), nil, srv.URL, "/v1/relay/listen", "credB")
	if err != nil {
		t.Fatal(err)
	}
	defer wsB.CloseNow()
	waitUntil(t, "dB registered", func() bool { return hub.IsOnline("dB") })

	firstDone := make(chan error, 1)
	go func() {
		_, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
		firstDone <- err
	}()
	// Wait for incoming notification on B so first pending stream is definitely registered.
	_, rawMsg, err := wsB.Read(context.Background())
	if err != nil || !strings.Contains(string(rawMsg), `"incoming"`) {
		t.Fatalf("expected incoming control msg, got %q err=%v", rawMsg, err)
	}
	// Second dial exceeds MaxPendingPerTarget=1 past PendingWait -> 429 (checked without the client retry loop).
	_, err2 := dialWS(context.Background(), nil, srv.URL, "/v1/relay/dial?device=dB", "credA")
	if !errors.As(err2, &se) || se.Status != http.StatusTooManyRequests {
		t.Fatalf("second pending dial err = %v, want 429", err2)
	}
	// First dial times out -> 504.
	if err1 := <-firstDone; !errors.As(err1, &se) || se.Status != http.StatusGatewayTimeout {
		t.Fatalf("unaccepted dial err = %v, want 504", err1)
	}
}

func TestRelayControlReplacedTrustChangedAndKick(t *testing.T) {
	callers := map[string]Caller{
		"credA": {DeviceID: "dA", UserID: "uGuest", Kind: protocol.KindComputer},
		"credB": {DeviceID: "dB", UserID: "uOwner", Kind: protocol.KindServer},
	}
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			c, ok := callers[cred]
			if !ok {
				return Caller{}, errors.New("bad")
			}
			return c, nil
		},
		AuthorizeDial: func(_ context.Context, caller Caller, target string) (string, bool, error) {
			return "uOwner", target == "dB", nil
		},
	})

	var replaced1, trustHit atomic.Int32
	ln1 := Listen(context.Background(), ListenerOptions{
		ServerURL:      srv.URL,
		Credential:     "credB",
		BackoffBase:    20 * time.Millisecond,
		OnReplaced:     func() { replaced1.Add(1) },
		OnTrustChanged: func() { trustHit.Add(1) },
	})
	defer ln1.Close()
	waitUntil(t, "ln1 online", func() bool { return ln1.Online() })

	hub.NotifyTrustChanged("dB")
	waitUntil(t, "trust_changed delivered", func() bool { return trustHit.Load() == 1 })

	// Second control connection for same device replaces the first.
	ln2 := Listen(context.Background(), ListenerOptions{
		ServerURL:   srv.URL,
		Credential:  "credB",
		BackoffBase: 20 * time.Millisecond,
	})
	defer ln2.Close()
	waitUntil(t, "ln1 replaced", func() bool { return replaced1.Load() == 1 && ln2.Online() })

	// Open a live stream and verify KickShare tears it down immediately.
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln2.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	clientConn, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
	if err != nil {
		t.Fatal(err)
	}
	defer clientConn.Close()
	serverConn := <-accepted
	defer serverConn.Close()

	// KickShare immediately drops the stream.
	hub.KickShare("dB", "uGuest")
	_ = clientConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var buf [8]byte
	if _, err := clientConn.Read(buf[:]); err == nil {
		t.Fatal("expected stream closed immediately after KickShare")
	}
}

func TestRelayIdleTimeout(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var mu sync.Mutex
	callers := map[string]Caller{
		"credA": {DeviceID: "dA", UserID: "u1", Kind: protocol.KindComputer},
		"credB": {DeviceID: "dB", UserID: "u1", Kind: protocol.KindServer},
	}
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) { return callers[cred], nil },
		AuthorizeDial: func(_ context.Context, _ Caller, target string) (string, bool, error) {
			return "u1", target == "dB", nil
		},
		IdleTimeout: 50 * time.Millisecond,
		Now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		},
	})
	ln := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 10 * time.Millisecond})
	defer ln.Close()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })

	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			accepted <- c
		}
	}()
	cc, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	sc := <-accepted
	defer sc.Close()

	// Advance fake clock past IdleTimeout -> stream closes.
	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	_ = cc.SetReadDeadline(time.Now().Add(2 * time.Second))
	var b [8]byte
	if _, err := cc.Read(b[:]); err == nil {
		t.Fatal("expected stream closed on idle timeout")
	}
}

// net/http interrupts its background read with a past deadline on every Hijack, so a deadline must not end the stream.
func TestRelayStreamSurvivesDeadline(t *testing.T) {
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			return map[string]Caller{"credA": {DeviceID: "dA", UserID: "u1"}, "credB": {DeviceID: "dB", UserID: "u1"}}[cred], nil
		},
		AuthorizeDial: func(_ context.Context, _ Caller, target string) (string, bool, error) {
			return "u1", target == "dB", nil
		},
	})
	ln := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 10 * time.Millisecond})
	defer ln.Close()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			accepted <- c
		}
	}()
	cc, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
	if err != nil {
		t.Fatal(err)
	}
	defer cc.Close()
	sc := <-accepted
	defer sc.Close()
	if !peerlink.IsRelayAddr(sc.RemoteAddr()) {
		t.Fatalf("accepted stream remote addr = %v", sc.RemoteAddr())
	}

	for _, side := range []struct {
		name     string
		mine, to net.Conn
	}{{"dialer", cc, sc}, {"listener", sc, cc}} {
		t.Run(side.name, func(t *testing.T) {
			errc := make(chan error, 1)
			go func() {
				var b [1]byte
				_, err := side.mine.Read(b[:])
				errc <- err
			}()
			time.Sleep(20 * time.Millisecond)
			_ = side.mine.SetReadDeadline(time.Unix(1, 0))
			var ne net.Error
			if err := <-errc; !errors.As(err, &ne) || !ne.Timeout() {
				t.Fatalf("interrupted read = %v, want a timeout", err)
			}
			_ = side.mine.SetReadDeadline(time.Time{})
			go func() { _, _ = side.to.Write([]byte("ping")) }()
			got := make([]byte, 4)
			if _, err := io.ReadFull(side.mine, got); err != nil || string(got) != "ping" {
				t.Fatalf("after the deadline: %q %v", got, err)
			}
			go func() { _, _ = side.mine.Write([]byte("pong")) }()
			if _, err := io.ReadFull(side.to, got); err != nil || string(got) != "pong" {
				t.Fatalf("other way after the deadline: %q %v", got, err)
			}
		})
	}

	_ = cc.Close()
	_ = sc.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := sc.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("read after the far end closed = %v, want EOF", err)
	}
}
