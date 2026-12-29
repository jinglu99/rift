package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// While rift-server stops, or its disk is in trouble, no login may be called invalid: devices log out over that, and
// clear what they keep (decision 0253). One that was revoked is still refused everywhere.
func TestNoLoginIsRefusedForWantOfTheDatabase(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	d := r.device(t, "admin", adminPass, protocol.KindComputer, "nA")
	gone := r.device(t, "admin", adminPass, protocol.KindComputer, "nB")
	if err := r.s.RemoveDevice(ctx, d.DeviceCredential, gone.DeviceID); err != nil {
		t.Fatal(err)
	}
	secret, err := r.s.WebLogin(ctx, "admin", adminPass)
	if err != nil {
		t.Fatal(err)
	}
	h := r.s.Handler()
	ask := func(method, path, cred, session, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if cred != "" {
			req.Header.Set("Authorization", "Bearer "+cred)
		}
		if session != "" {
			req.AddCookie(&http.Cookie{Name: webCookie, Value: session})
		}
		if method != http.MethodGet && strings.HasPrefix(path, webAPIPrefix) {
			req.Header.Set("Origin", "https://srv.test")
			req.Header.Set(webHeader, "1")
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	device := []string{"/v1/relay/listen", "/v1/relay/dial?device=x", "/v1/relay/accept?stream=x", "/v1/account", "/v1/trust", "/v1/devices",
		"/v1/accessible-devices", "/v1/providers", "/v1/agent-prefs", "/v1/env-vars"}
	web := []string{"/web/api/v1/devices", "/web/api/v1/account/server/devices"}
	for _, p := range device {
		if code := ask("GET", p, gone.DeviceCredential, "", ""); code != http.StatusUnauthorized {
			t.Errorf("%s with a revoked credential = %d", p, code)
		}
	}
	for _, p := range web {
		if code := ask("GET", p, "", "no such session", ""); code != http.StatusUnauthorized {
			t.Errorf("%s without a session = %d", p, code)
		}
	}

	r.s.db.Close()
	for _, p := range device {
		if code := ask("GET", p, d.DeviceCredential, "", ""); code < 500 {
			t.Errorf("%s = %d", p, code)
		}
	}
	for _, p := range append(web, "/web/api/v1/account") {
		if code := ask("GET", p, "", secret, ""); code < 500 {
			t.Errorf("%s = %d", p, code)
		}
	}
	for _, c := range []struct{ path, cred, body string }{
		{"/v1/token", d.DeviceCredential, ""},
		{"/v1/login", "", `{"login":"admin","password":"` + adminPass + `","device":{"name":"x","kind":"computer","platform":"linux/amd64","pubkey":"` + dev(protocol.KindComputer).Pubkey + `"}}`},
		{"/web/api/v1/login", "", `{"login":"admin","password":"` + adminPass + `"}`},
	} {
		if code := ask("POST", c.path, c.cred, "", c.body); code < 500 {
			t.Errorf("POST %s = %d", c.path, code)
		}
	}
}
