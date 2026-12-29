package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/boss"
	"rift/internal/policy"
	"rift/internal/protocol"
)

// hubEnv is an env whose tasks have Rift's tools, with a boss at rest.
type hubEnv struct {
	*env
	boss protocol.Task
}

func newHub(t *testing.T) *hubEnv {
	t.Helper()
	e := setup(t)
	e.m.Close()
	e.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	e.opt.ReportDelay = 20 * time.Millisecond
	e.m = e.newManager(t)
	h := &hubEnv{env: e}
	h.boss = h.begin(t, protocol.PermissionAuto, "安排事情", lineage{role: protocol.RoleBoss})
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	return h
}

func (h *hubEnv) begin(t *testing.T, mode protocol.PermissionMode, prompt string, born lineage) protocol.Task {
	t.Helper()
	msgN++
	task, err := h.m.create(context.Background(), Creator{}, protocol.CreateTaskRequest{Workdir: h.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: mode, Prompt: prompt, ClientMsgID: fmt.Sprint("h", msgN)}, born)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// call uses a tool as the agent of task id would.
func (h *hubEnv) call(id string, req protocol.AgentHubRequest) (string, error) {
	t, err := h.m.get(id)
	if err != nil {
		return "", err
	}
	t.mu.Lock()
	token := t.toolToken
	t.mu.Unlock()
	return h.m.AgentHub(context.Background(), token, req)
}

func (h *hubEnv) must(t *testing.T, id string, req protocol.AgentHubRequest) string {
	t.Helper()
	out, err := h.call(id, req)
	if err != nil {
		t.Fatalf("%s: %v", req.Action, err)
	}
	return out
}

// start has the boss hand out work and returns the new task.
func (h *hubEnv) start(t *testing.T, text string) protocol.Task {
	t.Helper()
	before := map[string]bool{}
	all, _ := h.m.Tasks(context.Background())
	for _, x := range all {
		before[x.ID] = true
	}
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Project: "proj"})
	all, _ = h.m.Tasks(context.Background())
	for _, x := range all {
		if !before[x.ID] {
			return x
		}
	}
	t.Fatal("no new task")
	return protocol.Task{}
}

// told is every message id got that the user did not write.
func (h *hubEnv) told(t *testing.T, id string) []protocol.Event {
	t.Helper()
	return slices.DeleteFunc(find(h.events(t, id), protocol.EventUserMessage), func(ev protocol.Event) bool { return len(ev.From) == 0 })
}

func (h *hubEnv) waitTold(t *testing.T, id string, n int) []protocol.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := h.told(t, id)
		if len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("told %d times, want %d: %v", len(got), n, h.types(t, id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isUserError(err error) bool {
	var ue *UserError
	return errors.As(err, &ue)
}

func TestWorkGivenAwayIsReportedBack(t *testing.T) {
	h := newHub(t)
	child := h.start(t, "修好登录")
	if child.ParentTaskID != h.boss.ID || child.PermissionMode != protocol.PermissionAuto {
		t.Fatalf("child %+v", child)
	}
	first := find(h.events(t, child.ID), protocol.EventUserMessage)[0]
	if len(first.From) != 1 || first.From[0].TaskID != h.boss.ID {
		t.Fatalf("the work does not say where it comes from: %+v", first)
	}
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if got.From[0].TaskID != child.ID || got.From[0].Kind != protocol.MessageDone || !strings.Contains(got.Text, "收到：修好登录") || !strings.Contains(got.Text, notOrders) {
		t.Fatalf("told %+v", got)
	}
	h.wait(t, h.boss.ID, protocol.TaskIdle)

	// The user goes on with the child: that is between the two of them.
	h.send(t, child.ID, "再看看")
	h.wait(t, child.ID, protocol.TaskIdle)
	time.Sleep(150 * time.Millisecond)
	if n := len(h.told(t, h.boss.ID)); n != 1 {
		t.Fatalf("told %d times", n)
	}
	// A word from the boss asks for another report.
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "再补个测试"})
	h.waitTold(t, h.boss.ID, 2)
}

func TestReportsWaitWhileTheBossIsBusyAndComeAsOne(t *testing.T) {
	h := newHub(t)
	h.send(t, h.boss.ID, "[[slow 1500]]")
	a, b := h.start(t, "第一件"), h.start(t, "第二件")
	h.wait(t, a.ID, protocol.TaskIdle)
	h.wait(t, b.ID, protocol.TaskIdle)
	time.Sleep(100 * time.Millisecond)
	if n := len(h.told(t, h.boss.ID)); n != 0 {
		t.Fatalf("told %d times in the middle of a turn", n)
	}
	got := h.waitTold(t, h.boss.ID, 1)[0]
	if len(got.From) != 2 {
		t.Fatalf("from %+v", got.From)
	}
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	time.Sleep(150 * time.Millisecond)
	if n := len(h.told(t, h.boss.ID)); n != 1 {
		t.Fatalf("told %d times", n)
	}
}

