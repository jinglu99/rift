package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

type envCaptureAdapter struct {
	kind    protocol.AgentKind
	mu      sync.Mutex
	specs   []agent.SessionSpec
	cmdEnvs [][]string
}

func (a *envCaptureAdapter) Kind() protocol.AgentKind                  { return a.kind }
func (a *envCaptureAdapter) Detect(context.Context) protocol.AgentInfo { return protocol.AgentInfo{} }
func (a *envCaptureAdapter) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return []protocol.SlashCommand{{Name: "plain"}}, nil
}
func (a *envCaptureAdapter) CommandsWithEnv(_ context.Context, _ string, baseEnv []string) ([]protocol.SlashCommand, error) {
	a.mu.Lock()
	a.cmdEnvs = append(a.cmdEnvs, slices.Clone(baseEnv))
	a.mu.Unlock()
	return []protocol.SlashCommand{{Name: "with-env"}}, nil
}
func (a *envCaptureAdapter) Start(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
	a.mu.Lock()
	a.specs = append(a.specs, spec)
	a.mu.Unlock()
	return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
}

func hasEnv(env []string, want string) bool {
	return slices.Contains(env, want)
}

func TestAgentStartupEnvChainingNoInheritAndSharedUser(t *testing.T) {
	claudeAd := &envCaptureAdapter{kind: protocol.AgentClaudeCode}
	agyAd := &envCaptureAdapter{kind: protocol.AgentAntigravity}
	e := setup(t, claudeAd, agyAd)
	e.opt.ChatRoot = t.TempDir()
	e.opt.Shared = func(uid string) ([]string, bool) {
		if uid == "u_amy" {
			return []string{e.workdir}, true
		}
		return nil, false
	}
	e.m.Close()
	e.m = e.newManager(t)

	ctx := context.Background()
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{
			protocol.AgentClaudeCode:  "export HTTPS_PROXY=http://127.0.0.1:7890\nexport DEV_ONLY=yes",
			protocol.AgentAntigravity: "export HTTPS_PROXY=http://127.0.0.1:7891",
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{
		Path: e.workdir,
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{
			protocol.AgentClaudeCode:  {Script: "export HTTPS_PROXY=http://10.0.0.2:8080\nexport PROJ_VAR=1"},
			protocol.AgentAntigravity: {NoInherit: true},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Owner task with Claude Code gets chained device -> project env.
	if _, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "env-1",
	}); err != nil {
		t.Fatal(err)
	}
	// Shared user task on the same project also applies owner's startup env.
	if _, err := e.m.CreateAs(ctx, Creator{UserID: "u_amy", Name: "Amy"}, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "env-2",
	}); err != nil {
		t.Fatal(err)
	}
	// agy has no_inherit and empty project script -> BaseEnv is nil (zero-shell fast path).
	if _, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "env-3",
	}); err != nil {
		t.Fatal(err)
	}
	// Chat task has no project -> inherits device default only.
	if _, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Chat: true, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "env-4",
	}); err != nil {
		t.Fatal(err)
	}

	claudeAd.mu.Lock()
	defer claudeAd.mu.Unlock()
	if len(claudeAd.specs) != 3 {
		t.Fatalf("claude specs = %d, want 3", len(claudeAd.specs))
	}
	for i := range 2 {
		env := claudeAd.specs[i].BaseEnv
		if !hasEnv(env, "HTTPS_PROXY=http://10.0.0.2:8080") || !hasEnv(env, "DEV_ONLY=yes") || !hasEnv(env, "PROJ_VAR=1") {
			t.Fatalf("spec[%d] BaseEnv missing chained vars: %v", i, env)
		}
	}
	chatEnv := claudeAd.specs[2].BaseEnv
	if !hasEnv(chatEnv, "HTTPS_PROXY=http://127.0.0.1:7890") || !hasEnv(chatEnv, "DEV_ONLY=yes") || hasEnv(chatEnv, "PROJ_VAR=1") {
		t.Fatalf("chat BaseEnv = %v, want device default only", chatEnv)
	}
	agyAd.mu.Lock()
	defer agyAd.mu.Unlock()
	if len(agyAd.specs) != 1 || agyAd.specs[0].BaseEnv != nil {
		t.Fatalf("agy spec BaseEnv = %v, want nil", agyAd.specs)
	}
}

func TestAgentStartupEnvCreateFailureAbandonsAndSanitizes(t *testing.T) {
	claudeAd := &envCaptureAdapter{kind: protocol.AgentClaudeCode}
	e := setup(t, claudeAd)
	ctx := context.Background()
	secret := "SECRET_TOKEN_SHOULD_NEVER_LEAK"
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{
			protocol.AgentClaudeCode: "echo " + secret + " >&2\nexit 9",
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Failing startup env during CreateAs returns UserError, creates no task, and releases client_msg_id.
	_, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "reuse-id",
	})
	var ue *UserError
	if !errors.As(err, &ue) || ue.Msg != "Agent 启动环境初始化失败（退出码 9）" {
		t.Fatalf("Create error = %T %v", err, err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in error: %s", err.Error())
	}
	if all, _ := e.m.Tasks(ctx); len(all) != 0 {
		t.Fatalf("failed Create left %d tasks in store", len(all))
	}

	// Fix script and reuse the exact same client_msg_id -> succeeds.
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: "export OK_FIXED=1"},
	}); err != nil {
		t.Fatal(err)
	}
	task, err := e.m.Create(ctx, protocol.CreateTaskRequest{
		Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "reuse-id",
	})
	if err != nil {
		t.Fatalf("Create after fix with same client_msg_id failed: %v", err)
	}

	// Break script again and simulate idle process restart on persisted task -> emits sanitized TaskError.
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: "echo " + secret + " >&2\nexit 5"},
	}); err != nil {
		t.Fatal(err)
	}
	e.m.mu.Lock()
	tk := e.m.tasks[task.ID]
	e.m.mu.Unlock()
	tk.mu.Lock()
	oldSess := tk.sess
	tk.sess = nil
	tk.t.Status = protocol.TaskIdle
	tk.mu.Unlock()
	if oldSess != nil {
		_ = oldSess.Close()
	}

	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "next", ClientMsgID: "turn-2"}); err == nil {
		t.Fatal("expected SendMessage to fail when startup env fails on restart")
	} else if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked in SendMessage error: %s", err.Error())
	}
	got, _ := e.m.Task(ctx, task.ID)
	if got.Status != protocol.TaskError || got.LastError != "Agent 启动环境初始化失败（退出码 5）" {
		t.Fatalf("persisted task after failed restart = %+v", got)
	}
}

