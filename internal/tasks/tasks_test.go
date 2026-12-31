package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/envrun"
	"rift/internal/protocol"
	"rift/internal/store"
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
	// Set when the tests themselves run in a task of Rift; the agents they start would inherit it.
	os.Unsetenv(envrun.TaskFileEnv)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type env struct {
	m       *Manager
	st      *store.Store
	wd      *workdirs.List
	workdir string
	opt     Options
	// clock is what the tasks take for the time, nil for the real one.
	clock *atomic.Pointer[func() time.Time]
}

// setNow has the manager there is now take the time from now.
func (e *env) setNow(now func() time.Time) { e.clock.Store(&now) }

func setup(t *testing.T, adapters ...agent.Adapter) *env {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	workdir := filepath.Join(home, "proj")
	if err := os.Mkdir(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), filepath.Join(home, "riftd.db"))
	if err != nil {
		t.Fatal(err)
	}
	wd, err := workdirs.Open(filepath.Join(home, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wd.Add(workdir); err != nil {
		t.Fatal(err)
	}
	if len(adapters) == 0 {
		adapters = []agent.Adapter{&claude.Adapter{Bin: fakeBin}}
	}
	clock := &atomic.Pointer[func() time.Time]{}
	now := func() time.Time {
		if f := clock.Load(); f != nil {
			return (*f)()
		}
		return time.Now()
	}
	e := &env{st: st, wd: wd, workdir: workdir, clock: clock, opt: Options{Now: now, Store: st, Workdirs: wd, Adapters: adapters, DataDir: home, IdleTimeout: time.Minute, InterruptGrace: 300 * time.Millisecond}}
	e.m = e.newManager(t)
	t.Cleanup(func() { e.m.Close(); st.Close() })
	return e
}

func (e *env) newManager(t *testing.T) *Manager {
	t.Helper()
	e.clock.Store(nil)
	m, err := New(context.Background(), e.opt)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

var msgN int

func (e *env) create(t *testing.T, mode protocol.PermissionMode, prompt string) protocol.Task {
	t.Helper()
	msgN++
	task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: mode, Prompt: prompt, ClientMsgID: fmt.Sprint("c", msgN)})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func (e *env) send(t *testing.T, id, text string) {
	t.Helper()
	msgN++
	if _, err := e.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint("m", msgN)}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) wait(t *testing.T, id string, want protocol.TaskStatus) protocol.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		task, err := e.m.Task(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status == want {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("status %s, want %s; events %v", task.Status, want, e.types(t, id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// events is the task's whole log but for raw output; clients get less of it (decision 0135).
func (e *env) events(t *testing.T, id string) []protocol.Event {
	t.Helper()
	evs, err := e.st.Events(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(evs, func(ev protocol.Event) bool { return ev.Type == protocol.EventRaw })
}

func (e *env) types(t *testing.T, id string) []string {
	var out []string
	for _, ev := range e.events(t, id) {
		s := string(ev.Type)
		if ev.Type == protocol.EventStatus {
			s += ":" + string(ev.Status)
		}
		out = append(out, s)
	}
	return out
}

func find(evs []protocol.Event, typ protocol.EventType) []protocol.Event {
	var out []protocol.Event
	for _, ev := range evs {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

func waitingRequest(t *testing.T, e *env, id string) string {
	t.Helper()
	e.wait(t, id, protocol.TaskWaiting)
	reqs := find(e.events(t, id), protocol.EventPermissionRequest)
	if len(reqs) == 0 {
		t.Fatal("no permission request")
	}
	return reqs[len(reqs)-1].RequestID
}

func TestAskThenAllowAndSecondAnswerConflicts(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "[[bash go test ./...]]")
	rid := waitingRequest(t, e, task.ID)

	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "hi", ClientMsgID: "x"}); !errors.Is(err, ErrWaiting) {
		t.Fatalf("send while waiting: %v", err)
	}
	resp, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow})
	if err != nil || resp.Decision != protocol.DecisionAllow {
		t.Fatalf("respond: %+v %v", resp, err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)

	var re *ResolvedError
	_, err = e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny})
	if !errors.As(err, &re) || re.Resp.Decision != protocol.DecisionAllow || re.Resp.Reason != protocol.ResolvedByUser {
		t.Fatalf("second answer: %v", err)
	}
	if _, err := e.m.Respond(ctx, task.ID, "nope", protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown request: %v", err)
	}
	if _, err := e.m.Respond(ctx, "t_nope", rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}
	results := find(e.events(t, task.ID), protocol.EventToolResult)
	if len(results) != 1 || !strings.Contains(results[0].Text, "ok: go test ./...") {
		t.Fatalf("tool results %+v", results)
	}
	evs := e.events(t, task.ID)
	for i, ev := range evs {
		if ev.Seq != int64(i+1) || ev.TaskID != task.ID {
			t.Fatalf("event %d: %+v", i, ev)
		}
	}
}

func TestDenyIsPassedToAgent(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash rm -rf build]]")
	rid := waitingRequest(t, e, task.ID)
	if req := find(e.events(t, task.ID), protocol.EventPermissionRequest); len(req) != 1 || req[0].Auto {
		t.Fatalf("requests %+v", req)
	}
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "别删"}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	results := find(e.events(t, task.ID), protocol.EventToolResult)
	if len(results) != 1 || !results[0].IsError {
		t.Fatalf("tool results %+v", results)
	}
}