func TestStoppedBossIsNotWoken(t *testing.T) {
	h := newHub(t)
	child := h.start(t, "[[slow 700")
	h.send(t, h.boss.ID, "[[slow 20000]]")
	if err := h.m.Interrupt(context.Background(), h.boss.ID); err != nil {
		t.Fatal(err)
	}
	h.wait(t, h.boss.ID, protocol.TaskInterrupted)
	h.wait(t, child.ID, protocol.TaskIdle)
	time.Sleep(200 * time.Millisecond)
	if n := len(h.told(t, h.boss.ID)); n != 0 {
		t.Fatal("went on although the user had stopped it")
	}
	h.send(t, h.boss.ID, "接着来")
	h.waitTold(t, h.boss.ID, 1)
}

func TestFailedStoppedAndDeletedWorkIsReportedToo(t *testing.T) {
	h := newHub(t)
	kind := func(n int) protocol.MessageKind {
		got := h.waitTold(t, h.boss.ID, n)
		h.wait(t, h.boss.ID, protocol.TaskIdle)
		return got[n-1].From[0].Kind
	}
	a := h.start(t, "一")
	if k := kind(1); k != protocol.MessageDone {
		t.Fatal(k)
	}
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: a.ID, Text: "接着"})
	if k := kind(2); k != protocol.MessageDone {
		t.Fatal(k)
	}
	// What a message says is wrapped, so the fake agent only acts on what the user sends.
	ctx := context.Background()
	for i, c := range []struct {
		prompt string
		act    func(id string)
		want   protocol.MessageKind
	}{
		{"[[crash]]", func(string) {}, protocol.MessageFailed},
		{"[[slow 20000]]", func(id string) {
			if err := h.m.Interrupt(ctx, id); err != nil {
				t.Fatal(err)
			}
		}, protocol.MessageStopped},
		// Something still going on in the background reports that it is not done yet, and later that it is gone.
		{"[[longtask bash 60000 bg]]", func(id string) {
			h.wait(t, id, protocol.TaskIdle)
			if _, err := h.m.Delete(ctx, id, DeleteOptions{StopBackground: true}); err != nil {
				t.Fatal(err)
			}
		}, protocol.MessageGone},
	} {
		n := len(h.told(t, h.boss.ID))
		c.act(h.begin(t, protocol.PermissionAll, c.prompt, lineage{parent: h.boss.ID}).ID)
		deadline := time.Now().Add(10 * time.Second)
		found := false
		for !found {
			all := h.told(t, h.boss.ID)
			for _, ev := range all[min(n, len(all)):] {
				if ev.From[len(ev.From)-1].Kind == c.want {
					found = true
				}
			}
			if !found {
				if time.Now().After(deadline) {
					t.Errorf("case %d: told %+v, want %s", i, all[min(n, len(all)):], c.want)
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		h.wait(t, h.boss.ID, protocol.TaskIdle)
	}
}

// What was owed when riftd stopped is made good once it is back, and only once.
func TestReportSurvivesARestart(t *testing.T) {
	h := newHub(t)
	child := h.begin(t, protocol.PermissionAuto, "[[crash]]", lineage{parent: h.boss.ID})
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	h.m.Close()
	// As if riftd had gone before it got to telling.
	if err := h.st.SetOwed(context.Background(), child.ID); err != nil {
		t.Fatal(err)
	}
	h.m = h.newManager(t)
	got := h.waitTold(t, h.boss.ID, 2)[1]
	if got.From[0].TaskID != child.ID || got.From[0].Kind != protocol.MessageFailed {
		t.Fatalf("told %+v", got.From)
	}
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	h.m.Close()
	h.m = h.newManager(t)
	time.Sleep(200 * time.Millisecond)
	if n := len(h.told(t, h.boss.ID)); n != 2 {
		t.Fatalf("told %d times", n)
	}
}

func TestGoingOnAloneEndsAfterAWhile(t *testing.T) {
	h := newHub(t)
	bt, err := h.m.get(h.boss.ID)
	if err != nil {
		t.Fatal(err)
	}
	bt.mu.Lock()
	bt.wakes = maxWakes - 1
	bt.mu.Unlock()
	h.start(t, "一")
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	c := h.start(t, "二")
	h.wait(t, c.ID, protocol.TaskIdle)
	h.waitEvent(t, h.boss.ID, "a notice", isType(protocol.EventNotice))
	if n := len(h.told(t, h.boss.ID)); n != 1 {
		t.Fatalf("told %d times", n)
	}
	h.send(t, h.boss.ID, "继续")
	h.waitTold(t, h.boss.ID, 2)
}

func TestOnlySoManyAtATimeAndNoDeeper(t *testing.T) {
	h := newHub(t)
	for range boss.MaxHands {
		h.begin(t, protocol.PermissionAuto, "[[slow 20000]]", lineage{parent: h.boss.ID})
	}
	if _, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "多一个", Project: "proj"}); !isUserError(err) {
		t.Fatalf("a ninth: %v", err)
	}
	child := h.begin(t, protocol.PermissionAuto, "hi", lineage{parent: h.boss.ID})
	h.wait(t, child.ID, protocol.TaskIdle)
	h.must(t, child.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "帮个忙"})
	helper := h.begin(t, protocol.PermissionAuto, "hi", lineage{parent: child.ID})
	h.wait(t, helper.ID, protocol.TaskIdle)
	if _, err := h.call(helper.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "再帮"}); err == nil {
		t.Fatal("a helper gave work away")
	}
}

