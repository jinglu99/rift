package tasks

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// specAdapter records every spec it is started with.
type specAdapter struct {
	kind protocol.AgentKind
	mu   sync.Mutex
	got  []agent.SessionSpec
}

func (a *specAdapter) Kind() protocol.AgentKind                  { return a.kind }
func (a *specAdapter) Detect(context.Context) protocol.AgentInfo { return protocol.AgentInfo{} }
func (a *specAdapter) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
func (a *specAdapter) Start(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
	a.mu.Lock()
	a.got = append(a.got, spec)
	a.mu.Unlock()
	return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
}

func (a *specAdapter) specs() []agent.SessionSpec {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.got)
}

type providerRig struct {
	*env
	local, remote *specAdapter
	agentDevices  []string
	routes        map[string]ProviderRoute
}

func newProviderRig(t *testing.T) *providerRig {
	t.Helper()
	r := &providerRig{local: &specAdapter{kind: protocol.AgentClaudeCode}, remote: &specAdapter{kind: protocol.AgentClaudeCode},
		routes: map[string]ProviderRoute{
			"p_direct": {Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-1"}},
			"p_via":    {ViaDeviceID: "dev_b"},
		}}
	r.env = setup(t, r.local, &specAdapter{kind: protocol.AgentAntigravity})
	r.opt.Provider = func(_ context.Context, id string) (ProviderRoute, error) {
		route, ok := r.routes[id]
		if !ok {
			return ProviderRoute{}, errors.New("找不到这个模型供应商")
		}
		return route, nil
	}
	r.opt.RemoteAgent = func(_ context.Context, deviceID string, kind protocol.AgentKind, _ string) (agent.Adapter, error) {
		r.agentDevices = append(r.agentDevices, deviceID)
		return r.remote, nil
	}
	r.opt.SelfDeviceID = func() string { return "dev_a" }
	r.m.Close()
	r.m = r.newManager(t)
	return r
}

func (r *providerRig) createAs(by Creator, req protocol.CreateTaskRequest) (protocol.Task, error) {
	msgN++
	req.Workdir, req.Prompt, req.PermissionMode, req.ClientMsgID = r.workdir, "hi", protocol.PermissionAsk, "pc"+strings.Repeat("x", msgN)
	if req.Agent == "" {
		req.Agent = protocol.AgentClaudeCode
	}
	return r.m.CreateAs(context.Background(), by, req)
}

func TestProviderDirectStartsLocallyWithItsEnv(t *testing.T) {
	r := newProviderRig(t)
	task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_direct", Model: "claude-sonnet"})
	if err != nil {
		t.Fatal(err)
	}
	if task.ProviderID != "p_direct" || task.AgentDeviceID != "" {
		t.Fatalf("task = %+v", task)
	}
	specs := r.local.specs()
	if len(specs) != 1 || !specs[0].CustomProvider || !slices.Contains(specs[0].Env, "ANTHROPIC_API_KEY=sk-1") || specs[0].ProviderID != "" {
		t.Fatalf("local specs = %+v", specs)
	}
	stored, _ := r.m.Task(context.Background(), task.ID)
	if stored.ProviderID != "p_direct" {
		t.Fatalf("stored task lost its provider: %+v", stored)
	}

	// The key may change between turns; a restart reads the route again.
	r.routes["p_direct"] = ProviderRoute{Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-2"}}
	tt, _ := r.m.get(task.ID)
	tt.mu.Lock()
	_ = tt.sess.Close()
	tt.sess = nil
	_, err = r.m.start(context.Background(), tt, true)
	tt.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if specs := r.local.specs(); !slices.Contains(specs[len(specs)-1].Env, "ANTHROPIC_API_KEY=sk-2") {
		t.Fatalf("restart spec = %+v", specs[len(specs)-1])
	}

	// A route switched to via cannot silently keep running here without a key.
	r.routes["p_direct"] = ProviderRoute{ViaDeviceID: "dev_b"}
	tt.mu.Lock()
	_, err = r.m.start(context.Background(), tt, true)
	tt.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "新建一个任务") {
		t.Fatalf("restart after switching to via = %v", err)
	}
}

func TestProviderViaHostsTheAgentOnTheSourceDevice(t *testing.T) {
	r := newProviderRig(t)
	task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via"})
	if err != nil {
		t.Fatal(err)
	}
	if task.AgentDeviceID != "dev_b" || task.ProviderID != "p_via" {
		t.Fatalf("task = %+v", task)
	}
	if !slices.Contains(r.agentDevices, "dev_b") {
		t.Fatalf("remote adapter asked for %v", r.agentDevices)
	}
	specs := r.remote.specs()
	// The source device resolves the provider with its own key; nothing secret leaves this device.
	if len(specs) != 1 || specs[0].ProviderID != "p_via" || specs[0].CustomProvider || len(specs[0].Env) != 0 {
		t.Fatalf("remote specs = %+v", specs)
	}
	if len(r.local.specs()) != 0 {
		t.Fatal("a via task started the local agent")
	}
}

func TestProviderRefusals(t *testing.T) {
	r := newProviderRig(t)
	cases := []struct {
		name string
		by   Creator
		req  protocol.CreateTaskRequest
		want string
	}{
		{"shared user", Creator{UserID: "u_amy", Name: "Amy"}, protocol.CreateTaskRequest{ProviderID: "p_direct"}, "设备主人"},
		{"agy", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_direct", Agent: protocol.AgentAntigravity}, "Claude Code"},
		{"unknown provider", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_none"}, "找不到"},
		{"conflicting agent device", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via", AgentDeviceID: "dev_c"}, "连接方式"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.by.UserID != "" {
				r.opt.Shared = func(string) ([]string, bool) { return []string{r.workdir}, true }
				r.m.Close()
				r.m = r.newManager(t)
			}
			_, err := r.createAs(tc.by, tc.req)
			var ue *UserError
			if !errors.As(err, &ue) || !strings.Contains(ue.Error(), tc.want) {
				t.Fatalf("err = %v, want a user error about %q", err, tc.want)
			}
		})
	}
	if len(r.local.specs())+len(r.remote.specs()) != 0 {
		t.Fatal("a refused task started an agent")
	}
	// The same device chosen explicitly is fine.
	if _, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via", AgentDeviceID: "dev_b"}); err != nil {
		t.Fatal(err)
	}
}

