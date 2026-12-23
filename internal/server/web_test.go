package server

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/token"
)

type webClient struct {
	t      *testing.T
	base   string
	cookie *http.Cookie
}

func (r *rig) web(t *testing.T) (*httptest.Server, func() *webClient) {
	t.Helper()
	srv := httptest.NewServer(r.s.Handler())
	t.Cleanup(srv.Close)
	return srv, func() *webClient { return &webClient{t: t, base: srv.URL} }
}

// do sends a same-origin request the way the web app does.
func (c *webClient) do(method, path string, body any, mod ...func(*http.Request)) (int, string, *http.Response) {
	c.t.Helper()
	var b bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&b).Encode(body)
	}
	req, _ := http.NewRequest(method, c.base+path, &b)
	if method != http.MethodGet {
		req.Header.Set("Origin", c.base)
		req.Header.Set(webHeader, "1")
	}
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	for _, m := range mod {
		m(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	return resp.StatusCode, buf.String(), resp
}

func (c *webClient) login(login, pass string) {
	c.t.Helper()
	st, body, resp := c.do("POST", "/web/api/v1/login", protocol.LocalLoginRequest{Login: login, Password: pass})
	if st != 200 {
		c.t.Fatalf("web login = %d %s", st, body)
	}
	for _, ck := range resp.Cookies() {
		if ck.Name == webCookie {
			c.cookie = ck
		}
	}
	if c.cookie == nil {
		c.t.Fatal("no session cookie")
	}
}

func TestWebLogin(t *testing.T) {
	var logs bytes.Buffer
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	r := newRig(t)
	_, client := r.web(t)

	c := client()
	if st, body, _ := c.do("POST", "/web/api/v1/login", protocol.LocalLoginRequest{Login: "admin", Password: "nope"}); st != 401 || !strings.Contains(body, "登录名或密码不对") {
		t.Fatalf("bad password = %d %s", st, body)
	}
	if st, _, _ := c.do("POST", "/web/api/v1/login", protocol.LocalLoginRequest{InviteLink: "https://srv.test/invite/x"}); st != 400 {
		t.Fatalf("invite login = %d, want 400", st)
	}
	if st, body, _ := c.do("GET", "/web/api/v1/account", nil); st != 200 || strings.Contains(body, `"logged_in":true`) {
		t.Fatalf("account before login = %d %s", st, body)
	}
	if st, _, _ := c.do("GET", "/web/api/v1/devices", nil); st != 401 {
		t.Fatalf("devices before login = %d, want 401", st)
	}

	c.login("admin", adminPass)
	ck := c.cookie
	if !ck.HttpOnly || ck.SameSite != http.SameSiteStrictMode || ck.Path != "/web/api" || ck.Secure {
		t.Fatalf("cookie = %+v (plain loopback must not be Secure)", ck)
	}
	st, body, _ := c.do("GET", "/web/api/v1/account", nil)
	var acct protocol.LocalAccount
	if st != 200 || json.Unmarshal([]byte(body), &acct) != nil || !acct.LoggedIn || acct.Account == nil || acct.Account.Login != "admin" {
		t.Fatalf("account = %d %s", st, body)
	}

	// Behind a TLS-terminating proxy the cookie must be Secure.
	_, _, resp := client().do("POST", "/web/api/v1/login", protocol.LocalLoginRequest{Login: "admin", Password: adminPass},
		func(req *http.Request) { req.Header.Set("X-Forwarded-Proto", "https") })
	for _, k := range resp.Cookies() {
		if k.Name == webCookie && !k.Secure {
			t.Fatal("cookie behind https proxy is not Secure")
		}
	}

	// Only the hash of the session is stored, and nothing secret is logged.
	r.s.Close()
	files, _ := filepath.Glob(filepath.Join(r.dir, "accounts.db*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if bytes.Contains(b, []byte(ck.Value)) {
			t.Fatalf("%s contains the session secret", f)
		}
	}
	for _, s := range []string{ck.Value, adminPass} {
		if strings.Contains(logs.String(), s) {
			t.Fatalf("log contains a secret: %s", logs.String())
		}
	}
}

// A session that cannot be looked up right now is not a session that ended: the page would jump to the login form.
func TestWebAccountWhenSessionLookupFails(t *testing.T) {
	r := newRig(t)
	_, client := r.web(t)
	c := client()
	c.login("admin", adminPass)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("GET", "/web/api/v1/account", nil).WithContext(ctx)
	req.AddCookie(c.cookie)
	w := httptest.NewRecorder()
	r.s.Handler().ServeHTTP(w, req)
	if w.Code < 500 || strings.Contains(w.Body.String(), "logged_in") {
		t.Fatalf("account = %d %s, want an error", w.Code, w.Body)
	}
}

func TestWebCrossSiteRefused(t *testing.T) {
	r := newRig(t)
	srv, client := r.web(t)
	c := client()
	c.login("admin", adminPass)

	cases := []struct {
		name   string
		method string
		path   string
		mod    func(*http.Request)
	}{
		{"write without header", "POST", "/web/api/v1/logout", func(q *http.Request) { q.Header.Del(webHeader) }},
		{"write without origin", "POST", "/web/api/v1/logout", func(q *http.Request) { q.Header.Del("Origin") }},
		{"write from another site", "POST", "/web/api/v1/logout", func(q *http.Request) { q.Header.Set("Origin", "https://evil.test") }},
		{"read from another site", "GET", "/web/api/v1/devices", func(q *http.Request) { q.Header.Set("Origin", "https://evil.test") }},
		{"websocket without origin", "GET", "/web/api/v1/devices/d1/v1/tasks/t1/terminal", func(q *http.Request) {
			q.Header.Set("Connection", "Upgrade")
			q.Header.Set("Upgrade", "websocket")
		}},
		{"login from another site", "POST", "/web/api/v1/login", func(q *http.Request) { q.Header.Set("Origin", "https://evil.test") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if st, _, _ := c.do(tc.method, tc.path, nil, tc.mod); st != http.StatusForbidden {
				t.Fatalf("status = %d, want 403", st)
			}
		})
	}
	// The public URL is accepted as an origin too (a proxy may rewrite Host).
	if st, _, _ := c.do("GET", "/web/api/v1/devices", nil, func(q *http.Request) { q.Header.Set("Origin", "https://srv.test") }); st != 200 {
		t.Fatalf("public URL origin = %d", st)
	}
	if st, _, _ := c.do("GET", "/web/api/v1/devices", nil, func(q *http.Request) { q.Header.Set("Origin", srv.URL) }); st != 200 {
		t.Fatalf("own origin = %d", st)
	}
	// The session still works: none of the refused writes logged it out.
	if st, _, _ := c.do("GET", "/web/api/v1/devices", nil); st != 200 {
		t.Fatalf("session lost after refused requests: %d", st)
	}
}

func TestWebSessionEnds(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	_, client := r.web(t)
	mac := r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	r.invite(t, mac.DeviceCredential, "mom", "mom password")
	alive := func(c *webClient) bool {
		st, _, _ := c.do("GET", "/web/api/v1/devices", nil)
		return st == 200
	}

	t.Run("logout", func(t *testing.T) {
		c := client()
		c.login("admin", adminPass)
		if st, _, _ := c.do("POST", "/web/api/v1/logout", nil); st != 200 {
			t.Fatalf("logout = %d", st)
		}
		if alive(c) {
			t.Fatal("session alive after logout")
		}
	})

	t.Run("expiry", func(t *testing.T) {
		c := client()
		c.login("admin", adminPass)
		r.now = r.now.Add(WebSessionTTL + time.Minute)
		defer func() { r.now = r.now.Add(-WebSessionTTL - time.Minute) }()
		if alive(c) {
			t.Fatal("session alive after expiry")
		}
	})

	t.Run("password change on the web keeps only this session", func(t *testing.T) {
		a, b := client(), client()
		a.login("mom", "mom password")
		b.login("mom", "mom password")
		st, body, _ := a.do("PUT", "/web/api/v1/account/server/password", protocol.ChangePasswordRequest{OldPassword: "mom password", NewPassword: "mom password 2"})
		if st != 200 {
			t.Fatalf("change password = %d %s", st, body)
		}
		if !alive(a) || alive(b) {
			t.Fatalf("alive after change: this=%v other=%v, want true false", alive(a), alive(b))
		}
	})

	t.Run("admin reset and disable end every session", func(t *testing.T) {
		a := client()
		a.login("mom", "mom password 2")
		mom := userID(t, r, "mom")
		if _, err := r.s.ResetPassword(ctx, mac.DeviceCredential, mom); err != nil {
			t.Fatal(err)
		}
		if alive(a) {
			t.Fatal("session alive after reset")
		}
		if err := r.s.setPassword(ctx, mom, "mom password 3", false); err != nil {
			t.Fatal(err)
		}
		a.login("mom", "mom password 3")
		if err := r.s.SetDisabled(ctx, mac.DeviceCredential, mom, true); err != nil {
			t.Fatal(err)
		}
		if alive(a) {
			t.Fatal("session alive after disable")
		}
	})
}

func userID(t *testing.T, r *rig, login string) string {
	t.Helper()
	var id string
	if err := r.s.db.QueryRow(`SELECT id FROM users WHERE login = ?`, login).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestWebServerForwarding(t *testing.T) {
	r := newRig(t)
	srv, client := r.web(t)
	r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	c := client()
	c.login("admin", adminPass)

	st, body, _ := c.do("GET", "/web/api/v1/account/server/devices", nil)
	var devs []protocol.AccountDevice
	if st != 200 || json.Unmarshal([]byte(body), &devs) != nil || len(devs) != 1 || devs[0].Current {
		t.Fatalf("my devices = %d %s (the browser must not appear, decision 0076)", st, body)
	}
	if st, body, _ := c.do("POST", "/web/api/v1/account/server/admin/invites", protocol.CreateInviteRequest{DisplayName: "Dad"}); st != 200 || !strings.Contains(body, "/invite/") {
		t.Fatalf("admin invite = %d %s", st, body)
	}
	for _, tc := range []struct{ method, path string }{
		{"POST", "/web/api/v1/account/server/logout"},
		{"GET", "/web/api/v1/account/server/trust"},
		{"POST", "/web/api/v1/account/server/token"},
		{"GET", "/web/api/v1/account/server/devices/..%2Ftrust"},
		{"GET", "/web/api/v1/unknown"},
		{"POST", "/web/api/v1/devices/d1/v1/admin"},
	} {
		if st, _, _ := c.do(tc.method, tc.path, nil); st != 404 {
			t.Fatalf("%s %s = %d, want 404", tc.method, tc.path, st)
		}
	}
	// The web caller only exists inside the gateway: a bare API request without a credential is still refused.
	resp, err := http.Get(srv.URL + "/v1/account")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("/v1/account without credential = %d", resp.StatusCode)
	}
	// Forwarding drops the browser cookie on the way to the API.
	req, _ := http.NewRequest("GET", srv.URL+"/v1/account", nil)
	req.AddCookie(c.cookie)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("/v1/account with only a web cookie = %d", resp.StatusCode)
	}
}

