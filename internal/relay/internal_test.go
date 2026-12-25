package relay

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
)

func TestDialInternal(t *testing.T) {
	var (
		mu    sync.Mutex
		usage = map[string]int64{}
	)
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			if cred == "credB" {
				return Caller{DeviceID: "dB", UserID: "owner", Kind: protocol.KindServer}, nil
			}
			return Caller{}, errors.New("bad cred")
		},
		AuthorizeDial: func(_ context.Context, c Caller, target string) (string, bool, error) {
			return "owner", (target == "dB" || target == "dC") && (c.UserID == "owner" || c.UserID == "guest"), nil
		},
		RecordUsage: func(uid string, up, down int64) {
			mu.Lock()
			usage[uid] += up + down
			mu.Unlock()
		},
		AcceptTimeout: 300 * time.Millisecond,
	})

	keyB, _ := peerlink.GenerateKey()
	pubB := keyB.Public().(ed25519.PublicKey)
	ln := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 20 * time.Millisecond})
	defer ln.Close()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") && ln.Online() })
	httpSrv := &http.Server{
		ConnContext: peerlink.ConnContext,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/hang" {
				<-r.Context().Done()
				return
			}
			_, _ = io.WriteString(w, "hello")
		}),
	}
	defer httpSrv.Close()
	go func() { _ = httpSrv.Serve(peerlink.NewTLSListener(ln, peerlink.ServerTLS(keyB, nil))) }()

	gw := Caller{DeviceID: "web-gateway", UserID: "guest", Kind: "gateway"}
	client := func(c Caller) *http.Client {
		keyG, _ := peerlink.GenerateKey()
		d := peerlink.NewDialer(peerlink.DialerOptions{
			Key:       keyG,
			DialRelay: func(ctx context.Context, id string) (net.Conn, error) { return hub.DialInternal(ctx, c, id) },
		})
		d.SetTargets([]peerlink.Target{{DeviceID: "dB", Pubkey: peerlink.EncodePubkey(pubB), RelayOnline: true}}, false, false, false)
		return &http.Client{Transport: d.Transport(func(context.Context) (string, error) { return "tok", nil })}
	}

	t.Run("allowed caller reaches the target and usage is recorded", func(t *testing.T) {
		hc := client(gw)
		resp, err := hc.Get("https://dB/v1/info")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		hc.CloseIdleConnections()
		if string(body) != "hello" {
			t.Fatalf("body = %q", body)
		}
		waitUntil(t, "usage", func() bool {
			mu.Lock()
			defer mu.Unlock()
			return usage["guest"] > 0
		})
		waitUntil(t, "stream released", func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			return len(hub.streams) == 0 && hub.callerCount["web-gateway"] == 0
		})
	})

	t.Run("refusals", func(t *testing.T) {
		cases := []struct {
			name   string
			caller Caller
			target string
			status int
		}{
			{"not allowed", Caller{DeviceID: "web-gateway", UserID: "stranger"}, "dB", http.StatusForbidden},
			{"empty target", gw, "", http.StatusForbidden},
			{"target offline", Caller{DeviceID: "web-gateway", UserID: "owner"}, "dC", http.StatusNotFound},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := hub.DialInternal(context.Background(), tc.caller, tc.target)
				var se *StatusError
				if !errors.As(err, &se) || se.Status != tc.status {
					t.Fatalf("err = %v, want status %d", err, tc.status)
				}
			})
		}
	})

	t.Run("kick share closes the internal stream", func(t *testing.T) {
		conn, err := hub.DialInternal(context.Background(), gw, "dB")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		hub.KickShare("dB", "guest")
		assertClosedSoon(t, conn)
		waitUntil(t, "stream released", func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			return len(hub.streams) == 0
		})
	})

	t.Run("kick user closes the internal stream", func(t *testing.T) {
		conn, err := hub.DialInternal(context.Background(), gw, "dB")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		hub.KickUser("guest")
		assertClosedSoon(t, conn)
	})

	t.Run("caller stream limit applies", func(t *testing.T) {
		hub.opt.MaxCallerStreams = 1
		defer func() { hub.opt.MaxCallerStreams = DefaultMaxCallerStreams }()
		c1, err := hub.DialInternal(context.Background(), gw, "dB")
		if err != nil {
			t.Fatal(err)
		}
		defer c1.Close()
		_, err = hub.DialInternal(context.Background(), gw, "dB")
		var se *StatusError
		if !errors.As(err, &se) || se.Status != http.StatusTooManyRequests {
			t.Fatalf("err = %v, want 429", err)
		}
	})

	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := hub.DialInternal(ctx, gw, "dB"); err == nil {
			t.Fatal("dial succeeded with cancelled context")
		}
	})
}

