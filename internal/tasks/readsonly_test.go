package tasks

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"rift/internal/policy"
	"rift/internal/protocol"
)

func TestAutoDoesNotAskToLook(t *testing.T) {
	e := setup(t)
	other := filepath.Join(filepath.Dir(e.workdir), "other")
	sub := filepath.Join(e.workdir, "sub")
	for _, d := range []string{other, sub, filepath.Join(e.workdir, ".git")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(e.workdir, "a.go"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wd.Add(other); err != nil {
		t.Fatal(err)
	}
	pr, _ := e.wd.ProjectFor(e.workdir)
	base := protocol.Task{Workdir: pr.Path, PermissionMode: protocol.PermissionAuto}
	with := func(change func(*protocol.Task)) protocol.Task { x := base; change(&x); return x }
	agy := with(func(x *protocol.Task) { x.Agent = protocol.AgentAntigravity })
	bash := func(cmd string) map[string]any { return map[string]any{"command": cmd} }
	for _, c := range []struct {
		name  string
		task  protocol.Task
		input map[string]any
		want  policy.Outcome
	}{
		{"looking", base, bash("git status && cat a.go"), policy.Allow},
		{"doing", base, bash("go test ./..."), policy.Ask},
		{"looking, then doing", base, bash("cat a.go && rm a.go"), policy.Ask},
		{"another project, which a file tool may read", base, bash("ls " + other), policy.Ask},
		{"in ask mode", with(func(x *protocol.Task) { x.PermissionMode = protocol.PermissionAsk }), bash("git status"), policy.Ask},
		{"while planning", with(func(x *protocol.Task) { x.PlanMode = true }), bash("git status"), policy.Ask},
		{"on a borrowed agent", with(func(x *protocol.Task) { x.AgentDeviceID = "d_2" }), bash("git status"), policy.Ask},
		{"for someone it is shared with", with(func(x *protocol.Task) { x.CreatedBy = "u_2" }), bash("git status"), policy.Deny},
		{"in a chat, its own folder", with(func(x *protocol.Task) { x.Chat = true }), bash("ls"), policy.Allow},
		{"in a chat, beyond it", with(func(x *protocol.Task) { x.Chat, x.Workdir = true, filepath.Join(pr.Path, "sub") }), bash("cat ../a.go"), policy.Ask},
		{"from a folder of the project", with(func(x *protocol.Task) { x.Workdir = filepath.Join(pr.Path, "sub") }), bash("cat ../a.go"), policy.Allow},
		{"agy, elsewhere", agy, map[string]any{"command": "ls", "Cwd": other}, policy.Ask},
		{"agy, here", agy, map[string]any{"command": "ls", "Cwd": pr.Path}, policy.Allow},
		{"agy, further in", agy, map[string]any{"command": "ls", "Cwd": "sub"}, policy.Allow},
		{"agy, beside it", agy, map[string]any{"command": "ls", "Cwd": "../other"}, policy.Ask},
	} {
		x := &task{t: c.task, pending: map[string]pendingReq{}}
		x.kin = kinOf(c.task)
		x.mu.Lock()
		got, _ := e.m.decide(x, "Bash", c.input)
		x.mu.Unlock()
		if got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAutoRunsWhatOnlyLooksWithoutWaiting(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAuto, "[[bash ls]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	task = e.create(t, protocol.PermissionAuto, "[[bash touch x]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
}

func TestAlwaysAllowedGoesThroughAmongOthers(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAuto, "[[bash npx vitest run a | tail -3]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	ask := func() protocol.Event {
		t.Helper()
		evs, err := e.opt.Store.Events(ctx, task.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		for i := len(evs) - 1; i >= 0; i-- {
			if evs[i].Type == protocol.EventPermissionRequest {
				return evs[i]
			}
		}
		t.Fatal("nothing was asked")
		return protocol.Event{}
	}
	req := ask()
	if req.SuggestedPrefix != "npx vitest" {
		t.Fatalf("offers %q", req.SuggestedPrefix)
	}
	if _, err := e.m.Respond(ctx, task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: "tail"}); !isUserError(err) {
		t.Errorf("something else could be allowed for good: %v", err)
	}
	if _, err := e.m.Respond(ctx, task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: req.SuggestedPrefix}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[bash ls && npx vitest run b 2>&1 | tail -3]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if last := ask(); !last.Auto {
		t.Errorf("it was asked again: %+v", last)
	}
	e.send(t, task.ID, "[[bash npx vitest run b && touch x]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	if last := ask(); last.SuggestedPrefix != "touch x" {
		t.Errorf("offers %q", last.SuggestedPrefix)
	}
}
