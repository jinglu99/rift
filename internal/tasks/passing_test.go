package tasks

import (
	"context"
	"fmt"
	"math/rand"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/boss"
	"rift/internal/protocol"
	"rift/internal/store"
)

// stage is an agent whose every turn the test plays. What nobody waits for is answered at once.
type stage struct {
	stubAdapter
	mu   sync.Mutex
	hold bool
	n    int
	open []*cue
}

type playing struct {
	stubSession
	s *stage
}

// cue is a turn that has begun, with what the agent was told.
type cue struct {
	told string
	sess *playing
	n    int
}

func (s *stage) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	return &playing{stubSession{events: make(chan protocol.Event, 64), done: make(chan struct{})}, s}, nil
}

func (p *playing) Send(_ context.Context, in agent.UserInput) error {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	p.s.n++
	c := &cue{in.Text, p, p.s.n}
	if !p.s.hold {
		c.says("好")
		c.ends()
		return nil
	}
	p.s.open = append(p.s.open, c)
	return nil
}

// turn waits for one in which the agent is told words.
func (s *stage) turn(t *testing.T, words string) *cue {
	t.Helper()
	var got *cue
	eventuallyTrue(t, "a turn about "+words, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := slices.IndexFunc(s.open, func(c *cue) bool { return strings.Contains(c.told, words) })
		if i < 0 {
			return false
		}
		got = s.open[i]
		s.open = slices.Delete(s.open, i, i+1)
		return true
	})
	return got
}

func (c *cue) emits(evs ...protocol.Event) {
	for _, ev := range evs {
		c.sess.events <- ev
	}
}

func (c *cue) says(text string) *cue {
	if text != "" {
		c.emits(protocol.Event{Type: protocol.EventAssistantText, Text: text})
	}
	return c
}

func (c *cue) ends() {
	c.emits(protocol.Event{Type: protocol.EventTurnDone, AgentMsgID: fmt.Sprint("m", c.n)})
}

func (c *cue) breaks() {
	c.emits(protocol.Event{Type: protocol.EventTurnDone, IsError: true, Text: "连不上模型"})
}

func (c *cue) uses(id, tool string, input map[string]any) *cue {
	c.emits(protocol.Event{Type: protocol.EventToolCall, ToolUseID: id, Tool: tool, Input: input}, protocol.Event{Type: protocol.EventToolResult, ToolUseID: id, Text: "ok"})
	return c
}

// staged is a boss whose turns the test plays, and those of all it gives work to.
type staged struct {
	*bossed
	*stage
}

func newStaged(t *testing.T) *staged {
	t.Helper()
	s := &stage{}
	b := &staged{newBossed(t, func(o *Options) { o.Adapters = []agent.Adapter{s} }), s}
	b.hands(t, 8)
	s.mu.Lock()
	s.hold = true
	s.mu.Unlock()
	return b
}

// gives has the boss, in the conversation id, give work away; off keeps it off the board.
func (b *staged) gives(t *testing.T, id, what string, off bool) protocol.Task {
	t.Helper()
	b.must(t, id, protocol.AgentHubRequest{Action: protocol.HubStart, Text: what, Title: what, Project: "app", OffBoard: off})
	all, err := b.m.Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range all {
		if x.ParentTaskID == id && strings.Contains(x.Title, what) {
			return x
		}
	}
	t.Fatalf("no task for %s", what)
	return protocol.Task{}
}

// changes is the agent of a task changing code, so that its boss has to check it.
func (b *staged) changes(c *cue) *cue {
	return c.uses(fmt.Sprint("w", c.n), "Write", map[string]any{"file_path": filepath.Join(b.app, "main.go")})
}

// word is how the turn in conversation id that comes after that many reached the user, once it is over.
func (b *staged) word(t *testing.T, id string, turns int) protocol.TurnWord {
	t.Helper()
	var last protocol.Event
	eventuallyTrue(t, "the turn is over", func() bool {
		done := find(b.events(t, id), protocol.EventTurnDone)
		if len(done) > turns {
			last = done[turns]
		}
		return len(done) > turns
	})
	return last.Word
}

func (b *staged) turns(t *testing.T, id string) int {
	t.Helper()
	return len(find(b.events(t, id), protocol.EventTurnDone))
}

func (b *staged) thing(t *testing.T, task string) protocol.Todo {
	t.Helper()
	x, err := b.st.TodoOf(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// play is one conversation with a boss that has given one thing away; now is its turn once that came back.
type play struct {
	*staged
	t    *testing.T
	id   string
	work protocol.Task
	now  *cue
	// other is a second thing it gave away, and before how many of its turns that took.
	other  protocol.Task
	before int
}

// notes writes something down in the conversation that does not come from its agent.
func (p *play) notes(ev protocol.Event) {
	p.t.Helper()
	p.lockTask(p.t, p.id, func(b *task) {
		if err := p.m.emit(context.Background(), b, ev); err != nil {
			p.t.Error(err)
		}
	})
}

func newPlay(t *testing.T, beside, off bool) *play {
	t.Helper()
	p := &play{staged: newStaged(t), t: t}
	if p.id = p.staged.boss.ID; beside {
		chat, err := p.m.StartBossChat(context.Background(), "work")
		if err != nil {
			t.Fatal(err)
		}
		p.id = chat.ID
		p.send(t, p.id, "聊一件事")
		p.turn(t, "聊一件事").says("好").ends()
		p.wait(t, p.id, protocol.TaskIdle)
	}
	if off {
		p.itself()
	}
	p.work = p.gives(t, p.id, "修好白屏", off)
	return p
}

// itself has what the boss gives away next be its own idea, as in a turn the user said nothing in.
func (p *play) itself() {
	p.t.Helper()
	p.lockTask(p.t, p.id, func(b *task) { b.byOthers = true })
}

// change has the boss write something about the thing on the board.
func (p *play) change(ch protocol.TodoChange) {
	p.t.Helper()
	p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: p.thing(p.t, p.work.ID).ID, Todo: &ch})
}

