package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/protocol"
)

type riftd struct {
	t      *testing.T
	bin    string
	env    []string
	socket string
	// extra goes after `up --socket <path>` on every start.
	extra  []string
	cmd    *exec.Cmd
	client *http.Client
	// stderr receives riftd's log when set; os.Stderr otherwise.
	stderr io.Writer
}

type riftdBuild struct{ bin, fakes, shellFakes string }

// buildRiftd builds riftd (with the given build tags) and the Go fake claude.
func buildRiftd(t *testing.T, tags string) riftdBuild {
	t.Helper()
	dir := t.TempDir()
	b := riftdBuild{bin: filepath.Join(dir, "riftd"), fakes: filepath.Join(dir, "fakes")}
	if out, err := exec.Command("go", "build", "-tags", tags, "-o", b.bin, "rift/cmd/riftd").CombinedOutput(); err != nil {
		t.Fatalf("build riftd: %v\n%s", err, out)
	}
	if out, err := exec.Command("go", "build", "-o", filepath.Join(b.fakes, "claude"), "rift/test/fake-agents/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("build fakeclaude: %v\n%s", err, out)
	}
	var err error
	if b.shellFakes, err = filepath.Abs("../fake-agents"); err != nil {
		t.Fatal(err)
	}
	return b
}

// newRiftd builds and starts a plain riftd; agy still comes from the shell fake.
func newRiftd(t *testing.T) *riftd {
	t.Helper()
	r := prepareRiftd(t, buildRiftd(t, ""), nil)
	r.start()
	return r
}

// prepareRiftd gives riftd its own short HOME; it is started with start().
func prepareRiftd(t *testing.T, b riftdBuild, extra []string) *riftd {
	t.Helper()
	// macOS caps unix socket paths at 104 bytes; t.TempDir is too deep.
	home, err := os.MkdirTemp("", "rift")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	socket := filepath.Join(home, "riftd.sock")
	r := &riftd{t: t, bin: b.bin, socket: socket, extra: extra,
		env: []string{"PATH=" + b.fakes + ":" + b.shellFakes + ":/usr/bin:/bin", "HOME=" + home, "USER=tester"},
		client: &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}}}}
	t.Cleanup(func() {
		if r.cmd != nil {
			_ = r.cmd.Process.Kill()
			_, _ = r.cmd.Process.Wait()
		}
	})
	return r
}

func (r *riftd) home() string { return strings.TrimPrefix(r.env[1], "HOME=") }

