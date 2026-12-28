package remoteagent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

var fakeBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakeclaude")
	if err != nil {
		panic(err)
	}
	fakeBin = filepath.Join(dir, "claude")
	if out, err := exec.Command("go", "build", "-o", fakeBin, "rift/test/fake-agents/fakeclaude").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("build fakeclaude: %v\n%s", err, out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// pair is execution device A (tasks.Manager + store) talking to agent device B (Host) over HTTP.
type pair struct {
	host    *Host
	srv     *httptest.Server
	caller  atomic.Pointer[auth.Principal]
	bHome   string
	bData   string
	workdir string
	m       *tasks.Manager
	st      *store.Store
	// behalf records the onBehalfOf of every remote agent lookup.
	behalf []string
	// delegation, when set, is handed to every remote agent adapter as the execution device's delegation.
	delegation *Delegation
}

func newPair(t *testing.T, caller auth.Principal, tweak ...func(*HostOptions, *tasks.Options)) *pair {
	t.Helper()
	root := t.TempDir()
	p := &pair{bHome: filepath.Join(root, "b-home"), bData: filepath.Join(root, "b-data"), workdir: filepath.Join(root, "a-proj")}
	for _, d := range []string{p.bHome, p.bData, p.workdir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The hosted fake claude writes its argv log under HOME, i.e. on device B.
	t.Setenv("HOME", p.bHome)
	p.caller.Store(&caller)
	hopt := HostOptions{DataDir: p.bData, Home: p.bHome, FilesDir: "Rift", Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}}}
	var topt tasks.Options
	for _, f := range tweak {
		f(&hopt, &topt)
	}
	p.host = NewHost(hopt)
	h := p.host.Handler()
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(auth.WithPrincipal(r.Context(), *p.caller.Load())))
	}))

	st, err := store.Open(context.Background(), filepath.Join(root, "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(root, "a-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(p.workdir); err != nil {
		t.Fatal(err)
	}
	p.st = st
	p.m, err = tasks.New(context.Background(), tasks.Options{Store: st, Workdirs: wd, Adapters: []agent.Adapter{&claude.Adapter{Bin: fakeBin}},
		IdleTimeout: time.Minute, InterruptGrace: 300 * time.Millisecond, Provider: topt.Provider,
		Shared:       func(string) ([]string, bool) { return []string{p.workdir}, true },
		SelfDeviceID: func() string { return "dev-a" },
		RemoteAgent: func(_ context.Context, deviceID string, kind protocol.AgentKind, onBehalfOf string) (agent.Adapter, error) {
			p.behalf = append(p.behalf, onBehalfOf)
			if deviceID != "dev-b" {
				return nil, fmt.Errorf("找不到这台 Agent 设备")
			}
			return &Adapter{Client: p.srv.Client(), Endpoint: p.srv.URL, Engine: kind, PollWait: 300 * time.Millisecond, Delegation: p.delegation}, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.m.Close()
		p.host.Close()
		p.srv.Close()
		st.Close()
	})
	return p
}

var clientMsg atomic.Int64

func msgID() string { return fmt.Sprint("m", clientMsg.Add(1)) }

func (p *pair) create(t *testing.T, mode protocol.PermissionMode, prompt string) protocol.Task {
	t.Helper()
	task, err := p.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: p.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: mode, Prompt: prompt, ClientMsgID: msgID(), AgentDeviceID: "dev-b"})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func (p *pair) send(t *testing.T, id, text string) {
	t.Helper()
	if _, err := p.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: text, ClientMsgID: msgID()}); err != nil {
		t.Fatal(err)
	}
}