func (p *play) tell(why protocol.TurnWord) {
	p.t.Helper()
	p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubTell, Why: why})
}

// comes has the work come back with changed code, and is the turn of the boss about that.
func (p *play) comes() *cue {
	p.t.Helper()
	p.changes(p.turn(p.t, "修好白屏")).says("改好了").ends()
	p.now = p.turn(p.t, "你派出的任务有结果了")
	return p.now
}

// Each line of the table the user agreed to, and what must never go into the line of progress.
func TestWhatOfABossReachesTheUser(t *testing.T) {
	const fixed = "白屏的原因找到了，已经改好，接下来合并和检查"
	// result has the work come back with what its agent did last, and is the turn the boss is woken for.
	done := func(p *play) { p.changes(p.turn(p.t, "修好白屏")).says("改好了").ends() }
	for name, c := range map[string]struct {
		off    bool
		result func(p *play)
		do     func(p *play)
		says   string
		want   protocol.TurnWord
	}{
		"a round is done":                {result: done, says: fixed, want: protocol.WordProgress},
		"it says nothing at all":         {result: done, want: protocol.WordProgress},
		"a merge is done":                {off: true, result: func(p *play) { p.turn(p.t, "修好白屏").says("合好了，没有冲突").ends() }, says: "两件合到一起了，没有冲突。正在跑检查", want: protocol.WordProgress},
		"it says when it will tell them": {result: done, says: "还没合并，等检查过了再叫你试。这一步不需要你管", want: protocol.WordProgress},
		"a question":                     {result: done, says: "年付是一次付清，还是能分 3 期？", want: protocol.WordDecide},
		"a question without its mark":    {result: done, says: "两种都行，选好了告诉我", want: protocol.WordDecide},
		"it asks them for something":     {result: done, says: "开票服务的账号到期了，需要你去续一下", want: ""},
		"it says that they can try it":   {result: done, says: "登录页可以试了，多刷新几次", want: ""},
		"it gives up":                    {result: done, says: "试了 3 次，这个冲突我解决不了", want: ""},
		"it asks in English":             {result: done, says: "The login page is fixed. You can try it now.", want: ""},
		"it shows a picture":             {result: done, says: "改完是这样 ![图](rift-attachment://a_123)", want: ""},
		"it sent a picture":              {result: done, do: func(p *play) { p.now.uses("p", "mcp__rift__send_image", nil) }, says: fixed, want: ""},
		"a result that says you": {result: func(p *play) {
			p.changes(p.turn(p.t, "修好白屏")).says("改好了。用哪种颜色要你定").ends()
		}, says: fixed, want: ""},
		"something to try": {result: done, do: func(p *play) {
			p.change(protocol.TodoChange{Ready: ptr("多刷新几次"), Result: ptr("不白屏了")})
		}, says: "登录页好了", want: protocol.WordReady},
		"something to decide": {result: done, do: func(p *play) { p.change(protocol.TodoChange{Decide: ptr("三张里用哪张")}) }, says: "三张图都好了", want: protocol.WordDecide},
		"something major comes up": {result: done, do: func(p *play) {
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("发布新版"), Text: ptr("给所有人用"), Major: ptr("收不回来"), Project: ptr("app")}})
		}, says: "接下来该发布了", want: protocol.WordDecide},
		"what is on the board turns major":   {result: done, do: func(p *play) { p.change(protocol.TodoChange{Major: ptr("收不回来")}) }, says: fixed, want: protocol.WordDecide},
		"it says that it needs a decision":   {result: done, do: func(p *play) { p.tell(protocol.WordDecide) }, says: fixed, want: protocol.WordDecide},
		"it says that it is stuck":           {result: done, do: func(p *play) { p.tell(protocol.WordStuck) }, says: fixed, want: protocol.WordStuck},
		"it says that they asked to be told": {result: done, do: func(p *play) { p.tell(protocol.WordAsked) }, says: fixed, want: protocol.WordAsked},
		"an answer that changed no code":     {result: func(p *play) { p.turn(p.t, "修好白屏").says("查清了，是缓存").ends() }, says: "查清了，是缓存没清", want: protocol.WordRead},
		"a result that is for the user": {result: func(p *play) {
			p.changes(p.turn(p.t, "修好白屏")).says("改好了。用哪种颜色要用户定").ends()
		}, says: fixed, want: ""},
		"work that is held up": {result: func(p *play) {
			w := p.changes(p.turn(p.t, "修好白屏"))
			p.must(p.t, p.work.ID, protocol.AgentHubRequest{Action: protocol.HubStatus, Blocked: ptr("缺一个账号")})
			w.says("先这样").ends()
		}, says: fixed, want: ""},
		"work broke down":                    {result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, says: "白屏那件出错停下了", want: protocol.WordFailed},
		"work broke down and nobody says so": {result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, want: protocol.WordFailed},
		"a merge broke down":                 {off: true, result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, says: "合并出错了", want: protocol.WordFailed},
		"it is told to go on, which it cannot": {result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, do: func(p *play) {
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.work.ID, Text: "接着做"})
		}, says: "有一项没过，正在改", want: protocol.WordFailed},
		"another goes on after that": {result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, do: func(p *play) {
			x := p.thing(p.t, p.work.ID)
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &protocol.TodoChange{State: ptr(protocol.TodoNext)}})
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "从头修好白屏"})
		}, says: "换了一个任务接着修", want: protocol.WordProgress},
		"something else begins after that": {result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, do: func(p *play) { p.gives(p.t, p.id, "首页提速", false) }, says: "先做首页", want: protocol.WordFailed},
		"it is put back after that": {result: func(p *play) { p.turn(p.t, "修好白屏").breaks() }, do: func(p *play) {
			p.change(protocol.TodoChange{State: ptr(protocol.TodoNext)})
		}, says: "先放回去了", want: protocol.WordFailed},
		"the user stopped it": {result: func(p *play) {
			p.turn(p.t, "修好白屏")
			if err := p.m.Interrupt(context.Background(), p.work.ID); err != nil {
				p.t.Fatal(err)
			}
		}, says: "白屏那件停下了", want: ""},
		"the user writes meanwhile": {result: done, do: func(p *play) { p.sendMode(p.t, p.id, "先做首页", protocol.SendSteer) }, says: fixed, want: ""},
		"a line in the middle": {result: done, do: func(p *play) {
			p.now.emits(protocol.Event{Type: protocol.EventNotice, Text: "这次没有加载记忆"})
		}, says: fixed, want: ""},
		"another thing gets its turn": {result: done, do: func(p *play) {
			p.now.emits(protocol.Event{Type: protocol.EventNotice, Text: "「首页提速」排到了，已经开始"})
		}, says: fixed, want: protocol.WordProgress},
		"an error in the middle": {result: done, do: func(p *play) { p.now.emits(protocol.Event{Type: protocol.EventError, Text: "模型忙"}) }, says: fixed, want: ""},
		"an answer of a task in the middle": {result: done, do: func(p *play) {
			p.notes(protocol.Event{Type: protocol.EventAnswer, Text: "因为到期了", From: []protocol.MessageFrom{{TaskID: p.work.ID, Kind: protocol.MessageAnswer}}})
		}, says: fixed, want: ""},
		"something goes from the board": {result: done, do: func(p *play) { p.notes(protocol.Event{Type: protocol.EventSettled, Settled: &protocol.SettledNote{}}) }, says: fixed, want: ""},
		"a merge that is held up": {off: true, result: func(p *play) {
			w := p.turn(p.t, "修好白屏")
			p.must(p.t, p.work.ID, protocol.AgentHubRequest{Action: protocol.HubStatus, Blocked: ptr("缺一个账号")})
			w.says("先这样").ends()
		}, says: fixed, want: ""},
		"nor for what is not on the board": {off: true, result: func(p *play) { p.turn(p.t, "修好白屏").says("合好了").ends() }, do: func(p *play) { p.m.forgetOnly(p.work.ID) }, says: fixed, want: ""},
		"nobody knows yet whether to look": {result: done, do: func(p *play) { p.m.forgetOnly(p.work.ID) }, says: fixed, want: ""},
		"something else can be tried": {result: done, do: func(p *play) {
			other := p.gives(p.t, p.id, "首页提速", false)
			p.changes(p.turn(p.t, "首页提速")).says("快了一半").ends()
			eventuallyTrue(p.t, "it is through", func() bool { return p.thing(p.t, other.ID).Rested })
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: p.thing(p.t, other.ID).ID, Todo: &protocol.TodoChange{Ready: ptr("打开首页看快不快"), Result: ptr("快了")}})
		}, says: "首页好了", want: protocol.WordReady},
		"it writes to one that broke down before": {result: func(p *play) {
			p.other = p.gives(p.t, p.id, "首页提速", true)
			p.turn(p.t, "首页提速").breaks()
			p.turn(p.t, "首页提速」").says("首页那件出错了").ends()
			p.wait(p.t, p.id, protocol.TaskIdle)
			p.before++
			done(p)
		}, do: func(p *play) {
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.other.ID, Text: "接着做"})
		}, says: "让首页那件接着做", want: ""},
		"it takes a last turn by itself": {result: func(p *play) { p.lockTask(p.t, p.id, func(b *task) { b.wakes = maxWakes - 1 }); done(p) }, says: fixed, want: ""},
		"it wrote to work that goes on anyway": {result: done, do: func(p *play) {
			p.must(p.t, p.id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.work.ID, Text: "再补一条测试"})
		}, says: "让它再补一条测试", want: protocol.WordProgress},
	} {
		for _, where := range []string{"main", "beside"} {
			t.Run(where+"/"+name, func(t *testing.T) {
				p := newPlay(t, where == "beside", c.off)
				n := p.turns(t, p.id)
				c.result(p)
				p.now = p.turn(t, "你派出的任务有结果了")
				if c.do != nil {
					c.do(p)
				}
				p.now.says(c.says).ends()
				if got := p.word(t, p.id, n+p.before); got != c.want {
					t.Errorf("it reaches the user as %q, want %q", got, c.want)
				}
			})
		}
	}
}