func TestPolicyOutcomes(t *testing.T) {
	cases := []struct {
		name   string
		mode   protocol.PermissionMode
		prompt func(workdir string) string
		want   protocol.Decision
	}{
		{"read inside is allowed in auto", protocol.PermissionAuto, func(w string) string { return "[[read " + w + "/a.go]]" }, protocol.DecisionAllow},
		{"bash is allowed in all", protocol.PermissionAll, func(string) string { return "[[bash make]]" }, protocol.DecisionAllow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t)
			task := e.create(t, tc.mode, tc.prompt(e.workdir))
			e.wait(t, task.ID, protocol.TaskIdle)
			res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
			if len(res) != 1 || res[0].Decision != tc.want || res[0].Reason != protocol.ResolvedByPolicy {
				t.Fatalf("resolved %+v", res)
			}
			if slices.Contains(e.types(t, task.ID), "status:waiting") {
				t.Fatal("asked the user")
			}
			if req := find(e.events(t, task.ID), protocol.EventPermissionRequest); len(req) != 1 || !req[0].Auto {
				t.Fatalf("requests %+v", req)
			}
		})
	}
}

func TestAlwaysAllowPrefix(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "[[bash go test ./a]]")
	rid := waitingRequest(t, e, task.ID)
	for _, bad := range []string{"rm", "go build"} {
		var ue *UserError
		if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: bad}); !errors.As(err, &ue) {
			t.Fatalf("prefix %q: %v", bad, err)
		}
	}
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: "go test"}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[bash go test ./b]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if len(res) != 2 || res[1].Reason != protocol.ResolvedByPolicy || res[1].Decision != protocol.DecisionAllow {
		t.Fatalf("resolved %+v", res)
	}
	e.send(t, task.ID, "[[bash go test ./c; rm -rf /]]")
	waitingRequest(t, e, task.ID)
}

func TestInterruptWhileWaiting(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "[[bash make deploy]]")
	rid := waitingRequest(t, e, task.ID)
	if err := e.m.Interrupt(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskInterrupted)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Reason != protocol.ResolvedByInterrupt || res[0].Decision != protocol.DecisionDeny {
		t.Fatalf("resolved %+v", res)
	}
	var re *ResolvedError
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.As(err, &re) || re.Resp.Reason != protocol.ResolvedByInterrupt {
		t.Fatalf("respond after interrupt: %v", err)
	}
	if err := e.m.Interrupt(ctx, task.ID); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("second interrupt: %v", err)
	}
	e.send(t, task.ID, "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestInterruptStreamingTurn(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[slow]]")
	deadline := time.Now().Add(5 * time.Second)
	for len(find(e.events(t, task.ID), protocol.EventTextDelta)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no streaming text")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := e.m.Interrupt(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskInterrupted)
}

func TestCancelledPermission(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[cancelperm]]")
	if got := e.wait(t, task.ID, protocol.TaskError); got.LastError == "" {
		t.Fatal("error without a reason")
	}
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Reason != protocol.ResolvedByCancel {
		t.Fatalf("resolved %+v", res)
	}
	var re *ResolvedError
	if _, err := e.m.Respond(context.Background(), task.ID, res[0].RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.As(err, &re) {
		t.Fatalf("respond after cancel: %v", err)
	}
}

func TestCrashThenResume(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "记住 42")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[crash]]")
	got := e.wait(t, task.ID, protocol.TaskError)
	if !strings.Contains(got.LastError, "退出码 3") {
		t.Fatalf("last error %q", got.LastError)
	}
	e.send(t, task.ID, "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	texts := find(e.events(t, task.ID), protocol.EventAssistantText)
	if last := texts[len(texts)-1].Text; !strings.Contains(last, "记住 42") {
		t.Fatalf("resumed reply %q", last)
	}
}

func TestIdleProcessIsReapedAndResumed(t *testing.T) {
	e := setup(t)
	e.m.Close()
	e.opt.IdleTimeout = 100 * time.Millisecond
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "记住 42")
	e.wait(t, task.ID, protocol.TaskIdle)
	deadline := time.Now().Add(5 * time.Second)
	for {
		tk, _ := e.m.get(task.ID)
		tk.mu.Lock()
		gone := tk.sess == nil
		tk.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("idle process not reaped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got, _ := e.m.Task(context.Background(), task.ID); got.Status != protocol.TaskIdle {
		t.Fatalf("status after reap %s", got.Status)
	}
	e.send(t, task.ID, "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	texts := find(e.events(t, task.ID), protocol.EventAssistantText)
	if last := texts[len(texts)-1].Text; !strings.Contains(last, "记住 42") {
		t.Fatalf("resumed reply %q", last)
	}
	argv, _ := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".fakeclaude", "argv.log"))
	if !strings.Contains(string(argv), "--resume "+task.AgentSessionID) {
		t.Fatalf("argv log:\n%s", argv)
	}
}

