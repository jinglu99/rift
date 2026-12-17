package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/terminal"
	"rift/internal/workdirs"
)

func setupAgentEnvAPI(t *testing.T) (http.Handler, http.Handler, *tasks.Manager, string) {
	t.Helper()
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(root, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	wd, err := workdirs.Open(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(proj); err != nil {
		t.Fatal(err)
	}
	tm, err := tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tm.Close)
	terms := terminal.New(terminal.Options{})
	t.Cleanup(terms.Close)
	info := func(*http.Request) protocol.Info { return protocol.Info{Workdirs: wd.All()} }
	svc := Services{Tasks: tm, Workdirs: wd, Terminals: terms, Installer: &fakeInstaller{}}
	local := auth.Local(Handler(info, svc))
	svc.Remote = true
	remote := Handler(info, svc)
	return local, remote, tm, proj
}

func doJSON(h http.Handler, method, path string, body any, who *auth.Principal) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if who != nil {
		req = req.WithContext(auth.WithPrincipal(req.Context(), *who))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAgentEnvEndpointsAndAuthorization(t *testing.T) {
	local, remote, _, proj := setupAgentEnvAPI(t)
	owner := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA"}
	delegated := &auth.Principal{UserID: "u_me", Owner: true, Device: "nA", Delegated: true}
	shared := &auth.Principal{UserID: "u_amy", Device: "nAmy", Workdirs: []string{proj}}

	secret := "export HTTPS_PROXY=http://u:mysecretpass@127.0.0.1:7890"
	// Owner puts & gets device agent env (local and remote).
	rec := doJSON(local, http.MethodPut, "/v1/agent-env", protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: secret},
	}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /v1/agent-env = %d %s", rec.Code, rec.Body)
	}
	rec = doJSON(remote, http.MethodGet, "/v1/agent-env", nil, owner)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "7890") {
		t.Fatalf("remote owner GET /v1/agent-env = %d %s", rec.Code, rec.Body)
	}

	// GET /v1/info must never expose startup env scripts.
	rec = doJSON(remote, http.MethodGet, "/v1/info", nil, shared)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "mysecretpass") || strings.Contains(rec.Body.String(), "HTTPS_PROXY") {
		t.Fatalf("/v1/info leaked script: %d %s", rec.Code, rec.Body)
	}

	// Test endpoint works for owner and returns variable names only.
	rec = doJSON(remote, http.MethodPost, "/v1/agent-env/test", protocol.TestAgentEnvRequest{
		Agent:       protocol.AgentClaudeCode,
		Scope:       protocol.AgentEnvScopeProject,
		ProjectPath: proj,
		Script:      "export TEST_ONLY_VAR=val_secret_123",
	}, owner)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/agent-env/test = %d %s", rec.Code, rec.Body)
	}
	var tr protocol.TestAgentEnvResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil || !tr.OK || !slices.Contains(tr.Added, "HTTPS_PROXY") || !slices.Contains(tr.Added, "TEST_ONLY_VAR") {
		t.Fatalf("test resp = %+v", tr)
	}
	if strings.Contains(rec.Body.String(), "mysecretpass") || strings.Contains(rec.Body.String(), "val_secret_123") {
		t.Fatalf("test response leaked secret value: %s", rec.Body.String())
	}

	// Validation errors: invalid agent (400), bad scope (400), unknown project (404).
	if r := doJSON(local, http.MethodPut, "/v1/agent-env", protocol.DeviceAgentEnv{Agents: map[protocol.AgentKind]string{"bad": "export X=1"}}, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("bad agent PUT = %d", r.Code)
	}
	if r := doJSON(local, http.MethodPost, "/v1/agent-env/test", protocol.TestAgentEnvRequest{Agent: protocol.AgentClaudeCode, Scope: "nope"}, nil); r.Code != http.StatusBadRequest {
		t.Fatalf("bad scope test = %d", r.Code)
	}
	if r := doJSON(local, http.MethodPost, "/v1/agent-env/test", protocol.TestAgentEnvRequest{Agent: protocol.AgentClaudeCode, Scope: protocol.AgentEnvScopeProject, ProjectPath: "/not/a/project"}, nil); r.Code != http.StatusNotFound {
		t.Fatalf("unknown project test = %d %s", r.Code, r.Body)
	}

	// Non-owner and Delegated principals get 403 on all agent-env and project routes.
	for _, who := range []*auth.Principal{shared, delegated} {
		for _, tc := range []struct {
			m, p string
			b    any
		}{
			{http.MethodGet, "/v1/agent-env", nil},
			{http.MethodPut, "/v1/agent-env", protocol.DeviceAgentEnv{}},
			{http.MethodPost, "/v1/agent-env/test", protocol.TestAgentEnvRequest{Agent: protocol.AgentClaudeCode, Scope: protocol.AgentEnvScopeDevice}},
			{http.MethodGet, "/v1/projects", nil},
			{http.MethodPut, "/v1/projects", protocol.UpdateProjectRequest{Path: proj, Name: "x"}},
		} {
			if r := doJSON(remote, tc.m, tc.p, tc.b, who); r.Code != http.StatusForbidden {
				t.Fatalf("%+v %s %s = %d, want 403", who, tc.m, tc.p, r.Code)
			}
		}
	}
}

func TestAgentLoginAppliesDeviceEnvAndFailsBeforeUpgrade(t *testing.T) {
	local, _, _, _ := setupAgentEnvAPI(t)
	// Put a fake `claude` binary on PATH that prints relevant env vars and exits.
	binDir := t.TempDir()
	fakeClaude := "#!/bin/sh\n" +
		`echo "PROXY=${HTTPS_PROXY:-NONE} BASE=${ANTHROPIC_BASE_URL:-NONE} NONESS=${CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC:-NONE}"` + "\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(fakeClaude), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	// Success path: device startup env injects HTTPS_PROXY, LoginEnv is preserved, ANTHROPIC_BASE_URL is stripped.
	if r := doJSON(local, http.MethodPut, "/v1/agent-env", protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{
			protocol.AgentClaudeCode: "export HTTPS_PROXY=http://127.0.0.1:7891\nexport ANTHROPIC_BASE_URL=https://must-strip.example",
		},
	}, nil); r.Code != http.StatusOK {
		t.Fatalf("PUT /v1/agent-env = %d", r.Code)
	}
	srv := httptest.NewServer(local)
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	w, _, err := dialTerm(t, srv.URL+"/v1/agents/claude-code/login", nil)
	if err != nil {
		t.Fatalf("dial login ws: %v", err)
	}
	w.until(t, `PROXY=http://127\.0\.0\.1:7891 BASE=NONE NONESS=1`)
	for w.next(t) {
	}

	// Failure path: broken device startup env returns HTTP 400 before WebSocket upgrade.
	if r := doJSON(local, http.MethodPut, "/v1/agent-env", protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: "exit 4"},
	}, nil); r.Code != http.StatusOK {
		t.Fatalf("PUT /v1/agent-env = %d", r.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/agents/claude-code/login", nil)
	req.Header.Set("Upgrade", "websocket")
	rec := httptest.NewRecorder()
	local.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Agent 启动环境初始化失败（退出码 4）") {
		t.Fatalf("login with broken env = %d %s", rec.Code, rec.Body)
	}
}
