package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestWhatHasTheBoardCleared(t *testing.T) {
	const all, repeats, read = protocol.ClearAll, protocol.ClearRepeats, protocol.ClearRead
	for _, c := range []struct {
		message, words string
		want           protocol.Clearing
		plain          bool
	}{
		{"帮我清理一下任务板", "帮我清理一下任务板", all, true},
		{"帮我清理一下任务板", "清理一下", all, true},
		{"小北，清理下任务板吧", "小北，清理下任务板吧", all, true},
		{"好，把任务板清一清", "好，把任务板清一清", all, true},
		{"把重复的收掉", "把重复的收掉", repeats, true},
		{"重复的都收了吧", "重复的都收了吧", repeats, true},
		{"把任务板上重复的清掉", "把任务板上重复的清掉", repeats, true},
		{"麻烦把这几件重复的收走", "麻烦把这几件重复的收走", repeats, true},
		{"把只有结论的都收走", "把只有结论的都收走", read, true},
		{"把重复的和只有结论的收走", "把重复的", "", false},
		{"收掉吧", "收掉吧", all, false},
		{"都收了", "都收了", all, false},

		{"可以", "可以", "", false},
		{"能清理一下任务板吗", "清理一下任务板", "", false},
		{"清理任务板？", "清理任务板", "", false},
		{"怎么清理任务板", "怎么清理任务板", "", false},
		{"清理任务板，可以吗", "清理任务板", "", false},
		{"先不清理任务板", "清理任务板", "", false},
		{"别清理任务板", "清理任务板", "", false},
		{"清空任务板", "清空任务板", "", false},
		{"整理一下任务板", "整理一下任务板", "", false},
		{"清理任务板上做完的", "清理任务板上做完的", "", false},
		{"把任务板上旧的清掉", "把任务板上旧的清掉", "", false},
		{"清理任务板的功能不错", "清理任务板的功能不错", "", false},
		{"我清理了任务板", "我清理了任务板", "", false},
		{"任务板清理了", "任务板清理了", "", false},
		{"任务板收到了", "任务板收到了", "", false},
		{"把 3 件重复的收掉", "把 3 件重复的收掉", "", false},
		{"你说清理任务板", "清理任务板", "", false},
		{"“清理任务板”", "清理任务板", "", false},
		{"把登录页那件收掉", "把登录页那件收掉", "", false},
	} {
		s := spoken{message: c.message, words: c.words}
		if got, plain := s.clears("小北"); got != c.want || plain != c.plain {
			t.Errorf("%q in %q: %q %v, want %q %v", c.words, c.message, got, plain, c.want, c.plain)
		}
	}
}

func TestWhatHoldsSomethingBack(t *testing.T) {
	login := thingNamed{[]string{"todo_login"}, "登录页改版"}
	for text, want := range map[string]struct{ all, repeats bool }{
		"谢谢":          {false, false},
		"为啥还是需要我点":    {false, false},
		"不要让我一件件点了":   {false, false},
		"别再问我了":       {false, false},
		"别的先别动":       {true, false},
		"其他的留着":       {true, false},
		"图标那件先留着":     {true, true},
		"但是等我看完":      {true, true},
		"除了首页":        {true, true},
		"还没看完的不算":     {true, true},
		"登录页改版做得不错":   {true, true},
		"首页快多了":       {false, false},
		"我只要重复的，别的不动": {true, true},
	} {
		for repeats, want := range map[bool]bool{false: want.all, true: want.repeats} {
			if got := holdsBack(clausesOf(text), login, nil, repeats); got != want {
				t.Errorf("%q, repeats only %v: %v", text, repeats, got)
			}
		}
	}
}

func TestAYesToClearingWhatTheBossNamed(t *testing.T) {
	x := thingNamed{[]string{"todo_x", "t_x"}, "首页加载更快"}
	const ask = "「首页加载更快」和发布那件重复，要收掉吗？"
	for _, c := range []struct {
		message, reply string
		want           bool
	}{
		{"可以", ask, true},
		{"收掉吧", ask, true},
		{"好的", "[首页](rift-task:t_x) 是重复的。要不要清掉？", true},
		{"都收了吧", "可以替你收走的：首页加载更快、登录页改版。", true},
		{"可以", "可以替你收走的：首页加载更快、登录页改版。", false},
		{"可以", ask + "图标用哪版？", false},
		{"可以", "「登录页改版」是重复的，要收掉吗？", false},
		{"可以", "「首页加载更快」要发布吗？", false},
		{"收掉吧", "「首页加载更快」做好了。", false},
		{"可以，先看看", ask, false},
		{"对了", ask, false},
	} {
		s := spoken{message: c.message, words: c.message, reply: c.reply}
		what, _ := s.clears("小北")
		if got := s.agrees(x, what); got != c.want {
			t.Errorf("%q after %q: %v", c.message, c.reply, got)
		}
	}
}

// cleared is a boss whose user has things on the board of every kind.
type cleared struct {
	*bossed
	// side is a conversation beside the boss's own.
	side protocol.Task
}

const tidyUp = "帮我清理一下任务板"

func newCleared(t *testing.T, change ...func(*Options)) *cleared {
	t.Helper()
	c := &cleared{bossed: newBossed(t, append([]func(*Options){func(o *Options) { o.ReadEvery = time.Hour }}, change...)...)}
	var err error
	if c.side, err = c.m.StartBossChat(context.Background(), "work"); err != nil {
		t.Fatal(err)
	}
	c.send(t, c.side.ID, "聊一件事")
	c.wait(t, c.side.ID, protocol.TaskIdle)
	return c
}

// in has the boss be in another conversation while do goes on.
func (c *cleared) in(t *testing.T, at protocol.Task, do func()) {
	t.Helper()
	was := c.boss
	c.boss = at
	defer func() { c.boss = was }()
	do()
}