// What is no result of work it gave away is not judged, and what the user said is answered as ever.
func TestOnlyWhatABossIsWokenForPasses(t *testing.T) {
	p := newPlay(t, false, false)
	n := p.turns(t, p.id)
	p.send(t, p.id, "首页太慢了")
	c := p.turn(t, "首页太慢了")
	// Even while they write, what it is told of does not hide the answer.
	p.must(t, p.id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.work.ID, Text: "先停一下"})
	c.says("记下了，先把白屏修完").ends()
	if got := p.word(t, p.id, n); got != "" {
		t.Errorf("an answer to the user reaches them as %q", got)
	}
	n = p.turns(t, p.id)
	// A word from the task itself: it may be about anything.
	p.must(t, p.work.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.id, Text: "用户在我这边说先别合"})
	p.turn(t, "用户在我这边说先别合").says("知道了，先不合").ends()
	if got := p.word(t, p.id, n); got != "" {
		t.Errorf("word of what the user said elsewhere reaches them as %q", got)
	}
}

func TestABossThatTellsOfEachStepPassesNothing(t *testing.T) {
	p := newPlay(t, false, false)
	if _, err := p.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Style: ptr(protocol.StyleClose)}}); err != nil {
		t.Fatal(err)
	}
	n := p.turns(t, p.id)
	p.comes().says("改好了，接着合并").ends()
	if got := p.word(t, p.id, n); got != "" {
		t.Errorf("a step reaches the user as %q", got)
	}
}

