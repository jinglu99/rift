package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

type taskEnvVars struct{}

func (taskEnvVars) Values(names []string) (map[string]string, []string, []string, error) {
	if len(names) == 1 && names[0] == "TOKEN" {
		return map[string]string{"TOKEN": "the-value"}, nil, nil, nil
	}
	return map[string]string{}, nil, names, nil
}

func (taskEnvVars) Plain() (map[string]string, error) { return nil, nil }

func (taskEnvVars) Known() []protocol.EnvVarRef { return nil }

func (taskEnvVars) Refs(context.Context) ([]protocol.EnvVarRef, error) {
	return []protocol.EnvVarRef{{Name: "TOKEN", HasValue: true}}, nil
}

var savedByAgent []string

func (taskEnvVars) Save(_ context.Context, name, note, value string) error {
	savedByAgent = append(savedByAgent, name+" "+note+" "+value)
	return nil
}

func TestAgentEnvAPI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	proj := filepath.Join(home, "proj")
	_ = os.Mkdir(proj, 0o700)
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = wd.Add(proj)
	m, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home,
		AgentTools: &tasks.AgentTools{Command: "/x/riftd", Socket: "/x/riftd.sock"}, EnvVars: taskEnvVars{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	token := func(mode protocol.PermissionMode, id string) string {
		task, err := m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: mode, Prompt: "hi", ClientMsgID: id})
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(home, "agent-tools", task.ID+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			MCPServers map[string]struct{ Env map[string]string } `json:"mcpServers"`
		}
		_ = json.Unmarshal(data, &cfg)
		return cfg.MCPServers["rift"].Env["RIFT_AGENT_TOKEN"]
	}
	all, ask := token(protocol.PermissionAll, "c-1"), token(protocol.PermissionAsk, "c-2")
	svc := Services{Tasks: m, Workdirs: wd, Heartbeat: time.Second}
	local := Handler(noInfo, svc)
	svc.Remote = true
	remote := Handler(noInfo, svc)
	call := func(h http.Handler, method, authz, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/v1/agent/env", strings.NewReader(body))
		req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{Owner: true, UserID: "u_me"}))
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	const save = `{"name":"NEW","note":"n","value":"v-1"}`
	if rec := call(local, "PUT", "Bearer "+all, save); rec.Code != 200 || len(savedByAgent) != 1 || savedByAgent[0] != "NEW n v-1" || strings.Contains(rec.Body.String(), "v-1") {
		t.Errorf("saving = %d %s, saved %q", rec.Code, rec.Body, savedByAgent)
	}
	for name, tc := range map[string]struct {
		h      http.Handler
		authz  string
		status int
	}{"not approved": {local, "Bearer " + ask, 403}, "no token": {local, "", 404}, "over the network": {remote, "Bearer " + all, 404}} {
		if rec := call(tc.h, "PUT", tc.authz, save); rec.Code != tc.status || len(savedByAgent) != 1 {
			t.Errorf("saving, %s = %d %s", name, rec.Code, rec.Body)
		}
	}
	const want = `{"names":["TOKEN"]}`
	if rec := call(local, "POST", "Bearer "+all, want); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"TOKEN":"the-value"`) {
		t.Fatalf("a task that may = %d %s", rec.Code, rec.Body)
	}
	if rec := call(local, "GET", "Bearer "+ask, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"TOKEN"`) || strings.Contains(rec.Body.String(), "the-value") {
		t.Errorf("the list = %d %s", rec.Code, rec.Body)
	}
	for name, tc := range map[string]struct {
		h                   http.Handler
		method, authz, body string
		status              int
	}{
		"not approved":     {local, "POST", "Bearer " + ask, want, 403},
		"one is missing":   {local, "POST", "Bearer " + all, `{"names":["TOKEN","NOPE"]}`, 404},
		"no token":         {local, "POST", "", want, 404},
		"not a bearer":     {local, "POST", all, want, 404},
		"a made-up token":  {local, "POST", "Bearer nope", want, 404},
		"a broken body":    {local, "POST", "Bearer " + all, `{"names"`, 400},
		"listing, no key":  {local, "GET", "", "", 404},
		"over the network": {remote, "POST", "Bearer " + all, want, 404},
		"listing remotely": {remote, "GET", "Bearer " + all, "", 404},
	} {
		if rec := call(tc.h, tc.method, tc.authz, tc.body); rec.Code != tc.status || strings.Contains(rec.Body.String(), "the-value") {
			t.Errorf("%s = %d %s, want %d", name, rec.Code, rec.Body, tc.status)
		}
	}
}