// concludes has the boss give out work with nothing in it but something to read, and tell the user.
func (c *cleared) concludes(t *testing.T, title string) protocol.Todo {
	t.Helper()
	x := c.answered(t, "查一下", title, "app")
	c.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	if _, err := c.says(t, x.ID, protocol.TodoChange{Decide: ptr("")}); err != nil {
		t.Fatal(err)
	}
	c.happens(t, protocol.Event{Type: protocol.EventUserMessage, Text: "查完了", From: []protocol.MessageFrom{{TaskID: x.TaskID, Title: title, Kind: protocol.MessageDone}}},
		protocol.Event{Type: protocol.EventAssistantText, Text: title + "：查完了，没有要你定的。"})
	return c.todo(t, x.ID)
}

// repeats has the board ask whether something of the user's may end because of another thing.
func (c *cleared) repeats(t *testing.T, title, by string) protocol.Todo {
	t.Helper()
	x := c.next(t, c.app, title, protocol.TodoChange{})
	if _, err := c.says(t, x.ID, protocol.TodoChange{ReplacedBy: &by, Note: ptr("同一件事")}); err != nil {
		t.Fatal(err)
	}
	return c.todo(t, x.ID)
}

// clears has the boss take away several things at once.
func (h *hubEnv) clears(words string, ids ...string) (string, error) {
	done := protocol.TodoDone
	return h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoIDs: ids, Todo: &protocol.TodoChange{State: &done, Said: &words}})
}

// What happened on 2026-12-31: the results were told beside the boss's own conversation, the repeats never had any, and the
// user had the board cleared in the main one.
func TestTheBoardIsClearedByOneSentence(t *testing.T) {
	c := newCleared(t)
	ctx := context.Background()
	by := c.next(t, c.app, "发布新版本", protocol.TodoChange{})
	first, second := c.repeats(t, "发布前检查", by.ID), c.repeats(t, "准备发布说明", by.ID)
	aside := c.next(t, c.app, "整理旧的发布", turned(protocol.TodoLater))
	if _, err := c.says(t, aside.ID, protocol.TodoChange{ReplacedBy: &by.ID}); err != nil {
		t.Fatal(err)
	}
	var told, choice protocol.Todo
	c.in(t, c.side, func() {
		told = c.concludes(t, "三家短信服务对比")
		c.bids(t, "知道了")
		choice = c.answered(t, "画三张", "新图标用哪版", "app")
		c.stands(t, choice.ID, protocol.ColumnYou, protocol.WaitTest)
		if _, err := c.says(t, choice.ID, protocol.TodoChange{Decide: ptr("三张里用哪张")}); err != nil {
			t.Fatal(err)
		}
		c.bids(t, "我想想")
	})
	if text := c.must(t, c.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodos}); strings.Count(text, "能一起收") != 4 {
		t.Errorf("the boss cannot tell which may go: %s", text)
	}
	c.bids(t, tidyUp)
	text, err := c.clears(tidyUp, first.ID, second.ID, aside.ID, told.ID, choice.ID, by.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"收走 4 件", "发布前检查", "准备发布说明", "整理旧的发布", "三家短信服务对比", "没收", "新图标用哪版：还等用户定：三张里用哪张", "发布新版本：", "不要换一句话硬收"} {
		if !strings.Contains(text, want) {
			t.Errorf("the boss does not hear %q: %s", want, text)
		}
	}
	if now := c.todo(t, choice.ID); now.State != protocol.TodoDoing || now.Version != choice.Version+1 {
		t.Errorf("what the user has to choose: %+v", now)
	}
	if now := c.todo(t, by.ID); now.State != protocol.TodoNext {
		t.Errorf("what is done instead: %+v", now)
	}

	dropped, _ := c.m.Dropped(ctx)
	gone := map[string]protocol.Todo{told.ID: c.todo(t, told.ID)}
	for _, x := range dropped {
		gone[x.ID] = x
	}
	notes := map[string]protocol.SettledNote{}
	for _, ev := range find(c.events(t, c.boss.ID), protocol.EventSettled) {
		notes[ev.Settled.ID] = *ev.Settled
	}
	for id, state := range map[string]protocol.TodoState{first.ID: protocol.TodoDropped, second.ID: protocol.TodoDropped, aside.ID: protocol.TodoDropped, told.ID: protocol.TodoDone} {
		x := gone[id]
		if x.State != state || x.Settled == nil || x.Settled.Words == nil || x.Settled.Words.Text != tidyUp || x.Settled.Words.ChatID != c.boss.ID || x.UserAgreed() || x.ReplaceAsk != nil {
			t.Errorf("%s went as %+v by %+v", x.Title, x, x.Settled)
		}
		if state == protocol.TodoDropped && (x.ReplacedBy == nil || x.ReplacedBy.ID != by.ID) {
			t.Errorf("%s does not say what is done instead: %+v", x.Title, x.ReplacedBy)
		}
		if n := notes[id]; n.State != state || n.Title != x.Title || n.Words.Text != tidyUp || n.Words.Clears != "" {
			t.Errorf("the conversation says of %s %+v", x.Title, n)
		}
	}
	if len(notes) != 4 {
		t.Errorf("%d notes", len(notes))
	}

	// Each can be had back, where it was; after that only the user ends it.
	for id, want := range map[string]protocol.TodoState{first.ID: protocol.TodoNext, aside.ID: protocol.TodoLater, told.ID: protocol.TodoDoing} {
		back, err := c.m.ChangeTodo(ctx, id, turned(protocol.TodoNext))
		if err != nil || back.State != want || !back.Kept || back.Settled != nil || back.ReplacedBy != nil {
			t.Errorf("taken back it is %+v %v", back, err)
		}
	}
	if _, err := c.says(t, first.ID, protocol.TodoChange{ReplacedBy: &by.ID}); err != nil {
		t.Fatal(err)
	}
	c.bids(t, "再清理一次任务板")
	if text, err := c.clears("再清理一次任务板", first.ID, aside.ID, told.ID); !isUserError(err) || strings.Count(err.Error(), "拿回来过") < 2 || !strings.Contains(err.Error(), "一件都没有收走") {
		t.Errorf("%s %v", text, err)
	}
}

