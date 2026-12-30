package tasks

import (
	"context"
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

const goesOn = "[[slow 60000]]"

// newLine is a bossed whose boss may have so many at work at a time.
func newLine(t *testing.T, hands int, change ...func(*Options)) *bossed {
	t.Helper()
	b := newBossed(t, append([]func(*Options){func(o *Options) { o.AskGrace, o.AwayGrace = time.Nanosecond, time.Nanosecond }}, change...)...)
	b.hands(t, hands)
	return b
}

func (b *bossed) hands(t *testing.T, n int) {
	t.Helper()
	if _, err := b.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &n}}); err != nil {
		t.Fatal(err)
	}
}

// give has the boss give work away and returns what is on the board of it, if it waits.
func (b *bossed) give(t *testing.T, title, text string, more ...func(*protocol.AgentHubRequest)) string {
	t.Helper()
	req := protocol.AgentHubRequest{Action: protocol.HubStart, Title: title, Text: text, Project: "app"}
	for _, f := range more {
		f(&req)
	}
	said := b.must(t, b.boss.ID, req)
	if got := queued.FindStringSubmatch(said); got != nil {
		return got[1]
	}
	if !handed.MatchString(said) {
		t.Fatalf("neither begun nor in line: %s", said)
	}
	return ""
}

// doneBy are the tasks that do or did what is called title: one the boss gave away at once is named by its first words, and
// only the board has the title.
func (b *bossed) doneBy(t *testing.T, title string) []protocol.Task {
	t.Helper()
	list, err := b.m.Board(context.Background(), "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	on := map[string]bool{}
	for _, x := range list.Todos {
		if x.Title == title && x.TaskID != "" {
			on[x.TaskID] = true
		}
	}
	return slices.DeleteFunc(b.workers(t), func(x protocol.Task) bool { return x.Title != title && !on[x.ID] })
}

func (b *bossed) worker(t *testing.T, title string) protocol.Task {
	t.Helper()
	if by := b.doneBy(t, title); len(by) > 0 {
		return by[0]
	}
	return protocol.Task{}
}

func (b *bossed) begins(t *testing.T, title string) protocol.Task {
	t.Helper()
	eventuallyTrue(t, title+" begins", func() bool { return b.worker(t, title).ID != "" })
	return b.worker(t, title)
}

func (b *bossed) stop(t *testing.T, title string) {
	t.Helper()
	x := b.worker(t, title)
	b.waitStreaming(t, x.ID)
	if err := b.m.Interrupt(context.Background(), x.ID); err != nil {
		t.Fatal(err)
	}
}

func (b *bossed) atHand(t *testing.T) protocol.BossHands {
	t.Helper()
	list, err := b.m.Board(context.Background(), "", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range list.Hands {
		if h.CategoryID == "work" {
			return h
		}
	}
	t.Fatalf("nobody says how much is at work: %+v", list.Hands)
	return protocol.BossHands{}
}

func (b *bossed) stuck(t *testing.T, id string) string {
	t.Helper()
	if q := b.at(t, id).Queue; q != nil {
		return q.Stuck
	}
	return ""
}

func (b *bossed) noticed(t *testing.T, words string) int {
	t.Helper()
	n := 0
	for _, ev := range find(b.events(t, b.boss.ID), protocol.EventNotice) {
		if strings.Contains(ev.Text, words) {
			n++
		}
	}
	return n
}

func TestWhatFindsNoRoomBeginsByItself(t *testing.T) {
	b := newLine(t, 1)
	if id := b.give(t, "首页加速", goesOn); id != "" {
		t.Fatal("it waits although nothing goes on")
	}
	two, three := b.give(t, "会员年付", goesOn), b.give(t, "换短信服务商", goesOn)
	if two == "" || three == "" {
		t.Fatal("more than one at work")
	}
	x, y := b.at(t, two), b.at(t, three)
	if x.State != protocol.TodoNext || x.Column != protocol.ColumnNext || x.Shows != protocol.ColumnNext || x.Title != "会员年付" || x.Queue == nil || x.Queue.Ahead != 0 ||
		y.Queue == nil || y.Queue.Ahead != 1 || x.Queue.Start.Request.Text != goesOn || x.CategoryID != "work" {
		t.Fatalf("%+v %+v\n%+v %+v", x, x.Queue, y, y.Queue)
	}
	h := b.atHand(t)
	if h.Limit != 1 || len(h.Busy) != 1 || h.Busy[0].Title != "首页加速" || h.Waiting != 2 || h.Asking != 0 || len(h.Stops) != 0 {
		t.Fatalf("%+v", h)
	}
	still(t, "it began without room", func() bool { return len(b.workers(t)) == 1 })
	b.stop(t, "首页加速")
	task := b.begins(t, "会员年付")
	if got := b.at(t, two); got.State != protocol.TodoDoing || got.TaskID != task.ID || got.Queue != nil {
		t.Errorf("%+v", got)
	}
	still(t, "both began at once", func() bool { return b.worker(t, "换短信服务商").ID == "" })
	eventuallyTrue(t, "the conversation says so", func() bool { return b.noticed(t, "「会员年付」排到了，已经开始") == 1 })
	if evs := b.told(t, b.boss.ID); slices.ContainsFunc(evs, func(ev protocol.Event) bool {
		return strings.Contains(ev.Text, "排到了") && ev.From[0].TaskID == task.ID
	}) {
		t.Error("the boss was woken for that")
	}
	b.stop(t, "会员年付")
	b.begins(t, "换短信服务商")
	if n := len(b.workers(t)); n != 3 {
		t.Errorf("%d tasks for three things", n)
	}
}

// A place that comes free is seen by the clock as well, in case nobody said so.
func TestTheClockAloneFillsAPlace(t *testing.T) {
	b := newLine(t, 1, func(o *Options) { o.LineEvery = 30 * time.Millisecond })
	at := protocol.TodoQueue{At: 1, QueuedAt: time.Now().UTC().Format(time.RFC3339Nano), Start: protocol.KeptStart{
		Caller:  protocol.HubCaller{TaskID: b.boss.ID, Role: protocol.RoleBoss, CategoryID: "work", Mode: protocol.PermissionAuto},
		Request: protocol.AgentHubRequest{Action: protocol.HubStart, Text: "写首页", Project: b.app}}}
	if _, err := b.opt.Store.AddTodo(context.Background(), protocol.Todo{ID: "todo_00000001", Title: "没人知道的一件", Project: b.app, State: protocol.TodoNext, Queue: &at}); err != nil {
		t.Fatal(err)
	}
	b.begins(t, "没人知道的一件")
}

func TestTheSameThingIsTakenOnce(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id := b.give(t, "会员页可以买年付", goesOn)
	later := b.give(t, "换短信服务商", goesOn)
	_, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "再来一遍", Title: "会员页可以买年付了", Project: "app"})
	refused(t, "the same again", err, "已经在排队")
	// With its id that changes what is to be done, not where it stands.
	said := b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "只做网页版", TodoID: id})
	mentions(t, said, "已排队：", id)
	if got := b.at(t, id); got.Queue.Start.Request.Text != "只做网页版" || got.Queue.Ahead != 0 {
		t.Errorf("%+v", got.Queue)
	}
	if got := b.at(t, later); got.Queue.Ahead != 1 {
		t.Errorf("%+v", got.Queue)
	}
	b.stop(t, "首页加速")
	task := b.begins(t, "会员页可以买年付")
	if evs := b.events(t, task.ID); !strings.Contains(evs[0].Text, "只做网页版") {
		t.Errorf("it was told %q", evs[0].Text)
	}
}