func TestLoggedOutBecomesError(t *testing.T) {
	e := setup(t)
	t.Setenv("FAKE_CLAUDE_LOGGED_OUT", "1")
	task := e.create(t, protocol.PermissionAsk, "hi")
	got := e.wait(t, task.ID, protocol.TaskError)
	if !strings.Contains(got.LastError, "未登录") {
		t.Fatalf("last error %q", got.LastError)
	}
}

func TestDuplicateClientMessages(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	req := protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "same"}
	task, err := e.m.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Create(ctx, req); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("second create: %v", err)
	}
	// The first took its files and its branch: that they are gone is not what is wrong.
	req.AttachmentIDs = []string{"a_taken"}
	if _, err := e.m.Create(ctx, req); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("with files that are taken: %v", err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	for range 2 {
		if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "again", ClientMsgID: "m-same"}); err != nil {
			t.Fatal(err)
		}
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if n := len(find(e.events(t, task.ID), protocol.EventUserMessage)); n != 2 {
		t.Fatalf("%d user messages, want 2", n)
	}
	tasks, _ := e.m.Tasks(ctx)
	if len(tasks) != 1 {
		t.Fatalf("%d tasks", len(tasks))
	}
}

func TestCreateRejects(t *testing.T) {
	e := setup(t)
	outside := t.TempDir()
	file := filepath.Join(e.workdir, "f")
	os.WriteFile(file, nil, 0o600)
	missing := &claude.Adapter{Bin: "rift-no-such-claude"}
	cases := []struct {
		name string
		mut  func(*protocol.CreateTaskRequest)
		m    *Manager
	}{
		{"outside allowlist", func(r *protocol.CreateTaskRequest) { r.Workdir = outside }, nil},
		{"not a directory", func(r *protocol.CreateTaskRequest) { r.Workdir = file }, nil},
		{"missing directory", func(r *protocol.CreateTaskRequest) { r.Workdir = filepath.Join(e.workdir, "nope") }, nil},
		{"dotdot escape", func(r *protocol.CreateTaskRequest) { r.Workdir = e.workdir + "/../" + filepath.Base(outside) }, nil},
		{"unknown agent", func(r *protocol.CreateTaskRequest) { r.Agent = "gpt" }, nil},
		{"empty prompt", func(r *protocol.CreateTaskRequest) { r.Prompt = "  " }, nil},
		{"bad mode", func(r *protocol.CreateTaskRequest) { r.PermissionMode = "yolo" }, nil},
		{"no client id", func(r *protocol.CreateTaskRequest) { r.ClientMsgID = "" }, nil},
		{"claude not installed", func(*protocol.CreateTaskRequest) {}, func() *Manager {
			o := e.opt
			o.Adapters = []agent.Adapter{missing}
			m, _ := New(context.Background(), o)
			return m
		}()},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: fmt.Sprint("r", i)}
			tc.mut(&req)
			m := e.m
			if tc.m != nil {
				m = tc.m
			}
			var ue *UserError
			if _, err := m.Create(context.Background(), req); !errors.As(err, &ue) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if tasks, _ := e.m.Tasks(context.Background()); len(tasks) != 0 {
		t.Fatalf("stored %d tasks", len(tasks))
	}
}