func TestWhatStaysWhenTheBoardIsCleared(t *testing.T) {
	type stage struct {
		*cleared
		by, x protocol.Todo
	}
	set := func(change func(x *protocol.Todo)) func(*testing.T, *stage) {
		return func(t *testing.T, s *stage) {
			if _, err := s.st.ChangeTodo(context.Background(), s.x.ID, 0, func(x *protocol.Todo) error { change(x); return nil }); err != nil {
				t.Fatal(err)
			}
		}
	}
	// its has something happen to the task that did it.
	its := func(do func(m *Manager, tk *task) error) func(*testing.T, *stage) {
		return func(t *testing.T, s *stage) {
			tk, err := s.m.lock(s.x.TaskID)
			if err != nil {
				t.Fatal(err)
			}
			defer tk.mu.Unlock()
			if err := do(s.m, tk); err != nil {
				t.Fatal(err)
			}
		}
	}
	status := func(to protocol.TaskStatus, why string) func(*testing.T, *stage) {
		return its(func(m *Manager, tk *task) error { return m.setStatus(context.Background(), tk, to, why) })
	}
	read := func(t *testing.T, s *stage) { s.x = s.concludes(t, "三家短信服务对比") }
	repeat := func(t *testing.T, s *stage) { s.x = s.repeats(t, "发布前检查", s.by.ID) }
	// begun is a repeat that a task was through with.
	begun := func(t *testing.T, s *stage) {
		x := s.next(t, s.app, "发布前检查", protocol.TodoChange{})
		n := len(s.told(t, s.boss.ID))
		s.must(t, s.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "查一下"})
		s.waitTold(t, s.boss.ID, n+1)
		s.wait(t, s.boss.ID, protocol.TaskIdle)
		s.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
		if _, err := s.says(t, x.ID, protocol.TodoChange{ReplacedBy: &s.by.ID}); err != nil {
			t.Fatal(err)
		}
		s.x = s.todo(t, x.ID)
	}
	for name, c := range map[string]struct {
		make, before func(*testing.T, *stage)
		// said is the part of words the boss goes by, when that is not all.
		words, said string
		after       func(*testing.T, *stage)
		// why is empty when it goes.
		why string
	}{
		"nothing speaks against it":           {make: read},
		"a repeat, and nothing does":          {make: repeat},
		"a repeat that was done, and nothing": {make: begun},
		"only the repeats, and it is one":     {make: repeat, words: "把重复的收掉"},
		"only what is to be read":             {make: read, words: "把只有结论的收掉"},

		"it waits for a choice":            {make: read, before: set(func(x *protocol.Todo) { x.Decide = ptr("用哪家") }), why: "还等用户定"},
		"a repeat that waits for a choice": {make: begun, before: set(func(x *protocol.Todo) { x.Decide = ptr("用哪家") }), why: "还等用户定"},
		"nobody said there is no choice":   {make: read, before: set(func(x *protocol.Todo) { x.Decide, x.Unsaid = nil, true }), why: "decide"},
		"its result asks":                  {make: read, before: set(func(x *protocol.Todo) { x.Result = "要不要换？" }), why: "要用户回答"},
		"it is to be tried":                {make: read, before: set(func(x *protocol.Todo) { x.Ready = "收一条短信" }), why: "试过"},
		"a repeat that is to be tried":     {make: begun, before: set(func(x *protocol.Todo) { x.Ready = "收一条短信" }), why: "试过"},
		"it is not ready to be looked at":  {make: read, before: set(func(x *protocol.Todo) { x.Ready = "" }), why: "还没到用户能看"},
		"it is not done":                   {make: read, before: set(func(x *protocol.Todo) { x.Rested = false }), why: "还没做完"},
		"it is major":                      {make: read, before: set(func(x *protocol.Todo) { x.Major = "要花钱" }), why: "重大的"},
		"a repeat that is major":           {make: repeat, before: set(func(x *protocol.Todo) { x.Major = "收不回来" }), why: "重大的"},
		"they took it back":                {make: read, before: set(func(x *protocol.Todo) { x.Kept = true }), why: "拿回来过"},
		"a repeat they took back":          {make: repeat, before: set(func(x *protocol.Todo) { x.Kept = true }), why: "拿回来过"},
		"it goes to another device":        {make: repeat, before: set(func(x *protocol.Todo) { x.Moving = &protocol.TodoMove{} }), why: "正在开始"},
		"it only was put down":             {make: func(t *testing.T, s *stage) { s.x = s.next(t, s.app, "发布前检查", protocol.TodoChange{}) }, why: "没有告诉过用户"},

		"its task failed":            {make: read, before: status(protocol.TaskError, "断了"), why: "出错"},
		"a repeat whose task failed": {make: begun, before: status(protocol.TaskError, "断了"), why: "出错"},
		"its task was stopped":       {make: read, before: status(protocol.TaskInterrupted, ""), why: "停在半路"},
		"its task asks for a yes":    {make: read, before: status(protocol.TaskWaiting, ""), why: "等用户批准"},
		"its task is at it":          {make: begun, before: status(protocol.TaskRunning, ""), why: "还没做完"},
		"its task is stuck": {make: read, before: func(t *testing.T, s *stage) {
			_, _ = s.st.SetCard(context.Background(), s.x.TaskID, protocol.TaskCard{Blocked: "没有账号"})
		}, why: "卡住"},
		"something waits for its task": {make: read, before: func(t *testing.T, s *stage) {
			_, _ = s.st.Enqueue(context.Background(), s.x.TaskID, "q_1", "再比一家")
		}, why: "排着队"},
		"it changed code": {make: read, before: its(func(m *Manager, tk *task) error {
			_ = m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventToolCall, Tool: "mcp__other__write", ToolUseID: "u1", Input: map[string]any{}})
			return m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventAssistantText, Text: "比完了"})
		}), why: "改了代码"},
		"a repeat that changed code": {make: begun, before: its(func(m *Manager, tk *task) error {
			_ = m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventToolCall, Tool: "mcp__other__write", ToolUseID: "u1", Input: map[string]any{}})
			return m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventAssistantText, Text: "比完了"})
		}), why: "改了代码"},
		"it ends with a question": {make: begun, before: its(func(m *Manager, tk *task) error {
			return m.emit(context.Background(), tk, protocol.Event{Type: protocol.EventAssistantText, Text: "用哪家，你定。"})
		}), why: "要用户回答"},
		"the boss asked something about it": {make: read, before: func(t *testing.T, s *stage) {
			s.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "三家短信服务对比：现在就换吗？"})
		}, why: "要他回答"},

		"it is no repeat":            {make: read, words: "把重复的收掉", why: "没有标成"},
		"only what is to be read, 2": {make: repeat, words: "把只有结论的收掉", why: "取代"},
		"they hold something back":   {make: repeat, words: "帮我清理一下任务板，图标那件先留着", said: tidyUp, why: "别的要求"},
		"they speak of it":           {make: repeat, words: "帮我清理一下任务板。发布前检查挺重要", said: tidyUp, why: "别的要求"},
		"they thought better of it":  {make: repeat, after: func(t *testing.T, s *stage) { s.bids(t, "等等，先别收") }, why: "后来又说"},
		"they keep it, beside this conversation": {make: repeat, after: func(t *testing.T, s *stage) {
			s.in(t, s.side, func() { s.bids(t, "发布前检查先留着") })
		}, why: "后来又说"},
		"it is asked only since": {make: func(t *testing.T, s *stage) { s.x = s.next(t, s.app, "发布前检查", protocol.TodoChange{}) }, after: func(t *testing.T, s *stage) {
			if _, err := s.says(t, s.x.ID, protocol.TodoChange{ReplacedBy: &s.by.ID}); err != nil {
				t.Fatal(err)
			}
		}, why: "说这句以后"},
		"it changed since": {make: read, after: func(t *testing.T, s *stage) {
			if _, err := s.says(t, s.x.ID, protocol.TodoChange{Decide: ptr("")}); err != nil {
				t.Fatal(err)
			}
		}, why: "又变过"},
		"it was told only since": {make: func(t *testing.T, s *stage) {
			s.x = s.answered(t, "查一下", "三家短信服务对比", "app")
			s.stands(t, s.x.ID, protocol.ColumnYou, protocol.WaitTest)
		}, before: set(func(x *protocol.Todo) { x.Decide, x.Unsaid = ptr(""), false }), after: func(t *testing.T, s *stage) {
			s.happens(t, protocol.Event{Type: protocol.EventUserMessage, Text: "比完了", From: []protocol.MessageFrom{{TaskID: s.x.TaskID, Kind: protocol.MessageDone}}})
		}, why: "没有告诉过用户"},
		"what is done instead is not": {make: repeat, before: func(t *testing.T, s *stage) {
			if _, err := s.m.ChangeTodo(context.Background(), s.by.ID, turned(protocol.TodoDropped)); err != nil {
				t.Fatal(err)
			}
		}, why: "也不做了"},
		"it was told where they have not looked": {make: func(t *testing.T, s *stage) {
			s.in(t, s.side, func() { read(t, s) })
		}, why: "看不出用户看过"},
	} {
		t.Run(name, func(t *testing.T) {
			s := &stage{cleared: newCleared(t)}
			s.by = s.next(t, s.app, "发布新版本", protocol.TodoChange{})
			c.make(t, s)
			if c.before != nil {
				c.before(t, s)
			}
			words := orElse(c.words, tidyUp)
			s.bids(t, words)
			if c.after != nil {
				c.after(t, s)
			}
			was, err := s.st.Todo(context.Background(), s.x.ID)
			if err != nil {
				t.Fatal(err)
			}
			_, err = s.clears(orElse(c.said, words), s.x.ID)
			now, nerr := s.st.Todo(context.Background(), s.x.ID)
			if nerr != nil {
				t.Fatal(nerr)
			}
			if c.why == "" {
				if err != nil || now.Settled == nil {
					t.Fatalf("it stays: %v %+v", err, now)
				}
				return
			}
			if !isUserError(err) || !strings.Contains(err.Error(), c.why) || now.Version != was.Version || now.State != was.State {
				t.Errorf("%v, want %q; now %+v", err, c.why, now)
			}
		})
	}
}