func (r *riftd) start() {
	r.t.Helper()
	r.cmd = exec.Command(r.bin, append([]string{"up", "--socket", r.socket}, r.extra...)...)
	r.cmd.Env = r.env
	r.cmd.Stderr = r.stderr
	if r.stderr == nil {
		r.cmd.Stderr = os.Stderr
	}
	if err := r.cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := r.client.Get("http://riftd/v1/info")
		if err == nil {
			resp.Body.Close()
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("riftd never answered: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (r *riftd) kill() {
	r.t.Helper()
	_ = r.cmd.Process.Kill()
	_, _ = r.cmd.Process.Wait()
	r.cmd = nil
}

// stop ends riftd as a service manager does.
func (r *riftd) stop() {
	r.t.Helper()
	if err := r.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		r.t.Fatal(err)
	}
	gone := make(chan error, 1)
	go func(c *exec.Cmd) { gone <- c.Wait() }(r.cmd)
	select {
	case err := <-gone:
		if err != nil {
			r.t.Fatalf("riftd ended with %v", err)
		}
	case <-time.After(20 * time.Second):
		r.t.Fatal("riftd did not end")
	}
	r.cmd = nil
}

func (r *riftd) do(method, path string, body, out any) int {
	r.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, "http://riftd"+path, &buf)
	resp, err := r.client.Do(req)
	if err != nil {
		r.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			r.t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func (r *riftd) wait(id string, want protocol.TaskStatus) protocol.Task {
	r.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		var task protocol.Task
		r.do("GET", "/v1/tasks/"+id, nil, &task)
		if task.Status == want {
			return task
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("task %s status %s, want %s", id, task.Status, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *riftd) events(id string) []protocol.Event {
	r.t.Helper()
	var evs []protocol.Event
	if code := r.do("GET", "/v1/tasks/"+id+"/events", nil, &evs); code != 200 {
		r.t.Fatalf("events: %d", code)
	}
	return evs
}

func lastOf(evs []protocol.Event, typ protocol.EventType) protocol.Event {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == typ {
			return evs[i]
		}
	}
	return protocol.Event{}
}

func TestTaskLifecycleSurvivesRestart(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	create := func(prompt, cid string) (protocol.Task, int) {
		var task protocol.Task
		code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
			PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: cid}, &task)
		return task, code
	}
	send := func(id, text, cid string) {
		if code := r.do("POST", "/v1/tasks/"+id+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: cid}, nil); code != 202 {
			t.Fatalf("send %q: %d", text, code)
		}
	}

	if _, code := create("hi", "c0"); code != 400 {
		t.Fatalf("create before allowlisting: %d", code)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}

	task, code := create("[[bash go test ./...]]", "c1")
	if code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskWaiting)
	rid := lastOf(r.events(task.ID), protocol.EventPermissionRequest).RequestID
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if res := lastOf(r.events(task.ID), protocol.EventToolResult); !strings.Contains(res.Text, "ok: go test ./...") {
		t.Fatalf("tool result %+v", res)
	}

	send(task.ID, "[[slow]]", "m1")
	r.wait(task.ID, protocol.TaskRunning)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/interrupt", nil, nil); code != 202 {
		t.Fatalf("interrupt: %d", code)
	}
	r.wait(task.ID, protocol.TaskInterrupted)
	send(task.ID, "记住 42", "m2")
	r.wait(task.ID, protocol.TaskIdle)
	var renamed protocol.Task
	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/title", protocol.SetTitleRequest{Title: "跑测试"}, &renamed); code != 200 || renamed.Title != "跑测试" {
		t.Fatalf("rename: %d %+v", code, renamed)
	}
	if ev := lastOf(r.events(task.ID), protocol.EventTitle); ev.Text != "跑测试" {
		t.Fatalf("title event %+v", ev)
	}
	var archived protocol.Task
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/archive", nil, &archived); code != 200 || !archived.Archived {
		t.Fatalf("archive: %d %+v", code, archived)
	}
	var cmds []protocol.SlashCommand
	q := url.Values{"agent": {"claude-code"}, "workdir": {workdir}}
	if code := r.do("GET", "/v1/commands?"+q.Encode(), nil, &cmds); code != 200 || len(cmds) == 0 || cmds[0].Name != "compact" {
		t.Fatalf("commands: %d %+v", code, cmds)
	}
	q.Set("workdir", r.home())
	if code := r.do("GET", "/v1/commands?"+q.Encode(), nil, nil); code != 400 {
		t.Fatalf("commands outside the whitelist: %d", code)
	}
	before := r.events(task.ID)

	waiting, _ := create("[[bash make deploy]]", "c2")
	r.wait(waiting.ID, protocol.TaskWaiting)

	r.kill()
	r.start()

	if got := r.wait(waiting.ID, protocol.TaskInterrupted); got.LastError == "" {
		t.Fatal("interrupted without a reason")
	}
	if res := lastOf(r.events(waiting.ID), protocol.EventPermissionResolved); res.Reason != protocol.ResolvedByExpiry {
		t.Fatalf("pending approval after restart %+v", res)
	}
	var reloaded protocol.Task
	if r.do("GET", "/v1/tasks/"+task.ID, nil, &reloaded); reloaded.Title != "跑测试" || !reloaded.Archived {
		t.Fatalf("title or archive after restart %+v", reloaded)
	}
	after := r.events(task.ID)
	if len(after) != len(before) || after[len(after)-1].Seq != before[len(before)-1].Seq {
		t.Fatalf("events changed across restart: %d → %d", len(before), len(after))
	}
	send(task.ID, "[[recall]]", "m3")
	r.wait(task.ID, protocol.TaskIdle)
	if reply := lastOf(r.events(task.ID), protocol.EventAssistantText); !strings.Contains(reply.Text, "记住 42") {
		t.Fatalf("resumed reply %q", reply.Text)
	}
	argv, _ := os.ReadFile(filepath.Join(r.home(), ".fakeclaude", "argv.log"))
	if !strings.Contains(string(argv), "--resume "+task.AgentSessionID) {
		t.Fatalf("argv log:\n%s", argv)
	}
	if _, err := os.Stat(filepath.Join(r.home(), ".rift", "riftd.db")); err != nil {
		t.Fatalf("database: %v", err)
	}
}

