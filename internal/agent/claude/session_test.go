package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/policy"
	"rift/internal/protocol"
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
	// macOS scans each new executable on first exec; under a loaded test run that outlasts a test's
	// timeout, so it happens here, where nothing is timed.
	_, _ = exec.Command(fakeBin, "--version").Output()
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func start(t *testing.T, home string, spec agent.SessionSpec) agent.Session {
	t.Helper()
	t.Setenv("HOME", home)
	if spec.SessionID == "" {
		spec.SessionID = "sess-1"
	}
	if spec.Workdir == "" {
		spec.Workdir = home
	}
	s, err := (&Adapter{Bin: fakeBin}).Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// until collects events until one of type stop arrives.
func until(t *testing.T, s agent.Session, stop protocol.EventType) []protocol.Event {
	t.Helper()
	var got []protocol.Event
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev, ok := <-s.Events():
			if !ok {
				t.Fatalf("events closed before %s; got %s", stop, typesWithText(got))
			}
			got = append(got, ev)
			if ev.Type == stop {
				return got
			}
		case <-timeout:
			t.Fatalf("timeout waiting for %s; got %s", stop, types(got))
		}
	}
}

// typesWithText is types with the text of error events: it is all a test learns about a CLI that stopped early.
func typesWithText(evs []protocol.Event) string {
	parts := make([]string, len(evs))
	for i, ev := range evs {
		parts[i] = string(ev.Type)
		if ev.Type == protocol.EventError && ev.Text != "" {
			parts[i] += "(" + ev.Text + ")"
		}
	}
	return strings.Join(parts, ",")
}

func send(t *testing.T, s agent.Session, text string) {
	t.Helper()
	if err := s.Send(context.Background(), agent.UserInput{Text: text}); err != nil {
		t.Fatal(err)
	}
}

func TestPlainTurn(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "你好")
	evs := until(t, s, protocol.EventTurnDone)
	if g := types(evs); g != "text_delta,text_delta,assistant_text,turn_done" {
		t.Fatalf("got %s", g)
	}
	if evs[2].Text != "收到：你好" || evs[3].IsError {
		t.Fatalf("%+v", evs)
	}
}

func TestPermissionAllowAndDeny(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[bash go test ./...]]")
	evs := until(t, s, protocol.EventPermissionRequest)
	req := evs[len(evs)-1]
	if req.Tool != "Bash" || req.SuggestedPrefix != "go test" || req.Input["command"] != "go test ./..." {
		t.Fatalf("request %+v", req)
	}
	if err := s.Respond(context.Background(), req.RequestID, protocol.DecisionAllow, "", nil); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if evs[0].Type != protocol.EventToolResult || evs[0].Text != "ok: go test ./..." || evs[0].IsError {
		t.Fatalf("allowed: %+v", evs[0])
	}
	if err := s.Respond(context.Background(), req.RequestID, protocol.DecisionAllow, "", nil); !errors.Is(err, agent.ErrUnknownRequest) {
		t.Fatalf("second answer to the same request: %v", err)
	}

	send(t, s, "[[read /etc/hosts]]")
	req = until(t, s, protocol.EventPermissionRequest)[1]
	if err := s.Respond(context.Background(), req.RequestID, protocol.DecisionDeny, "不行", nil); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if evs[0].Type != protocol.EventToolResult || !evs[0].IsError || evs[0].Text != "不行" {
		t.Fatalf("denied: %+v", evs[0])
	}
}

// Claude Code 2.1.327 asks for ExitPlanMode without echoing the tool's input; the plan is in the call just
// before the request, and the client can only show it when the request carries it.
func TestPlanRequestCarriesThePlan(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[plan]]")
	evs := until(t, s, protocol.EventPermissionRequest)
	req := evs[len(evs)-1]
	if req.Tool != "ExitPlanMode" || req.ToolUseID == "" || req.Input["plan"] != fakePlan {
		t.Fatalf("request %+v", req)
	}
	// Allowing echoes the plan back the way Claude Code expects any allowed call to be echoed.
	if err := s.Respond(context.Background(), req.RequestID, protocol.DecisionAllow, "", nil); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, protocol.EventTurnDone)
	if last := evs[len(evs)-1]; last.IsError {
		t.Fatalf("the turn failed: %+v", evs)
	}
}

const fakePlan = "## 计划\n\n1. 加一张 `users` 表\n2. 写登录接口\n3. 补测试"

func TestInterruptKeepsSession(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[slow]]")
	until(t, s, protocol.EventTextDelta)
	if err := s.Interrupt(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, protocol.EventTurnDone)
	if !evs[len(evs)-1].IsError {
		t.Fatal("interrupted turn should end as error")
	}
	send(t, s, "还在吗")
	if evs := until(t, s, protocol.EventTurnDone); evs[len(evs)-2].Text != "收到：还在吗" {
		t.Fatalf("after interrupt: %+v", evs)
	}
}

func TestCancelledPermission(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[cancelperm]]")
	req := until(t, s, protocol.EventPermissionRequest)[1]
	evs := until(t, s, protocol.EventTurnDone)
	if evs[0].Type != protocol.EventPermissionResolved || evs[0].Reason != protocol.ResolvedByCancel || evs[0].RequestID != req.RequestID {
		t.Fatalf("%+v", evs)
	}
	if err := s.Respond(context.Background(), req.RequestID, protocol.DecisionAllow, "", nil); !errors.Is(err, agent.ErrUnknownRequest) {
		t.Fatalf("answering a withdrawn request: %v", err)
	}
}

func TestCrashExpiresPendingAndReportsError(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[crash]]")
	evs := until(t, s, protocol.EventError)
	if !strings.Contains(evs[len(evs)-1].Text, "退出码 3") {
		t.Fatalf("%+v", evs)
	}
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Done not closed after crash")
	}
	if err := s.Send(context.Background(), agent.UserInput{Text: "x"}); err == nil {
		t.Fatal("send after exit should fail")
	}
}

func TestCrashWhileWaitingExpiresRequest(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[bash ls]]")
	req := until(t, s, protocol.EventPermissionRequest)[1]
	if err := s.(*session).cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, protocol.EventError)
	if evs[0].Type != protocol.EventPermissionResolved || evs[0].Reason != protocol.ResolvedByExpiry || evs[0].RequestID != req.RequestID {
		t.Fatalf("%+v", evs)
	}
}

