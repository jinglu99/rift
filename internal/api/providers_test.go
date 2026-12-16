package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/providers"
)

type fakeProviders struct {
	err   error
	saved []protocol.SaveProviderRequest
	calls int
}

func (f *fakeProviders) List(context.Context) (protocol.ProvidersView, error) {
	f.calls++
	return protocol.ProvidersView{Providers: []protocol.ProviderView{{Provider: protocol.ProviderConfig{ID: "p_1"}}}, Synced: true}, f.err
}

func (f *fakeProviders) Create(_ context.Context, req protocol.SaveProviderRequest) (protocol.ProviderView, error) {
	f.calls++
	f.saved = append(f.saved, req)
	return protocol.ProviderView{}, f.err
}

func (f *fakeProviders) Update(_ context.Context, _ string, req protocol.SaveProviderRequest) (protocol.ProviderView, error) {
	f.calls++
	f.saved = append(f.saved, req)
	return protocol.ProviderView{}, f.err
}

func (f *fakeProviders) Delete(context.Context, string, int64) error { f.calls++; return f.err }

func (f *fakeProviders) SetRoute(context.Context, string, protocol.ProviderDeviceRoute) (protocol.ProviderView, error) {
	f.calls++
	return protocol.ProviderView{}, f.err
}

var providerRoutes = []struct{ method, path, body string }{
	{"POST", "/v1/providers", `{"kind":"api_anthropic","api_key":"sk-1"}`},
	{"PUT", "/v1/providers/p_1", `{"api_key":"sk-1"}`},
	{"DELETE", "/v1/providers/p_1?revision=1", ``},
	{"PUT", "/v1/providers/p_1/route", `{"device_id":"d","mode":"off"}`},
}

func TestProvidersLocalOwnerEdits(t *testing.T) {
	f := &fakeProviders{}
	h := auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Providers: f}))
	for _, c := range append(providerRoutes, struct{ method, path, body string }{"GET", "/v1/providers", ""}) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("local %s %s = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if f.calls != 5 || len(f.saved) != 2 || f.saved[0].APIKey != "sk-1" {
		t.Fatalf("calls = %d saved = %+v", f.calls, f.saved)
	}
}

func TestProvidersRemoteIsReadOnlyForTheOwner(t *testing.T) {
	f := &fakeProviders{}
	h := Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Remote: true, Providers: f})
	for _, c := range providerRoutes {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))))
		if rec.Code/100 == 2 {
			t.Fatalf("remote %s %s = %d", c.method, c.path, rec.Code)
		}
	}
	if f.calls != 0 {
		t.Fatalf("remote writes reached the service: %d", f.calls)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("GET", "/v1/providers", nil)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "p_1") {
		t.Fatalf("remote owner list = %d %s", rec.Code, rec.Body)
	}
	shared := httptest.NewRequest("GET", "/v1/providers", nil)
	shared = shared.WithContext(auth.WithPrincipal(shared.Context(), auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{"/tmp"}}))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, shared)
	if rec.Code != http.StatusForbidden || f.calls != 1 {
		t.Fatalf("shared user list = %d calls=%d", rec.Code, f.calls)
	}
}

type srvErr struct {
	status int
	msg    string
}

func (e srvErr) Error() string       { return "rift-server: " + e.msg + " sk-leak" }
func (e srvErr) HTTPStatus() int     { return e.status }
func (e srvErr) UserMessage() string { return e.msg }

func TestProvidersErrors(t *testing.T) {
	cases := []struct {
		err    error
		status int
		msg    string
	}{
		{&providers.ValidationError{Msg: "请填写密钥"}, 400, "请填写密钥"},
		{providers.ErrNotFound, 404, "找不到这个模型供应商"},
		{srvErr{409, "这个模型供应商刚被别的设备改过，请刷新后再改"}, 409, "刚被别的设备改过"},
		{srvErr{401, ""}, 409, "重新登录"},
		{srvErr{404, ""}, 502, "服务端版本太旧"},
		{errors.New("dial tcp: sk-leak"), 502, "暂时连不上服务端"},
	}
	for _, tc := range cases {
		f := &fakeProviders{err: tc.err}
		h := auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Providers: f}))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("PUT", "/v1/providers/p_1", strings.NewReader(`{"api_key":"sk-leak"}`)))
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.msg) || strings.Contains(rec.Body.String(), "sk-leak") {
			t.Fatalf("%v → %d %s", tc.err, rec.Code, rec.Body)
		}
	}
}
