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
	"rift/internal/envvars"
	"rift/internal/protocol"
)

type fakeEnvVars struct {
	err   error
	calls []string
	saved []protocol.SaveEnvVarRequest
	from  string
	got   []protocol.EnvVarPush
	syncs chan struct{}
}

func (f *fakeEnvVars) List(context.Context) (protocol.EnvVarsView, error) {
	f.calls = append(f.calls, "list")
	return protocol.EnvVarsView{Vars: []protocol.EnvVarView{{Var: protocol.EnvVarMeta{ID: "ev_1", Name: "TOKEN"}}}}, f.err
}

func (f *fakeEnvVars) save(what string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	f.calls, f.saved = append(f.calls, what), append(f.saved, req)
	return protocol.EnvVarView{}, f.err
}

func (f *fakeEnvVars) Create(_ context.Context, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	return f.save("create", req)
}

func (f *fakeEnvVars) Update(_ context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	return f.save("update "+id, req)
}

func (f *fakeEnvVars) Replace(_ context.Context, id string, req protocol.SaveEnvVarRequest) (protocol.EnvVarView, error) {
	return f.save("replace "+id, req)
}

func (f *fakeEnvVars) Delete(_ context.Context, id string, _ int64) error {
	f.calls = append(f.calls, "delete "+id)
	return f.err
}

func (f *fakeEnvVars) SoleValues(context.Context) (int, error) { return 2, f.err }

func (f *fakeEnvVars) Receive(_ context.Context, device, key string, p protocol.EnvVarPush) error {
	f.from, f.got = device+" "+key, append(f.got, p)
	return f.err
}

func (f *fakeEnvVars) Sync(context.Context) {
	if f.syncs != nil {
		f.syncs <- struct{}{}
	}
}

var envVarEdits = []struct{ method, path, body string }{
	{"POST", "/v1/env-vars", `{"name":"TOKEN","note":"","value":"sk-1","device_ids":[],"revision":0}`},
	{"PUT", "/v1/env-vars/ev_1", `{"name":"TOKEN","note":"","value":"sk-1","device_ids":["d"],"revision":1}`},
	{"POST", "/v1/env-vars/ev_1/replace", `{"name":"TOKEN","note":"","value":"sk-1","device_ids":["d"],"revision":1}`},
	{"DELETE", "/v1/env-vars/ev_1?revision=1", ``},
}

