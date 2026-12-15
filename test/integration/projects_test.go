package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestNewTaskRunsProjectInitScript(t *testing.T) {
	r := newRiftd(t)
	proj := filepath.Join(r.home(), "site")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: proj}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var p protocol.Project
	if code := r.do("PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: proj, Name: "网站", InitScript: `echo "setup in $RIFT_PROJECT_PATH"; exit 5`}, &p); code != 200 {
		t.Fatalf("update project: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: proj, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "开始", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	if got := r.wait(task.ID, protocol.TaskError); got.LastError != "初始化脚本失败（退出码 5）" {
		t.Fatalf("last_error %q", got.LastError)
	}
	if out := lastOf(r.events(task.ID), protocol.EventInitScriptOutput); !strings.Contains(out.Text, "setup in "+p.Path) {
		t.Fatalf("output %+v", out)
	}

	r.do("PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: proj, Name: "网站", InitScript: "echo ready"}, nil)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/init-script/retry", nil, nil); code != 202 {
		t.Fatalf("retry: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	evs := r.events(task.ID)
	if um := lastOf(evs, protocol.EventUserMessage); um.Text != "开始" || !strings.Contains(lastOf(evs, protocol.EventAssistantText).Text, "收到：开始") {
		t.Fatalf("after retry %+v", evs)
	}

	var list []protocol.Project
	if code := r.do("GET", "/v1/projects", nil, &list); code != 200 || len(list) != 1 || list[0].Name != "网站" || list[0].InitScript != "echo ready" || list[0].LastUsedAt == "" {
		t.Fatalf("projects %d %+v", code, list)
	}
	// The settings live in riftd's config next to the unchanged workdirs list, never in the project folder.
	b, err := os.ReadFile(filepath.Join(r.home(), ".rift", "config.json"))
	if err != nil || !strings.Contains(string(b), `"workdirs"`) || !strings.Contains(string(b), "echo ready") {
		t.Fatalf("config %s %v", b, err)
	}
	if entries, _ := os.ReadDir(proj); len(entries) != 0 {
		t.Fatalf("project folder touched: %v", entries)
	}
}