func TestRestartMarksUnfinishedTasksInterrupted(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	stuck := protocol.Task{ID: "t_old", Title: "old", Agent: protocol.AgentClaudeCode, Workdir: e.workdir, PermissionMode: protocol.PermissionAsk, Status: protocol.TaskWaiting, AgentSessionID: "s"}
	if _, err := e.st.CreateTask(ctx, stuck); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []protocol.Event{
		{TaskID: "t_old", Type: protocol.EventPermissionRequest, RequestID: "done", Tool: "Bash"},
		{TaskID: "t_old", Type: protocol.EventPermissionResolved, RequestID: "done", Decision: protocol.DecisionAllow, Reason: protocol.ResolvedByUser},
		{TaskID: "t_old", Type: protocol.EventPermissionRequest, RequestID: "open", Tool: "Bash"},
	} {
		if _, err := e.st.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	idle := stuck
	idle.ID, idle.Status = "t_idle", protocol.TaskIdle
	if _, err := e.st.CreateTask(ctx, idle); err != nil {
		t.Fatal(err)
	}
	m := e.newManager(t)
	got, err := m.Task(ctx, "t_old")
	if err != nil || got.Status != protocol.TaskInterrupted {
		t.Fatalf("old task %+v %v", got, err)
	}
	evs, _ := m.Events(ctx, "t_old", 0, 0)
	res := find(evs, protocol.EventPermissionResolved)
	if len(res) != 2 || res[1].RequestID != "open" || res[1].Reason != protocol.ResolvedByExpiry {
		t.Fatalf("resolved %+v", res)
	}
	if got, _ := m.Task(ctx, "t_idle"); got.Status != protocol.TaskIdle || got.LastSeq != 0 {
		t.Fatalf("idle task touched: %+v", got)
	}
}

func TestSubscribersSeeStoredEventsInOrder(t *testing.T) {
	e := setup(t)
	ch, cancel := e.m.Subscribe(1024)
	defer cancel()
	task := e.create(t, protocol.PermissionAsk, "hello")
	e.wait(t, task.ID, protocol.TaskIdle)
	var seen []protocol.Event
	sawTask := false
	for len(seen) < len(e.events(t, task.ID)) {
		select {
		case n := <-ch:
			if n.Task != nil {
				sawTask = true
			} else {
				seen = append(seen, *n.Event)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("saw %d events", len(seen))
		}
	}
	stored := e.events(t, task.ID)
	for i := range stored {
		if seen[i].Seq != stored[i].Seq || seen[i].Type != stored[i].Type {
			t.Fatalf("event %d: pushed %+v stored %+v", i, seen[i], stored[i])
		}
	}
	if !sawTask {
		t.Fatal("no task notice")
	}
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	e := setup(t)
	ch, cancel := e.m.Subscribe(1)
	defer cancel()
	task := e.create(t, protocol.PermissionAsk, "hello")
	e.wait(t, task.ID, protocol.TaskIdle)
	n := 0
	for range ch {
		n++
	}
	if n != 1 {
		t.Fatalf("received %d before drop", n)
	}
}

func TestSetPermissionMode(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	var ue *UserError
	if _, err := e.m.SetPermissionMode(ctx, task.ID, "yolo"); !errors.As(err, &ue) {
		t.Fatalf("bad mode: %v", err)
	}
	if _, err := e.m.SetPermissionMode(ctx, "t_nope", protocol.PermissionAll); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}
	got, err := e.m.SetPermissionMode(ctx, task.ID, protocol.PermissionAll)
	if err != nil || got.PermissionMode != protocol.PermissionAll {
		t.Fatalf("%+v %v", got, err)
	}
	e.send(t, task.ID, "[[bash make]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if slices.Contains(e.types(t, task.ID), "status:waiting") {
		t.Fatal("asked after switching to all")
	}
}

// Switching the mode also settles what is already waiting, except what only the user can answer (decision 0142).
func TestSwitchingModeSettlesPending(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "[[bash make]]")
	waitingRequest(t, e, task.ID)
	if _, err := e.m.SetPermissionMode(ctx, task.ID, protocol.PermissionAuto); err != nil {
		t.Fatal(err)
	}
	if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 0 {
		t.Fatalf("auto settled a command: %+v", res)
	}
	got, err := e.m.SetPermissionMode(ctx, task.ID, protocol.PermissionAll)
	if err != nil || got.Status != protocol.TaskRunning {
		t.Fatalf("after switching: %+v, %v", got, err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Decision != protocol.DecisionAllow || res[0].Reason != protocol.ResolvedByPolicy {
		t.Fatalf("resolved %+v", res)
	}

	asked := e.create(t, protocol.PermissionAsk, "[[ask]]")
	waitingRequest(t, e, asked.ID)
	if got, err := e.m.SetPermissionMode(ctx, asked.ID, protocol.PermissionAll); err != nil || got.Status != protocol.TaskWaiting {
		t.Fatalf("a question was answered for the user: %+v, %v", got, err)
	}
}

// stubAdapter starts sessions that ignore interrupts, to exercise the kill after InterruptGrace.
type stubAdapter struct{}

func (stubAdapter) Kind() protocol.AgentKind                  { return protocol.AgentClaudeCode }
func (stubAdapter) Detect(context.Context) protocol.AgentInfo { return protocol.AgentInfo{} }
func (stubAdapter) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
func (stubAdapter) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
}

type stubSession struct {
	events chan protocol.Event
	done   chan struct{}
	once   sync.Once
}

func (s *stubSession) Send(context.Context, agent.UserInput) error { return nil }
func (s *stubSession) Events() <-chan protocol.Event               { return s.events }
func (s *stubSession) Respond(context.Context, string, protocol.Decision, string, map[string]any) error {
	return nil
}
func (s *stubSession) Interrupt(context.Context) error { return nil }
func (s *stubSession) Done() <-chan struct{}           { return s.done }
func (s *stubSession) Close() error {
	s.once.Do(func() { close(s.events); close(s.done) })
	return nil
}

// goneAdapter's process is already gone when the first message is written, as when resuming a missing session.
type goneAdapter struct{ stubAdapter }

func (goneAdapter) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	return &goneSession{events: make(chan protocol.Event, 4), done: make(chan struct{})}, nil
}

type goneSession struct {
	events chan protocol.Event
	done   chan struct{}
	once   sync.Once
}

func (s *goneSession) Send(context.Context, agent.UserInput) error {
	s.once.Do(func() {
		s.events <- protocol.Event{Type: protocol.EventError, Text: "Claude Code 意外退出（退出码 1）"}
		close(s.events)
		close(s.done)
	})
	return agent.ErrClosed
}
func (s *goneSession) Events() <-chan protocol.Event { return s.events }
func (s *goneSession) Respond(context.Context, string, protocol.Decision, string, map[string]any) error {
	return nil
}
func (s *goneSession) Interrupt(context.Context) error { return nil }
func (s *goneSession) Done() <-chan struct{}           { return s.done }
func (s *goneSession) Close() error {
	s.once.Do(func() { close(s.events); close(s.done) })
	return nil
}