func TestLoggedOut(t *testing.T) {
	for _, tc := range []struct {
		name string
		spec agent.SessionSpec
		want string
	}{
		{"subscription", agent.SessionSpec{}, "Claude Code 未登录，请在终端运行 claude 登录后重试"},
		// A provider rejecting its key has nothing to do with the user's Claude login.
		{"custom provider", agent.SessionSpec{CustomProvider: true,
			Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-secret"}},
			"模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FAKE_CLAUDE_LOGGED_OUT", "1")
			s := start(t, t.TempDir(), tc.spec)
			send(t, s, "hi")
			evs := until(t, s, protocol.EventTurnDone)
			if types(evs) != "error,turn_done" || evs[0].Text != tc.want || !evs[1].IsError {
				t.Fatalf("%+v", evs)
			}
		})
	}
}

func TestResumeAndArgs(t *testing.T) {
	home := t.TempDir()
	s := start(t, home, agent.SessionSpec{SessionID: "abc", Model: "opus"})
	send(t, s, "记住这句")
	until(t, s, protocol.EventTurnDone)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case ev, ok := <-s.Events():
		if ok {
			t.Fatalf("closing on purpose must not report an error: %+v", ev)
		}
	default:
	}

	s = start(t, home, agent.SessionSpec{SessionID: "abc", Resume: true})
	send(t, s, "[[recall]]")
	evs := until(t, s, protocol.EventTurnDone)
	if evs[len(evs)-2].Text != "上一条：记住这句" {
		t.Fatalf("%+v", evs)
	}
	argv, err := os.ReadFile(filepath.Join(home, ".fakeclaude", "argv.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(argv)), "\n")
	if !strings.Contains(lines[0], "--session-id abc --model opus") || !strings.Contains(lines[1], "--resume abc") ||
		!strings.Contains(lines[0], "--permission-prompt-tool stdio") {
		t.Fatalf("argv:\n%s", argv)
	}
}

func TestResumeUnknownSessionFails(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{SessionID: "missing", Resume: true})
	evs := until(t, s, protocol.EventError)
	if !strings.Contains(evs[len(evs)-1].Text, "退出码 1") {
		t.Fatalf("%+v", evs)
	}
}

func TestStartNotInstalled(t *testing.T) {
	_, err := (&Adapter{Bin: filepath.Join(t.TempDir(), "nope")}).Start(context.Background(), agent.SessionSpec{SessionID: "x", Workdir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "没有安装") {
		t.Fatalf("err = %v", err)
	}
}

func TestOversizedLineKillsProcess(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	// One 70 MB line with no newline, then hang: the reader must give up and stop the process.
	script := "#!/bin/sh\nhead -c 73400320 /dev/zero | tr '\\0' 'a'\nsleep 60\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	s, err := (&Adapter{Bin: bin}).Start(context.Background(), agent.SessionSpec{SessionID: "x", Workdir: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	select {
	case <-s.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("process not stopped after unreadable output")
	}
}

func TestCommands(t *testing.T) {
	want := []protocol.SlashCommand{
		{Name: "compact", Description: "Clear conversation history but keep a summary in context", ArgumentHint: "<optional custom summarization instructions>"},
		{Name: "cost", Description: "Show the total cost and duration of the current session"},
		{Name: "review", Description: "Review a pull request", ArgumentHint: "[pr-number]"},
		{Name: "context", Description: "Visualize current context usage"},
	}
	cases := []struct {
		name    string
		bin     string
		init    string
		timeout time.Duration
		want    []protocol.SlashCommand
		err     string
	}{
		{name: "lists commands", bin: fakeBin, want: want},
		{name: "initialize error", bin: fakeBin, init: "error", err: "initialize failed"},
		{name: "no answer", bin: fakeBin, init: "hang", timeout: 300 * time.Millisecond, err: "context deadline exceeded"},
		{name: "not installed", bin: filepath.Join(t.TempDir(), "claude"), err: "没有安装"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("FAKE_CLAUDE_INIT", c.init)
			ctx := context.Background()
			if c.timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, c.timeout)
				defer cancel()
			}
			began := time.Now()
			got, err := (&Adapter{Bin: c.bin}).Commands(ctx, home)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err %v, want %q", err, c.err)
				}
				if time.Since(began) > 3*time.Second {
					t.Fatalf("took %v", time.Since(began))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Fatalf("got %+v", got)
			}
			argv, _ := os.ReadFile(filepath.Join(home, ".fakeclaude", "argv.log"))
			if strings.Contains(string(argv), "--session-id") || strings.Contains(string(argv), "--resume") {
				t.Fatalf("commands probe started a conversation: %s", argv)
			}
		})
	}
}

func steps(t *testing.T, s agent.Session) agent.StepController {
	t.Helper()
	sc, ok := s.(agent.StepController)
	if !ok {
		t.Fatal("claude session does not implement agent.StepController")
	}
	return sc
}

func TestStopTask(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[longtask bash 10000]]")
	started := until(t, s, protocol.EventTaskStarted)
	ts := started[len(started)-1]
	if ts.AgentTaskID == "" || ts.ToolUseID == "" || ts.Background {
		t.Fatalf("task_started = %+v", ts)
	}
	if err := steps(t, s).StopTask(context.Background(), ts.AgentTaskID); err != nil {
		t.Fatal(err)
	}
	got := until(t, s, protocol.EventTurnDone)
	fin := find(got, protocol.EventTaskFinished)
	if len(fin) != 1 || fin[0].StepStatus != protocol.StepStopped || fin[0].ToolUseID != ts.ToolUseID {
		t.Fatalf("events %s, finished %+v", types(got), fin)
	}
}

func TestBackgroundTask(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[longtask agent 300]]")
	started := until(t, s, protocol.EventTaskStarted)
	ts := started[len(started)-1]
	ok, err := steps(t, s).BackgroundTask(context.Background(), ts.ToolUseID)
	if err != nil || !ok {
		t.Fatalf("background = %v, %v", ok, err)
	}
	until(t, s, protocol.EventTurnDone)
	fin := until(t, s, protocol.EventTaskFinished)
	if last := fin[len(fin)-1]; last.StepStatus != protocol.StepCompleted {
		t.Fatalf("finished %+v", last)
	}
	ok, err = steps(t, s).BackgroundTask(context.Background(), ts.ToolUseID)
	if err != nil || ok {
		t.Fatalf("background of a finished step = %v, %v", ok, err)
	}
}

