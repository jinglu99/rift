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
	err    error
	saved  []protocol.SaveProviderRequest
	probed []protocol.ProbeProviderRequest
	calls  int
	// relayed lists each model relay the service was asked for, as "<provider> <path>".
	relayed []string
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

func (f *fakeProviders) ListModels(_ context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderModelsResponse, error) {
	f.calls++
	f.probed = append(f.probed, req)
	return protocol.ProviderModelsResponse{Models: []protocol.ModelInfo{{ID: "m1"}}}, f.err
}

func (f *fakeProviders) TestProvider(_ context.Context, req protocol.ProbeProviderRequest) (protocol.ProviderTestResult, error) {
	f.calls++
	f.probed = append(f.probed, req)
	return protocol.ProviderTestResult{Reason: protocol.TestKeyRejected, Message: "密钥被拒绝，请检查密钥"}, f.err
}

func (f *fakeProviders) SetRoute(context.Context, string, protocol.ProviderDeviceRoute) (protocol.ProviderView, error) {
	f.calls++
	return protocol.ProviderView{}, f.err
}

func (f *fakeProviders) Relay(w http.ResponseWriter, _ *http.Request, id, path string) {
	f.relayed = append(f.relayed, id+" "+path)
	w.WriteHeader(http.StatusNoContent)
}

var providerRoutes = []struct{ method, path, body string }{
	{"POST", "/v1/providers", `{"kind":"api_anthropic","api_key":"sk-1"}`},
	{"PUT", "/v1/providers/p_1", `{"api_key":"sk-1"}`},
	{"DELETE", "/v1/providers/p_1?revision=1", ``},
	{"PUT", "/v1/providers/p_1/route", `{"device_id":"d","mode":"off"}`},
	{"POST", "/v1/providers/models", `{"kind":"api_anthropic","base_url":"https://a.example.com","api_key":"sk-1"}`},
	{"POST", "/v1/providers/test", `{"kind":"api_anthropic","base_url":"https://a.example.com","api_key":"sk-1","model":"m1"}`},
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
	if f.calls != 7 || len(f.saved) != 2 || f.saved[0].APIKey != "sk-1" || len(f.probed) != 2 || f.probed[1].Model != "m1" || f.probed[0].APIKey != "sk-1" {
		t.Fatalf("calls = %d saved = %+v probed = %+v", f.calls, f.saved, f.probed)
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
	// Probes carry keys and reach out from this device, so remotely they do not exist at all.
	for _, path := range []string{"/v1/providers/models", "/v1/providers/test"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest("POST", path, strings.NewReader(`{"kind":"local_model","base_url":"http://127.0.0.1:11434","model":"m"}`))))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("remote POST %s = %d %s", path, rec.Code, rec.Body)
		}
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

func TestProviderProbeReplies(t *testing.T) {
	f := &fakeProviders{}
	h := auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Providers: f}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/providers/test", strings.NewReader(`{"kind":"api_anthropic","base_url":"https://a.example.com","model":"m1"}`)))
	// A failed test is still a test that ran.
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"reason":"key_rejected"`) || !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("test = %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/providers/models", strings.NewReader(`{"kind":`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d", rec.Code)
	}
	cases := []struct {
		err    error
		status int
		msg    string
	}{
		{&providers.ValidationError{Msg: "改了服务地址，请重新填写密钥再获取或测试"}, 400, "改了服务地址"},
		{&providers.ServiceError{Status: 502, Msg: "密钥被拒绝，没能获取模型列表"}, 502, "密钥被拒绝"},
		{errors.New("read: sk-leak"), 502, "暂时连不上"},
	}
	for _, tc := range cases {
		for _, path := range []string{"/v1/providers/models", "/v1/providers/test"} {
			f := &fakeProviders{err: tc.err}
			h := auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Providers: f}))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(`{"kind":"api_anthropic","base_url":"https://a.example.com","api_key":"sk-leak","model":"m"}`)))
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.msg) || strings.Contains(rec.Body.String(), "sk-leak") {
				t.Fatalf("%s %v → %d %s", path, tc.err, rec.Code, rec.Body)
			}
		}
	}
}