func TestReachingOtherTasksAsksWhereItShould(t *testing.T) {
	h := newHub(t)
	mine := h.create(t, protocol.PermissionAsk, "用户自己开的")
	h.wait(t, mine.ID, protocol.TaskIdle)
	child := h.start(t, "派出的")
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	msg := func(to string) error {
		_, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: to, Text: "注意"})
		return err
	}
	if err := msg(child.ID); err != nil {
		t.Errorf("to its own: %v", err)
	}
	// The boss is in no project, so nobody else is near it.
	if err := msg(mine.ID); !isUserError(err) || !strings.Contains(err.Error(), "批准") {
		t.Errorf("to the user's own task: %v", err)
	}
	if n := len(h.told(t, mine.ID)); n != 0 {
		t.Fatal("it got there all the same")
	}
	// In one project they may talk; stopping is something else.
	h.wait(t, child.ID, protocol.TaskIdle)
	if _, err := h.call(child.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: mine.ID, Text: "我在改登录"}); err != nil {
		t.Errorf("within a project: %v", err)
	}
	h.waitTold(t, mine.ID, 1)
	if _, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: mine.ID}); !isUserError(err) {
		t.Errorf("stopping the user's own: %v", err)
	}
	bt, _ := h.m.get(h.boss.ID)
	bt.mu.Lock()
	h.m.approveHub(bt, "mcp__rift__message_task", map[string]any{"task_id": mine.ID})
	bt.mu.Unlock()
	if err := msg(mine.ID); err != nil {
		t.Errorf("after the user's yes: %v", err)
	}
}

func TestAskModeAsksBeforeWorkIsGivenAway(t *testing.T) {
	h := newHub(t)
	child := h.begin(t, protocol.PermissionAsk, "hi", lineage{parent: h.boss.ID})
	h.wait(t, child.ID, protocol.TaskIdle)
	req := protocol.AgentHubRequest{Action: protocol.HubStart, Text: "一"}
	if _, err := h.call(child.ID, req); !isUserError(err) {
		t.Fatalf("not asked: %v", err)
	}
	ct, _ := h.m.get(child.ID)
	ct.mu.Lock()
	h.m.approveHub(ct, "mcp__rift__start_task", map[string]any{"text": "一"})
	ct.mu.Unlock()
	h.must(t, child.ID, req)
	if _, err := h.call(child.ID, req); !isUserError(err) {
		t.Fatalf("one yes served twice: %v", err)
	}
}