func TestWhatNeedsTheUserStaysPut(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	major := b.brings(t, "删掉旧的登录方式")
	if err := b.giveOut(major.ID, fullWords); !isUserError(err) || !strings.Contains(err.Error(), "批准") {
		t.Fatalf("%v", err)
	}
	aside, out := b.give(t, "会员年付", goesOn), b.give(t, "换短信服务商", goesOn)
	turned := b.give(t, "客服入口换位置", goesOn)
	b.say(t, b.at(t, aside), protocol.TodoChange{State: ptr(protocol.TodoLater), Note: ptr("先不做")})
	if _, err := b.m.MoveTodo(context.Background(), out, protocol.MoveTodoRequest{Move: protocol.QueueOff}); err != nil {
		t.Fatal(err)
	}
	// It turns out to be major: what was written is kept for the user's yes.
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: turned, Todo: &protocol.TodoChange{Major: ptr("用户会找不到")}})
	if got := b.at(t, turned); got.Wait != protocol.WaitMajor || got.Queue != nil || got.Ask == nil || got.Ask.Start == nil || got.Ask.Start.Request.Text != goesOn {
		t.Fatalf("%+v %+v", got, got.Ask)
	}
	b.stop(t, "首页加速")
	still(t, "something began that waits for the user", func() bool { return len(b.workers(t)) == 1 })
	// Taken up again it is not in line by that.
	b.say(t, b.at(t, aside), protocol.TodoChange{State: ptr(protocol.TodoNext)})
	still(t, "it began though the user only took it up", func() bool { return len(b.workers(t)) == 1 })
	if got := b.at(t, aside); got.Queue == nil || !got.Queue.Off || got.Queue.Start.Request.Text != goesOn {
		t.Errorf("what was written is gone: %+v", got.Queue)
	}
	// Put back in line by the user it goes on.
	if _, err := b.m.MoveTodo(context.Background(), out, protocol.MoveTodoRequest{Move: protocol.QueueOn}); err != nil {
		t.Fatal(err)
	}
	b.begins(t, "换短信服务商")
}

// What the user took out of the line a boss gives away again only when the user says so.
func TestTakenOutByTheUser(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id := b.give(t, "会员年付", goesOn)
	if _, err := b.m.MoveTodo(context.Background(), id, protocol.MoveTodoRequest{Move: protocol.QueueOff}); err != nil {
		t.Fatal(err)
	}
	if b.noticed(t, "你取消了「会员年付」的排队") != 1 {
		t.Error("its conversation does not say so")
	}
	x := b.at(t, id)
	if err := b.m.mayTakeUp(context.Background(), x, ""); !isUserError(err) {
		t.Errorf("on its own: %v", err)
	}
	if err := b.m.mayTakeUp(context.Background(), x, "还是做吧"); err != nil {
		t.Errorf("in the user's words: %v", err)
	}
	_, err := b.m.MoveTodo(context.Background(), id, protocol.MoveTodoRequest{Move: protocol.QueueFirst})
	refused(t, "moved although it is not in line", err, "没有在排队")
	_, err = b.m.MoveTodo(context.Background(), id, protocol.MoveTodoRequest{Version: x.Version - 1, Move: protocol.QueueOn})
	refused(t, "an old version", err, "刚被改过")
}