// A turn that broke down may have left anything undone: the next one shows, and so does the one that broke down.
func TestWhatATurnLeftUndoneShows(t *testing.T) {
	p := newPlay(t, false, false)
	n := p.turns(t, p.id)
	p.comes().says("改好了").breaks()
	if got := p.word(t, p.id, n); got != "" {
		t.Errorf("a turn that broke down reaches the user as %q", got)
	}
	n = p.turns(t, p.id)
	p.gives(t, p.id, "首页提速", true)
	p.turn(t, "首页提速").says("快了一半").ends()
	p.turn(t, "你派出的任务有结果了").says("首页快了一半").ends()
	if got := p.word(t, p.id, n); got != "" {
		t.Errorf("the turn after it reaches the user as %q", got)
	}
	n = p.turns(t, p.id)
	p.gives(t, p.id, "会员页年付", true)
	p.turn(t, "会员页年付").says("接好付款了").ends()
	p.turn(t, "你派出的任务有结果了").says("付款接好了").ends()
	if got := p.word(t, p.id, n); got != protocol.WordProgress {
		t.Errorf("the one after that reaches the user as %q", got)
	}
}

// Of several results one that nobody goes on with is enough.
func TestOneOfSeveralIsEnough(t *testing.T) {
	p := newPlay(t, false, false)
	n := p.turns(t, p.id)
	p.gives(t, p.id, "首页提速", false)
	c := p.comes()
	p.turn(t, "首页提速").breaks()
	p.gives(t, p.id, "合并白屏", true)
	c.says("白屏好了，在合并").ends()
	if got := p.word(t, p.id, n); got != protocol.WordProgress {
		t.Fatalf("the first reaches the user as %q", got)
	}
	n = p.turns(t, p.id)
	p.changes(p.turn(t, "合并白屏")).says("合好了").ends()
	eventuallyTrue(t, "both are told", func() bool { return p.is(t, p.id) == protocol.TaskRunning })
	p.turn(t, "你派出的任务有结果了").says("首页那件出错了，白屏合好了").ends()
	if got := p.word(t, p.id, n); got != protocol.WordFailed {
		t.Errorf("work that broke down among others reaches the user as %q", got)
	}
}

