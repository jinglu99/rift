package tasks

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

const fullWords = "把旧登录整个删掉，先备份 users 表，只动 internal/login，做完写明怎么恢复"

// brings has the boss put something major on the board.
func (b *bossed) brings(t *testing.T, title string) protocol.Todo {
	t.Helper()
	ch := protocol.TodoChange{Title: &title, Text: ptr("老用户要重新登录一次"), Major: ptr("删掉的收不回来"), Project: ptr("app")}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &ch})
	list, err := b.m.Todos(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list.Todos {
		if x.Title == title {
			return x
		}
	}
	t.Fatal("it is not on the board")
	return protocol.Todo{}
}

func (b *bossed) giveOut(id, text string) error {
	said, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: text, TodoID: id})
	if err == nil && strings.HasPrefix(said, "还没有派出") {
		return &UserError{said}
	}
	return err
}

func (b *bossed) say(t *testing.T, x protocol.Todo, ch protocol.TodoChange) {
	t.Helper()
	ch.Version = x.Version
	if _, err := b.m.ChangeTodo(context.Background(), x.ID, ch); err != nil {
		t.Fatal(err)
	}
}

// answers are the lines the conversation of the boss shows of what the user said.
func (b *bossed) answers(t *testing.T) []protocol.TodoAnswer {
	t.Helper()
	var out []protocol.TodoAnswer
	for _, ev := range find(b.events(t, b.boss.ID), protocol.EventNotice) {
		if len(ev.From) > 0 && ev.From[0].Answer != nil {
			out = append(out, *ev.From[0].Answer)
		}
	}
	return out
}

func (b *bossed) heard(t *testing.T, words string) bool {
	t.Helper()
	for _, ev := range b.told(t, b.boss.ID) {
		if ev.From[0].Answer != nil && strings.Contains(ev.Text, words) {
			return true
		}
	}
	return false
}

func (b *bossed) workers(t *testing.T) []protocol.Task {
	t.Helper()
	all, err := b.m.Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []protocol.Task
	for _, x := range all {
		if x.ParentTaskID == b.boss.ID {
			out = append(out, x)
		}
	}
	return out
}

func TestWhatIsMajorIsAskedInTheBossesConversation(t *testing.T) {
	b := newBossed(t)
	x := b.brings(t, "删掉旧的登录方式")
	if x.Wait != protocol.WaitMajor || x.Ask == nil || x.Ask.TaskID != b.boss.ID || x.Ask.DeviceID != "" || x.Ask.Start != nil {
		t.Fatalf("%+v", x.Ask)
	}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("首页换张图"), Project: ptr("app")}})
	list, _ := b.m.Todos(context.Background(), "", 0)
	for _, o := range list.Todos {
		if o.ID != x.ID && o.Ask != nil {
			t.Errorf("what is ordinary is asked about: %+v", o)
		}
	}
	// What the user or an ordinary task marks is for the board alone, until a boss wants to begin it.
	mine := b.next(t, b.app, "换一家短信服务", protocol.TodoChange{Major: ptr("要花钱")})
	if mine.Ask != nil {
		t.Errorf("%+v", mine.Ask)
	}
	if err := b.giveOut(mine.ID, fullWords); !isUserError(err) {
		t.Fatal(err)
	}
	if got := b.at(t, mine.ID); got.Ask == nil || got.Ask.TaskID != b.boss.ID || got.Ask.Start.Request.Text != fullWords {
		t.Errorf("%+v", got.Ask)
	}
}

