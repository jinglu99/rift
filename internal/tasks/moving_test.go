package tasks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

var needsDocs = []string{"mcp:docs"}

// movers are desk, whose boss gives work away, and box, the only one that can do what needs docs.
func movers(t *testing.T) *lan {
	t.Helper()
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	l.devs["desk"].opt.LineEvery = 50 * time.Millisecond
	l.restart("desk")
	return l
}

func (l *lan) moves(id string) (string, error) {
	return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: id, Text: "照任务板上写的做", Needs: needsDocs})
}

func (l *lan) stored(n, id string) (protocol.Todo, bool) {
	l.t.Helper()
	x, err := l.devs[n].opt.Store.Todo(context.Background(), id)
	if errors.Is(err, store.ErrNoTodo) {
		return x, false
	}
	if err != nil {
		l.t.Fatal(err)
	}
	return x, true
}

// weighty is something major the user added, wrote out, asked about and agreed to.
func (b *bossed) weighty(t *testing.T) protocol.Todo {
	t.Helper()
	ctx := context.Background()
	x := b.next(t, b.app, "删掉旧的登录方式", protocol.TodoChange{Text: ptr("先备份再删"), Why: ptr("没人用了"), Note: ptr("月底前"), Major: ptr("删了收不回来")})
	if _, err := b.opt.Store.AddTalk(ctx, x.ID, protocol.TodoTalk{Question: "会影响谁", Answer: "只影响旧版用户"}); err != nil {
		t.Fatal(err)
	}
	b.say(t, x, protocol.TodoChange{Approved: ptr(true)})
	return b.at(t, x.ID)
}

// Something that goes to another device is the same thing there: what it says, whose it is and what the user agreed to.
func TestAThingMovesAsItIs(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	x := desk.weighty(t)
	if out, err := l.moves(x.ID); err != nil {
		t.Fatalf("%q %v", out, err)
	}
	if _, there := l.stored("desk", x.ID); there {
		t.Error("desk has it still")
	}
	got, there := l.stored("box", x.ID)
	if !there {
		t.Fatal("box does not have it under its id")
	}
	if got.Title != x.Title || got.Text != x.Text || got.Why != x.Why || got.Note != x.Note || got.Major != x.Major || !got.Approved || got.AddedBy != nil || got.CreatedAt != x.CreatedAt {
		t.Errorf("box has %+v, it was %+v", got, x)
	}
	if got.Project != box.app || got.State != protocol.TodoDoing || got.TaskID != l.children("box", "desk")[0].ID || got.Version <= x.Version {
		t.Errorf("box has %+v", got)
	}
	talk, err := box.opt.Store.TodoTalks(context.Background(), x.ID)
	if err != nil || len(talk) != 1 || talk[0].Question != "会影响谁" || talk[0].Answer != "只影响旧版用户" {
		t.Errorf("%+v %v", talk, err)
	}
}

// What the user added is theirs to end wherever it is, and their yes is to what it said.
func TestAMovedThingIsStillTheUsers(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	x := desk.weighty(t)
	if _, err := l.moves(x.ID); err != nil {
		t.Fatal(err)
	}
	doer := l.children("box", "desk")[0].ID
	box.wait(t, doer, protocol.TaskIdle)
	list, err := box.m.Todos(context.Background(), "", 5)
	if err != nil || len(list.Todos) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	id := list.Todos[0].ID
	change := func(ch protocol.TodoChange) (string, error) {
		return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &ch})
	}
	other := box.next(t, box.app, "登录页重做", protocol.TodoChange{})
	if out, err := change(protocol.TodoChange{ReplacedBy: &other.ID}); err != nil {
		t.Fatalf("%q %v", out, err)
	}
	if got := box.at(t, id); got.State == protocol.TodoDropped || got.ReplaceAsk == nil {
		t.Errorf("the boss ended it: %+v", got)
	}
	next := protocol.TodoNext
	if _, err := change(protocol.TodoChange{State: &next}); err != nil {
		t.Fatal(err)
	}
	_, _ = change(protocol.TodoChange{Major: ptr("连备份一起删")})
	if got := box.at(t, id); got.Major == "" || got.Approved {
		t.Errorf("the yes was to something else: %+v", got)
	}
	_, _ = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: id, Text: "接着做"})
	if n := len(l.children("box", "desk")); n != 1 {
		t.Errorf("%d tasks: it began without a yes", n)
	}
}