func (p *pair) wait(t *testing.T, id string, want protocol.TaskStatus) protocol.Task {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		task, err := p.m.Task(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == want {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %s, want %s; events %+v", task.Status, want, p.events(t, id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (p *pair) events(t *testing.T, id string) []protocol.Event {
	t.Helper()
	evs, err := p.m.Events(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return evs
}

func lastText(evs []protocol.Event) string {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == protocol.EventAssistantText {
			return evs[i].Text
		}
	}
	return ""
}

func ofType(evs []protocol.Event, typ protocol.EventType) []protocol.Event {
	var out []protocol.Event
	for _, ev := range evs {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

// walkHas reports whether any file under root is named name.
func walkHas(root, name string) bool {
	found := false
	_ = filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Name() == name {
			found = true
		}
		return nil
	})
	return found
}

func TestRemoteTaskRunsToolsOnExecutionDevice(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_me", Owner: true, Device: "dev-a"})
	if err := os.WriteFile(filepath.Join(p.workdir, "CLAUDE.md"), []byte("执行设备的说明\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.workdir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := p.create(t, protocol.PermissionAuto, "[[shadow]]")
	if task.AgentDeviceID != "dev-b" {
		t.Fatalf("task = %+v", task)
	}
	p.wait(t, task.ID, protocol.TaskIdle)
	if got := lastText(p.events(t, task.ID)); got != "影子内容：执行设备的说明" {
		t.Fatalf("shadow = %q", got)
	}

	// Auto mode approves file writes: the write lands in A's project, never on B.
	p.send(t, task.ID, `[[mcp Write {"file_path":"made.txt","content":"from agent"}]]`)
	p.wait(t, task.ID, protocol.TaskIdle)
	if b, err := os.ReadFile(filepath.Join(p.workdir, "made.txt")); err != nil || string(b) != "from agent" {
		t.Fatalf("made.txt on A = %q %v", b, err)
	}
	calls := ofType(p.events(t, task.ID), protocol.EventToolCall)
	if len(calls) == 0 || calls[len(calls)-1].Tool != "Write" {
		t.Fatalf("tool calls = %+v", calls)
	}

	// Commands ask the user on A, and run in A's project.
	p.send(t, task.ID, "[[bash echo hi > bash.txt]]")
	p.wait(t, task.ID, protocol.TaskWaiting)
	reqs := ofType(p.events(t, task.ID), protocol.EventPermissionRequest)
	last := reqs[len(reqs)-1]
	if last.Tool != "Bash" || last.Input["command"] != "echo hi > bash.txt" {
		t.Fatalf("permission request = %+v", last)
	}
	if _, err := p.m.Respond(context.Background(), task.ID, last.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	p.wait(t, task.ID, protocol.TaskIdle)
	if b, err := os.ReadFile(filepath.Join(p.workdir, "bash.txt")); err != nil || string(b) != "hi\n" {
		t.Fatalf("bash.txt on A = %q %v", b, err)
	}

	// A path outside A's allowlist is refused by A's policy without asking anyone.
	outside := filepath.Join(p.bHome, "secret.txt")
	if err := os.WriteFile(outside, []byte("b's secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	p.send(t, task.ID, "[[read "+outside+"]]")
	p.wait(t, task.ID, protocol.TaskIdle)
	evs := p.events(t, task.ID)
	if got := lastText(evs); !strings.Contains(got, "路径不在工作目录白名单内") || strings.Contains(got, "b's secret") {
		t.Fatalf("outside read = %q", got)
	}
	for _, name := range []string{"made.txt", "bash.txt", "main.go"} {
		if walkHas(p.bHome, name) || walkHas(p.bData, name) {
			t.Fatalf("%s appeared on agent device B", name)
		}
	}

	// Switching models while running reaches the hosted CLI and is recorded on A.
	if _, err := p.m.SetModel(context.Background(), task.ID, "claude-opus-4-6"); err != nil {
		t.Fatal(err)
	}
	p.send(t, task.ID, "[[model]]")
	got := p.wait(t, task.ID, protocol.TaskIdle)
	evs = p.events(t, task.ID)
	if lastText(evs) != "模型：claude-opus-4-6" || got.Model != "claude-opus-4-6" {
		t.Fatalf("after switch text=%q model=%q", lastText(evs), got.Model)
	}
	if m := ofType(evs, protocol.EventModel); len(m) != 1 || m[0].Model != "claude-opus-4-6" {
		t.Fatalf("model events = %+v", m)
	}
	if _, err := p.m.SetModel(context.Background(), task.ID, "bad-model"); err == nil {
		t.Fatal("a model the agent rejects was accepted")
	}
	if got, _ := p.m.Task(context.Background(), task.ID); got.Model != "claude-opus-4-6" {
		t.Fatalf("rejected switch changed model to %q", got.Model)
	}

	// Reasoning effort changes reach the hosted CLI the same way.
	if _, err := p.m.SetEffort(context.Background(), task.ID, protocol.EffortXHigh); err != nil {
		t.Fatal(err)
	}
	p.send(t, task.ID, "[[effort]]")
	got = p.wait(t, task.ID, protocol.TaskIdle)
	if lastText(p.events(t, task.ID)) != "推理强度：xhigh" || got.Effort != protocol.EffortXHigh {
		t.Fatalf("after effort change text=%q effort=%q", lastText(p.events(t, task.ID)), got.Effort)
	}

	argv, err := os.ReadFile(filepath.Join(p.bHome, ".fakeclaude", "argv.log"))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(argv); !strings.Contains(s, "--disallowedTools Bash,Read,Write") || !strings.Contains(s, "--mcp-config "+filepath.Join(p.bData, "remote-runs", "logs")) ||
		strings.Contains(s, "Bearer") {
		t.Fatalf("hosted argv = %s", s)
	}
}

func TestHostDeniesBuiltinToolsForSharedCaller(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_amy", Name: "Amy", Device: "dev-a"})
	secret := filepath.Join(p.bHome, "secret.txt")
	if err := os.WriteFile(secret, []byte("b's secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	task := p.create(t, protocol.PermissionAll, "[[builtin read "+secret+"]]")
	p.wait(t, task.ID, protocol.TaskIdle)
	evs := p.events(t, task.ID)
	if got := lastText(evs); got != "已被拒绝" {
		t.Fatalf("builtin read = %q", got)
	}
	if reqs := ofType(evs, protocol.EventPermissionRequest); len(reqs) != 0 {
		t.Fatalf("host forwarded a built-in tool to A: %+v", reqs)
	}
	for _, ev := range ofType(evs, protocol.EventToolResult) {
		if strings.Contains(ev.Text, "b's secret") {
			t.Fatal("host file leaked")
		}
	}
	shadow := filepath.Join(p.bHome, "Rift", "u_amy", ".agent", task.AgentSessionID)
	if fi, err := os.Stat(shadow); err != nil || !fi.IsDir() {
		t.Fatalf("shared caller's shadow dir %s: %v", shadow, err)
	}

	// Another user, the same user through another device, or a delegation for them cannot read or drive this run.
	runID := p.onlyRun(t)
	for _, other := range []auth.Principal{{UserID: "u_bob", Device: "dev-a"}, {UserID: "u_amy", Device: "dev-c"}, {UserID: "u_amy", Device: "dev-a", Delegated: true}} {
		p.caller.Store(&other)
		for _, op := range []Request{{Op: OpPoll, RunID: runID}, {Op: OpCall, RunID: runID, CallID: "x", Method: MethodSend, Text: "hi"}, {Op: OpClose, RunID: runID}} {
			if code, _ := p.raw(t, op); code != http.StatusForbidden {
				t.Fatalf("%s by %+v = %d", op.Op, other, code)
			}
		}
	}
}

func (p *pair) onlyRun(t *testing.T) string {
	t.Helper()
	p.host.mu.Lock()
	defer p.host.mu.Unlock()
	if len(p.host.runs) != 1 {
		t.Fatalf("runs = %d", len(p.host.runs))
	}
	for id := range p.host.runs {
		return id
	}
	return ""
}

func (p *pair) raw(t *testing.T, req Request) (int, Response) {
	t.Helper()
	body, _ := json.Marshal(req)
	resp, err := p.srv.Client().Post(p.srv.URL, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out Response
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestHostCallIsIdempotent(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_me", Owner: true})
	if code, resp := p.raw(t, Request{Op: OpOpen, RunID: "run1", SessionID: "sess1", Agent: protocol.AgentClaudeCode}); code != 200 || !resp.OK {
		t.Fatalf("open = %d %+v", code, resp)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if code, resp := p.raw(t, Request{Op: OpCall, RunID: "run1", CallID: "c1", Method: MethodSend, Text: "[[model]]"}); code != 200 || !resp.OK {
				t.Errorf("call = %d %+v", code, resp)
			}
		})
	}
	wg.Wait()
	var cursor int64
	turns := 0
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, resp := p.raw(t, Request{Op: OpPoll, RunID: "run1", Cursor: cursor, WaitMS: 300})
		cursor = resp.NextCursor
		for _, e := range resp.Entries {
			if e.Event != nil && e.Event.Type == protocol.EventTurnDone {
				turns++
			}
		}
		if turns > 0 && len(resp.Entries) == 0 {
			break
		}
	}
	if turns != 1 {
		t.Fatalf("one call_id sent %d turns", turns)
	}
	if code, _ := p.raw(t, Request{Op: OpCall, RunID: "run1", Method: MethodSend, Text: "x"}); code != http.StatusBadRequest {
		t.Fatalf("call without call_id = %d", code)
	}
	if code, _ := p.raw(t, Request{Op: OpOpen, RunID: "../x", SessionID: "s", Agent: protocol.AgentClaudeCode}); code != http.StatusBadRequest {
		t.Fatalf("bad run id = %d", code)
	}
	if code, _ := p.raw(t, Request{Op: OpOpen, RunID: "run2", SessionID: "s", Agent: protocol.AgentAntigravity}); code != http.StatusBadRequest {
		t.Fatalf("agy open = %d", code)
	}
	// Claude Code takes any --effort value silently, so the host checks it.
	if code, _ := p.raw(t, Request{Op: OpOpen, RunID: "run3", SessionID: "s3", Agent: protocol.AgentClaudeCode, Effort: "ultra"}); code != http.StatusBadRequest {
		t.Fatalf("unknown effort open = %d", code)
	}
	if code, resp := p.raw(t, Request{Op: OpCall, RunID: "run1", CallID: "c_eff", Method: MethodSetEffort, Effort: "ultra"}); code == 200 && resp.OK {
		t.Fatalf("unknown effort call = %d %+v", code, resp)
	}
}

func TestRevokedShareStopsHostedRun(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_amy", Device: "dev-a"})
	if n := p.host.Running(); n != 0 {
		t.Fatalf("%d hosted before anything ran", n)
	}
	task := p.create(t, protocol.PermissionAsk, "[[slow]]")
	p.wait(t, task.ID, protocol.TaskRunning)
	p.onlyRun(t)
	if n := p.host.Running(); n != 1 {
		t.Fatalf("%d hosted, want 1", n)
	}
	p.host.Revalidate(func(userID, device string, delegated bool) bool { return userID != "u_amy" })
	got := p.wait(t, task.ID, protocol.TaskError)
	if n := p.host.Running(); n != 0 {
		t.Fatalf("%d hosted after it was revoked", n)
	}
	if !strings.Contains(got.LastError, "授权已被收回") {
		t.Fatalf("last error = %q", got.LastError)
	}
}

// Dropping a delegated run means the share is gone, so the task stops as interrupted, as the execution device itself would
// stop it, whether the word reaches a poll that waits or only the next one.
func TestRevokedDelegationInterruptsHostedRun(t *testing.T) {
	for _, between := range []bool{false, true} {
		t.Run(fmt.Sprint("between polls ", between), func(t *testing.T) {
			p := newPair(t, auth.Principal{UserID: "u_amy", Owner: true, Device: "dev-a", Delegated: true})
			dropped := make(chan struct{})
			if between {
				h := p.srv.Config.Handler
				p.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewReader(body))
					if bytes.Contains(body, []byte(`"op":"`+OpPoll+`"`)) {
						<-dropped
					}
					h.ServeHTTP(w, r)
				})
			}
			d, _ := newDelegation(t)
			var revoked atomic.Bool
			fetch := d.Fetch
			d.Fetch = func(ctx context.Context, user, agent string) (protocol.DelegationTokenResponse, error) {
				if revoked.Load() {
					return protocol.DelegationTokenResponse{}, httpErr(http.StatusForbidden)
				}
				return fetch(ctx, user, agent)
			}
			p.delegation = d
			task := p.create(t, protocol.PermissionAsk, "[[slow]]")
			p.wait(t, task.ID, protocol.TaskRunning)
			p.onlyRun(t)
			revoked.Store(true)
			p.host.Revalidate(func(string, string, bool) bool { return false })
			close(dropped)
			got := p.wait(t, task.ID, protocol.TaskInterrupted)
			if !strings.Contains(got.LastError, "授权已被收回") {
				t.Fatalf("last error = %q", got.LastError)
			}
		})
	}
}

type httpErr int

func (e httpErr) Error() string   { return fmt.Sprintf("rift-server %d", int(e)) }
func (e httpErr) HTTPStatus() int { return int(e) }

// When the agent device refuses a delegated poll first, only rift-server can say whether the share was really taken back.
func TestRefusedDelegatedPollInterruptsOnlyWhenServerRevoked(t *testing.T) {
	for _, tc := range []struct {
		name   string
		server error
		want   protocol.TaskStatus
	}{
		{"revoked", httpErr(http.StatusForbidden), protocol.TaskInterrupted},
		{"still granted", nil, protocol.TaskError},
		{"server unreachable", errors.New("dial tcp: connection refused"), protocol.TaskError},
		{"server failing", httpErr(http.StatusInternalServerError), protocol.TaskError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPair(t, auth.Principal{UserID: "u_amy", Owner: true, Device: "dev-a", Delegated: true})
			d, _ := newDelegation(t)
			var server atomic.Pointer[error]
			fetch := d.Fetch
			d.Fetch = func(ctx context.Context, user, agent string) (protocol.DelegationTokenResponse, error) {
				if e := server.Load(); e != nil {
					return protocol.DelegationTokenResponse{}, *e
				}
				return fetch(ctx, user, agent)
			}
			p.delegation = d
			task := p.create(t, protocol.PermissionAsk, "[[slow]]")
			p.wait(t, task.ID, protocol.TaskRunning)
			if tc.server != nil {
				server.Store(&tc.server)
			}
			stranger := auth.Principal{UserID: "u_bob", Device: "dev-a"}
			p.caller.Store(&stranger)
			got := p.wait(t, task.ID, tc.want)
			if tc.want == protocol.TaskInterrupted && !strings.Contains(got.LastError, "授权已被收回") {
				t.Fatalf("last error = %q", got.LastError)
			}
		})
	}
}

// A caller that polls only after its run was dropped still learns why, not that the run never existed.
func TestDroppedRunTellsItsOwnerWhy(t *testing.T) {
	amy := auth.Principal{UserID: "u_amy", Device: "dev-a"}
	p := newPair(t, amy)
	if code, resp := p.raw(t, Request{Op: OpOpen, RunID: "run1", SessionID: "s1", Agent: protocol.AgentClaudeCode}); code != 200 || !resp.OK {
		t.Fatalf("open = %d %+v", code, resp)
	}
	p.host.Revalidate(func(userID, _ string, _ bool) bool { return userID != "u_amy" })
	if code, resp := p.raw(t, Request{Op: OpPoll, RunID: "run1"}); code != http.StatusNotFound || !strings.Contains(resp.Error, "授权已被收回") {
		t.Fatalf("owner poll = %d %q", code, resp.Error)
	}
	bob := auth.Principal{UserID: "u_bob", Device: "dev-a"}
	p.caller.Store(&bob)
	if code, resp := p.raw(t, Request{Op: OpPoll, RunID: "run1"}); code != http.StatusForbidden || strings.Contains(resp.Error, "授权") {
		t.Fatalf("other poll = %d %q", code, resp.Error)
	}
}

func TestSharedUsersRemoteTaskIsDelegatedAndConfined(t *testing.T) {
	// B sees the shared user themselves, as a delegation would present them.
	p := newPair(t, auth.Principal{UserID: "u_amy", Owner: true, Device: "dev-a", Delegated: true})
	ctx := context.Background()
	task, err := p.m.CreateAs(ctx, tasks.Creator{UserID: "u_amy", Name: "Amy"}, protocol.CreateTaskRequest{Workdir: p.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAll, Prompt: "[[bash touch pwned.txt]]", ClientMsgID: msgID(), AgentDeviceID: "dev-b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.behalf) != 1 || p.behalf[0] != "u_amy" {
		t.Fatalf("remote agent looked up on behalf of %v", p.behalf)
	}
	p.wait(t, task.ID, protocol.TaskIdle)
	// Commands stay forbidden for a shared user on the execution device, whatever the mode and wherever the agent runs.
	evs := p.events(t, task.ID)
	if got := lastText(evs); !strings.Contains(got, "分享给你的设备上不能运行命令") {
		t.Fatalf("shared bash = %q", got)
	}
	if _, err := os.Stat(filepath.Join(p.workdir, "pwned.txt")); err == nil {
		t.Fatal("shared user's command ran on the execution device")
	}
	p.send(t, task.ID, `[[mcp Write {"file_path":"ok.txt","content":"fine"}]]`)
	p.wait(t, task.ID, protocol.TaskIdle)
	if b, err := os.ReadFile(filepath.Join(p.workdir, "ok.txt")); err != nil || string(b) != "fine" {
		t.Fatalf("shared write inside the shared dir = %q %v", b, err)
	}
}

func TestRemoteAgentDeviceChoice(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_me", Owner: true})
	ctx := context.Background()
	var ue *tasks.UserError
	// Naming this device as the agent device runs the agent here.
	task, err := p.m.Create(ctx, protocol.CreateTaskRequest{Workdir: p.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[model]]", ClientMsgID: msgID(), AgentDeviceID: "dev-a"})
	if err != nil || task.AgentDeviceID != "" {
		t.Fatalf("self agent device = %+v %v", task, err)
	}
	p.wait(t, task.ID, protocol.TaskIdle)
	p.host.mu.Lock()
	n := len(p.host.runs)
	p.host.mu.Unlock()
	if n != 0 {
		t.Fatalf("self agent device opened %d hosted runs", n)
	}
	_, err = p.m.Create(ctx, protocol.CreateTaskRequest{Workdir: p.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: msgID(), AgentDeviceID: "dev-x"})
	if !asUserError(err, &ue) || !strings.Contains(ue.Msg, "找不到这台 Agent 设备") {
		t.Fatalf("unknown agent device err = %v", err)
	}
	_, err = p.m.Create(ctx, protocol.CreateTaskRequest{Workdir: p.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: msgID(), ProviderID: "p1"})
	if !asUserError(err, &ue) {
		t.Fatalf("provider id err = %v", err)
	}
}

func asUserError(err error, target **tasks.UserError) bool {
	ue, ok := err.(*tasks.UserError)
	if ok {
		*target = ue
	}
	return ok
}

func TestHostedClaudeHidesHostSetup(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_amy", Name: "Amy", Device: "dev-a"}, func(h *HostOptions, _ *tasks.Options) {
		h.Extensions = func(context.Context) *agent.Extensions {
			return &agent.Extensions{ClaudePlugins: []string{"superpowers@official"}}
		}
	})
	task := p.create(t, protocol.PermissionAll, "hi")
	p.wait(t, task.ID, protocol.TaskIdle)
	argv, _ := os.ReadFile(filepath.Join(p.bHome, ".fakeclaude", "argv.log"))
	if !strings.Contains(string(argv), `"superpowers@official":false`) {
		t.Fatalf("hosted run loaded the host's plugins: %s", argv)
	}
}

func TestHostAppliesDeviceStartupEnvAndFailsOnError(t *testing.T) {
	// Success: host prepares its own device startup env and injects into hosted Claude (OAuth strips ANTHROPIC_BASE_URL).
	p := newPair(t, auth.Principal{UserID: "u_me", Owner: true, Device: "dev-a"}, func(h *HostOptions, _ *tasks.Options) {
		h.PrepareEnv = func(ctx context.Context, kind protocol.AgentKind, dir string) ([]string, error) {
			return agent.PrepareEnv(ctx, agent.EnvInitRequest{
				Agent:        kind,
				Dir:          dir,
				DeviceScript: "export HTTPS_PROXY=http://127.0.0.1:7899\nexport ANTHROPIC_BASE_URL=https://should-be-stripped.example",
			})
		}
	})
	task, err := p.m.Create(context.Background(), protocol.CreateTaskRequest{
		Workdir: p.workdir, Agent: protocol.AgentClaudeCode, AgentDeviceID: "dev-b",
		PermissionMode: protocol.PermissionAsk, Prompt: "[[env:HTTPS_PROXY,ANTHROPIC_BASE_URL]]", ClientMsgID: msgID(),
	})
	if err != nil {
		t.Fatal(err)
	}
	p.wait(t, task.ID, protocol.TaskIdle)
	got := lastText(p.events(t, task.ID))
	if !strings.Contains(got, "HTTPS_PROXY=http://127.0.0.1:7899") {
		t.Fatalf("hosted run missing device HTTPS_PROXY: %q", got)
	}
	if !strings.Contains(got, "ANTHROPIC_BASE_URL=-") {
		t.Fatalf("hosted OAuth run kept ANTHROPIC_BASE_URL: %q", got)
	}

	// Failure: host returns error and leaves no open runs.
	pFail := newPair(t, auth.Principal{UserID: "u_me", Owner: true, Device: "dev-a"}, func(h *HostOptions, _ *tasks.Options) {
		h.PrepareEnv = func(context.Context, protocol.AgentKind, string) ([]string, error) {
			return nil, &agent.EnvInitError{Msg: "Agent 启动环境初始化失败（退出码 3）", ExitCode: 3}
		}
	})
	st, resp := pFail.raw(t, Request{Op: OpOpen, RunID: "r_fail", SessionID: "s_fail", Agent: protocol.AgentClaudeCode})
	if st != http.StatusInternalServerError || resp.OK || resp.Error != "Agent 启动环境初始化失败（退出码 3）" {
		t.Fatalf("failed host open = %d %+v", st, resp)
	}
	if n := len(pFail.host.runs); n != 0 {
		t.Fatalf("failed host open left %d runs", n)
	}
}

func TestRemoteTaskIsTitledByItsAgentDevice(t *testing.T) {
	p := newPair(t, auth.Principal{UserID: "u_me", Owner: true})
	task := p.create(t, protocol.PermissionAsk, "[[title 修登录]]")
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got, err := p.m.Task(context.Background(), task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Title == "修登录" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("title = %q", got.Title)
		}
	}
	p.wait(t, task.ID, protocol.TaskIdle)
	run := p.onlyRun(t)
	if code, resp := p.raw(t, Request{Op: OpCall, RunID: run, CallID: "t1", Method: MethodTitle, Text: "没有标题"}); code != 200 || !resp.OK || resp.Text != "" {
		t.Fatalf("no title = %d %+v", code, resp)
	}
	other := auth.Principal{UserID: "u_other"}
	p.caller.Store(&other)
	if code, resp := p.raw(t, Request{Op: OpCall, RunID: run, CallID: "t2", Method: MethodTitle, Text: "[[title 偷看]]"}); code == 200 || resp.Text != "" {
		t.Fatalf("another user's title = %d %+v", code, resp)
	}
}

// An agent device from before titles refuses, and the task keeps the title it has.
func TestTitleFromAnOldAgentDevice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case req.Op == OpPoll:
			<-r.Context().Done()
		case req.Op == OpCall && req.Method != MethodSend:
			_ = json.NewEncoder(w).Encode(Response{Error: "不支持的控制方法：" + req.Method})
		default:
			_ = json.NewEncoder(w).Encode(Response{OK: true, RunID: req.RunID})
		}
	}))
	defer srv.Close()
	sess, err := (&Adapter{Client: srv.Client(), Endpoint: srv.URL, Engine: protocol.AgentClaudeCode}).Start(context.Background(), agentSpec(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if got, err := sess.(agent.Titler).Title(context.Background(), "用户：看下这个"); err == nil || got != "" {
		t.Fatalf("title = %q %v", got, err)
	}
	if err := sess.Send(context.Background(), agent.UserInput{Text: "hi"}); err != nil {
		t.Fatalf("the session did not go on: %v", err)
	}
}