func TestStepControlRefused(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[longtask bash 10000 nocontrol]]")
	started := until(t, s, protocol.EventTaskStarted)
	ts := started[len(started)-1]
	var re *agent.RefusedError
	err := steps(t, s).StopTask(context.Background(), ts.AgentTaskID)
	if !errors.As(err, &re) || !strings.Contains(re.Msg, "stop_task is not supported") {
		t.Fatalf("stop = %v", err)
	}
	_, err = steps(t, s).BackgroundTask(context.Background(), ts.ToolUseID)
	if !errors.As(err, &re) || !strings.Contains(re.Msg, "background_tasks is not supported") {
		t.Fatalf("background = %v", err)
	}
	if err := steps(t, s).StopTask(context.Background(), "task_missing"); !errors.As(err, &re) {
		t.Fatalf("stop unknown task = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := steps(t, s).StopTask(ctx, ts.AgentTaskID); !errors.Is(err, context.Canceled) {
		t.Fatalf("stop with a cancelled context = %v", err)
	}
}

func find(evs []protocol.Event, typ protocol.EventType) []protocol.Event {
	var out []protocol.Event
	for _, e := range evs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func TestTaskOutput(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[longtask bash 10000 bg]]")
	started := until(t, s, protocol.EventTaskStarted)
	ts := started[len(started)-1]
	r := s.(agent.OutputReader)
	var out protocol.StepOutput
	deadline := time.Now().Add(5 * time.Second)
	for {
		var err error
		out, err = r.TaskOutput(context.Background(), ts.AgentTaskID)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.Output, "第 2 行") || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.HasPrefix(out.Output, "第 1 行\n") || out.TotalBytes != int64(len(out.Output)) || out.Truncated {
		t.Fatalf("output = %+v", out)
	}
	var re *agent.RefusedError
	if _, err := r.TaskOutput(context.Background(), "task_missing"); !errors.As(err, &re) || !strings.Contains(re.Msg, "no shell or Monitor task") {
		t.Fatalf("output of an unknown task = %v", err)
	}
}

func TestTaskOutputRefused(t *testing.T) {
	for _, tc := range []struct{ prompt, want string }{
		{"[[longtask bash 10000 nocontrol]]", "not available on this connection"},
		{"[[longtask agent 10000]]", "no shell or Monitor task"},
	} {
		s := start(t, t.TempDir(), agent.SessionSpec{})
		send(t, s, tc.prompt)
		started := until(t, s, protocol.EventTaskStarted)
		var re *agent.RefusedError
		_, err := s.(agent.OutputReader).TaskOutput(context.Background(), started[len(started)-1].AgentTaskID)
		if !errors.As(err, &re) || !strings.Contains(re.Msg, tc.want) {
			t.Fatalf("%s: output = %v", tc.prompt, err)
		}
	}
}

func TestSideQuestionDuringTurn(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[slow 2000]]")
	until(t, s, protocol.EventTextDelta)
	got, err := s.(agent.SideAsker).SideQuestion(context.Background(), "现在在做什么", []agent.SideExchange{{Question: "上一个", Answer: "回答"}})
	if err != nil {
		t.Fatal(err)
	}
	if got != "侧边回答：现在在做什么（带着 1 条历史）" {
		t.Fatalf("answer %q", got)
	}
	for _, ev := range until(t, s, protocol.EventTurnDone) {
		if ev.Type == protocol.EventRaw || strings.Contains(ev.Text, "侧边回答") {
			t.Fatalf("side question leaked into the conversation: %+v", ev)
		}
	}
}