func TestSubagentEventsKeepParent(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[subagent]]", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var agent string
	got := map[string]string{}
	for _, e := range r.events(task.ID) {
		switch {
		case e.Type == protocol.EventToolCall && e.Tool == "Agent":
			agent = e.ToolUseID
			got["agent"] = e.ParentToolUseID
		case e.Type == protocol.EventToolCall && e.Tool == "Bash":
			got["step"] = e.ParentToolUseID
		case e.Type == protocol.EventAssistantText:
			got[e.Text] = e.ParentToolUseID
		}
	}
	want := map[string]string{"agent": "", "step": agent, "入口在 cmd/riftd": agent, "子 agent 找到了**入口**，见[说明](https://example.com/rift)": ""}
	if agent == "" || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("parents %v, want %v", got, want)
	}
}

// TestAPIRetryEventsAreStored: a turn whose model request is retried keeps the retries in its log, then ends normally.
func TestAPIRetryEventsAreStored(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[retry 0 2 30]]", ClientMsgID: "r1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var retries []protocol.Event
	evs := r.events(task.ID)
	for _, e := range evs {
		if e.Type == protocol.EventAPIRetry {
			retries = append(retries, e)
		}
	}
	if len(retries) != 2 || retries[1].RetryAttempt != 2 || retries[1].RetryMax != 10 || retries[1].HTTPStatus != 0 || retries[1].Seq == 0 {
		t.Fatalf("retries %+v", retries)
	}
	if got := lastOf(evs, protocol.EventAssistantText).Text; got != "重试后成功" {
		t.Fatalf("reply %q", got)
	}
}

// TestTaskEffort: a task started with a reasoning effort runs with it, and the level can change mid-conversation (decision 0090).
func TestTaskEffort(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "bad", Effort: "ultra"}, nil); code != 400 {
		t.Fatalf("unknown effort: %d, want 400", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[effort]]", ClientMsgID: "e1", Effort: protocol.EffortHigh}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	// Desktops before decision 0123 still send the profile they started from; it is accepted and ignored.
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "old", ProfileID: "ap_1"}, nil); code != 200 {
		t.Fatalf("create from an old desktop: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if got := lastOf(r.events(task.ID), protocol.EventAssistantText).Text; got != "推理强度：high" {
		t.Fatalf("reply %q, task %+v", got, task)
	}
	var changed protocol.Task
	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/effort", protocol.SetEffortRequest{Effort: protocol.EffortLow}, &changed); code != 200 || changed.Effort != protocol.EffortLow {
		t.Fatalf("set effort: %d %+v", code, changed)
	}
	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/effort", protocol.SetEffortRequest{Effort: "ultra"}, nil); code != 400 {
		t.Fatalf("set unknown effort: %d, want 400", code)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[effort]]", ClientMsgID: "e2"}, nil); code/100 != 2 {
		t.Fatalf("send: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if got := lastOf(r.events(task.ID), protocol.EventAssistantText).Text; got != "推理强度：low" {
		t.Fatalf("after change %q", got)
	}
}

// TestContextUsage: each turn leaves the context usage on the task; it is live while Claude Code runs and the stored
// value once riftd has restarted without it.
func TestContextUsage(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	deadline := time.Now().Add(10 * time.Second)
	for task.ContextTokens == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("no usage on the task: %+v", task)
		}
		time.Sleep(20 * time.Millisecond)
		r.do("GET", "/v1/tasks/"+task.ID, nil, &task)
	}
	if task.ContextTokens != 21500 || task.ContextMaxTokens != 200000 {
		t.Fatalf("task = %+v", task)
	}
	var live protocol.ContextUsage
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/context", nil, &live); code != 200 || !live.Live || len(live.Categories) == 0 {
		t.Fatalf("live: %d %+v", code, live)
	}
	r.kill()
	r.start()
	var stored protocol.ContextUsage
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/context", nil, &stored); code != 200 || stored.Live || stored.Tokens != 21500 || stored.Percent != 10.75 {
		t.Fatalf("stored: %d %+v", code, stored)
	}
}