// Nobody hears whether it arrived: until that is known nobody begins it again, and then it is in one place.
func TestAMoveCutOffIsLookedInto(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.next(t, desk.app, "查一遍文档", protocol.TodoChange{})
	l.mu.Lock()
	l.lose = 2
	l.mu.Unlock()
	if out, err := l.moves(x.ID); err == nil {
		t.Fatalf("%q", out)
	}
	if out, err := l.moves(x.ID); err == nil {
		t.Errorf("given away twice: %q", out)
	}
	eventuallyTrue(t, "it is on box alone", func() bool {
		_, here := l.stored("desk", x.ID)
		_, there := l.stored("box", x.ID)
		return !here && there
	})
	if n := len(l.children("box", "desk")) + len(l.children("desk", "desk")); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

// A Rift from before keeps only the title: what the user added, or what is major, does not go there.
func TestAnOlderDeviceGetsNothingItWouldLose(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	for what, x := range map[string]protocol.Todo{"major": desk.weighty(t), "the user's": desk.next(t, desk.app, "首页换个颜色", protocol.TodoChange{Text: ptr("深一点")})} {
		_, err := l.moves(x.ID)
		refused(t, what, err, "「box」上的 Rift 是旧版")
		got, there := l.stored("desk", x.ID)
		if !there || got.State != protocol.TodoNext || got.Text != x.Text || got.Approved != x.Approved || got.Major != x.Major {
			t.Errorf("%s: desk has %+v", what, got)
		}
	}
	if n := len(l.children("box", "desk")); n != 0 {
		t.Errorf("%d tasks", n)
	}
}

func (l *lan) cut(lose, miss int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lose, l.miss = lose, miss
}

// onItsWay has x be on its way from desk to box, with desk stopped before it heard anything.
func (l *lan) onItsWay(x protocol.Todo) (task string) {
	l.t.Helper()
	desk := l.devs["desk"]
	desk.m.Close()
	task = "t_0123456789abcdef01234567"
	if _, err := desk.opt.Store.ChangeTodo(context.Background(), x.ID, 0, func(t *protocol.Todo) error {
		t.Moving = &protocol.TodoMove{DeviceID: "d_box", TaskID: task, From: desk.boss.ID, At: time.Now().UTC().Format(time.RFC3339Nano)}
		return nil
	}); err != nil {
		l.t.Fatal(err)
	}
	return task
}

// sends is what the boss of desk asks of box to have it take x over.
func (l *lan) sends(id, task string) error {
	desk, place := l.devs["desk"].boss, l.devs["box"].m.placeOf(l.devs["box"].app)
	_, err := l.devs["box"].m.HubCall(context.Background(), "d_desk", protocol.HubCall{ID: "call_" + randHex(6), Place: &place,
		Caller:   protocol.HubCaller{TaskID: desk.ID, Title: desk.Title, Role: protocol.RoleBoss, CategoryID: "work", Agent: desk.Agent, Mode: protocol.PermissionAuto},
		Request:  protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: id, NewID: task, Text: "照任务板上写的做"},
		Handover: &protocol.TodoHandover{Ask: protocol.HandoverMove, TodoID: id, TaskID: task}})
	return err
}