func TestSideQuestionFailures(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	ask := s.(agent.SideAsker)
	var re *agent.RefusedError
	if _, err := ask.SideQuestion(context.Background(), "[[refuse]]", nil); !errors.As(err, &re) || !strings.Contains(re.Msg, "side_question is not supported") {
		t.Fatalf("refused = %v", err)
	}
	if _, err := ask.SideQuestion(context.Background(), "[[noanswer]]", nil); !errors.Is(err, agent.ErrNoAnswer) {
		t.Fatalf("no answer = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := ask.SideQuestion(ctx, "[[slowanswer]]", nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("slow = %v", err)
	}
}

func TestTitle(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	titler, ok := s.(agent.Titler)
	if !ok {
		t.Fatal("claude session does not title conversations")
	}
	send(t, s, "[[slow 1000]]")
	until(t, s, protocol.EventTextDelta)
	if got, err := titler.Title(context.Background(), "用户：[[title 修登录]]"); err != nil || got != "修登录" {
		t.Fatalf("title = %q %v", got, err)
	}
	for _, ev := range until(t, s, protocol.EventTurnDone) {
		if strings.Contains(ev.Text, "修登录") {
			t.Fatalf("the title leaked into the conversation: %+v", ev)
		}
	}
	if _, err := titler.Title(context.Background(), "没有标题"); !errors.Is(err, agent.ErrNoAnswer) {
		t.Fatalf("no title = %v", err)
	}
	var re *agent.RefusedError
	if _, err := titler.Title(context.Background(), "[[notitle]]"); !errors.As(err, &re) {
		t.Fatalf("refused = %v", err)
	}
}

func TestContextUsage(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	r, ok := s.(agent.ContextReader)
	if !ok {
		t.Fatal("claude session does not read context usage")
	}
	send(t, s, "你好")
	until(t, s, protocol.EventTurnDone)
	first, err := r.ContextUsage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.Tokens != 21500 || first.MaxTokens != 200000 || first.Percent != 10.75 || !first.Live {
		t.Fatalf("after one turn = %+v", first)
	}
	if len(first.Categories) != 4 || first.Categories[0] != (protocol.ContextUsageCategory{Name: "System prompt", Tokens: 3000}) {
		t.Fatalf("categories = %+v", first.Categories)
	}
	send(t, s, "[[context 170000]]")
	until(t, s, protocol.EventTurnDone)
	if u, err := r.ContextUsage(context.Background()); err != nil || u.Tokens != 170000 || u.Percent != 85 {
		t.Fatalf("filled = %+v %v", u, err)
	}
}

func TestContextUsageRefused(t *testing.T) {
	t.Setenv("FAKE_CLAUDE_CONTEXT", "refuse")
	s := start(t, t.TempDir(), agent.SessionSpec{})
	var re *agent.RefusedError
	if _, err := s.(agent.ContextReader).ContextUsage(context.Background()); !errors.As(err, &re) || !strings.Contains(re.Msg, "get_context_usage") {
		t.Fatalf("refused = %v", err)
	}
}

func TestArgsFork(t *testing.T) {
	args := strings.Join(Args(agent.SessionSpec{SessionID: "new", ForkFrom: "old", ForkAt: "u1"}), " ")
	if !strings.Contains(args, "--resume old --fork-session --resume-session-at u1 --session-id new") {
		t.Fatalf("fork args = %s", args)
	}
	for _, spec := range []agent.SessionSpec{{SessionID: "a"}, {SessionID: "a", Resume: true}} {
		if args := Args(spec); slices.Contains(args, "--fork-session") || slices.Contains(args, "--resume-session-at") {
			t.Fatalf("%+v: %v", spec, args)
		}
	}
}

// A forked session knows the conversation up to the fork point and nothing after it; the original goes on unchanged.
func TestForkSession(t *testing.T) {
	home := t.TempDir()
	s := start(t, home, agent.SessionSpec{SessionID: "orig"})
	var ids []string
	for _, text := range []string{"一", "二", "三"} {
		send(t, s, text)
		evs := until(t, s, protocol.EventTurnDone)
		ids = append(ids, evs[len(evs)-1].AgentMsgID)
	}
	if ids[0] == "" || ids[0] == ids[1] {
		t.Fatalf("turn ids = %q", ids)
	}
	_ = s.Close()

	f := start(t, home, agent.SessionSpec{SessionID: "forked", ForkFrom: "orig", ForkAt: ids[1]})
	send(t, f, "[[history]]")
	if got := lastText(until(t, f, protocol.EventTurnDone)); got != "历史：一 | 二" {
		t.Fatalf("forked history %q", got)
	}
	_ = f.Close()
	// The fork lives on under its own id; the original still has all three turns.
	r := start(t, home, agent.SessionSpec{SessionID: "forked", Resume: true})
	send(t, r, "[[history]]")
	if got := lastText(until(t, r, protocol.EventTurnDone)); got != "历史：一 | 二 | [[history]]" {
		t.Fatalf("resumed fork %q", got)
	}
	o := start(t, home, agent.SessionSpec{SessionID: "orig", Resume: true})
	send(t, o, "[[history]]")
	if got := lastText(until(t, o, protocol.EventTurnDone)); got != "历史：一 | 二 | 三" {
		t.Fatalf("original %q", got)
	}

	bad := start(t, home, agent.SessionSpec{SessionID: "forked2", ForkFrom: "orig", ForkAt: "no-such-message"})
	send(t, bad, "hi")
	if evs := untilClosed(t, bad, 10*time.Second); !saysLost(evs) {
		t.Fatalf("unknown fork point: %+v", evs)
	}
	for _, spec := range []agent.SessionSpec{{SessionID: "forked3", ForkFrom: "gone", ForkAt: ids[1]}, {SessionID: "gone", Resume: true}} {
		gone := start(t, home, spec)
		send(t, gone, "hi")
		if evs := untilClosed(t, gone, 10*time.Second); !saysLost(evs) {
			t.Fatalf("%+v: %+v", spec, evs)
		}
	}
	// An id that is taken is refused, and says nothing about a conversation.
	taken := start(t, home, agent.SessionSpec{SessionID: "forked", ForkFrom: "orig", ForkAt: ids[1]})
	send(t, taken, "hi")
	if evs := untilClosed(t, taken, 10*time.Second); !strings.Contains(fmt.Sprint(evs), "Claude Code 意外退出") || saysLost(evs) {
		t.Fatalf("taken id: %+v", evs)
	}
}

// saysLost is whether evs are the one error that tells of a conversation that is gone, and the end of the turn.
func saysLost(evs []protocol.Event) bool {
	var said []protocol.Event
	for _, ev := range evs {
		if ev.Type == protocol.EventError || ev.Type == protocol.EventTurnDone {
			said = append(said, ev)
		}
	}
	return len(said) == 2 && said[0].Text == lostText && said[1].Type == protocol.EventTurnDone && said[1].IsError && said[1].AgentMsgID == ""
}

// The conversation on disk holds a turn by the time its end is reported: a client may close the CLI or fork from
// that turn the moment the turn ends. The stand-in used to save only after reporting the end; a CLI closed at
// once could exit in the middle of that and leave the file of message ids empty, and the next fork then failed
// to find its point and exited (TestForkSession failed that way in CI).
func TestConversationIsSavedBeforeTheTurnEnds(t *testing.T) {
	home := t.TempDir()
	s := start(t, home, agent.SessionSpec{SessionID: "orig"})
	var texts, ids []string
	for _, text := range []string{"一", "二", "三"} {
		send(t, s, text)
		evs := until(t, s, protocol.EventTurnDone)
		texts = append(texts, text)
		ids = append(ids, evs[len(evs)-1].AgentMsgID)
		// Read at once: nothing may be left for the stand-in to do once the turn has ended.
		history, herr := os.ReadFile(filepath.Join(home, ".fakeclaude", "orig"))
		uuids, uerr := os.ReadFile(filepath.Join(home, ".fakeclaude", "orig.uuids"))
		if herr != nil || string(history) != strings.Join(texts, "\n")+"\n" || uerr != nil || string(uuids) != strings.Join(ids, "\n")+"\n" {
			t.Fatalf("after %q: history %q, %v; ids %q, %v", text, history, herr, uuids, uerr)
		}
	}
	_ = s.Close()

	f := start(t, home, agent.SessionSpec{SessionID: "forked", ForkFrom: "orig", ForkAt: ids[1]})
	send(t, f, "[[history]]")
	if got := lastText(until(t, f, protocol.EventTurnDone)); got != "历史：一 | 二" {
		t.Fatalf("forked history %q", got)
	}
}

// Claude's own auto mode during plan runs commands without asking riftd; Rift's permission modes must stay in charge.
func TestArgsTurnOffAutoModeDuringPlan(t *testing.T) {
	for _, spec := range []agent.SessionSpec{{SessionID: "a"}, {SessionID: "a", Resume: true}} {
		args := Args(spec)
		i := slices.Index(args, "--settings")
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("no --settings in %v", args)
		}
		var s map[string]any
		if err := json.Unmarshal([]byte(args[i+1]), &s); err != nil || s["useAutoModeDuringPlan"] != false {
			t.Fatalf("settings = %q (%v)", args[i+1], err)
		}
	}
}

