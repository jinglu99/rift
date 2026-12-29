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

// scriptedAdapter hands out one session whose answers to stop and background requests the test chooses.
type scriptedAdapter struct{ sess *controlSession }

func (a *scriptedAdapter) Kind() protocol.AgentKind                  { return protocol.AgentClaudeCode }
func (a *scriptedAdapter) Detect(context.Context) protocol.AgentInfo { return protocol.AgentInfo{} }
func (a *scriptedAdapter) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
func (a *scriptedAdapter) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	a.sess = &controlSession{stubSession: stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}}
	return a.sess, nil
}

type controlSession struct {
	stubSession
	stop       func(context.Context, string) error
	background func(context.Context, string) (bool, error)
	respond    func(string, protocol.Decision)
	send       func() error
	// why gets what the agent is told with a decision.
	why func(message string)
}

func (s *controlSession) Send(context.Context, agent.UserInput) error {
	if s.send != nil {
		return s.send()
	}
	return nil
}

func (s *controlSession) StopTask(ctx context.Context, taskID string) error {
	return s.stop(ctx, taskID)
}
func (s *controlSession) BackgroundTask(ctx context.Context, toolUseID string) (bool, error) {
	return s.background(ctx, toolUseID)
}
func (s *controlSession) Respond(_ context.Context, rid string, d protocol.Decision, message string, _ map[string]any) error {
	if s.why != nil {
		s.why(message)
	}
	if s.respond != nil {
		s.respond(rid, d)
	}
	return nil
}

func TestStepControlAnswers(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "hi")
	sess := ad.sess
	sess.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "toolu_step", AgentTaskID: "at_1"}
	sess.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "toolu_orphan"}
	step := func(ev protocol.Event) bool {
		return ev.Type == protocol.EventTaskStarted && ev.ToolUseID == "toolu_orphan"
	}
	e.waitEvent(t, task.ID, "task_started", step)

	var ue *UserError
	var re *agent.RefusedError
	// A step the agent did not tie to one of its tasks can only be stopped with the whole turn.
	if err := e.m.StopStep(ctx, task.ID, "toolu_orphan"); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "不能单独终止") {
		t.Fatalf("stop a step without an agent task = %v", err)
	}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"no answer in time", context.DeadlineExceeded, "Claude Code 10 秒内没有应答"},
		{"agent already gone", agent.ErrClosed, "Claude Code 已退出"},
	} {
		sess.stop = func(context.Context, string) error { return tc.err }
		sess.background = func(context.Context, string) (bool, error) { return false, tc.err }
		if err := e.m.StopStep(ctx, task.ID, "toolu_step"); !errors.As(err, &re) || re.Msg != tc.want {
			t.Errorf("stop, %s: %v", tc.name, err)
		}
		if err := e.m.BackgroundStep(ctx, task.ID, "toolu_step"); !errors.As(err, &re) || re.Msg != tc.want {
			t.Errorf("background, %s: %v", tc.name, err)
		}
	}
	// Any other failure is the agent's own answer and is passed on unchanged.
	own := errors.New("control request failed")
	sess.stop = func(context.Context, string) error { return own }
	if err := e.m.StopStep(ctx, task.ID, "toolu_step"); !errors.Is(err, own) {
		t.Fatalf("stop, other failure: %v", err)
	}

	var stopped string
	sess.stop = func(_ context.Context, taskID string) error { stopped = taskID; return nil }
	if err := e.m.StopStep(ctx, task.ID, "toolu_step"); err != nil || stopped != "at_1" {
		t.Fatalf("stop: %v (agent task %q)", err, stopped)
	}
	sess.background = func(context.Context, string) (bool, error) { return false, nil }
	if err := e.m.BackgroundStep(ctx, task.ID, "toolu_step"); !errors.As(err, &re) || !strings.Contains(re.Msg, "没有把这一步转到后台") {
		t.Fatalf("background refused by the agent: %v", err)
	}
	var moved string
	sess.background = func(_ context.Context, toolUseID string) (bool, error) { moved = toolUseID; return true, nil }
	if err := e.m.BackgroundStep(ctx, task.ID, "toolu_step"); err != nil || moved != "toolu_step" {
		t.Fatalf("background: %v (step %q)", err, moved)
	}
	bg := e.waitEvent(t, task.ID, "task_started in background", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventTaskStarted && ev.ToolUseID == "toolu_step" && ev.Background && ev.AgentTaskID == "at_1"
	})
	if n := len(find(e.events(t, task.ID), protocol.EventTaskStarted)); n != 3 || bg.Seq == 0 {
		t.Fatalf("%d task_started events, want the two starts and one move to the background", n)
	}
	if err := e.m.BackgroundStep(ctx, task.ID, "toolu_step"); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "已经在后台") {
		t.Fatalf("background twice: %v", err)
	}
}

func TestTwoOpenRequestsKeepTheTaskWaiting(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "hi")
	sess := ad.sess
	answered := map[string]protocol.Decision{}
	sess.respond = func(rid string, d protocol.Decision) { answered[rid] = d }
	for _, rid := range []string{"r1", "r2"} {
		sess.events <- protocol.Event{Type: protocol.EventPermissionRequest, RequestID: rid, Tool: "Bash", Input: map[string]any{"command": "sleep " + rid}}
	}
	e.waitEvent(t, task.ID, "second permission request", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventPermissionRequest && ev.RequestID == "r2"
	})
	allow := protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}
	if _, err := e.m.Respond(ctx, task.ID, "r1", allow); err != nil {
		t.Fatal(err)
	}
	if len(answered) != 1 {
		t.Fatalf("the agent got %d answers after the first reply", len(answered))
	}
	// The second request is recorded right after it is logged, so answering it may need one more moment.
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := e.m.Respond(ctx, task.ID, "r2", allow)
		if err == nil {
			break
		}
		if !errors.Is(err, ErrNotFound) || time.Now().After(deadline) {
			t.Fatalf("answer the second request: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.wait(t, task.ID, protocol.TaskRunning)
	// Settling one of two open requests changes nothing on its own; the turn resumes after the last one.
	if got, want := strings.Join(e.types(t, task.ID), " "),
		"user_message permission_request status:waiting permission_request permission_resolved permission_resolved status:running"; got != want {
		t.Fatalf("events %s\nwant   %s", got, want)
	}
	if answered["r1"] != protocol.DecisionAllow || answered["r2"] != protocol.DecisionAllow {
		t.Fatalf("answers that reached the agent: %v", answered)
	}
}