// What a task had left in the background may go with its process: it counts as done, and nobody goes on with it.
func TestWorkThatLostWhatItLeftRunningShows(t *testing.T) {
	for name, c := range map[string]struct {
		gone func(p *play, c *cue)
		on   bool
		want protocol.TurnWord
	}{
		"it ended": {gone: func(p *play, c *cue) {
			c.emits(protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "bg", AgentTaskID: "a1", StepStatus: protocol.StepCompleted})
		}, want: protocol.WordProgress},
		"its agent is gone":    {gone: func(p *play, c *cue) { _ = c.sess.Close() }, want: ""},
		"riftd was restarted":  {gone: func(p *play, c *cue) { p.restart(p.t) }, want: ""},
		"and it went on since": {gone: func(p *play, c *cue) { _ = c.sess.Close() }, on: true, want: protocol.WordProgress},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlay(t, false, false)
			n := p.turns(t, p.id)
			w := p.changes(p.turn(t, "修好白屏"))
			w.emits(protocol.Event{Type: protocol.EventToolCall, ToolUseID: "bg", Tool: "Bash", Input: map[string]any{"command": "make check"}},
				protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "bg", AgentTaskID: "a1", Background: true},
				protocol.Event{Type: protocol.EventToolResult, ToolUseID: "bg", Text: "running"})
			w.says("改好了，在跑检查").ends()
			p.turn(t, "你派出的任务有结果了").says("改好了，在跑检查").ends()
			if got := p.word(t, p.id, n); got != protocol.WordProgress {
				t.Fatalf("while it runs it reaches the user as %q", got)
			}
			p.wait(t, p.id, protocol.TaskIdle)
			n = p.turns(t, p.id)
			c.gone(p, w)
			p.turn(t, "你派出的任务有结果了").says("改好了").ends()
			got := p.word(t, p.id, n)
			if c.on {
				if got != "" {
					t.Fatalf("what was lost reaches the user as %q", got)
				}
				p.wait(t, p.id, protocol.TaskIdle)
				n = p.turns(t, p.id)
				p.must(t, p.id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.work.ID, Text: "再跑一遍"})
				p.turn(t, "再跑一遍").says("检查过了").ends()
				p.turn(t, "你派出的任务有结果了").says("检查过了").ends()
				got = p.word(t, p.id, n)
			}
			if got != c.want {
				t.Errorf("it reaches the user as %q, want %q", got, c.want)
			}
		})
	}
}

// Killed, riftd writes nothing down of what went with it: that it never ended has to be enough.
func TestWhatNeverEndedCountsAsLost(t *testing.T) {
	p := newPlay(t, false, false)
	ctx := context.Background()
	step := func(ev protocol.Event) {
		t.Helper()
		ev.TaskID, ev.ToolUseID, ev.AgentTaskID = p.work.ID, "bg", "a1"
		if _, err := p.st.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	step(protocol.Event{Type: protocol.EventTaskStarted, Background: true})
	if !p.m.lostHalfway(ctx, p.work.ID) {
		t.Error("what never ended counts as done")
	}
	step(protocol.Event{Type: protocol.EventTaskFinished, StepStatus: protocol.StepCompleted})
	if p.m.lostHalfway(ctx, p.work.ID) {
		t.Error("what ended counts as lost")
	}
}

// An agent that goes on by itself for no reason anybody knows is not judged.
func TestATurnNobodyKnowsTheReasonOfShows(t *testing.T) {
	p := newPlay(t, false, true)
	n := p.turns(t, p.id)
	p.turn(t, "修好白屏").says("改好了").ends()
	c := p.turn(t, "你派出的任务有结果了")
	c.says("改好了").ends()
	p.word(t, p.id, n)
	p.wait(t, p.id, protocol.TaskIdle)
	n = p.turns(t, p.id)
	c.says("再看了一遍，都在").ends()
	if got := p.word(t, p.id, n); got != "" {
		t.Errorf("it reaches the user as %q", got)
	}
}

// A command a boss left running wakes it by itself: then it goes by who had wanted it.
func TestItsOwnCommandInTheBackground(t *testing.T) {
	for name, c := range map[string]struct {
		asked bool
		how   protocol.StepStatus
		says  string
		does  bool
		want  protocol.TurnWord
	}{
		"for a result":            {how: protocol.StepCompleted, says: "检查全过了", want: protocol.WordProgress},
		"for the user":            {asked: true, how: protocol.StepCompleted, says: "检查全过了", want: ""},
		"it failed":               {how: protocol.StepFailed, says: "检查有一项没过", want: ""},
		"it failed and one is at": {how: protocol.StepFailed, says: "检查有一项没过，正在改", does: true, want: protocol.WordProgress},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlay(t, false, false)
			n := p.turns(t, p.id)
			var turn *cue
			if c.asked {
				p.send(t, p.id, "检查过了没有")
				turn = p.turn(t, "检查过了没有")
			} else {
				turn = p.comes()
			}
			turn.emits(protocol.Event{Type: protocol.EventToolCall, ToolUseID: "bg", Tool: "Bash", Input: map[string]any{"command": "gh run watch 1"}},
				protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "bg", AgentTaskID: "a1", Background: true},
				protocol.Event{Type: protocol.EventToolResult, ToolUseID: "bg", Text: "running"})
			turn.says("在跑检查").ends()
			p.word(t, p.id, n)
			n = p.turns(t, p.id)
			turn.emits(protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "bg", AgentTaskID: "a1", StepStatus: c.how})
			turn.emits(protocol.Event{Type: protocol.EventAssistantText, Text: c.says})
			p.wait(t, p.id, protocol.TaskRunning)
			if c.does {
				p.must(t, p.id, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: p.work.ID, Text: "接着改"})
			}
			turn.ends()
			if got := p.word(t, p.id, n); got != c.want {
				t.Errorf("it reaches the user as %q, want %q", got, c.want)
			}
		})
	}
}