// What the boss had written is what the task is told, once, however often and wherever the user says yes.
func TestApprovedBeginsOnceInTheBossesWords(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	x := b.brings(t, "删掉旧的登录方式")
	if err := b.giveOut(x.ID, fullWords); !isUserError(err) || !strings.Contains(err.Error(), "要等用户批准") {
		t.Fatalf("given away without the user: %v", err)
	}
	if n := len(b.workers(t)); n != 0 {
		t.Fatalf("%d tasks before the user agreed", n)
	}
	x = b.at(t, x.ID)
	var wg sync.WaitGroup
	var mu sync.Mutex
	took := 0
	for range 4 {
		wg.Go(func() {
			if _, err := b.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: x.Version, Approved: ptr(true)}); err == nil {
				mu.Lock()
				took++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if took != 1 {
		t.Errorf("approved %d times", took)
	}
	eventuallyTrue(t, "the boss knows who does it", func() bool { return b.heard(t, "不要再派") })
	all := b.workers(t)
	if len(all) != 1 {
		t.Fatalf("%d tasks do it", len(all))
	}
	first := find(b.events(t, all[0].ID), protocol.EventUserMessage)[0]
	if !strings.Contains(first.Text, fullWords) || !strings.Contains(first.Text, "删掉旧的登录方式") {
		t.Errorf("told %q", first.Text)
	}
	if got := b.at(t, x.ID); got.TaskID != all[0].ID || got.Ask != nil {
		t.Errorf("%+v", got)
	}
	if a := b.answers(t); len(a) != 1 || a[0].Said != protocol.SaidYes || a[0].TaskID != all[0].ID || a[0].ID != x.ID {
		t.Errorf("shown %+v", a)
	}
	if err := b.giveOut(x.ID, "再来一次"); !isUserError(err) {
		t.Errorf("given away again: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(b.workers(t)); n != 1 {
		t.Errorf("%d tasks do it", n)
	}
}

// "Do it now" on the board, beside a yes in the conversation.
func TestStartAndApproveAtOnceBeginOnce(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	x := b.brings(t, "删掉旧的登录方式")
	_ = b.giveOut(x.ID, fullWords)
	x = b.at(t, x.ID)
	var wg sync.WaitGroup
	wg.Go(func() { _, _ = b.m.StartTodo(ctx, x.ID, x.Version) })
	wg.Go(func() { _, _ = b.m.StartTodo(ctx, x.ID, 0) })
	wg.Go(func() {
		_, _ = b.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: x.Version, Approved: ptr(true)})
	})
	wg.Wait()
	eventuallyTrue(t, "it is being done", func() bool { return b.at(t, x.ID).TaskID != "" && len(b.answers(t)) > 0 })
	time.Sleep(100 * time.Millisecond)
	all := b.workers(t)
	if len(all) != 1 {
		t.Fatalf("%d tasks do it", len(all))
	}
	if first := find(b.events(t, all[0].ID), protocol.EventUserMessage)[0]; !strings.Contains(first.Text, fullWords) {
		t.Errorf("told %q", first.Text)
	}
}

func TestApprovedWithNothingWrittenIsLeftToTheBoss(t *testing.T) {
	b := newBossed(t)
	x := b.brings(t, "删掉旧的登录方式")
	b.say(t, x, protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "the boss knows that it may", func() bool { return b.heard(t, "还没有任务在做") })
	if n := len(b.workers(t)); n != 0 {
		t.Fatalf("%d tasks", n)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if err := b.giveOut(x.ID, fullWords); err != nil {
		t.Errorf("give it away now: %v", err)
	}
}

func TestDeclinedStaysDeclined(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	x := b.brings(t, "删掉旧的登录方式")
	_ = b.giveOut(x.ID, fullWords)
	b.say(t, b.at(t, x.ID), protocol.TodoChange{State: ptr(protocol.TodoLater), Note: ptr("等老用户都搬完")})
	eventuallyTrue(t, "the boss knows", func() bool { return b.heard(t, "等老用户都搬完") })
	if a := b.answers(t); len(a) != 1 || a[0].Said != protocol.SaidLater || a[0].Note != "等老用户都搬完" {
		t.Errorf("shown %+v", a)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	for name, req := range map[string]protocol.AgentHubRequest{
		"give it away":              {Action: protocol.HubStart, Text: fullWords, TodoID: x.ID},
		"leave out that it is this": {Action: protocol.HubStart, Text: fullWords, Project: "app", Title: "删掉旧的登录方式吧"},
		"take it up":                {Action: protocol.HubTodoChange, TodoID: x.ID, Todo: ptr(turned(protocol.TodoNext))},
		"bring it up again":         {Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("删掉旧的登录方式"), Project: ptr("app")}},
		"approve it":                {Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &protocol.TodoChange{Approved: ptr(true)}},
	} {
		if _, err := b.call(b.boss.ID, req); !isUserError(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := len(b.workers(t)); n != 0 {
		t.Fatalf("%d tasks", n)
	}
	// The user takes it out again: it is asked again, with what was written then.
	b.say(t, b.at(t, x.ID), turned(protocol.TodoNext))
	if got := b.at(t, x.ID); got.Wait != protocol.WaitMajor || got.Ask == nil || got.Ask.Start == nil {
		t.Fatalf("%+v", got)
	}
	b.say(t, b.at(t, x.ID), protocol.TodoChange{State: ptr(protocol.TodoDropped), Note: ptr("不需要了")})
	eventuallyTrue(t, "the boss knows that it is not to be", func() bool { return b.heard(t, "不需要了") })
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: fullWords, Project: "app", Title: "删掉旧的登录方式"}); !isUserError(err) {
		t.Errorf("around what was dropped: %v", err)
	}
	// One that is deleted while it waits is an answer too.
	y := b.brings(t, "把数据库搬到新机器")
	if err := b.m.DeleteTodo(ctx, y.ID); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "the boss knows that it is gone", func() bool { return b.heard(t, "把它删掉了") })
}

// A yes is to what the user saw.
func TestAYesIsToWhatTheUserSaw(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	x := b.brings(t, "删掉旧的登录方式")
	change := func(ch protocol.TodoChange) string {
		return b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &ch})
	}
	change(protocol.TodoChange{Major: ptr("连备份也一起删")})
	if _, err := b.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: x.Version, Approved: ptr(true)}); !isUserError(err) {
		t.Fatalf("approved what it said before: %v", err)
	}
	if _, err := b.m.StartTodo(ctx, x.ID, x.Version); !isUserError(err) {
		t.Fatalf("begun as it was before: %v", err)
	}
	now := b.at(t, x.ID)
	if now.Major != "连备份也一起删" || now.Wait != protocol.WaitMajor {
		t.Fatalf("%+v", now)
	}
	// So is what the boss wants the task to be told.
	_ = b.giveOut(x.ID, fullWords)
	if _, err := b.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Version: now.Version, Approved: ptr(true)}); !isUserError(err) {
		t.Fatalf("approved other work than was shown: %v", err)
	}
	if _, err := b.m.StartTodo(ctx, x.ID, now.Version); !isUserError(err) || len(b.workers(t)) != 0 {
		t.Fatalf("begun with other work than was shown: %v", err)
	}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("首页换张图"), Project: ptr("app"), Major: ptr("用户都会看到")}})
	// Nor does a yes cover what is written afterwards.
	y := b.brings(t, "把数据库搬到新机器")
	b.say(t, y, protocol.TodoChange{Approved: ptr(true)})
	x = y
	if said := change(protocol.TodoChange{Text: ptr("顺便把旧机器也清空")}); !strings.Contains(said, "再批准一次") {
		t.Errorf("said %q", said)
	}
	if got := b.at(t, y.ID); got.Approved || got.Wait != protocol.WaitMajor {
		t.Errorf("%+v", got)
	}
}

