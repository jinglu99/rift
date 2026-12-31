package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// auto is a bossed whose device begins what is next by itself once told to, as soon as nothing goes on.
func newAuto(t *testing.T, on bool, perDay int) *bossed {
	t.Helper()
	b := newBossed(t)
	b.opt.AutoEvery, b.opt.AutoIdle = 20*time.Millisecond, time.Millisecond
	b.m.Close()
	b.m = b.newManager(t)
	b.auto(t, "personal", on, perDay)
	return b
}

func (b *bossed) auto(t *testing.T, category string, on bool, perDay int) {
	t.Helper()
	if _, err := b.m.UpdateCategory(context.Background(), category, protocol.CategoryChange{Auto: &protocol.AutoStart{On: on, PerDay: perDay}}); err != nil {
		t.Fatal(err)
	}
}

func (b *bossed) next(t *testing.T, project, title string, ch protocol.TodoChange) protocol.Todo {
	t.Helper()
	ch.Title, ch.Project = &title, &project
	x, err := b.m.AddTodo(context.Background(), ch)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func (b *bossed) at(t *testing.T, id string) protocol.Todo {
	t.Helper()
	list, err := b.m.Todos(context.Background(), "", 50)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Todos, func(x protocol.Todo) bool { return x.ID == id })
	if i < 0 {
		t.Fatalf("%s is not on the board", id)
	}
	return list.Todos[i]
}

func still(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 10 {
		time.Sleep(30 * time.Millisecond)
		if !ok() {
			t.Fatal(what)
		}
	}
}

func TestBeginsWhatIsNextByItself(t *testing.T) {
	b := newAuto(t, false, 5)
	x := b.next(t, b.blog, "写一篇介绍", protocol.TodoChange{})
	still(t, "it began though it was not told to", func() bool { return b.at(t, x.ID).State == protocol.TodoNext })
	// What the user lets the tasks of a boss do without asking is not for one nobody asked for.
	if _, err := b.m.UpdateCategory(context.Background(), "personal", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: ptr(protocol.PermissionAll)}}); err != nil {
		t.Fatal(err)
	}
	b.auto(t, "personal", true, 5)
	eventuallyTrue(t, "it is ready to be looked at", func() bool { return b.at(t, x.ID).Wait == protocol.WaitTest })
	got := b.at(t, x.ID)
	if !got.Auto {
		t.Errorf("%+v", got)
	}
	task, err := b.m.Task(context.Background(), got.TaskID)
	if err != nil || task.PermissionMode != protocol.PermissionAuto || task.ParentTaskID != "" {
		t.Errorf("%+v %v", task, err)
	}
	evs, _ := b.opt.Store.Events(context.Background(), task.ID, 0, 0)
	if evs[0].From == nil || !strings.Contains(evs[0].Text, "写一篇介绍") {
		t.Errorf("it looks as if the user had said it: %+v", evs[0])
	}
	if c := b.m.Categories()[1]; c.Auto.Today != 1 {
		t.Errorf("today %+v", c.Auto)
	}
}