func TestSendWhenAgentGoneBeforeTheWriteEndsAsTaskError(t *testing.T) {
	e := setup(t, goneAdapter{})
	ctx := context.Background()
	task, err := e.st.CreateTask(ctx, protocol.Task{ID: "t_gone", Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		Status: protocol.TaskIdle, PermissionMode: protocol.PermissionAsk, Title: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "hi", ClientMsgID: "m-gone-send"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := e.wait(t, task.ID, protocol.TaskError); !strings.Contains(got.LastError, "退出码 1") {
		t.Fatalf("LastError = %q", got.LastError)
	}
}

func TestInterruptKillsAgentThatKeepsRunning(t *testing.T) {
	e := setup(t, stubAdapter{})
	task := e.create(t, protocol.PermissionAsk, "hi")
	start := time.Now()
	if err := e.m.Interrupt(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskInterrupted)
	if d := time.Since(start); d < 250*time.Millisecond {
		t.Fatalf("killed after %v, before the grace period", d)
	}
}

func TestSetTitle(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	ch, cancel := e.m.Subscribe(16)
	defer cancel()

	var ue *UserError
	for _, bad := range []struct{ in, msg string }{
		{"   \n\t", "不能为空"},
		{strings.Repeat("名", 101), "100"},
	} {
		if _, err := e.m.SetTitle(ctx, task.ID, bad.in); !errors.As(err, &ue) || !strings.Contains(ue.Msg, bad.msg) {
			t.Fatalf("SetTitle(%q): %v", bad.in, err)
		}
	}
	if _, err := e.m.SetTitle(ctx, "t_nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}

	long := strings.Repeat("名", 100)
	got, err := e.m.SetTitle(ctx, task.ID, "  "+long+"  ")
	if err != nil || got.Title != long {
		t.Fatalf("%+v %v", got, err)
	}
	evs := find(e.events(t, task.ID), protocol.EventTitle)
	if len(evs) != 1 || evs[0].Text != long || evs[0].Seq != got.LastSeq {
		t.Fatalf("title events %+v, last_seq %d", evs, got.LastSeq)
	}
	var sawEvent, sawTask bool
	for !sawEvent || !sawTask {
		select {
		case n := <-ch:
			sawEvent = sawEvent || (n.Event != nil && n.Event.Type == protocol.EventTitle)
			sawTask = sawTask || (n.Task != nil && n.Task.Title == long)
		case <-time.After(2 * time.Second):
			t.Fatalf("broadcast event=%v task=%v", sawEvent, sawTask)
		}
	}

	e.send(t, task.ID, "再来一句")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.m.Close()
	e.m = e.newManager(t)
	if after, _ := e.m.Task(ctx, task.ID); after.Title != long {
		t.Fatalf("after restart title %q", after.Title)
	}
}

// probes counts how many throwaway CLIs the commands lookup has started.
func (e *env) probes(t *testing.T) int {
	t.Helper()
	home, _ := os.UserHomeDir()
	b, _ := os.ReadFile(filepath.Join(home, ".fakeclaude", "argv.log"))
	return strings.Count(string(b), "\n")
}

func TestCommandsAreCachedPerWorkdir(t *testing.T) {
	e := setup(t)
	now := time.Now()
	e.setNow(func() time.Time { return now })
	ctx := context.Background()
	got, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir)
	if err != nil || len(got) != 4 || got[0].Name != "compact" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil || e.probes(t) != 1 {
		t.Fatalf("second call: %v, probes %d", err, e.probes(t))
	}
	other := filepath.Join(e.workdir, "sub")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, other); err != nil || e.probes(t) != 2 {
		t.Fatalf("other dir: %v, probes %d", err, e.probes(t))
	}
	// An expired menu still answers at once; a fresh one is probed in the background for the next "/".
	now = now.Add(5*time.Minute + time.Second)
	t.Setenv("FAKE_CLAUDE_INIT", "slow")
	began := time.Now()
	if got, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil || len(got) != 4 || time.Since(began) > 500*time.Millisecond {
		t.Fatalf("after expiry: %+v %v in %v", got, err, time.Since(began))
	}
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, e.workdir); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for e.probes(t) != 3 {
		if time.Now().After(deadline) {
			t.Fatalf("background probes %d, want 3", e.probes(t))
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.m.Close()
	if e.probes(t) != 3 {
		t.Fatalf("probes %d after the refresh, want 3", e.probes(t))
	}
}

// Menus asked for together while none is cached share one probe.
func TestCommandsProbeOnceForConcurrentCalls(t *testing.T) {
	e := setup(t)
	t.Setenv("FAKE_CLAUDE_INIT", "slow")
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Go(func() {
			got, err := e.m.Commands(context.Background(), protocol.AgentClaudeCode, e.workdir)
			if err == nil && len(got) != 4 {
				err = fmt.Errorf("got %+v", got)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if e.probes(t) != 1 {
		t.Fatalf("probes %d, want 1", e.probes(t))
	}
}

func TestCommandsFailures(t *testing.T) {
	cases := []struct {
		name    string
		init    string
		dir     func(e *env) string
		agent   protocol.AgentKind
		user    bool
		unavail bool
	}{
		{name: "outside the whitelist", dir: func(e *env) string { return filepath.Dir(e.workdir) }, user: true},
		{name: "missing dir", dir: func(e *env) string { return filepath.Join(e.workdir, "nope") }, user: true},
		{name: "relative dir", dir: func(e *env) string { return "proj" }, user: true},
		{name: "unknown agent", agent: "gpt", user: true},
		{name: "claude errors", init: "error", unavail: true},
		{name: "claude hangs", init: "hang", unavail: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			t.Setenv("FAKE_CLAUDE_INIT", c.init)
			e.m.commandsTimeout = 300 * time.Millisecond
			dir, kind := e.workdir, protocol.AgentClaudeCode
			if c.dir != nil {
				dir = c.dir(e)
			}
			if c.agent != "" {
				kind = c.agent
			}
			began := time.Now()
			_, err := e.m.Commands(context.Background(), kind, dir)
			var ue *UserError
			if c.user != errors.As(err, &ue) || c.unavail != errors.Is(err, ErrCommandsUnavailable) {
				t.Fatalf("err %v", err)
			}
			if time.Since(began) > 3*time.Second {
				t.Fatalf("took %v", time.Since(began))
			}
			if c.unavail {
				// Failures are not cached, so the next keystroke tries again.
				t.Setenv("FAKE_CLAUDE_INIT", "")
				if got, err := e.m.Commands(context.Background(), kind, dir); err != nil || len(got) != 4 {
					t.Fatalf("retry: %+v %v", got, err)
				}
			}
		})
	}
}

func TestCommandsUnsupportedEngineIsEmpty(t *testing.T) {
	e := setup(t, stubAdapter{})
	got, err := e.m.Commands(context.Background(), protocol.AgentClaudeCode, e.workdir)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("%#v %v", got, err)
	}
}

// waitEvent waits until the task log has an event matching ok and returns it.
func (e *env) waitEvent(t *testing.T, id string, what string, ok func(protocol.Event) bool) protocol.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		for _, ev := range e.events(t, id) {
			if ok(ev) {
				return ev
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s; events %v", what, e.types(t, id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isType(typ protocol.EventType) func(protocol.Event) bool {
	return func(ev protocol.Event) bool { return ev.Type == typ }
}

func finished(status protocol.StepStatus) func(protocol.Event) bool {
	return func(ev protocol.Event) bool { return ev.Type == protocol.EventTaskFinished && ev.StepStatus == status }
}

func TestStopStep(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	if err := e.m.StopStep(ctx, task.ID, "toolu_missing"); !errors.Is(err, ErrStepNotFound) {
		t.Fatalf("stop unknown step = %v", err)
	}
	if err := e.m.StopStep(ctx, "t_missing", started.ToolUseID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stop in unknown task = %v", err)
	}
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	fin := e.waitEvent(t, task.ID, "task_finished", finished(protocol.StepStopped))
	if fin.ToolUseID != started.ToolUseID || fin.AgentTaskID != started.AgentTaskID {
		t.Fatalf("finished %+v for %+v", fin, started)
	}
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); !errors.Is(err, ErrStepFinished) {
		t.Fatalf("stop finished step = %v", err)
	}
	if err := e.m.BackgroundStep(ctx, task.ID, started.ToolUseID); !errors.Is(err, ErrStepFinished) {
		t.Fatalf("background finished step = %v", err)
	}
}

func TestBackgroundStepOutlivesTheTurn(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[longtask agent 800]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	if err := e.m.BackgroundStep(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	bg := e.waitEvent(t, task.ID, "task_started in background", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventTaskStarted && ev.Background
	})
	if bg.ToolUseID != started.ToolUseID || bg.AgentTaskID != started.AgentTaskID {
		t.Fatalf("background event %+v for %+v", bg, started)
	}
	if err := e.m.BackgroundStep(ctx, task.ID, started.ToolUseID); err == nil || !strings.Contains(err.Error(), "已经在后台") {
		t.Fatalf("background twice = %v", err)
	}
	e.waitEvent(t, task.ID, "task_finished", finished(protocol.StepCompleted))
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); !errors.Is(err, ErrStepFinished) {
		t.Fatalf("stop after it finished = %v", err)
	}
}

func TestStepMovedToBackgroundByAgent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 autobg]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	e.wait(t, task.ID, protocol.TaskIdle)
	bg := e.waitEvent(t, task.ID, "task_started in background", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventTaskStarted && ev.Background
	})
	if bg.ToolUseID != started.ToolUseID || bg.AgentTaskID != started.AgentTaskID {
		t.Fatalf("background event %+v for %+v", bg, started)
	}
	if err := e.m.BackgroundStep(ctx, task.ID, started.ToolUseID); err == nil || !strings.Contains(err.Error(), "已经在后台") {
		t.Fatalf("background a step the agent already moved = %v", err)
	}
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatalf("stop a step the agent moved to the background: %v", err)
	}
	e.waitEvent(t, task.ID, "task_finished", finished(protocol.StepStopped))
	n := 0
	for _, ev := range e.events(t, task.ID) {
		if ev.Type == protocol.EventTaskStarted && ev.Background {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d task_started events in the background, want 1", n)
	}
}