// What they wrote while the boss was still at it waited in line: what was asked meanwhile they had not seen.
func TestClearingWrittenBeforeItWasAsked(t *testing.T) {
	c := newCleared(t)
	by := c.next(t, c.app, "发布新版本", protocol.TodoChange{})
	early := []protocol.QueuedMessage{{ID: "q_early", Text: tidyUp, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}}
	x := c.repeats(t, "发布前检查", by.ID)
	c.happens(t, protocol.Event{Type: protocol.EventQueue, Queue: early}, protocol.Event{Type: protocol.EventAssistantText, Text: "标好了"},
		protocol.Event{Type: protocol.EventUserMessage, Text: tidyUp}, protocol.Event{Type: protocol.EventQueue})
	c.refuses(t, x.ID, protocol.TodoDone, tidyUp, "说这句以后")
	// To mark it once more is no new question.
	c.bids(t, "把重复的收掉")
	if _, err := c.says(t, x.ID, protocol.TodoChange{ReplacedBy: &by.ID}); err != nil {
		t.Fatal(err)
	}
	if err := c.settles(t, x.ID, protocol.TodoDone, "把重复的收掉"); err != nil {
		t.Error(err)
	}
}

// Two that each are said to replace the other do not both go.
func TestTwoThatReplaceEachOther(t *testing.T) {
	c := newCleared(t)
	x := c.next(t, c.app, "发布新版本", protocol.TodoChange{})
	y := c.repeats(t, "准备发布", x.ID)
	if _, err := c.says(t, x.ID, protocol.TodoChange{ReplacedBy: &y.ID}); err != nil {
		t.Fatal(err)
	}
	c.bids(t, "把重复的收掉")
	text, err := c.clears("把重复的收掉", x.ID, y.ID)
	if err != nil || !strings.Contains(text, "收走 1 件") || !strings.Contains(text, "也不做了") {
		t.Errorf("%s %v", text, err)
	}
	if now := c.todo(t, y.ID); now.State != protocol.TodoNext {
		t.Errorf("%+v", now)
	}
}

