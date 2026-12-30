package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/agent/claude"
	"rift/internal/protocol"
)

// brokeOnce leaves in the log of a task what riftd up to 0.1.8 did when it had the agent go on with a conversation
// that was never there.
func (e *env) brokeOnce(t *testing.T, id, text string) {
	t.Helper()
	ctx := context.Background()
	const why = "这一轮没有正常结束"
	for _, ev := range []protocol.Event{
		{Type: protocol.EventUserMessage, Text: text, AgentMsgID: newUUID()},
		{Type: protocol.EventStatus, Status: protocol.TaskRunning},
		{Type: protocol.EventTurnDone, IsError: true},
		{Type: protocol.EventStatus, Status: protocol.TaskError, Text: why},
		{Type: protocol.EventError, Text: "Claude Code 意外退出（退出码 1）"},
	} {
		ev.TaskID = id
		if _, err := e.st.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	task, err := e.st.Task(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	task.Status, task.LastError = protocol.TaskError, why
	if _, err := e.st.UpdateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
}

// newcomers are a boss nobody has spoken to and a talk beside it.
func (b *bossed) newcomers(t *testing.T) map[string]string {
	t.Helper()
	boss, err := b.m.StartBoss(context.Background(), "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	chat, err := b.m.StartBossChat(context.Background(), "personal")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"the boss": boss.ID, "a talk beside it": chat.ID}
}

// files are those the agents keep conversation id in.
func (e *env) files(t *testing.T, id string) []string {
	t.Helper()
	task, err := e.st.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Dir(e.workdir)
	var out []string
	for _, at := range []string{filepath.Join(home, ".fakeclaude", task.AgentSessionID+"*"), filepath.Join(home, ".claude", "projects", "*", task.AgentSessionID+".jsonl")} {
		found, err := filepath.Glob(at)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, found...)
	}
	return out
}

func (e *env) forget(t *testing.T, id string) {
	t.Helper()
	for _, f := range e.files(t, id) {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAConversationNobodySpokeInGoesOnAfterARestart(t *testing.T) {
	b := newBossed(t)
	ids := b.newcomers(t)
	b.restart(t)
	for who, id := range ids {
		if got := b.ask(t, id, "第一句"); !strings.Contains(got, "第一句") {
			t.Errorf("%s answers %q", who, got)
		}
	}
	b.restart(t)
	for who, id := range ids {
		if got := b.ask(t, id, "[[recall]]"); got != "上一条：第一句" {
			t.Errorf("after another restart %s knows %q", who, got)
		}
	}
}

func TestAConversationThatBrokeGoesOnAgain(t *testing.T) {
	b := newBossed(t)
	ids := b.newcomers(t)
	b.m.Close()
	for _, id := range ids {
		b.brokeOnce(t, id, "帮我看看登录")
		b.brokeOnce(t, id, "在吗")
	}
	b.m = b.newManager(t)
	for who, id := range ids {
		b.ask(t, id, "现在呢")
		got := b.ask(t, id, "[[recall]]")
		at := -1
		for _, want := range []string{"还没有收到过", "帮我看看登录", "在吗", "下面是这次的消息", "现在呢"} {
			i := strings.Index(got, want)
			if i <= at {
				t.Errorf("%s was told %q, want %q in it, in order", who, got, want)
			}
			at = i
		}
		if strings.Contains(b.ask(t, id, "[[recall]]"), "帮我看看登录") {
			t.Errorf("%s is told a second time", who)
		}
		msgs := find(b.events(t, id), protocol.EventUserMessage)
		if len(msgs) != 5 || msgs[2].Text != "现在呢" {
			t.Errorf("%s shows the user %+v", who, msgs)
		}
	}
}

// A talk beside a boss that was spoken to begins with what that knew, also after a restart.
func TestATalkKeepsWhatTheBossKnewOverARestart(t *testing.T) {
	b := newBossed(t)
	chat, err := b.m.StartBossChat(context.Background(), "work")
	if err != nil {
		t.Fatal(err)
	}
	b.restart(t)
	if got := b.ask(t, chat.ID, "[[recall]]"); got != "上一条：你好" {
		t.Errorf("it knows %q", got)
	}
}

// Only a conversation that never was begins anew: every other failure stays one the user sees.
func TestALostConversationDoesNotBeginAnew(t *testing.T) {
	stays := func(t *testing.T, b *bossed, id string) {
		t.Helper()
		for _, text := range []string{"接着", "再试"} {
			b.send(t, id, text)
			b.wait(t, id, protocol.TaskError)
			eventuallyTrue(t, "its process is gone", func() (gone bool) {
				b.lockTask(t, id, func(x *task) { gone = x.sess == nil })
				return gone
			})
		}
		if files := b.files(t, id); len(files) != 0 {
			t.Errorf("a new conversation began: %v", files)
		}
	}
	t.Run("one that was answered", func(t *testing.T) {
		b := newBossed(t)
		b.m.Close()
		b.forget(t, b.boss.ID)
		b.m = b.newManager(t)
		stays(t, b, b.boss.ID)
	})
	t.Run("a talk that was to know what the boss knew", func(t *testing.T) {
		b := newBossed(t)
		chat, err := b.m.StartBossChat(context.Background(), "work")
		if err != nil {
			t.Fatal(err)
		}
		b.m.Close()
		b.forget(t, b.boss.ID)
		// Its beginning failed in a turn that ended with an error, after which nothing but the log is left of it.
		b.brokeOnce(t, chat.ID, "在吗")
		if err := b.st.ClearPendingFork(context.Background(), chat.ID); err != nil {
			t.Fatal(err)
		}
		b.m = b.newManager(t)
		stays(t, b, chat.ID)
	})
}

// The agent got the first message and was cut off before it said anything: that is a conversation to go on with.
func TestAFirstMessageCutOffIsNotToldAgain(t *testing.T) {
	b := newBossed(t)
	id := b.newcomers(t)["the boss"]
	b.send(t, id, "[[slow 5000]]")
	eventuallyTrue(t, "the conversation is written down", func() bool { return len(b.files(t, id)) > 1 })
	b.restart(t)
	b.send(t, id, "接着")
	b.wait(t, id, protocol.TaskIdle)
	argv, err := os.ReadFile(filepath.Join(filepath.Dir(b.workdir), ".fakeclaude", "argv.log"))
	if err != nil {
		t.Fatal(err)
	}
	task, err := b.m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(argv), "--resume "+task.AgentSessionID) {
		t.Errorf("it did not go on with its conversation:\n%s", argv)
	}
	if got := b.ask(t, id, "[[recall]]"); strings.Contains(got, "还没有收到过") {
		t.Errorf("it is told again: %q", got)
	}
}

// blindAdapter cannot tell whether a conversation is there.
type blindAdapter struct {
	startAdapter
	err error
}

func (a *blindAdapter) HasRecord(agent.SessionSpec) (bool, error) { return false, a.err }

func (a *blindAdapter) ReadRecord(agent.SessionSpec, ...string) (map[string]bool, bool, error) {
	return nil, false, a.err
}

func TestWhenNothingTellsWhetherThereIsAConversation(t *testing.T) {
	ad := &blindAdapter{}
	var resumed []bool
	ad.start = func(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
		resumed = append(resumed, spec.Resume)
		return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
	}
	e := setup(t, ad)
	task := e.create(t, protocol.PermissionAsk, "记住这句")
	ad.err = errors.New("no permission to look")
	e.restart(t)
	if _, err := e.m.Send(context.Background(), task.ID, protocol.SendMessageRequest{Text: "接着", ClientMsgID: "blind"}); err == nil {
		t.Error("it began although nobody could look")
	}
	if len(resumed) != 1 {
		t.Fatalf("started %v", resumed)
	}
	ad.err = nil
	if _, err := e.m.Send(context.Background(), task.ID, protocol.SendMessageRequest{Text: "接着", ClientMsgID: "blind"}); err != nil {
		t.Fatal(err)
	}
	if len(resumed) != 2 || resumed[1] {
		t.Errorf("started %v, want the second to begin anew", resumed)
	}
}

// A task whose process ended before it took the first message goes on, too, without riftd having been restarted.
func TestATaskWhoseFirstMessageNeverArrived(t *testing.T) {
	e := setup(t)
	real := &claude.Adapter{Bin: fakeBin}
	first := true
	e.m.Close()
	e.opt.Adapters = []agent.Adapter{&finding{Adapter: real, start: func(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
		if first {
			first = false
			s := &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}
			_ = s.Close()
			return s, nil
		}
		return real.Start(ctx, spec)
	}}}
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAsk, "修好登录")
	e.wait(t, task.ID, protocol.TaskInterrupted)
	e.ask(t, task.ID, "怎么样了")
	if got := e.ask(t, task.ID, "[[recall]]"); !strings.Contains(got, "修好登录") || !strings.Contains(got, "怎么样了") {
		t.Errorf("it was told %q", got)
	}
}

type finding struct {
	*claude.Adapter
	start func(context.Context, agent.SessionSpec) (agent.Session, error)
}

func (a *finding) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	return a.start(ctx, spec)
}
