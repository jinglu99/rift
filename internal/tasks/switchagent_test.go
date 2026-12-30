package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"rift/internal/agent"
	"rift/internal/agent/agy"
	"rift/internal/agent/claude"
	"rift/internal/boss"
	"rift/internal/protocol"
)

// actor is an agent that does what its messages say, with the card it is given and nothing else of its own.
type actor struct {
	kind protocol.AgentKind
	card protocol.AgentCard
	info protocol.AgentInfo

	mu sync.Mutex
	// heard are the messages each conversation holds, by session id.
	heard   map[string][]string
	specs   []agent.SessionSpec
	deleted []string
	lost    bool // its conversations cannot be gone on with
}

func newActor(kind string, card protocol.AgentCard) *actor {
	return &actor{kind: protocol.AgentKind(kind), card: card, info: protocol.AgentInfo{Installed: true, LoggedIn: true}, heard: map[string][]string{}}
}

func (a *actor) Kind() protocol.AgentKind                  { return a.kind }
func (a *actor) Card() protocol.AgentCard                  { return a.card }
func (a *actor) Detect(context.Context) protocol.AgentInfo { return a.info }
func (a *actor) Commands(context.Context, string) ([]protocol.SlashCommand, error) {
	return nil, agent.ErrNotImplemented
}
func (a *actor) DeleteRecord(_ context.Context, _, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.deleted = append(a.deleted, id)
	return nil
}
func (a *actor) Start(_ context.Context, spec agent.SessionSpec) (agent.Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if spec.Resume && (a.lost || a.heard[spec.SessionID] == nil) {
		return nil, errors.New("Session not found")
	}
	a.specs = append(a.specs, spec)
	return &acting{stubSession: stubSession{events: make(chan protocol.Event, 64), done: make(chan struct{})}, a: a, id: spec.SessionID, dir: spec.Workdir}, nil
}

func (a *actor) last(t *testing.T) (agent.SessionSpec, string) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.specs) == 0 {
		t.Fatalf("%s was not started", a.kind)
	}
	spec := a.specs[len(a.specs)-1]
	texts := a.heard[spec.SessionID]
	if len(texts) == 0 {
		return spec, ""
	}
	return spec, texts[len(texts)-1]
}

type acting struct {
	stubSession
	a       *actor
	id, dir string
}

func (s *acting) Send(_ context.Context, in agent.UserInput) error {
	what := in.Text
	if _, after, ok := strings.Cut(what, "下面是这次的消息】"); ok {
		what = after
	}
	what = strings.TrimSpace(what)
	verb, arg, _ := strings.Cut(what, " ")
	if verb != "die" {
		s.a.mu.Lock()
		s.a.heard[s.id] = append(s.a.heard[s.id], in.Text)
		s.a.mu.Unlock()
	}
	say := func(evs ...protocol.Event) {
		for _, ev := range evs {
			s.events <- ev
		}
	}
	done := protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: "m_" + randHex(4)}
	switch verb {
	case "make":
		id := randHex(4)
		say(protocol.Event{Type: protocol.EventToolCall, ToolUseID: id, Tool: "Write", Input: map[string]any{"file_path": filepath.Join(s.dir, arg), "content": "x"}},
			protocol.Event{Type: protocol.EventToolResult, ToolUseID: id, Text: "ok"},
			protocol.Event{Type: protocol.EventAssistantText, Text: "made " + arg}, done)
	case "run":
		say(protocol.Event{Type: protocol.EventToolCall, ToolUseID: "r1", Tool: "Bash", Input: map[string]any{"command": arg}},
			protocol.Event{Type: protocol.EventToolResult, ToolUseID: "r1", Text: "it broke", IsError: true},
			protocol.Event{Type: protocol.EventAssistantText, Text: "ran it"}, done)
	case "behind":
		say(protocol.Event{Type: protocol.EventToolCall, ToolUseID: "b1", Tool: "Bash", Input: map[string]any{"command": "sleep 9"}},
			protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "b1", AgentTaskID: "bt1", Background: true},
			protocol.Event{Type: protocol.EventAssistantText, Text: "left it running"}, done)
	case "limit":
		say(protocol.Event{Type: protocol.EventError, Text: "额度用完了"}, protocol.Event{Type: protocol.EventTurnDone, IsError: true})
	case "die":
		say(protocol.Event{Type: protocol.EventError, Text: "意外退出", Broke: protocol.BrokeExit})
		go s.Close()
	case "hang":
	case "ask":
		say(protocol.Event{Type: protocol.EventPermissionRequest, RequestID: "p1", Tool: "Bash", Input: map[string]any{"command": arg}})
	case "read":
		say(protocol.Event{Type: protocol.EventPermissionRequest, RequestID: "p2", Tool: "Read", Input: map[string]any{"file_path": arg}})
	default:
		say(protocol.Event{Type: protocol.EventAssistantText, Text: "said " + what}, done)
	}
	return nil
}

