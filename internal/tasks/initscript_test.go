package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/protocol"
)

// withScript gives the test project an init script run by /bin/sh, so the user's own shell setup stays out of it.
func (e *env) withScript(t *testing.T, script string) {
	t.Helper()
	t.Setenv("SHELL", "/bin/sh")
	if _, err := e.wd.UpdateProject(e.workdir, "", script); err != nil {
		t.Fatal(err)
	}
}

func output(evs []protocol.Event) string {
	var b strings.Builder
	for _, ev := range find(evs, protocol.EventInitScriptOutput) {
		b.WriteString(ev.Text)
	}
	return b.String()
}

func (e *env) runs(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(e.workdir, "runs"))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

func TestInitScriptRunsBeforeTheAgent(t *testing.T) {
	e := setup(t)
	e.withScript(t, `echo "dir=$(pwd) project=$RIFT_PROJECT_PATH task=$RIFT_TASK_ID"; echo to-stderr >&2; echo run >> runs`)
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)

	evs := e.events(t, task.ID)
	var order []protocol.EventType
	for _, ev := range evs {
		if ev.Type != protocol.EventInitScriptOutput && ev.Type != protocol.EventStatus && ev.Type != protocol.EventTextDelta {
			order = append(order, ev.Type)
		}
	}
	want := []protocol.EventType{protocol.EventInitScriptStart, protocol.EventInitScriptDone, protocol.EventUserMessage}
	if len(order) < 3 || fmt.Sprint(order[:3]) != fmt.Sprint(want) {
		t.Fatalf("order %v", order)
	}
	if start := find(evs, protocol.EventInitScriptStart)[0]; start.Text != "你好" {
		t.Fatalf("start %+v", start)
	}
	if done := find(evs, protocol.EventInitScriptDone)[0]; done.IsError || done.Text != "" {
		t.Fatalf("done %+v", done)
	}
	real, _ := filepath.EvalSymlinks(e.workdir)
	out := output(evs)
	for _, s := range []string{"dir=" + real, "project=" + real, "task=" + task.ID, "to-stderr"} {
		if !strings.Contains(out, s) {
			t.Errorf("output %q lacks %q", out, s)
		}
	}
	if um := find(evs, protocol.EventUserMessage); len(um) != 1 || um[0].Text != "你好" {
		t.Fatalf("user messages %+v", um)
	}
	if !strings.Contains(lastText(evs), "收到：你好") {
		t.Fatalf("agent did not answer: %v", e.types(t, task.ID))
	}

	e.send(t, task.ID, "第二条")
	e.wait(t, task.ID, protocol.TaskIdle)

	// A restarted riftd resumes the conversation without running the script again.
	e.m.Close()
	e.m = e.newManager(t)
	e.send(t, task.ID, "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := e.runs(t); got != 1 {
		t.Fatalf("script ran %d times", got)
	}
	if n := len(find(e.events(t, task.ID), protocol.EventInitScriptStart)); n != 1 {
		t.Fatalf("%d script runs logged", n)
	}
}

func lastText(evs []protocol.Event) string {
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Type == protocol.EventAssistantText {
			return evs[i].Text
		}
	}
	return ""
}

func TestInitScriptSkipped(t *testing.T) {
	e := setup(t)
	e.withScript(t, "echo run >> runs")
	msgN++
	task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "跳过", ClientMsgID: fmt.Sprint("c", msgN), SkipInitScript: true})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if e.runs(t) != 0 || len(find(e.events(t, task.ID), protocol.EventInitScriptStart)) != 0 {
		t.Fatalf("script ran: %v", e.types(t, task.ID))
	}
}

func TestBlankInitScriptIsNotRun(t *testing.T) {
	e := setup(t)
	e.withScript(t, " \n\t")
	task := e.create(t, protocol.PermissionAsk, "空")
	e.wait(t, task.ID, protocol.TaskIdle)
	if len(find(e.events(t, task.ID), protocol.EventInitScriptStart)) != 0 {
		t.Fatalf("blank script ran: %v", e.types(t, task.ID))
	}
}

