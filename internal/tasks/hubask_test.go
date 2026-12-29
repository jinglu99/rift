package tasks

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
)

func (b *bossed) answer(t *testing.T, id string, n int) protocol.Event {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got := find(b.events(t, id), protocol.EventAnswer)
		if len(got) >= n {
			return got[n-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d answers, want %d: %v", len(got), n, b.types(t, id))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestTheOneWhoDidItAnswers(t *testing.T) {
	b := newBossed(t)
	work := b.in(t, b.app, "修好登录")
	ask := protocol.AgentHubRequest{Action: protocol.HubAsk, TaskID: work.ID, Text: "为什么会掉线"}
	b.must(t, b.boss.ID, ask)
	got := b.answer(t, b.boss.ID, 1)
	if got.IsError || got.Question != "为什么会掉线" || got.From[0].TaskID != work.ID || got.From[0].Kind != protocol.MessageAnswer || !strings.Contains(got.Text, "为什么会掉线") {
		t.Fatalf("answer %+v", got)
	}
	before := len(b.events(t, work.ID))

	// With its agent gone a copy of its conversation answers, and leaves nothing behind.
	w, _ := b.m.get(work.ID)
	w.mu.Lock()
	sess := w.sess
	w.mu.Unlock()
	_ = sess.Close()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		w.mu.Lock()
		gone := w.sess == nil
		w.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the agent did not end")
		}
	}
	all, _ := b.m.Tasks(context.Background())
	b.must(t, b.boss.ID, ask)
	got = b.answer(t, b.boss.ID, 2)
	if got.IsError || !strings.Contains(got.Text, "只回答，不要改任何东西") || !strings.Contains(got.Text, "为什么会掉线") {
		t.Fatalf("answer of the copy %+v", got)
	}
	if now, _ := b.m.Tasks(context.Background()); len(now) != len(all) {
		t.Error("the copy shows up as a task")
	}
	if n := len(b.events(t, work.ID)); n != before {
		t.Errorf("the task's own conversation went from %d to %d events", before, n)
	}
	if x, _ := b.m.Task(context.Background(), work.ID); x.Status != protocol.TaskIdle {
		t.Errorf("the task is %s", x.Status)
	}

	// The boss's agent learns of both with the user's next message, and the conversation shows only what the user wrote.
	b.send(t, b.boss.ID, "那改成 30 天")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	evs := b.events(t, b.boss.ID)
	users := find(evs, protocol.EventUserMessage)
	if users[len(users)-1].Text != "那改成 30 天" {
		t.Errorf("the conversation shows %q", users[len(users)-1].Text)
	}
	if last := lastAnswer(evs); !strings.Contains(last, "直接回答了用户的问题") || !strings.Contains(last, "那改成 30 天") {
		t.Errorf("the agent was told %q", last)
	}
	b.send(t, b.boss.ID, "好")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if last := lastAnswer(b.events(t, b.boss.ID)); strings.Contains(last, "直接回答了") {
		t.Error("it is told twice")
	}
}

// The copy that answers may look at what the task may, and do nothing.
func TestTheCopyOnlyLooks(t *testing.T) {
	b := newBossed(t)
	work := b.in(t, b.app, "修好登录")
	sess := &scripted{events: make(chan protocol.Event, 8), done: make(chan struct{})}
	for i, ev := range []struct {
		tool  string
		input map[string]any
	}{
		{"Read", map[string]any{"file_path": filepath.Join(b.app, "a.go")}},
		{"Read", map[string]any{"file_path": "/etc/passwd"}},
		{"Write", map[string]any{"file_path": filepath.Join(b.app, "a.go")}},
		{"Bash", map[string]any{"command": "rm -rf ."}},
	} {
		sess.events <- protocol.Event{Type: protocol.EventPermissionRequest, RequestID: fmt.Sprint(i), Tool: ev.tool, Input: ev.input}
	}
	sess.events <- protocol.Event{Type: protocol.EventAssistantText, Text: "因为到期了"}
	sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	w, _ := b.m.get(work.ID)
	text, err := b.m.listen(context.Background(), w, sess)
	if err != nil || text != "因为到期了" {
		t.Fatalf("%q %v", text, err)
	}
	if want := []string{"0 allow", "1 deny", "2 deny", "3 deny"}; !slices.Equal(sess.said, want) {
		t.Errorf("answered %v, want %v", sess.said, want)
	}
}

// scripted is a session that plays its events and notes how requests were answered.
type scripted struct {
	stubSession
	events chan protocol.Event
	done   chan struct{}
	said   []string
}

func (s *scripted) Events() <-chan protocol.Event { return s.events }
func (s *scripted) Respond(_ context.Context, id string, d protocol.Decision, _ string, _ map[string]any) error {
	s.said = append(s.said, id+" "+string(d))
	return nil
}

func TestAskingWhereThereIsNoAnswer(t *testing.T) {
	b := newBossed(t)
	home := b.in(t, b.blog, "博客的事")
	for name, req := range map[string]protocol.AgentHubRequest{
		"another category": {TaskID: home.ID, Text: "x"},
		"itself":           {TaskID: b.boss.ID, Text: "x"},
		"nothing":          {TaskID: home.ID, Text: " "},
	} {
		req.Action = protocol.HubAsk
		if _, err := b.call(b.boss.ID, req); !isUserError(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	work := b.in(t, b.app, "修好登录")
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubAsk, TaskID: work.ID, Text: "[[noanswer]]"})
	if got := b.answer(t, b.boss.ID, 1); !got.IsError || got.Text == "" {
		t.Errorf("no answer shows as %+v", got)
	}
}