// The boss asks first, and the user answers that.
func TestTheBossAsksWhetherToClear(t *testing.T) {
	c := newCleared(t)
	by := c.next(t, c.app, "发布新版本", protocol.TodoChange{})
	x, y := c.repeats(t, "发布前检查", by.ID), c.repeats(t, "准备发布说明", by.ID)
	c.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "「发布前检查」和「发布新版本」重复，要收掉吗？"})
	c.bids(t, "可以")
	c.refuses(t, y.ID, protocol.TodoDone, "可以", "没有")
	if err := c.settles(t, x.ID, protocol.TodoDone, "可以"); err != nil {
		t.Error(err)
	}
	c.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "列一下：重复的有「准备发布说明」。"})
	z := c.repeats(t, "发布后的检查", by.ID)
	c.bids(t, "把这几件重复的收掉")
	c.refuses(t, z.ID, protocol.TodoDone, "把这几件重复的收掉", "刚列出来")
	if err := c.settles(t, y.ID, protocol.TodoDone, "把这几件重复的收掉"); err != nil {
		t.Error(err)
	}
}

// Having the board cleared says nothing about what is on it that waits for a word about itself.
func TestClearingIsNoWordAboutAThing(t *testing.T) {
	c := newCleared(t)
	x := c.answered(t, "画三张", "新图标用哪版", "app")
	c.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	for words, why := range map[string]string{tidyUp: "decide", "整理一下任务板，收拾收拾": "整个任务板", "清空任务板": "整个任务板"} {
		// Nothing else was spoken of, so that any other yes would be about it.
		c.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "「新图标用哪版」画好了三张。"})
		c.bids(t, words)
		c.refuses(t, x.ID, protocol.TodoDone, words, why)
	}
}

// The main conversation of a boss and those beside it are one: told in one of them, settled in another.
func TestToldInOneConversationAndSettledInAnother(t *testing.T) {
	const done = protocol.TodoDone
	c := newCleared(t)
	var x protocol.Todo
	c.in(t, c.side, func() {
		c.bids(t, "首页可以了")
		x = c.answered(t, "查一下", "查清首页为什么慢", "app")
		c.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	})
	c.refuses(t, x.ID, done, "首页可以了", "最近一次交回")
	c.bids(t, "首页这个可以了")
	c.refuses(t, x.ID, done, "首页这个可以了", "看不出用户看过")
	c.in(t, c.side, func() { c.bids(t, "我看看") })
	c.refuses(t, x.ID, done, "首页这个可以了", "看不出用户看过")
	// The boss names it here, but only to say where it was done.
	c.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "「查清首页为什么慢」做完了，去单独聊里看结果。"})
	c.bids(t, "可以")
	c.refuses(t, x.ID, done, "可以", "是不是这一件")
	c.bids(t, "首页可以吗")
	c.refuses(t, x.ID, done, "首页可以", "")
	c.bids(t, "首页没问题了")
	c.in(t, c.side, func() { c.bids(t, "首页还没好，再改一下") })
	c.refuses(t, x.ID, done, "首页没问题了", "后来又说")
	c.bids(t, "首页这回可以了")
	if err := c.settles(t, x.ID, done, "首页这回可以了"); err != nil {
		t.Fatal(err)
	}
	if w := c.todo(t, x.ID).Settled.Words; w.ChatID != c.boss.ID {
		t.Errorf("%+v", w)
	}

	// The other way round, and the words are found where they are.
	y := c.answered(t, "查一下", "三家短信服务对比", "app")
	c.stands(t, y.ID, protocol.ColumnYou, protocol.WaitTest)
	c.bids(t, "好")
	c.in(t, c.side, func() { c.bids(t, "短信那个就用乙家") })
	if err := c.settles(t, y.ID, done, "短信那个就用乙家"); err != nil {
		t.Fatal(err)
	}
	if w := c.todo(t, y.ID).Settled.Words; w.ChatID != c.side.ID || w.Chat != c.side.Title {
		t.Errorf("%+v", w)
	}

	// What was shown as a whole was seen, also when they wrote nothing there.
	var z protocol.Todo
	c.in(t, c.side, func() {
		z = c.answered(t, "查一下", "导出表格的办法", "app")
		c.stands(t, z.ID, protocol.ColumnYou, protocol.WaitTest)
	})
	(&reader{c.bossed, z}).shows(t, c.side.ID, 0)
	c.bids(t, "导出就这么办")
	if err := c.settles(t, z.ID, done, "导出就这么办"); err != nil {
		t.Error(err)
	}
}

