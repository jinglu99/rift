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

func opus() protocol.SaveAgentProfileRequest {
	return protocol.SaveAgentProfileRequest{Name: "日常", Agent: protocol.AgentClaudeCode, Model: "claude-opus", Effort: protocol.EffortHigh}
}

func TestAgentProfilesCreateUpdateDelete(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	got, err := r.s.CreateAgentProfile(ctx, r.mac.DeviceCredential, opus())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.ID, "ap_") || got.Revision != 1 || got.Effort != protocol.EffortHigh || got.UpdatedAt == "" {
		t.Fatalf("created = %+v", got)
	}
	second := protocol.SaveAgentProfileRequest{Agent: protocol.AgentAntigravity}
	if _, err := r.s.CreateAgentProfile(ctx, r.box.DeviceCredential, second); err != nil {
		t.Fatal(err)
	}
	// Every device of the account sees the same list, in the order the profiles were added.
	list, err := r.s.AgentProfiles(ctx, r.box.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Profiles) != 2 || list.Profiles[0].ID != got.ID || list.Profiles[1].Agent != protocol.AgentAntigravity {
		t.Fatalf("list = %+v", list)
	}

	upd := opus()
	upd.Effort, upd.Revision = protocol.EffortLow, 1
	got2, err := r.s.UpdateAgentProfile(ctx, r.box.DeviceCredential, got.ID, upd)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Revision != 2 || got2.Effort != protocol.EffortLow {
		t.Fatalf("updated = %+v", got2)
	}
	// A device still holding revision 1 must not overwrite the newer edit.
	_, err = r.s.UpdateAgentProfile(ctx, r.mac.DeviceCredential, got.ID, upd)
	wantStatus(t, err, http.StatusConflict)
	wantStatus(t, r.s.DeleteAgentProfile(ctx, r.mac.DeviceCredential, got.ID, 1), http.StatusConflict)

	if err := r.s.DeleteAgentProfile(ctx, r.mac.DeviceCredential, got.ID, 2); err != nil {
		t.Fatal(err)
	}
	list, _ = r.s.AgentProfiles(ctx, r.mac.DeviceCredential)
	if len(list.Profiles) != 1 {
		t.Fatalf("after delete = %+v", list)
	}
	upd.Revision = 3
	_, err = r.s.UpdateAgentProfile(ctx, r.mac.DeviceCredential, got.ID, upd)
	wantStatus(t, err, http.StatusNotFound)
	wantStatus(t, r.s.DeleteAgentProfile(ctx, r.mac.DeviceCredential, "ap_none", 1), http.StatusNotFound)
}

