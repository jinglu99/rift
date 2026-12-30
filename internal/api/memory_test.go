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
	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestAgentMemoryAPI(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	st, err := store.Open(ctx, filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	mem, err := memory.Open(ctx, filepath.Join(home, "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tasks.New(ctx, tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home,
		ChatRoot: filepath.Join(home, "chats"), AgentTools: &tasks.AgentTools{Command: "/x/riftd", Socket: "/x/riftd.sock"},
		Memory: &memory.Service{Store: mem, Self: func() string { return "d_a" }, Known: func() (map[string]string, error) { return nil, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); mem.Close(); st.Close() })
	task, err := m.Create(ctx, protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "c"})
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
	bearer := "Bearer " + cfg.MCPServers["rift"].Env["RIFT_AGENT_TOKEN"]
	svc := Services{Tasks: m, Workdirs: wd, Heartbeat: time.Second}
	local := Handler(noInfo, svc)
	svc.Remote = true
	remote := Handler(noInfo, svc)
	for _, c := range []struct {
		name   string
		h      http.Handler
		authz  string
		body   string
		status int
		says   string
	}{
		{"saved", local, bearer, `{"action":"save","scope":"user","title":"喜欢简短"}`, 200, "已记住：喜欢简短"},
		{"found", local, bearer, `{"action":"search","query":"简短"}`, 200, "喜欢简短"},
		{"unknown memory", local, bearer, `{"action":"read","id":"m_x"}`, 404, "没有这条记忆"},
		{"a credential", local, bearer, `{"action":"save","scope":"user","title":"x","body":"password = ` + "Tr0ub4dor-and-3" + `"}`, 422, "没有保存"},
		{"no token", local, "", `{"action":"search"}`, 404, "不能使用记忆"},
		{"over the network", remote, bearer, `{"action":"search"}`, 404, ""},
	} {
		req := httptest.NewRequest("POST", "/v1/agent/memories", strings.NewReader(c.body))
		req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{Owner: true, UserID: "u_me"}))
		if c.authz != "" {
			req.Header.Set("Authorization", c.authz)
		}
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.says) || strings.Contains(rec.Body.String(), "Tr0ub4dor") {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
}

func TestMemoriesAreTheOwners(t *testing.T) {
	ctx := context.Background()
	mem, err := memory.Open(ctx, filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mem.Close() })
	s := &memory.Service{Store: mem, Self: func() string { return "n1" }, SelfKey: func() string { return "key-1" }, Known: func() (map[string]string, error) { return nil, nil }}
	svc := Services{Memories: s}
	local := Handler(noInfo, svc)
	svc.Remote = true
	remote := Handler(noInfo, svc)
	owner, guest := &auth.Principal{Owner: true, UserID: "u_me"}, &auth.Principal{UserID: "u_alice"}
	delegated := &auth.Principal{Owner: true, UserID: "u_me", Delegated: true}

	rec := send(remote, owner, "POST", "/v1/memories", `{"scope":"user","title":"喜欢简短","summary":"","body":"正文"}`)
	var m protocol.Memory
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &m) != nil || m.Version == "" {
		t.Fatalf("the owner from another device: %d %s", rec.Code, rec.Body)
	}
	if rec := send(local, owner, "GET", "/v1/memories?scope=user", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "喜欢简短") {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/v1/memories?scope=user", ""},
		{"POST", "/v1/memories", `{"scope":"user","title":"x"}`},
		{"DELETE", "/v1/memories/" + m.ID, ""},
		{"GET", "/v1/memories/" + m.ID + "/versions", ""},
		{"POST", "/v1/memories/" + m.ID + "/restore", `{"version":"1.n1"}`},
		{"POST", "/v1/memories/" + m.ID + "/keep", ""},
		{"POST", "/v1/memories/" + m.ID + "/undo", `{"version":"1.n1"}`},
		{"GET", "/v1/memory-scopes", ""},
		{"GET", "/v1/legacy-memories", ""},
		{"POST", "/v1/legacy-memories", `{"path":"/x","files":[]}`},
		{"POST", "/v1/memory-sync", `{"scope":"user"}`},
		{"POST", "/v1/memory-places", `{"places":{},"begun":true}`},
		{"GET", "/v1/memory-plan", ""},
	} {
		for who, p := range map[string]*auth.Principal{"a guest": guest, "a delegated agent": delegated} {
			if rec := send(remote, p, c.method, c.path, c.body); rec.Code != http.StatusForbidden {
				t.Errorf("%s, %s %s: %d %s", who, c.method, c.path, rec.Code, rec.Body)
			}
		}
	}
	// Where memories go is settled on the device itself, and they are only exchanged between devices.
	if rec := send(remote, owner, "PUT", "/v1/memory-scopes", `{"scope":"user","device_ids":["n1"]}`); rec.Code != 404 && rec.Code != 405 {
		t.Errorf("picking devices from another one: %d %s", rec.Code, rec.Body)
	}
	if rec := send(remote, owner, "POST", "/v1/memory-plan", `{}`); rec.Code != 404 && rec.Code != 405 {
		t.Errorf("letting them be shared from another one: %d %s", rec.Code, rec.Body)
	}
	if rec := send(local, owner, "POST", "/v1/memory-places", `{"begun":true}`); rec.Code != 404 {
		t.Errorf("saying so over the local socket as another device would: %d", rec.Code)
	}
	if rec := send(local, owner, "POST", "/v1/memory-sync", `{"scope":"user"}`); rec.Code != 404 {
		t.Errorf("syncing over the local socket: %d", rec.Code)
	}
	if rec := send(remote, owner, "POST", "/v1/memory-sync", `{"scope":"user"}`); rec.Code != http.StatusForbidden {
		t.Errorf("syncing with what is no computer of the account: %d %s", rec.Code, rec.Body)
	}
	if left, _ := s.List(ctx, "user", false); len(left) != 1 {
		t.Errorf("left: %+v", left)
	}
}
