package tasks

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
)

var apiCall = map[string]any{"method": "PUT", "path": "/v1/providers/p_1", "what": "修改模型供应商"}

// calls has task id's agent call riftd; the channel gets what came of it.
func (e *env) calls(ctx context.Context, id string) <-chan error {
	out := make(chan error, 1)
	go func() { out <- e.m.AgentCalls(ctx, id, apiCall) }()
	return out
}

// apiRequest waits until n requests of the kind were made in the task and returns the last.
func (e *env) apiRequest(t *testing.T, id string, n int) protocol.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var got []protocol.Event
		for _, ev := range find(e.events(t, id), protocol.EventPermissionRequest) {
			if ev.Tool == policy.RiftAPI {
				got = append(got, ev)
			}
		}
		if len(got) >= n {
			return got[n-1]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("the user was not asked %d times: %v", n, e.types(t, id))
	return protocol.Event{}
}

func result(t *testing.T, c <-chan error) error {
	t.Helper()
	select {
	case err := <-c:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the call never got an answer")
		return nil
	}
}

func denied(err error) bool {
	var d *APIDeniedError
	return errors.As(err, &d)
}

// The full access mode settles everything else by itself, so it is the one to try.
func TestAgentCallingRiftAsksInEveryMode(t *testing.T) {
	for _, mode := range []protocol.PermissionMode{protocol.PermissionAsk, protocol.PermissionAuto, protocol.PermissionAll} {
		e := setup(t)
		task := e.create(t, mode, "[[slow 20000]]")
		c := e.calls(context.Background(), task.ID)
		req := e.apiRequest(t, task.ID, 1)
		if req.Auto || req.Input["what"] != "修改模型供应商" {
			t.Fatalf("%s: request %+v", mode, req)
		}
		e.wait(t, task.ID, protocol.TaskWaiting)
		if _, err := e.m.SetPermissionMode(context.Background(), task.ID, protocol.PermissionAll); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-c:
			t.Fatalf("%s: answered without the user: %v", mode, err)
		case <-time.After(50 * time.Millisecond):
		}
		if _, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
			t.Fatal(err)
		}
		if err := result(t, c); err != nil {
			t.Fatalf("%s: approved, but %v", mode, err)
		}
		e.wait(t, task.ID, protocol.TaskRunning)
		// One yes is for one call.
		c = e.calls(context.Background(), task.ID)
		req = e.apiRequest(t, task.ID, 2)
		if _, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny, Message: "先别动"}); err != nil {
			t.Fatal(err)
		}
		if err := result(t, c); !denied(err) || !strings.Contains(err.Error(), "先别动") {
			t.Fatalf("%s: denied, but %v", mode, err)
		}
	}
}

func TestAllowingTheRestOfTheTask(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[slow 20000]]")
	a := e.calls(context.Background(), task.ID)
	req := e.apiRequest(t, task.ID, 1)
	b := e.calls(context.Background(), task.ID)
	e.apiRequest(t, task.ID, 2)
	if _, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysRiftAPI: true}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(result(t, a), result(t, b), e.m.AgentCalls(context.Background(), task.ID, apiCall)); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskRunning)
	other := e.create(t, protocol.PermissionAll, "[[slow 20000]]")
	e.calls(context.Background(), other.ID)
	e.apiRequest(t, other.ID, 1)
}

func TestAllowingTheRestIsForThisKindOfRequestOnly(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash ls]]")
	rid := waitingRequest(t, e, task.ID)
	_, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysRiftAPI: true})
	var ue *UserError
	if !errors.As(err, &ue) {
		t.Fatalf("got %v", err)
	}
}

func TestCallNobodyCanAnswer(t *testing.T) {
	t.Run("interrupted", func(t *testing.T) {
		e := setup(t)
		task := e.create(t, protocol.PermissionAsk, "[[slow 20000]]")
		c := e.calls(context.Background(), task.ID)
		e.apiRequest(t, task.ID, 1)
		if err := e.m.Interrupt(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		if err := result(t, c); !denied(err) {
			t.Fatal(err)
		}
	})
	t.Run("the command gave up", func(t *testing.T) {
		e := setup(t)
		task := e.create(t, protocol.PermissionAsk, "[[slow 20000]]")
		ctx, cancel := context.WithCancel(context.Background())
		c := e.calls(ctx, task.ID)
		req := e.apiRequest(t, task.ID, 1)
		cancel()
		if err := result(t, c); err == nil {
			t.Fatal("let through")
		}
		e.wait(t, task.ID, protocol.TaskRunning)
		var re *ResolvedError
		if _, err := e.m.Respond(context.Background(), task.ID, req.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); !errors.As(err, &re) {
			t.Fatalf("a card nobody waits for could still be approved: %v", err)
		}
	})
	t.Run("the turn ended", func(t *testing.T) {
		e := setup(t)
		task := e.create(t, protocol.PermissionAsk, "[[slow 600]]")
		c := e.calls(context.Background(), task.ID)
		e.apiRequest(t, task.ID, 1)
		if err := result(t, c); !denied(err) {
			t.Fatal(err)
		}
		e.wait(t, task.ID, protocol.TaskIdle)
		if err := e.m.AgentCalls(context.Background(), task.ID, apiCall); !denied(err) {
			t.Fatalf("asked outside a turn: %v", err)
		}
	})
	t.Run("no such task", func(t *testing.T) {
		if err := setup(t).m.AgentCalls(context.Background(), "t_none", apiCall); !denied(err) {
			t.Fatal(err)
		}
	})
}

func TestSharedUsersAgentIsNeverAskedAbout(t *testing.T) {
	e, share, _ := sharedEnv(t)
	task, err := e.createAs(Creator{UserID: "u_amy", Name: "Amy"}, share, protocol.PermissionAsk, "[[slow 20000]]")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.m.AgentCalls(ctx, task.ID, apiCall); !denied(err) {
		t.Fatal(err)
	}
	if reqs := find(e.events(t, task.ID), protocol.EventPermissionRequest); len(reqs) != 0 {
		t.Fatalf("asked %+v", reqs)
	}
}

func TestAgentProcessesAreTracked(t *testing.T) {
	e := setup(t)
	e.m.Close()
	var mu sync.Mutex
	live := map[int]string{}
	e.opt.AgentProcess = func(pid int, task string) func() {
		mu.Lock()
		defer mu.Unlock()
		live[pid] = task
		return func() { mu.Lock(); defer mu.Unlock(); delete(live, pid) }
	}
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	mu.Lock()
	n := len(live)
	for pid, id := range live {
		if id != task.ID || exec.Command("kill", "-0", strconv.Itoa(pid)).Run() != nil {
			t.Errorf("tracks %d for %q", pid, id)
		}
	}
	mu.Unlock()
	if n != 1 {
		t.Fatalf("%d processes tracked", n)
	}
	e.m.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n = len(live)
		mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("still tracked after it ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
