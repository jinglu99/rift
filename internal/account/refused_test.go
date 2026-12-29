package account

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server/servertest"
)

// saying has rift-server answer the next n requests for path with status instead.
type saying struct {
	path   string
	status int
	left   atomic.Int64
	said   atomic.Int64
}

func (s *saying) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Path == s.path && s.left.Add(-1) >= 0 {
		s.said.Add(1)
		return &http.Response{StatusCode: s.status, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"error":"这台设备的登录已失效，请重新登录"}`)), Request: r}, nil
	}
	return http.DefaultTransport.RoundTrip(r)
}

func relayRig(t *testing.T, s *saying) *rig {
	t.Helper()
	r := newRig(t)
	r.srv = servertest.NewRelayOnly(t)
	r.opt.NewNetwork = nil
	r.opt.Refresh = time.Hour
	r.opt.HTTP = &http.Client{Transport: s}
	return r
}

func (r *rig) keeps(name string) bool {
	_, err := os.Stat(filepath.Join(r.dir, name))
	return err == nil
}

// A rift-server from before says that a login is no longer valid also when it could not look, as while it stops: the
// device asks once more before it clears what it keeps (decision 0253).
func TestAWrongRefusalKeepsTheLogin(t *testing.T) {
	for _, path := range []string{"/v1/relay/listen", "/v1/trust", "/v1/token"} {
		t.Run(path, func(t *testing.T) {
			s := &saying{path: path, status: http.StatusUnauthorized}
			r := relayRig(t, s)
			m := r.open(t)
			if err := m.Login(context.Background(), r.login("admin", servertest.AdminPassword)); err != nil {
				t.Fatal(err)
			}
			id := m.Status().DeviceID
			m.Close()

			s.left.Store(1)
			m = r.open(t)
			deadline := time.Now().Add(10 * time.Second)
			for (s.said.Load() == 0 || !m.Status().RelayOnline) && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			// Logging out goes on in the background.
			time.Sleep(300 * time.Millisecond)
			r.mu.Lock()
			defer r.mu.Unlock()
			if st := m.Status(); s.said.Load() != 1 || !st.LoggedIn || !st.RelayOnline || st.DeviceID != id || len(r.stopped) != 0 {
				t.Fatalf("refused %d times: %+v, stopped = %v", s.said.Load(), st, r.stopped)
			}
			for _, f := range []string{"account.json", "device.key"} {
				if !r.keeps(f) {
					t.Errorf("%s is gone", f)
				}
			}
		})
	}
}

// A device that was removed notices by itself within seconds, and also when rift-server cannot confirm it at first.
func TestARemovedDeviceSoonLogsOut(t *testing.T) {
	for _, tc := range []struct {
		name   string
		unsure int64
		atMost time.Duration
	}{
		{"at once", 0, 5 * time.Second},
		{"after two answers that say nothing", 2, 20 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &saying{path: "/v1/account", status: http.StatusBadGateway}
			r := relayRig(t, s)
			m := r.open(t)
			ctx := context.Background()
			if err := m.Login(ctx, r.login("admin", servertest.AdminPassword)); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(5 * time.Second); !m.Status().RelayOnline; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("not online")
				}
			}
			admin := r.srv.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindServer)
			s.left.Store(tc.unsure)
			began := time.Now()
			if err := r.srv.Server.RemoveDevice(ctx, admin.DeviceCredential, m.Status().DeviceID); err != nil {
				t.Fatal(err)
			}
			for m.Status().LoggedIn || r.keeps("account.json") || r.keeps("device.key") {
				if time.Since(began) > tc.atMost {
					t.Fatalf("still logged in %s after it was removed", time.Since(began))
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Logf("logged out after %.1fs", time.Since(began).Seconds())
			r.mu.Lock()
			defer r.mu.Unlock()
			if len(r.stopped) != 1 || !r.stopped[0] {
				t.Errorf("stopped = %v", r.stopped)
			}
		})
	}
}