func TestListAndRead(t *testing.T) {
	h := newHub(t)
	child := h.start(t, "修好登录\n先查原因")
	h.waitTold(t, h.boss.ID, 1)
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	doing, next := "正在改续期", "补测试"
	h.must(t, child.ID, protocol.AgentHubRequest{Action: protocol.HubStatus, Did: "找到了原因", Doing: &doing, Next: &next})
	list := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList})
	for _, want := range []string{child.ID, "修好登录", "你派出的", "正在改续期", "找到了原因", notOrders} {
		if !strings.Contains(list, want) {
			t.Errorf("the list lacks %q:\n%s", want, list)
		}
	}
	if strings.Contains(list, h.boss.ID+"「") {
		t.Error("lists itself")
	}
	if out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList, Query: "没有这个"}); strings.Contains(out, child.ID) {
		t.Errorf("the query found %s", out)
	}
	read := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID})
	for _, want := range []string{"先查原因", "收到：", "补测试", notOrders} {
		if !strings.Contains(read, want) {
			t.Errorf("reading lacks %q:\n%s", want, read)
		}
	}
	// Only what is named changes, and an empty word takes it away.
	none := ""
	h.must(t, child.ID, protocol.AgentHubRequest{Action: protocol.HubStatus, Next: &none})
	if c, _ := h.st.Card(context.Background(), child.ID); c.Doing != doing || c.Next != "" || len(c.Did) != 1 {
		t.Errorf("card %+v", c)
	}
	long, key := strings.Repeat("长", cardLine+1), "密码是 ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	for _, s := range []string{long, key} {
		if _, err := h.call(child.ID, protocol.AgentHubRequest{Action: protocol.HubStatus, Doing: &s}); !isUserError(err) {
			t.Errorf("took %.20q: %v", s, err)
		}
	}
}

func TestSharedUsersTasksStayOutOfSight(t *testing.T) {
	e, share, _ := sharedEnv(t)
	e.m.Close()
	e.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	e.m = e.newManager(t)
	h := &hubEnv{env: e}
	h.boss = h.begin(t, protocol.PermissionAll, "安排", lineage{role: protocol.RoleBoss})
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	amy, err := e.createAs(Creator{UserID: "u_amy", Name: "Amy"}, share, protocol.PermissionAsk, "别人的事")
	if err != nil {
		t.Fatal(err)
	}
	h.wait(t, amy.ID, protocol.TaskIdle)
	if out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList}); strings.Contains(out, amy.ID) {
		t.Errorf("listed: %s", out)
	}
	for _, a := range []protocol.HubAction{protocol.HubRead, protocol.HubMessage, protocol.HubStop} {
		if _, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: a, TaskID: amy.ID, Text: "x"}); !isUserError(err) {
			t.Errorf("%s: %v", a, err)
		}
	}
	if _, err := h.call(amy.ID, protocol.AgentHubRequest{Action: protocol.HubList}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a shared user's agent: %v", err)
	}
}

func TestWhatTheAgentIsAskedAbout(t *testing.T) {
	h := newHub(t)
	mine := h.create(t, protocol.PermissionAsk, "用户自己开的")
	h.wait(t, mine.ID, protocol.TaskIdle)
	bt, _ := h.m.get(h.boss.ID)
	for _, c := range []struct {
		mode protocol.PermissionMode
		plan bool
		tool string
		want policy.Outcome
	}{
		{protocol.PermissionAsk, false, "list_tasks", policy.Allow},
		{protocol.PermissionAsk, false, "read_task", policy.Allow},
		{protocol.PermissionAsk, false, "update_status", policy.Allow},
		{protocol.PermissionAsk, false, "start_task", policy.Ask},
		{protocol.PermissionAuto, false, "start_task", policy.Allow},
		{protocol.PermissionAll, true, "start_task", policy.Ask},
		{protocol.PermissionAuto, false, "message_task", policy.Ask},
		{protocol.PermissionAuto, false, "stop_task", policy.Ask},
		{protocol.PermissionAll, false, "stop_task", policy.Allow},
	} {
		bt.mu.Lock()
		bt.t.PermissionMode, bt.t.PlanMode = c.mode, c.plan
		got, _ := h.m.decide(bt, "mcp__rift__"+c.tool, map[string]any{"task_id": mine.ID, "text": "x"})
		bt.mu.Unlock()
		if got != c.want {
			t.Errorf("%s in %s (plan %v): %s, want %s", c.tool, c.mode, c.plan, got, c.want)
		}
	}
}

// An ordinary task of the user's sees the others and the board as well, but is no boss.
func TestOrdinaryTasksSeeTheOthers(t *testing.T) {
	h := newHub(t)
	mine := h.create(t, protocol.PermissionAll, "hi")
	h.wait(t, mine.ID, protocol.TaskIdle)
	other := h.create(t, protocol.PermissionAll, "另一个")
	h.wait(t, other.ID, protocol.TaskIdle)
	if out := h.must(t, mine.ID, protocol.AgentHubRequest{Action: protocol.HubList}); !strings.Contains(out, other.ID) {
		t.Errorf("it sees:\n%s", out)
	}
	for _, a := range []protocol.HubAction{protocol.HubWays, protocol.HubAsk} {
		if _, err := h.call(mine.ID, protocol.AgentHubRequest{Action: a}); !errors.Is(err, ErrAgentToken) {
			t.Errorf("%s: %v", a, err)
		}
	}
}