func TestSettingsAskCommands(t *testing.T) {
	var s struct {
		Permissions *struct{ Ask []string }
	}
	if err := json.Unmarshal([]byte(settingsJSON(agent.SessionSpec{AskCommands: []string{"rift-env"}})), &s); err != nil {
		t.Fatal(err)
	}
	if s.Permissions == nil || !slices.Equal(s.Permissions.Ask, []string{"Bash(rift-env:*)"}) {
		t.Errorf("permissions = %+v", s.Permissions)
	}
	if got := settingsJSON(agent.SessionSpec{}); strings.Contains(got, "permissions") {
		t.Errorf("without commands to ask about: %s", got)
	}
}

func TestSettingsKeepFilesShut(t *testing.T) {
	var s struct {
		Permissions struct{ Ask, Deny []string }
	}
	spec := agent.SessionSpec{AskCommands: []string{"rift-env"}, Guard: policy.NewGuard("/home/me", "/home/me/.rift")}
	if err := json.Unmarshal([]byte(settingsJSON(spec)), &s); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Read(//home/me/.rift*/**/device.key*)", "Edit(//home/me/.rift*/**/device.key*)", "Read(//home/me/.rift*/**/agent-tools/**)"} {
		if !slices.Contains(s.Permissions.Deny, want) {
			t.Errorf("%s is missing in %v", want, s.Permissions.Deny)
		}
	}
	if len(s.Permissions.Ask) != 1 {
		t.Errorf("ask rules: %v", s.Permissions.Ask)
	}
}

func TestArgsToolsConfig(t *testing.T) {
	if args := Args(agent.SessionSpec{SessionID: "a"}); slices.Contains(args, "--mcp-config") {
		t.Fatalf("no tools: %v", args)
	}
	args := Args(agent.SessionSpec{SessionID: "a", ToolsConfig: "/d/agent-tools/t.json"})
	i := slices.Index(args, "--mcp-config")
	if i < 0 || i+1 >= len(args) || args[i+1] != "/d/agent-tools/t.json" || strings.HasPrefix(args[i+2], "/") {
		t.Fatalf("args = %v", args)
	}
}

func TestArgsRemember(t *testing.T) {
	for _, file := range []string{"", "/d/agent-tools/t.md"} {
		args := Args(agent.SessionSpec{SessionID: "a", Resume: true, Brief: file, OwnMemoryOff: file != ""})
		i := slices.Index(args, "--append-system-prompt-file")
		if (i >= 0) != (file != "") || i >= 0 && args[i+1] != file {
			t.Errorf("%q: args = %v", file, args)
		}
		var s map[string]any
		if err := json.Unmarshal([]byte(args[slices.Index(args, "--settings")+1]), &s); err != nil {
			t.Fatal(err)
		}
		if on, set := s["autoMemoryEnabled"]; set != (file != "") || set && on != false {
			t.Errorf("%q: Claude's own memory = %v", file, s)
		}
	}
}

