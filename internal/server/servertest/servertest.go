// Package servertest runs a real rift-server against a fake Tailscale API for other packages' tests.
package servertest

import (
	"context"
	"crypto/ed25519"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/server"
	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
)

const (
	AdminLogin    = "admin"
	AdminPassword = "correct horse"
)

type Rig struct {
	Server *server.Server
	TS     *tsapitest.Server
	HTTP   *httptest.Server
	URL    string

	mu  sync.Mutex
	now time.Time
}

// New starts rift-server with an admin account and a low PBKDF2 cost.
func New(t *testing.T) *Rig {
	t.Helper()
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	ctx := context.Background()
	if _, err := server.EnsurePolicy(ctx, tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)); err != nil {
		t.Fatal(err)
	}
	r := &Rig{TS: ts, now: time.Now()}
	r.HTTP = httptest.NewUnstartedServer(nil)
	r.URL = "http://" + r.HTTP.Listener.Addr().String()
	s, err := server.Open(ctx, server.Options{DataDir: t.TempDir(), PublicURL: r.URL,
		Tailnet: tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil),
		Now:     r.Now, PasswordIterations: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Init(ctx, AdminLogin, AdminPassword); err != nil {
		t.Fatal(err)
	}
	r.Server = s
	r.HTTP.Config.Handler = s.Handler()
	r.HTTP.Start()
	t.Cleanup(r.HTTP.Close)
	return r
}

// NewRelayOnly starts rift-server with relay enabled and no Tailscale credentials (decision 0047).
func NewRelayOnly(t *testing.T) *Rig {
	t.Helper()
	ctx := context.Background()
	r := &Rig{now: time.Now()}
	r.HTTP = httptest.NewUnstartedServer(nil)
	r.URL = "http://" + r.HTTP.Listener.Addr().String()
	s, err := server.Open(ctx, server.Options{DataDir: t.TempDir(), PublicURL: r.URL, Now: r.Now, PasswordIterations: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Init(ctx, AdminLogin, AdminPassword); err != nil {
		t.Fatal(err)
	}
	r.Server = s
	r.HTTP.Config.Handler = s.Handler()
	r.HTTP.Start()
	t.Cleanup(r.HTTP.Close)
	return r
}

// NewTailnetOnly starts rift-server with Tailscale enabled and relay turned off.
func NewTailnetOnly(t *testing.T) *Rig {
	t.Helper()
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	ctx := context.Background()
	if _, err := server.EnsurePolicy(ctx, tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)); err != nil {
		t.Fatal(err)
	}
	r := &Rig{TS: ts, now: time.Now()}
	r.HTTP = httptest.NewUnstartedServer(nil)
	r.URL = "http://" + r.HTTP.Listener.Addr().String()
	s, err := server.Open(ctx, server.Options{DataDir: t.TempDir(), PublicURL: r.URL,
		Tailnet:       tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil),
		RelayDisabled: true, Now: r.Now, PasswordIterations: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Init(ctx, AdminLogin, AdminPassword); err != nil {
		t.Fatal(err)
	}
	r.Server = s
	r.HTTP.Config.Handler = s.Handler()
	r.HTTP.Start()
	t.Cleanup(r.HTTP.Close)
	return r
}

func randomPubkey(t *testing.T) string {
	t.Helper()
	k, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	return peerlink.EncodePubkey(k.Public().(ed25519.PublicKey))
}

func (r *Rig) Now() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *Rig) Advance(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(d)
}

// Device logs in directly on the server, for credentials a test needs without going through a client.
func (r *Rig) Device(t *testing.T, login, password, kind string) protocol.LoginResponse {
	t.Helper()
	resp, err := r.Server.Login(context.Background(), protocol.LoginRequest{Login: login, Password: password,
		Device: protocol.LoginDevice{Name: login + "-" + kind, Kind: kind, Platform: "linux/amd64", Pubkey: randomPubkey(t)}})
	if err != nil {
		t.Fatalf("login %s: %v", login, err)
	}
	return resp
}

// User invites and creates an account, returning its login response for a computer.
func (r *Rig) User(t *testing.T, login, password string) protocol.LoginResponse {
	t.Helper()
	ctx := context.Background()
	admin := r.Device(t, AdminLogin, AdminPassword, protocol.KindComputer)
	inv, err := r.Server.CreateInvite(ctx, admin.DeviceCredential, protocol.CreateInviteRequest{DisplayName: login})
	if err != nil {
		t.Fatal(err)
	}
	code := inviteCode(inv.Link)
	resp, err := r.Server.AcceptInvite(ctx, code, protocol.AcceptInviteRequest{Login: login, Password: password,
		Device: &protocol.LoginDevice{Name: login + "-mac", Kind: protocol.KindComputer, Platform: "darwin/arm64", Pubkey: randomPubkey(t)}})
	if err != nil {
		t.Fatal(err)
	}
	return *resp.Login
}

func inviteCode(link string) string {
	for i := len(link) - 1; i >= 0; i-- {
		if link[i] == '/' {
			return link[i+1:]
		}
	}
	return link
}