func TestInitScriptFailureThenRetry(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.withScript(t, "echo boom; exit 3")
	task := e.create(t, protocol.PermissionAsk, "第一条")
	got := e.wait(t, task.ID, protocol.TaskError)
	if got.LastError != "初始化脚本失败（退出码 3）" {
		t.Fatalf("last_error %q", got.LastError)
	}
	evs := e.events(t, task.ID)
	if done := find(evs, protocol.EventInitScriptDone); len(done) != 1 || !done[0].IsError || done[0].Text != got.LastError {
		t.Fatalf("done %+v", done)
	}
	if !strings.Contains(output(evs), "boom") || len(find(evs, protocol.EventUserMessage)) != 0 {
		t.Fatalf("events %v output %q", e.types(t, task.ID), output(evs))
	}
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "再试", ClientMsgID: "x1"}); !errors.Is(err, ErrInitPending) {
		t.Fatalf("send before retry: %v", err)
	}
	if err := e.m.Interrupt(ctx, task.ID); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("interrupt failed task: %v", err)
	}

	// The retry reads the script as it is now.
	e.withScript(t, "echo fixed; echo run >> runs")
	if err := e.m.RetryInitScript(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	evs = e.events(t, task.ID)
	if um := find(evs, protocol.EventUserMessage); len(um) != 1 || um[0].Text != "第一条" {
		t.Fatalf("user messages %+v", um)
	}
	if !strings.Contains(lastText(evs), "收到：第一条") || e.runs(t) != 1 {
		t.Fatalf("after retry %v", e.types(t, task.ID))
	}
	if err := e.m.RetryInitScript(ctx, task.ID); !errors.Is(err, ErrInitDelivered) {
		t.Fatalf("second retry: %v", err)
	}
	if err := e.m.RetryInitScript(ctx, "t_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing task: %v", err)
	}
}

func TestRetryAfterScriptWasCleared(t *testing.T) {
	e := setup(t)
	e.withScript(t, "exit 1")
	task := e.create(t, protocol.PermissionAsk, "直接给 Agent")
	e.wait(t, task.ID, protocol.TaskError)
	e.withScript(t, "")
	if err := e.m.RetryInitScript(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if n := len(find(e.events(t, task.ID), protocol.EventInitScriptStart)); n != 1 {
		t.Fatalf("%d runs", n)
	}
}

func TestInitScriptTimeoutKillsItsChildren(t *testing.T) {
	e := setup(t)
	// Long enough for the shell to start on a busy Mac and tell its child (decision 0132).
	e.opt.InitScriptTimeout = 2 * time.Second
	e.m.Close()
	e.m = e.newManager(t)
	// A group is killed one by one: the shell may see its child end just before it is killed itself.
	e.withScript(t, "sleep 30 & echo $! > child; wait; sleep 1; echo never")
	start := time.Now()
	task := e.create(t, protocol.PermissionAsk, "慢")
	got := e.wait(t, task.ID, protocol.TaskError)
	if got.LastError != "初始化脚本超时" || time.Since(start) > 15*time.Second {
		t.Fatalf("%q after %s", got.LastError, time.Since(start))
	}
	if strings.Contains(output(e.events(t, task.ID)), "never") {
		t.Fatal("script kept running")
	}
	b, err := os.ReadFile(filepath.Join(e.workdir, "child"))
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	for deadline := time.Now().Add(3 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("child %d still running", pid)
		}
	}
}

func TestInitScriptLeavingABackgroundChildStillFinishes(t *testing.T) {
	e := setup(t)
	e.withScript(t, "sleep 30 & echo started")
	start := time.Now()
	task := e.create(t, protocol.PermissionAsk, "后台")
	e.wait(t, task.ID, protocol.TaskIdle)
	if time.Since(start) > 8*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

func waitOutput(t *testing.T, e *env, id, s string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !strings.Contains(output(e.events(t, id)), s); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in output", s)
		}
	}
}

