package relay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

func closingHub(t *testing.T, opt HubOptions) (*Hub, string) {
	t.Helper()
	opt.Authenticate = func(_ context.Context, cred string) (Caller, error) {
		switch cred {
		case "credA":
			return Caller{DeviceID: "dA", UserID: "u1", Kind: protocol.KindComputer}, nil
		case "credB":
			return Caller{DeviceID: "dB", UserID: "u1", Kind: protocol.KindServer}, nil
		}
		return Caller{}, errors.New("bad")
	}
	opt.AuthorizeDial = func(context.Context, Caller, string) (string, bool, error) { return "u1", true, nil }
	hub, srv := testHubServer(t, opt)
	return hub, srv.URL
}

func isClosing(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusServiceUnavailable
}

// rift-server stops while one stream waits for its device to accept it and another for a pending slot: both are told so
// at once, and a device that accepts only then is turned away.
func TestClosingWhileADeviceIsBeingReached(t *testing.T) {
	hub, base := closingHub(t, HubOptions{MaxPendingPerTarget: 1, AcceptTimeout: 2 * time.Second})
	wsB, err := dialWS(context.Background(), nil, base, "/v1/relay/listen", "credB")
	if err != nil {
		t.Fatal(err)
	}
	defer wsB.CloseNow()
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
	var msg protocol.RelayControl
	for msg.Type != "incoming" {
		_, raw, err := wsB.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(raw, &msg)
	}
	go dial()
	time.Sleep(50 * time.Millisecond)

	go hub.Close()
	for range 2 {
		select {
		case err := <-errs:
			if !isClosing(err) {
				t.Errorf("told %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("still waiting for a device")
		}
	}
	if ws, err := dialWS(context.Background(), nil, base, "/v1/relay/accept?stream="+msg.Stream, "credB"); !isClosing(err) {
		if ws != nil {
			_ = ws.CloseNow()
		}
		t.Errorf("accepting after that: %v", err)
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	if len(hub.pending) != 0 || hub.pendingCount["dB"] != 0 {
		t.Errorf("%d still pending, %d counted", len(hub.pending), hub.pendingCount["dB"])
	}
}

// The same at any moment of many streams being opened.
func TestClosingAmidManyDials(t *testing.T) {
	for i := range 20 {
		hub, base := closingHub(t, HubOptions{MaxPendingPerTarget: 4, AcceptTimeout: 300 * time.Millisecond})
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		ln := Listen(ctx, ListenerOptions{ServerURL: base, Credential: "credB", BackoffBase: 20 * time.Millisecond})
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				_ = c.Close()
			}
		}()
		waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
		var wg sync.WaitGroup
		for n := range 24 {
			wg.Go(func() {
				if n%2 == 0 {
					if c, err := hub.DialInternal(ctx, Caller{DeviceID: "web", UserID: "u1"}, "dB"); err == nil {
						_ = c.Close()
					}
				} else if c, err := Dial(ctx, nil, base, "credA", "dB"); err == nil {
					_ = c.Close()
				}
			})
		}
		time.Sleep(time.Duration(i) * 500 * time.Microsecond)
		hub.Close()
		wg.Wait()
		if ctx.Err() != nil {
			t.Fatal("somebody waited until the end")
		}
		_ = ln.Close()
		cancel()
	}
}