// What another device says of whose turn it is counts; one that does not say, as before 0290, has all of it shown.
func TestWhatComesFromAnotherDevice(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		from  protocol.MessageFrom
		busy  bool
		word  protocol.TurnWord
		alone bool
	}{
		"for its boss":                     {from: protocol.MessageFrom{Kind: protocol.MessageDone, Next: protocol.NextBoss}},
		"for the user":                     {from: protocol.MessageFrom{Kind: protocol.MessageDone, Next: protocol.NextUser}, word: protocol.WordRead},
		"looked up, nobody knows for whom": {from: protocol.MessageFrom{Kind: protocol.MessageDone, Next: protocol.NextLook}, alone: true},
		"from an older Rift":               {from: protocol.MessageFrom{Kind: protocol.MessageDone}, alone: true},
		"it goes on there":                 {from: protocol.MessageFrom{Kind: protocol.MessageDone}, busy: true},
		"it broke down":                    {from: protocol.MessageFrom{Kind: protocol.MessageFailed}, word: protocol.WordFailed},
		"and goes on":                      {from: protocol.MessageFrom{Kind: protocol.MessageFailed}, busy: true},
		"it was deleted":                   {from: protocol.MessageFrom{Kind: protocol.MessageGone}, alone: true},
	} {
		c.from.TaskID, c.from.DeviceID = "t_"+strings.ReplaceAll(name, " ", ""), "d_box"
		if err := b.st.PutAway(ctx, store.Away{TaskID: c.from.TaskID, ParentID: b.boss.ID, DeviceID: "d_box", Title: name}); err != nil {
			t.Fatal(err)
		}
		if !c.busy {
			if err := b.st.AwayRests(ctx, c.from.TaskID); err != nil {
				t.Fatal(err)
			}
		}
		h := wakeTurn{results: []protocol.MessageFrom{c.from}}
		b.m.leftOpen(ctx, b.boss.ID, &h)
		if h.word != c.word || h.alone != c.alone {
			t.Errorf("%s: %q alone %v, want %q %v", name, h.word, h.alone, c.word, c.alone)
		}
	}
}

func TestADeviceSaysWhoseTurnItIs(t *testing.T) {
	l := newLan(t, "desk", "box")
	for text, want := range map[string]protocol.NextTurn{
		"[[write main.go]]": protocol.NextBoss,
		"查一下为什么慢":           protocol.NextUser,
	} {
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, Title: "看看首页 " + string(want), Project: "app", Device: "box"}); err != nil {
			t.Fatal(err)
		}
		var got protocol.MessageFrom
		eventuallyTrue(t, "the result of "+text, func() bool {
			for _, ev := range find(l.devs["desk"].events(t, l.devs["desk"].boss.ID), protocol.EventUserMessage) {
				for _, f := range ev.From {
					if strings.HasSuffix(f.Title, " "+string(want)) && f.Kind == protocol.MessageDone {
						got = f
						return true
					}
				}
			}
			return false
		})
		if got.DeviceID != "d_box" || got.Next != want {
			t.Errorf("%s: %+v, want %q", text, got, want)
		}
	}
}

// What the user asked to know is for them to read, on the board or off it. What the boss has done by itself is not, nor
// what changed code and has yet to be checked.
func TestWhatTheUserAskedToKnowShows(t *testing.T) {
	why := "首页为什么慢"
	for _, beside := range []bool{false, true} {
		for name, c := range map[string]struct {
			do   func(t *testing.T, p *play) (turns int, last *cue)
			want protocol.TurnWord
		}{
			"looked up for them": {func(t *testing.T, p *play) (int, *cue) {
				p.asksFor(t, why, "查首页为什么慢")
				n := p.turns(t, p.id)
				p.turn(t, "查首页为什么慢").says("图太大").ends()
				return n, p.turn(t, "你派出的任务有结果了")
			}, protocol.WordRead},
			"looked up once more after that": {func(t *testing.T, p *play) (int, *cue) {
				p.asksFor(t, why, "查首页为什么慢")
				n := p.turns(t, p.id)
				p.turn(t, "查首页为什么慢").says("图太大").ends()
				c := p.turn(t, "你派出的任务有结果了")
				p.gives(t, p.id, "查是哪张图", true)
				c.says("图太大，再查是哪张").ends()
				p.word(t, p.id, n)
				p.wait(t, p.id, protocol.TaskIdle)
				p.turn(t, "查是哪张图").says("最上面那张").ends()
				return n + 1, p.turn(t, "你派出的任务有结果了")
			}, protocol.WordRead},
			"nobody knows who asked": {func(t *testing.T, p *play) (int, *cue) {
				p.lockTask(t, p.id, func(b *task) { b.byOthers, b.asks = false, nil })
				p.gives(t, p.id, "查首页为什么慢", true)
				n := p.turns(t, p.id)
				p.turn(t, "查首页为什么慢").says("图太大").ends()
				return n, p.turn(t, "你派出的任务有结果了")
			}, ""},
			"a merge they asked for": {func(t *testing.T, p *play) (int, *cue) {
				p.asksFor(t, "先合了吧", "合并这两件")
				n := p.turns(t, p.id)
				p.changes(p.turn(t, "合并这两件")).says("合好了").ends()
				return n, p.turn(t, "你派出的任务有结果了")
			}, protocol.WordProgress},
			"a check after a change they asked for": {func(t *testing.T, p *play) (int, *cue) {
				p.asksFor(t, "先合了吧", "合并这两件")
				n := p.turns(t, p.id)
				p.changes(p.turn(t, "合并这两件")).says("合好了").ends()
				c := p.turn(t, "你派出的任务有结果了")
				p.gives(t, p.id, "全跑一遍", true)
				c.says("合好了，在检查").ends()
				p.word(t, p.id, n)
				p.wait(t, p.id, protocol.TaskIdle)
				p.turn(t, "全跑一遍").says("都过了").ends()
				return n + 1, p.turn(t, "你派出的任务有结果了")
			}, protocol.WordProgress},
		} {
			t.Run(fmt.Sprintf("%s/beside_%v", name, beside), func(t *testing.T) {
				p := newPlay(t, beside, false)
				n, last := c.do(t, p)
				last.says("有结果了，记下了").ends()
				if got := p.word(t, p.id, n); got != c.want {
					t.Errorf("it reaches the user as %q, want %q", got, c.want)
				}
			})
		}
	}
}

