package tasks

import (
	"context"
	"errors"
	"testing"
	"time"

	"rift/internal/protocol"
)

// waitContext waits until the task carries this many context tokens.
func (e *env) waitContext(t *testing.T, id string, tokens int64) protocol.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		task, err := e.m.Task(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if task.ContextTokens == tokens {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("context tokens %d, want %d", task.ContextTokens, tokens)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *env) waitReaped(t *testing.T, id string) {
	t.Helper()
	tk, err := e.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		tk.mu.Lock()
		gone := tk.sess == nil
		tk.mu.Unlock()
		if gone {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("idle process not reaped")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestContextIsReadAfterEachTurn(t *testing.T) {
	e := setup(t)
	notices, stop := e.m.Subscribe(256)
	defer stop()
	task := e.create(t, protocol.PermissionAsk, "你好")
	got := e.waitContext(t, task.ID, 21500)
	if got.ContextMaxTokens != 200000 {
		t.Fatalf("task = %+v", got)
	}
	pushed := false
	for !pushed {
		select {
		case n := <-notices:
			pushed = n.Task != nil && n.Task.ID == task.ID && n.Task.ContextTokens == 21500
		case <-time.After(5 * time.Second):
			t.Fatal("the usage was not pushed with the task")
		}
	}
	if stored, err := e.st.Task(context.Background(), task.ID); err != nil || stored.ContextTokens != 21500 || stored.ContextMaxTokens != 200000 {
		t.Fatalf("stored = %+v %v", stored, err)
	}

	live, err := e.m.Context(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !live.Live || live.Tokens != 21500 || live.MaxTokens != 200000 || len(live.Categories) != 4 {
		t.Fatalf("live = %+v", live)
	}
	e.send(t, task.ID, "[[context 170000]]")
	e.waitContext(t, task.ID, 170000)
	if _, err := e.m.Context(context.Background(), "t_missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task = %v", err)
	}
}

// Once the process is gone the usage read when the last turn ended is returned, marked as not live.
func TestContextAfterTheProcessIsGone(t *testing.T) {
	e := setup(t)
	e.m.Close()
	e.opt.IdleTimeout = 100 * time.Millisecond
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.waitContext(t, task.ID, 21500)
	e.waitReaped(t, task.ID)
	got, err := e.m.Context(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Live || got.Tokens != 21500 || got.MaxTokens != 200000 || got.Percent != 10.75 || got.Categories != nil {
		t.Fatalf("stored = %+v", got)
	}
}

// A read that fails keeps what was read before.
func TestContextReadFailureKeepsTheLastValue(t *testing.T) {
	e := setup(t)
	e.m.Close()
	e.opt.IdleTimeout = 100 * time.Millisecond
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.waitContext(t, task.ID, 21500)
	e.waitReaped(t, task.ID)

	t.Setenv("FAKE_CLAUDE_CONTEXT", "refuse")
	e.send(t, task.ID, "[[slow 500]]")
	e.wait(t, task.ID, protocol.TaskRunning)
	got, err := e.m.Context(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Live || got.Tokens != 21500 {
		t.Fatalf("refused live read = %+v", got)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	time.Sleep(300 * time.Millisecond)
	if task, _ := e.m.Task(context.Background(), task.ID); task.ContextTokens != 21500 || task.ContextMaxTokens != 200000 {
		t.Fatalf("after a refused read = %+v", task)
	}
}

func TestContextUnsupported(t *testing.T) {
	ctx := context.Background()
	agy := &specAdapter{kind: protocol.AgentAntigravity}
	e := setup(t, agy)
	msgN++
	task, err := e.m.Create(ctx, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentAntigravity, PermissionMode: protocol.PermissionAsk,
		Prompt: "hi", ClientMsgID: "agy-context"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Context(ctx, task.ID); !errors.Is(err, ErrContextUnsupported) {
		t.Fatalf("agy = %v", err)
	}

	// A Claude Code task whose agent runs on another device cannot be asked from here.
	remote, err := e.st.CreateTask(ctx, protocol.Task{ID: "t_remote", Workdir: e.workdir, Agent: protocol.AgentClaudeCode, AgentDeviceID: "dev_other",
		Status: protocol.TaskIdle, PermissionMode: protocol.PermissionAsk, Title: "远端"})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	if _, err := e.m.Context(ctx, remote.ID); !errors.Is(err, ErrContextUnsupported) {
		t.Fatalf("remote agent = %v", err)
	}
}