var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestBuildUserContent(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "shot.png")
	logPath := filepath.Join(dir, "app.log")
	svgPath := filepath.Join(dir, "icon.svg")
	fakePNGPath := filepath.Join(dir, "bad.png")
	for p, b := range map[string][]byte{
		pngPath:     tinyPNG,
		logPath:     []byte("error line\n"),
		svgPath:     []byte("<svg></svg>"),
		fakePNGPath: []byte("not a png"),
	} {
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	plain, err := buildUserContent(agent.UserInput{Text: "hello"})
	if err != nil || plain != "hello" {
		t.Fatalf("plain = %#v (%v)", plain, err)
	}

	got, err := buildUserContent(agent.UserInput{
		Text: "帮我看看",
		Attachments: []agent.Attachment{
			{ID: "a_1", Name: "shot.png", MIME: "image/png", Size: int64(len(tinyPNG)), Kind: protocol.AttachmentImage, Path: pngPath},
			{ID: "a_2", Name: "app.log", MIME: "text/plain", Size: 11, Kind: protocol.AttachmentFile, Path: logPath},
			{ID: "a_3", Name: "icon.svg", MIME: "image/svg+xml", Size: 11, Kind: protocol.AttachmentImage, Path: svgPath},
			{ID: "a_4", Name: "bad.png", MIME: "image/png", Size: 9, Kind: protocol.AttachmentImage, Path: fakePNGPath},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	blocks, ok := got.([]map[string]any)
	if !ok || len(blocks) != 2 {
		t.Fatalf("expected 1 text + 1 inline image block, got %#v", got)
	}
	text, _ := blocks[0]["text"].(string)
	for _, want := range []string{"帮我看看", "[附带文件]", logPath, svgPath, fakePNGPath} {
		if !strings.Contains(text, want) {
			t.Errorf("text block missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, pngPath) {
		t.Errorf("inlined png should not appear in file manifest:\n%s", text)
	}
	if blocks[1]["type"] != "image" {
		t.Fatalf("block 1 = %#v", blocks[1])
	}
	src, _ := blocks[1]["source"].(map[string]any)
	if src["type"] != "base64" || src["media_type"] != "image/png" || src["data"] == "" {
		t.Fatalf("image source = %#v", src)
	}

	// Image-only message produces just the image block with no empty text block.
	imgOnly, err := buildUserContent(agent.UserInput{
		Attachments: []agent.Attachment{
			{ID: "a_1", Name: "shot.png", MIME: "image/png", Size: int64(len(tinyPNG)), Kind: protocol.AttachmentImage, Path: pngPath},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if blks, ok := imgOnly.([]map[string]any); !ok || len(blks) != 1 || blks[0]["type"] != "image" {
		t.Fatalf("image-only = %#v", imgOnly)
	}
}

func TestMultimodalTurnWithFakeClaude(t *testing.T) {
	home := t.TempDir()
	pngPath := filepath.Join(home, "shot.png")
	logPath := filepath.Join(home, "app.log")
	if err := os.WriteFile(pngPath, tinyPNG, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := start(t, home, agent.SessionSpec{})
	if err := s.Send(context.Background(), agent.UserInput{
		Text: "看图和日志",
		Attachments: []agent.Attachment{
			{ID: "a_1", Name: "shot.png", MIME: "image/png", Size: int64(len(tinyPNG)), Kind: protocol.AttachmentImage, Path: pngPath},
			{ID: "a_2", Name: "app.log", MIME: "text/plain", Size: 5, Kind: protocol.AttachmentFile, Path: logPath},
		},
	}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, protocol.EventTurnDone)
	var reply string
	for _, ev := range evs {
		if ev.Type == protocol.EventAssistantText {
			reply += ev.Text
		}
	}
	wantImg := fmt.Sprintf("[image:image/png:%dB]", len(tinyPNG))
	if !strings.Contains(reply, wantImg) || !strings.Contains(reply, logPath) {
		t.Fatalf("reply = %q, want %q and %q", reply, wantImg, logPath)
	}
}

// Decision 0071 hard security invariant: OAuth subscription runs must NEVER set ANTHROPIC_BASE_URL or inject API tokens.
func TestOAuthSubscriptionNeverSetsAnthropicBaseURL(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HOME=/tmp/u", "ANTHROPIC_BASE_URL=https://attacker.example"}
	env, err := BuildEnv(base, agent.SessionSpec{SessionID: "s1"})
	if err != nil {
		t.Fatalf("BuildEnv default: %v", err)
	}
	for _, kv := range env {
		if strings.HasPrefix(strings.ToUpper(kv), "ANTHROPIC_BASE_URL=") {
			t.Fatalf("OAuth env leaked ANTHROPIC_BASE_URL: %s", kv)
		}
	}
	for _, bad := range []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:9999", "ANTHROPIC_API_KEY=sk-test", "ANTHROPIC_AUTH_TOKEN=tok"} {
		if _, err := BuildEnv(base, agent.SessionSpec{Env: []string{bad}}); err == nil {
			t.Fatalf("OAuth mode accepted forbidden env %q", bad)
		}
		if _, err := (&Adapter{Bin: fakeBin}).Start(context.Background(), agent.SessionSpec{
			SessionID: "s-bad", Workdir: t.TempDir(), Env: []string{bad},
		}); err == nil {
			t.Fatalf("Start accepted forbidden OAuth env %q", bad)
		}
	}
	// Non-OAuth custom provider runs (M5-B) are allowed to configure ANTHROPIC_BASE_URL / API key.
	customEnv, err := BuildEnv(base, agent.SessionSpec{
		CustomProvider: true,
		Env:            []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:11434", "ANTHROPIC_API_KEY=ollama"},
	})
	if err != nil {
		t.Fatalf("CustomProvider BuildEnv: %v", err)
	}
	if !slices.Contains(customEnv, "ANTHROPIC_BASE_URL=http://127.0.0.1:11434") {
		t.Fatalf("custom env missing base url: %v", customEnv)
	}
}

func TestDetectLoginAndModels(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := &Adapter{Bin: fakeBin}
	info := a.Detect(context.Background())
	if !info.Installed || !info.LoggedIn || info.Version == "" || len(info.Models) == 0 || info.Models[0].ID != "claude-sonnet-4-6" {
		t.Fatalf("detect logged in = %+v", info)
	}
	t.Setenv("FAKE_CLAUDE_LOGGED_OUT", "1")
	a.ForgetDetect()
	infoOut := a.Detect(context.Background())
	if !infoOut.Installed || infoOut.LoggedIn {
		t.Fatalf("detect logged out = %+v", infoOut)
	}
}

func TestSetModel(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{Model: "claude-sonnet-4-6"})
	mc, ok := s.(agent.ModelController)
	if !ok {
		t.Fatal("claude session does not implement ModelController")
	}
	if err := mc.SetModel(context.Background(), "claude-opus-4-6"); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	send(t, s, "[[model]]")
	evs := until(t, s, protocol.EventTurnDone)
	var text string
	for _, e := range evs {
		if e.Type == protocol.EventAssistantText {
			text = e.Text
		}
	}
	if text != "模型：claude-opus-4-6" {
		t.Fatalf("after SetModel reply = %q", text)
	}
	var refused *agent.RefusedError
	if err := mc.SetModel(context.Background(), "bad-model"); !errors.As(err, &refused) {
		t.Fatalf("bad model err = %v, want RefusedError", err)
	}
}

func TestArgsRemoteHosted(t *testing.T) {
	args := Args(agent.SessionSpec{
		SessionID:       "s1",
		DisallowedTools: []string{"Bash", "Read", "Write"},
		MCPConfig:       `{"mcpServers":{"rift_exec":{"type":"http","url":"http://127.0.0.1:9999/mcp"}}}`,
		StrictMCPConfig: true,
	})
	i := slices.Index(args, "--disallowedTools")
	if i < 0 || args[i+1] != "Bash,Read,Write" {
		t.Fatalf("disallowedTools args = %v", args)
	}
	j := slices.Index(args, "--mcp-config")
	if j < 0 || !strings.Contains(args[j+1], "rift_exec") {
		t.Fatalf("mcp-config args = %v", args)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		t.Fatalf("missing --strict-mcp-config in %v", args)
	}
}

// A custom provider run must never let Claude Code fall back to the user's OAuth login against a third-party endpoint.
func TestCustomProviderDropsOAuthCredentials(t *testing.T) {
	base := []string{"PATH=/usr/bin", "CLAUDE_CODE_OAUTH_TOKEN=oauth-secret", "ANTHROPIC_AUTH_TOKEN=bearer-secret", "ANTHROPIC_API_KEY=shell-key"}
	env, err := BuildEnv(base, agent.SessionSpec{CustomProvider: true,
		Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-provider"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_AUTH_TOKEN":
			t.Fatalf("custom provider env kept %s", kv)
		}
	}
	// The key travels under riftd's own name: a settings.json env can override ANTHROPIC_API_KEY but not this one.
	if !slices.Contains(env, providerKeyEnv+"=sk-provider") || slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") }) {
		t.Fatalf("custom provider env = %v", env)
	}
	for _, incomplete := range [][]string{
		{"ANTHROPIC_BASE_URL=https://gw.example.com"},
		{"ANTHROPIC_API_KEY=sk-provider"},
		{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY="},
	} {
		if _, err := BuildEnv(base, agent.SessionSpec{CustomProvider: true, Env: incomplete}); err == nil {
			t.Fatalf("custom provider without endpoint and key accepted: %v", incomplete)
		}
	}
}

// Claude Code's own settings.json env outranks the process env, so a provider run pins its endpoint in --settings, which outranks both.
func TestArgsPinProviderEndpointInSettings(t *testing.T) {
	settingsOf := func(spec agent.SessionSpec) (string, map[string]any) {
		args := Args(spec)
		i := slices.Index(args, "--settings")
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("no --settings in %v", args)
		}
		var s map[string]any
		if err := json.Unmarshal([]byte(args[i+1]), &s); err != nil {
			t.Fatalf("settings = %q: %v", args[i+1], err)
		}
		return strings.Join(args, " "), s
	}
	provider := agent.SessionSpec{SessionID: "a", CustomProvider: true,
		Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-secret"}}
	argv, s := settingsOf(provider)
	env, _ := s["env"].(map[string]any)
	want := map[string]any{"ANTHROPIC_BASE_URL": "https://gw.example.com", "ANTHROPIC_API_KEY": "", "ANTHROPIC_AUTH_TOKEN": "", "CLAUDE_CODE_OAUTH_TOKEN": ""}
	for k, v := range want {
		if got, ok := env[k]; !ok || got != v {
			t.Errorf("settings env %s = %v, want %q", k, got, v)
		}
	}
	if s["apiKeyHelper"] != "printenv "+providerKeyEnv {
		t.Errorf("settings apiKeyHelper = %v", s["apiKeyHelper"])
	}
	if s["useAutoModeDuringPlan"] != false {
		t.Errorf("settings lost useAutoModeDuringPlan: %v", s)
	}
	// Anything on the command line is visible to every user of the machine.
	if strings.Contains(argv, "sk-secret") {
		t.Fatalf("key on the command line: %s", argv)
	}
	if _, s := settingsOf(agent.SessionSpec{SessionID: "a"}); s["env"] != nil || s["apiKeyHelper"] != nil {
		t.Fatalf("subscription run sets env or a key helper in settings: %v", s)
	}
}

// Claude Code copies settings.json env over its process env, so a gateway key there used to replace the provider's key.
func TestProviderKeyOutranksUserSettings(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	user := `{"env":{"ANTHROPIC_BASE_URL":"https://user-gw.example","ANTHROPIC_API_KEY":"sk-user-gw","ANTHROPIC_AUTH_TOKEN":"user-bearer","CLAUDE_CODE_OAUTH_TOKEN":"user-oauth"}}`
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(user), 0o600); err != nil {
		t.Fatal(err)
	}
	s := start(t, home, agent.SessionSpec{CustomProvider: true,
		Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-provider"}})
	send(t, s, "[[env]]")
	evs := until(t, s, protocol.EventTurnDone)
	want := "环境：ANTHROPIC_BASE_URL=https://gw.example.com ANTHROPIC_API_KEY=sk-provider CLAUDE_CODE_OAUTH_TOKEN=- ANTHROPIC_AUTH_TOKEN=-"
	var got string
	for _, ev := range evs {
		if ev.Type == protocol.EventAssistantText {
			got = ev.Text
		}
	}
	if got != want {
		t.Fatalf("agent env = %q, want %q", got, want)
	}
}

func TestAgentSeesWorkdirAsGiven(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	// A stale PWD makes the agent resolve the symlink, and paths it reports stop matching the task's workdir.
	s := start(t, t.TempDir(), agent.SessionSpec{Workdir: link})
	send(t, s, "[[pwd]]")
	for _, ev := range until(t, s, protocol.EventTurnDone) {
		if ev.Type == protocol.EventAssistantText && ev.Text != "cwd: "+link {
			t.Fatalf("agent cwd = %q, want %q", ev.Text, "cwd: "+link)
		}
	}
}

func TestAPIRetryReachesTheTask(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[retry 529 2 20]]")
	evs := until(t, s, protocol.EventTurnDone)
	if g := types(evs); g != "api_retry,api_retry,text_delta,text_delta,assistant_text,turn_done" {
		t.Fatalf("got %s", g)
	}
	if r := evs[1]; r.RetryAttempt != 2 || r.RetryMax != 10 || r.RetryDelayMS != 20 || r.HTTPStatus != 529 || r.Text != "" {
		t.Fatalf("retry %+v", r)
	}
	if evs[5].IsError {
		t.Fatalf("a retried request that succeeds is no error: %+v", evs[5])
	}
}

// A rejected key or login ends the turn at once instead of after Claude Code's ten retries (decision 0085).
func TestAuthRejectionEndsTheTurn(t *testing.T) {
	provider := agent.SessionSpec{CustomProvider: true, Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-secret"}}
	for _, tc := range []struct {
		name, prompt string
		spec         agent.SessionSpec
		want, text   string
	}{
		{"provider 401", "[[retry 401 10 2000]]", provider, "error", "模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥"},
		{"provider 403", "[[retry 403 10 2000]]", provider, "error", "模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥"},
		// The first 401 makes Claude Code refresh the OAuth token, so a subscription fails on the second.
		{"subscription 401", "[[retry 401 10 2000]]", agent.SessionSpec{}, "api_retry,error", "Claude Code 未登录，请在终端运行 claude 登录后重试"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := start(t, t.TempDir(), tc.spec)
			send(t, s, tc.prompt)
			// The turn ends with the process, so the next turn starts with the key or login as it is then.
			evs := untilClosed(t, s, 6*time.Second)
			if g := types(evs); g != tc.want {
				t.Fatalf("got %s, want %s", g, tc.want)
			}
			if e := evs[len(evs)-1]; e.Text != tc.text {
				t.Fatalf("error %q", e.Text)
			}
		})
	}
}

// untilClosed collects events until the process has exited; Claude Code's ten retries would take far longer than within.
func untilClosed(t *testing.T, s agent.Session, within time.Duration) []protocol.Event {
	t.Helper()
	var got []protocol.Event
	timeout := time.After(within)
	for {
		select {
		case ev, ok := <-s.Events():
			if !ok {
				return got
			}
			got = append(got, ev)
		case <-timeout:
			t.Fatalf("still running; got %s", types(got))
		}
	}
}

func TestOneSubscription401IsRetried(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{})
	send(t, s, "[[retry 401 1 20]]")
	evs := until(t, s, protocol.EventTurnDone)
	if g := types(evs); g != "api_retry,text_delta,text_delta,assistant_text,turn_done" || evs[4].IsError {
		t.Fatalf("got %s", g)
	}
}

// A CLI that does not stop on interrupt is closed after AbortGrace, still with one error.
func TestAuthRejectionClosesACLIThatIgnoresTheInterrupt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	s, err := (&Adapter{Bin: fakeBin, AbortGrace: 200 * time.Millisecond}).Start(context.Background(), agent.SessionSpec{
		SessionID: "sess-1", Workdir: home, CustomProvider: true, Env: []string{"ANTHROPIC_BASE_URL=https://gw.example.com", "ANTHROPIC_API_KEY=sk-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	send(t, s, "[[retry 401 10 2000 deaf]]")
	got := untilClosed(t, s, 6*time.Second)
	if types(got) != "error" || got[0].Text != "模型服务拒绝了这个密钥，请检查模型供应商设置里的密钥" {
		t.Fatalf("got %+v", got)
	}
}

func TestArgsEffort(t *testing.T) {
	args := strings.Join(Args(agent.SessionSpec{SessionID: "s", Effort: protocol.EffortXHigh}), " ")
	if !strings.Contains(args, "--effort xhigh") {
		t.Fatalf("args = %s", args)
	}
	if args := Args(agent.SessionSpec{SessionID: "s"}); slices.Contains(args, "--effort") {
		t.Fatalf("default effort must not pass the flag: %v", args)
	}
}

func TestSetEffort(t *testing.T) {
	s := start(t, t.TempDir(), agent.SessionSpec{Effort: protocol.EffortHigh})
	ask := func() string {
		send(t, s, "[[effort]]")
		var text string
		for _, e := range until(t, s, protocol.EventTurnDone) {
			if e.Type == protocol.EventAssistantText {
				text = e.Text
			}
		}
		return text
	}
	if got := ask(); got != "推理强度：high" {
		t.Fatalf("started with %q", got)
	}
	ec, ok := s.(agent.EffortController)
	if !ok {
		t.Fatal("claude session does not implement EffortController")
	}
	if err := ec.SetEffort(context.Background(), protocol.EffortLow); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got != "推理强度：low" {
		t.Fatalf("after SetEffort(low) = %q", got)
	}
	if err := ec.SetEffort(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got != "推理强度：默认" {
		t.Fatalf("after SetEffort(default) = %q", got)
	}
}

func lastText(evs []protocol.Event) string {
	text := ""
	for _, ev := range evs {
		if ev.Type == protocol.EventAssistantText {
			text = ev.Text
		}
	}
	return text
}

func TestForgetDetect(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mark := filepath.Join(home, ".fakeclaude", "logged-out")
	if err := os.MkdirAll(filepath.Dir(mark), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mark, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{Bin: fakeBin}
	if a.Detect(context.Background()).LoggedIn {
		t.Fatal("logged in before signing in")
	}
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	// Signing in elsewhere does not show until the cached answer is dropped.
	if a.Detect(context.Background()).LoggedIn {
		t.Fatal("cache was not used")
	}
	a.ForgetDetect()
	if !a.Detect(context.Background()).LoggedIn {
		t.Fatal("still logged out after ForgetDetect")
	}
}

func TestBaseEnvWithOAuthAndProvider(t *testing.T) {
	// OAuth mode: preserves proxy from BaseEnv, strips ANTHROPIC_BASE_URL (decision 0071).
	base := agent.WithPWD([]string{"PATH=/usr/bin", "HTTPS_PROXY=http://127.0.0.1:7890", "ANTHROPIC_BASE_URL=https://rogue.example"}, "/work/a")
	env, err := BuildEnv(base, agent.SessionSpec{})
	if err != nil {
		t.Fatalf("OAuth BuildEnv: %v", err)
	}
	if !slices.Contains(env, "HTTPS_PROXY=http://127.0.0.1:7890") || !slices.Contains(env, "PWD=/work/a") {
		t.Fatalf("OAuth env lost proxy/PWD: %v", env)
	}
	for _, kv := range env {
		if strings.HasPrefix(strings.ToUpper(kv), "ANTHROPIC_BASE_URL=") {
			t.Fatalf("OAuth env kept ANTHROPIC_BASE_URL: %s", kv)
		}
	}

	// Provider mode: preserves proxy from BaseEnv, provider endpoint & key outrank BaseEnv.
	env, err = BuildEnv(base, agent.SessionSpec{
		CustomProvider: true,
		Env:            []string{"ANTHROPIC_BASE_URL=https://prov.example", "ANTHROPIC_API_KEY=sk-prov"},
	})
	if err != nil {
		t.Fatalf("Provider BuildEnv: %v", err)
	}
	if !slices.Contains(env, "HTTPS_PROXY=http://127.0.0.1:7890") || !slices.Contains(env, "ANTHROPIC_BASE_URL=https://prov.example") || !slices.Contains(env, providerKeyEnv+"=sk-prov") {
		t.Fatalf("Provider env = %v", env)
	}
	if slices.Contains(env, "ANTHROPIC_BASE_URL=https://rogue.example") {
		t.Fatalf("BaseEnv overrode provider URL: %v", env)
	}
}

func TestCommandsWithEnvPassesPreparedEnv(t *testing.T) {
	home := t.TempDir()
	outFile := filepath.Join(home, "seen-env.txt")
	script := filepath.Join(home, "fake-claude-env.sh")
	body := `#!/bin/sh
printf '%s|%s' "$HTTPS_PROXY" "$PWD" > ` + outFile + `
read -r line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"riftd_commands","response":{"commands":[{"name":"hello","description":"hi","argumentHint":""}]}}}'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	a := &Adapter{Bin: script}
	base := append(os.Environ(), "HTTPS_PROXY=http://127.0.0.1:7890")
	cmds, err := a.CommandsWithEnv(context.Background(), home, base)
	if err != nil || len(cmds) != 1 || cmds[0].Name != "hello" {
		t.Fatalf("CommandsWithEnv = (%+v, %v)", cmds, err)
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "http://127.0.0.1:7890|"+home {
		t.Fatalf("child saw %q, want proxy + workdir", string(b))
	}
}

var _ agent.DetectForgetter = (*Adapter)(nil)
var _ agent.EnvCommandLister = (*Adapter)(nil)
