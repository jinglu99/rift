package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestWhoReadsAndWritesTheRulesOfAProjectGroup(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "team")
	for _, n := range []string{"api", "web"} {
		if err := os.MkdirAll(filepath.Join(dir, n, ".git"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	at := filepath.Join(dir, "AGENTS.md")
	if err := os.WriteFile(at, []byte("旧"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(dir); err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	local := Handler(info, Services{Tasks: m, Workdirs: wd})
	remote := Handler(info, Services{Tasks: m, Workdirs: wd, Remote: true})
	call := func(h http.Handler, p *auth.Principal, method, path string, body any) *httptest.ResponseRecorder {
		j, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, strings.NewReader(string(j)))
		if p != nil {
			r = r.WithContext(auth.WithPrincipal(r.Context(), *p))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const path = "/v1/project-rules"
	read := path + "?path=" + url.QueryEscape(dir)

	for name, c := range map[string]struct {
		h http.Handler
		p *auth.Principal
	}{
		"nobody known, from elsewhere": {remote, nil},
		"nobody known, here":           {local, nil},
		"a shared user":                {remote, &auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{dir}}},
		"a device acting for someone":  {remote, &auth.Principal{UserID: "u_me", Owner: true, Device: "nA", Delegated: true}},
		"a command of an agent":        {local, &auth.Principal{Local: true, Owner: true, AgentTask: "t_1"}},
	} {
		if rec := call(c.h, c.p, "GET", read, nil); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "旧") {
			t.Errorf("%s reads = %d %s", name, rec.Code, rec.Body)
		}
		if rec := call(c.h, c.p, "PUT", path, protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "x", Clear: true}); rec.Code != http.StatusForbidden {
			t.Errorf("%s writes = %d %s", name, rec.Code, rec.Body)
		}
	}
	// Neither for another device of the user's, which would take it for the user.
	agentCmd := &auth.Principal{Local: true, Owner: true, AgentTask: "t_1"}
	if rec := call(local, agentCmd, "GET", "/v1/devices/nB"+read, nil); rec.Code != http.StatusForbidden {
		t.Errorf("an agent reads those of another device = %d", rec.Code)
	}
	if b, err := os.ReadFile(at); err != nil || string(b) != "旧" {
		t.Fatalf("a refused caller changed it: %q %v", b, err)
	}

	was := "旧"
	for name, c := range map[string]struct {
		h http.Handler
		p auth.Principal
	}{
		"the user here":              {local, auth.Principal{Local: true, Owner: true}},
		"their other device":         {remote, auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}},
		"the web, signed in as them": {remote, auth.Principal{UserID: "u_me", Owner: true, Device: protocol.WebGatewayDeviceID}},
	} {
		var got protocol.ProjectRules
		rec := call(c.h, &c.p, "GET", read, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 || got.Agents.Text != was || got.Claude.State != protocol.RuleFileMissing {
			t.Fatalf("%s reads = %d %s", name, rec.Code, rec.Body)
		}
		if rec = call(c.h, &c.p, "PUT", path, protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: name, Version: got.Agents.Version}); rec.Code != 200 {
			t.Fatalf("%s writes = %d %s", name, rec.Code, rec.Body)
		}
		was = name
	}

	// What a client acts on, and what it only shows.
	me := &auth.Principal{Local: true, Owner: true}
	for _, c := range []struct {
		req  protocol.SaveRulesRequest
		want int
		code protocol.ErrorCode
	}{
		{protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "x", Version: "old"}, 409, protocol.ErrorRulesChanged},
		{protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Text: "x"}, 409, protocol.ErrorRulesChanged},
		{protocol.SaveRulesRequest{Path: dir, File: "../x", Text: "x"}, 400, ""},
		{protocol.SaveRulesRequest{Path: home, File: protocol.RulesAgents, Text: "x"}, 404, ""},
		{protocol.SaveRulesRequest{Path: dir, File: protocol.RulesClaude, Text: strings.Repeat("\x01", 256<<10+1)}, 400, ""},
		{protocol.SaveRulesRequest{Path: dir, File: protocol.RulesClaude, Text: strings.Repeat("x", 3<<20)}, 413, ""},
	} {
		rec := call(local, me, "PUT", path, c.req)
		var got protocol.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != c.want || got.Code != c.code || got.Error == "" {
			t.Errorf("%s %s = %d %s", c.req.Path, c.req.File, rec.Code, rec.Body)
		}
	}
	var got protocol.ProjectRules
	_ = json.Unmarshal(call(local, me, "GET", read, nil).Body.Bytes(), &got)
	rec := call(local, me, "PUT", path, protocol.SaveRulesRequest{Path: dir, File: protocol.RulesAgents, Version: got.Agents.Version})
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), string(protocol.ErrorRulesEmpty)) {
		t.Errorf("emptying = %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(at); string(b) != was {
		t.Errorf("after all that it holds %q", b)
	}
}