func TestWhatWaitsForAYesSurvivesARestart(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	x := b.brings(t, "删掉旧的登录方式")
	_ = b.giveOut(x.ID, fullWords)
	again := func() {
		b.m.Close()
		b.m = b.newManager(t)
	}
	again()
	x = b.at(t, x.ID)
	if x.Ask == nil || x.Ask.TaskID != b.boss.ID || x.Ask.Start == nil || x.Ask.Start.Request.Text != fullWords {
		t.Fatalf("%+v", x.Ask)
	}
	// The user agreed just as riftd stopped.
	b.m.Close()
	if _, err := b.opt.Store.ChangeTodo(ctx, x.ID, 0, func(t *protocol.Todo) error {
		t.Approved, t.Ask.Answered = true, true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	b.m = b.newManager(t)
	eventuallyTrue(t, "it begins after all", func() bool { return len(b.workers(t)) == 1 && len(b.answers(t)) == 1 })
	again()
	time.Sleep(100 * time.Millisecond)
	if n := len(b.workers(t)); n != 1 {
		t.Errorf("%d tasks do it", n)
	}
	if n := len(b.answers(t)); n != 1 {
		t.Errorf("told %d times", n)
	}
	// Whether it began just before is not known: not twice.
	b.send(t, b.boss.ID, "你好")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	y := b.brings(t, "把数据库搬到新机器")
	_ = b.giveOut(y.ID, fullWords)
	b.m.Close()
	if _, err := b.opt.Store.ChangeTodo(ctx, y.ID, 0, func(t *protocol.Todo) error {
		t.Approved, t.Ask.Answered, t.Ask.Start.Tried = true, true, true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	b.m = b.newManager(t)
	eventuallyTrue(t, "the boss is to look", func() bool { return b.heard(t, "不确定派成了没有") })
	if n := len(b.workers(t)); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

// Everything the user lets tools do is not a yes to what is major, and a full house does not keep it waiting.
func TestToolsAllowedIsNoYes(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	if _, err := b.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: ptr(protocol.PermissionAll), Hands: ptr(1)}}); err != nil {
		t.Fatal(err)
	}
	b.lockBoss(t, func(x *task) { x.t.PermissionMode = protocol.PermissionAll })
	x := b.brings(t, "删掉旧的登录方式")
	if err := b.giveOut(x.ID, fullWords); !isUserError(err) {
		t.Fatalf("given away: %v", err)
	}
	// Nor is what the user writes.
	b.send(t, b.boss.ID, "可以，批准，做吧")
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if err := b.giveOut(x.ID, fullWords); !isUserError(err) {
		t.Fatalf("given away: %v", err)
	}
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 1500]]", Project: "app", Title: "别的事情"})
	b.say(t, b.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "it began", func() bool { return b.at(t, x.ID).TaskID != "" })
	if task, err := b.m.Task(ctx, b.at(t, x.ID).TaskID); err != nil || task.PermissionMode != protocol.PermissionAll {
		t.Errorf("%+v %v", task, err)
	}
}

