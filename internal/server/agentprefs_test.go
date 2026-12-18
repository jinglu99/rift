package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func sonnetPrefs() protocol.SaveAgentPrefsRequest {
	return protocol.SaveAgentPrefsRequest{DefaultModel: "claude-sonnet-4-6", DefaultEffort: protocol.EffortHigh,
		HiddenModels: []protocol.ModelRef{{Model: "claude-haiku"}}}
}

func TestAgentPrefsSaveAndConflict(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	list, err := r.s.AgentPrefs(ctx, r.mac.DeviceCredential)
	if err != nil || len(list.Prefs) != 0 {
		t.Fatalf("fresh = %+v, %v", list, err)
	}
	got, err := r.s.PutAgentPrefs(ctx, r.mac.DeviceCredential, protocol.AgentClaudeCode, sonnetPrefs())
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 1 || got.Agent != protocol.AgentClaudeCode || got.DefaultModel != "claude-sonnet-4-6" || len(got.HiddenModels) != 1 || got.UpdatedAt == "" {
		t.Fatalf("created = %+v", got)
	}
	// A second device creating from revision 0 lost the race and must not overwrite.
	_, err = r.s.PutAgentPrefs(ctx, r.box.DeviceCredential, protocol.AgentClaudeCode, sonnetPrefs())
	wantStatus(t, err, http.StatusConflict)

	upd := sonnetPrefs()
	upd.DefaultEffort, upd.HiddenModels, upd.Revision = "", nil, 1
	got2, err := r.s.PutAgentPrefs(ctx, r.box.DeviceCredential, protocol.AgentClaudeCode, upd)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Revision != 2 || got2.DefaultEffort != "" || got2.HiddenModels == nil || len(got2.HiddenModels) != 0 {
		t.Fatalf("updated = %+v", got2)
	}
	_, err = r.s.PutAgentPrefs(ctx, r.mac.DeviceCredential, protocol.AgentClaudeCode, upd)
	wantStatus(t, err, http.StatusConflict)

	if _, err := r.s.PutAgentPrefs(ctx, r.mac.DeviceCredential, protocol.AgentAntigravity, protocol.SaveAgentPrefsRequest{DefaultModel: "gemini"}); err != nil {
		t.Fatal(err)
	}
	list, _ = r.s.AgentPrefs(ctx, r.box.DeviceCredential)
	byAgent := map[protocol.AgentKind]protocol.AgentPrefs{}
	for _, p := range list.Prefs {
		byAgent[p.Agent] = p
	}
	if len(list.Prefs) != 2 || byAgent[protocol.AgentClaudeCode].Revision != 2 || byAgent[protocol.AgentAntigravity].DefaultModel != "gemini" {
		t.Fatalf("list = %+v", list)
	}
}

func TestAgentPrefsRefused(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg()); err != nil {
		t.Fatal(err)
	}
	with := func(f func(*protocol.SaveAgentPrefsRequest)) protocol.SaveAgentPrefsRequest {
		req := sonnetPrefs()
		f(&req)
		return req
	}
	cases := []struct {
		name  string
		agent protocol.AgentKind
		req   protocol.SaveAgentPrefsRequest
	}{
		{"unknown agent", "codex", sonnetPrefs()},
		{"unknown effort", protocol.AgentClaudeCode, with(func(p *protocol.SaveAgentPrefsRequest) { p.DefaultEffort = "ultra" })},
		{"agy with effort", protocol.AgentAntigravity, sonnetPrefs()},
		{"agy with provider", protocol.AgentAntigravity, protocol.SaveAgentPrefsRequest{DefaultProviderID: "p_1"}},
		{"long model", protocol.AgentClaudeCode, with(func(p *protocol.SaveAgentPrefsRequest) { p.DefaultModel = strings.Repeat("m", 201) })},
		{"long hidden model", protocol.AgentClaudeCode, with(func(p *protocol.SaveAgentPrefsRequest) {
			p.HiddenModels = []protocol.ModelRef{{Model: strings.Repeat("m", 201)}}
		})},
		{"too many hidden", protocol.AgentClaudeCode, with(func(p *protocol.SaveAgentPrefsRequest) {
			p.HiddenModels = make([]protocol.ModelRef, 501)
		})},
		{"default provider not mine", protocol.AgentClaudeCode, with(func(p *protocol.SaveAgentPrefsRequest) { p.DefaultProviderID = "p_other" })},
	}
	for _, c := range cases {
		_, err := r.s.PutAgentPrefs(ctx, r.mac.DeviceCredential, c.agent, c.req)
		var e *Error
		if !errors.As(err, &e) || (e.Status != http.StatusBadRequest && e.Status != http.StatusNotFound) {
			t.Fatalf("%s: err = %v", c.name, err)
		}
	}
	if _, err := r.s.PutAgentPrefs(ctx, r.mac.DeviceCredential, protocol.AgentClaudeCode,
		with(func(p *protocol.SaveAgentPrefsRequest) { p.DefaultProviderID = "p_1" })); err != nil {
		t.Fatalf("default on my provider: %v", err)
	}
	_, err := r.s.AgentPrefs(ctx, "bogus")
	wantStatus(t, err, http.StatusUnauthorized)
}