func (s *acting) Respond(_ context.Context, _ string, d protocol.Decision, _ string, _ map[string]any) error {
	s.events <- protocol.Event{Type: protocol.EventAssistantText, Text: "answered " + string(d)}
	s.events <- protocol.Event{Type: protocol.EventTurnDone}
	return nil
}
func (s *acting) Interrupt(context.Context) error {
	s.events <- protocol.Event{Type: protocol.EventTurnDone}
	return nil
}

var asksAll = map[protocol.PermissionMode][]protocol.AgentAct{protocol.PermissionAsk: protocol.AllActs, protocol.PermissionAuto: protocol.AllActs}

// cast is every agent riftd knows, by its own card, and two made up for this: one that only fills in a card, and one
// that can do no more than talk.
func cast() []*actor {
	return []*actor{
		newActor(string(protocol.AgentClaudeCode), claude.New().Card()),
		newActor(string(protocol.AgentAntigravity), agy.New().Card()),
		newActor("third", protocol.AgentCard{Name: "第三家", Company: "某公司", Resumes: true, AcrossSources: true, HandoverChars: 5000, OpensFiles: true, Asks: asksAll, KeepsKeys: true}),
		newActor("talker", protocol.AgentCard{Name: "只会聊", TalksOnly: true}),
	}
}

func troupe(t *testing.T, as []*actor) *env {
	t.Helper()
	ads := make([]agent.Adapter, len(as))
	for i, a := range as {
		ads[i] = a
	}
	return setup(t, ads...)
}

// begun is an idle task a has been working on.
func begun(t *testing.T, e *env, a *actor, mode protocol.PermissionMode, first string) string {
	t.Helper()
	// Only the kinds there are now can be asked for in a new task; every other comes in by a switch.
	task := e.create(t, mode, first)
	e.wait(t, task.ID, protocol.TaskIdle)
	if a.kind != protocol.AgentClaudeCode {
		t.Fatalf("a task begins with Claude Code, not %s", a.kind)
	}
	return task.ID
}

func (e *env) to(t *testing.T, id string, a *actor) protocol.Task {
	t.Helper()
	task, err := e.m.SwitchAgent(context.Background(), id, protocol.SetTaskAgentRequest{Agent: a.kind, Model: "m-" + string(a.kind)})
	if err != nil {
		t.Fatalf("switch to %s: %v", a.kind, err)
	}
	return task
}

func (e *env) turn(t *testing.T, id, text string) {
	t.Helper()
	e.send(t, id, text)
	e.wait(t, id, protocol.TaskIdle)
}

func lacks(t *testing.T, text string, not ...string) {
	t.Helper()
	for _, n := range not {
		if strings.Contains(text, n) {
			t.Fatalf("has %q:\n%s", n, text)
		}
	}
}