// asksFor has the user say something, upon which the boss gives work away that is not on the board.
func (p *play) asksFor(t *testing.T, says, gives string) {
	t.Helper()
	p.send(t, p.id, says)
	c := p.turn(t, says)
	p.gives(t, p.id, gives, true)
	c.says("派人去做了").ends()
	p.wait(t, p.id, protocol.TaskIdle)
}

// The same from another device, which knows whether code changed, while the one of the boss knows who asked.
func TestWhatTheUserAskedToKnowElsewhereShows(t *testing.T) {
	l := newLan(t, "desk", "box")
	d := l.devs["desk"]
	for _, c := range []struct {
		text string
		own  bool
		next protocol.NextTurn
		want protocol.TurnWord
	}{
		{"看看为什么慢", false, protocol.NextLook, protocol.WordRead},
		{"跑一遍检查", true, protocol.NextLook, protocol.WordProgress},
		{"[[edit merged.go package x]]", false, protocol.NextBoss, protocol.WordProgress},
	} {
		d.wait(t, d.boss.ID, protocol.TaskIdle)
		d.send(t, d.boss.ID, "在吗")
		d.wait(t, d.boss.ID, protocol.TaskIdle)
		d.lockBoss(t, func(b *task) { b.byOthers = c.own })
		n := len(find(d.events(t, d.boss.ID), protocol.EventTurnDone))
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: c.text, OffBoard: true, Project: "app", Device: "box"}); err != nil {
			t.Fatal(err)
		}
		eventuallyTrue(t, "the result of "+c.text, func() bool { return len(find(d.events(t, d.boss.ID), protocol.EventTurnDone)) > n })
		evs := d.events(t, d.boss.ID)
		told := find(evs, protocol.EventUserMessage)
		if f := told[len(told)-1].From; len(f) != 1 || f[0].DeviceID != "d_box" || f[0].Next != c.next {
			t.Errorf("%s: told %+v, want %q", c.text, f, c.next)
		}
		if got := find(evs, protocol.EventTurnDone)[n].Word; got != c.want {
			t.Errorf("%s reaches the user as %q, want %q", c.text, got, c.want)
		}
	}
}

// What a task writes to its boss speaks to the boss, and means the user as often as not.
func TestWhatATaskLeavesToThem(t *testing.T) {
	for text, want := range map[string]bool{
		"改好了。用哪种颜色要用户定": true, "两种都行，要你定": true, "请你决定用哪个": true, "等你确认后再合": true, "需要您批准": true, "等你点头再合": true, "要您同意才能删": true, "方案写好了，请确认": true, "你来选一个": true,
		"改好了，测试都过了": false, "已合并，没有冲突": false, "这一步不需要你确认": false, "没有要你定的": false, "代码里写的是 `要你定`": false,
	} {
		if got := leavesToThem(text); got != want {
			t.Errorf("%s: %v", text, got)
		}
	}
}