func TestTheUsersWordsGoAlongUnchanged(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	const words = "改成 30 天不用重新登录，老用户别受影响"
	b.send(t, b.boss.ID, words)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "延长登录有效期", Project: "app"})
	got := b.waitTold(t, b.boss.ID, 1)[0]
	child := got.From[0].TaskID
	first := find(b.events(t, child), protocol.EventUserMessage)[0].Text
	if !strings.HasPrefix(first, "延长登录有效期") || !strings.Contains(first, words) {
		t.Errorf("the work says %q", first)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	// This turn is not the user's, so there are no words of theirs to pass on.
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child, Text: "再补个测试"})
	msgs := b.waitTold(t, child, 2)
	if text := msgs[len(msgs)-1].Text; strings.Contains(text, words) || strings.Contains(text, "用户的原话") {
		t.Errorf("claims to be the user's: %q", text)
	}
}

func TestTalkingWithTheBossAside(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	chat, err := b.m.StartBossChat(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	if chat.Role != protocol.RoleBossChat || chat.CategoryID != "work" || chat.ID == b.boss.ID {
		t.Fatalf("%+v", chat)
	}
	b.send(t, chat.ID, "[[recall]]")
	b.wait(t, chat.ID, protocol.TaskIdle)
	if last := lastAnswer(b.events(t, chat.ID)); !strings.Contains(last, "你好") {
		t.Errorf("it does not know what the boss knew: %q", last)
	}
	b.lockTask(t, chat.ID, func(x *task) {
		if g := b.m.guide(x); !strings.Contains(g, "单独找你聊") || !strings.Contains(g, "小北") {
			t.Error("it is not told what this conversation is")
		}
		for tool, want := range map[string]policy.Outcome{"Bash": policy.Allow, "Edit": policy.Deny, "mcp__rift__start_task": policy.Allow, "mcp__rift__list_tasks": policy.Allow} {
			if got, _ := b.m.decide(x, tool, map[string]any{"text": "x", "command": "ls", "file_path": b.app}); got != want {
				t.Errorf("%s: %s", tool, got)
			}
		}
	})

	// Work goes on elsewhere: nothing of it comes up here.
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "hi", lineage{parent: b.boss.ID})
	b.waitTold(t, b.boss.ID, 1)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if n := len(b.told(t, chat.ID)); n != 0 {
		t.Errorf("disturbed %d times", n)
	}

	// What is given away here comes back here; the boss's own conversation has a line on it and is not woken.
	b.must(t, chat.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改成手机号登录", Project: "app", Title: "手机号登录"})
	got := b.waitTold(t, chat.ID, 1)[0]
	if got.From[0].Kind != protocol.MessageDone || got.From[0].Title != "改成手机号登录" {
		t.Fatalf("it is told %+v", got.From)
	}
	job := got.From[0].TaskID
	line := func() (n int) {
		for _, ev := range b.events(t, b.boss.ID) {
			if ev.Type == protocol.EventNotice && len(ev.From) == 1 && ev.From[0].TaskID == chat.ID && strings.Contains(ev.Text, "「改成手机号登录」这一轮做完了") {
				n++
			}
		}
		return n
	}
	eventuallyTrue(t, "a line on it", func() bool { return line() == 1 })
	if n := len(b.told(t, b.boss.ID)); n != 1 {
		t.Errorf("the boss's own conversation was told %d times", n)
	}
	if c, _ := b.cats.Get("work"); c.BossTaskID != b.boss.ID {
		t.Error("the conversation aside became the boss's own")
	}
	// Both are the boss: its own conversation has a say in that work without asking.
	b.wait(t, chat.ID, protocol.TaskIdle)
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job, Text: "再补个测试"})
	b.waitTold(t, chat.ID, 2)
	b.wait(t, chat.ID, protocol.TaskIdle)

	// Put away, it hears no more: the boss's own conversation does.
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "[[slow 1000]]", lineage{parent: chat.ID, giver: protocol.RoleBossChat})
	if _, err := b.m.SetArchived(ctx, chat.ID, true, false); err != nil {
		t.Fatal(err)
	}
	last := b.waitTold(t, b.boss.ID, 2)[1]
	if last.From[0].Title != "[[slow 1000]]" {
		t.Fatalf("the boss is told %+v", last.From)
	}
}

func TestWorkOfADeletedChatIsNotLost(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	chat, err := b.m.StartBossChat(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, chat.ID, "你好")
	b.wait(t, chat.ID, protocol.TaskIdle)
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "[[slow 1000]]", lineage{parent: chat.ID, giver: protocol.RoleBossChat})
	if _, err := b.m.Delete(ctx, chat.ID, DeleteOptions{StopBackground: true}); err != nil {
		t.Fatal(err)
	}
	if got := b.waitTold(t, b.boss.ID, 1)[0]; got.From[0].Title != "[[slow 1000]]" || got.From[0].Kind != protocol.MessageDone {
		t.Fatalf("the boss is told %+v", got.From)
	}
}

// What the user allows to go on at a time is for the boss and its conversations together.
func TestChatsShareTheHands(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	if _, err := b.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: ptr(1)}}); err != nil {
		t.Fatal(err)
	}
	chat, err := b.m.StartBossChat(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	b.send(t, chat.ID, "你好")
	b.wait(t, chat.ID, protocol.TaskIdle)
	b.workdir = b.app
	b.begin(t, protocol.PermissionAuto, "[[slow 3000]]", lineage{parent: b.boss.ID})
	if _, err := b.call(chat.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "x", Project: "app"}); !isUserError(err) || !strings.Contains(err.Error(), "最多同时 1 个") {
		t.Fatalf("one too many: %v", err)
	}
}

func (b *bossed) lockTask(t *testing.T, id string, do func(*task)) {
	t.Helper()
	x, err := b.m.lock(id)
	if err != nil {
		t.Fatal(err)
	}
	defer x.mu.Unlock()
	do(x)
}