// TestForkResumesAcrossRestart: a fork made before a restart starts from its copied conversation afterwards.
func TestForkResumesAcrossRestart(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "一", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var evs []protocol.Event
	r.do("GET", "/v1/tasks/"+task.ID+"/events", nil, &evs)
	var end protocol.Event
	for _, ev := range evs {
		if ev.Type == protocol.EventTurnDone {
			end = ev
		}
	}
	var f protocol.Task
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/fork", protocol.ForkTaskRequest{AtSeq: end.Seq, ClientMsgID: "f1"}, &f); code != 200 {
		t.Fatalf("fork: %d", code)
	}
	r.kill()
	r.start()
	if code := r.do("POST", "/v1/tasks/"+f.ID+"/messages", protocol.SendMessageRequest{Text: "[[history]]", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for reply := ""; reply != "历史：一"; {
		if time.Now().After(deadline) {
			t.Fatalf("fork remembers %q", reply)
		}
		time.Sleep(20 * time.Millisecond)
		r.do("GET", "/v1/tasks/"+f.ID+"/events", nil, &evs)
		for _, ev := range evs {
			if ev.Type == protocol.EventAssistantText {
				reply = ev.Text
			}
		}
	}
}

// TestForkIntoWorktree: riftd puts a fork's worktree under ~/Rift/worktrees, carrying the uncommitted changes.
func TestForkIntoWorktree(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = workdir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(workdir, "draft.txt"), []byte("draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "一", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var end protocol.Event
	for _, ev := range r.events(task.ID) {
		if ev.Type == protocol.EventTurnDone {
			end = ev
		}
	}
	var opts protocol.ForkOptions
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/fork-options", nil, &opts); code != 200 || !opts.WorktreeOK || !opts.Dirty {
		t.Fatalf("fork options: %d %+v", code, opts)
	}
	var f protocol.Task
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/fork", protocol.ForkTaskRequest{AtSeq: end.Seq, ClientMsgID: "f1",
		Worktree: &protocol.ForkWorktree{Branch: "rift/x", CarryChanges: true}}, &f); code != 200 {
		t.Fatalf("fork: %d", code)
	}
	root := filepath.Join(r.home(), "Rift", "worktrees") + string(filepath.Separator)
	if !strings.HasPrefix(f.Workdir, root) || filepath.Base(f.Workdir) != "rift-x" || f.WorktreeOf != workdir || f.Branch != "rift/x" {
		t.Fatalf("fork task %+v", f)
	}
	if b, err := os.ReadFile(filepath.Join(f.Workdir, "draft.txt")); err != nil || string(b) != "draft" {
		t.Fatalf("carried draft %q %v", b, err)
	}
}

// TestRefusedLoginFailsTheTaskAtOnce: a login the model service keeps refusing fails the task with one error,
// long before Claude Code's ten retries would end, and the next message starts afresh.
func TestRefusedLoginFailsTheTaskAtOnce(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	// Without the early stop this turn would retry for 20 s, past wait's deadline.
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[retry 401 10 2000]]", ClientMsgID: "a1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	got := r.wait(task.ID, protocol.TaskError)
	const want = "Claude Code 未登录，请在终端运行 claude 登录后重试"
	if got.LastError != want {
		t.Fatalf("last error %q", got.LastError)
	}
	var errs []string
	for _, e := range r.events(task.ID) {
		if e.Type == protocol.EventError {
			errs = append(errs, e.Text)
		}
	}
	if len(errs) != 1 || errs[0] != want {
		t.Fatalf("errors %q", errs)
	}

	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "再试一次", ClientMsgID: "a2"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if text := lastOf(r.events(task.ID), protocol.EventAssistantText).Text; text != "收到：再试一次" {
		t.Fatalf("reply %q", text)
	}
}

func TestThinkingIsStoredAndReplayed(t *testing.T) {
	r := newRiftd(t)
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[think]]", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var deltas strings.Builder
	var order []protocol.EventType
	for _, e := range r.events(task.ID) {
		switch e.Type {
		case protocol.EventThinkingDelta:
			deltas.WriteString(e.Text)
			if len(order) == 0 || order[len(order)-1] != e.Type {
				order = append(order, e.Type)
			}
		case protocol.EventThinking, protocol.EventAssistantText:
			order = append(order, e.Type)
		}
	}
	whole := lastOf(r.events(task.ID), protocol.EventThinking).Text
	// Of the pieces only the first is sent again: the whole thought follows (decision 0135).
	first := deltas.String()
	if fmt.Sprint(order) != "[thinking_delta thinking assistant_text]" || first == "" || first == whole || !strings.HasPrefix(whole, first) {
		t.Fatalf("order %v, deltas %q, thinking %q", order, first, whole)
	}
}