func TestStopStepStartedInBackground(t *testing.T) {
	e := setup(t)
	e.opt.IdleTimeout = 100 * time.Millisecond
	e.m.Close()
	e.m = e.newManager(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 bg]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	e.wait(t, task.ID, protocol.TaskIdle)
	// The idle reaper must leave a process alone while one of its steps still runs in the background.
	time.Sleep(400 * time.Millisecond)
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatalf("stop after the turn and the idle timeout: %v", err)
	}
	e.waitEvent(t, task.ID, "task_finished", finished(protocol.StepStopped))
}

func TestBackgroundStepEndsWithTheProcess(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 bg]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[crash]]")
	fin := e.waitEvent(t, task.ID, "task_finished", finished(protocol.StepStopped))
	if fin.ToolUseID != started.ToolUseID {
		t.Fatalf("finished %+v", fin)
	}
	if err := e.m.StopStep(context.Background(), task.ID, started.ToolUseID); !errors.Is(err, ErrStepFinished) {
		t.Fatalf("stop after the process exited = %v", err)
	}
}

func TestStepControlRefusedByAgent(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 nocontrol]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	var re *agent.RefusedError
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); !errors.As(err, &re) || !strings.Contains(re.Msg, "not supported") {
		t.Fatalf("stop = %v", err)
	}
	if err := e.m.BackgroundStep(ctx, task.ID, started.ToolUseID); !errors.As(err, &re) || !strings.Contains(re.Msg, "not supported") {
		t.Fatalf("background = %v", err)
	}
}

