package tasks

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func TestTitleDue(t *testing.T) {
	var got []int
	for n := range 35 {
		if titleDue(n) {
			got = append(got, n)
		}
	}
	if want := []int{1, 3, 13, 23, 33}; !reflect.DeepEqual(got, want) {
		t.Fatalf("due after %v, want %v", got, want)
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"  修登录 \n":               "修登录",
		"修\n登录  页":               "修 登录 页",
		"「修登录」":                  "修登录",
		"\"修登录\"":                "修登录",
		"修复「登录」":                 "修复「登录」",
		"":                       "",
		"「」":                     "",
		"⚠ NOT_FOUND (code 404)": "",
		strings.Repeat("长", 60):  strings.Repeat("长", 60),
		strings.Repeat("长", 61):  strings.Repeat("长", 59) + "…",
		strings.Repeat("长", 101): "",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTitleContent(t *testing.T) {
	seq := int64(0)
	ev := func(typ protocol.EventType, text string) protocol.Event {
		seq++
		return protocol.Event{Seq: seq, Type: typ, Text: text}
	}
	turn := func(ask, answer string) []protocol.Event {
		return []protocol.Event{ev(protocol.EventUserMessage, ask), ev(protocol.EventAssistantText, "先看看"),
			ev(protocol.EventAssistantText, answer), ev(protocol.EventTurnDone, "")}
	}
	var talk []protocol.Event
	for i := 1; i <= 5; i++ {
		talk = append(talk, turn(fmt.Sprint("问", i), fmt.Sprint("答", i))...)
	}
	sub := ev(protocol.EventAssistantText, "子 agent 说的")
	sub.ParentToolUseID = "toolu_1"
	talk = append(talk, sub)
	want := "用户：问1\n用户：问3\n助手：答3\n用户：问4\n助手：答4\n用户：问5\n助手：答5"
	if got := titleContent("", talk); got != want {
		t.Fatalf("content:\n%s\nwant:\n%s", got, want)
	}
	if got := titleContent("旧标题", talk); !strings.Contains(got, "「旧标题」") || !strings.HasSuffix(got, want) {
		t.Fatalf("with the title now:\n%s", got)
	}

	long := turn(strings.Repeat("字", 3000)+"\n\n<pasted_text>\n"+strings.Repeat("日", 3000)+"\n</pasted_text>", "好")
	long[0].Attachments = []protocol.AttachmentRef{{Name: "截图.png"}}
	got := titleContent("", long)
	if n := strings.Count(got, "字"); n != 1000 {
		t.Fatalf("kept %d characters of the message", n)
	}
	if n := strings.Count(got, "日"); n != 200 || !strings.Contains(got, "截图.png") {
		t.Fatalf("kept %d characters of the pasted text: %s", n, got[len(got)-200:])
	}

	// What a rewind took back is not what the conversation is about.
	back := append(turn("问1", "答1"), turn("跑题", "跑题的回答")...)
	rewound := ev(protocol.EventRewound, "跑题")
	rewound.Rewind = &protocol.RewindInfo{ToSeq: back[4].Seq, Conversation: true}
	if got := titleContent("", append(back, rewound)); strings.Contains(got, "跑题") || !strings.Contains(got, "答1") {
		t.Fatalf("after a rewind:\n%s", got)
	}
}

// titleSession is a stub agent whose titles the test answers one by one.
type titleSession struct {
	stubSession
	asked  chan string
	answer chan string
}

func (s *titleSession) Title(ctx context.Context, content string) (string, error) {
	select {
	case s.asked <- content:
	case <-s.done:
		return "", agent.ErrClosed
	}
	select {
	case a := <-s.answer:
		if a == "" {
			return "", agent.ErrNoAnswer
		}
		return a, nil
	case <-s.done:
		return "", agent.ErrClosed
	}
}

type titleAdapter struct {
	stubAdapter
	kind protocol.AgentKind
	sess *titleSession
}

func (a *titleAdapter) Kind() protocol.AgentKind { return a.kind }
func (a *titleAdapter) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	a.sess = &titleSession{stubSession: stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})},
		asked: make(chan string), answer: make(chan string)}
	return a.sess, nil
}

type titleEnv struct {
	*env
	ad *titleAdapter
	id string
}