func TestGatewayToken(t *testing.T) {
	r := newRig(t)
	u := r.s.gateway.user(caller{userID: "u1"})
	tok := u.token(r.s.gateway, "u1")
	claims, err := token.Verify(r.s.pub, tok, r.now)
	if err != nil {
		t.Fatal(err)
	}
	want := token.KeyHash(r.s.gateway.key.Public().(ed25519.PublicKey))
	if claims.User != "u1" || claims.Device != GatewayDeviceID || claims.Key != want || claims.Expires-claims.IssuedAt != int64(gatewayTokenTTL/time.Second) {
		t.Fatalf("claims = %+v", claims)
	}
	if again := u.token(r.s.gateway, "u1"); again != tok {
		t.Fatal("token not reused before expiry")
	}
	r.now = r.now.Add(gatewayTokenTTL)
	if again := u.token(r.s.gateway, "u1"); again == tok {
		t.Fatal("token reused after expiry")
	}
	r.s.gateway.reap()
	if len(r.s.gateway.users) != 1 {
		t.Fatal("reaped a user that was just used")
	}
	r.now = r.now.Add(gatewayIdle + time.Minute)
	r.s.gateway.reap()
	if len(r.s.gateway.users) != 0 {
		t.Fatal("idle user not reaped")
	}
}