func TestLeavesAloneWhatIsNotForIt(t *testing.T) {
	b := newAuto(t, true, 5)
	major := b.next(t, b.blog, "删掉旧文章", protocol.TodoChange{Major: ptr("删了就没了")})
	later := b.next(t, b.blog, "换个皮肤", protocol.TodoChange{State: ptr(protocol.TodoLater)})
	work := b.next(t, b.app, "工作上的事", protocol.TodoChange{})
	loose := b.next(t, "", "不知道是哪的事", protocol.TodoChange{})
	still(t, "one of them began", func() bool {
		for _, x := range []protocol.Todo{major, later, work, loose} {
			if b.at(t, x.ID).TaskID != "" {
				return false
			}
		}
		return true
	})
	if _, err := b.m.ChangeTodo(context.Background(), major.ID, protocol.TodoChange{Version: major.Version, Approved: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "what is major began once the user agreed", func() bool { return b.at(t, major.ID).TaskID != "" })
}

func TestOneAtATimeAndSoManyADay(t *testing.T) {
	b := newAuto(t, false, 5)
	b.in(t, b.app, "随便做点什么")
	busy := b.next(t, b.blog, "[[slow 1500]]", protocol.TodoChange{})
	_ = busy
	b.workdir = b.app
	mine := b.create(t, protocol.PermissionAuto, "[[slow 20000]]")
	b.auto(t, "personal", true, 2)
	still(t, "it began while the user's own task was at work", func() bool { return b.at(t, busy.ID).TaskID == "" })
	if err := b.m.Interrupt(context.Background(), mine.ID); err != nil {
		t.Logf("already over: %v", err)
	}
	two, three := b.next(t, b.blog, "第二件", protocol.TodoChange{}), b.next(t, b.blog, "第三件", protocol.TodoChange{})
	eventuallyTrue(t, "two of them are done", func() bool {
		return b.at(t, busy.ID).Wait == protocol.WaitTest && b.at(t, two.ID).Wait == protocol.WaitTest
	})
	still(t, "a third began on one day", func() bool { return b.at(t, three.ID).TaskID == "" })
	// The next day it goes on.
	b.m.Close()
	b.opt.AutoEvery = time.Hour
	b.m = b.newManager(t)
	day := time.Now()
	b.setNow(func() time.Time { return day })
	if err := b.m.autoNext(context.Background()); err != nil || b.at(t, three.ID).TaskID != "" {
		t.Fatalf("a third began: %v", err)
	}
	day = day.Add(24 * time.Hour)
	if err := b.m.autoNext(context.Background()); err != nil || b.at(t, three.ID).TaskID == "" {
		t.Errorf("it does not go on the next day: %v", err)
	}
	b.waitDone(t, b.at(t, three.ID).TaskID)
}

func TestDoesNotTryAgain(t *testing.T) {
	b := newAuto(t, true, 5)
	x := b.next(t, b.blog, "[[crash]]", protocol.TodoChange{})
	eventuallyTrue(t, "it was tried", func() bool { return b.at(t, x.ID).TaskID != "" })
	task := b.at(t, x.ID).TaskID
	b.waitDone(t, task)
	if _, err := b.m.Delete(context.Background(), task, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "it is next again", func() bool { return b.at(t, x.ID).State == protocol.TodoNext })
	still(t, "it was tried again", func() bool { return b.at(t, x.ID).TaskID == "" })
}

func (b *bossed) waitDone(t *testing.T, id string) {
	t.Helper()
	eventuallyTrue(t, "it is over", func() bool {
		x, err := b.m.Task(context.Background(), id)
		return err == nil && x.Status != protocol.TaskRunning
	})
}

func TestKeepsToTheDevices(t *testing.T) {
	b := newAuto(t, true, 5)
	b.opt.SelfDeviceID = func() string { return "d_1" }
	b.m.Close()
	b.m = b.newManager(t)
	if _, err := b.m.UpdateCategory(context.Background(), "personal", protocol.CategoryChange{Devices: &[]string{"d_2"}}); err != nil {
		t.Fatal(err)
	}
	x := b.next(t, b.blog, "写一篇介绍", protocol.TodoChange{})
	still(t, "it began where it may not be done", func() bool { return b.at(t, x.ID).TaskID == "" && b.m.Categories()[1].Auto.Today == 0 })
}

// What a task that began by itself adds goes on by itself twice, and then waits for the user.
func TestDoesNotGoOnForever(t *testing.T) {
	b := newAuto(t, true, 9)
	b.auto(t, "work", true, 9)
	ctx := context.Background()
	x := b.next(t, b.app, "第零轮的事情", protocol.TodoChange{})
	names := []string{"整理登录页的提示", "补上注册说明", "检查邮件模板"}
	for i, name := range names {
		eventuallyTrue(t, "it began", func() bool { return b.at(t, x.ID).Wait == protocol.WaitTest })
		doer := b.at(t, x.ID).TaskID
		if task, _ := b.m.Task(ctx, doer); task.ParentTaskID != b.boss.ID {
			t.Fatalf("the boss is not in charge of it: %+v", task)
		}
		b.auto(t, "work", i < 2, 9)
		out, err := b.call(doer, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr(name), Text: ptr("说明")}})
		if err != nil {
			t.Fatal(err)
		}
		list, _ := b.m.Todos(ctx, name, 5)
		x = list.Todos[0]
		if x.Gen != i+1 {
			t.Fatalf("round %d: %+v", i, x)
		}
		if i == 2 && (x.Wait != protocol.WaitMajor || x.Major != outOfHand || !strings.Contains(out, "等用户批准")) {
			t.Errorf("it goes on: %+v %s", x, out)
		}
	}
	// So does what the boss adds because of it, but not what the user has it add.
	add := func(byOthers bool) int {
		g, err := b.m.genOf(ctx, b.boss, kinOf(b.boss), byOthers)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	if g := add(true); g != 3 {
		t.Errorf("told by its tasks: %d", g)
	}
	if g := add(false); g != 0 {
		t.Errorf("told by the user: %d", g)
	}
}

