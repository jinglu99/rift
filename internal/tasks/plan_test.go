package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func (e *env) createPlan(t *testing.T, mode protocol.PermissionMode, prompt string) protocol.Task {
	t.Helper()
	msgN++
	task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: mode, Prompt: prompt, ClientMsgID: fmt.Sprint("c", msgN), Plan: true})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func lastSaid(t *testing.T, e *env, id string) string {
	t.Helper()
	says := find(e.events(t, id), protocol.EventAssistantText)
	if len(says) == 0 {
		t.Fatalf("nothing said: %v", e.types(t, id))
	}
	return says[len(says)-1].Text
}

func planModes(evs []protocol.Event) []bool {
	var out []bool
	for _, ev := range find(evs, protocol.EventPlanMode) {
		out = append(out, ev.PlanMode)
	}
	return out
}

func argvLog(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".fakeclaude", "argv.log"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestPlanFirstWaitsForApprovalThenReturnsToTheTaskMode(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.createPlan(t, protocol.PermissionAll, "加个登录")
	if !task.PlanMode {
		t.Fatalf("created %+v", task)
	}
	rid := waitingRequest(t, e, task.ID)
	if got := argvLog(t)[0]; !strings.Contains(got, "--permission-mode plan") {
		t.Fatalf("argv %s", got)
	}
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	done := e.wait(t, task.ID, protocol.TaskIdle)
	if done.PlanMode || lastSaid(t, e, task.ID) != "开始按计划做" {
		t.Fatalf("after approval %+v, said %q", done, lastSaid(t, e, task.ID))
	}
	if got := planModes(e.events(t, task.ID)); fmt.Sprint(got) != "[false]" {
		t.Fatalf("plan_mode events %v", got)
	}
	// Back in "all", a command is approved without asking.
	e.send(t, task.ID, "[[bash ls]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
	if last := res[len(res)-1]; last.Reason != protocol.ResolvedByPolicy || last.Decision != protocol.DecisionAllow {
		t.Fatalf("command after approval: %+v", last)
	}
}

func TestPlanningAlwaysAsksTheUser(t *testing.T) {
	for _, mode := range []protocol.PermissionMode{protocol.PermissionAll, protocol.PermissionAuto} {
		t.Run(string(mode), func(t *testing.T) {
			e := setup(t)
			task := e.createPlan(t, mode, "[[bash touch a.txt]]")
			rid := waitingRequest(t, e, task.ID)
			req := find(e.events(t, task.ID), protocol.EventPermissionRequest)
			if req[len(req)-1].Tool != "Bash" || rid == "" {
				t.Fatalf("%+v", req)
			}
			if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 0 {
				t.Fatalf("decided for the user: %+v", res)
			}
		})
	}
}

func TestSetPlanModeOnARunningSession(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	got, err := e.m.SetPlanMode(ctx, task.ID, true)
	if err != nil || !got.PlanMode {
		t.Fatalf("%+v %v", got, err)
	}
	e.send(t, task.ID, "加个登录")
	rid := waitingRequest(t, e, task.ID)
	if req := find(e.events(t, task.ID), protocol.EventPermissionRequest); req[len(req)-1].Tool != "ExitPlanMode" {
		t.Fatalf("%+v", req)
	}
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "先不做"}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if got, err = e.m.SetPlanMode(ctx, task.ID, false); err != nil || got.PlanMode {
		t.Fatalf("%+v %v", got, err)
	}
	e.send(t, task.ID, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	if said := lastSaid(t, e, task.ID); said != "收到：你好" {
		t.Fatalf("said %q", said)
	}
	if got := planModes(e.events(t, task.ID)); fmt.Sprint(got) != "[true false]" {
		t.Fatalf("plan_mode events %v", got)
	}
	if _, err := e.m.SetPlanMode(ctx, "t_nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}
}

func TestPlanModeSurvivesRestartAndIsPassedOnResume(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.m.Close()
	e.m = e.newManager(t)
	got, err := e.m.SetPlanMode(ctx, task.ID, true)
	if err != nil || !got.PlanMode {
		t.Fatalf("%+v %v", got, err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	if got, _ := e.m.Task(ctx, task.ID); !got.PlanMode {
		t.Fatalf("after restart %+v", got)
	}
	e.send(t, task.ID, "加个登录")
	waitingRequest(t, e, task.ID)
	argv := argvLog(t)
	if last := argv[len(argv)-1]; !strings.Contains(last, "--resume") || !strings.Contains(last, "--permission-mode plan") {
		t.Fatalf("argv %s", last)
	}
}

func TestEnterPlanModeAsksUnlessAllAllowed(t *testing.T) {
	ctx := context.Background()
	t.Run("approve", func(t *testing.T) {
		e := setup(t)
		task := e.create(t, protocol.PermissionAuto, "[[enterplan]]")
		rid := waitingRequest(t, e, task.ID)
		if req := find(e.events(t, task.ID), protocol.EventPermissionRequest); req[len(req)-1].Tool != "EnterPlanMode" {
			t.Fatalf("%+v", req)
		}
		if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
			t.Fatal(err)
		}
		if got := e.wait(t, task.ID, protocol.TaskIdle); !got.PlanMode {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("deny", func(t *testing.T) {
		e := setup(t)
		task := e.create(t, protocol.PermissionAsk, "[[enterplan]]")
		rid := waitingRequest(t, e, task.ID)
		if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "直接做"}); err != nil {
			t.Fatal(err)
		}
		got := e.wait(t, task.ID, protocol.TaskIdle)
		if got.PlanMode || !strings.Contains(lastSaid(t, e, task.ID), "直接做") {
			t.Fatalf("%+v said %q", got, lastSaid(t, e, task.ID))
		}
	})
	t.Run("all", func(t *testing.T) {
		e := setup(t)
		task := e.create(t, protocol.PermissionAll, "[[enterplan]]")
		if got := e.wait(t, task.ID, protocol.TaskIdle); !got.PlanMode {
			t.Fatalf("%+v", got)
		}
		if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Reason != protocol.ResolvedByPolicy {
			t.Fatalf("%+v", res)
		}
	})
}

func TestSetPlanModeNeedsAnAgentThatPlans(t *testing.T) {
	e := setup(t, stubAdapter{})
	task := e.create(t, protocol.PermissionAsk, "hi")
	var ue *UserError
	if _, err := e.m.SetPlanMode(context.Background(), task.ID, true); !errors.As(err, &ue) {
		t.Fatalf("err = %v", err)
	}
}