// Every agent takes over from every other, is told what it needs and nothing twice, and can be gone back to again and
// again. A new agent is in here as soon as riftd knows it.
func TestAnyAgentGoesOnForAnyOther(t *testing.T) {
	for i, x := range cast() {
		for j, y := range cast() {
			if i == j {
				continue
			}
			t.Run(string(x.kind)+" and "+string(y.kind), func(t *testing.T) {
				as := cast()
				e := troupe(t, as)
				first, a, b := as[0], as[i], as[j]
				id := begun(t, e, first, protocol.PermissionAuto, "make one.txt")
				if a != first {
					e.to(t, id, a)
					e.turn(t, id, "make two.txt")
				}

				task := e.to(t, id, b)
				if task.Agent != b.kind || task.Model != "m-"+string(b.kind) || task.PermissionMode != protocol.PermissionAuto || task.Status != protocol.TaskIdle {
					t.Fatalf("task = %+v", task)
				}
				if b != first {
					if n := len(b.specs); n != 0 {
						t.Fatalf("started %d times before it was sent anything", n)
					}
				}
				e.turn(t, id, "make three.txt")
				_, text := b.last(t)
				if b == first {
					// It knows how the conversation began.
					has(t, "the handover", text, "你离开这段对话以后", "made two.txt", "- two.txt")
					lacks(t, text, "one.txt")
				} else {
					has(t, "the handover", text, "从现在起由你接着做", "用户：make one.txt", first.card.Name+"：made one.txt", "- one.txt")
				}
				if !strings.HasSuffix(text, "make three.txt") {
					t.Fatalf("the message is not at the end:\n%s", text)
				}

				e.to(t, id, a)
				e.turn(t, id, "make four.txt")
				spec, text := a.last(t)
				has(t, "the handover", text, "用户：make three.txt", b.card.Name+"：made three.txt", "- three.txt")
				if a.card.Resumes {
					if !spec.Resume || spec.SessionID != a.specs[len(a.specs)-2].SessionID {
						t.Fatalf("did not go on with its own conversation: %+v", spec)
					}
					lacks(t, text, "one.txt", "two.txt")
				} else {
					if spec.Resume {
						t.Fatal("went on with a conversation it says it cannot")
					}
					has(t, "the handover", text, "made one.txt")
				}

				e.to(t, id, b)
				e.turn(t, id, "make five.txt")
				_, text = b.last(t)
				has(t, "the handover", text, "made four.txt")
				if b.card.Resumes {
					lacks(t, text, "one.txt", "two.txt", "three.txt")
				}
				// Told once, it needs no telling again.
				e.turn(t, id, "make six.txt")
				if _, text := b.last(t); text != "make six.txt" {
					t.Fatalf("told again:\n%s", text)
				}
			})
		}
	}
}

func TestNoAgentIsKnownByNameWhereConversationsAreHandedOver(t *testing.T) {
	for _, f := range []string{"switchagent.go", "handover.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"AgentClaudeCode", "AgentAntigravity", "claude", "Claude", "agy", "Antigravity"} {
			if strings.Contains(string(b), name) {
				t.Errorf("%s names %s: what differs between agents belongs on their cards", f, name)
			}
		}
	}
}

func TestSwitchIsShownAndTheHandoverKept(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	notes := find(e.events(t, id), protocol.EventNotice)
	if len(notes) != 1 || notes[0].Text != "从这里起由 Antigravity 接着做" || notes[0].Switched == nil {
		t.Fatalf("notices = %+v", notes)
	}
	if s := notes[0].Switched; s.From.Name != "Claude Code" || !s.From.Resumable || s.To.Name != "Antigravity" || s.To.Resumable {
		t.Fatalf("switched = %+v", s)
	}
	e.turn(t, id, "hello")
	msgs := find(e.events(t, id), protocol.EventUserMessage)
	last := msgs[len(msgs)-1]
	if last.Text != "hello" || len(last.Handover) != 2 {
		t.Fatalf("message = %+v", last)
	}
	dir := filepath.Join(e.opt.DataDir, "attachments", id)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("files = %v, %v", files, err)
	}
	for _, f := range files {
		if fi, _ := f.Info(); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v", f.Name(), fi.Mode())
		}
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Errorf("folder has mode %v", fi.Mode())
	}
	if _, err := e.m.Delete(context.Background(), id, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the handover outlives its task: %v", err)
	}
}