func TestAgentPrefsAreIsolatedPerAccount(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutAgentPrefs(ctx, r.mac.DeviceCredential, protocol.AgentClaudeCode, sonnetPrefs()); err != nil {
		t.Fatal(err)
	}
	list, err := r.s.AgentPrefs(ctx, r.laptop.DeviceCredential)
	if err != nil || len(list.Prefs) != 0 {
		t.Fatalf("mom sees %+v, %v", list, err)
	}
	// Mom's first save is her own row, not an overwrite of mine.
	if _, err := r.s.PutAgentPrefs(ctx, r.laptop.DeviceCredential, protocol.AgentClaudeCode, protocol.SaveAgentPrefsRequest{DefaultModel: "x"}); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.s.AgentPrefs(ctx, r.mac.DeviceCredential); len(list.Prefs) != 1 || list.Prefs[0].DefaultModel != "claude-sonnet-4-6" {
		t.Fatalf("mine after mom's save = %+v", list)
	}
}

func TestAgentPrefsHTTP(t *testing.T) {
	r := newProviderRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	call := func(method, path, body string) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+r.mac.DeviceCredential)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		_, _ = b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}
	if st, _ := call("PUT", "/v1/agent-prefs/claude-code", `{"default_model":"m","api_key":"sk-1"}`); st != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", st)
	}
	st, body := call("PUT", "/v1/agent-prefs/claude-code", `{"default_model":"m","default_effort":"max","hidden_models":[]}`)
	var p protocol.AgentPrefs
	if st != http.StatusOK || json.Unmarshal([]byte(body), &p) != nil || p.Revision != 1 {
		t.Fatalf("save = %d %s", st, body)
	}
	if st, body := call("GET", "/v1/agent-prefs", ``); st != http.StatusOK || !strings.Contains(body, `"default_effort":"max"`) {
		t.Fatalf("list = %d %s", st, body)
	}
}

func TestAgentPrefsFromWeb(t *testing.T) {
	r := newRig(t)
	_, client := r.web(t)
	r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	c := client()
	c.login("admin", adminPass)
	if st, body, _ := c.do("PUT", "/web/api/v1/account/server/agent-prefs/claude-code", sonnetPrefs()); st != 200 {
		t.Fatalf("web save = %d %s", st, body)
	}
	if st, body, _ := c.do("GET", "/web/api/v1/account/server/agent-prefs", nil); st != 200 || !strings.Contains(body, "claude-sonnet-4-6") {
		t.Fatalf("web list = %d %s", st, body)
	}
	anon := client()
	if st, _, _ := anon.do("GET", "/web/api/v1/account/server/agent-prefs", nil); st != 401 {
		t.Fatalf("without a session = %d, want 401", st)
	}
}

// Agent profiles were replaced by agent prefs: their routes tell old desktops to upgrade, and their table is gone.
func TestAgentProfilesGone(t *testing.T) {
	r := newProviderRig(t)
	srv := httptest.NewServer(r.s.Handler())
	defer srv.Close()
	for _, c := range []struct{ method, path string }{
		{"GET", "/v1/agent-profiles"},
		{"POST", "/v1/agent-profiles"},
		{"PUT", "/v1/agent-profiles/ap_1"},
		{"DELETE", "/v1/agent-profiles/ap_1?revision=1"},
	} {
		req, _ := http.NewRequest(c.method, srv.URL+c.path, bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+r.mac.DeviceCredential)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var e protocol.ErrorResponse
		_ = json.NewDecoder(resp.Body).Decode(&e)
		resp.Body.Close()
		if resp.StatusCode != http.StatusGone || !strings.Contains(e.Error, "请升级桌面端") {
			t.Errorf("%s %s = %d %q, want 410 asking to upgrade", c.method, c.path, resp.StatusCode, e.Error)
		}
	}
	var n int
	if err := r.s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='account_agent_profiles'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("account_agent_profiles tables = %d, %v; want dropped", n, err)
	}
}