func TestTheUserChangesTheOrder(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	ids := map[string]string{}
	for _, n := range []string{"会员年付", "换短信服务商", "客服入口"} {
		ids[b.give(t, n, goesOn)] = n
	}
	order := func() string {
		todos, err := b.opt.Store.OpenTodos(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range inLineFor(todos, "work") {
			out = append(out, x.Title)
		}
		return strings.Join(out, " ")
	}
	id := func(name string) string {
		for k, n := range ids {
			if n == name {
				return k
			}
		}
		return ""
	}
	for _, c := range []struct {
		what string
		move protocol.QueueMove
		want string
	}{
		{"客服入口", protocol.QueueFirst, "客服入口 会员年付 换短信服务商"},
		{"客服入口", protocol.QueueUp, "客服入口 会员年付 换短信服务商"},
		{"客服入口", protocol.QueueDown, "会员年付 客服入口 换短信服务商"},
		{"换短信服务商", protocol.QueueUp, "会员年付 换短信服务商 客服入口"},
		{"客服入口", protocol.QueueDown, "会员年付 换短信服务商 客服入口"},
		{"会员年付", protocol.QueueOff, "换短信服务商 客服入口"},
		{"会员年付", protocol.QueueOn, "换短信服务商 客服入口 会员年付"},
	} {
		if _, err := b.m.MoveTodo(context.Background(), id(c.what), protocol.MoveTodoRequest{Move: c.move}); err != nil {
			t.Fatalf("%s %s: %v", c.what, c.move, err)
		}
		if got := order(); got != c.want {
			t.Fatalf("%s %s: %s, want %s", c.what, c.move, got, c.want)
		}
	}
	// What the others wait for goes first.
	b.give(t, "合并这一批", goesOn, func(r *protocol.AgentHubRequest) { r.First, r.OffBoard = true, true })
	if got := order(); !strings.HasPrefix(got, "合并这一批 ") {
		t.Error(got)
	}
	b.stop(t, "首页加速")
	eventuallyTrue(t, "it begins and is no thing of its own", func() bool {
		return !strings.Contains(order(), "合并这一批") && len(b.workers(t)) == 2
	})
	h := b.atHand(t)
	if len(h.Busy) != 1 || h.Waiting != 3 {
		t.Errorf("work that is not on the board is not counted: %+v", h)
	}
	list, _ := b.m.Board(context.Background(), "", 0, true)
	if slices.ContainsFunc(list.Todos, func(x protocol.Todo) bool { return x.Title == "合并这一批" }) {
		t.Error("it stays on the board")
	}
}

// What takes a place and is on no board goes by the title its boss gave it, not by how what it is told begins.
func TestWorkOffTheBoardGoesByTheTitleOfTheBoss(t *testing.T) {
	b := newLine(t, 1)
	off := func(r *protocol.AgentHubRequest) { r.OffBoard = true }
	shown := func() string {
		h := b.atHand(t)
		if len(h.Busy) != 1 {
			return ""
		}
		return h.Busy[0].Title
	}
	b.give(t, "合并这一批", goesOn, off)
	if got := shown(); got != "合并这一批" {
		t.Fatalf("begun at once it is called %q", got)
	}
	first := b.workers(t)[0].ID
	b.give(t, "检查安装包", goesOn, off)
	b.waitStreaming(t, first)
	if err := b.m.Interrupt(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "what waited begins under its title", func() bool { return shown() == "检查安装包" })
	if renamed, err := b.opt.Store.Renamed(context.Background(), first); err != nil || !renamed {
		t.Errorf("its agent may call it something else: %v %v", renamed, err)
	}
}

func TestTheUserWaitsForNoRoom(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id, next := b.give(t, "会员年付", goesOn), b.give(t, "换短信服务商", goesOn)
	got, err := b.m.StartTodo(context.Background(), id, b.at(t, id).Version)
	if err != nil || got.State != protocol.TodoDoing || got.TaskID == "" {
		t.Fatalf("%+v %v", got, err)
	}
	if h := b.atHand(t); len(h.Busy) != 2 || h.Limit != 1 {
		t.Errorf("%+v", h)
	}
	// Nothing begins by itself before there is room again.
	b.stop(t, "首页加速")
	still(t, "it began though one goes on", func() bool { return b.at(t, next).TaskID == "" })
	b.stop(t, "会员年付")
	b.begins(t, "换短信服务商")
}

// One that asks the user something takes no place, but as many as may be at work hold up the line.
func TestWaitingForTheUserTakesNoPlace(t *testing.T) {
	b := newLine(t, 2)
	b.give(t, "首页加速", goesOn)
	asks := "[[bash rm -rf x]]"
	b.workdir = b.app
	for i, title := range []string{"要批准的甲", "要批准的乙"} {
		x, err := b.m.create(context.Background(), Creator{}, protocol.CreateTaskRequest{Workdir: b.app, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto,
			Prompt: asks, ClientMsgID: fmt.Sprint("asks", i)}, lineage{parent: b.boss.ID, title: title})
		if err != nil {
			t.Fatal(err)
		}
		b.wait(t, x.ID, protocol.TaskWaiting)
		if i == 0 {
			if h := b.atHand(t); len(h.Busy) != 1 || h.Asking != 1 {
				t.Fatalf("%+v", h)
			}
			if id := b.give(t, "会员年付", goesOn); id != "" {
				t.Fatal("it waits for one that waits for the user")
			}
			b.stop(t, "会员年付")
		}
	}
	id := b.give(t, "换短信服务商", goesOn)
	if id == "" {
		t.Fatal("with two that wait for the user a third began")
	}
	still(t, "it began all the same", func() bool { return b.at(t, id).TaskID == "" })
	x := b.worker(t, "要批准的甲")
	if err := b.m.Interrupt(context.Background(), x.ID); err != nil {
		t.Fatal(err)
	}
	b.begins(t, "换短信服务商")
}

func TestAPlaceIsKeptForAMoment(t *testing.T) {
	b := newLine(t, 1, func(o *Options) { o.AskGrace = time.Hour })
	x := protocol.Task{Status: protocol.TaskWaiting}
	if works(x) || !asksHalfway(x) {
		t.Fatal("what waits for the user")
	}
	child := b.begin(t, protocol.PermissionAuto, "[[bash rm -rf x]]", lineage{parent: b.boss.ID})
	b.wait(t, child.ID, protocol.TaskWaiting)
	if h := b.atHand(t); len(h.Busy) != 1 || h.Asking != 1 {
		t.Errorf("%+v", h)
	}
	// A task that is no boss is refused by both numbers together.
	me, _ := b.m.kinship(b.boss.ID)
	if h, err := b.m.handsOf(context.Background(), b.boss.ID, me); err != nil || len(h.busy)+h.waiting != 1 {
		t.Errorf("counted twice: %+v %v", h, err)
	}
}

// What was cut off long ago, or is no longer to be done, does not hold up the line for good.
func TestWhatNobodyGoesOnWithIsForgotten(t *testing.T) {
	b := newLine(t, 1)
	ctx := context.Background()
	cut := func(id string) {
		t.Helper()
		b.m.Close()
		if _, err := b.opt.Store.CreateTask(ctx, protocol.Task{ID: id, Title: id, Workdir: b.app, Agent: protocol.AgentClaudeCode, Status: protocol.TaskRunning,
			PermissionMode: protocol.PermissionAuto, ParentTaskID: b.boss.ID, ParentRole: protocol.RoleBoss}); err != nil {
			t.Fatal(err)
		}
		b.m = b.newManager(t)
	}
	cut("t_old")
	if h := b.atHand(t); h.Asking != 1 {
		t.Fatalf("%+v", h)
	}
	b.setNow(func() time.Time { return time.Now().Add(25 * time.Hour) })
	if h := b.atHand(t); h.Asking != 0 {
		t.Errorf("a day later: %+v", h)
	}
	b.setNow(time.Now)
	if _, err := b.opt.Store.AddTodo(ctx, protocol.Todo{ID: "todo_00000002", Title: "放下的一件", Project: b.app, State: protocol.TodoLater, TaskID: "t_old"}); err != nil {
		t.Fatal(err)
	}
	if h := b.atHand(t); h.Asking != 0 {
		t.Errorf("put aside: %+v", h)
	}
}

func TestOneThatIsAtItAgainIsNotDoneTwice(t *testing.T) {
	b := newLine(t, 4)
	b.give(t, "会员年付", "写会员页")
	task := b.begins(t, "会员年付")
	b.wait(t, task.ID, protocol.TaskIdle)
	var id string
	eventuallyTrue(t, "it is on the board", func() bool { id = b.m.doingTodo(task.ID); return id != "" })
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{State: ptr(protocol.TodoNext)}})
	if got := b.at(t, id); got.TaskID != "" || got.LastTaskID != task.ID {
		t.Fatalf("%+v", got)
	}
	b.send(t, task.ID, goesOn)
	b.wait(t, task.ID, protocol.TaskRunning)
	_, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: id, Text: "再做一遍"})
	refused(t, "given to another", err, "又在做了")
	_, err = b.m.StartTodo(context.Background(), id, 0)
	refused(t, "begun by the user", err, "又在做了")
	if err := b.m.Interrupt(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	b.wait(t, task.ID, protocol.TaskInterrupted)
	if _, err := b.m.StartTodo(context.Background(), id, 0); err != nil {
		t.Errorf("once it is at rest: %v", err)
	}
}