func TestSwitchedButNothingSaidSurvivesARestart(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	restart := func() {
		e.m.Close()
		e.m = e.newManager(t)
	}
	e.to(t, id, as[1])
	restart()
	e.turn(t, id, "make two.txt")
	if spec, text := as[1].last(t); spec.Resume {
		t.Fatal("resumed a conversation that was never begun")
	} else {
		has(t, "the handover", text, "made one.txt")
	}
	e.to(t, id, as[0])
	restart()
	e.turn(t, id, "make three.txt")
	if spec, text := as[0].last(t); !spec.Resume {
		t.Fatal("did not go on with its own conversation")
	} else {
		has(t, "the handover", text, "made two.txt")
		lacks(t, text, "made one.txt")
	}
	restart()
	e.turn(t, id, "more")
	if spec, text := as[0].last(t); !spec.Resume || text != "more" {
		t.Fatalf("resume %v, text %q", spec.Resume, text)
	}
}

func TestSwitchingBackBeforeSayingAnythingIsNoSwitch(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	e.to(t, id, as[0])
	e.turn(t, id, "make two.txt")
	if spec, text := as[0].last(t); !spec.Resume || text != "make two.txt" {
		t.Fatalf("resume %v, text %q", spec.Resume, text)
	}
	if len(as[1].specs) != 0 {
		t.Fatal("the other agent was started for nothing")
	}
}

func TestAnAgentThatStoppedOnAnErrorCanBeReplaced(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.send(t, id, "limit")
	e.wait(t, id, protocol.TaskError)
	e.to(t, id, as[1])
	e.turn(t, id, "make two.txt")
	_, text := as[1].last(t)
	has(t, "the handover", text, "made one.txt", "出错停下了：额度用完了")

	// The one that goes on has nothing left either: it never said a word, so going back finds the first where it was.
	e.to(t, id, as[2])
	e.send(t, id, "limit")
	e.wait(t, id, protocol.TaskError)
	e.to(t, id, as[1])
	e.turn(t, id, "make three.txt")
	spec, text := as[1].last(t)
	if !spec.Resume {
		t.Fatal("did not go on with its own conversation")
	}
	has(t, "the handover", text, "用户：limit")
	lacks(t, text, "one.txt")
}

func TestAnAgentThatEndsWithoutAWordIsToldAgain(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	e.send(t, id, "die")
	e.wait(t, id, protocol.TaskError)
	first := as[1].specs[0].SessionID
	e.turn(t, id, "make two.txt")
	spec, text := as[1].last(t)
	if spec.Resume || spec.SessionID == first {
		t.Fatalf("spec = %+v", spec)
	}
	has(t, "the handover", text, "made one.txt")
}

func TestAnAgentWhoseOwnConversationIsGoneIsToldEverything(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	e.turn(t, id, "make two.txt")
	as[0].lost = true
	e.to(t, id, as[0])
	e.turn(t, id, "make three.txt")
	spec, text := as[0].last(t)
	if spec.Resume {
		t.Fatal("resumed")
	}
	has(t, "the handover", text, "从现在起由你接着做", "made one.txt", "made two.txt")
}

