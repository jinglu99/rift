package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rift/internal/auth"
	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/providers"
	"rift/internal/serverclient"
)

type fakeProviders struct {
	err    error
	saved  []protocol.SaveProviderRequest
	probed []protocol.ProbeProviderRequest
	calls  int
	// relayed lists each model relay the service was asked for, as "<device> <provider> <path>".
	relayed []string
	// received lists each key push the service was asked to take.
	received []keyPush
	// syncs hears of each run asked of the service; nil drops the request.
	syncs chan struct{}
}

type keyPush struct {
	id   string
	push protocol.ProviderKeyPush
}

func (f *fakeProviders) SyncKeys(context.Context) {
	if f.syncs != nil {
		f.syncs <- struct{}{}
	}
}

func (f *fakeProviders) ReceiveKey(_ context.Context, id string, push protocol.ProviderKeyPush) error {
	f.calls++
	f.received = append(f.received, keyPush{id, push})
	return f.err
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

func (f *fakeProviders) Relay(w http.ResponseWriter, _ *http.Request, from, id, path string) {
	f.relayed = append(f.relayed, from+" "+id+" "+path)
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

var remoteProviderEdits = []struct{ method, path, body string }{
	{"PUT", "/v1/providers/p_1", `{"kind":"api_anthropic","name":"网关","base_url":"https://a.example.com","revision":3}`},
	{"DELETE", "/v1/providers/p_1?revision=3", ``},
	{"PUT", "/v1/providers/p_1/route", `{"device_id":"d","mode":"off"}`},
	{"POST", "/v1/providers/models", `{"provider_id":"p_1","kind":"api_anthropic","base_url":"https://a.example.com"}`},
	{"POST", "/v1/providers/test", `{"provider_id":"p_1","kind":"api_anthropic","base_url":"https://a.example.com","model":"m1"}`},
}

// From another of the owner's devices and from the web, the owner edits what is saved about a provider and probes it with
// the key kept here. A request that carries a key, even an empty one or under another spelling of the name, and a probe
// of nothing saved are refused before the service sees them (decision 0110); the owner's own computers may do more
// (TestProvidersSetUpFromOwnComputers).
func TestProvidersRemoteEditsCarryNoKey(t *testing.T) {
	f := &fakeProviders{}
	h := Handler(infoOnly, Services{Remote: true, Providers: f})
	for _, c := range remoteProviderEdits {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))))
		if rec.Code != http.StatusOK {
			t.Fatalf("remote %s %s = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	if f.calls != 5 || len(f.saved) != 1 || f.saved[0].Name != "网关" || f.saved[0].APIKey != "" || f.saved[0].ClearKey ||
		len(f.probed) != 2 || f.probed[0].ProviderID != "p_1" || f.probed[1].ProviderID != "p_1" {
		t.Fatalf("calls = %d saved = %+v probed = %+v", f.calls, f.saved, f.probed)
	}
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/v1/providers/p_1", `{"kind":"api_anthropic","name":"n","base_url":"https://a.example.com","api_key":""}`},
		{"PUT", "/v1/providers/p_1", `{"kind":"api_anthropic","name":"n","base_url":"https://a.example.com","clear_key":false}`},
		{"PUT", "/v1/providers/p_1", `{"kind":"api_anthropic","name":"n","base_url":"https://a.example.com","API_KEY":"sk-1"}`},
		{"PUT", "/v1/providers/p_1/route", `{"device_id":"d","mode":"off","api_key":"sk-1"}`},
		{"POST", "/v1/providers/models", `{"provider_id":"p_1","kind":"api_anthropic","base_url":"https://a.example.com","api_key":"sk-1"}`},
		{"POST", "/v1/providers/test", `{"provider_id":"p_1","kind":"api_anthropic","base_url":"https://a.example.com","api_key":"sk-1","model":"m1"}`},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "密钥只能在设备上填写") {
			t.Fatalf("remote %s %s with a key in the body = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
	// A field this riftd does not know means the sender means something else by it.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("PUT", "/v1/providers/p_1", strings.NewReader(`{"kind":"api_anthropic","name":"n","base_url":"https://a.example.com","passphrase":"x"}`))))
	if rec.Code != http.StatusBadRequest || f.calls != 5 {
		t.Fatalf("remote PUT with an unknown field = %d %s", rec.Code, rec.Body)
	}
	// A probe of nothing saved would have no key to go by, only one typed in.
	for _, path := range []string{"/v1/providers/models", "/v1/providers/test"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, asOwner(httptest.NewRequest("POST", path, strings.NewReader(`{"kind":"local_model","base_url":"http://127.0.0.1:11434","model":"m"}`))))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("remote POST %s of nothing saved = %d %s", path, rec.Code, rec.Body)
		}
	}
	if f.calls != 5 {
		t.Fatalf("refused requests reached the service: calls = %d", f.calls)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("POST", "/v1/providers", strings.NewReader(`{"kind":"api_anthropic","api_key":"sk-1"}`))))
	if rec.Code != http.StatusForbidden || f.calls != 5 {
		t.Fatalf("adding a provider from elsewhere = %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, asOwner(httptest.NewRequest("GET", "/v1/providers", nil)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "p_1") {
		t.Fatalf("remote owner list = %d %s", rec.Code, rec.Body)
	}
	// The web is the owner too; a shared user and a delegated request are not.
	web := httptest.NewRequest("PUT", "/v1/providers/p_1", strings.NewReader(remoteProviderEdits[0].body))
	web = web.WithContext(auth.WithPrincipal(web.Context(), auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, web)
	if rec.Code != http.StatusOK || f.saved[len(f.saved)-1].Name != "网关" {
		t.Fatalf("web edit = %d %s", rec.Code, rec.Body)
	}
	for name, p := range map[string]auth.Principal{
		"shared user": {UserID: "u_amy", Device: "nAmy", Workdirs: []string{"/tmp"}},
	} {
		for _, c := range remoteProviderEdits {
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			req = req.WithContext(auth.WithPrincipal(req.Context(), p))
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("%s %s %s = %d %s", name, c.method, c.path, rec.Code, rec.Body)
			}
		}
	}
	if f.calls != 7 {
		t.Fatalf("calls = %d, want the five edits and the web's", f.calls)
	}
}