// TestNewTaskInWorktree: a new task gets its own worktree from a chosen branch, runs the project's init script there,
// shows its files, and archiving it can delete the worktree while an unmerged branch stays.
func TestNewTaskInWorktree(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git(workdir, "init", "-q", "-b", "main")
	git(workdir, "commit", "-q", "--allow-empty", "-m", "init")
	git(workdir, "switch", "-q", "-c", "dev")
	if err := os.WriteFile(filepath.Join(workdir, "dev.txt"), []byte("dev"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(workdir, "add", "dev.txt")
	git(workdir, "commit", "-q", "-m", "dev")
	git(workdir, "switch", "-q", "main")
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	if code := r.do("PUT", "/v1/projects", protocol.UpdateProjectRequest{Path: workdir, InitScript: "pwd > ran"}, nil); code != 200 {
		t.Fatalf("set init script: %d", code)
	}

	var opts protocol.WorktreeOptions
	if code := r.do("GET", "/v1/worktree-options?workdir="+url.QueryEscape(workdir), nil, &opts); code != 200 || !opts.OK ||
		opts.Current != "main" || strings.Join(opts.Branches, " ") != "dev main" {
		t.Fatalf("worktree options: %d %+v", code, opts)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "一", ClientMsgID: "c1",
		Worktree: &protocol.NewWorktree{Branch: "rift/n", Base: "dev"}}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	root := filepath.Join(r.home(), "Rift", "worktrees") + string(filepath.Separator)
	if !strings.HasPrefix(task.Workdir, root) || task.WorktreeOf != workdir || task.Branch != "rift/n" {
		t.Fatalf("task %+v", task)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if b, err := os.ReadFile(filepath.Join(task.Workdir, "ran")); err != nil || !strings.HasSuffix(strings.TrimSpace(string(b)), "rift-n") {
		t.Fatalf("init script ran in %q %v", b, err)
	}
	var list protocol.DirListing
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/files", nil, &list); code != 200 {
		t.Fatalf("files: %d", code)
	}
	names := []string{}
	for _, e := range list.Entries {
		names = append(names, e.Name)
	}
	if !slices.Contains(names, "dev.txt") {
		t.Fatalf("file panel shows %v, want the dev branch's files", names)
	}

	var st protocol.WorktreeStatus
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/worktree-status", nil, &st); code != 200 || !st.Exists || !st.BranchMerged {
		t.Fatalf("worktree status: %d %+v", code, st)
	}
	var archived protocol.Task
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/archive", protocol.ArchiveTaskRequest{DeleteWorktree: true}, &archived); code != 200 || !archived.Archived {
		t.Fatalf("archive: %d %+v", code, archived)
	}
	if _, err := os.Stat(task.Workdir); !os.IsNotExist(err) {
		t.Fatalf("worktree kept: %v", err)
	}
	// Nothing was committed on top of dev, so the branch goes as well (decision 0138).
	left := exec.Command("git", "rev-parse", "--verify", "--quiet", "refs/heads/rift/n")
	left.Dir = workdir
	if left.Run() == nil {
		t.Fatal("an untouched branch was kept")
	}
	var er protocol.ErrorResponse
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/files", nil, &er); code == 200 {
		t.Fatalf("files after the worktree was deleted: %d", code)
	}
}