func (b *bossed) again(t *testing.T) {
	t.Helper()
	b.m.Close()
	b.m = b.newManager(t)
}

func TestTheLineOutlivesARestart(t *testing.T) {
	b := newLine(t, 2)
	b.give(t, "首页加速", goesOn)
	b.give(t, "文章筛选", goesOn)
	id := b.give(t, "会员年付", goesOn)
	if id == "" {
		t.Fatal("it did not wait")
	}
	b.waitStreaming(t, b.worker(t, "首页加速").ID)
	b.waitStreaming(t, b.worker(t, "文章筛选").ID)
	b.again(t)
	// Both were cut off and wait for the user to have them go on: that would be three.
	still(t, "it began though two wait to go on", func() bool { return b.at(t, id).TaskID == "" })
	if h := b.atHand(t); h.Asking != 2 || h.Waiting != 1 {
		t.Errorf("%+v", h)
	}
	x := b.worker(t, "首页加速")
	if _, err := b.m.ContinueLater(context.Background(), x.ID, x.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	task := b.begins(t, "会员年付")
	if evs := b.events(t, task.ID); !strings.HasPrefix(evs[0].Text, goesOn) {
		t.Errorf("not what was asked for: %q", evs[0].Text)
	}
}

// As riftd starts it does not know yet which device it is on: its boss did not move away for that.
func TestNotKnowingItselfIsNotWithoutItsBoss(t *testing.T) {
	l := one(t, "desk", "box")
	desk := l.devs["desk"]
	desk.opt.AskGrace, desk.opt.LineRetry, desk.opt.LineEvery = time.Nanosecond, 50*time.Millisecond, 50*time.Millisecond
	l.restart("desk")
	desk.hands(t, 2)
	desk.give(t, "first", goesOn)
	desk.give(t, "other", goesOn)
	id := desk.give(t, "second", "do it")
	desk.waitStreaming(t, desk.worker(t, "first").ID)
	var known atomic.Bool
	self := desk.opt.SelfDeviceID
	desk.opt.SelfDeviceID = func() string {
		if !known.Load() {
			return ""
		}
		return self()
	}
	l.restart("desk")
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if got := desk.at(t, id); !lined(got) {
			t.Fatalf("it is out of the line: %+v", got.Queue)
		}
	}
	known.Store(true)
	x := desk.worker(t, "first")
	if _, err := desk.m.ContinueLater(context.Background(), x.ID, x.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	desk.begins(t, "second")
}

// riftd stops at any point of beginning something: it begins once all the same.
func TestStoppedWhileItBegins(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		made  bool
		board bool
		state protocol.TodoState
	}{
		{"before the task was made", false, true, protocol.TodoNext},
		{"while it was held for it", false, true, protocol.TodoDoing},
		{"once it was made", true, true, protocol.TodoDoing},
		{"once it was made, off the board", true, false, protocol.TodoNext},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newLine(t, 1)
			b.give(t, "首页加速", goesOn)
			id := b.give(t, "会员年付", goesOn, func(r *protocol.AgentHubRequest) { r.OffBoard = !c.board })
			b.waitStreaming(t, b.worker(t, "首页加速").ID)
			b.m.Close()
			task := "t_0123456789abcdef01234567"
			if c.made {
				if _, err := b.opt.Store.CreateTask(ctx, protocol.Task{ID: task, Title: "会员年付", Workdir: b.app, Agent: protocol.AgentClaudeCode, Status: protocol.TaskIdle,
					PermissionMode: protocol.PermissionAuto, ParentTaskID: b.boss.ID, ParentRole: protocol.RoleBoss}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := b.opt.Store.ChangeTodo(ctx, id, 0, func(x *protocol.Todo) error {
				q := *x.Queue
				q.TaskID = task
				x.State, x.TaskID, x.Queue = c.state, "", &q
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			b.m = b.newManager(t)
			if !c.made {
				if got := b.at(t, id); got.State != protocol.TodoNext || got.Queue == nil || got.Queue.TaskID != "" {
					t.Fatalf("%+v %+v", got, got.Queue)
				}
				x := b.worker(t, "首页加速")
				if _, err := b.m.ContinueLater(ctx, x.ID, x.CutOff.ID); err != nil {
					t.Fatal(err)
				}
				b.begins(t, "会员年付")
			} else if got, err := b.opt.Store.Todo(ctx, id); c.board && (err != nil || got.State != protocol.TodoDoing || got.TaskID != task || got.Queue != nil) || !c.board && err == nil {
				t.Fatalf("%+v %v", got, err)
			}
			still(t, "it was begun twice", func() bool {
				return len(b.doneBy(t, "会员年付")) == 1
			})
		})
	}
}

// What cannot begin says why, tells the boss once, and lets the others go on.
func TestWhatCannotBeginLetsTheOthersPass(t *testing.T) {
	b := newLine(t, 1, func(o *Options) { o.LineRetry, o.WorktreeRoot = 50*time.Millisecond, t.TempDir() })
	gitIn(t, b.app, "init", "-q", "-b", "main")
	gitIn(t, b.app, "commit", "-q", "--allow-empty", "-m", "one")
	b.give(t, "首页加速", goesOn)
	bad := b.give(t, "会员年付", goesOn, func(r *protocol.AgentHubRequest) { r.Branch, r.Base = "feat/pay", "origin/nowhere" })
	b.give(t, "换短信服务商", goesOn)
	b.stop(t, "首页加速")
	b.begins(t, "换短信服务商")
	got := b.at(t, bad)
	if got.TaskID != "" || got.Queue == nil || !strings.Contains(got.Queue.Stuck, "找不到分支") || got.Queue.TaskID != "" {
		t.Fatalf("%+v %+v", got, got.Queue)
	}
	b.stop(t, "换短信服务商")
	told := func() int {
		n := 0
		for _, ev := range b.told(t, b.boss.ID) {
			if strings.Contains(ev.Text, bad) && strings.Contains(ev.Text, "还没开始") {
				n++
			}
		}
		return n
	}
	eventuallyTrue(t, "the boss hears why", func() bool { return told() == 1 })
	time.Sleep(300 * time.Millisecond)
	if n := told(); n != 1 {
		t.Errorf("told %d times", n)
	}
}

// What another repository has got since is where the work starts from.
func TestStartsFromTheLatest(t *testing.T) {
	b := newLine(t, 1, func(o *Options) { o.WorktreeRoot = t.TempDir() })
	far := filepath.Join(t.TempDir(), "far")
	gitIn(t, b.app, "init", "-q", "-b", "main")
	gitIn(t, b.app, "commit", "-q", "--allow-empty", "-m", "one")
	gitIn(t, b.app, "clone", "-q", "--bare", b.app, far)
	gitIn(t, b.app, "remote", "add", "origin", far)
	gitIn(t, b.app, "fetch", "-q", "origin")
	old := gitIn(t, b.app, "rev-parse", "origin/main")
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, b.app, "clone", "-q", far, other)
	gitIn(t, other, "commit", "-q", "--allow-empty", "-m", "two")
	gitIn(t, other, "push", "-q", "origin", "HEAD:main")
	latest := gitIn(t, other, "rev-parse", "HEAD")
	if old == latest {
		t.Fatal("nothing new over there")
	}
	b.give(t, "首页加速", goesOn)
	b.give(t, "会员年付", goesOn, func(r *protocol.AgentHubRequest) { r.Branch, r.Base = "feat/pay", "origin/main" })
	b.stop(t, "首页加速")
	task := b.begins(t, "会员年付")
	if got := gitIn(t, task.Workdir, "rev-parse", "HEAD"); got != latest {
		t.Errorf("starts from %s, the latest is %s", got, latest)
	}
	if note := b.m.freshen(context.Background(), b.app, "origin/gone"); note == "" {
		t.Error("nobody is told that it is not the latest")
	}
	if note := b.m.freshen(context.Background(), b.app, "main"); note != "" {
		t.Errorf("a branch of its own: %s", note)
	}
}

func TestWorkInLineGoesToAnotherDevice(t *testing.T) {
	l := one(t, "desk", "box")
	l.has("box", docs)
	desk := l.devs["desk"]
	desk.opt.AskGrace, desk.opt.AwayGrace, desk.opt.LineRetry = time.Nanosecond, time.Nanosecond, 50*time.Millisecond
	desk.opt.LineEvery = 50 * time.Millisecond
	l.restart("desk")
	desk.hands(t, 1)
	away := func(r *protocol.AgentHubRequest) { r.Needs = []string{"mcp:docs"} }
	desk.give(t, "首页加速", goesOn)
	id := desk.give(t, "查一遍文档", goesOn, away)
	if id == "" {
		t.Fatal("it did not wait")
	}
	// Both tries go unanswered though the task is made: it is found, not made again.
	l.mu.Lock()
	l.lose = 2
	l.mu.Unlock()
	desk.stop(t, "首页加速")
	eventuallyTrue(t, "box has it", func() bool { return len(l.children("box", "desk")) == 1 })
	eventuallyTrue(t, "desk knows", func() bool {
		_, err := desk.opt.Store.Todo(context.Background(), id)
		return err == store.ErrNoTodo
	})
	h := desk.atHand(t)
	if len(h.Busy) != 1 || h.Busy[0].DeviceID != "d_box" || h.Busy[0].TaskID != l.children("box", "desk")[0].ID {
		t.Errorf("%+v", h)
	}
	still(t, "it was made twice", func() bool { return len(l.children("box", "desk")) == 1 })
}

// One that is away holds up only what is for it, and has it once it is back.
func TestADeviceThatIsAwayHoldsUpNobody(t *testing.T) {
	l := one(t, "desk", "box")
	l.has("box", docs)
	desk := l.devs["desk"]
	desk.opt.AskGrace, desk.opt.AwayGrace = time.Nanosecond, time.Nanosecond
	l.restart("desk")
	desk.hands(t, 1)
	desk.give(t, "首页加速", goesOn)
	id := desk.give(t, "查一遍文档", "查文档", func(r *protocol.AgentHubRequest) { r.Device = "box" })
	desk.give(t, "换短信服务商", goesOn)
	l.set(l.off, "box", true)
	desk.stop(t, "首页加速")
	desk.begins(t, "换短信服务商")
	if got := desk.at(t, id); !strings.Contains(got.Queue.Stuck, "离线") {
		t.Errorf("%+v", got.Queue)
	}
	desk.stop(t, "换短信服务商")
	l.set(l.off, "box", false)
	desk.m.Seen(context.Background())
	eventuallyTrue(t, "box has it", func() bool { return len(l.children("box", "desk")) == 1 })
}

// The boss moves: what waited where it was does not begin there, and it is told.
func TestTheLineDoesNotGoOnWithoutItsBoss(t *testing.T) {
	l := one(t, "desk", "box")
	desk, box := l.devs["desk"], l.devs["box"]
	desk.hands(t, 1)
	desk.give(t, "首页加速", goesOn)
	id := desk.give(t, "会员年付", goesOn)
	desk.wait(t, desk.boss.ID, protocol.TaskIdle)
	next, err := box.m.StartBoss(context.Background(), "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	box.boss = next
	l.agree("box", "desk")
	t.Setenv("HOME", box.opt.DataDir)
	box.send(t, next.ID, "你好")
	eventuallyTrue(t, "it is out of the line", func() bool {
		q := desk.at(t, id).Queue
		return q != nil && q.Off && strings.Contains(q.Stuck, "重新派")
	})
	eventuallyTrue(t, "the new one hears of it", func() bool { return strings.Contains(l.told("box"), id) })
	if x := desk.at(t, id); x.TaskID != "" {
		t.Errorf("%+v", x)
	}
	// The user has it begin all the same: it is this very thing that begins.
	got, err := desk.m.StartTodo(context.Background(), id, 0)
	if err != nil || got.State != protocol.TodoDoing || got.TaskID == "" {
		t.Errorf("%+v %v", got, err)
	}
}

// What turns out to be major while it waits begins once the user agrees, for the same thing on the board.
func TestTurnedMajorBeginsOnceAgreed(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id := b.give(t, "会员年付", goesOn)
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{Major: ptr("要花钱")}})
	b.say(t, b.at(t, id), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "it begins", func() bool { return b.at(t, id).TaskID != "" })
	if x := b.at(t, id); x.State != protocol.TodoDoing || x.Queue != nil {
		t.Errorf("%+v", x)
	}
	still(t, "it was begun beside what is on the board", func() bool { return len(b.workers(t)) == 2 && len(b.doneBy(t, "会员年付")) == 1 })
}

