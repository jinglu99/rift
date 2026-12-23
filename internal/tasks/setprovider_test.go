package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// modelAdapter's sessions record, with what the entry is told, the order in which a switch happens.
type modelAdapter struct {
	specAdapter
	log  *[]string
	fail error
}

type modelSession struct {
	*stubSession
	a *modelAdapter
}

func (a *modelAdapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	s, err := a.specAdapter.Start(ctx, spec)
	return &modelSession{s.(*stubSession), a}, err
}

func (s *modelSession) SetModel(_ context.Context, model string) error {
	*s.a.log = append(*s.a.log, "agent "+model)
	return s.a.fail
}

func newSwitchRig(t *testing.T) (*env, *modelAdapter, *[]string) {
	t.Helper()
	log := &[]string{}
	ad := &modelAdapter{specAdapter: specAdapter{kind: protocol.AgentClaudeCode}, log: log}
	e := setup(t, ad, &specAdapter{kind: protocol.AgentAntigravity})
	e.opt.Provider = func(_ context.Context, taskID, id string, _ []string) (ProviderRoute, error) {
		if id != "p_glm" && id != "p_ds" {
			return ProviderRoute{}, errors.New("找不到这个模型供应商")
		}
		if taskID == "" {
			return ProviderRoute{}, nil
		}
		return ProviderRoute{Env: []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_API_KEY=tok-" + id},
			Switch: func(p, m string) { *log = append(*log, fmt.Sprintf("entry %s %s", p, m)) }}, nil
	}
	e.m.Close()
	e.m = e.newManager(t)
	return e, ad, log
}

func (e *env) createWith(t *testing.T, providerID, model string) protocol.Task {
	t.Helper()
	msgN++
	task, err := e.m.CreateAs(context.Background(), Creator{}, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: fmt.Sprint("sp", msgN), ProviderID: providerID, Model: model})
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func TestSetProviderKeepsTheRunningProcess(t *testing.T) {
	e, ad, log := newSwitchRig(t)
	ctx := context.Background()
	task := e.createWith(t, "p_glm", "glm-5")
	got, err := e.m.SetProvider(ctx, task.ID, "p_ds", "deepseek-4")
	if err != nil || got.ProviderID != "p_ds" || got.Model != "deepseek-4" || got.Status != protocol.TaskRunning {
		t.Fatalf("switched = %+v %v", got, err)
	}
	if want := []string{"entry p_glm glm-5", "entry p_ds deepseek-4", "agent deepseek-4"}; !slices.Equal(*log, want) {
		t.Fatalf("order = %q, want %q", *log, want)
	}
	if n := len(ad.specs()); n != 1 {
		t.Fatalf("the agent was started %d times", n)
	}
	if evs := find(e.events(t, task.ID), protocol.EventModel); len(evs) != 1 || evs[0].Model != "deepseek-4" {
		t.Fatalf("model events = %+v", evs)
	}

	// Stored, so the next start goes to the new provider.
	e.m.Close()
	e.m = e.newManager(t)
	if got, _ := e.m.Task(ctx, task.ID); got.ProviderID != "p_ds" || got.Model != "deepseek-4" {
		t.Fatalf("after a restart = %+v", got)
	}
	// Without a process there is only the task to change.
	if got, err := e.m.SetProvider(ctx, task.ID, "p_glm", "glm-5"); err != nil || got.ProviderID != "p_glm" || len(*log) != 3 {
		t.Fatalf("switched while nothing runs = %+v %v %q", got, err, *log)
	}
	e.send(t, task.ID, "再来")
	specs := ad.specs()
	if last := specs[len(specs)-1]; !last.Resume || last.Model != "glm-5" || !slices.Contains(last.Env, "ANTHROPIC_API_KEY=tok-p_glm") {
		t.Fatalf("next start = %+v", last)
	}
}

func TestSetProviderGoesBackWhenTheAgentRefuses(t *testing.T) {
	e, ad, log := newSwitchRig(t)
	task := e.createWith(t, "p_glm", "glm-5")
	ad.fail = errors.New("unknown model")
	if _, err := e.m.SetProvider(context.Background(), task.ID, "p_ds", "deepseek-4"); err == nil {
		t.Fatal("a refused switch went through")
	}
	if last := (*log)[len(*log)-1]; last != "entry p_glm glm-5" {
		t.Fatalf("the entry was left at %q", last)
	}
	if got, _ := e.m.Task(context.Background(), task.ID); got.ProviderID != "p_glm" || got.Model != "glm-5" {
		t.Fatalf("task = %+v", got)
	}
}

func TestSetProviderRefusals(t *testing.T) {
	e, _, log := newSwitchRig(t)
	own, glm := e.createWith(t, "", "opus"), e.createWith(t, "p_glm", "glm-5")
	before := len(*log)
	for _, c := range []struct{ name, id, provider, model, want string }{
		{"a task on the login", own.ID, "p_ds", "deepseek-4", "请新开任务"},
		{"to the login", glm.ID, "", "opus", "请选择一个供应商的模型"},
		{"no model", glm.ID, "p_ds", " ", "请选择一个供应商的模型"},
		{"unknown provider", glm.ID, "p_none", "m", "找不到这个模型供应商"},
	} {
		_, err := e.m.SetProvider(context.Background(), c.id, c.provider, c.model)
		var ue *UserError
		if !errors.As(err, &ue) || !strings.Contains(ue.Error(), c.want) {
			t.Errorf("%s = %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := e.m.SetProvider(context.Background(), "t_none", "p_ds", "m"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown task = %v", err)
	}
	if len(*log) != before {
		t.Fatalf("a refused switch reached the entry or the agent: %q", (*log)[before:])
	}
}