// The account's own computers and servers set up a provider here as if at this device, key included (decision 0199): the
// web gateway, a phone, a shared user and a delegated request do not.
func TestProvidersSetUpFromOwnComputers(t *testing.T) {
	f := &fakeProviders{syncs: make(chan struct{}, 1)}
	dir := devices.NewDirectory(nil)
	dir.Offline(protocol.Info{DeviceID: "nA", Name: "nA"}, devices.Meta{Kind: protocol.KindComputer, Mine: true}, "")
	dir.Offline(protocol.Info{DeviceID: "nPhone", Name: "nPhone"}, devices.Meta{Kind: protocol.KindPhone, Mine: true}, "")
	h := Handler(infoOnly, Services{Remote: true, Providers: f, Joined: fixed(Joined{Devices: dir})})
	call := func(p auth.Principal, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req.WithContext(auth.WithPrincipal(req.Context(), p)))
		return rec
	}
	const (
		add   = `{"kind":"api_anthropic","name":"n","base_url":"http://127.0.0.1:1","api_key":"sk-1"}`
		probe = `{"kind":"api_anthropic","base_url":"http://127.0.0.1:1","api_key":"sk-1","model":"m"}`
		local = `{"kind":"local_model","base_url":"http://127.0.0.1:1","model":"m"}`
	)
	own := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	for _, c := range []struct{ path, body string }{
		{"/v1/providers", add},
		{"/v1/providers/models", probe}, {"/v1/providers/test", probe},
		{"/v1/providers/models", local}, {"/v1/providers/test", local},
	} {
		if rec := call(own, c.path, c.body); rec.Code != http.StatusOK {
			t.Fatalf("own computer POST %s %s = %d %s", c.path, c.body, rec.Code, rec.Body)
		}
	}
	if len(f.saved) != 1 || f.saved[0].APIKey != "sk-1" || len(f.probed) != 4 || f.probed[0].APIKey != "sk-1" || f.probed[1].APIKey != "sk-1" {
		t.Fatalf("saved = %+v probed = %+v", f.saved, f.probed)
	}
	select {
	case <-f.syncs:
	case <-time.After(5 * time.Second):
		t.Fatal("the new key was not carried to the other devices")
	}
	if rec := call(own, "/v1/providers", `{"kind":"api_anthropic","passphrase":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("adding with an unknown field = %d %s", rec.Code, rec.Body)
	}
	// Changing a saved key stays with the device it is typed on, which carries it on by itself.
	put := httptest.NewRequest("PUT", "/v1/providers/p_1", strings.NewReader(`{"api_key":"sk-1"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, put.WithContext(auth.WithPrincipal(put.Context(), own)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), keyStaysOnDevice) {
		t.Fatalf("own computer PUT with a key = %d %s", rec.Code, rec.Body)
	}

	calls := f.calls
	for name, c := range map[string]struct {
		p     auth.Principal
		probe int
	}{
		"web":       {auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}, 400},
		"phone":     {auth.Principal{UserID: "u_me", Owner: true, Device: "nPhone"}, 400},
		"unknown":   {auth.Principal{UserID: "u_me", Owner: true, Device: "nNew"}, 400},
		"delegated": {auth.Principal{UserID: "u_me", Owner: true, Device: "nA", Delegated: true}, 403},
		"shared":    {auth.Principal{UserID: "u_amy", Device: "nAmy"}, 403},
	} {
		if rec := call(c.p, "/v1/providers", add); rec.Code != http.StatusForbidden {
			t.Fatalf("%s adds a provider = %d %s", name, rec.Code, rec.Body)
		}
		for _, path := range []string{"/v1/providers/models", "/v1/providers/test"} {
			for _, body := range []string{probe, local} {
				if rec := call(c.p, path, body); rec.Code != c.probe {
					t.Fatalf("%s POST %s %s = %d %s, want %d", name, path, body, rec.Code, rec.Body, c.probe)
				}
			}
		}
	}
	if f.calls != calls {
		t.Fatalf("refused requests reached the service: calls = %d, were %d", f.calls, calls)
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

const keyBody = `{"api_key":"sk-1","key_revision":2,"base_url":"https://a.example.com"}`

// Only the account's own computers and servers hand each other keys (decision 0108): not the web gateway, which holds
// none, not a phone, not a device someone else shared. The local socket has no such route at all.
func TestProviderKeyOnlyFromOwnComputers(t *testing.T) {
	f := &fakeProviders{}
	dir := devices.NewDirectory(nil)
	add := func(id, kind string, mine bool) {
		dir.Offline(protocol.Info{DeviceID: id, Name: id}, devices.Meta{Kind: kind, Mine: mine}, "")
	}
	add("nA", protocol.KindComputer, true)
	add("nPhone", protocol.KindPhone, true)
	add("nShared", protocol.KindServer, false)
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	h := Handler(info, Services{Remote: true, Providers: f, Joined: fixed(Joined{Devices: dir})})
	call := func(p auth.Principal, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/v1/provider-key/p_1", strings.NewReader(body))
		r = r.WithContext(auth.WithPrincipal(r.Context(), p))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	own := auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	if rec := call(own, keyBody); rec.Code != http.StatusNoContent {
		t.Fatalf("own computer = %d %s", rec.Code, rec.Body)
	}
	if len(f.received) != 1 || f.received[0].id != "p_1" || f.received[0].push != (protocol.ProviderKeyPush{APIKey: "sk-1", KeyRevision: 2, BaseURL: "https://a.example.com"}) {
		t.Fatalf("received = %+v", f.received)
	}
	// The receiver's own words go back to the device that pushes.
	f.err = &providers.ServiceError{Status: http.StatusConflict, Msg: "密钥的版本比服务端记录的新，稍后再同步"}
	if rec := call(own, keyBody); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "版本比服务端记录的新") {
		t.Fatalf("a push that is doubted = %d %s", rec.Code, rec.Body)
	}
	// A field this riftd does not know means something else by the request.
	f.err, f.received = nil, nil
	if rec := call(own, `{"api_key":"sk-1","key_revision":2,"base_url":"https://a.example.com","extra":1}`); rec.Code != http.StatusBadRequest || len(f.received) != 0 {
		t.Fatalf("unknown field = %d %s, reached the service: %+v", rec.Code, rec.Body, f.received)
	}
	if rec := call(own, `{"api_key"`); rec.Code != http.StatusBadRequest || len(f.received) != 0 {
		t.Fatalf("broken body = %d %s", rec.Code, rec.Body)
	}
	for name, p := range map[string]auth.Principal{
		"the web gateway":            {UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID},
		"a phone":                    {UserID: "u_me", Owner: true, Device: "nPhone"},
		"a device shared by someone": {UserID: "u_me", Owner: true, Device: "nShared"},
		"an unknown device":          {UserID: "u_me", Owner: true, Device: "nElsewhere"},
		"a delegated request":        {UserID: "u_me", Owner: true, Device: "nA", Delegated: true},
		"a shared user":              {UserID: "u_amy", Device: "nAmy"},
	} {
		if rec := call(p, keyBody); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if len(f.received) != 0 {
		t.Fatalf("a refused caller pushed a key: %+v", f.received)
	}
	rec := httptest.NewRecorder()
	auth.Local(Handler(info, Services{Providers: f})).ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/v1/provider-key/p_1", strings.NewReader(keyBody)))
	if rec.Code != http.StatusNotFound || len(f.received) != 0 {
		t.Fatalf("local key push = %d %s", rec.Code, rec.Body)
	}
}

// A key saved or cleared on this device is carried to the other devices once the save went through; the person saving
// does not wait for that, and so it is when who can use the provider changed; a refused save carries nothing.
func TestProviderSaveCarriesKeysOn(t *testing.T) {
	f := &fakeProviders{syncs: make(chan struct{}, 8)}
	h := auth.Local(Handler(func(*http.Request) protocol.Info { return protocol.Info{} }, Services{Providers: f}))
	synced := func(what string) {
		t.Helper()
		select {
		case <-f.syncs:
		case <-time.After(2 * time.Second):
			t.Fatalf("no run followed %s", what)
		}
	}
	quiet := func(what string) {
		t.Helper()
		select {
		case <-f.syncs:
			t.Fatalf("a run followed %s", what)
		case <-time.After(30 * time.Millisecond):
		}
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/v1/providers", `{"kind":"api_anthropic","api_key":"sk-1"}`},
		{"PUT", "/v1/providers/p_1", `{"api_key":"sk-1"}`},
		{"PUT", "/v1/providers/p_1", `{"clear_key":true}`},
		// More devices may be meant to have the key now.
		{"PUT", "/v1/providers/p_1", `{"sharing":"shared"}`},
		{"PUT", "/v1/providers/p_1/route", `{"device_id":"d","mode":"direct"}`},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		synced(c.method + " " + c.path)
	}
	for _, c := range []struct{ method, path, body string }{
		{"PUT", "/v1/providers/p_1", `{"name":"新名字"}`},
		{"DELETE", "/v1/providers/p_1?revision=1", ``},
		{"PUT", "/v1/providers/p_1/route", `{"device_id":"d","mode":"off"}`},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		quiet(c.method + " " + c.path)
	}
	// A save the server refused has changed no key.
	f.err = errors.New("连不上服务端")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("PUT", "/v1/providers/p_1", strings.NewReader(`{"api_key":"sk-1"}`)))
	quiet("a refused save")
}

// rift-server from before a field answers as it does to a key in the wrong place; that is no help to the person saving.
func TestProviderSaveOnAnOldServerSaysSo(t *testing.T) {
	f := &fakeProviders{err: &serverclient.StatusError{Status: http.StatusBadRequest, Message: protocol.ProviderStrictError}}
	h := auth.Local(Handler(infoOnly, Services{Providers: f}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/providers", strings.NewReader(`{"sharing":"private"}`)))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "请先升级服务端") {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
}