// Told beside the boss's own conversation, listed there, and settled by one sentence about all of them.
func TestAllThatWasListedElsewhere(t *testing.T) {
	c := newCleared(t)
	var ids []string
	c.in(t, c.side, func() {
		for _, title := range []string{"查清首页为什么慢", "三家短信服务对比"} {
			x := c.answered(t, "查一下", title, "app")
			c.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
			ids = append(ids, x.ID)
		}
		c.bids(t, "知道了")
	})
	c.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "还有两件等你：「查清首页为什么慢」「三家短信服务对比」。"})
	c.bids(t, "这两件都可以了")
	if text, err := c.clears("这两件都可以了", ids...); err != nil || !strings.Contains(text, "收走 2 件") {
		t.Errorf("%s %v", text, err)
	}
}

func TestAnotherBossIsAnotherConversation(t *testing.T) {
	c := newCleared(t)
	other, err := c.m.StartBoss(context.Background(), "personal", protocol.StartBossRequest{})
	if err != nil {
		t.Fatal(err)
	}
	x := c.answered(t, "查一下", "查清首页为什么慢", "app")
	c.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
	c.in(t, other, func() { c.bids(t, "首页可以了") })
	c.refuses(t, x.ID, protocol.TodoDone, "首页可以了", "没有找到")
}

// What changed code still takes a word that it was tried, wherever that is said.
func TestCodeToldElsewhereStillHasToBeTried(t *testing.T) {
	c := newCleared(t)
	var x protocol.Todo
	c.in(t, c.side, func() {
		x = c.answered(t, "[[edit pay.go package x]]", "付款页改版", "app")
		c.invites(t, x.ID, "付一次")
		c.bids(t, "好")
	})
	c.bids(t, tidyUp)
	c.refuses(t, x.ID, protocol.TodoDone, tidyUp, "试过")
	c.bids(t, "付款页的图不错")
	c.refuses(t, x.ID, protocol.TodoDone, "付款页的图不错", "图或方案")
	c.bids(t, "付款页试过，可以了")
	if err := c.settles(t, x.ID, protocol.TodoDone, "付款页试过，可以了"); err != nil {
		t.Error(err)
	}
}

func TestSeveralThingsByOneSentence(t *testing.T) {
	c := newCleared(t)
	x, y, z := c.answered(t, "查一下", "查清首页为什么慢", "app"), c.answered(t, "查一下", "三家短信服务对比", "app"), c.answered(t, "查一下", "导出表格的办法", "app")
	for _, a := range []protocol.Todo{x, y, z} {
		c.stands(t, a.ID, protocol.ColumnYou, protocol.WaitTest)
	}
	c.bids(t, "首页和短信可以了")
	text, err := c.clears("首页和短信可以了", x.ID, y.ID, z.ID, x.ID)
	if err != nil || !strings.Contains(text, "收走 2 件") || !strings.Contains(text, "导出表格的办法：") || strings.Contains(text, "另外还在等") {
		t.Errorf("%s %v", text, err)
	}
	if now := c.todo(t, z.ID); now.State != protocol.TodoDoing {
		t.Errorf("%+v", now)
	}
	if _, err := c.call(x.TaskID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoIDs: []string{z.ID}, Todo: &protocol.TodoChange{State: ptr(protocol.TodoDone), Said: ptr("首页和短信可以了")}}); !isUserError(err) {
		t.Errorf("a task did it itself: %v", err)
	}
	if _, err := c.clears("首页和短信可以了"); !isUserError(err) {
		t.Errorf("nothing named: %v", err)
	}
	if _, err := c.call(c.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoIDs: []string{z.ID}, Todo: &protocol.TodoChange{State: ptr(protocol.TodoDone)}}); !isUserError(err) || !strings.Contains(err.Error(), "said") {
		t.Errorf("no words: %v", err)
	}
}

func TestClearingWhatAnotherDeviceKeeps(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.cluttered = map[string]bool{}
	a, b := l.devs["desk"], l.devs["box"]
	t.Setenv("HOME", a.opt.DataDir)
	by := a.next(t, a.app, "发布新版本", protocol.TodoChange{})
	x, y := b.next(t, b.app, "发布前检查", protocol.TodoChange{}), b.next(t, b.app, "准备发布说明", protocol.TodoChange{})
	major := b.next(t, b.app, "删掉旧数据", protocol.TodoChange{Major: ptr("收不回来")})
	for _, z := range []protocol.Todo{x, y, major} {
		if _, err := a.says(t, z.ID, protocol.TodoChange{ReplacedBy: &by.ID}); err != nil {
			t.Fatal(err)
		}
	}
	a.bids(t, tidyUp)
	l.set(l.cluttered, "box", true)
	if err := a.settles(t, x.ID, protocol.TodoDone, tidyUp); !isUserError(err) || !strings.Contains(err.Error(), "旧版") {
		t.Errorf("an older one: %v", err)
	}
	// A yes to clearing what the boss named is the same to it.
	a.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "「发布前检查」和「发布新版本」重复，要收掉吗？"})
	a.bids(t, "可以")
	if err := a.settles(t, x.ID, protocol.TodoDone, "可以"); !isUserError(err) {
		t.Errorf("an older one, by a yes: %v", err)
	}
	if now := b.todo(t, x.ID); now.State != protocol.TodoNext || now.ReplaceAsk == nil {
		t.Errorf("%+v", now)
	}
	l.set(l.cluttered, "box", false)
	a.bids(t, tidyUp)
	text, err := a.clears(tidyUp, x.ID, y.ID, major.ID)
	if err != nil || !strings.Contains(text, "收走 2 件") || !strings.Contains(text, "重大的") {
		t.Fatalf("%s %v", text, err)
	}
	dropped, _ := b.m.Dropped(context.Background())
	if len(dropped) != 2 || dropped[0].ReplacedBy == nil || dropped[0].ReplacedBy.DeviceID != "d_desk" || dropped[0].Settled == nil || dropped[0].Settled.Words.DeviceID != "d_desk" {
		t.Errorf("%+v", dropped)
	}
	for _, ev := range find(a.events(t, a.boss.ID), protocol.EventSettled) {
		if ev.Settled.DeviceID != "d_box" || ev.Settled.State != protocol.TodoDropped {
			t.Errorf("%+v", ev.Settled)
		}
	}
	// Two of them, one on each, are said to replace the other: only one goes, at once or one after the other.
	for _, together := range []bool{true, false} {
		here, there := a.next(t, a.app, "搜索更快", protocol.TodoChange{}), b.next(t, b.app, "搜索提速", protocol.TodoChange{})
		for x, y := range map[string]string{here.ID: there.ID, there.ID: here.ID} {
			if _, err := a.says(t, x, protocol.TodoChange{ReplacedBy: &y}); err != nil {
				t.Fatal(err)
			}
		}
		a.bids(t, "把重复的收掉")
		if together {
			if text, err := a.clears("把重复的收掉", there.ID, here.ID); err != nil || !strings.Contains(text, "收走 1 件") || !strings.Contains(text, "也不做了") {
				t.Errorf("%s %v", text, err)
			}
		} else if err := a.settles(t, there.ID, protocol.TodoDone, "把重复的收掉"); err != nil {
			t.Error(err)
		}
		a.refuses(t, here.ID, protocol.TodoDone, "把重复的收掉", "也不做了")
	}
	if now := b.todo(t, major.ID); now.State != protocol.TodoNext {
		t.Errorf("%+v", now)
	}
}