// What the user has on the board stays there, whatever the boss says of the work for it.
func TestWhatIsOnTheBoardStaysThere(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	mine := b.next(t, b.app, "会员年付", protocol.TodoChange{})
	if id := b.give(t, "", goesOn, func(r *protocol.AgentHubRequest) { r.TodoID, r.OffBoard = mine.ID, true }); id != mine.ID {
		t.Fatalf("in line as %q", id)
	}
	b.stop(t, "首页加速")
	b.begins(t, "会员年付")
	if x := b.at(t, mine.ID); x.State != protocol.TodoDoing || x.TaskID == "" {
		t.Errorf("%+v", x)
	}
	// Work that is no thing of its own stays that when the boss changes what is to be done.
	merge := b.give(t, "合并这一批", goesOn, func(r *protocol.AgentHubRequest) { r.OffBoard = true })
	b.give(t, "", "先合前两个", func(r *protocol.AgentHubRequest) { r.TodoID = merge })
	if q := b.at(t, merge).Queue; !q.Start.Request.OffBoard || q.Start.Request.Text != "先合前两个" {
		t.Errorf("%+v", q.Start.Request)
	}
}

// The task that did it before is at it again when its turn comes.
func TestItsTurnComesWhileAnotherIsAtItAgain(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "会员年付", "写会员页")
	was := b.begins(t, "会员年付")
	b.wait(t, was.ID, protocol.TaskIdle)
	var id string
	eventuallyTrue(t, "it is on the board", func() bool { id = b.m.doingTodo(was.ID); return id != "" })
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{State: ptr(protocol.TodoNext)}})
	b.give(t, "首页加速", goesOn)
	if got := b.give(t, "", "再做一遍", func(r *protocol.AgentHubRequest) { r.TodoID = id }); got != id {
		t.Fatalf("in line as %q", got)
	}
	b.send(t, was.ID, goesOn)
	b.wait(t, was.ID, protocol.TaskRunning)
	b.hands(t, 3)
	eventuallyTrue(t, "it says why not", func() bool { return strings.Contains(b.stuck(t, id), "又在做了") })
	if n := len(b.workers(t)); n != 2 {
		t.Errorf("%d tasks", n)
	}
}

