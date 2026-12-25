package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/providers"
)

// TestUseWithoutLogin: a riftd nobody logged in to keeps a provider and model settings and runs a task on them. After a
// login the task goes on, and the settings reach the account when the user says so, the key never (decision 0187).
func TestUseWithoutLogin(t *testing.T) {
	r := prepareRiftd(t, buildRiftd(t, "rifttest"), []string{"--name", "desk", "--trust-refresh=200ms"})
	r.start()
	up, seen := startFakeAnthropic(t, "sk-local-secret", "claude-sonnet-fake")
	var view protocol.ProviderView
	if code := r.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "智谱",
		BaseURL: up, Models: []protocol.ModelInfo{{ID: "claude-sonnet-fake"}}, APIKey: "sk-local-secret"}, &view); code != 200 {
		t.Fatalf("create provider while logged out = %d", code)
	}
	id := view.Provider.ID
	prefs := protocol.SaveAgentPrefsRequest{DefaultProviderID: id, DefaultModel: "claude-sonnet-fake"}
	if code := r.do("PUT", "/v1/account/server/agent-prefs/claude-code", prefs, nil); code != 200 {
		t.Fatalf("save prefs while logged out = %d", code)
	}
	if code := r.do("PUT", "/v1/account/server/agent-prefs/claude-code", prefs, nil); code != 409 {
		t.Fatalf("stale prefs = %d", code)
	}
	if code := r.do("POST", "/v1/local-settings/import", nil, nil); code != 409 {
		t.Fatalf("import while logged out = %d", code)
	}

	proj := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[apimessage]]", ClientMsgID: "lm1", ProviderID: id, Model: "claude-sonnet-fake"}, &task); code/100 != 2 {
		t.Fatalf("create task = %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if got := lastText(r.events(task.ID)); !strings.Contains(got, "模型请求：200") {
		t.Fatalf("model request while logged out: %q", got)
	}

	login(t, r, startRelayOnlyServer(t))
	again := func(msg string) {
		t.Helper()
		said := func() int64 { return lastOf(r.events(task.ID), protocol.EventAssistantText).Seq }
		before := said()
		if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[apimessage]]", ClientMsgID: msg}, nil); code/100 != 2 {
			t.Fatalf("message %s = %d", msg, code)
		}
		eventually(t, "an answer to "+msg, func() bool { return said() > before })
		r.wait(task.ID, protocol.TaskIdle)
		if got := lastText(r.events(task.ID)); !strings.Contains(got, "模型请求：200") {
			t.Fatalf("model request at %s: %q", msg, got)
		}
	}
	again("lm2")
	var list protocol.ProvidersView
	if r.do("GET", "/v1/providers", nil, &list); len(list.Providers) != 0 {
		t.Fatalf("the account has providers nobody added: %+v", list)
	}
	var kept protocol.LocalSettings
	if r.do("GET", "/v1/local-settings", nil, &kept); len(kept.Providers) != 1 || kept.Providers[0] != "智谱" || len(kept.Agents) != 1 {
		t.Fatalf("kept = %+v", kept)
	}

	if code := r.do("POST", "/v1/local-settings/import", nil, &kept); code != 200 || len(kept.Providers)+len(kept.Agents) != 0 {
		t.Fatalf("import = %d, left %+v", code, kept)
	}
	if r.do("GET", "/v1/providers", nil, &list); len(list.Providers) != 1 || list.Providers[0].Provider.ID != id || !list.Providers[0].Self.Ready ||
		list.Providers[0].Provider.HomeDeviceID == providers.LocalDeviceID {
		t.Fatalf("account's providers = %+v", list)
	}
	var got protocol.AgentPrefsResponse
	if r.do("GET", "/v1/account/server/agent-prefs", nil, &got); len(got.Prefs) != 1 || got.Prefs[0].DefaultProviderID != id {
		t.Fatalf("account's prefs = %+v", got)
	}
	if keyHeldBy(r, id) != "sk-local-secret" {
		t.Fatal("the key did not come along")
	}
	again("lm3")

	b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "local-settings.json"))
	if err != nil || strings.Contains(string(b), "sk-local-secret") {
		t.Fatalf("local settings file: %v %s", err, b)
	}
	if b, err := os.ReadFile(seen); err != nil || len(b) == 0 {
		t.Fatalf("the provider saw nothing: %v", err)
	}
}