func TestAMessageDoesNotGoWithoutTheHandover(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	// A file where the folder has to be.
	dir := filepath.Join(e.opt.DataDir, "attachments")
	_ = os.MkdirAll(dir, 0o700)
	in := filepath.Join(dir, id)
	if err := os.WriteFile(in, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(e.events(t, id))
	req := protocol.SendMessageRequest{Text: "make two.txt", ClientMsgID: "lost"}
	if _, err := e.m.Send(context.Background(), id, req); !errors.Is(err, ErrHandover) {
		t.Fatalf("err = %v", err)
	}
	if after := e.events(t, id); len(after) != before {
		t.Fatalf("events = %v", e.types(t, id))
	}
	if _, text := as[1].last(t); text != "" {
		t.Fatalf("it was sent %q", text)
	}
	if err := os.Remove(in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Send(context.Background(), id, req); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)
	_, text := as[1].last(t)
	has(t, "the handover", text, "made one.txt")
}

func TestWhenAnotherAgentCannotGoOn(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	ctx := context.Background()
	refused := func(id, want string) {
		t.Helper()
		_, err := e.m.SwitchAgent(ctx, id, protocol.SetTaskAgentRequest{Agent: as[1].kind})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want %q", err, want)
		}
		if task, _ := e.m.Task(ctx, id); task.Agent != as[0].kind {
			t.Fatalf("agent = %s", task.Agent)
		}
	}
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.send(t, id, "hang")
	refused(id, "正在回答")
	if err := e.m.Interrupt(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskInterrupted)

	asked := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.send(t, asked, "ask rm x")
	e.wait(t, asked, protocol.TaskWaiting)
	refused(asked, "等你批准")

	behind := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.turn(t, behind, "behind")
	refused(behind, "后台")

	shared, err := e.m.CreateAs(ctx, Creator{UserID: "u_2"}, protocol.CreateTaskRequest{Workdir: e.workdir, Agent: as[0].kind, PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "shared"})
	if err == nil {
		e.wait(t, shared.ID, protocol.TaskIdle)
		refused(shared.ID, "分享来的")
	}

	as[1].info = protocol.AgentInfo{Installed: true}
	refused(id, "还没登录 Antigravity")
	as[1].info = protocol.AgentInfo{}
	refused(id, "没有安装 Antigravity")
	as[1].info = protocol.AgentInfo{Installed: true, LoggedIn: true}
	if _, err := e.m.SwitchAgent(ctx, id, protocol.SetTaskAgentRequest{Agent: as[0].kind}); err == nil {
		t.Fatal("switched to the agent it has")
	}
	if _, err := e.m.SwitchAgent(ctx, id, protocol.SetTaskAgentRequest{Agent: "nobody"}); err == nil {
		t.Fatal("switched to an agent there is not")
	}
	// Interrupted, it can be.
	e.to(t, id, as[1])
}

func TestWhatIsHeldInTheQueueGoesToTheNextAgent(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	ctx := context.Background()
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.send(t, id, "hang")
	if _, err := e.m.Send(ctx, id, protocol.SendMessageRequest{Text: "make two.txt", ClientMsgID: "held", Mode: protocol.SendQueue}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Interrupt(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskInterrupted)
	e.to(t, id, as[1])
	if err := e.m.ResumeQueue(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)
	_, text := as[1].last(t)
	has(t, "the handover", text, "made one.txt", "用户：hang")
	if !strings.HasSuffix(text, "make two.txt") {
		t.Fatalf("text = %s", text)
	}
}

func TestACutOffTaskGoesOnWithAnotherAgent(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.send(t, id, "hang")
	e.m.Close()
	e.m = e.newManager(t)
	task := e.wait(t, id, protocol.TaskInterrupted)
	if task.CutOff == nil {
		t.Fatalf("task = %+v", task)
	}
	if task = e.to(t, id, as[1]); task.CutOff == nil {
		t.Fatal("no longer to go on")
	}
	if _, err := e.m.Continue(context.Background(), id, task.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)
	_, text := as[1].last(t)
	has(t, "the handover", text, "made one.txt", "用户：hang", "继续")
}

func TestLeaveIsNotPassedOn(t *testing.T) {
	as := cast()
	loose := newActor("loose", protocol.AgentCard{Name: "不问的", KeepsKeys: true, Resumes: true, OpensFiles: true})
	open := newActor("open", protocol.AgentCard{Name: "不守的", Asks: asksAll})
	as = append(as, loose, open)
	e := troupe(t, as)
	ctx := context.Background()
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.send(t, id, "ask go test ./...")
	e.wait(t, id, protocol.TaskWaiting)
	if _, err := e.m.Respond(ctx, id, waitingRequest(t, e, id), protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysPrefix: "go test"}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)
	e.turn(t, id, "ask go test ./x")
	tt, _ := e.m.get(id)
	tt.mu.Lock()
	tt.apiOK, tt.envOK, tt.hubOK, tt.envSaveOK = true, map[string]bool{"A": true}, map[string]bool{"b": true}, map[string]bool{"C": true}
	tt.mu.Unlock()

	e.to(t, id, as[1])
	tt.mu.Lock()
	if len(tt.always)+len(tt.envOK)+len(tt.hubOK)+len(tt.envSaveOK) > 0 || tt.apiOK {
		t.Error("the next agent has the last one's leave")
	}
	tt.mu.Unlock()
	e.send(t, id, "ask go test ./x")
	e.wait(t, id, protocol.TaskWaiting)
	if _, err := e.m.Respond(ctx, id, waitingRequest(t, e, id), protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}); err != nil {
		t.Fatal(err)
	}
	e.wait(t, id, protocol.TaskIdle)

	// One that does not say it asks may only have a task that needs no asking; one that does not say it stays out of
	// the files with keys may have none.
	for _, mode := range []protocol.PermissionMode{protocol.PermissionAsk, protocol.PermissionAuto} {
		if _, err := e.m.SetPermissionMode(ctx, id, mode); err != nil {
			t.Fatal(err)
		}
		if _, err := e.m.SwitchAgent(ctx, id, protocol.SetTaskAgentRequest{Agent: loose.kind}); err == nil || !strings.Contains(err.Error(), "完全放行") {
			t.Fatalf("%s: err = %v", mode, err)
		}
	}
	if _, err := e.m.SetPermissionMode(ctx, id, protocol.PermissionAll); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SwitchAgent(ctx, id, protocol.SetTaskAgentRequest{Agent: open.kind}); err == nil {
		t.Fatal("switched to one that keeps out of nothing")
	}
	if task := e.to(t, id, loose); task.PermissionMode != protocol.PermissionAll {
		t.Fatalf("mode = %s", task.PermissionMode)
	}
}

