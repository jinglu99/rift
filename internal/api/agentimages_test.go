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
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/auth"
	"rift/internal/protocol"
	"rift/internal/store"
	"rift/internal/tasks"
	"rift/internal/workdirs"
)

func TestPublishImageAPI(t *testing.T) {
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
	m, err := tasks.New(context.Background(), tasks.Options{
		Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}, DataDir: home,
		AgentTools: &tasks.AgentTools{Command: "/x/riftd", Socket: "/x/riftd.sock"},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); st.Close() })
	task, err := m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto, Prompt: "hi", ClientMsgID: "c-1"})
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
	token := cfg.MCPServers["rift"].Env["RIFT_AGENT_TOKEN"]
	_ = os.WriteFile(filepath.Join(proj, "shot.png"), []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), 0o600)
	_ = os.WriteFile(filepath.Join(proj, "notes.txt"), []byte("hello"), 0o600)
	_ = os.WriteFile(filepath.Join(proj, "big.png"), append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, tasks.MaxImageBytes)...), 0o600)

	info := func(*http.Request) protocol.Info { return protocol.Info{} }
	local := Handler(info, Services{Tasks: m, Workdirs: wd, Heartbeat: time.Second})
	remote := Handler(info, Services{Tasks: m, Workdirs: wd, Remote: true, Heartbeat: time.Second})
	view := func(h http.Handler, auth, image string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/v1/agent/images?image="+url.QueryEscape(image), nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// Its agent looks at what is in the conversation, and at nothing by its path.
	got, err := m.PublishImage(context.Background(), token, "shot.png")
	if err != nil {
		t.Fatal(err)
	}
	if rec := view(local, "Bearer "+token, got.URL); rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(rec.Body.String(), "\x89PNG") {
		t.Errorf("view = %d %s", rec.Code, rec.Body)
	}
	for what, rec := range map[string]*httptest.ResponseRecorder{
		"no token": view(local, "", got.URL), "another token": view(local, "Bearer x", got.URL), "from another device": view(remote, "Bearer "+token, got.URL),
		"a path": view(local, "Bearer "+token, filepath.Join(proj, "shot.png")), "nothing": view(local, "Bearer "+token, ""),
	} {
		if rec.Code/100 != 4 || strings.Contains(rec.Body.String(), "PNG\r") {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	post := func(h http.Handler, auth, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/v1/agent/images", strings.NewReader(`{"path":"`+path+`"}`))
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := post(local, "Bearer "+token, "shot.png")
	var out protocol.PublishImageResponse
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.URL != protocol.AttachmentURLPrefix+out.Attachment.ID {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body.String())
	}
	get := httptest.NewRecorder()
	local.ServeHTTP(get, httptest.NewRequest("GET", "/v1/tasks/"+task.ID+"/attachments/"+out.Attachment.ID, nil))
	if get.Code != 200 || get.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("download = %d %v", get.Code, get.Header())
	}

	for _, tc := range []struct {
		name, auth, path string
		want             int
	}{
		{"no token", "", "shot.png", 404},
		{"not bearer", token, "shot.png", 404},
		{"wrong token", "Bearer nope", "shot.png", 404},
		{"not image", "Bearer " + token, "notes.txt", 400},
		{"outside", "Bearer " + token, "/etc/hosts", 400},
		{"too large", "Bearer " + token, "big.png", 413},
	} {
		if rec := post(local, tc.auth, tc.path); rec.Code != tc.want || strings.Contains(rec.Body.String(), token) {
			t.Errorf("%s = %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}

	// Not even the owner reaches the route over the tailnet.
	req := httptest.NewRequest("POST", "/v1/agent/images", strings.NewReader(`{"path":"shot.png"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	rrec := httptest.NewRecorder()
	remote.ServeHTTP(rrec, req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: "u_owner", Owner: true})))
	if rrec.Code != http.StatusNotFound {
		t.Fatalf("remote = %d %s", rrec.Code, rrec.Body.String())
	}
}