func TestStepControlUnsupportedAgent(t *testing.T) {
	e := setup(t, stubAdapter{})
	task := e.create(t, protocol.PermissionAsk, "hi")
	var ue *UserError
	if err := e.m.StopStep(context.Background(), task.ID, "toolu_1"); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "不支持") {
		t.Fatalf("stop = %v", err)
	}
	if err := e.m.BackgroundStep(context.Background(), task.ID, "toolu_1"); !errors.As(err, &ue) {
		t.Fatalf("background = %v", err)
	}
}

func TestAskUserQuestionWaitsAndAnswersReachClaude(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[ask]]")
	rid := waitingRequest(t, e, task.ID)
	allow := func(a map[string]any) error {
		_, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, Answers: a})
		return err
	}
	both := func(db, feat any) map[string]any {
		return map[string]any{"用哪种数据库？": db, "要哪些功能？": feat}
	}
	for name, bad := range map[string]map[string]any{
		"no answers":           nil,
		"unknown question":     {"用哪种数据库？": "SQLite", "要哪些功能？": "登录", "颜色？": "红"},
		"list for single":      both([]any{"SQLite", "Postgres"}, "登录"),
		"missing a question":   {"用哪种数据库？": "SQLite"},
		"empty answer":         both("", "登录"),
		"too long":             both(strings.Repeat("长", 2001), "登录"),
		"not text":             both(3, "登录"),
		"empty list for multi": both("SQLite", []any{}),
	} {
		var ue *UserError
		if err := allow(bad); !errors.As(err, &ue) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if err := allow(both("我自己写一个", []any{"登录", "导出"})); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	evs := e.events(t, task.ID)
	if res := find(evs, protocol.EventToolResult); len(res) != 1 || res[0].IsError ||
		!strings.Contains(res[0].Text, `"用哪种数据库？"="我自己写一个", "要哪些功能？"="登录, 导出"`) {
		t.Fatalf("tool results %+v", res)
	}
	res := find(evs, protocol.EventPermissionResolved)
	if len(res) != 1 || res[0].Reason != protocol.ResolvedByUser || res[0].Answers["用哪种数据库？"] != "我自己写一个" {
		t.Fatalf("resolved %+v", res)
	}
}

func TestSkippingQuestionsDeniesWithReason(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAuto, "[[ask]]")
	rid := waitingRequest(t, e, task.ID)
	const why = "用户没有回答这些问题，请按你的判断继续"
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: why}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	evs := e.events(t, task.ID)
	if res := find(evs, protocol.EventToolResult); len(res) != 1 || !res[0].IsError || res[0].Text != why {
		t.Fatalf("tool results %+v", res)
	}
	if res := find(evs, protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != protocol.DecisionDeny || res[0].Text != why {
		t.Fatalf("resolved %+v", res)
	}
}

func TestAnswersOnlyForQuestions(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash make]]")
	rid := waitingRequest(t, e, task.ID)
	var ue *UserError
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow,
		Answers: map[string]any{"x": "y"}}); !errors.As(err, &ue) {
		t.Fatalf("answers on bash: %v", err)
	}
}