func TestBeginsWhenTheUserSaysSo(t *testing.T) {
	ctx := context.Background()
	b := newAuto(t, false, 5)
	first := func(id string) (protocol.Task, string) {
		t.Helper()
		task, err := b.m.Task(ctx, b.at(t, id).TaskID)
		if err != nil {
			t.Fatal(err)
		}
		evs, _ := b.opt.Store.Events(ctx, task.ID, 0, 0)
		return task, evs[0].Text
	}
	// To say so is to agree, and it is the work of the boss that is there, in the way the user set for its tasks.
	if _, err := b.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: ptr(protocol.PermissionAsk)}}); err != nil {
		t.Fatal(err)
	}
	x := b.next(t, b.app, "[[slow 600]] 登录改成手机号", protocol.TodoChange{Major: ptr("动到登录")})
	got, err := b.m.StartTodo(ctx, x.ID, 0)
	if err != nil || got.Column != protocol.ColumnNow || got.TaskID == "" || got.Auto || !got.Approved {
		t.Fatalf("%+v %v", got, err)
	}
	task, said := first(x.ID)
	if task.ParentTaskID != b.boss.ID || task.Title != "[[slow 600]] 登录改成手机号" || task.PermissionMode != protocol.PermissionAsk || !strings.Contains(said, "登录改成手机号") {
		t.Errorf("%+v %q", task, said)
	}
	if _, err := b.m.StartTodo(ctx, x.ID, 0); !isUserError(err) {
		t.Errorf("begun twice: %v", err)
	}
	// Without a boss it goes on as the user last worked there.
	b.in(t, b.blog, "随便做点什么")
	y := b.next(t, b.blog, "写一篇介绍", protocol.TodoChange{State: ptr(protocol.TodoLater)})
	if _, err := b.m.StartTodo(ctx, y.ID, 0); err != nil {
		t.Fatal(err)
	}
	if task, _ := first(y.ID); task.ParentTaskID != "" || task.PermissionMode != protocol.PermissionAuto {
		t.Errorf("%+v", task)
	}
	b.waitDone(t, b.at(t, y.ID).TaskID)
	b.waitDone(t, b.at(t, x.ID).TaskID)
}

func TestSaysWhyItCannotBegin(t *testing.T) {
	ctx := context.Background()
	b := newAuto(t, false, 5)
	loose := b.next(t, "", "不知道是哪的事", protocol.TodoChange{})
	if _, err := b.m.StartTodo(ctx, loose.ID, 0); !isUserError(err) || !strings.Contains(err.Error(), "项目") {
		t.Errorf("without a project: %v", err)
	}
	if _, err := b.m.StartTodo(ctx, "todo_nope", 0); err == nil {
		t.Error("nothing was begun")
	}
	// What may not be done here is as it was, still to be agreed to.
	b.opt.SelfDeviceID = func() string { return "d_1" }
	b.m.Close()
	b.m = b.newManager(t)
	if _, err := b.m.UpdateCategory(ctx, "personal", protocol.CategoryChange{Devices: &[]string{"d_2"}}); err != nil {
		t.Fatal(err)
	}
	x := b.next(t, b.blog, "写一篇介绍", protocol.TodoChange{Major: ptr("发出去就收不回")})
	if _, err := b.m.StartTodo(ctx, x.ID, 0); err == nil {
		t.Fatal("it began where it may not be done")
	}
	if got := b.at(t, x.ID); got.State != protocol.TodoNext || got.TaskID != "" || got.Approved || got.Note != "" {
		t.Errorf("%+v", got)
	}
}

func TestATaskAboutToGoOnCounts(t *testing.T) {
	b := newBossed(t)
	at := func(c *protocol.CutOff) map[string]protocol.Task {
		return map[string]protocol.Task{"t_x": {ID: "t_x", Status: protocol.TaskInterrupted, CutOff: c}}
	}
	if b.m.idle(nil, at(&protocol.CutOff{Going: true})) {
		t.Error("nothing goes on, although a task only waits for the network")
	}
	if !b.m.idle(nil, at(&protocol.CutOff{})) {
		t.Error("one that waits for the user counts")
	}
}