// What could not begin is left for a while even when that could not be noted: riftd must not try it over and over.
func TestTriedAgainOnlyAfterAWhile(t *testing.T) {
	b := newLine(t, 1)
	b.m.Close()
	x := protocol.Todo{ID: "todo_00000003", Queue: &protocol.TodoQueue{}}
	if !b.m.dueNow(x) {
		t.Fatal("never tried, and not now")
	}
	now := time.Now()
	b.m.tried[x.ID] = now
	b.setNow(func() time.Time { return now.Add(lineRetry - time.Second) })
	if b.m.dueNow(x) {
		t.Error("again at once")
	}
	b.setNow(func() time.Time { return now.Add(lineRetry) })
	if !b.m.dueNow(x) {
		t.Error("never again")
	}
}

// askedAndStopped has box asked for the task of something in desk's line, and desk stop before it heard an answer.
func askedAndStopped(t *testing.T, l *lan, what string) (id, task string) {
	t.Helper()
	desk := l.devs["desk"]
	desk.hands(t, 1)
	desk.give(t, "首页加速", goesOn)
	id, task = desk.give(t, what, goesOn), "t_0123456789abcdef01234567"
	desk.waitStreaming(t, desk.worker(t, "首页加速").ID)
	desk.m.Close()
	if _, err := desk.opt.Store.ChangeTodo(context.Background(), id, 0, func(x *protocol.Todo) error {
		q := *x.Queue
		q.TaskID, q.DeviceID, q.AskedAt = task, "d_box", time.Now().UTC().Format(time.RFC3339Nano)
		x.State, x.Queue = protocol.TodoDoing, &q
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return id, task
}

// While nobody knows whether another device has begun it, nobody else begins it.
func TestNobodyElseTakesWhatMayHaveBegun(t *testing.T) {
	ctx := context.Background()
	l := one(t, "desk", "box")
	desk := l.devs["desk"]
	id, _ := askedAndStopped(t, l, "会员年付")
	l.set(l.mute, "box", true)
	l.restart("desk")
	desk.workdir = desk.app
	other := desk.create(t, protocol.PermissionAuto, "看看还有什么要做")
	desk.wait(t, other.ID, protocol.TaskIdle)
	_, err := desk.call(other.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: id})
	refused(t, "taken by a task", err, "正在核对")
	_, err = desk.call(desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: id, Text: "再派一次"})
	refused(t, "given away again", err, "正在核对")
	_, err = desk.m.CreateAs(ctx, Creator{}, protocol.CreateTaskRequest{Workdir: desk.app, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: "做会员年付", ClientMsgID: "own", TodoID: id})
	refused(t, "a task of the user for it", err, "正在核对")
	_, err = desk.m.StartTodo(ctx, id, 0)
	refused(t, "begun by the user", err, "没有回应")
	// It turns out to be major, and the user agrees: that changes nothing about it.
	desk.must(t, desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{Major: ptr("要花钱")}})
	desk.say(t, desk.at(t, id), protocol.TodoChange{Approved: ptr(true)})
	if x := desk.at(t, id); !pending(x) || !lined(x) {
		t.Errorf("%+v", x.Queue)
	}
	if n := len(desk.workers(t)); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