func TestAgentStartupEnvCommandsAndCacheInvalidation(t *testing.T) {
	claudeAd := &envCaptureAdapter{kind: protocol.AgentClaudeCode}
	e := setup(t, claudeAd)
	ctx := context.Background()
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: "export CMD_PROXY=http://p1"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil {
		t.Fatal(err)
	}
	// Cached hit does not re-probe.
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil {
		t.Fatal(err)
	}
	claudeAd.mu.Lock()
	if len(claudeAd.cmdEnvs) != 1 || !hasEnv(claudeAd.cmdEnvs[0], "CMD_PROXY=http://p1") {
		claudeAd.mu.Unlock()
		t.Fatalf("first CommandsWithEnv = %v", claudeAd.cmdEnvs)
	}
	claudeAd.mu.Unlock()

	// Updating project startup env invalidates cmdCache.
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{
		Path:            e.workdir,
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{protocol.AgentClaudeCode: {Script: "export CMD_PROXY=http://p2"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil {
		t.Fatal(err)
	}
	claudeAd.mu.Lock()
	defer claudeAd.mu.Unlock()
	if len(claudeAd.cmdEnvs) != 2 || !hasEnv(claudeAd.cmdEnvs[1], "CMD_PROXY=http://p2") {
		t.Fatalf("post-update CommandsWithEnv = %v", claudeAd.cmdEnvs)
	}
}

func TestTestAgentEnvEndpointLogic(t *testing.T) {
	e := setup(t, &envCaptureAdapter{kind: protocol.AgentClaudeCode})
	e.opt.EnvInitTimeout = 2 * time.Second
	e.m.Close()
	e.m = e.newManager(t)
	ctx := context.Background()

	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: "export DEV_TEST_VAR=1"},
	}); err != nil {
		t.Fatal(err)
	}
	res, err := e.m.TestAgentEnv(ctx, protocol.TestAgentEnvRequest{
		Agent:       protocol.AgentClaudeCode,
		Scope:       protocol.AgentEnvScopeProject,
		ProjectPath: e.workdir,
		Script:      "export PROJ_TEST_VAR=2",
	})
	if err != nil || !res.OK || !slices.Contains(res.Added, "DEV_TEST_VAR") || !slices.Contains(res.Added, "PROJ_TEST_VAR") {
		t.Fatalf("TestAgentEnv(project inherit) = %+v, err=%v", res, err)
	}
	res2, err := e.m.TestAgentEnv(ctx, protocol.TestAgentEnvRequest{
		Agent:       protocol.AgentClaudeCode,
		Scope:       protocol.AgentEnvScopeProject,
		ProjectPath: e.workdir,
		Script:      "export PROJ_TEST_VAR=2",
		NoInherit:   true,
	})
	if err != nil || !res2.OK || slices.Contains(res2.Added, "DEV_TEST_VAR") || !slices.Contains(res2.Added, "PROJ_TEST_VAR") {
		t.Fatalf("TestAgentEnv(project no_inherit) = %+v, err=%v", res2, err)
	}
}

func TestAgentStartupEnvWorktreeInheritsParentProject(t *testing.T) {
	claudeAd := &envCaptureAdapter{kind: protocol.AgentClaudeCode}
	e := setup(t, claudeAd)
	ctx := context.Background()

	// Create a worktree directory that is not itself registered as a project.
	wtDir := filepath.Join(t.TempDir(), "wt-1")
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SetDeviceAgentEnv(ctx, protocol.DeviceAgentEnv{
		Agents: map[protocol.AgentKind]string{protocol.AgentClaudeCode: "export DEV_WT=1"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{
		Path: e.workdir,
		AgentStartupEnv: map[protocol.AgentKind]protocol.AgentStartupEnv{
			protocol.AgentClaudeCode: {Script: "export PROJ_WT=\"$PWD\""},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate a worktree task whose WorktreeOf points at the parent project while Workdir is wtDir.
	tk := protocol.Task{
		ID:             "t_wt_env",
		Workdir:        wtDir,
		WorktreeOf:     e.workdir,
		Agent:          protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk,
		Status:         protocol.TaskIdle,
	}
	spec, _, err := e.m.spec(ctx, &task{t: tk}, false)
	if err != nil {
		t.Fatalf("spec(worktree): %v", err)
	}
	if !hasEnv(spec.BaseEnv, "DEV_WT=1") {
		t.Fatalf("worktree spec missing DEV_WT=1: %v", spec.BaseEnv)
	}
	realWT, err := filepath.EvalSymlinks(wtDir)
	if err != nil {
		realWT = wtDir
	}
	if !hasEnv(spec.BaseEnv, "PROJ_WT="+realWT) && !hasEnv(spec.BaseEnv, "PROJ_WT="+wtDir) {
		t.Fatalf("worktree spec missing parent project env with wtDir PWD (%q): %v", wtDir, spec.BaseEnv)
	}
}
