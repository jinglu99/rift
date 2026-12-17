package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestAgentStartupEnvIntegration(t *testing.T) {
	b := buildRiftd(t, "")
	if out, err := exec.Command("go", "build", "-o", filepath.Join(b.fakes, "agy"), "rift/test/fake-agents/fakeagy").CombinedOutput(); err != nil {
		t.Fatalf("build fakeagy: %v\n%s", err, out)
	}
	r := prepareRiftd(t, b, nil)
	r.start()
	projA := filepath.Join(r.home(), "proj-a")
	projB := filepath.Join(r.home(), "proj-b")
	for _, d := range []string{projA, projB} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if c := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: d}, nil); c != 200 {
			t.Fatalf("add workdir %s: %d", d, c)
		}
	}

	// Configure device defaults for Claude Code and agy.
	var devEnv protocol.DeviceAgentEnv
	if c := r.do("PUT", "/v1/agent-env", protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{
			protocol.AgentClaudeCode:  "echo noise-dev\nexport HTTPS_PROXY=http://127.0.0.1:7890\nexport DEV_TAG=from-device\nexport ANTHROPIC_BASE_URL=https://stripped.example",
			protocol.AgentAntigravity: "export HTTPS_PROXY=http://127.0.0.1:7891\nexport AGY_TAG=dev-agy",
		},
	}, &devEnv); c != 200 || devEnv.Agents[protocol.AgentClaudeCode] == "" {
		t.Fatalf("PUT /v1/agent-env = %d %+v", c, devEnv)
	}

	// Project A overrides Claude Code proxy + unsets DEV_TAG, and disables inheritance for agy.
	if c := r.do("PUT", "/v1/projects", protocol.UpdateProjectRequest{
		Path: projA,
		Name: "A",
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{
			protocol.AgentClaudeCode:  {Script: "echo noise-proj\nexport HTTPS_PROXY=http://10.0.0.2:8080\nexport PROJ_TAG=proj-a\nunset DEV_TAG"},
			protocol.AgentAntigravity: {NoInherit: true},
		},
	}, nil); c != 200 {
		t.Fatalf("PUT /v1/projects A = %d", c)
	}

	// Test endpoint reports variable names only and warns on ANTHROPIC_BASE_URL.
	var tr protocol.TestAgentEnvResponse
	if c := r.do("POST", "/v1/agent-env/test", protocol.TestAgentEnvRequest{
		Agent:       protocol.AgentClaudeCode,
		Scope:       protocol.AgentEnvScopeProject,
		ProjectPath: projA,
		Script:      "export HTTPS_PROXY=http://10.0.0.2:8080\nexport PROJ_TAG=secret_val_42",
	}, &tr); c != 200 || !tr.OK || !slices.Contains(tr.Added, "HTTPS_PROXY") || !slices.Contains(tr.Added, "PROJ_TAG") {
		t.Fatalf("POST /v1/agent-env/test = %d %+v", c, tr)
	}
	if len(tr.Warnings) == 0 {
		t.Fatalf("expected ANTHROPIC_BASE_URL warning, got %+v", tr)
	}

	// 1) Project A + Claude Code: chained override + unset + OAuth strips ANTHROPIC_BASE_URL.
	var tA protocol.Task
	if c := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{
		Workdir: projA, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[env:HTTPS_PROXY,DEV_TAG,PROJ_TAG,ANTHROPIC_BASE_URL]]", ClientMsgID: "env-a-cc",
	}, &tA); c != 200 {
		t.Fatalf("create A claude: %d", c)
	}
	r.wait(tA.ID, protocol.TaskIdle)
	gotA := lastOf(r.events(tA.ID), protocol.EventAssistantText).Text
	if gotA != "变量：HTTPS_PROXY=http://10.0.0.2:8080 DEV_TAG=- PROJ_TAG=proj-a ANTHROPIC_BASE_URL=-" {
		t.Fatalf("proj A claude saw %q", gotA)
	}

	// 2) Project B + Claude Code: inherits device default directly.
	var tB protocol.Task
	if c := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{
		Workdir: projB, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[env:HTTPS_PROXY,DEV_TAG,PROJ_TAG]]", ClientMsgID: "env-b-cc",
	}, &tB); c != 200 {
		t.Fatalf("create B claude: %d", c)
	}
	r.wait(tB.ID, protocol.TaskIdle)
	gotB := lastOf(r.events(tB.ID), protocol.EventAssistantText).Text
	if gotB != "变量：HTTPS_PROXY=http://127.0.0.1:7890 DEV_TAG=from-device PROJ_TAG=-" {
		t.Fatalf("proj B claude saw %q", gotB)
	}

	// 3) Project A + agy (no_inherit) vs Project B + agy (inherits device agy default).
	var tAgyA, tAgyB protocol.Task
	if c := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{
		Workdir: projA, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[env:HTTPS_PROXY,AGY_TAG]]", ClientMsgID: "env-a-agy",
	}, &tAgyA); c != 200 {
		t.Fatalf("create A agy: %d", c)
	}
	r.wait(tAgyA.ID, protocol.TaskIdle)
	if got := lastOf(r.events(tAgyA.ID), protocol.EventAssistantText).Text; got != "变量：HTTPS_PROXY=- AGY_TAG=-" {
		t.Fatalf("proj A agy (no_inherit) saw %q", got)
	}
	if c := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{
		Workdir: projB, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[env:HTTPS_PROXY,AGY_TAG]]", ClientMsgID: "env-b-agy",
	}, &tAgyB); c != 200 {
		t.Fatalf("create B agy: %d", c)
	}
	r.wait(tAgyB.ID, protocol.TaskIdle)
	if got := lastOf(r.events(tAgyB.ID), protocol.EventAssistantText).Text; got != "变量：HTTPS_PROXY=http://127.0.0.1:7891 AGY_TAG=dev-agy" {
		t.Fatalf("proj B agy saw %q", got)
	}

	// 4) Broken script fails task creation with HTTP 400 and sanitized message (no secret leak).
	if c := r.do("PUT", "/v1/projects", protocol.UpdateProjectRequest{
		Path: projB,
		Name: "B",
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{
			protocol.AgentClaudeCode: {Script: "echo TOP_SECRET_999 >&2\nexit 6"},
		},
	}, nil); c != 200 {
		t.Fatalf("PUT broken project B: %d", c)
	}
	var errResp protocol.ErrorResponse
	if c := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{
		Workdir: projB, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "env-fail",
	}, &errResp); c != 400 || errResp.Error != "Agent 启动环境初始化失败（退出码 6）" || strings.Contains(errResp.Error, "TOP_SECRET_999") {
		t.Fatalf("broken script create = %d %+v", c, errResp)
	}
}