func TestProjectGroupIsDownloadedAndEachTaskGetsItsOwnCheckouts(t *testing.T) {
	r := newRiftd(t)
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	var urls []string
	for _, n := range []string{"api", "web"} {
		dir := filepath.Join(r.home(), "origins", n)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		git(dir, "init", "-q", "-b", "main")
		git(dir, "commit", "-q", "--allow-empty", "-m", "init")
		urls = append(urls, "file://"+dir)
	}
	git(filepath.Join(r.home(), "origins", "web"), "branch", "dev")

	var p protocol.Project
	if code := r.do("POST", "/v1/project-repos", protocol.AddReposRequest{Name: "team", URLs: urls, DefaultBranch: "dev"}, &p); code != 200 || !p.MultiRepo {
		t.Fatalf("new group: %d %+v", code, p)
	}
	if want, err := filepath.EvalSymlinks(filepath.Join(r.home(), "Rift", "projects", "team")); err != nil || p.Path != want {
		t.Fatalf("group in %s, want %s %v", p.Path, want, err)
	}
	ready := func() bool {
		var list []protocol.Project
		if code := r.do("GET", "/v1/projects", nil, &list); code != 200 || len(list) != 1 {
			t.Fatalf("projects: %d %+v", code, list)
		}
		for _, repo := range list[0].Repos {
			if repo.State == protocol.RepoFailed {
				t.Fatalf("download: %+v", repo)
			}
			if repo.State != protocol.RepoReady {
				return false
			}
		}
		return len(list[0].Repos) == 2
	}
	for end := time.Now().Add(30 * time.Second); !ready(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still downloading")
		}
	}
	if err := os.WriteFile(filepath.Join(p.Path, "agent.md"), []byte("规范"), 0o600); err != nil {
		t.Fatal(err)
	}
	var opts protocol.WorktreeOptions
	if code := r.do("GET", "/v1/worktree-options?workdir="+url.QueryEscape(p.Path), nil, &opts); code != 200 || !opts.OK || len(opts.Repos) != 2 ||
		opts.Repos[0].Base != "origin/main" || !opts.Repos[0].NoDefault || opts.Repos[1].Base != "origin/dev" {
		t.Fatalf("options: %d %+v", code, opts)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: p.Path, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "一", ClientMsgID: "g1", Worktree: &protocol.NewWorktree{Branch: "rift/g"}}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	for _, n := range []string{"api/.git", "web/.git", "agent.md"} {
		if _, err := os.Stat(filepath.Join(task.Workdir, n)); err != nil {
			t.Fatalf("the task's folder: %v", err)
		}
	}
	var g protocol.TaskGit
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/git", nil, &g); code != 200 || len(g.Repos) != 2 || g.Repos[1].Branch != "rift/g" {
		t.Fatalf("git: %d %+v", code, g)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/archive", protocol.ArchiveTaskRequest{DeleteWorktree: true}, nil); code != 200 {
		t.Fatalf("archive: %d", code)
	}
	if _, err := os.Stat(task.Workdir); !os.IsNotExist(err) {
		t.Fatalf("the task's folder was kept: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(p.Path, "agent.md")); err != nil || string(b) != "规范" {
		t.Fatalf("the group's own file: %q %v", b, err)
	}
}

// TestRewindAcrossRestart: after a restart riftd starts Claude again to put the files back, and the next message
// continues the conversation from before the message it went back to.
func TestRewindAcrossRestart(t *testing.T) {
	r := newRiftd(t)
	workdir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAuto, Prompt: "[[edit a.txt one]]", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[edit a.txt two]]", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var second int64
	for _, ev := range r.events(task.ID) {
		if ev.Type == protocol.EventUserMessage {
			second = ev.Seq
		}
	}
	r.kill()
	r.start()

	var opts protocol.RewindOptions
	if code := r.do("GET", fmt.Sprintf("/v1/tasks/%s/rewind-options?at_seq=%d", task.ID, second), nil, &opts); code != 200 ||
		!opts.CodeOK || !opts.ConversationOK || len(opts.Files) != 1 || opts.Files[0] != "a.txt" {
		t.Fatalf("options: %d %+v", code, opts)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/rewind", protocol.RewindRequest{AtSeq: second, Conversation: true, Code: true}, nil); code != 200 {
		t.Fatalf("rewind: %d", code)
	}
	if b, err := os.ReadFile(filepath.Join(workdir, "a.txt")); err != nil || string(b) != "one" {
		t.Fatalf("a.txt = %q %v", b, err)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "[[history]]", ClientMsgID: "m2"}, nil); code != 202 {
		t.Fatalf("send: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	var reply string
	for _, ev := range r.events(task.ID) {
		if ev.Type == protocol.EventAssistantText {
			reply = ev.Text
		}
	}
	if reply != "历史：[[edit a.txt one]]" {
		t.Fatalf("after rewind the agent remembers %q", reply)
	}
}