func TestInterruptStopsInitScript(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.withScript(t, "echo started; sleep 30; echo never")
	task := e.create(t, protocol.PermissionAsk, "中断我")
	waitOutput(t, e, task.ID, "started")
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "插一句", ClientMsgID: "x2"}); !errors.Is(err, ErrInitRunning) {
		t.Fatalf("send while running: %v", err)
	}
	if err := e.m.RetryInitScript(ctx, task.ID); !errors.Is(err, ErrInitRunning) {
		t.Fatalf("retry while running: %v", err)
	}
	start := time.Now()
	if err := e.m.Interrupt(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskInterrupted)
	if time.Since(start) > 5*time.Second {
		t.Fatalf("interrupt took %s", time.Since(start))
	}
	if done := find(e.events(t, task.ID), protocol.EventInitScriptDone); len(done) != 1 || done[0].Text != "初始化脚本被中断" {
		t.Fatalf("done %+v", done)
	}
	e.withScript(t, "echo again")
	if err := e.m.RetryInitScript(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestPendingFirstMessageSurvivesRestart(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.withScript(t, "exit 2")
	task := e.create(t, protocol.PermissionAsk, "重启后还在")
	e.wait(t, task.ID, protocol.TaskError)
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "别的", ClientMsgID: "x3"}); !errors.Is(err, ErrInitPending) {
		t.Fatalf("send after restart: %v", err)
	}
	e.withScript(t, "true")
	if err := e.m.RetryInitScript(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if !strings.Contains(lastText(e.events(t, task.ID)), "收到：重启后还在") {
		t.Fatalf("events %v", e.types(t, task.ID))
	}
}

func TestProjectsLastUsedAndUpdate(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	other := filepath.Join(filepath.Dir(e.workdir), "other")
	if err := os.Mkdir(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wd.Add(other); err != nil {
		t.Fatal(err)
	}
	task := e.create(t, protocol.PermissionAsk, "用一下")
	e.wait(t, task.ID, protocol.TaskIdle)
	list, err := e.m.Projects(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for _, p := range list {
		if used := p.LastUsedAt != ""; used != (filepath.Base(p.Path) == "proj") {
			t.Errorf("%s last used %q", p.Path, p.LastUsedAt)
		}
	}
	p, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: e.workdir, Name: "新名字", InitScript: "make"})
	if err != nil || p.Name != "新名字" || p.InitScript != "make" || p.LastUsedAt == "" {
		t.Fatalf("update %+v %v", p, err)
	}
	var ue *UserError
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: e.workdir, Name: strings.Repeat("长", 41)}); !errors.As(err, &ue) {
		t.Fatalf("long name: %v", err)
	}
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: "/nowhere", Name: "x"}); err == nil || errors.As(err, &ue) {
		t.Fatalf("unknown path: %v", err)
	}
}

