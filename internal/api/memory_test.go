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
