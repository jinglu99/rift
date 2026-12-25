package api

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/protocol"
)

func TestProxyTestAndPasswords(t *testing.T) {
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead.Close()
	f := &fakeSettings{}
	call := func(who auth.Principal, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		Handler(infoOnly, Services{Remote: true, DeviceSettings: f}).ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), who)))
		return rec
	}
	desk := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	web := auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}
	amy := auth.Principal{UserID: "u_amy", Device: "nAmy"}
	try := func(source, url string) string {
		return `{"source":"` + source + `","proxy":{"mode":"custom","url":"` + url + `"}}`
	}
	var got protocol.ProxyTestResult
	at := "http://" + dead.Addr().String()
	for _, who := range []auth.Principal{desk, web} {
		if rec := call(who, "POST", "/v1/proxy-test", try("agent:claude-code", at)); into(rec, &got) != http.StatusOK || got.OK || got.Message != "连不上设置的代理" {
			t.Fatalf("%s: %d %s", who.Device, rec.Code, rec.Body)
		}
	}
	withPassword := "http://me:s3cret@" + dead.Addr().String()
	for _, c := range []struct {
		name               string
		who                auth.Principal
		method, path, body string
		code               int
	}{
		{"a shared user tests", amy, "POST", "/v1/proxy-test", try("agent:agy", at), http.StatusForbidden},
		{"a provider has its own test", desk, "POST", "/v1/proxy-test", try("p_1", at), http.StatusBadRequest},
		{"an unknown agent", desk, "POST", "/v1/proxy-test", try("agent:x", at), http.StatusBadRequest},
		{"a setting that will not do", desk, "POST", "/v1/proxy-test", `{"source":"agent:agy","proxy":{"mode":"bad"}}`, http.StatusBadRequest},
		{"a password typed on the web, tested", web, "POST", "/v1/proxy-test", try("agent:agy", withPassword), http.StatusBadRequest},
		{"a password typed on the web, saved", web, "PUT", "/v1/device-settings", `{"proxies":{"p_1":{"mode":"custom","url":"` + withPassword + `"}}}`, http.StatusBadRequest},
		{"an address typed on the web", web, "PUT", "/v1/device-settings", `{"proxies":{"p_1":{"mode":"custom","url":"` + at + `"}}}`, http.StatusOK},
		{"a password from another device", desk, "PUT", "/v1/device-settings", `{"proxies":{"p_1":{"mode":"custom","url":"` + withPassword + `"}}}`, http.StatusOK},
	} {
		if rec := call(c.who, c.method, c.path, c.body); rec.Code != c.code || strings.Contains(rec.Body.String(), "s3cret") {
			t.Errorf("%s = %d %s, want %d", c.name, rec.Code, rec.Body, c.code)
		}
	}
	if f.sets != 2 {
		t.Errorf("saved %d times, want 2", f.sets)
	}
}