// twoTold is two things the user was told of one after the other, having written in between, and then of both at once.
func (c *cleared) twoTold(t *testing.T, code bool) (pay, login protocol.Todo) {
	t.Helper()
	one := func(title, file string) protocol.Todo {
		text := "查一下"
		if code {
			text = "[[edit " + file + " package x]]"
		}
		x := c.answered(t, text, title, "app")
		if code {
			c.invites(t, x.ID, "用一次")
		} else {
			c.stands(t, x.ID, protocol.ColumnYou, protocol.WaitTest)
		}
		c.bids(t, "好")
		return x
	}
	pay, login = one("付款页改版", "pay.go"), one("登录页改版", "login.go")
	c.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "付款页改版和登录页改版都可以试了。"})
	return pay, login
}

// To name one thing is no word on the other, whatever became of the one named by then.
func TestNamingOneIsNoWordOnAnother(t *testing.T) {
	const done, later = protocol.TodoDone, protocol.TodoLater
	for kind, c := range map[string]struct {
		code  bool
		to    protocol.TodoState
		words string
		// said is the part the boss goes by.
		said string
	}{
		"code":                    {true, done, "付款页可以了", ""},
		"code, named before":      {true, done, "付款页试过了，可以", "可以"},
		"code, a sentence before": {true, done, "付款页试过了。可以了", "可以了"},
		"code, in a line before":  {true, done, "付款页。\n试过，可以了", "试过，可以了"},
		"something to read":       {false, done, "付款页可以了", ""},
		"put aside":               {true, later, "付款页先不做", ""},
		"put aside, only to read": {false, later, "付款页先不做", ""},
	} {
		for how, do := range map[string]func(*testing.T, *cleared, func(...string) (string, error), protocol.Todo, protocol.Todo){
			"both, it first": func(t *testing.T, _ *cleared, take func(...string) (string, error), pay, login protocol.Todo) {
				if text, err := take(pay.ID, login.ID); err != nil || !strings.Contains(text, "收走 1 件") {
					t.Errorf("%s %v", text, err)
				}
			},
			"both, it last": func(t *testing.T, _ *cleared, take func(...string) (string, error), pay, login protocol.Todo) {
				if text, err := take(login.ID, pay.ID); err != nil || !strings.Contains(text, "收走 1 件") {
					t.Errorf("%s %v", text, err)
				}
			},
			"one after the other": func(t *testing.T, _ *cleared, take func(...string) (string, error), pay, login protocol.Todo) {
				if _, err := take(pay.ID); err != nil {
					t.Error(err)
				}
				if _, err := take(login.ID); !isUserError(err) {
					t.Errorf("the other: %v", err)
				}
			},
		} {
			t.Run(kind+", "+how, func(t *testing.T) {
				x := newCleared(t)
				pay, login := x.twoTold(t, c.code)
				x.bids(t, c.words)
				said := orElse(c.said, c.words)
				do(t, x, func(ids ...string) (string, error) {
					return x.call(x.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoIDs: ids, Todo: &protocol.TodoChange{State: &c.to, Said: &said}})
				}, pay, login)
				if now := x.todo(t, pay.ID); now.State != c.to {
					t.Errorf("the one named: %s", now.State)
				}
				if now := x.todo(t, login.ID); now.State != protocol.TodoDoing {
					t.Errorf("the other one went: %s", now.State)
				}
			})
		}
		// The user ended the one named themselves, before the boss spoke of the other or after, and says so.
		for _, after := range []bool{true, false} {
			t.Run(kind+", by a click", func(t *testing.T) {
				x := newCleared(t)
				pay, login := x.twoTold(t, c.code)
				if _, err := x.m.ChangeTodo(context.Background(), pay.ID, turned(c.to)); err != nil {
					t.Fatal(err)
				}
				if !after {
					x.happens(t, protocol.Event{Type: protocol.EventUserMessage, Text: "还有呢"}, protocol.Event{Type: protocol.EventAssistantText, Text: "登录页改版可以试了。"})
				}
				x.bids(t, c.words)
				x.refuses(t, login.ID, c.to, orElse(c.said, c.words), "")
			})
		}
	}
}

