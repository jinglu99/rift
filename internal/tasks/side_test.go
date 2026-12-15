package tasks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func TestStepOutput(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 10000 bg]]")
	started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
	out, err := e.m.StepOutput(ctx, task.ID, started.ToolUseID)
	if err != nil || !strings.HasPrefix(out.Output, "第 1 行") {
		t.Fatalf("output = %+v, %v", out, err)
	}
	if _, err := e.m.StepOutput(ctx, "t_missing", started.ToolUseID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task = %v", err)
	}
	if _, err := e.m.StepOutput(ctx, task.ID, "toolu_missing"); !errors.Is(err, ErrStepNotFound) {
		t.Fatalf("unknown step = %v", err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[steps]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	quiet := find(e.events(t, task.ID), protocol.EventToolCall)
	var ue *UserError
	if _, err := e.m.StepOutput(ctx, task.ID, quiet[len(quiet)-1].ToolUseID); !errors.As(err, &ue) {
		t.Fatalf("step without a task id = %v", err)
	}
	// A step that already ended can be read once more while its process lives.
	if err := e.m.StopStep(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	e.waitEvent(t, task.ID, "task_finished", finished(protocol.StepStopped))
	if _, err := e.m.StepOutput(ctx, task.ID, started.ToolUseID); err != nil {
		t.Fatalf("output after the step ended = %v", err)
	}
	e.send(t, task.ID, "[[crash]]")
	e.wait(t, task.ID, protocol.TaskError)
	if _, err := e.m.StepOutput(ctx, task.ID, started.ToolUseID); !errors.Is(err, ErrNoProcess) {
		t.Fatalf("output after the process exited = %v", err)
	}
}

func TestStepOutputRefused(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	for _, tc := range []struct{ prompt, want string }{
		{"[[longtask bash 10000 nocontrol]]", "not available on this connection"},
		{"[[longtask agent 10000]]", "no shell or Monitor task"},
	} {
		task := e.create(t, protocol.PermissionAll, tc.prompt)
		started := e.waitEvent(t, task.ID, "task_started", isType(protocol.EventTaskStarted))
		var re *agent.RefusedError
		if _, err := e.m.StepOutput(ctx, task.ID, started.ToolUseID); !errors.As(err, &re) || !strings.Contains(re.Msg, tc.want) {
			t.Fatalf("%s: %v", tc.prompt, err)
		}
	}
	stub := setup(t, stubAdapter{})
	task := stub.create(t, protocol.PermissionAsk, "hi")
	tk, _ := stub.m.get(task.ID)
	tk.mu.Lock()
	tk.step("toolu_1").agentTaskID = "task_1"
	tk.mu.Unlock()
	var ue *UserError
	if _, err := stub.m.StepOutput(ctx, task.ID, "toolu_1"); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "不支持") {
		t.Fatalf("unsupported agent = %v", err)
	}
}

// settled waits until the side question is no longer pending.
func (e *env) settled(t *testing.T, id, qid string) protocol.SideQuestion {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		list, err := e.m.SideQuestions(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range list {
			if q.ID == qid && q.Status != protocol.SideQuestionPending {
				return q
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("side question %s still pending: %+v", qid, list)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSideQuestionLeavesTheTaskAlone(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	// A short turn: the test only needs it to still be running while the questions beside it are answered.
	task := e.create(t, protocol.PermissionAll, "[[slow 3000]]")
	e.waitEvent(t, task.ID, "text", isType(protocol.EventTextDelta))
	q, err := e.m.AskSide(ctx, task.ID, "  在做什么  ")
	if err != nil || q.Status != protocol.SideQuestionPending || q.Question != "在做什么" {
		t.Fatalf("ask = %+v, %v", q, err)
	}
	if _, err := e.m.AskSide(ctx, task.ID, "再问一个"); !errors.Is(err, ErrSideBusy) {
		t.Fatalf("second while the first is pending = %v", err)
	}
	if got := e.settled(t, task.ID, q.ID); got.Status != protocol.SideQuestionAnswered || got.Answer != "侧边回答：在做什么（带着 0 条历史）" {
		t.Fatalf("answered %+v", got)
	}
	if got, _ := e.m.Task(ctx, task.ID); got.Status != protocol.TaskRunning {
		t.Fatalf("task status %s", got.Status)
	}
	q2, err := e.m.AskSide(ctx, task.ID, "第二个")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.settled(t, task.ID, q2.ID); !strings.Contains(got.Answer, "带着 1 条历史") {
		t.Fatalf("second answer %+v", got)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	for _, ev := range e.events(t, task.ID) {
		if ev.Type == protocol.EventRaw || strings.Contains(ev.Text, "侧边") || strings.Contains(ev.Text, "第二个") {
			t.Fatalf("side question reached the task log: %+v", ev)
		}
	}
}

func TestSideQuestionFailures(t *testing.T) {
	e := setup(t)
	e.opt.SideTimeout = 300 * time.Millisecond
	e.opt.IdleTimeout = 2 * time.Second
	e.m.Close()
	e.m = e.newManager(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	var ue *UserError
	if _, err := e.m.AskSide(ctx, task.ID, "   "); !errors.As(err, &ue) {
		t.Fatalf("empty question = %v", err)
	}
	if _, err := e.m.AskSide(ctx, "t_missing", "问题"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task = %v", err)
	}
	if _, err := e.m.SideQuestions(ctx, "t_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("list of unknown task = %v", err)
	}
	for _, tc := range []struct{ q, want string }{
		{"[[refuse]]", "side_question is not supported"},
		{"[[noanswer]]", "没有给出回答"},
		{"[[slowanswer]]", "等了很久也没有回答"},
	} {
		q, err := e.m.AskSide(ctx, task.ID, tc.q)
		if err != nil {
			t.Fatal(err)
		}
		if got := e.settled(t, task.ID, q.ID); got.Status != protocol.SideQuestionFailed || !strings.Contains(got.Error, tc.want) {
			t.Fatalf("%s: %+v", tc.q, got)
		}
	}
	// Once the idle process is reaped the task cannot be asked until it runs again.
	tk, _ := e.m.get(task.ID)
	deadline := time.Now().Add(10 * time.Second)
	for {
		tk.mu.Lock()
		gone := tk.sess == nil
		tk.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("idle process not reaped")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := e.m.AskSide(ctx, task.ID, "空闲时"); !errors.Is(err, ErrSideIdle) {
		t.Fatalf("idle task = %v", err)
	}

	stub := setup(t, stubAdapter{})
	st := stub.create(t, protocol.PermissionAsk, "hi")
	if _, err := stub.m.AskSide(ctx, st.ID, "问题"); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "不支持") {
		t.Fatalf("unsupported agent = %v", err)
	}
}

func TestRestartFailsPendingSideQuestions(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.st.AddSideQuestion(ctx, task.ID, "sq_left", "上次没答完"); err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	list, err := e.m.SideQuestions(ctx, task.ID)
	if err != nil || len(list) != 1 || list[0].Status != protocol.SideQuestionFailed || !strings.Contains(list[0].Error, "riftd 重启") {
		t.Fatalf("after restart %+v, %v", list, err)
	}
}
