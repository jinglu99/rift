package tasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (e *env) sendMode(t *testing.T, id, text string, mode protocol.SendMode) protocol.SendMessageResponse {
	t.Helper()
	msgN++
	resp, err := e.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint("m", msgN), Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func (e *env) enqueue(t *testing.T, id, text string) string {
	t.Helper()
	resp := e.sendMode(t, id, text, protocol.SendQueue)
	if resp.Queued == nil || resp.Queued.Text != text {
		t.Fatalf("not queued: %+v", resp)
	}
	return resp.Queued.ID
}

func (e *env) userTexts(t *testing.T, id string) []string {
	var out []string
	for _, ev := range find(e.events(t, id), protocol.EventUserMessage) {
		out = append(out, ev.Text)
	}
	return out
}

// lastQueue returns the texts and pause state of the newest queue event.
func (e *env) lastQueue(t *testing.T, id string) ([]string, bool) {
	t.Helper()
	qs := find(e.events(t, id), protocol.EventQueue)
	if len(qs) == 0 {
		t.Fatal("no queue event")
	}
	last := qs[len(qs)-1]
	var texts []string
	for _, q := range last.Queue {
		texts = append(texts, q.Text)
	}
	return texts, last.QueuePaused
}

func (e *env) waitStreaming(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(find(e.events(t, id), protocol.EventTextDelta)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("no streaming text")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *env) waitUserTexts(t *testing.T, id string, want ...string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !slices.Equal(e.userTexts(t, id), want) {
		if time.Now().After(deadline) {
			t.Fatalf("user messages %q, want %q; events %v", e.userTexts(t, id), want, e.types(t, id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQueueWaitsForApprovalThenSendsInOrder(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash ls]]")
	rid := waitingRequest(t, e, task.ID)
	e.enqueue(t, task.ID, "第一条")
	e.enqueue(t, task.ID, "第二条")
	if q, paused := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"第一条", "第二条"}) || paused {
		t.Fatalf("queue %q paused %v", q, paused)
	}
	time.Sleep(200 * time.Millisecond)
	if got := e.userTexts(t, task.ID); len(got) != 1 {
		t.Fatalf("sent while waiting for approval: %q", got)
	}
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.waitUserTexts(t, task.ID, "[[bash ls]]", "第一条", "第二条")
	e.wait(t, task.ID, protocol.TaskIdle)
	if q, _ := e.lastQueue(t, task.ID); len(q) != 0 {
		t.Fatalf("queue left %q", q)
	}
	if n := len(find(e.events(t, task.ID), protocol.EventTurnDone)); n != 3 {
		t.Fatalf("%d turns, want 3", n)
	}
}

func TestInterruptPausesQueueUntilResumed(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[slow]]")
	e.waitStreaming(t, task.ID)
	e.enqueue(t, task.ID, "排着的")
	if err := e.m.Interrupt(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskInterrupted)
	time.Sleep(200 * time.Millisecond)
	if q, paused := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"排着的"}) || !paused {
		t.Fatalf("queue %q paused %v", q, paused)
	}
	if got := e.userTexts(t, task.ID); len(got) != 1 {
		t.Fatalf("sent after interrupt: %q", got)
	}
	if err := e.m.ResumeQueue(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.waitUserTexts(t, task.ID, "[[slow]]", "排着的")
	e.wait(t, task.ID, protocol.TaskIdle)
	if q, paused := e.lastQueue(t, task.ID); len(q) != 0 || paused {
		t.Fatalf("after resume: queue %q paused %v", q, paused)
	}
}

func TestFailedTurnPausesQueue(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash ls]]")
	rid := waitingRequest(t, e, task.ID)
	e.enqueue(t, task.ID, "[[crash]]")
	e.enqueue(t, task.ID, "[[recall]]")
	if _, err := e.m.Respond(context.Background(), task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskError)
	time.Sleep(200 * time.Millisecond)
	if q, paused := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"[[recall]]"}) || !paused {
		t.Fatalf("queue %q paused %v", q, paused)
	}
	if err := e.m.ResumeQueue(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.waitUserTexts(t, task.ID, "[[bash ls]]", "[[crash]]", "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestEditWithdrawAndSentMessagesConflict(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash ls]]")
	rid := waitingRequest(t, e, task.ID)
	a := e.enqueue(t, task.ID, "a")
	b := e.enqueue(t, task.ID, "b")
	c := e.enqueue(t, task.ID, "c")
	if err := e.m.EditQueued(ctx, task.ID, a, "  a 改过  "); err != nil {
		t.Fatal(err)
	}
	var ue *UserError
	if err := e.m.EditQueued(ctx, task.ID, a, " "); !errors.As(err, &ue) {
		t.Fatalf("empty edit: %v", err)
	}
	if err := e.m.WithdrawQueued(ctx, task.ID, b); err != nil {
		t.Fatal(err)
	}
	if err := e.m.EditQueued(ctx, task.ID, b, "x"); !errors.Is(err, ErrQueuedGone) {
		t.Fatalf("edit withdrawn: %v", err)
	}
	if err := e.m.WithdrawQueued(ctx, task.ID, b); !errors.Is(err, ErrQueuedGone) {
		t.Fatalf("withdraw twice: %v", err)
	}
	if err := e.m.SteerQueued(ctx, task.ID, c); !errors.Is(err, ErrWaiting) {
		t.Fatalf("steer while waiting: %v", err)
	}
	if q, _ := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"a 改过", "c"}) {
		t.Fatalf("queue %q", q)
	}
	if _, err := e.m.Respond(ctx, task.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	e.waitUserTexts(t, task.ID, "[[bash ls]]", "a 改过", "c")
	e.wait(t, task.ID, protocol.TaskIdle)
	for name, err := range map[string]error{
		"edit":     e.m.EditQueued(ctx, task.ID, a, "再改"),
		"withdraw": e.m.WithdrawQueued(ctx, task.ID, c),
		"steer":    e.m.SteerQueued(ctx, task.ID, a),
	} {
		if !errors.Is(err, ErrQueuedGone) {
			t.Errorf("%s after sent: %v", name, err)
		}
	}
	if err := e.m.EditQueued(ctx, "t_missing", a, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: %v", err)
	}
}

