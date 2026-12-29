package relay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

// A dial that finds every pending slot taken waits for one to free up instead of being refused at once (decision 0233).
func TestQueuedDialGetsSlotWithinPendingWait(t *testing.T) {
	callers := map[string]Caller{"credA": {DeviceID: "dA", UserID: "u1", Kind: protocol.KindComputer}, "credB": {DeviceID: "dB", UserID: "u1", Kind: protocol.KindServer}}
	hub, srv := testHubServer(t, HubOptions{
		Authenticate: func(_ context.Context, cred string) (Caller, error) {
			c, ok := callers[cred]
			if !ok {
				return Caller{}, errors.New("bad")
			}
			return c, nil
		},
		AuthorizeDial:       func(context.Context, Caller, string) (string, bool, error) { return "u1", true, nil },
		MaxPendingPerTarget: 1,
		PendingWait:         500 * time.Millisecond,
		AcceptTimeout:       time.Second,
	})
	wsB, err := dialWS(context.Background(), nil, srv.URL, "/v1/relay/listen", "credB")
	if err != nil {
		t.Fatal(err)
	}
	defer wsB.CloseNow()
	waitUntil(t, "dB online", func() bool { return hub.IsOnline("dB") })
	incoming := func() string {
		t.Helper()
		for {
			_, raw, err := wsB.Read(context.Background())
			if err != nil {
				t.Fatalf("read control: %v", err)
			}
			var msg protocol.RelayControl
			if json.Unmarshal(raw, &msg) == nil && msg.Type == "incoming" {
				return msg.Stream
			}
		}
	}
	ctx1, cancel1 := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() {
		c, err := Dial(ctx1, nil, srv.URL, "credA", "dB")
		if c != nil {
			_ = c.Close()
		}
		first <- err
	}()
	incoming()
	second := make(chan net.Conn, 1)
	secondErr := make(chan error, 1)
	go func() {
		c, err := Dial(context.Background(), nil, srv.URL, "credA", "dB")
		if err != nil {
			secondErr <- err
			return
		}
		second <- c
	}()
	select {
	case err := <-secondErr:
		t.Fatalf("second dial failed before a slot was free: %v", err)
	case c := <-second:
		_ = c.Close()
		t.Fatal("second dial got a connection before a slot was free")
	case <-time.After(80 * time.Millisecond):
	}
	// Letting the first caller go frees its pending slot, so the second dial is taken.
	cancel1()
	if err := <-first; err == nil {
		t.Fatal("first dial succeeded after it was cancelled")
	}
	sid := incoming()
	wsA, err := dialWS(context.Background(), nil, srv.URL, "/v1/relay/accept?stream="+sid, "credB")
	if err != nil {
		t.Fatalf("accept second stream: %v", err)
	}
	defer wsA.CloseNow()
	select {
	case c := <-second:
		_ = c.Close()
	case err := <-secondErr:
		t.Fatalf("second dial: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("second dial did not get the freed slot")
	}
}

// The device retries a refused dial on its own (decision 0233).
func TestDialRetriesWhenRefused(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if hits.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":"中转连接数已达上限，请稍后再试"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"error":"这台设备现在不在线"}`)
	}))
	defer srv.Close()
	_, err := Dial(context.Background(), nil, srv.URL, "cred", "dB")
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusNotFound || hits.Load() != 2 {
		t.Fatalf("err=%v hits=%d, want the retried 404", err, hits.Load())
	}
}