// Its result comes before desk hears that it began, and box has cleaned the task up since.
func TestWhatIsKnownToHaveBegunIsNotMadeAgain(t *testing.T) {
	ctx := context.Background()
	l := one(t, "desk", "box")
	desk := l.devs["desk"]
	id, task := askedAndStopped(t, l, "会员年付")
	desk.opt.LineEvery, desk.opt.LineRetry = 50*time.Millisecond, 50*time.Millisecond
	l.restart("desk")
	x := desk.worker(t, "首页加速")
	if _, err := desk.m.ContinueLater(ctx, x.ID, x.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "box is asked, and has no such task", func() bool { return strings.Contains(desk.stuck(t, id), "还没说开始了没有") })
	if err := desk.m.TakeReport(ctx, "d_box", protocol.HubReport{ID: "r_1", ParentTaskID: desk.boss.ID, Text: "写好了",
		From: protocol.MessageFrom{TaskID: task, Title: "会员年付", Kind: protocol.MessageDone}}); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "it is no longer in line", func() bool {
		_, err := desk.opt.Store.Todo(ctx, id)
		return err == store.ErrNoTodo
	})
	if n := len(l.children("box", "desk")); n != 0 {
		t.Errorf("%d tasks on box", n)
	}
}

// A device from before chose an id of its own: nobody can tell whether it began, so the boss is to look.
func TestAnOlderDeviceCannotBeAsked(t *testing.T) {
	l := one(t, "desk", "box")
	desk := l.devs["desk"]
	id, _ := askedAndStopped(t, l, "会员年付")
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	l.restart("desk")
	x := desk.worker(t, "首页加速")
	if _, err := desk.m.ContinueLater(context.Background(), x.ID, x.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "it is not known", func() bool { q := desk.at(t, id).Queue; return q != nil && q.Unsure && q.Stuck != "" })
	eventuallyTrue(t, "the boss is to look", func() bool { return strings.Contains(l.told("desk"), "先用 list_tasks 看看") })
	still(t, "it was made again", func() bool { return len(l.children("box", "desk")) == 0 && len(desk.workers(t)) == 1 })
}

