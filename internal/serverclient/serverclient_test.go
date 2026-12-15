package serverclient

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/server"
	"rift/internal/server/tsapi"
	"rift/internal/server/tsapi/tsapitest"
	"rift/internal/token"
)

func TestParseJoin(t *testing.T) {
	u, c, err := ParseJoin(" https://rift.example.com/#abc ")
	if err != nil || u != "https://rift.example.com" || c != "abc" {
		t.Fatalf("= %q %q %v", u, c, err)
	}
	for _, bad := range []string{"", "https://x", "https://x#", "ftp://x#abc", "x#abc"} {
		if _, _, err := ParseJoin(bad); err == nil {
			t.Fatalf("ParseJoin(%q) accepted", bad)
		}
	}
}

func TestParseJoinLink(t *testing.T) {
	u, c, err := ParseJoinLink("rift://join?code=abc&server=https%3A%2F%2Frift.example.com%2F")
	if err != nil || u != "https://rift.example.com" || c != "abc" {
		t.Fatalf("= %q %q %v", u, c, err)
	}
	for _, bad := range []string{"", "https://x#abc", "rift://join?server=https%3A%2F%2Fx", "rift://join?code=abc", "rift://other?server=https%3A%2F%2Fx&code=abc", "rift://join?server=ftp%3A%2F%2Fx&code=abc"} {
		if _, _, err := ParseJoinLink(bad); err == nil {
			t.Fatalf("ParseJoinLink(%q) accepted", bad)
		}
	}
}

type rig struct {
	srv  *server.Server
	http *httptest.Server
	now  time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ts := tsapitest.New(`{}`)
	t.Cleanup(ts.Close)
	if _, err := server.EnsurePolicy(context.Background(), tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil)); err != nil {
		t.Fatal(err)
	}
	r := &rig{now: time.Now()}
	s, err := server.Open(context.Background(), server.Options{DataDir: t.TempDir(), PublicURL: "http://unused",
		Keys: tsapi.New(ts.URL, tsapitest.ClientID, tsapitest.ClientSecret, nil), Now: func() time.Time { return r.now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r.srv = s
	r.http = httptest.NewServer(s.Handler())
	t.Cleanup(r.http.Close)
	return r
}

func (r *rig) code(t *testing.T) string {
	t.Helper()
	jc, err := r.srv.Init(context.Background(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	_, c, _ := strings.Cut(strings.TrimSuffix(jc.Command, "'"), "#")
	return c
}

func TestJoinRegisterToken(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, _, err := Join(ctx, nil, r.http.URL, "forged"); !errors.As(err, new(*StatusError)) {
		t.Fatalf("forged join err = %v", err)
	}
	id, key, err := Join(ctx, nil, r.http.URL, r.code(t))
	if err != nil || key == "" || id.UserName != "admin" || id.ServerURL != r.http.URL {
		t.Fatalf("join = %+v %q %v", id, key, err)
	}
	path := filepath.Join(t.TempDir(), "identity.json")
	if err := SaveIdentity(path, id); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("identity mode = %o", st.Mode().Perm())
	}
	loaded, err := LoadIdentity(path)
	if err != nil || loaded != id {
		t.Fatalf("loaded = %+v %v", loaded, err)
	}
	pub, err := loaded.Pubkey()
	if err != nil {
		t.Fatal(err)
	}

	c := New(loaded, nil)
	c.now = func() time.Time { return r.now }
	if _, err := c.Token(ctx); err == nil {
		t.Fatal("token issued before register")
	}
	if err := c.Register(ctx, protocol.RegisterDeviceRequest{NodeID: "nA", Name: "mac", Platform: "darwin/arm64"}); err != nil {
		t.Fatal(err)
	}
	tok, err := c.Token(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cl, err := token.Verify(pub, tok, r.now); err != nil || cl.Device != "nA" {
		t.Fatalf("claims = %+v %v", cl, err)
	}
	devs, err := c.Devices(ctx)
	if err != nil || len(devs) != 1 || devs[0].DeviceID != "nA" {
		t.Fatalf("devices = %+v %v", devs, err)
	}
	jc, err := c.JoinCommand(ctx, "")
	if err != nil || !strings.Contains(jc.Command, "install.sh | sh -s -- --join ") {
		t.Fatalf("join command = %+v %v", jc, err)
	}
	jc, err = c.JoinCommand(ctx, protocol.JoinKindClient)
	if err != nil || jc.Command != "" || !strings.HasPrefix(jc.Link, "rift://join?") {
		t.Fatalf("phone join link = %+v %v", jc, err)
	}
}

func TestTokenRenewalAndOutage(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	id, _, err := Join(ctx, nil, r.http.URL, r.code(t))
	if err != nil {
		t.Fatal(err)
	}
	c := New(id, nil)
	c.now = func() time.Time { return r.now }
	if err := c.Register(ctx, protocol.RegisterDeviceRequest{NodeID: "nA", Name: "mac"}); err != nil {
		t.Fatal(err)
	}
	first, _ := c.Token(ctx)

	r.now = r.now.Add(10 * time.Minute)
	if again, _ := c.Token(ctx); again != first {
		t.Fatal("token renewed before half its lifetime")
	}
	r.now = r.now.Add(25 * time.Minute)
	renewed, err := c.Token(ctx)
	if err != nil || renewed == first {
		t.Fatalf("token not renewed after half its lifetime: %v", err)
	}

	r.http.Close()
	r.now = r.now.Add(40 * time.Minute)
	if tok, err := c.Token(ctx); err != nil || tok != renewed {
		t.Fatalf("server down before expiry: %q %v", tok, err)
	}
	r.now = r.now.Add(30 * time.Minute)
	if _, err := c.Token(ctx); err == nil {
		t.Fatal("expired token still returned while server is down")
	}
}