func TestWhatCannotBeginIsSaid(t *testing.T) {
	b := newBossed(t)
	x := b.brings(t, "删掉旧的登录方式")
	if _, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: fullWords, TodoID: x.ID, Branch: "bad..name"}); err != nil {
		t.Fatal(err)
	}
	b.say(t, b.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "the boss knows", func() bool { return b.heard(t, "没能开工") })
	if a := b.answers(t); len(a) != 1 || !a[0].Failed || a[0].Note == "" || raw.MatchString(a[0].Note) {
		t.Errorf("shown %+v", a)
	}
	if got := b.at(t, x.ID); got.State != protocol.TodoNext || !got.Approved || !strings.HasPrefix(got.Note, "没能开始") {
		t.Errorf("%+v", got)
	}
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if err := b.giveOut(x.ID, fullWords); err != nil {
		t.Errorf("the boss puts it right: %v", err)
	}
	if err := b.giveOut(b.brings(t, "把数据库搬到新机器").ID, "用 ghp_abcdefghijklmnopqrstuvwxyz0123456789 登录"); !isUserError(err) || !strings.Contains(err.Error(), "密码") {
		t.Errorf("a secret is kept: %v", err)
	}
}

// The thing is kept on one device and the boss lives on another.
func TestAskedAcrossDevices(t *testing.T) {
	l := newLan(t, "desk", "box")
	box, desk := l.devs["box"], l.devs["desk"]
	x := box.next(t, box.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	if err := desk.giveOut(x.ID, fullWords); !isUserError(err) {
		t.Fatalf("given away: %v", err)
	}
	got := box.at(t, x.ID)
	if got.Ask == nil || got.Ask.DeviceID != "d_desk" || got.Ask.TaskID != desk.boss.ID || got.Ask.Start == nil {
		t.Fatalf("%+v", got.Ask)
	}
	box.say(t, got, protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "the boss on the other device knows", func() bool { return desk.heard(t, "不要再派") })
	doer := box.at(t, x.ID).TaskID
	first := find(box.events(t, doer), protocol.EventUserMessage)[0]
	if !strings.Contains(first.Text, fullWords) {
		t.Errorf("told %q", first.Text)
	}
	if a := desk.answers(t); len(a) != 1 || a[0].TaskID != doer || a[0].DeviceID != "d_box" {
		t.Errorf("shown %+v", a)
	}
	eventuallyTrue(t, "the result comes back", func() bool { return strings.Contains(l.told("desk"), "做完了") })
}

// A Rift from before would turn the word down for ever, and with it what comes after.
func TestOldDevicesAreNotToldWhatTheyCannotTake(t *testing.T) {
	l := newLan(t, "desk", "box")
	box, desk := l.devs["box"], l.devs["desk"]
	x := box.next(t, box.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	_ = desk.giveOut(x.ID, fullWords)
	l.set(l.old, "desk", true)
	box.say(t, box.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "the result comes back all the same", func() bool { return strings.Contains(l.told("desk"), "做完了") })
	if len(desk.answers(t)) != 0 {
		t.Error("told all the same")
	}
}

// Between what was written and the yes the user may have tightened the setting: work kept for a boss on another device
// begins by what both devices say by then, never by more than was said as it was kept (decisions 0219, 0221).
func TestApprovedElsewhereGoesByTheSettingOfNow(t *testing.T) {
	const all, auto, ask = protocol.PermissionAll, protocol.PermissionAuto, protocol.PermissionAsk
	for _, c := range []struct{ before, desk, box, want protocol.PermissionMode }{
		{all, all, all, all},
		{all, auto, auto, auto},
		{all, all, ask, ask},
		{auto, all, all, auto},
	} {
		l := one(t, "desk", "box")
		box, desk := l.devs["box"], l.devs["desk"]
		l.workerMode("desk", c.before)
		l.agree("desk", "box")
		x := box.next(t, box.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
		if err := desk.giveOut(x.ID, fullWords); !isUserError(err) {
			t.Fatalf("given away: %v", err)
		}
		l.workerMode("desk", c.desk)
		l.workerMode("box", c.box)
		box.say(t, box.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
		eventuallyTrue(t, "it began", func() bool { return box.at(t, x.ID).TaskID != "" })
		if got, err := box.m.Task(context.Background(), box.at(t, x.ID).TaskID); err != nil || got.PermissionMode != c.want {
			t.Errorf("%+v: it got %s %v", c, got.PermissionMode, err)
		}
	}
}

// Agreeing that something major be done is not saying that it was done right, and neither a boss that cleans up nor
// automatic cleaning touches what still waits for the user (decisions 0221, 0222).
func TestCleaningLeavesWhatWaitsForTheUser(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	ctx := context.Background()
	x := d.brings(t, "删掉旧的登录方式")
	before, _ := d.m.Tasks(ctx)
	if _, err := d.call(d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: fullWords, TodoID: x.ID, Branch: "drop-login"}); err != nil {
		t.Fatal(err)
	}
	open := d.brings(t, "把数据库搬到新机器")
	clean := func() {
		t.Helper()
		d.lockBoss(t, func(x *task) { x.byOthers = false })
		d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true})
		d.later(300 * 24 * time.Hour)
	}
	clean()
	if d.gone(t, d.boss) || len(d.workers(t)) != 0 {
		t.Fatal("cleaning put the boss away or began what waits")
	}
	for _, id := range []string{x.ID, open.ID} {
		if got := d.at(t, id); !waitsForYes(got) || got.Ask == nil {
			t.Fatalf("cleaning answered for the user: %+v", got)
		}
	}

	d.say(t, d.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "it began", func() bool { return d.at(t, x.ID).TaskID != "" })
	did := d.newest(t, before)
	d.commit(t, did, "dropped.txt")
	d.merge(t, did)
	clean()
	d.intact(t, "approved, but not yet called right", did)
	d.right(t, did)
	clean()
	if !d.gone(t, did) {
		t.Error("called right, and still there")
	}
	if got := d.at(t, open.ID); !waitsForYes(got) {
		t.Errorf("%+v", got)
	}
}