// Before the first message reaches the agent only queueing works; a failed script holds the queue until it is rerun.
func TestQueueDuringInitScript(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.withScript(t, `while [ ! -f go ]; do sleep 0.05; done; test -f ok`)
	task := e.create(t, protocol.PermissionAsk, "第一条")
	steer := protocol.SendMessageRequest{Text: "插一句", ClientMsgID: "s1", Mode: protocol.SendSteer}
	if _, err := e.m.Send(ctx, task.ID, steer); !errors.Is(err, ErrInitRunning) {
		t.Fatalf("steer while running: %v", err)
	}
	a := e.enqueue(t, task.ID, "排队一")
	if err := e.m.SteerQueued(ctx, task.ID, a); !errors.Is(err, ErrInitRunning) {
		t.Fatalf("steer queued while running: %v", err)
	}
	if err := e.m.ResumeQueue(ctx, task.ID); !errors.Is(err, ErrInitRunning) {
		t.Fatalf("resume while running: %v", err)
	}

	if err := os.WriteFile(filepath.Join(e.workdir, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskError)
	if q, paused := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"排队一"}) || !paused {
		t.Fatalf("after failure queue %q paused %v", q, paused)
	}
	e.enqueue(t, task.ID, "排队二")
	steer.ClientMsgID = "s2"
	if _, err := e.m.Send(ctx, task.ID, steer); !errors.Is(err, ErrInitPending) {
		t.Fatalf("steer while pending: %v", err)
	}
	if err := e.m.ResumeQueue(ctx, task.ID); !errors.Is(err, ErrInitPending) {
		t.Fatalf("resume while pending: %v", err)
	}
	if got := e.userTexts(t, task.ID); len(got) != 0 {
		t.Fatalf("sent before the first message: %q", got)
	}

	if err := os.WriteFile(filepath.Join(e.workdir, "ok"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.m.RetryInitScript(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.waitUserTexts(t, task.ID, "第一条", "排队一", "排队二")
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestInitScriptKilledBySignal(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.withScript(t, "echo starting; kill -9 $$")
	task := e.create(t, protocol.PermissionAsk, "第一条")
	got := e.wait(t, task.ID, protocol.TaskError)
	if got.LastError != "初始化脚本异常退出" {
		t.Fatalf("last_error %q", got.LastError)
	}
	evs := e.events(t, task.ID)
	if done := find(evs, protocol.EventInitScriptDone); len(done) != 1 || !done[0].IsError || done[0].Text != got.LastError {
		t.Fatalf("done %+v", done)
	}
	if !strings.Contains(output(evs), "starting") || len(find(evs, protocol.EventUserMessage)) != 0 {
		t.Fatalf("events %v output %q", e.types(t, task.ID), output(evs))
	}
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "再来", ClientMsgID: "x1"}); !errors.Is(err, ErrInitPending) {
		t.Fatalf("send after a killed script: %v", err)
	}
}

// The script can succeed and still leave the first message undelivered when the agent cannot start.
func TestAgentFailsAfterInitScript(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.withScript(t, "echo ready")
	o := e.opt
	o.Adapters = []agent.Adapter{&claude.Adapter{Bin: "rift-no-such-claude"}}
	e.m.Close()
	broken, err := New(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	e.m = broken
	task, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "第一条", ClientMsgID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	got := e.wait(t, task.ID, protocol.TaskError)
	evs := e.events(t, task.ID)
	if done := find(evs, protocol.EventInitScriptDone); len(done) != 1 || done[0].IsError {
		t.Fatalf("the script itself failed: %+v", done)
	}
	fails := find(evs, protocol.EventError)
	if len(fails) != 1 || fails[0].Text != got.LastError || !strings.Contains(got.LastError, "rift-no-such-claude") {
		t.Fatalf("last_error %q, error events %+v", got.LastError, fails)
	}
	if len(find(evs, protocol.EventUserMessage)) != 0 {
		t.Fatalf("the first message reached no agent: %v", e.types(t, task.ID))
	}
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "再来", ClientMsgID: "x1"}); !errors.Is(err, ErrInitPending) {
		t.Fatalf("send before retry: %v", err)
	}

	// With the agent available again, retrying reruns the script and delivers the first message once.
	e.m.Close()
	e.m = e.newManager(t)
	if err := e.m.RetryInitScript(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	evs = e.events(t, task.ID)
	if n := len(find(evs, protocol.EventInitScriptStart)); n != 2 {
		t.Fatalf("%d script runs, want the failed one and the retry", n)
	}
	if um := find(evs, protocol.EventUserMessage); len(um) != 1 || um[0].Text != "第一条" {
		t.Fatalf("user messages %+v", um)
	}
	if !strings.Contains(lastText(evs), "收到：第一条") {
		t.Fatalf("after retry %v", e.types(t, task.ID))
	}
}

// The script is over but what it left behind keeps its output open for a moment: a stop in between counts.
func TestInterruptJustAfterTheScriptEnded(t *testing.T) {
	e := setup(t)
	e.withScript(t, "sleep 5 & echo ready")
	id := e.create(t, protocol.PermissionAll, "干活").ID
	e.waitEvent(t, id, "the script says something", isType(protocol.EventInitScriptOutput))
	time.Sleep(300 * time.Millisecond)
	if err := e.m.Interrupt(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskInterrupted)
	time.Sleep(200 * time.Millisecond)
	if n := len(find(e.events(t, id), protocol.EventUserMessage)); n != 0 || e.is(t, id) != protocol.TaskInterrupted {
		t.Fatalf("the agent got %d messages, %s", n, e.is(t, id))
	}
	if err := e.m.RetryInitScript(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)
}