func send(h http.Handler, p *auth.Principal, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if p != nil {
		r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestEnvVarsEditedOnTheDeviceOnly(t *testing.T) {
	f := &fakeEnvVars{syncs: make(chan struct{}, 8)}
	local := auth.Local(Handler(noInfo, Services{EnvVars: f}))
	remote := Handler(noInfo, Services{EnvVars: f, Remote: true})
	own := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	for _, c := range envVarEdits {
		if rec := send(remote, own, c.method, c.path, c.body); rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("from another device %s %s = %d", c.method, c.path, rec.Code)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("an edit from elsewhere went through: %v", f.calls)
	}
	for _, c := range envVarEdits {
		if rec := send(local, nil, c.method, c.path, c.body); rec.Code != http.StatusOK {
			t.Errorf("here %s %s = %d %s", c.method, c.path, rec.Code, rec.Body)
		}
		select {
		case <-f.syncs:
		case <-time.After(5 * time.Second):
			t.Errorf("%s %s was not carried on", c.method, c.path)
		}
	}
	if len(f.saved) != 3 || f.saved[0].Value != "sk-1" {
		t.Errorf("saved = %+v", f.saved)
	}
	if rec := send(local, nil, "GET", "/v1/env-vars-sole", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"count":2`) {
		t.Errorf("sole = %d %s", rec.Code, rec.Body)
	}
	if rec := send(local, nil, "DELETE", "/v1/env-vars/ev_1", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("a delete without revision = %d", rec.Code)
	}
}

func TestEnvVarsReadByTheOwner(t *testing.T) {
	f := &fakeEnvVars{}
	h := Handler(noInfo, Services{EnvVars: f, Remote: true})
	if rec := send(h, &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}, "GET", "/v1/env-vars", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "TOKEN") {
		t.Errorf("the owner = %d %s", rec.Code, rec.Body)
	}
	for name, p := range map[string]auth.Principal{
		"a shared user": {UserID: "u_amy", Device: "nAmy"},
		"a delegation":  {UserID: "u_me", Owner: true, Device: "nA", Delegated: true},
	} {
		if rec := send(h, &p, "GET", "/v1/env-vars", ""); rec.Code != http.StatusForbidden {
			t.Errorf("%s = %d", name, rec.Code)
		}
	}
}

func TestEnvVarErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		says   string
	}{
		{&envvars.Error{Status: 409, Msg: "刚在另一台设备上改过"}, 409, "刚在另一台设备上改过"},
		{errors.New("open /x: sk-leak"), 500, "没有保存"},
	} {
		h := auth.Local(Handler(noInfo, Services{EnvVars: &fakeEnvVars{err: tc.err}}))
		rec := send(h, nil, "POST", "/v1/env-vars", envVarEdits[0].body)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.says) || strings.Contains(rec.Body.String(), "sk-") {
			t.Errorf("%v = %d %s", tc.err, rec.Code, rec.Body)
		}
	}
}

func TestEnvVarPushOnlyFromOwnComputers(t *testing.T) {
	f := &fakeEnvVars{}
	dir := devices.NewDirectory(nil)
	for id, m := range map[string]devices.Meta{"nA": {Kind: protocol.KindComputer, Mine: true}, "nPhone": {Kind: protocol.KindPhone, Mine: true},
		"nShared": {Kind: protocol.KindServer}} {
		dir.Offline(protocol.Info{DeviceID: id, Name: id}, m, "")
	}
	h := Handler(noInfo, Services{Remote: true, EnvVars: f, Joined: fixed(Joined{Devices: dir})})
	const body = `{"id":"ev_1","name":"TOKEN","note":"","value":"sk-1","devices":[{"device_id":"nA","key_hash":"k"}],"revision":2,"write_id":"w_1"}`
	own := auth.Principal{UserID: "u_me", Owner: true, Device: "nA", KeyHash: "k"}
	if rec := send(h, &own, "PUT", "/v1/env-var/ev_1", body); rec.Code != http.StatusNoContent || f.from != "nA k" || len(f.got) != 1 || f.got[0].Value != "sk-1" {
		t.Fatalf("own computer = %d %s, reached the service as %q", rec.Code, rec.Body, f.from)
	}
	f.got = nil
	for name, tc := range map[string]struct {
		p      auth.Principal
		path   string
		body   string
		status int
	}{
		"another id in the path": {own, "/v1/env-var/ev_2", body, 400},
		"an unknown field":       {own, "/v1/env-var/ev_1", strings.Replace(body, `"note"`, `"extra":1,"note"`, 1), 400},
		"the web gateway":        {auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID, KeyHash: "k"}, "/v1/env-var/ev_1", body, 403},
		"a phone":                {auth.Principal{UserID: "u_me", Owner: true, Device: "nPhone", KeyHash: "k"}, "/v1/env-var/ev_1", body, 403},
		"someone's shared one":   {auth.Principal{UserID: "u_me", Owner: true, Device: "nShared", KeyHash: "k"}, "/v1/env-var/ev_1", body, 403},
		"a delegation":           {auth.Principal{UserID: "u_me", Owner: true, Device: "nA", KeyHash: "k", Delegated: true}, "/v1/env-var/ev_1", body, 403},
		"a shared user":          {auth.Principal{UserID: "u_amy", Device: "nAmy", KeyHash: "k"}, "/v1/env-var/ev_1", body, 403},
	} {
		if rec := send(h, &tc.p, "PUT", tc.path, tc.body); rec.Code != tc.status {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := send(auth.Local(Handler(noInfo, Services{EnvVars: f})), nil, "PUT", "/v1/env-var/ev_1", body); rec.Code != http.StatusNotFound {
		t.Errorf("over the local socket = %d", rec.Code)
	}
	if len(f.got) != 0 {
		t.Errorf("a refused push reached the service: %+v", f.got)
	}
}

func TestLooksSecretHasACode(t *testing.T) {
	f := &fakeEnvVars{err: envvars.ErrLooksSecret}
	rec := send(auth.Local(Handler(noInfo, Services{EnvVars: f})), nil, "POST", "/v1/env-vars", `{"name":"A","kind":"plain","value":"x"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"looks_secret"`) {
		t.Errorf("= %d %s", rec.Code, rec.Body)
	}
	f.err = &envvars.Error{Status: 409, Msg: "别的"}
	if rec := send(auth.Local(Handler(noInfo, Services{EnvVars: f})), nil, "POST", "/v1/env-vars", `{"name":"A"}`); strings.Contains(rec.Body.String(), "code") {
		t.Errorf("another refusal = %s", rec.Body)
	}
}
