package tasks

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"rift/internal/agent/claude"
	"rift/internal/protocol"
)

func TestCreateWithEffort(t *testing.T) {
	cc, agy := &specAdapter{kind: protocol.AgentClaudeCode}, &specAdapter{kind: protocol.AgentAntigravity}
	e := setup(t, cc, agy)
	create := func(kind protocol.AgentKind, effort protocol.Effort) (protocol.Task, error) {
		msgN++
		return e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: kind, PermissionMode: protocol.PermissionAsk,
			Prompt: "hi", ClientMsgID: fmt.Sprint("e", msgN), Effort: effort, ProfileID: "ap_1"})
	}
	task, err := create(protocol.AgentClaudeCode, protocol.EffortHigh)
	if err != nil {
		t.Fatal(err)
	}
	if task.Effort != protocol.EffortHigh || task.ProfileID != "ap_1" {
		t.Fatalf("task = %+v", task)
	}
	if specs := cc.specs(); len(specs) != 1 || specs[0].Effort != protocol.EffortHigh {
		t.Fatalf("specs = %+v", specs)
	}
	// Both fields survive a restart of riftd.
	if got, err := e.st.Task(context.Background(), task.ID); err != nil || got.Effort != protocol.EffortHigh || got.ProfileID != "ap_1" {
		t.Fatalf("stored = %+v, %v", got, err)
	}

	var ue *UserError
	for name, tc := range map[string]struct {
		kind   protocol.AgentKind
		effort protocol.Effort
	}{
		"unknown level":  {protocol.AgentClaudeCode, "ultra"},
		"agy has no way": {protocol.AgentAntigravity, protocol.EffortLow},
	} {
		if _, err := create(tc.kind, tc.effort); !errors.As(err, &ue) {
			t.Fatalf("%s: err = %v, want a UserError", name, err)
		}
	}
	if _, err := create(protocol.AgentAntigravity, ""); err != nil {
		t.Fatalf("agy without effort: %v", err)
	}
}

func TestSetEffort(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[effort]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := lastText(e.events(t, task.ID)); got != "推理强度：默认" {
		t.Fatalf("started with %q", got)
	}
	got, err := e.m.SetEffort(context.Background(), task.ID, protocol.EffortMax)
	if err != nil {
		t.Fatal(err)
	}
	if got.Effort != protocol.EffortMax {
		t.Fatalf("task = %+v", got)
	}
	e.send(t, task.ID, "[[effort]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	evs := e.events(t, task.ID)
	if got := lastText(evs); got != "推理强度：max" {
		t.Fatalf("after SetEffort = %q", got)
	}
	var changes []protocol.Effort
	for _, ev := range evs {
		if ev.Type == protocol.EventEffort {
			changes = append(changes, ev.Effort)
		}
	}
	if len(changes) != 1 || changes[0] != protocol.EffortMax {
		t.Fatalf("effort events = %v", changes)
	}
	if _, err := e.m.SetEffort(context.Background(), task.ID, "ultra"); err == nil {
		t.Fatal("an unknown level was accepted")
	}
	if got, _ := e.m.Task(context.Background(), task.ID); got.Effort != protocol.EffortMax {
		t.Fatalf("rejected change left effort %q", got.Effort)
	}

	// Without a running process the next start passes the level on the command line.
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.SetEffort(context.Background(), task.ID, protocol.EffortLow); err != nil {
		t.Fatal(err)
	}
	e.send(t, task.ID, "[[effort]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := lastText(e.events(t, task.ID)); got != "推理强度：low" {
		t.Fatalf("after restart = %q", got)
	}
}

func TestSetEffortRefusedForAgy(t *testing.T) {
	e := setup(t, &claude.Adapter{Bin: fakeBin}, &specAdapter{kind: protocol.AgentAntigravity})
	msgN++
	task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentAntigravity,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: fmt.Sprint("g", msgN)})
	if err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	if _, err := e.m.SetEffort(context.Background(), task.ID, protocol.EffortHigh); !errors.As(err, &ue) {
		t.Fatalf("err = %v, want a UserError", err)
	}
}
