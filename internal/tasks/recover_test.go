package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/protocol"
)

// startAdapter leaves Start to the test and offers nothing else.
type startAdapter struct {
	start func(context.Context, agent.SessionSpec) (agent.Session, error)
}

func (*startAdapter) Kind() protocol.AgentKind                  { return protocol.AgentClaudeCode }
func (*startAdapter) Detect(context.Context) protocol.AgentInfo { return protocol.AgentInfo{} }
func (*startAdapter) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
func (a *startAdapter) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	return a.start(ctx, spec)
}

var errNoClaude = errors.New("本机没有安装 Claude Code")

func TestChatWhoseAgentDoesNotStart(t *testing.T) {
	e, root := chatEnv(t)
	starts := 0
	e.m.Close()
	e.opt.Adapters = []agent.Adapter{&startAdapter{start: func(context.Context, agent.SessionSpec) (agent.Session, error) {
		starts++
		return nil, errNoClaude
	}}}
	e.m = e.newManager(t)
	ctx := context.Background()

	req := chatReq("你好")
	var ue *UserError
	if _, err := e.m.Create(ctx, req); !errors.As(err, &ue) || ue.Msg != errNoClaude.Error() {
		t.Fatalf("create = %v, want the agent's error", err)
	}
	// The folder was made for a chat that does not exist, and the request never reached an agent.
	if got := entries(t, root); len(got) != 0 {
		t.Fatalf("left chat folders: %v", got)
	}
	if list, err := e.m.Tasks(ctx); err != nil || len(list) != 0 {
		t.Fatalf("left tasks: %+v %v", list, err)
	}
	// The same client_msg_id may try again once Claude Code is back.
	e.m.Close()
	e.opt.Adapters = []agent.Adapter{&claude.Adapter{Bin: fakeBin}}
	e.m = e.newManager(t)
	task, err := e.m.Create(ctx, req)
	if err != nil || !task.Chat {
		t.Fatalf("retry with the same client_msg_id = %+v %v", task, err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := entries(t, root); len(got) != 1 {
		t.Fatalf("chat folders: %v", got)
	}
	if _, err := e.m.Create(ctx, req); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("the request that became a chat is not a duplicate: %v", err)
	}
	if starts != 1 {
		t.Fatalf("agent started %d times", starts)
	}
}

func TestChatFolderThatCannotBeRemade(t *testing.T) {
	e, root := chatEnv(t)
	ctx := context.Background()
	task := e.createChat(t, "记住这句")
	e.wait(t, task.ID, protocol.TaskIdle)

	// A file where the chats' folder used to be: the chat's own folder cannot be made under it.
	for _, p := range []string{task.Workdir, root} {
		if err := os.RemoveAll(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.m = e.newManager(t)

	msgN++
	req := protocol.SendMessageRequest{Text: "[[pwd]]", ClientMsgID: fmt.Sprint("folder", msgN)}
	var folder *ChatFolderError
	if _, err := e.m.Send(ctx, task.ID, req); !errors.As(err, &folder) || folder.Err == nil {
		t.Fatalf("send without a chat folder = %v, want a ChatFolderError", err)
	}
	if msg := folder.Error(); !strings.HasPrefix(msg, "没能创建对话文件夹：") || !strings.Contains(msg, root) {
		t.Fatalf("ChatFolderError text = %q", msg)
	}
	if got, _ := e.m.Task(ctx, task.ID); got.Status != protocol.TaskIdle {
		t.Fatalf("status = %s, want the chat left as it was: %+v", got.Status, got)
	}
	if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 1 {
		t.Fatalf("a message that was not sent is in the conversation: %+v", evs)
	}

	// Once the folder can be made again the same message goes through.
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Send(ctx, task.ID, req); err != nil {
		t.Fatalf("retry with the same client_msg_id: %v", err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	e.wantCwd(t, task.ID, task.Workdir)
	if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 2 || evs[1].Text != "[[pwd]]" {
		t.Fatalf("user messages: %+v", evs)
	}
	// A message that did go out is a duplicate, as for any other.
	if _, err := e.m.Send(ctx, task.ID, req); err != nil {
		t.Fatalf("the message that was sent is sent again: %v", err)
	} else if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 2 {
		t.Fatalf("user messages after a duplicate: %+v", evs)
	}
}

func TestAgentThatCannotBeRestarted(t *testing.T) {
	var specs []agent.SessionSpec
	var fail bool
	e := setup(t, &startAdapter{start: func(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
		specs = append(specs, spec)
		if fail {
			return nil, errNoClaude
		}
		return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
	}})
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "记住这句")
	// A restarted riftd has no process for the task, so the next message starts one with --resume.
	e.m.Close()
	e.m = e.newManager(t)
	fail = true

	msgN++
	req := protocol.SendMessageRequest{Text: "接着", ClientMsgID: fmt.Sprint("restart", msgN)}
	var ue *UserError
	if _, err := e.m.Send(ctx, task.ID, req); !errors.As(err, &ue) || ue.Msg != errNoClaude.Error() {
		t.Fatalf("send = %v, want the agent's error", err)
	}
	if last := specs[len(specs)-1]; !last.Resume || last.SessionID != task.AgentSessionID || last.Workdir != e.workdir {
		t.Fatalf("restart spec = %+v, want the task's conversation resumed", last)
	}
	got := e.wait(t, task.ID, protocol.TaskError)
	if got.LastError != errNoClaude.Error() {
		t.Fatalf("last_error = %q", got.LastError)
	}
	types := e.types(t, task.ID)
	if i, j := slices.Index(types, "error"), slices.Index(types, "status:error"); i < 0 || j < 0 || i > j {
		t.Fatalf("events %v, want the error before the task is marked failed", types)
	}
	if errs := find(e.events(t, task.ID), protocol.EventError); len(errs) != 1 || errs[0].Text != errNoClaude.Error() {
		t.Fatalf("error events: %+v", errs)
	}

	// The message never reached an agent, so it may be sent again with the same client_msg_id.
	fail = false
	if _, err := e.m.Send(ctx, task.ID, req); err != nil {
		t.Fatalf("retry with the same client_msg_id: %v", err)
	}
	e.wait(t, task.ID, protocol.TaskRunning)
	if last := specs[len(specs)-1]; !last.Resume {
		t.Fatalf("second start = %+v, want resumed as well", last)
	}
	if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 2 || evs[1].Text != "接着" {
		t.Fatalf("user messages: %+v", evs)
	}
	if _, err := e.m.Send(ctx, task.ID, req); err != nil {
		t.Fatalf("the message that was sent is sent again: %v", err)
	} else if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 2 || len(specs) != 3 {
		t.Fatalf("user messages %+v after %d starts, want the duplicate left alone", evs, len(specs))
	}
}

func TestSharedUserWhenNothingTellsWhatIsShared(t *testing.T) {
	e := setup(t)
	if e.opt.Shared != nil {
		t.Fatal("setup shares something")
	}
	ctx := context.Background()
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	if e.m.allowed("u_amy", e.workdir, "") {
		t.Fatal("a directory is allowed for a shared user without a source of shares")
	}
	var ue *UserError
	if _, err := e.createAs(amy, e.workdir, protocol.PermissionAuto, "hi"); !errors.As(err, &ue) {
		t.Fatalf("create as a shared user = %v, want refused", err)
	}
	if _, err := e.m.CommandsAs(ctx, amy, protocol.AgentClaudeCode, e.workdir); !errors.As(err, &ue) {
		t.Fatalf("commands as a shared user = %v, want refused", err)
	}
	if list, _ := e.m.Tasks(ctx); len(list) != 0 {
		t.Fatalf("tasks: %+v", list)
	}
}

func TestTaskFinishedWithoutItsStep(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAll, "hi")
	sess := ad.sess
	sess.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "toolu_bg", AgentTaskID: "at_bg", Background: true}
	sess.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "toolu_fg", AgentTaskID: "at_fg"}
	e.waitEvent(t, task.ID, "task_started", func(ev protocol.Event) bool { return ev.ToolUseID == "toolu_fg" })
	// A notification that names only the agent's task: the step is found through it.
	sess.events <- protocol.Event{Type: protocol.EventTaskFinished, AgentTaskID: "at_bg", StepStatus: protocol.StepCompleted, Text: "done"}
	sess.events <- protocol.Event{Type: protocol.EventTaskFinished, AgentTaskID: "at_unknown", StepStatus: protocol.StepStopped}
	e.waitEvent(t, task.ID, "task_finished", func(ev protocol.Event) bool { return ev.AgentTaskID == "at_unknown" })

	var finished []protocol.Event
	for _, ev := range e.events(t, task.ID) {
		if ev.Type == protocol.EventTaskFinished {
			finished = append(finished, ev)
		}
	}
	if len(finished) != 2 || finished[0].ToolUseID != "toolu_bg" || finished[1].ToolUseID != "" {
		t.Fatalf("task_finished events: %+v", finished)
	}
	// The finished step is over; the other one can still be stopped on its own.
	sess.stop = func(context.Context, string) error { return nil }
	if err := e.m.StopStep(ctx, task.ID, "toolu_bg"); !errors.Is(err, ErrStepFinished) {
		t.Fatalf("stop the finished step = %v, want ErrStepFinished", err)
	}
	if err := e.m.StopStep(ctx, task.ID, "toolu_fg"); err != nil {
		t.Fatalf("stop the running step = %v", err)
	}
}

// refuseSession is a stubSession whose Send fails while refuse is set, as when the agent's input is closing.
type refuseSession struct {
	stubSession
	refuse bool
}

func (s *refuseSession) Send(context.Context, agent.UserInput) error {
	if s.refuse {
		return errors.New("write stdin: broken pipe")
	}
	return nil
}

func queuedTexts(t *testing.T, e *env, id string) []string {
	t.Helper()
	q, err := e.st.Queue(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range q {
		out = append(out, m.Text)
	}
	return out
}

// queueIs waits for the newest queue event to show whether the queue is paused and exactly these messages.
func (e *env) queueIs(t *testing.T, id string, paused bool, want ...string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		evs := find(e.events(t, id), protocol.EventQueue)
		var last *protocol.Event
		if len(evs) > 0 {
			last = &evs[len(evs)-1]
		}
		if last != nil && last.QueuePaused == paused && len(last.Queue) == len(want) {
			same := true
			for i, m := range last.Queue {
				same = same && m.Text == want[i]
			}
			if same {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("newest queue event = %+v, want paused=%v with %v", last, paused, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQueuedMessageTheAgentDoesNotTake(t *testing.T) {
	for _, tc := range []struct {
		name string
		send func(ctx context.Context, m *Manager, id, qid string) error
	}{
		{"resume", func(ctx context.Context, m *Manager, id, _ string) error { return m.ResumeQueue(ctx, id) }},
		{"steer the second", func(ctx context.Context, m *Manager, id, qid string) error { return m.SteerQueued(ctx, id, qid) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var fail bool
			e := setup(t, &startAdapter{start: func(context.Context, agent.SessionSpec) (agent.Session, error) {
				if fail {
					return nil, errNoClaude
				}
				return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
			}})
			ctx := context.Background()
			task := e.create(t, protocol.PermissionAsk, "第一条")
			for _, m := range []struct{ id, text string }{{"q_a", "排队 A"}, {"q_b", "排队 B"}} {
				msgN++
				if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: m.text, Mode: protocol.SendQueue, ClientMsgID: m.id}); err != nil {
					t.Fatal(err)
				}
			}
			// An interrupted turn pauses the queue, and a restarted riftd has no process for the task.
			if err := e.m.Interrupt(ctx, task.ID); err != nil {
				t.Fatal(err)
			}
			e.wait(t, task.ID, protocol.TaskInterrupted)
			e.m.Close()
			e.m = e.newManager(t)

			q, err := e.st.Queue(ctx, task.ID)
			if err != nil || len(q) != 2 {
				t.Fatalf("queue before: %+v %v", q, err)
			}
			fail = true
			var ue *UserError
			if err := tc.send(ctx, e.m, task.ID, q[1].ID); !errors.As(err, &ue) || ue.Msg != errNoClaude.Error() {
				t.Fatalf("hand over a queued message without an agent = %v, want the agent's error", err)
			}
			// Neither message reached an agent, so both are still queued, in their order, and the queue waits.
			e.queueIs(t, task.ID, true, "排队 A", "排队 B")
			if got := queuedTexts(t, e, task.ID); !slices.Equal(got, []string{"排队 A", "排队 B"}) {
				t.Fatalf("queue = %v", got)
			}
			if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 1 {
				t.Fatalf("messages in the conversation: %+v", evs)
			}

			fail = false
			if err := e.m.ResumeQueue(ctx, task.ID); err != nil {
				t.Fatal(err)
			}
			e.wait(t, task.ID, protocol.TaskRunning)
			e.queueIs(t, task.ID, false, "排队 B")
			if evs := find(e.events(t, task.ID), protocol.EventUserMessage); len(evs) != 2 || evs[1].Text != "排队 A" {
				t.Fatalf("messages in the conversation: %+v", evs)
			}
		})
	}
}

func TestQueuedMessageTheRunningAgentRefuses(t *testing.T) {
	sess := &refuseSession{stubSession: stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}}
	e := setup(t, &startAdapter{start: func(context.Context, agent.SessionSpec) (agent.Session, error) { return sess, nil }})
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "第一条")
	for _, m := range []struct{ id, text string }{{"q_a", "排队 A"}, {"q_b", "排队 B"}} {
		msgN++
		if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: m.text, Mode: protocol.SendQueue, ClientMsgID: m.id}); err != nil {
			t.Fatal(err)
		}
	}
	// The turn ends well, the agent's input is already going away: the first queued message stays queued.
	sess.refuse = true
	sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	e.queueIs(t, task.ID, true, "排队 A", "排队 B")
	// The process leaves soon after its input closed, which ends the turn as interrupted.
	sess.Close()
	e.wait(t, task.ID, protocol.TaskInterrupted)
}
