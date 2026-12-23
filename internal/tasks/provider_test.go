package tasks

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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
	fail          map[string]error

	mu       sync.Mutex
	tokens   int
	released []string
}

// newProviderRig reaches p_direct here and p_via through dev_b; a via route here means the loopback entry and a
// relay token, as in riftd (decision 0107).
func newProviderRig(t *testing.T) *providerRig {
	t.Helper()
	r := &providerRig{local: &specAdapter{kind: protocol.AgentClaudeCode}, remote: &specAdapter{kind: protocol.AgentClaudeCode},
		routes: map[string]ProviderRoute{
			"p_direct": {Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-1"}},
			"p_via":    {ViaDeviceID: "dev_b"}},
		// fail is what the provider lookup answers instead of a route, as riftd does for a route that is off.
		fail: map[string]error{"p_off": errors.New("这台设备已关闭这个模型供应商")}}
	r.env = setup(t, r.local, &specAdapter{kind: protocol.AgentAntigravity})
	r.opt.Provider = func(_ context.Context, taskID, id string, _ []string) (ProviderRoute, error) {
		if err := r.fail[id]; err != nil {
			return ProviderRoute{}, err
		}
		route, ok := r.routes[id]
		if !ok {
			return ProviderRoute{}, errors.New("找不到这个模型供应商")
		}
		if route.ViaDeviceID != "" && taskID != "" {
			r.mu.Lock()
			r.tokens++
			route.Env = []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:4001", fmt.Sprintf("ANTHROPIC_API_KEY=tok-%d", r.tokens)}
			r.mu.Unlock()
			route.Release = func() {
				r.mu.Lock()
				defer r.mu.Unlock()
				r.released = append(r.released, taskID)
			}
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

func (r *providerRig) givenBack() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.released...)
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
	if len(specs) != 1 || !specs[0].CustomProvider || !slices.Contains(specs[0].Env, "ANTHROPIC_API_KEY=sk-1") {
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
	_, _, err = r.m.start(context.Background(), tt, true)
	tt.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if specs := r.local.specs(); !slices.Contains(specs[len(specs)-1].Env, "ANTHROPIC_API_KEY=sk-2") {
		t.Fatalf("restart spec = %+v", specs[len(specs)-1])
	}

	// A route switched to via restarts through the loopback entry, with a token where the key was.
	r.routes["p_direct"] = ProviderRoute{ViaDeviceID: "dev_b"}
	tt.mu.Lock()
	_, _, err = r.m.start(context.Background(), tt, true)
	tt.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if last := r.local.specs()[len(r.local.specs())-1]; !last.CustomProvider || !slices.Contains(last.Env, "ANTHROPIC_API_KEY=tok-1") ||
		!slices.Contains(last.Env, "ANTHROPIC_BASE_URL=http://127.0.0.1:4001") {
		t.Fatalf("restart after switching to via = %+v", last)
	}
}

// A via task runs its agent here, pointed at the loopback entry with a token for the key; the process's end gives the token back (decision 0107).
func TestProviderViaRunsHereThroughTheLoopbackEntry(t *testing.T) {
	r := newProviderRig(t)
	task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via"})
	if err != nil {
		t.Fatal(err)
	}
	if task.AgentDeviceID != "" || task.ProviderID != "p_via" {
		t.Fatalf("task = %+v", task)
	}
	if len(r.agentDevices) != 0 || len(r.remote.specs()) != 0 {
		t.Fatalf("another device was asked to host the agent: %v", r.agentDevices)
	}
	specs := r.local.specs()
	if len(specs) != 1 || !specs[0].CustomProvider || !strings.HasPrefix(specs[0].Env[0], "ANTHROPIC_BASE_URL=http://127.0.0.1:") ||
		!strings.HasPrefix(specs[0].Env[1], "ANTHROPIC_API_KEY=tok-") {
		t.Fatalf("local specs = %+v", specs)
	}
	if len(r.givenBack()) != 0 {
		t.Fatalf("the token was given back while the process runs: %v", r.givenBack())
	}
	tt, _ := r.m.get(task.ID)
	tt.mu.Lock()
	sess := tt.sess
	tt.mu.Unlock()
	if sess == nil {
		t.Fatal("the task has no process")
	}
	_ = sess.Close()
	deadline := time.Now().Add(5 * time.Second)
	for len(r.givenBack()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if r.givenBack() == nil || r.givenBack()[0] != task.ID {
		t.Fatalf("tokens given back = %v, want %s", r.givenBack(), task.ID)
	}
}

// The loopback entry reports a route that changed under a running process; it is ended with the reason, and the next
// message starts again on the route there is now (decision 0107).
func TestRelayFailedEndsTheProcessWithTheReason(t *testing.T) {
	r := newProviderRig(t)
	task, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via"})
	if err != nil {
		t.Fatal(err)
	}
	why := "这台设备已改为本机直连，请重新发送"
	if err := r.m.RelayFailed(context.Background(), task.ID, why); err != nil {
		t.Fatal(err)
	}
	if got := r.wait(t, task.ID, protocol.TaskInterrupted); got.LastError != why {
		t.Fatalf("task = %s %q", got.Status, got.LastError)
	}
	if b := r.givenBack(); len(b) != 1 || b[0] != task.ID {
		t.Fatalf("tokens given back = %v", b)
	}
	if err := r.m.RelayFailed(context.Background(), task.ID, why); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("nothing runs: %v", err)
	}

	// The next message goes out on the new route, here and with the key.
	r.routes["p_via"] = ProviderRoute{Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-9"}}
	r.send(t, task.ID, "hi")
	specs := r.local.specs()
	if last := specs[len(specs)-1]; !last.Resume || !last.CustomProvider || !slices.Contains(last.Env, "ANTHROPIC_API_KEY=sk-9") {
		t.Fatalf("restart on the new route = %+v", last)
	}
}

// A task from before relaying had its agent hosted on the device holding the key; it asks for a new task rather than run on a subscription.
func TestOldViaTaskAsksForANewTask(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// As riftd stored it before relaying: the agent on the device holding the key.
	old, err := e.st.CreateTask(ctx, protocol.Task{ID: "t_old_via", Agent: protocol.AgentClaudeCode, Workdir: e.workdir,
		PermissionMode: protocol.PermissionAsk, Status: protocol.TaskIdle, AgentSessionID: newUUID(), AgentDeviceID: "dev_b", ProviderID: "p_1"})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	_, err = e.m.Send(ctx, old.ID, protocol.SendMessageRequest{Text: "again", ClientMsgID: "old-via"})
	var ue *UserError
	if !errors.As(err, &ue) || !strings.Contains(ue.Error(), "旧的借用方式，请新建一个任务") {
		t.Fatalf("send = %v", err)
	}
	if got, _ := e.m.Task(ctx, old.ID); got.Status != protocol.TaskError || got.AgentDeviceID != "dev_b" {
		t.Fatalf("task = %s %q", got.Status, got.AgentDeviceID)
	}
}

func TestProviderRefusals(t *testing.T) {
	r := newProviderRig(t)
	var ue *UserError
	cases := []struct {
		name string
		by   Creator
		req  protocol.CreateTaskRequest
		want string
	}{
		{"shared user", Creator{UserID: "u_amy", Name: "Amy"}, protocol.CreateTaskRequest{ProviderID: "p_direct"}, "设备主人"},
		{"agy", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_direct", Agent: protocol.AgentAntigravity}, "Claude Code"},
		{"unknown provider", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_none"}, "找不到"},
		{"agent on another device", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via", AgentDeviceID: "dev_c"}, "Agent 只能在这台设备上运行"},
		{"route off", Creator{}, protocol.CreateTaskRequest{ProviderID: "p_off"}, "已关闭"},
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
	// With a provider the agent always runs on the executing device, whichever device was chosen for it.
	if _, err := r.createAs(Creator{}, protocol.CreateTaskRequest{ProviderID: "p_via", AgentDeviceID: "dev_b"}); !errors.As(err, &ue) {
		t.Fatalf("a provider task with an agent device = %v", err)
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

// A chat's agent may run on another device, chosen for it; with a provider it runs here in the chat's own folder, on the
// executing device (decisions 0104, 0107).
func TestChatUsesAnAgentOnAnotherDevice(t *testing.T) {
	r := newProviderRig(t)
	root := t.TempDir()
	r.m.Close()
	r.opt.ChatRoot = root
	r.m = r.newManager(t)
	for i, c := range []struct {
		req    protocol.CreateTaskRequest
		remote bool
	}{
		{protocol.CreateTaskRequest{AgentDeviceID: "dev_b"}, true},
		{protocol.CreateTaskRequest{ProviderID: "p_via"}, false},
	} {
		msgN++
		req := c.req
		req.Chat, req.Agent, req.Prompt, req.PermissionMode = true, protocol.AgentClaudeCode, "hi", protocol.PermissionAsk
		req.ClientMsgID = "cc" + strings.Repeat("x", msgN)
		task, err := r.m.CreateAs(context.Background(), Creator{}, req)
		if err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		if !task.Chat || filepath.Dir(task.Workdir) != root {
			t.Fatalf("chat = %+v", task)
		}
		want := "dev_b"
		if !c.remote {
			want = ""
		}
		if task.AgentDeviceID != want {
			t.Fatalf("chat %d runs its agent on %q, want %q", i, task.AgentDeviceID, want)
		}
		used := r.local.specs()
		if c.remote {
			used = r.remote.specs()
		}
		if len(used) != 1 || used[0].Workdir != task.Workdir {
			t.Fatalf("chat %d: agent started in %+v, want the chat folder %s", i, used, task.Workdir)
		}
	}
}