// It never got there: it is on the board here as before, the boss hears of it, and it can be given away again.
func TestAMoveThatNeverArrivedIsTakenBack(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	l.cut(0, 2)
	_, err := l.moves(x.ID)
	refused(t, "no answer", err, "还不知道它接到这件事没有")
	eventuallyTrue(t, "it is free again", func() bool { got, there := l.stored("desk", x.ID); return there && got.Moving == nil })
	got := desk.at(t, x.ID)
	if got.State != protocol.TodoNext || !got.Approved || got.Major != x.Major || got.Text != x.Text || got.AddedBy != nil {
		t.Errorf("%+v", got)
	}
	eventuallyTrue(t, "the boss knows", func() bool { return strings.Contains(l.told("desk"), "没有接到「删掉旧的登录方式」") })
	if n := len(l.children("box", "desk")); n != 0 {
		t.Fatalf("%d tasks", n)
	}
	if _, err := l.moves(x.ID); err != nil {
		t.Fatal(err)
	}
	if n := len(l.children("box", "desk")); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

// While nobody knows, nobody touches it, on neither side of a restart.
func TestNobodyTouchesWhatIsOnItsWay(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	l.onItsWay(x)
	l.set(l.off, "box", true)
	l.restart("desk")
	done := protocol.TodoDone
	for what, do := range map[string]func() error{
		"ended": func() error { _, err := desk.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{State: &done}); return err },
		"written": func() error {
			_, err := desk.m.ChangeTodo(ctx, x.ID, protocol.TodoChange{Text: ptr("改一下")})
			return err
		},
		"deleted":     func() error { return desk.m.DeleteTodo(ctx, x.ID) },
		"begun":       func() error { _, err := desk.m.StartTodo(ctx, x.ID, 0); return err },
		"asked about": func() error { _, err := desk.m.AskTodo(ctx, x.ID, "到哪了"); return err },
		"sent back":   func() error { _, err := desk.m.TodoBack(ctx, x.ID, "不对"); return err },
		"given away": func() error {
			_, err := l.moves(x.ID)
			return err
		},
		"changed by the boss": func() error {
			_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &protocol.TodoChange{Major: ptr("更大的事")}})
			return err
		},
	} {
		if err := do(); !isUserError(err) {
			t.Errorf("%s: %v", what, err)
		}
	}
	got := desk.at(t, x.ID)
	if got.Moving == nil || !got.Moving.Unsure || got.Moving.Device != "box" || got.Text != x.Text || got.State != protocol.TodoNext || !got.Approved {
		t.Errorf("%+v", got)
	}
	list, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodos})
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, list, "正在交给「box」，还没核对清它接到没有")
	if n := len(desk.workers(t)); n != 0 {
		t.Errorf("%d tasks", n)
	}
	// Back again, it says that it has nothing.
	l.set(l.off, "box", false)
	eventuallyTrue(t, "it is free again", func() bool { got, there := l.stored("desk", x.ID); return there && got.Moving == nil })
}

// desk stopped once box had it and before it heard so.
func TestStoppedOnceItArrived(t *testing.T) {
	l := movers(t)
	x := l.devs["desk"].weighty(t)
	task := l.onItsWay(x)
	l.arrives(x.ID, task)
	l.restart("desk")
	eventuallyTrue(t, "desk has let go of it", func() bool { _, there := l.stored("desk", x.ID); return !there })
	if got, there := l.stored("box", x.ID); !there || got.TaskID != task || got.AddedBy != nil {
		t.Errorf("%+v", got)
	}
	eventuallyTrue(t, "the result comes back", func() bool { return strings.Contains(l.told("desk"), "d_box done") })
	if n := len(l.children("box", "desk")) + len(l.children("desk", "desk")); n != 1 {
		t.Errorf("%d tasks", n)
	}
}

// arrives has box take over what is on its way, and desk stop before it hears so.
func (l *lan) arrives(id, task string) {
	l.t.Helper()
	// It must not look by itself meanwhile.
	l.set(l.unlisted, "desk", true)
	l.restart("desk")
	if err := l.sends(id, task); err != nil {
		l.t.Fatal(err)
	}
	l.devs["desk"].m.Close()
	l.set(l.unlisted, "desk", false)
}

// box stopped with the thing on its board and no task for it yet: it is there, free, and the boss is told.
func TestTheOtherDeviceStoppedBeforeItBegan(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	box := l.devs["box"]
	x := l.devs["desk"].weighty(t)
	task := l.onItsWay(x)
	there := x
	there.State, there.TaskID, there.Came, there.Project, there.Moving = protocol.TodoDoing, task, task, box.app, nil
	if _, err := box.opt.Store.TakeTodo(ctx, there, nil); err != nil {
		t.Fatal(err)
	}
	l.restart("box")
	l.restart("desk")
	eventuallyTrue(t, "desk has let go of it", func() bool { _, there := l.stored("desk", x.ID); return !there })
	if got := box.at(t, x.ID); got.State != protocol.TodoNext || !got.Approved || got.Major == "" || got.AddedBy != nil {
		t.Errorf("%+v", got)
	}
	eventuallyTrue(t, "the boss knows", func() bool { return strings.Contains(l.told("desk"), "那里还没有人做") })
	if n := len(l.children("box", "desk")); n != 0 {
		t.Errorf("%d tasks", n)
	}
	// What desk sent then arrives late: it is no second one, and begins nothing.
	if err := l.sends(x.ID, task); err == nil {
		t.Error("it began")
	}
	if n := len(l.children("box", "desk")); n != 0 {
		t.Errorf("%d tasks", n)
	}
}