// What nobody ever worked on has no result the boss heard of: that it was on the board is all there is to know it by.
func TestNamingWhatOnlyWasPutDown(t *testing.T) {
	for _, to := range []protocol.TodoState{protocol.TodoDone, protocol.TodoDropped} {
		c := newCleared(t)
		pay := c.next(t, c.app, "付款页改版", protocol.TodoChange{})
		if _, err := c.m.ChangeTodo(context.Background(), pay.ID, turned(to)); err != nil {
			t.Fatal(err)
		}
		login := c.answered(t, "查一下", "登录页改版", "app")
		c.stands(t, login.ID, protocol.ColumnYou, protocol.WaitTest)
		c.bids(t, "付款页可以了")
		c.refuses(t, login.ID, protocol.TodoDone, "付款页可以了", "另一件")
	}
}

// Whatever else is said, what was not taken for a yes before is none because the other thing is over by now.
func TestWhatIsOverMakesNothingAYes(t *testing.T) {
	for _, c := range []struct{ words, said string }{
		{"付款页还有点问题，登录页我晚点看。可以，先这样", "可以，先这样"},
		{"付款页还有点问题，登录页我晚点看。可以，先这样", "可以"},
		{"登录页试过，可以了，付款页还有点问题", "登录页试过，可以了"},
	} {
		for _, over := range []bool{false, true} {
			x := newCleared(t)
			pay, login := x.twoTold(t, true)
			ids := []string{pay.ID, login.ID}
			if over {
				if _, err := x.m.ChangeTodo(context.Background(), pay.ID, turned(protocol.TodoDone)); err != nil {
					t.Fatal(err)
				}
			} else if strings.HasPrefix(c.words, "登录页") {
				// While both wait, each part is about its own.
				continue
			}
			x.bids(t, c.words)
			if text, err := x.clears(c.said, ids...); !isUserError(err) {
				t.Errorf("%q of %q, one over %v: %s", c.said, c.words, over, text)
			}
			if now := x.todo(t, login.ID); now.State != protocol.TodoDoing {
				t.Errorf("%q, one over %v: it went", c.words, over)
			}
		}
	}
}

func TestWordsAboutBothStillEndBoth(t *testing.T) {
	for _, words := range []string{"付款页和登录页都试过，可以了", "这两件都试过了，可以"} {
		x := newCleared(t)
		pay, login := x.twoTold(t, true)
		x.bids(t, words)
		if text, err := x.clears(words, pay.ID, login.ID); err != nil || !strings.Contains(text, "收走 2 件") {
			t.Errorf("%q: %s %v", words, text, err)
		}
	}
	// What was over before the boss spoke of the other does not make a mere yes unclear.
	x := newCleared(t)
	pay, login := x.twoTold(t, true)
	x.bids(t, "付款页试过，可以了")
	if err := x.settles(t, pay.ID, protocol.TodoDone, "付款页试过，可以了"); err != nil {
		t.Fatal(err)
	}
	x.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: "付款页改版收走了。登录页改版可以试了，登一次看看。"})
	x.bids(t, "试过，可以了")
	if err := x.settles(t, login.ID, protocol.TodoDone, "试过，可以了"); err != nil {
		t.Error(err)
	}
}

// The same where another device keeps them, whose board nobody here has: only what was heard of them tells what there is.
func TestNamingOneIsNoWordOnAnotherElsewhere(t *testing.T) {
	const words = "付款页可以了"
	for name, c := range map[string]struct {
		later time.Duration
		// first has the other one looked at before the one named.
		first bool
		// alone has the boss speak of the other one only.
		alone bool
	}{
		"at once":                  {0, false, false},
		"at once, other first":     {0, true, false},
		"days later":               {stillWaits + time.Hour, false, false},
		"days later, other first":  {stillWaits + time.Hour, true, false},
		"weeks later":              {endedKnown + time.Hour, false, false},
		"weeks later, other first": {endedKnown + time.Hour, true, false},
		"weeks later, not named":   {endedKnown + time.Hour, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLan(t, "desk", "box")
			a, b := l.devs["desk"], l.devs["box"]
			t.Setenv("HOME", a.opt.DataDir)
			give := func(title string) protocol.Todo {
				n := len(a.told(t, a.boss.ID))
				if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查一下", Title: title, Project: "app", Device: "box"}); err != nil {
					t.Fatal(err)
				}
				a.waitTold(t, a.boss.ID, n+1)
				a.wait(t, a.boss.ID, protocol.TaskIdle)
				a.bids(t, "好")
				list, err := b.m.Todos(context.Background(), title, 0)
				if err != nil || len(list.Todos) != 1 {
					t.Fatalf("%+v %v", list, err)
				}
				return b.stands(t, list.Todos[0].ID, protocol.ColumnYou, protocol.WaitTest)
			}
			pay, login := give("付款页改版"), give("登录页改版")
			a.setNow(func() time.Time { return time.Now().Add(c.later) })
			reply := "付款页改版和登录页改版都有结果了。"
			if c.alone {
				reply = "登录页改版有结果了。"
				a.happens(t, protocol.Event{Type: protocol.EventUserMessage, Text: "还有呢"})
			}
			a.happens(t, protocol.Event{Type: protocol.EventAssistantText, Text: reply})
			a.bids(t, words)
			ids := []string{pay.ID, login.ID}
			if c.first {
				ids = []string{login.ID, pay.ID}
			}
			if text, err := a.clears(words, ids...); err != nil || !strings.Contains(text, "收走 1 件") {
				t.Errorf("%s %v", text, err)
			}
			a.refuses2(t, b, login.ID, words)
			if now := b.todo(t, pay.ID); now.State != protocol.TodoDone {
				t.Errorf("the one named: %+v", now)
			}
		})
	}
}

// refuses2 is refuses for what on keeps.
func (h *hubEnv) refuses2(t *testing.T, on *bossed, id, words string) {
	t.Helper()
	if err := h.settles(t, id, protocol.TodoDone, words); !isUserError(err) {
		t.Errorf("%q: %v", words, err)
	}
	if now := on.todo(t, id); now.State != protocol.TodoDoing {
		t.Errorf("%q: it went: %+v", words, now)
	}
}