// Neither a notification nor a number for what passes; both for the rest, also once riftd was restarted.
func TestWhatPassesNeitherNotifiesNorCounts(t *testing.T) {
	p := newPlay(t, false, false)
	ctx := context.Background()
	how := func() (task protocol.Task) {
		t.Helper()
		all, err := p.m.Tasks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ID == p.id })
		return all[i]
	}
	read := func() {
		t.Helper()
		seen := how().UpdatedAt
		if _, err := p.m.SetSeen(ctx, p.id, protocol.SetSeenRequest{SeenAt: seen, ReadTo: seen}); err != nil {
			t.Fatal(err)
		}
	}
	read()
	notes, stop := p.m.Subscribe(1000)
	defer stop()
	n := p.turns(t, p.id)
	p.comes().says("改好了，接着合并").ends()
	if got := p.word(t, p.id, n); got != protocol.WordProgress {
		t.Fatalf("it reaches the user as %q", got)
	}
	p.wait(t, p.id, protocol.TaskIdle)
	if x := how(); !x.Hushed || !x.Passing || x.Unread != 0 {
		t.Errorf("what passes: hushed %v passing %v unread %d", x.Hushed, x.Passing, x.Unread)
	}
	for len(notes) > 0 {
		if x := (<-notes).Task; x != nil && x.ID == p.id && x.Status == protocol.TaskIdle && (!x.Hushed || !x.Passing) {
			t.Error("the clients are told to notify of what passes")
		}
	}
	p.restart(t)
	if x := how(); !x.Hushed || !x.Passing || x.Unread != 0 {
		t.Errorf("after a restart: hushed %v passing %v unread %d", x.Hushed, x.Passing, x.Unread)
	}
	p.send(t, p.id, "在吗")
	p.turn(t, "在吗").says("在").ends()
	p.wait(t, p.id, protocol.TaskIdle)
	if x := how(); x.Hushed || x.Passing || x.Unread != 1 {
		t.Errorf("an answer: hushed %v passing %v unread %d", x.Hushed, x.Passing, x.Unread)
	}
	read()
	n = p.turns(t, p.id)
	p.itself()
	p.gives(t, p.id, "首页提速", true)
	p.turn(t, "首页提速").breaks()
	p.turn(t, "你派出的任务有结果了").says("首页那件出错了").ends()
	if got := p.word(t, p.id, n); got != protocol.WordFailed {
		t.Fatalf("it reaches the user as %q", got)
	}
	p.wait(t, p.id, protocol.TaskIdle)
	if x := how(); x.Hushed || x.Passing || x.Unread != 1 {
		t.Errorf("what is for the user: hushed %v passing %v unread %d", x.Hushed, x.Passing, x.Unread)
	}
	// What passes after it leaves the number as it is.
	n = p.turns(t, p.id)
	p.gives(t, p.id, "会员页年付", true)
	p.turn(t, "会员页年付").says("接好付款了").ends()
	p.turn(t, "你派出的任务有结果了").says("付款接好了").ends()
	if got := p.word(t, p.id, n); got != protocol.WordProgress {
		t.Fatalf("it reaches the user as %q", got)
	}
	p.wait(t, p.id, protocol.TaskIdle)
	if x := how(); !x.Hushed || !x.Passing || x.Unread != 1 {
		t.Errorf("what passes after it: hushed %v passing %v unread %d", x.Hushed, x.Passing, x.Unread)
	}
}

// Whatever comes in whatever order, each turn is one or the other, all it said is there, and what is for the user never
// passes.
func TestNothingGetsLostWhateverComes(t *testing.T) {
	seed := time.Now().UnixNano()
	r := rand.New(rand.NewSource(seed))
	p := newPlay(t, false, true)
	p.turn(t, "修好白屏").says("改好了").ends()
	p.turn(t, "你派出的任务有结果了").says("开始").ends()
	p.wait(t, p.id, protocol.TaskIdle)
	from := p.turns(t, p.id)
	want := map[string]bool{}
	for i := range 40 {
		says := fmt.Sprintf("第 %d 轮", i)
		n := p.turns(t, p.id)
		switch k := r.Intn(6); k {
		case 0, 1:
			if k == 1 {
				p.restart(t)
			}
			p.send(t, p.id, says)
			p.turn(t, says).says(says).ends()
			want[says] = true
		default:
			what := fmt.Sprintf("第 %d 件", i)
			p.itself()
			p.gives(t, p.id, what, true)
			work := p.turn(t, what)
			if k == 2 {
				work.breaks()
			} else {
				work.says("好了").ends()
			}
			c := p.turn(t, "你派出的任务有结果了")
			if want[says] = k == 2 || k == 3; k == 3 {
				p.tell(protocol.WordStuck)
			}
			c.says(says).ends()
		}
		p.word(t, p.id, n)
		p.wait(t, p.id, protocol.TaskIdle)
	}
	turn, said, passed := 0, map[string]bool{}, ""
	for _, ev := range p.events(t, p.id) {
		switch ev.Type {
		case protocol.EventAssistantText:
			passed = ev.Text
		case protocol.EventTurnDone:
			if turn++; turn <= from {
				continue
			}
			said[passed] = true
			if shows := ev.Word != protocol.WordProgress; shows != want[passed] {
				t.Errorf("seed %d: %s shows %v, want %v", seed, passed, shows, want[passed])
			}
		}
	}
	for says := range want {
		if !said[says] {
			t.Errorf("seed %d: %s is gone", seed, says)
		}
	}
}

// Its job says when it has to use the tool, and what becomes of the rest.
func TestTheGuideSaysWhatPasses(t *testing.T) {
	c := protocol.Category{ID: "work", Name: "工作", Ways: protocol.BossWays{Name: "小北", Style: protocol.StyleSteady}}
	for _, text := range []string{boss.Guide(c, boss.Projects{}, nil), boss.ChatGuide(c, boss.Projects{}, nil)} {
		for _, want := range []string{"一行“进展”", "tell_user", "（decide）", "（stuck）", "（asked）", "拿不准就用"} {
			if !strings.Contains(text, want) {
				t.Errorf("it does not say %s", want)
			}
		}
	}
}

func TestTheToolSaysWhy(t *testing.T) {
	p := newPlay(t, false, false)
	for _, why := range []protocol.TurnWord{"", protocol.WordProgress, protocol.WordReady, "else"} {
		if _, err := p.call(p.id, protocol.AgentHubRequest{Action: protocol.HubTell, Why: why}); err == nil {
			t.Errorf("took %q", why)
		}
	}
	if _, err := p.call(p.work.ID, protocol.AgentHubRequest{Action: protocol.HubTell, Why: protocol.WordStuck}); err == nil {
		t.Error("a task that is no boss has it")
	}
}