func TestReadingTheHandoverAsksNobody(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	e.turn(t, id, "hello")
	files, err := filepath.Glob(filepath.Join(e.opt.DataDir, "attachments", id, "h_*完整原文.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v", files, err)
	}
	_, text := as[1].last(t)
	has(t, "the handover", text, files[0])
	e.turn(t, id, "read "+files[0])
	if evs := e.events(t, id); evs[len(evs)-3].Text != "answered allow" && !strings.Contains(fmt.Sprint(evs), "answered allow") {
		t.Fatalf("events = %v", e.types(t, id))
	}
	// Another file of the task is still asked about, and so is one that only has the name.
	for _, p := range []string{filepath.Join(filepath.Dir(files[0]), "a_1-x.md"), filepath.Join(e.workdir, "..", "h_x.md")} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		e.send(t, id, "read "+p)
		e.wait(t, id, protocol.TaskWaiting)
		if _, err := e.m.Respond(context.Background(), id, waitingRequest(t, e, id), protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}); err != nil {
			t.Fatal(err)
		}
		e.wait(t, id, protocol.TaskIdle)
	}
}

func TestTheHandoverHasNoKeys(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	const key = "sk-live-0123456789abcdef"
	e.opt.Keys = func() (map[string]string, error) { return map[string]string{key: "供应商「甲」"}, nil }
	e.m.Close()
	e.m = e.newManager(t)
	id := begun(t, e, as[0], protocol.PermissionAsk, "my key is "+key)
	e.to(t, id, as[1])
	e.turn(t, id, "hello")
	_, text := as[1].last(t)
	has(t, "the handover", text, "my key is ***")
	lacks(t, text, key)
	files, _ := filepath.Glob(filepath.Join(e.opt.DataDir, "attachments", id, "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		lacks(t, string(b), key)
	}
}

func TestTheWorkOfEveryAgentIsDeletedWithTheTask(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	for _, a := range as[1:3] {
		e.to(t, id, a)
		e.turn(t, id, "hello")
	}
	tt, _ := e.m.get(id)
	tt.mu.Lock()
	tt.t.AgentHome = filepath.Join(e.opt.DataDir, "agents", "agy")
	err := e.m.saveTask(context.Background(), tt)
	tt.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Delete(context.Background(), id, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, a := range as[:3] {
		if want := a.specs[0].SessionID; !slices.Contains(a.deleted, want) {
			t.Errorf("%s kept %s, deleted %v", a.kind, want, a.deleted)
		}
	}
}

func TestForkAndRewindStayOnThisSideOfASwitch(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	ctx := context.Background()
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	seqOf := func(typ protocol.EventType, n int) int64 {
		evs := find(e.events(t, id), typ)
		return evs[len(evs)-1-n].Seq
	}
	early := seqOf(protocol.EventTurnDone, 0)
	msg := seqOf(protocol.EventUserMessage, 0)
	e.to(t, id, as[1])
	e.turn(t, id, "make two.txt")
	e.to(t, id, as[0])
	e.turn(t, id, "make three.txt")
	back := seqOf(protocol.EventUserMessage, 0)
	own := as[0].specs[0].SessionID

	if _, err := e.m.Fork(ctx, Creator{}, id, protocol.ForkTaskRequest{AtSeq: early, ClientMsgID: "f1"}); err == nil || !strings.Contains(err.Error(), "以前") {
		t.Fatalf("err = %v", err)
	}
	if _, err := e.m.RewindOptions(ctx, Creator{}, id, msg); err == nil || !strings.Contains(err.Error(), "以前") {
		t.Fatalf("err = %v", err)
	}
	if o, err := e.m.RewindOptions(ctx, Creator{}, id, back); err != nil || o.ConversationOK || !strings.Contains(o.ConversationReason, "换之前") {
		t.Fatalf("options = %+v, %v", o, err)
	}
	fork, err := e.m.Fork(ctx, Creator{}, id, protocol.ForkTaskRequest{AtSeq: seqOf(protocol.EventTurnDone, 0), ClientMsgID: "f2"})
	if err != nil {
		t.Fatal(err)
	}
	if from, _, err := e.st.PendingFork(ctx, fork.ID); err != nil || from != own {
		t.Fatalf("forks from %q, want %q, %v", from, own, err)
	}
	// The other agent's conversation is the source's: in the fork it begins its own, and is told all of it.
	e.to(t, fork.ID, as[1])
	e.turn(t, fork.ID, "make four.txt")
	spec, text := as[1].last(t)
	if spec.Resume || spec.SessionID == as[1].specs[0].SessionID {
		t.Fatalf("spec = %+v", spec)
	}
	has(t, "the handover", text, "made one.txt", "made two.txt", "made three.txt")
	// Once the source has another agent, a turn of the first is still found in the first's conversation.
	e.to(t, id, as[1])
	src, _ := e.m.Task(ctx, id)
	if s, err := e.m.sessionAt(ctx, src, seqOf(protocol.EventTurnDone, 0)); err != nil || s != own {
		t.Fatalf("session = %q, want %q, %v", s, own, err)
	}
}

func TestNothingIsSentWhereItMayNotGoAnyMore(t *testing.T) {
	as := cast()
	e := troupe(t, as)
	cats, err := boss.Open(filepath.Join(e.opt.DataDir, "categories.json"))
	if err != nil {
		t.Fatal(err)
	}
	e.opt.Bosses, e.opt.SelfDeviceID = cats, func() string { return "dev_a" }
	cats.Self = e.opt.SelfDeviceID
	e.m.Close()
	e.m = e.newManager(t)
	p, _ := e.wd.ProjectFor(e.workdir)
	if _, err := e.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Projects: &[]string{p.Path}}); err != nil {
		t.Fatal(err)
	}
	id := begun(t, e, as[0], protocol.PermissionAsk, "make one.txt")
	e.to(t, id, as[1])
	if _, err := e.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Devices: &[]string{"dev_other"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: "hello", ClientMsgID: "no"}); err == nil {
		t.Fatal("sent")
	}
	if len(as[1].specs) > 0 {
		t.Fatal("started")
	}
	if _, err := e.m.SwitchAgent(context.Background(), id, protocol.SetTaskAgentRequest{Agent: as[2].kind}); err == nil {
		t.Fatal("switched")
	}
}