func TestProviderNeedsALogin(t *testing.T) {
	e := setup(t)
	_, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "nologin", ProviderID: "p_1"})
	var ue *UserError
	if !errors.As(err, &ue) || !strings.Contains(ue.Error(), "登录") {
		t.Fatalf("err = %v", err)
	}
}

// A chat's agent may run on another device, chosen or borrowed for a provider; it works in the chat's own folder here (decision 0104).
func TestChatUsesAnAgentOnAnotherDevice(t *testing.T) {
	r := newProviderRig(t)
	root := t.TempDir()
	r.m.Close()
	r.opt.ChatRoot = root
	r.m = r.newManager(t)
	for i, req := range []protocol.CreateTaskRequest{{AgentDeviceID: "dev_b"}, {ProviderID: "p_via"}} {
		msgN++
		req.Chat, req.Agent, req.Prompt, req.PermissionMode = true, protocol.AgentClaudeCode, "hi", protocol.PermissionAsk
		req.ClientMsgID = "cc" + strings.Repeat("x", msgN)
		task, err := r.m.CreateAs(context.Background(), Creator{}, req)
		if err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		if !task.Chat || task.AgentDeviceID != "dev_b" || filepath.Dir(task.Workdir) != root {
			t.Fatalf("chat = %+v", task)
		}
		if specs := r.remote.specs(); len(specs) != i+1 || specs[i].Workdir != task.Workdir {
			t.Fatalf("remote agent started in %+v, want the chat folder %s", specs, task.Workdir)
		}
	}
}