// The user deleted it on box before desk asked: it does not rise again.
func TestWhatWasDeletedThereStaysDeleted(t *testing.T) {
	l := movers(t)
	box := l.devs["box"]
	x := l.devs["desk"].weighty(t)
	task := l.onItsWay(x)
	l.set(l.deaf, "desk", true)
	l.arrives(x.ID, task)
	box.wait(t, task, protocol.TaskIdle)
	if err := box.m.DeleteTodo(context.Background(), x.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := box.m.Delete(context.Background(), task, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	l.restart("box")
	l.restart("desk")
	eventuallyTrue(t, "desk has let go of it", func() bool { _, there := l.stored("desk", x.ID); return !there })
	still(t, "it rose again", func() bool {
		_, here := l.stored("desk", x.ID)
		_, there := l.stored("box", x.ID)
		return !here && !there
	})
}

// box goes by what desk has stored, not by what a request says: nothing comes there that was not given to it, and nothing
// major begins without the user's yes.
func TestOnlyWhatWasGivenIsTaken(t *testing.T) {
	ctx := context.Background()
	const task = "t_0123456789abcdef01234567"
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	none := func(what, id string) {
		t.Helper()
		if _, there := l.stored("box", id); there {
			t.Errorf("%s: box has it", what)
		}
		if n := len(l.children("box", "desk")); n != 0 {
			t.Errorf("%s: %d tasks", what, n)
		}
	}
	x := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	refused(t, "not given to anybody", l.sends(x.ID, task), "核对")
	none("not given to anybody", x.ID)

	// Whatever desk noted: it is still major, and nobody agreed.
	put := func(change func(t *protocol.Todo)) {
		t.Helper()
		if _, err := desk.opt.Store.ChangeTodo(ctx, x.ID, 0, func(t *protocol.Todo) error { change(t); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	free := func() {
		t.Helper()
		if _, err := desk.m.moveBack(ctx, x.ID, 0); err != nil {
			t.Fatal(err)
		}
	}
	put(func(t *protocol.Todo) {
		t.Moving = &protocol.TodoMove{DeviceID: "d_box", TaskID: task, At: "2100-01-01T00:00:00Z"}
	})
	refused(t, "nobody agreed", l.sends(x.ID, task), "要等用户批准")
	none("nobody agreed", x.ID)
	free()

	desk.say(t, desk.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	put(func(t *protocol.Todo) {
		t.Moving = &protocol.TodoMove{DeviceID: "d_rack", TaskID: task, At: "2100-01-01T00:00:00Z"}
	})
	refused(t, "given to another", l.sends(x.ID, task), "核对")
	none("given to another", x.ID)
	free()
	put(func(t *protocol.Todo) {
		t.Moving = &protocol.TodoMove{DeviceID: "d_box", TaskID: "t_aaaaaaaaaaaaaaaaaaaaaaaa", At: "2100-01-01T00:00:00Z"}
	})
	refused(t, "another time", l.sends(x.ID, task), "核对")
	none("another time", x.ID)
	free()

	// The same waits for the user on box under another id.
	put(func(t *protocol.Todo) {
		t.Moving = &protocol.TodoMove{DeviceID: "d_box", TaskID: task, At: "2100-01-01T00:00:00Z"}
	})
	own := box.next(t, box.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	refused(t, "the same waits there", l.sends(x.ID, task), "还在等用户批准")
	none("the same waits there", x.ID)
	if got := box.at(t, own.ID); got.Approved {
		t.Error("agreed to on the way")
	}
}

// The yes counts for what is there: once it is void on box, no late word from desk brings it back.
func TestALateMoveBringsNoYesBack(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	box := l.devs["box"]
	x := l.devs["desk"].weighty(t)
	if _, err := l.moves(x.ID); err != nil {
		t.Fatal(err)
	}
	task := l.children("box", "desk")[0].ID
	box.wait(t, task, protocol.TaskIdle)
	next := protocol.TodoNext
	for _, ch := range []protocol.TodoChange{{State: &next}, {Major: ptr("连备份一起删")}} {
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: x.ID, Todo: &ch}); err != nil {
			t.Fatal(err)
		}
	}
	l.restart("box")
	if err := l.sends(x.ID, task); err == nil {
		t.Error("taken again")
	}
	got, _ := l.stored("box", x.ID)
	if got.Approved || got.State != protocol.TodoNext || got.Major != "连备份一起删" {
		t.Errorf("%+v", got)
	}
	if list, err := box.m.Tasks(ctx); err != nil || len(l.children("box", "desk")) != 1 {
		t.Errorf("%d tasks %v", len(list), err)
	}
}

// Two at once: the user begins it here as the boss gives it away.
func TestBegunHereAndGivenAwayAtOnce(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	for i := range 5 {
		x := desk.next(t, desk.app, "查一遍文档 "+strings.Repeat("甲", i+1), protocol.TodoChange{})
		had := len(l.children("box", "desk"))
		var wg sync.WaitGroup
		var here, there error
		wg.Go(func() { _, here = desk.m.StartTodo(context.Background(), x.ID, 0) })
		wg.Go(func() { _, there = l.moves(x.ID) })
		wg.Wait()
		_, on := l.stored("desk", x.ID)
		_, away := l.stored("box", x.ID)
		if (here == nil) == (there == nil) || on == away || (len(l.children("box", "desk")) > had) != away {
			t.Fatalf("begun here: %v, there: %v; on desk %v, on box %v", here, there, on, away)
		}
		for _, x := range l.children("box", "desk") {
			l.devs["box"].wait(t, x.ID, protocol.TaskIdle)
		}
	}
}

// It goes back to where it came from while neither has heard from the other: there is one of it all the time.
func TestThereAndBackUnheard(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	box.opt.LineEvery = 50 * time.Millisecond
	l.restart("box")
	x := desk.weighty(t)
	task := l.onItsWay(x)
	l.arrives(x.ID, task)
	box.wait(t, task, protocol.TaskIdle)
	next := protocol.TodoNext
	if _, err := box.m.ChangeTodo(context.Background(), x.ID, protocol.TodoChange{State: &next}); err != nil {
		t.Fatal(err)
	}
	l.set(l.unlisted, "desk", true)
	l.restart("desk")
	if got, there := l.stored("desk", x.ID); !there || got.Moving == nil {
		t.Fatalf("desk has %+v", got)
	}
	l.cut(2, 0)
	_, err := l.boss("box", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "换回来做", Device: "desk"})
	refused(t, "no answer", err, "还不知道它接到这件事没有")
	l.set(l.unlisted, "desk", false)
	eventuallyTrue(t, "box has let go of it", func() bool { _, there := l.stored("box", x.ID); return !there })
	got, there := l.stored("desk", x.ID)
	if !there || got.Moving != nil || got.State != protocol.TodoDoing || !got.Approved || got.AddedBy != nil || got.Text != x.Text {
		t.Errorf("desk has %+v", got)
	}
	if n := len(l.children("desk", "box")); n != 1 {
		t.Errorf("%d tasks on desk", n)
	}
	still(t, "it is on desk alone", func() bool {
		_, here := l.stored("desk", x.ID)
		_, there := l.stored("box", x.ID)
		return here && !there
	})
}

// Of a device that has left the account nobody can ask any more.
func TestTheOtherDeviceLeft(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	l.onItsWay(x)
	l.set(l.gone, "box", true)
	l.restart("desk")
	eventuallyTrue(t, "it is free again", func() bool { got, there := l.stored("desk", x.ID); return there && got.Moving == nil })
	eventuallyTrue(t, "the boss knows", func() bool { return strings.Contains(l.told("desk"), "已经不在账号里") })
}

// What cannot begin there comes back with the reason, and leaves nothing behind.
func TestAMoveThatCannotBeginComesBack(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	_, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "照任务板上写的做", Needs: needsDocs, Branch: "feat/x", Base: "no-such-branch"})
	refused(t, "no such branch", err, "「box」：")
	got, there := l.stored("desk", x.ID)
	if !there || got.Moving != nil || got.State != protocol.TodoNext || !got.Approved || got.Text != x.Text {
		t.Errorf("desk has %+v", got)
	}
	if _, there := l.stored("box", x.ID); there || len(l.children("box", "desk")) != 0 {
		t.Error("box has something of it")
	}
}

// box fetched it just after desk had looked in vain: desk must not take it back then.
func TestFetchedAfterDeskLooked(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	task := l.onItsWay(x)
	l.set(l.unlisted, "desk", true)
	l.restart("desk")
	looked, _ := l.stored("desk", x.ID)
	if _, err := desk.m.handover(ctx, kin{owner: true, role: protocol.RoleBoss, category: "work", device: "d_box"}, "", protocol.TodoHandover{Ask: protocol.HandoverGive, TodoID: x.ID, TaskID: task}); err != nil {
		t.Fatal(err)
	}
	// Its own loop still knows of no devices.
	l.set(l.unlisted, "desk", false)
	_ = desk.m.settleMove(ctx, looked)
	l.set(l.unlisted, "desk", true)
	if got, there := l.stored("desk", x.ID); !there || got.Moving == nil || !got.Moving.Given {
		t.Errorf("%+v", got)
	}
}

// What a boss added is still its own on the other device; what does not say who added it is taken for the user's.
func TestWhoAddedItGoesAlong(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	desk.must(t, desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("查一遍文档"), Text: ptr("只查登录"), Project: ptr("app")}})
	list, err := desk.m.Todos(ctx, "查一遍文档", 5)
	if err != nil || len(list.Todos) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	id := list.Todos[0].ID
	if _, err := l.moves(id); err != nil {
		t.Fatal(err)
	}
	got, _ := l.stored("box", id)
	if got.AddedBy == nil || got.AddedBy.TaskID != desk.boss.ID || got.AddedBy.DeviceID != "d_desk" || got.Text != "只查登录" {
		t.Errorf("%+v", got.AddedBy)
	}
	box.wait(t, got.TaskID, protocol.TaskIdle)
	other := box.next(t, box.app, "登录页重做", protocol.TodoChange{})
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: id, Todo: &protocol.TodoChange{ReplacedBy: &other.ID}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.stored("box", id); got.State != protocol.TodoDropped {
		t.Errorf("the boss cannot end its own: %+v", got)
	}

	x := desk.next(t, desk.app, "首页换个颜色", protocol.TodoChange{})
	if _, err := desk.opt.Store.ChangeTodo(ctx, x.ID, 0, func(t *protocol.Todo) error {
		t.AddedBy = &protocol.MessageFrom{Title: "谁"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.moves(x.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.stored("box", x.ID); got.AddedBy != nil {
		t.Errorf("%+v", got.AddedBy)
	}
}

// Just started, desk does not know yet which device it is, and so sees no others: nothing follows from that.
func TestNobodyInSightIsNotGone(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	task := l.onItsWay(x)
	l.arrives(x.ID, task)
	var known atomic.Bool
	self := desk.opt.SelfDeviceID
	desk.opt.SelfDeviceID = func() string {
		if !known.Load() {
			return ""
		}
		return self()
	}
	l.set(l.gone, "box", true)
	l.restart("desk")
	still(t, "it was taken back", func() bool { got, there := l.stored("desk", x.ID); return there && got.Moving != nil })
	l.set(l.gone, "box", false)
	known.Store(true)
	eventuallyTrue(t, "it is on box alone", func() bool {
		_, here := l.stored("desk", x.ID)
		_, there := l.stored("box", x.ID)
		return !here && there
	})
}

// How it was over before is of no use to who begins it, there as here (decision 0271).
func TestWhatWasTakenBackBeginsAnewThere(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.weighty(t)
	which := "用哪一版"
	if _, err := desk.opt.Store.ChangeTodo(context.Background(), x.ID, 0, func(t *protocol.Todo) error {
		t.Kept, t.Unsaid, t.Decide, t.Settled = true, true, &which, &protocol.TodoSettled{By: protocol.SettledBySaid}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := l.moves(x.ID); err != nil {
		t.Fatalf("%q %v", out, err)
	}
	if got, there := l.stored("box", x.ID); !there || got.Kept || got.Unsaid || got.Decide != nil || got.Settled != nil {
		t.Errorf("box has %+v", got)
	}
}
