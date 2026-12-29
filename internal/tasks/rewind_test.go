package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// messages are the seqs of the task's main-thread user messages, oldest first.
func (e *env) messages(t *testing.T, id string) []int64 {
	t.Helper()
	var out []int64
	for _, ev := range find(e.events(t, id), protocol.EventUserMessage) {
		if ev.ParentToolUseID == "" {
			out = append(out, ev.Seq)
		}
	}
	return out
}

func (e *env) rewind(t *testing.T, id string, at int64, conversation, code bool) protocol.Task {
	t.Helper()
	got, err := e.m.Rewind(context.Background(), Creator{}, id, protocol.RewindRequest{AtSeq: at, Conversation: conversation, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func readText(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return "（没有）"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// editTurns runs three turns that change files: a.txt to one, then two, then b.txt to bee.
func (e *env) editTurns(t *testing.T) protocol.Task {
	t.Helper()
	task := e.create(t, protocol.PermissionAuto, "[[edit a.txt one]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.ask(t, task.ID, "[[edit a.txt two]]")
	e.ask(t, task.ID, "[[edit b.txt bee]]")
	return task
}

func lastEvent(evs []protocol.Event) protocol.Event { return evs[len(evs)-1] }

func TestRewindConversationAndCode(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.editTurns(t)
	msgs := e.messages(t, task.ID)
	for _, ev := range find(e.events(t, task.ID), protocol.EventUserMessage) {
		if ev.AgentMsgID == "" {
			t.Fatalf("message without an id: %+v", ev)
		}
	}
	opts, err := e.m.RewindOptions(ctx, Creator{}, task.ID, msgs[1])
	if err != nil || !opts.ConversationOK || !opts.CodeOK || !slices.Equal(opts.Files, []string{"a.txt", "b.txt"}) ||
		opts.Insertions != 2 || opts.Deletions != 1 {
		t.Fatalf("options = %+v %v", opts, err)
	}
	if readText(t, filepath.Join(e.workdir, "a.txt")) != "two" {
		t.Fatal("the preview changed a file")
	}

	before := e.wait(t, task.ID, protocol.TaskIdle)
	got := e.rewind(t, task.ID, msgs[1], true, true)
	if got.Status != protocol.TaskIdle || got.AgentSessionID == before.AgentSessionID {
		t.Fatalf("task after rewind = %+v", got)
	}
	if a, b := readText(t, filepath.Join(e.workdir, "a.txt")), readText(t, filepath.Join(e.workdir, "b.txt")); a != "one" || b != "（没有）" {
		t.Fatalf("files after rewind: a=%q b=%q", a, b)
	}
	ev := lastEvent(e.events(t, task.ID))
	if ev.Type != protocol.EventRewound || ev.Text != "[[edit a.txt two]]" || ev.Rewind == nil || ev.Rewind.ToSeq != msgs[1] ||
		!ev.Rewind.Conversation || !ev.Rewind.Code || ev.Rewind.Turns != 2 || !slices.Equal(ev.Rewind.Files, []string{"a.txt", "b.txt"}) {
		t.Fatalf("rewound event = %+v %+v", ev, ev.Rewind)
	}
	// The process that knew the later turns is gone: the next message continues from the end of the first turn.
	if got := e.ask(t, task.ID, "[[history]]"); got != "历史：[[edit a.txt one]]" {
		t.Fatalf("after rewind the agent remembers %q", got)
	}
	e.m.Close()
	e.m = e.newManager(t)
	if got := e.ask(t, task.ID, "[[history]]"); got != "历史：[[edit a.txt one]] | [[history]]" {
		t.Fatalf("after restart the agent remembers %q", got)
	}
}

// Going back to the first message starts the conversation over, also when riftd restarts before the next message.
func TestRewindToTheFirstTurnStartsOver(t *testing.T) {
	e := setup(t)
	task := e.threeTurns(t)
	e.rewind(t, task.ID, e.messages(t, task.ID)[0], true, false)
	e.m.Close()
	e.m = e.newManager(t)
	if got := e.ask(t, task.ID, "[[history]]"); got != "历史：（没有）" {
		t.Fatalf("after going back to the start the agent remembers %q", got)
	}
}

func TestRewindTwiceAndThenFork(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.threeTurns(t)
	first := e.messages(t, task.ID)
	ends := e.turnEnds(t, task.ID)
	e.rewind(t, task.ID, first[2], true, false)

	// Before the next message the task's turns are in the conversation it will continue.
	if got := e.ask(t, e.fork(t, task.ID, ends[1]).ID, "[[history]]"); got != "历史：一 | 二" {
		t.Fatalf("fork after rewind remembers %q", got)
	}
	var ue *UserError
	if _, err := e.m.Fork(ctx, Creator{}, task.ID, protocol.ForkTaskRequest{AtSeq: ends[2], ClientMsgID: "f-gone"}); !errors.As(err, &ue) ||
		ue.Msg != "这一轮已经回退掉了，不能从这里分叉" {
		t.Fatalf("fork from a rewound turn: %v", err)
	}
	if _, err := e.m.Rewind(ctx, Creator{}, task.ID, protocol.RewindRequest{AtSeq: first[2], Conversation: true}); !errors.As(err, &ue) ||
		ue.Msg != "这条消息已经回退掉了" {
		t.Fatalf("rewind to a rewound message: %v", err)
	}

	e.ask(t, task.ID, "四")
	e.rewind(t, task.ID, first[1], true, false)
	if got := e.ask(t, task.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("after the second rewind the agent remembers %q", got)
	}
}

// Only the files go back: the conversation stays, the agent still knows every turn; the process may be gone first.
func TestRewindCodeOnly(t *testing.T) {
	e := setup(t)
	task := e.editTurns(t)
	msgs := e.messages(t, task.ID)
	e.m.Close()
	e.m = e.newManager(t)
	e.rewind(t, task.ID, msgs[2], false, true)
	if a, b := readText(t, filepath.Join(e.workdir, "a.txt")), readText(t, filepath.Join(e.workdir, "b.txt")); a != "two" || b != "（没有）" {
		t.Fatalf("files: a=%q b=%q", a, b)
	}
	if ev := lastEvent(e.events(t, task.ID)); ev.Type != protocol.EventRewound || ev.Rewind.Conversation || !ev.Rewind.Code {
		t.Fatalf("rewound event = %+v", ev.Rewind)
	}
	if got := e.ask(t, task.ID, "[[history]]"); got != "历史：[[edit a.txt one]] | [[edit a.txt two]] | [[edit b.txt bee]]" {
		t.Fatalf("the agent remembers %q", got)
	}
}

func TestRewindRefusals(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tk := e.create(t, protocol.PermissionAuto, "一")
	e.wait(t, tk.ID, protocol.TaskIdle)
	first := e.messages(t, tk.ID)[0]
	var ue *UserError
	if _, err := e.m.Rewind(ctx, Creator{}, tk.ID, protocol.RewindRequest{AtSeq: first}); !errors.As(err, &ue) {
		t.Fatalf("neither kind: %v", err)
	}
	if _, err := e.m.RewindOptions(ctx, Creator{UserID: "u_amy"}, tk.ID, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("someone else's task: %v", err)
	}
	if _, err := e.m.RewindOptions(ctx, Creator{}, tk.ID, first+1); !errors.As(err, &ue) || ue.Msg != "只能回退到你发的消息" {
		t.Fatalf("not a message: %v", err)
	}
	// The first message never changed a file: there is nothing to put back.
	if opts, err := e.m.RewindOptions(ctx, Creator{}, tk.ID, first); err != nil || !opts.ConversationOK || !opts.CodeOK || len(opts.Files) != 0 {
		t.Fatalf("options = %+v %v", opts, err)
	}

	e.send(t, tk.ID, "[[slow 3000]]")
	e.wait(t, tk.ID, protocol.TaskRunning)
	if _, err := e.m.RewindOptions(ctx, Creator{}, tk.ID, first); !errors.Is(err, ErrRewindBusy) {
		t.Fatalf("while running: %v", err)
	}
	if _, err := e.m.Rewind(ctx, Creator{}, tk.ID, protocol.RewindRequest{AtSeq: first, Conversation: true}); !errors.Is(err, ErrRewindBusy) {
		t.Fatalf("rewind while running: %v", err)
	}

	for _, pt := range []protocol.Task{{Agent: protocol.AgentAntigravity}, {Agent: protocol.AgentClaudeCode, AgentDeviceID: "d_other"}} {
		if err := rewindable(Creator{}, &task{t: pt}); !errors.Is(err, ErrRewindUnsupported) {
			t.Errorf("%+v: %v", pt, err)
		}
	}
}

// A shared user puts back only files inside what is shared with them.
func TestSharedUserRewind(t *testing.T) {
	e, share, _ := sharedEnv(t)
	ctx := context.Background()
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	task, err := e.createAs(amy, share, protocol.PermissionAuto, "[[edit in.txt one]]")
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	e.ask(t, task.ID, "[[edit ../outside.txt two]]")
	msgs := e.messages(t, task.ID)
	opts, err := e.m.RewindOptions(ctx, amy, task.ID, msgs[1])
	if err != nil || opts.CodeOK || !strings.HasPrefix(opts.CodeReason, "有文件不在分享给你的目录里：") || !opts.ConversationOK {
		t.Fatalf("options = %+v %v", opts, err)
	}
	var ue *UserError
	if _, err := e.m.Rewind(ctx, amy, task.ID, protocol.RewindRequest{AtSeq: msgs[1], Code: true}); !errors.As(err, &ue) {
		t.Fatalf("code rewind outside the share: %v", err)
	}
	if got := readText(t, filepath.Join(filepath.Dir(share), "outside.txt")); got != "two" {
		t.Fatalf("outside.txt = %q", got)
	}
	if _, err := e.m.Rewind(ctx, amy, task.ID, protocol.RewindRequest{AtSeq: msgs[1], Conversation: true}); err != nil {
		t.Fatalf("conversation rewind: %v", err)
	}
	if _, err := e.m.RewindOptions(ctx, Creator{}, task.ID, msgs[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("owner rewinds amy's task: %v", err)
	}
}

func TestFindRewindPoint(t *testing.T) {
	user := func(seq int64, id string) protocol.Event {
		return protocol.Event{Seq: seq, Type: protocol.EventUserMessage, Text: "m", AgentMsgID: id}
	}
	done := func(seq int64, id string) protocol.Event {
		return protocol.Event{Seq: seq, Type: protocol.EventTurnDone, AgentMsgID: id}
	}
	status := func(seq int64, s protocol.TaskStatus) protocol.Event {
		return protocol.Event{Seq: seq, Type: protocol.EventStatus, Status: s}
	}
	rewound := func(seq, to int64) protocol.Event {
		return protocol.Event{Seq: seq, Type: protocol.EventRewound, Rewind: &protocol.RewindInfo{ToSeq: to, Conversation: true}}
	}
	sub := protocol.Event{Seq: 3, Type: protocol.EventUserMessage, ParentToolUseID: "call"}
	for _, c := range []struct {
		name               string
		events             []protocol.Event
		seq                int64
		err                string
		resumeAt           string
		turns              int
		convReason, reason string
	}{
		{name: "first turn", events: []protocol.Event{user(1, "u1"), status(2, "running"), done(3, "a1"), status(4, "idle")}, seq: 1, turns: 1},
		{name: "second turn", events: []protocol.Event{user(1, "u1"), done(2, "a1"), status(3, "idle"), user(4, "u2"), done(5, "a2"), user(6, "u3")},
			seq: 4, resumeAt: "a1", turns: 2},
		{name: "sub-agent messages are not turns", events: []protocol.Event{user(1, "u1"), done(2, "a1"), sub, user(4, "u2")}, seq: 4, resumeAt: "a1", turns: 1},
		{name: "a steer", events: []protocol.Event{user(1, "u1"), status(2, "running"), user(3, "u2")}, seq: 3, err: "只能回退到开启一轮的消息，这条是在一轮进行中发的"},
		{name: "after a turn that crashed", events: []protocol.Event{user(1, "u1"), status(2, "error"), user(3, "u2")}, seq: 3,
			convReason: "前一轮没有正常结束，不能回退对话", turns: 1},
		{name: "older than rewinding", events: []protocol.Event{user(1, ""), done(2, ""), user(3, "")}, seq: 3,
			convReason: "前一轮早于回退功能，不能回退对话", reason: "这条消息早于回退功能，不能回退代码", turns: 1},
		{name: "rewound away", events: []protocol.Event{user(1, "u1"), done(2, "a1"), user(3, "u2"), rewound(4, 3)}, seq: 3, err: "这条消息已经回退掉了"},
		{name: "before a rewind", events: []protocol.Event{user(1, "u1"), done(2, "a1"), user(3, "u2"), done(4, "a2"), rewound(5, 3), user(6, "u4")},
			seq: 1, turns: 2},
		{name: "not a message", events: []protocol.Event{user(1, "u1"), done(2, "a1")}, seq: 2, err: "只能回退到你发的消息"},
		{name: "missing", events: []protocol.Event{user(1, "u1")}, seq: 9, err: "找不到这条消息"},
	} {
		p, err := findRewindPoint(c.events, c.seq)
		if c.err != "" {
			var ue *UserError
			if !errors.As(err, &ue) || ue.Msg != c.err {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil || p.resumeAt != c.resumeAt || p.turns != c.turns || p.convReason != c.convReason || p.codeReason != c.reason {
			t.Errorf("%s: %+v %v", c.name, p, err)
		}
	}
}

func TestWhatWasGoneBackOnIsNotReported(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	id := e.create(t, protocol.PermissionAll, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	since := time.Now().UTC().Format(time.RFC3339Nano)
	add := func(ev protocol.Event) protocol.Event {
		t.Helper()
		ev.TaskID = id
		ev, err := e.st.AppendEvent(ctx, ev)
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	first := add(protocol.Event{Type: protocol.EventUserMessage, Text: "问"})
	add(protocol.Event{Type: protocol.EventAssistantText, Text: "旧答案"})
	add(protocol.Event{Type: protocol.EventRewound, Rewind: &protocol.RewindInfo{ToSeq: first.Seq, Conversation: true}})
	add(protocol.Event{Type: protocol.EventAssistantText, Text: "新答案"})
	talk, err := e.st.ReportTalk(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got := reportText(talk, since); got != "新答案" {
		t.Errorf("reported %q", got)
	}
}