func setupTitles(t *testing.T, kind protocol.AgentKind, prompt string) *titleEnv {
	t.Helper()
	ad := &titleAdapter{kind: kind}
	e := &titleEnv{env: setup(t, ad), ad: ad}
	task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: kind,
		PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: "first"})
	if err != nil {
		t.Fatal(err)
	}
	e.id = task.ID
	return e
}

func (e *titleEnv) asked(t *testing.T) string {
	t.Helper()
	select {
	case c := <-e.ad.sess.asked:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("no title was asked for")
		return ""
	}
}

func (e *titleEnv) notAsked(t *testing.T) {
	t.Helper()
	select {
	case c := <-e.ad.sess.asked:
		t.Fatalf("a title was asked for: %s", c)
	case <-time.After(150 * time.Millisecond):
	}
}

func (e *titleEnv) turn(t *testing.T, answer string) {
	t.Helper()
	e.ad.sess.events <- protocol.Event{Type: protocol.EventAssistantText, Text: answer}
	e.ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	e.wait(t, e.id, protocol.TaskIdle)
}

func (e *titleEnv) waitTitle(t *testing.T, want string) protocol.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		task, err := e.m.Task(context.Background(), e.id)
		if err != nil {
			t.Fatal(err)
		}
		if task.Title == want {
			return task
		}
		if time.Now().After(deadline) {
			t.Fatalf("title %q, want %q", task.Title, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (e *titleEnv) title(t *testing.T) string {
	t.Helper()
	task, err := e.m.Task(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	return task.Title
}

func TestTitleFollowsTheConversation(t *testing.T) {
	e := setupTitles(t, protocol.AgentClaudeCode, "看下这个")
	if c := e.asked(t); c != "用户：看下这个" {
		t.Fatalf("first asked with %q", c)
	}
	e.ad.sess.answer <- "查看内容"
	e.waitTitle(t, "查看内容")

	e.turn(t, "登录页白屏")
	if c := e.asked(t); !strings.Contains(c, "「查看内容」") || !strings.Contains(c, "助手：登录页白屏") {
		t.Fatalf("after the first turn asked with %q", c)
	}
	before, err := e.m.Task(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.SetSeen(context.Background(), e.id, protocol.SetSeenRequest{SeenAt: before.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	events := len(e.events(t, e.id))
	notices, stop := e.m.Subscribe(16)
	defer stop()
	e.ad.sess.answer <- "登录页白屏"
	got := e.waitTitle(t, "登录页白屏")
	if got.UpdatedAt != before.UpdatedAt || got.SeenAt != before.UpdatedAt || got.ActiveAt != before.ActiveAt || got.LastSeq != before.LastSeq {
		t.Fatalf("a new title made the task look new: %+v, was %+v", got, before)
	}
	if n := len(e.events(t, e.id)); n != events {
		t.Fatalf("a new title wrote %d events", n-events)
	}
	select {
	case n := <-notices:
		if n.Task == nil || n.Task.Title != "登录页白屏" {
			t.Fatalf("clients were told %+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("clients were not told")
	}

	e.send(t, e.id, "第二轮")
	e.turn(t, "好")
	e.notAsked(t)
	e.send(t, e.id, "第三轮")
	e.turn(t, "好")
	e.asked(t)
	// Nothing usable leaves the title alone.
	e.ad.sess.answer <- ""
	e.send(t, e.id, "第四轮")
	e.turn(t, "好")
	e.notAsked(t)
	if got := e.title(t); got != "登录页白屏" {
		t.Fatalf("title = %q", got)
	}
}

func TestTitleAfterAQuickFirstTurn(t *testing.T) {
	e := setupTitles(t, protocol.AgentClaudeCode, "看下这个")
	e.asked(t)
	e.turn(t, "登录页白屏")
	e.send(t, e.id, "第二轮")
	e.turn(t, "好")
	e.ad.sess.answer <- "查看内容"
	if c := e.asked(t); !strings.Contains(c, "助手：登录页白屏") {
		t.Fatalf("asked with %q", c)
	}
	e.ad.sess.answer <- "登录页白屏"
	e.waitTitle(t, "登录页白屏")
}

func TestNoTitleAfterATurnThatFailed(t *testing.T) {
	e := setupTitles(t, protocol.AgentClaudeCode, "看下这个")
	e.asked(t)
	e.ad.sess.answer <- ""
	e.ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone, IsError: true, Text: "额度用完了"}
	e.wait(t, e.id, protocol.TaskError)
	e.notAsked(t)
}

func TestRenamedTaskKeepsItsTitle(t *testing.T) {
	e := setupTitles(t, protocol.AgentClaudeCode, "看下这个")
	e.asked(t)
	e.ad.sess.answer <- "查看内容"
	e.waitTitle(t, "查看内容")
	if _, err := e.m.SetTitle(context.Background(), e.id, "我起的"); err != nil {
		t.Fatal(err)
	}
	e.turn(t, "登录页白屏")
	e.notAsked(t)
	e.ad.sess.events <- protocol.Event{Type: protocol.EventTitle, Text: "推送的"}
	e.notAsked(t)
	if got := e.title(t); got != "我起的" {
		t.Fatalf("title = %q", got)
	}
}

func TestRenameWinsOverTitleUnderWay(t *testing.T) {
	e := setupTitles(t, protocol.AgentClaudeCode, "看下这个")
	e.asked(t)
	if _, err := e.m.SetTitle(context.Background(), e.id, "我起的"); err != nil {
		t.Fatal(err)
	}
	e.ad.sess.answer <- "查看内容"
	e.turn(t, "登录页白屏")
	e.notAsked(t)
	if got := e.title(t); got != "我起的" {
		t.Fatalf("title = %q", got)
	}
}

func TestDeletedTaskTakesNoTitle(t *testing.T) {
	e := setupTitles(t, protocol.AgentClaudeCode, "看下这个")
	e.asked(t)
	e.ad.sess.answer <- ""
	e.turn(t, "登录页白屏")
	e.asked(t)
	if _, err := e.m.Delete(context.Background(), e.id, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Task(context.Background(), e.id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted task = %v", err)
	}
}

// agy names a conversation by itself when it starts, and is asked only after that.
func TestPushedTitle(t *testing.T) {
	push := func(e *titleEnv, title string) {
		e.ad.sess.events <- protocol.Event{Type: protocol.EventTitle, Text: title}
	}
	t.Run("taken", func(t *testing.T) {
		e := setupTitles(t, protocol.AgentAntigravity, "看下这个")
		e.notAsked(t)
		push(e, "登录页白屏")
		e.waitTitle(t, "登录页白屏")
		e.turn(t, "好")
		e.notAsked(t)
		if evs := find(e.events(t, e.id), protocol.EventTitle); len(evs) != 0 {
			t.Fatalf("a pushed title counts as a rename: %+v", evs)
		}
		// agy says its first title again when it resumes a conversation.
		push(e, "别的")
		e.send(t, e.id, "第二轮")
		e.turn(t, "好")
		if got := e.title(t); got != "登录页白屏" {
			t.Fatalf("title = %q", got)
		}
	})
	t.Run("in another language", func(t *testing.T) {
		e := setupTitles(t, protocol.AgentAntigravity, "你现在有哪些记忆")
		push(e, "List available memories")
		e.turn(t, "没有")
		if c := e.asked(t); strings.Contains(c, "现在的标题") {
			t.Fatalf("asked with %q", c)
		}
		e.ad.sess.answer <- "可用的记忆"
		e.waitTitle(t, "可用的记忆")
	})
	t.Run("English conversation", func(t *testing.T) {
		e := setupTitles(t, protocol.AgentAntigravity, "what tools do you have")
		push(e, "List available tools")
		e.waitTitle(t, "List available tools")
	})
}

func TestForkTitlesByItsOwnTurns(t *testing.T) {
	e := &titleEnv{env: setup(t)}
	ctx := context.Background()
	e.id = e.create(t, protocol.PermissionAsk, "[[title 修登录]]").ID
	e.wait(t, e.id, protocol.TaskIdle)
	e.waitTitle(t, "修登录")
	end := find(e.events(t, e.id), protocol.EventTurnDone)[0]
	fork, err := e.m.Fork(ctx, Creator{}, e.id, protocol.ForkTaskRequest{AtSeq: end.Seq, ClientMsgID: "fork"})
	if err != nil {
		t.Fatal(err)
	}
	e.id = fork.ID
	e.waitTitle(t, "修登录（分叉）")
	e.send(t, e.id, "[[title 部署脚本]]")
	e.wait(t, e.id, protocol.TaskIdle)
	time.Sleep(150 * time.Millisecond)
	if got := e.title(t); got != "修登录（分叉）" {
		t.Fatalf("after the fork's second turn: %q", got)
	}
	e.send(t, e.id, "接着做")
	e.waitTitle(t, "部署脚本")
}
