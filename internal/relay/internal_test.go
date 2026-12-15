package relay

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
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