func TestAgentProfilesRefused(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	if _, err := r.s.PutProvider(ctx, r.mac.DeviceCredential, "p_1", r.cfg()); err != nil {
		t.Fatal(err)
	}
	with := func(f func(*protocol.SaveAgentProfileRequest)) protocol.SaveAgentProfileRequest {
		req := opus()
		f(&req)
		return req
	}
	for name, req := range map[string]protocol.SaveAgentProfileRequest{
		"unknown agent":   with(func(p *protocol.SaveAgentProfileRequest) { p.Agent = "codex" }),
		"no agent":        with(func(p *protocol.SaveAgentProfileRequest) { p.Agent = "" }),
		"unknown effort":  with(func(p *protocol.SaveAgentProfileRequest) { p.Effort = "ultra" }),
		"agy with effort": with(func(p *protocol.SaveAgentProfileRequest) { p.Agent = protocol.AgentAntigravity }),
		"agy with provider": with(func(p *protocol.SaveAgentProfileRequest) {
			p.Agent, p.Effort, p.ProviderID = protocol.AgentAntigravity, "", "p_1"
		}),
		"long name":            with(func(p *protocol.SaveAgentProfileRequest) { p.Name = strings.Repeat("名", 41) }),
		"long model":           with(func(p *protocol.SaveAgentProfileRequest) { p.Model = strings.Repeat("m", 201) }),
		"provider not in mine": with(func(p *protocol.SaveAgentProfileRequest) { p.ProviderID = "p_other" }),
	} {
		_, err := r.s.CreateAgentProfile(ctx, r.mac.DeviceCredential, req)
		if err == nil {
			t.Fatalf("%s: created", name)
		}
		var e *Error
		if !errors.As(err, &e) || (e.Status != http.StatusBadRequest && e.Status != http.StatusNotFound) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	ok := with(func(p *protocol.SaveAgentProfileRequest) { p.ProviderID = "p_1" })
	if _, err := r.s.CreateAgentProfile(ctx, r.mac.DeviceCredential, ok); err != nil {
		t.Fatalf("profile on my provider: %v", err)
	}
	// Mom has no such provider: another account's provider id must not be usable.
	_, err := r.s.CreateAgentProfile(ctx, r.laptop.DeviceCredential, ok)
	wantStatus(t, err, http.StatusNotFound)
	_, err = r.s.AgentProfiles(ctx, "bogus")
	wantStatus(t, err, http.StatusUnauthorized)
}

func TestAgentProfilesAreIsolatedPerAccount(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	got, err := r.s.CreateAgentProfile(ctx, r.mac.DeviceCredential, opus())
	if err != nil {
		t.Fatal(err)
	}
	list, err := r.s.AgentProfiles(ctx, r.laptop.DeviceCredential)
	if err != nil || len(list.Profiles) != 0 {
		t.Fatalf("mom sees %+v, %v", list, err)
	}
	upd := opus()
	upd.Revision = 1
	_, err = r.s.UpdateAgentProfile(ctx, r.laptop.DeviceCredential, got.ID, upd)
	wantStatus(t, err, http.StatusNotFound)
	wantStatus(t, r.s.DeleteAgentProfile(ctx, r.laptop.DeviceCredential, got.ID, 1), http.StatusNotFound)
	if list, _ := r.s.AgentProfiles(ctx, r.mac.DeviceCredential); len(list.Profiles) != 1 || list.Profiles[0].Revision != 1 {
		t.Fatalf("mine after mom's attempts = %+v", list)
	}
}

func TestAgentProfilesHTTP(t *testing.T) {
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
	if st, _ := call("POST", "/v1/agent-profiles", `{"agent":"claude-code","api_key":"sk-1"}`); st != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", st)
	}
	st, body := call("POST", "/v1/agent-profiles", `{"agent":"claude-code","model":"m","effort":"max"}`)
	var p protocol.AgentProfile
	if st != http.StatusOK || json.Unmarshal([]byte(body), &p) != nil || p.ID == "" {
		t.Fatalf("create = %d %s", st, body)
	}
	if st, body := call("PUT", "/v1/agent-profiles/"+p.ID, `{"agent":"claude-code","effort":"low","revision":1}`); st != http.StatusOK || !strings.Contains(body, `"revision":2`) {
		t.Fatalf("update = %d %s", st, body)
	}
	if st, _ := call("DELETE", "/v1/agent-profiles/"+p.ID, ``); st != http.StatusBadRequest {
		t.Fatalf("delete without revision = %d", st)
	}
	if st, _ := call("DELETE", "/v1/agent-profiles/"+p.ID+"?revision=2", ``); st != http.StatusOK {
		t.Fatalf("delete = %d", st)
	}
	if st, body := call("GET", "/v1/agent-profiles", ``); st != http.StatusOK || !strings.Contains(body, `"profiles":[]`) {
		t.Fatalf("list = %d %s", st, body)
	}
}

// The browser reaches the same routes through the account forward with its web session (decision 0077).
func TestAgentProfilesFromWeb(t *testing.T) {
	r := newRig(t)
	_, client := r.web(t)
	r.device(t, "admin", adminPass, protocol.KindComputer, "nMac")
	c := client()
	c.login("admin", adminPass)
	st, body, _ := c.do("POST", "/web/api/v1/account/server/agent-profiles", opus())
	var p protocol.AgentProfile
	if st != 200 || json.Unmarshal([]byte(body), &p) != nil || p.ID == "" {
		t.Fatalf("web create = %d %s", st, body)
	}
	upd := opus()
	upd.Revision = 1
	if st, body, _ := c.do("PUT", "/web/api/v1/account/server/agent-profiles/"+p.ID, upd); st != 200 {
		t.Fatalf("web update = %d %s", st, body)
	}
	if st, body, _ := c.do("GET", "/web/api/v1/account/server/agent-profiles", nil); st != 200 || !strings.Contains(body, p.ID) {
		t.Fatalf("web list = %d %s", st, body)
	}
	if st, body, _ := c.do("DELETE", "/web/api/v1/account/server/agent-profiles/"+p.ID+"?revision=2", nil); st != 200 {
		t.Fatalf("web delete = %d %s", st, body)
	}
	anon := client()
	if st, _, _ := anon.do("GET", "/web/api/v1/account/server/agent-profiles", nil); st != 401 {
		t.Fatalf("without a session = %d, want 401", st)
	}
}

func TestAgentProfilesKeepTheOrderAddedWithinOneSecond(t *testing.T) {
	r := newProviderRig(t)
	ctx := context.Background()
	names := []string{"一", "二", "三", "四", "五", "六"}
	for _, n := range names {
		req := opus()
		req.Name = n
		if _, err := r.s.CreateAgentProfile(ctx, r.mac.DeviceCredential, req); err != nil {
			t.Fatal(err)
		}
	}
	list, err := r.s.AgentProfiles(ctx, r.mac.DeviceCredential)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range list.Profiles {
		got = append(got, p.Name)
	}
	if strings.Join(got, "") != strings.Join(names, "") {
		t.Fatalf("order = %v", got)
	}
}