func TestWebStatic(t *testing.T) {
	r := newRig(t)
	srv, _ := r.web(t)
	for _, p := range []string{"/", "/tasks/abc"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(b.String(), "<html") {
			t.Fatalf("GET %s = %d %s", p, resp.StatusCode, b.String())
		}
		for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy", "Cross-Origin-Opener-Policy"} {
			if resp.Header.Get(h) == "" {
				t.Fatalf("GET %s misses %s", p, h)
			}
		}
		if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "script-src 'self'") {
			t.Fatalf("CSP = %q", resp.Header.Get("Content-Security-Policy"))
		}
	}
	resp, err := http.Get(srv.URL + "/v1/server-info")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("server-info behind the web app = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	resp, _ = http.Get(srv.URL + "/assets/missing.js")
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("missing asset = %d", resp.StatusCode)
	}
}

func TestWebOff(t *testing.T) {
	r := newRig(t)
	s, err := Open(context.Background(), Options{DataDir: t.TempDir(), PublicURL: "https://srv.test/", Now: func() time.Time { return r.now },
		PasswordIterations: 1000, WebDisabled: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	for _, p := range []string{"/", "/web/api/v1/account"} {
		resp, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Fatalf("GET %s with web off = %d", p, resp.StatusCode)
		}
	}
}

func TestWebSessionCookieSecure(t *testing.T) {
	cases := []struct {
		name   string
		url    string
		tls    bool
		proto  string
		secure bool
	}{
		{"loopback", "http://127.0.0.1:8090/", false, "", false},
		{"localhost", "http://localhost:8090/", false, "", false},
		{"ipv6 loopback", "http://[::1]:8090/", false, "", false},
		{"private 192.168", "http://192.168.0.8:8090/", false, "", false},
		{"private 10", "http://10.1.2.3/", false, "", false},
		{"private 172.16", "http://172.20.0.5:8090/", false, "", false},
		{"ipv6 ula", "http://[fd12:3456::8]:8090/", false, "", false},
		{"tailnet", "http://100.101.102.103:8090/", false, "", false},
		{"public ip", "http://203.0.113.7:8090/", false, "", true},
		{"public ipv6", "http://[2001:db8::7]:8090/", false, "", true},
		{"hostname", "http://rift.example.com/", false, "", true},
		{"private name", "http://devbox.lan:8090/", false, "", true},
		{"https private", "https://192.168.0.8:8090/", true, "", true},
		{"https public", "https://rift.example.com/", true, "", true},
		{"proxy https private", "http://192.168.0.8:8090/", false, "https", true},
		{"proxy http public", "http://203.0.113.7/", false, "http", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", tc.url+"web/api/v1/login", nil)
			if !tc.tls {
				r.TLS = nil
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			ck := (&Server{}).sessionCookie(r, "v", 60)
			if ck.Secure != tc.secure {
				t.Fatalf("Secure = %v, want %v", ck.Secure, tc.secure)
			}
		})
	}
}