// What the user took out of the line stays out for a boss that lives on another device as well.
func TestTakenOutForABossElsewhere(t *testing.T) {
	ctx := context.Background()
	l := one(t, "desk", "box")
	desk := l.devs["desk"]
	desk.hands(t, 1)
	desk.give(t, "首页加速", goesOn)
	id := desk.give(t, "会员年付", goesOn)
	if _, err := desk.m.MoveTodo(ctx, id, protocol.MoveTodoRequest{Move: protocol.QueueOff}); err != nil {
		t.Fatal(err)
	}
	c := protocol.HubCall{ID: "call_1", Caller: protocol.HubCaller{TaskID: "t_far", Title: "总管", Role: protocol.RoleBoss, CategoryID: "work", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAuto},
		Request: protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: id, Text: "做会员年付"}}
	_, err := desk.m.HubCall(ctx, "d_box", c)
	refused(t, "on its own", err, "用户取消了")
	c.ID, c.Caller.Said = "call_2", "会员年付还是做吧"
	if _, err := desk.m.HubCall(ctx, "d_box", c); err != nil {
		t.Errorf("in the user's words: %v", err)
	}
}

// Whatever happens, once things have settled: with room and something that could begin, it has; nothing was begun twice,
// and nothing got lost.
func TestNoPlaceStaysEmpty(t *testing.T) {
	for seed := range uint64(3) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 7))
			b := newLine(t, 2)
			ctx := context.Background()
			given := map[string]string{} // title -> id while it waited
			settled := func() string {
				todos, err := b.opt.Store.OpenTodos(ctx)
				if err != nil {
					return err.Error()
				}
				id, me, ok := b.m.bossHere(mustCategory(t, b, "work"))
				if !ok {
					return "no boss"
				}
				h, err := b.m.handsOf(ctx, id, me)
				if err != nil {
					return err.Error()
				}
				room := h.room(mustCategory(t, b, "work").Ways.Hands) == ""
				for _, x := range inLineFor(todos, "work") {
					if room && x.Queue.Stuck == "" {
						return "there is room, and " + x.Title + " waits"
					}
				}
				return ""
			}
			for i := range 30 {
				list, err := b.m.Board(ctx, "", 0, true)
				if err != nil {
					t.Fatal(err)
				}
				var waits, runs []protocol.Todo
				for _, x := range list.Todos {
					switch {
					case x.Queue != nil && x.State == protocol.TodoNext:
						waits = append(waits, x)
					case x.State == protocol.TodoDoing && b.running(t, x.TaskID):
						runs = append(runs, x)
					}
				}
				switch n := r.IntN(10); {
				case n < 4:
					title := fmt.Sprintf("第%c件%d", 'A'+rune(i%26), r.IntN(1e6))
					given[title] = b.give(t, title, goesOn)
				case n < 7 && len(runs) > 0:
					x := runs[r.IntN(len(runs))]
					if err := b.m.Interrupt(ctx, x.TaskID); err != nil {
						t.Logf("stop %s: %v", x.Title, err)
					}
				case n == 7 && len(waits) > 0:
					moves := []protocol.QueueMove{protocol.QueueFirst, protocol.QueueUp, protocol.QueueDown, protocol.QueueOff, protocol.QueueOn}
					if _, err := b.m.MoveTodo(ctx, waits[r.IntN(len(waits))].ID, protocol.MoveTodoRequest{Move: moves[r.IntN(len(moves))]}); err != nil && !isUserError(err) {
						t.Fatal(err)
					}
				case n == 8:
					b.hands(t, 1+r.IntN(3))
				case n == 9:
					b.again(t)
					b.send(t, b.boss.ID, "继续")
					b.wait(t, b.boss.ID, protocol.TaskIdle)
					for _, x := range b.workers(t) {
						if x.CutOff != nil && r.IntN(2) == 0 {
							if _, err := b.m.ContinueLater(ctx, x.ID, x.CutOff.ID); err != nil {
								t.Fatal(err)
							}
						}
					}
				}
				why := ""
				eventuallyTrue(t, fmt.Sprintf("step %d settles", i), func() bool { why = settled(); return why == "" })
				if n := len(b.atHand(t).Busy); n > 3 {
					t.Fatalf("step %d: %d at work", i, n)
				}
			}
			for title, id := range given {
				n, waits := len(b.doneBy(t, title)), false
				if id != "" {
					x, err := b.opt.Store.Todo(ctx, id)
					waits = err == nil && x.Queue != nil
				}
				if n > 1 || n == 0 && !waits || n == 1 && waits {
					t.Errorf("%s: %d tasks, waits %v", title, n, waits)
				}
			}
		})
	}
}

func (b *bossed) running(t *testing.T, id string) bool {
	x, err := b.m.Task(context.Background(), id)
	return err == nil && x.Status == protocol.TaskRunning
}

func mustCategory(t *testing.T, b *bossed, id string) protocol.Category {
	t.Helper()
	c, ok := b.cats.Get(id)
	if !ok {
		t.Fatal("no such category")
	}
	return c
}

// A place in what Rift says is part of the reason, not what a program printed.
func TestWhyItCouldNotBeginIsSaidInFull(t *testing.T) {
	b := newLine(t, 1)
	b.give(t, "首页加速", goesOn)
	id := b.give(t, "会员年付", goesOn)
	const why = "这个目录不在允许的工作目录里：/Users/me/项目/app"
	if err := b.m.notBegun(context.Background(), b.at(t, id), b.boss, &UserError{why}, false); !isUserError(err) {
		t.Fatal(err)
	}
	if got := b.stuck(t, id); got != why {
		t.Errorf("the board says %q", got)
	}
}
