package serverclient

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/relay/relaytest"
	"rift/internal/server/servertest"
	"rift/internal/token"
)

func TestCheckServerURL(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{" https://rift.example.com/ ", "https://rift.example.com"},
		{"https://rift.example.com:8443/base", "https://rift.example.com:8443/base"},
		{"http://localhost:8080", "http://localhost:8080"},
		{"http://127.0.0.1:9", "http://127.0.0.1:9"},
		{"http://[::1]:9", "http://[::1]:9"},
		{"http://10.0.0.1", "http://10.0.0.1"},
		{"http://172.16.0.1:8090", "http://172.16.0.1:8090"},
		{"http://172.31.255.254", "http://172.31.255.254"},
		{"http://192.168.0.8:8090/", "http://192.168.0.8:8090"},
		{"http://[fd00::1]:8090", "http://[fd00::1]:8090"},
		{"http://[fc00::1]", "http://[fc00::1]"},
		{"https://8.8.8.8", "https://8.8.8.8"},
		{"http://172.15.0.1", ""},
		{"http://172.32.0.1", ""},
		{"http://8.8.8.8", ""},
		{"http://[fe80::1]", ""},
		{"http://[2001:db8::1]", ""},
		{"http://rift.example.com", ""},
		{"http://foo.local", ""},
		{"http://10.0.0.1.nip.io", ""},
		{"ftp://rift.example.com", ""},
		{"rift.example.com", ""},
		{"https://", ""},
		{"https://u:p@rift.example.com", ""},
		{"https://rift.example.com/#x", ""},
	} {
		got, err := CheckServerURL(tc.in)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("CheckServerURL(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestParseLinks(t *testing.T) {
	u, c, err := ParseInviteLink(" https://rift.example.com/invite/abc ")
	if err != nil || u != "https://rift.example.com" || c != "abc" {
		t.Fatalf("invite = %q %q %v", u, c, err)
	}
	for _, bad := range []string{"", "https://x/invite/", "https://x/abc", "http://x/invite/abc", "https://x/invite/a/b"} {
		if _, _, err := ParseInviteLink(bad); err == nil {
			t.Errorf("ParseInviteLink(%q) accepted", bad)
		}
	}
	u, c, err = ParseLoginLink("https://rift.example.com/#abc")
	if err != nil || u != "https://rift.example.com" || c != "abc" {
		t.Fatalf("login link = %q %q %v", u, c, err)
	}
	for _, bad := range []string{"", "https://x", "https://x#", "http://x#abc", "x#abc"} {
		if _, _, err := ParseLoginLink(bad); err == nil {
			t.Errorf("ParseLoginLink(%q) accepted", bad)
		}
	}
}

func device(kind string) protocol.LoginDevice {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return protocol.LoginDevice{Name: "mac", Kind: kind, Platform: "darwin/arm64", Pubkey: base64.RawURLEncoding.EncodeToString(pub)}
}

func TestLoginRegisterTokenTrustLogout(t *testing.T) {
	r := servertest.New(t)
	ctx := context.Background()
	var se *StatusError
	if _, _, err := Login(ctx, nil, r.URL, protocol.LoginRequest{Login: "admin", Password: "wrong", Device: device(protocol.KindComputer)}); !errors.As(err, &se) || se.Status != http.StatusUnauthorized || se.Message == "" {
		t.Fatalf("wrong password err = %v", err)
	}
	s, key, err := Login(ctx, nil, r.URL, protocol.LoginRequest{Login: "admin", Password: servertest.AdminPassword, Device: device(protocol.KindComputer)})
	if err != nil || key == "" || s.Account.Login != "admin" || s.ServerURL != r.URL || s.DeviceID == "" || s.DeviceCredential == "" {
		t.Fatalf("login = %+v %q %v", s, key, err)
	}

	path := filepath.Join(t.TempDir(), "account.json")
	if err := SaveJSON(path, s); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("account.json mode = %o", st.Mode().Perm())
	}
	var loaded Saved
	if err := LoadJSON(path, &loaded); err != nil || loaded != s {
		t.Fatalf("loaded = %+v %v", loaded, err)
	}
	pub, err := loaded.Pubkey()
	if err != nil {
		t.Fatal(err)
	}

	c := New(loaded, nil)
	c.now = r.Now
	si, err := c.ServerInfo(ctx)
	if err != nil || !si.Tailnet || !si.Relay {
		t.Fatalf("server-info = %+v %v", si, err)
	}
	if tk, err := c.TailnetKey(ctx); err != nil || tk == "" {
		t.Fatalf("tailnet-key = %q %v", tk, err)
	}
	// Token works even before tailnet registration (relay-only devices have no nodeID).
	if tok0, err := c.Token(ctx); err != nil {
		t.Fatalf("token before register: %v", err)
	} else if cl, err := token.Verify(pub, tok0, r.Now()); err != nil || cl.Key == "" || cl.Node != "" {
		t.Fatalf("pre-register claims = %+v %v", cl, err)
	}
	if err := c.Register(ctx, "nA"); err != nil {
		t.Fatal(err)
	}
	r.Advance(13 * time.Hour)
	tok, err := c.Token(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if cl, err := token.Verify(pub, tok, r.Now()); err != nil || cl.Node != "nA" || cl.Key == "" || cl.Device != s.DeviceID || cl.User != s.Account.UserID {
		t.Fatalf("claims = %+v %v", cl, err)
	}
	if exp := c.TokenExpiry(); exp.Sub(r.Now()) < 23*time.Hour {
		t.Fatalf("token expiry = %v", exp)
	}
	trust, err := c.Trust(ctx)
	if err != nil || trust.OwnerID != s.Account.UserID {
		t.Fatalf("trust = %+v %v", trust, err)
	}
	if a, err := c.Account(ctx); err != nil || a.Login != "admin" {
		t.Fatalf("account = %+v %v", a, err)
	}
	devs, err := c.AccessibleDevices(ctx)
	if err != nil || len(devs) != 1 || devs[0].NodeID != "nA" || !devs[0].Mine || devs[0].Protocol != protocol.MinVersion {
		t.Fatalf("accessible = %+v %v", devs, err)
	}
	if err := c.Logout(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Trust(ctx); !IsUnauthorized(err) {
		t.Fatalf("trust after logout err = %v", err)
	}
}

func TestAcceptInvite(t *testing.T) {
	r := servertest.New(t)
	ctx := context.Background()
	admin := r.Device(t, servertest.AdminLogin, servertest.AdminPassword, protocol.KindComputer)
	inv, err := r.Server.CreateInvite(ctx, admin.DeviceCredential, protocol.CreateInviteRequest{DisplayName: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	srv, code, err := ParseInviteLink(inv.Link)
	if err != nil || srv != r.URL {
		t.Fatalf("parse %q = %q %v", inv.Link, srv, err)
	}
	d := device(protocol.KindComputer)
	s, key, err := AcceptInvite(ctx, nil, srv, code, protocol.AcceptInviteRequest{Login: "bob", Password: "bob password", Device: &d})
	if err != nil || key == "" || s.Account.Login != "bob" || s.Account.DisplayName != "Bob" {
		t.Fatalf("accept = %+v %q %v", s, key, err)
	}
	var se *StatusError
	if _, _, err := AcceptInvite(ctx, nil, srv, code, protocol.AcceptInviteRequest{Login: "bob2", Password: "bob password", Device: &d}); !errors.As(err, &se) || se.Status != http.StatusUnauthorized {
		t.Fatalf("reused invite err = %v", err)
	}
}

func TestUnreachableHidesURL(t *testing.T) {
	hs := httptest.NewServer(http.NotFoundHandler())
	hs.Close()
	d := device(protocol.KindComputer)
	_, _, err := AcceptInvite(context.Background(), nil, hs.URL, "secretcode", protocol.AcceptInviteRequest{Login: "bob", Password: "pw pw pw pw", Device: &d})
	if !errors.Is(err, ErrUnreachable) || strings.Contains(err.Error(), "secretcode") || strings.Contains(err.Error(), "pw pw") {
		t.Fatalf("err = %v", err)
	}
}

func TestTokenRenewalAndOutage(t *testing.T) {
	r := servertest.New(t)
	ctx := context.Background()
	s, _, err := Login(ctx, nil, r.URL, protocol.LoginRequest{Login: "admin", Password: servertest.AdminPassword, Device: device(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	c := New(s, nil)
	c.now = r.Now
	if err := c.Register(ctx, "nA"); err != nil {
		t.Fatal(err)
	}
	first, _ := c.Token(ctx)

	r.Advance(6 * time.Hour)
	if again, _ := c.Token(ctx); again != first {
		t.Fatal("token renewed before half its lifetime")
	}
	r.Advance(7 * time.Hour)
	renewed, err := c.Token(ctx)
	if err != nil || renewed == first {
		t.Fatalf("token not renewed after half its lifetime: %v", err)
	}

	r.HTTP.Close()
	r.Advance(20 * time.Hour)
	if tok, err := c.Token(ctx); err != nil || tok != renewed {
		t.Fatalf("server down before expiry: %q %v", tok, err)
	}
	r.Advance(5 * time.Hour)
	if _, err := c.Token(ctx); err == nil {
		t.Fatal("expired token still returned while server is down")
	}
}

// afterSleep returns t as this process sees it after the device slept for d: the wall clock has moved on by d while
// the monotonic reading has not, because mach_absolute_time stops while the system is asleep. Go has no exported way
// to such a time, so it edits time.Time's wall field, which with the monotonic bit set holds 33 bits of seconds
// above 30 bits of nanoseconds.
func afterSleep(t time.Time, d time.Duration) time.Time {
	before := t
	wall := (*uint64)(reflect.ValueOf(&t).Elem().FieldByName("wall").Addr().UnsafePointer())
	*wall += uint64(d/time.Second) << 30
	if t.Sub(before) != 0 || t.Round(0).Sub(before.Round(0)) != d.Truncate(time.Second) {
		panic("afterSleep no longer models system sleep: time.Time's layout changed")
	}
	return t
}

// A laptop that sleeps through most of a token's lifetime wakes with its wall clock far on while its monotonic clock
// has barely moved. The token must still be renewed: otherwise the device presents an expired one, and every peer
// answers 403, until it has been awake for half a lifetime.
func TestTokenRenewedAfterWakeFromSleep(t *testing.T) {
	r := servertest.New(t)
	ctx := context.Background()
	s, _, err := Login(ctx, nil, r.URL, protocol.LoginRequest{Login: "admin", Password: servertest.AdminPassword, Device: device(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := s.Pubkey()
	if err != nil {
		t.Fatal(err)
	}
	c := New(s, nil)
	first, err := c.Token(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// 20 hours later by the wall clock and seconds later by the monotonic clock: 4 hours are left on the token.
	c.now = func() time.Time { return afterSleep(time.Now(), 20*time.Hour) }
	r.Advance(20 * time.Hour)
	renewed, err := c.Token(ctx)
	if err != nil || renewed == first {
		t.Fatalf("token not renewed 20h after it was issued: %v", err)
	}
	if _, err := token.Verify(pub, renewed, c.now()); err != nil {
		t.Fatalf("renewed token invalid at the device's clock: %v", err)
	}
}

func TestForward(t *testing.T) {
	var got []string
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("Authorization")+" "+r.Header.Get("Content-Type"))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer hs.Close()
	c := New(Saved{ServerURL: hs.URL, DeviceCredential: "cred"}, nil)
	for _, tc := range []struct {
		method, rest string
		ok           bool
	}{
		{"GET", "devices", true},
		{"DELETE", "devices/d1", true},
		{"GET", "devices/d1/shares", true},
		{"POST", "admin/users/u1/enable", true},
		{"PUT", "devices//shares", false},
		{"DELETE", "devices/", false},
		{"GET", "account/", false},
		{"PUT", "devices/d1/shares", true},
		{"DELETE", "devices/d1/shares", true},
		{"PUT", "password", true},
		{"POST", "login-codes", true},
		{"GET", "users", true},
		{"GET", "accessible-devices", true},
		{"GET", "account", true},
		{"GET", "admin/users", true},
		{"POST", "admin/invites", true},
		{"POST", "admin/users/u1/reset-password", true},
		{"POST", "admin/users/u1/disable", true},
		{"GET", "trust", false},
		{"POST", "token", false},
		{"POST", "logout", false},
		{"POST", "login", false},
		{"POST", "devices/register", false},
		{"GET", "password", false},
		{"POST", "admin/users/u1/delete", false},
		{"GET", "devices/../token", false},
		{"DELETE", "devices/%2e%2e%2ftrust", false},
		{"DELETE", "devices/d1?x=", false},
		{"POST", "admin/users/u 1/disable", false},
	} {
		got = nil
		req := httptest.NewRequest(tc.method, "/x?user_id=u2", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		c.Forward(w, req, tc.rest)
		if !tc.ok {
			if w.Code != http.StatusNotFound || len(got) != 0 {
				t.Errorf("%s %s forwarded: %d %v", tc.method, tc.rest, w.Code, got)
			}
			continue
		}
		if w.Code != http.StatusTeapot || len(got) != 1 || got[0] != tc.method+" /v1/"+tc.rest+"?user_id=u2 Bearer cred application/json" || w.Body.String() != `{"ok":true}` {
			t.Errorf("%s %s = %d %q %v", tc.method, tc.rest, w.Code, w.Body.String(), got)
		}
	}

	hs.Close()
	w := httptest.NewRecorder()
	c.Forward(w, httptest.NewRequest("GET", "/x", nil), "devices")
	var e protocol.ErrorResponse
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != http.StatusBadGateway || strings.Contains(e.Error, hs.URL) || e.Error == "" {
		t.Fatalf("server down = %d %q", w.Code, e.Error)
	}
}

func TestProvidersRoundTrip(t *testing.T) {
	r := servertest.New(t)
	ctx := context.Background()
	s, _, err := Login(ctx, nil, r.URL, protocol.LoginRequest{Login: "admin", Password: servertest.AdminPassword, Device: device(protocol.KindComputer)})
	if err != nil {
		t.Fatal(err)
	}
	c := New(s, nil)
	p, err := c.PutProvider(ctx, protocol.ProviderConfig{ID: "p_1", Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
		Models: []protocol.ModelInfo{{ID: "m"}}, HomeDeviceID: s.DeviceID})
	if err != nil || p.Revision != 1 {
		t.Fatalf("put = %+v %v", p, err)
	}
	if err := c.PutProviderRoute(ctx, protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: s.DeviceID, Mode: protocol.RouteOff}); err != nil {
		t.Fatal(err)
	}
	list, err := c.Providers(ctx)
	if err != nil || len(list.Providers) != 1 || len(list.Routes) != 1 {
		t.Fatalf("list = %+v %v", list, err)
	}
	var se *StatusError
	if err := c.DeleteProvider(ctx, "p_1", 7); !errors.As(err, &se) || se.Status != http.StatusConflict {
		t.Fatalf("stale delete err = %v", err)
	}
	if err := c.DeleteProvider(ctx, "p_1", 1); err != nil {
		t.Fatal(err)
	}
}

// The account is made even when the device step fails, so the answer may come back without a login; an answer
// that is not what was asked for is an error too.
func TestAnswersWithoutWhatWasAskedFor(t *testing.T) {
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/invites/c0de/accept" {
			_ = json.NewEncoder(w).Encode(protocol.AcceptInviteResponse{Account: protocol.Account{Login: "bob"}})
			return
		}
		_, _ = w.Write([]byte("[]"))
	}))
	defer broken.Close()
	d := device(protocol.KindComputer)
	_, key, err := AcceptInvite(context.Background(), nil, broken.URL, "c0de", protocol.AcceptInviteRequest{Login: "bob", Password: "bob password", Device: &d})
	if err == nil || err.Error() != "服务端没有为这台设备登录" || key != "" {
		t.Fatalf("accepted without a login = %q %v", key, err)
	}
	if _, _, err := Login(context.Background(), nil, broken.URL, protocol.LoginRequest{Login: "bob", Password: "bob password", Device: d}); err == nil || !strings.Contains(err.Error(), "rift-server response") {
		t.Fatalf("answer that is not a login = %v", err)
	}
}

// HTTP/2 keeps one connection for everything asked of rift-server. When it breaks without a word, only asking the other
// end shows it; the client without that is here to show that the connection really was broken.
func TestBrokenServerConnectionIsReplaced(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	const wait = 200 * time.Millisecond
	for _, tc := range []struct {
		name string
		hc   *http.Client
		back bool
	}{
		{"asking", NewHTTP(wait, wait), true},
		{"not asking", NewHTTP(0, 0), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := relaytest.New(t, srv.Listener.Addr().String())
			tr := tc.hc.Transport.(*http.Transport)
			tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			tc.hc.Timeout = wait
			defer tc.hc.CloseIdleConnections()
			url := strings.Replace(path.URL, "http://", "https://", 1)
			resp, err := tc.hc.Get(url)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.ProtoMajor != 2 {
				t.Fatalf("spoke %s", resp.Proto)
			}
			path.Break()
			back := false
			for end := time.Now().Add(3 * time.Second); !back && time.Now().Before(end); {
				if resp, err := tc.hc.Get(url); err == nil {
					resp.Body.Close()
					back = true
				}
			}
			if back != tc.back {
				t.Fatalf("reached rift-server again = %v, want %v", back, tc.back)
			}
		})
	}
}