func TestPlanWaitsThenReviseAndApprove(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[plan]]")
	rid := waitingRequest(t, e, task.ID)
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "加上回滚步骤"}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	says := find(e.events(t, task.ID), protocol.EventAssistantText)
	if len(says) == 0 || !strings.Contains(says[len(says)-1].Text, "加上回滚步骤") {
		t.Fatalf("revise: %+v", says)
	}
	e.send(t, task.ID, "[[plan]]")
	rid = waitingRequest(t, e, task.ID)
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	says = find(e.events(t, task.ID), protocol.EventAssistantText)
	if says[len(says)-1].Text != "开始按计划做" {
		t.Fatalf("approve: %+v", says)
	}
}

// A request that never became a task must not keep its client_msg_id, or a retry is mistaken for a duplicate.
// unfinishedAdapter stands for an engine riftd knows but cannot run tasks with yet.
type unfinishedAdapter struct{ stubAdapter }

func (unfinishedAdapter) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	return nil, agent.ErrNotImplemented
}

func TestFailedCreateCanBeRetried(t *testing.T) {
	for _, tc := range []struct {
		name string
		ad   agent.Adapter
		want string
	}{
		{"agent that cannot start tasks", unfinishedAdapter{}, "还不能用来创建任务"},
		{"agent that fails to start", &claude.Adapter{Bin: "rift-no-such-claude"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setup(t)
			ctx := context.Background()
			o := e.opt
			o.Adapters = []agent.Adapter{tc.ad}
			broken, err := New(ctx, o)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(broken.Close)
			req := protocol.CreateTaskRequest{Workdir: e.workdir, Agent: tc.ad.Kind(), PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "retry-me"}
			var ue *UserError
			if _, err := broken.Create(ctx, req); !errors.As(err, &ue) || !strings.Contains(ue.Msg, tc.want) {
				t.Fatalf("create = %v", err)
			}
			if tasks, _ := e.st.Tasks(ctx); len(tasks) != 0 {
				t.Fatalf("stored %d tasks", len(tasks))
			}
			// The same request goes through once the agent can start.
			req.Agent = protocol.AgentClaudeCode
			task, err := e.m.Create(ctx, req)
			if err != nil {
				t.Fatalf("retry = %v", err)
			}
			e.wait(t, task.ID, protocol.TaskIdle)
			if tasks, _ := e.st.Tasks(ctx); len(tasks) != 1 {
				t.Fatalf("%d tasks after the retry, want 1", len(tasks))
			}
		})
	}
}

func TestSetTitleToTheSameNameChangesNothing(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	before, err := e.m.Task(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	after, err := e.m.SetTitle(ctx, task.ID, "  "+before.Title+" \t")
	if err != nil || after.Title != before.Title || after.LastSeq != before.LastSeq {
		t.Fatalf("same title: %+v %v, before %+v", after, err, before)
	}
	if evs := find(e.events(t, task.ID), protocol.EventTitle); len(evs) != 0 {
		t.Fatalf("title events %+v", evs)
	}
}

func TestSendRejectsBadMessages(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	for _, tc := range []struct {
		name string
		req  protocol.SendMessageRequest
		want string
	}{
		{"empty text", protocol.SendMessageRequest{Text: " \n\t", ClientMsgID: "m1"}, "消息不能为空"},
		{"no client_msg_id", protocol.SendMessageRequest{Text: "hi"}, "缺少 client_msg_id"},
		{"unknown mode", protocol.SendMessageRequest{Text: "hi", ClientMsgID: "m2", Mode: "now"}, "mode 只能是"},
	} {
		var ue *UserError
		if _, err := e.m.Send(ctx, task.ID, tc.req); !errors.As(err, &ue) || !strings.Contains(ue.Msg, tc.want) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
	if n := len(find(e.events(t, task.ID), protocol.EventUserMessage)); n != 1 {
		t.Fatalf("%d user messages, want only the prompt", n)
	}
	// A rejected request never reached the agent, so its client_msg_id is still unused.
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "hi", ClientMsgID: "m1"}); err != nil {
		t.Fatalf("send after a rejected request: %v", err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if n := len(find(e.events(t, task.ID), protocol.EventUserMessage)); n != 2 {
		t.Fatalf("%d user messages, want the prompt and one more", n)
	}
}

// A new task is stored before it is ready to be opened, as its attachments are moved in between. Listed then, it would be
// said not to exist by whoever opens it.
func TestTasksNotReadyYetAreNotListed(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	ready := e.create(t, protocol.PermissionAll, "hi")
	if _, err := e.st.CreateTask(ctx, protocol.Task{ID: "t_soon", Title: "x", Workdir: e.workdir, Agent: protocol.AgentClaudeCode}); err != nil {
		t.Fatal(err)
	}
	list, err := e.m.Tasks(ctx)
	if err != nil || len(list) != 1 || list[0].ID != ready.ID {
		t.Errorf("listed %+v, %v", list, err)
	}
	for _, x := range list {
		if _, err := e.m.Events(ctx, x.ID, 0, 0); err != nil {
			t.Errorf("open %s: %v", x.ID, err)
		}
	}
}