// gatedWriter holds a target's accept back at the moment riftd is about to take the connection over.
type gatedWriter struct {
	http.ResponseWriter
	reached chan<- struct{}
	open    <-chan struct{}
}

func (g gatedWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	g.reached <- struct{}{}
	<-g.open
	return http.NewResponseController(g.ResponseWriter).Hijack()
}

// lateCtx is a context that ends at the very moment someone starts waiting for it, once ripe says so.
type lateCtx struct {
	context.Context
	cancel context.CancelFunc
	ripe   func() bool
}

func (c lateCtx) Done() <-chan struct{} {
	if c.ripe() {
		c.cancel()
	}
	return c.Context.Done()
}

// A caller may go away just as the target accepts. It must not be handed a connection it no longer waits for, and the
// target must not be left holding one.
func TestCallerGoneAsTheTargetAccepts(t *testing.T) {
	reached, open := make(chan struct{}, 1), make(chan struct{})
	hub := NewHub(HubOptions{
		Authenticate: func(context.Context, string) (Caller, error) {
			return Caller{DeviceID: "dB", UserID: "owner", Kind: protocol.KindServer}, nil
		},
		AuthorizeDial: func(context.Context, Caller, string) (string, bool, error) { return "owner", true, nil },
	})
	defer hub.Close()
	var gated atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("stream") == "":
			hub.ServeListen(w, r)
		case gated.Load():
			hub.ServeAccept(gatedWriter{w, reached, open}, r)
		default:
			hub.ServeAccept(w, r)
		}
	}))
	defer srv.Close()
	ln := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 20 * time.Millisecond})
	defer ln.Close()
	go func() {
		for {
			if _, err := ln.Accept(); err != nil {
				return
			}
		}
	}()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
	gw := Caller{DeviceID: "gw", UserID: "owner"}

	gated.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error, 1)
	go func() {
		_, err := hub.DialInternal(ctx, gw, "dB")
		failed <- err
	}()
	<-reached
	cancel()
	if err := <-failed; err == nil {
		t.Fatal("dial succeeded with cancelled context")
	}
	close(open)
	gated.Store(false)
	waitUntil(t, "the accepted stream is let go", func() bool { return accepting() == 0 })

	for i := range 20 {
		ctx, cancel := context.WithCancel(context.Background())
		// The accepted connection is there already when the caller, now gone, starts to wait. Sending the target its
		// message looks at the context too, before there is anything to accept.
		late := lateCtx{ctx, cancel, func() bool {
			for end := time.Now().Add(60 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
				if accepting() > 0 {
					time.Sleep(10 * time.Millisecond)
					return true
				}
			}
			return false
		}}
		conn, err := hub.DialInternal(late, gw, "dB")
		if err == nil && ctx.Err() != nil {
			conn.Close()
			t.Fatalf("dial %d handed a connection to a caller that is gone", i)
		}
		if err == nil {
			conn.Close()
		}
		cancel()
	}
	waitUntil(t, "all accepted streams are let go", func() bool { return accepting() == 0 })
}

// accepting counts the streams a target still holds open here.
func accepting() int {
	buf := make([]byte, 4<<20)
	return strings.Count(string(buf[:runtime.Stack(buf, true)]), "ServeAccept(")
}

// assertClosedSoon fails unless reads on conn stop well before a 3-second deadline would end them.
func assertClosedSoon(t *testing.T, conn net.Conn) {
	t.Helper()
	start := time.Now()
	_ = conn.SetReadDeadline(start.Add(3 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("read succeeded after kick")
	}
	if time.Since(start) > time.Second {
		t.Fatal("connection was not closed by the kick")
	}
}
