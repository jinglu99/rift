package tasks

import (
	"context"
	"errors"
	"testing"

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