func TestSteerQueuedGoesIntoRunningTurn(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[slow]]")
	q := e.enqueue(t, task.ID, "插一句")
	e.enqueue(t, task.ID, "之后再说")
	if err := e.m.SteerQueued(context.Background(), task.ID, q); err != nil {
		t.Fatal(err)
	}
	if got := e.userTexts(t, task.ID); !slices.Equal(got, []string{"[[slow]]", "插一句"}) {
		t.Fatalf("user messages %q", got)
	}
	if tk, _ := e.m.Task(context.Background(), task.ID); tk.Status != protocol.TaskRunning {
		t.Fatalf("status %s", tk.Status)
	}
	if q, _ := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"之后再说"}) {
		t.Fatalf("queue %q", q)
	}
}

func TestQueueSurvivesRestartPaused(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.send(t, task.ID, "[[bash ls]]")
	waitingRequest(t, e, task.ID)
	e.enqueue(t, task.ID, "[[recall]]")
	e.m.Close()
	e.m = e.newManager(t)
	e.wait(t, task.ID, protocol.TaskInterrupted)
	if q, paused := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"[[recall]]"}) || !paused {
		t.Fatalf("after restart: queue %q paused %v", q, paused)
	}
	if err := e.m.ResumeQueue(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	e.waitUserTexts(t, task.ID, "你好", "[[bash ls]]", "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestQueueModeWhenIdleSendsAtOnce(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "你好")
	e.wait(t, task.ID, protocol.TaskIdle)
	if resp := e.sendMode(t, task.ID, "直接发", protocol.SendQueue); resp.Queued != nil {
		t.Fatalf("queued while idle: %+v", resp)
	}
	e.waitUserTexts(t, task.ID, "你好", "直接发")
	var ue *UserError
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "x", ClientMsgID: "bad-mode", Mode: "later"}); !errors.As(err, &ue) {
		t.Fatalf("bad mode: %v", err)
	}
}

func TestDuplicateQueuedMessageIsKeptOnce(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	task := e.create(t, protocol.PermissionAsk, "[[bash ls]]")
	waitingRequest(t, e, task.ID)
	req := protocol.SendMessageRequest{Text: "一次", ClientMsgID: "same", Mode: protocol.SendQueue}
	for range 2 {
		if _, err := e.m.Send(ctx, task.ID, req); err != nil {
			t.Fatal(err)
		}
	}
	if q, _ := e.lastQueue(t, task.ID); !slices.Equal(q, []string{"一次"}) {
		t.Fatalf("queue %q", q)
	}
}
