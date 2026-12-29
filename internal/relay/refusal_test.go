package relay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

// A device logs out over a 401, so that may only be said of a credential that was looked up (decision 0253).
func TestAFailedLookupIsNoRefusal(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"not valid", ErrUnauthorized, http.StatusUnauthorized},
		{"cannot look", errors.New("find credential: sql: database is closed"), http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, srv := testHubServer(t, HubOptions{
				Authenticate:  func(context.Context, string) (Caller, error) { return Caller{}, tc.err },
				AuthorizeDial: func(context.Context, Caller, string) (string, bool, error) { return "u1", true, nil },
			})
			for _, path := range []string{"/v1/relay/listen", "/v1/relay/dial?device=dB", "/v1/relay/accept?stream=abc"} {
				resp, err := http.Get(srv.URL + path)
				if err != nil {
					t.Fatal(err)
				}
				resp.Body.Close()
				if resp.StatusCode != tc.status {
					t.Errorf("%s = %d, want %d", path, resp.StatusCode, tc.status)
				}
			}
		})
	}
}

// The listener goes on when the refusal turns out to be none, and ends when it is one.
func TestListenerAsksWhetherItIsRefused(t *testing.T) {
	var refuse atomic.Bool
	refuse.Store(true)
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(context.Context, string) (Caller, error) {
			if refuse.Load() {
				return Caller{}, ErrUnauthorized
			}
			return Caller{DeviceID: "dB", UserID: "u1", Kind: protocol.KindServer}, nil
		},
		AuthorizeDial: func(context.Context, Caller, string) (string, bool, error) { return "u1", true, nil },
	})
	var asked atomic.Int64
	ln := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 10 * time.Millisecond,
		OnUnauthorized: func() bool {
			if asked.Add(1) == 2 {
				refuse.Store(false)
			}
			return false
		}})
	defer ln.Close()
	waitUntil(t, "the device to be online after all", func() bool { return hub.IsOnline("dB") })
	if n := asked.Load(); n != 2 {
		t.Errorf("asked %d times", n)
	}

	refuse.Store(true)
	gone := Listen(context.Background(), ListenerOptions{ServerURL: srv.URL, Credential: "credB", BackoffBase: 10 * time.Millisecond, OnUnauthorized: func() bool { return true }})
	defer gone.Close()
	select {
	case <-gone.done:
	case <-time.After(5 * time.Second):
		t.Fatal("still trying with a credential that is not valid")
	}
}

// takeIncoming reads what the hub tells a device until it is about a stream.
func takeIncoming(t *testing.T, l *link) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		_, raw, err := l.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var msg protocol.RelayControl
		if json.Unmarshal(raw, &msg) == nil && msg.Type == "incoming" {
			return msg.Stream
		}
	}
}

func listenAs(t *testing.T, base, cred string) *link {
	t.Helper()
	l, err := dialWS(context.Background(), nil, base, "/v1/relay/listen", cred)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.CloseNow() })
	return l
}

// Whoever waits for a device that leaves hears so at once: the one it was told of, and the one waiting for its turn.
func TestWaitingEndsWhenTheDeviceLeaves(t *testing.T) {
	for _, tc := range []struct {
		name  string
		leave func(hub *Hub, l *link)
	}{
		{"disconnects", func(_ *Hub, l *link) { _ = l.CloseNow() }},
		{"is removed", func(hub *Hub, _ *link) { hub.KickDevice("dB") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub, base := closingHub(t, HubOptions{MaxPendingPerTarget: 1})
			b := listenAs(t, base, "credB")
			waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
			errs := make(chan error, 2)
			dial := func() {
				c, err := hub.DialInternal(context.Background(), Caller{DeviceID: "web", UserID: "u1"}, "dB")
				if c != nil {
					_ = c.Close()
				}
				errs <- err
			}
			go dial()
			takeIncoming(t, b)
			go dial()
			time.Sleep(50 * time.Millisecond)

			tc.leave(hub, b)
			late := time.After(2 * time.Second)
			for range 2 {
				select {
				case err := <-errs:
					var se *StatusError
					if !errors.As(err, &se) || se.Status != http.StatusNotFound {
						t.Errorf("told %v", err)
					}
				case <-late:
					t.Fatal("still waiting for a device that is gone")
				}
			}
			hub.mu.Lock()
			defer hub.mu.Unlock()
			if len(hub.pending) != 0 || hub.pendingCount["dB"] != 0 {
				t.Errorf("%d still pending, %d counted", len(hub.pending), hub.pendingCount["dB"])
			}
		})
	}
}

// A device that only connects anew still takes the stream it was told of over the connection before.
func TestAStreamOutlivesTheConnectionItWasToldOver(t *testing.T) {
	hub, base := closingHub(t, HubOptions{})
	b := listenAs(t, base, "credB")
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
	done := make(chan error, 1)
	go func() {
		c, err := hub.DialInternal(context.Background(), Caller{DeviceID: "web", UserID: "u1"}, "dB")
		if c != nil {
			_ = c.Close()
		}
		done <- err
	}()
	stream := takeIncoming(t, b)
	listenAs(t, base, "credB")
	// The first one has been told that it was replaced, and is closed.
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, _, err := b.Read(ctx)
		cancel()
		if err != nil {
			break
		}
	}
	select {
	case err := <-done:
		t.Fatalf("given up although the device is there: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	l, err := dialWS(context.Background(), nil, base, "/v1/relay/accept?stream="+stream, "credB")
	if err != nil {
		t.Fatal(err)
	}
	defer l.CloseNow()
	// It answers when the other end hangs up.
	go func() { _, _, _ = l.Read(context.Background()) }()
	if err := <-done; err != nil {
		t.Errorf("not connected: %v", err)
	}
}
