package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// agree has two devices tell each other of their categories, as riftd does when they meet.
func (l *lan) agree(a, b string) {
	l.t.Helper()
	x, y := l.devs[a], l.devs[b]
	for range 4 {
		was, err := y.cats.Merge(l.said(a))
		if err != nil {
			l.t.Fatal(err)
		}
		if _, err := x.cats.Merge(was); err != nil {
			l.t.Fatal(err)
		}
	}
	for _, n := range []string{a, b} {
		l.devs[n].m.BossesChanged(context.Background())
	}
}

// said is what a device tells others: what it answers to one that knows nothing.
func (l *lan) said(n string) protocol.CategorySync {
	l.t.Helper()
	s, err := l.devs[n].cats.Merge(protocol.CategorySync{})
	if err != nil {
		l.t.Fatal(err)
	}
	return s
}

func (l *lan) keep(on, of string) {
	l.t.Helper()
	if _, err := l.devs[on].m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{KeepBoss: l.devs[of].boss.ID}); err != nil {
		l.t.Fatal(err)
	}
	l.devs[on].m.BossesChanged(context.Background())
}

func (l *lan) archived(n, id string) bool {
	l.t.Helper()
	t, err := l.devs[n].m.Task(context.Background(), id)
	if err != nil {
		l.t.Fatal(err)
	}
	return t.Archived
}

// one is a lan on which the boss of desk is the only one.
func one(t *testing.T, names ...string) *lan {
	t.Helper()
	l := newLan(t, names...)
	for _, n := range names[1:] {
		l.agree(names[0], n)
	}
	l.keep("desk", "desk")
	for _, n := range names[1:] {
		l.agree("desk", n)
		eventuallyTrue(t, n+" puts its own away", func() bool { return l.archived(n, l.devs[n].boss.ID) })
	}
	if l.archived("desk", l.devs["desk"].boss.ID) {
		t.Fatal("the one that was kept is put away")
	}
	return l
}

func TestOneBossIsNotStartedTwice(t *testing.T) {
	l := one(t, "desk", "box")
	_, err := l.devs["box"].m.StartBoss(context.Background(), "work", protocol.StartBossRequest{})
	refused(t, "a second one", err, "住在「desk」")
	for _, n := range []string{"desk", "box"} {
		cs := l.devs[n].m.Categories()
		i := slices.IndexFunc(cs, func(c protocol.Category) bool { return c.ID == "work" })
		if c := cs[i]; c.BossTaskID != l.devs["desk"].boss.ID || c.HomeDeviceID != "d_desk" || len(c.Bosses) != 1 {
			t.Errorf("as %s sees it: %+v", n, c)
		}
	}
	if err := func() error {
		_, err := l.devs["desk"].m.Delete(context.Background(), l.devs["desk"].boss.ID, DeleteOptions{StopBackground: true})
		return err
	}(); err != nil {
		t.Fatal(err)
	}
	l.agree("desk", "box")
	if _, err := l.devs["box"].m.StartBoss(context.Background(), "work", protocol.StartBossRequest{}); err != nil {
		t.Fatalf("with none left: %v", err)
	}
}

// The boss moves to rack while work it gave box goes on: the new one hears of that, once, whether box knew where it is
// or told desk, and has a say in it.
func TestResultsFollowTheBoss(t *testing.T) {
	for _, knew := range []bool{true, false} {
		l := one(t, "desk", "box", "rack")
		l.has("box", docs)
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 1500]]", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
			t.Fatal(err)
		}
		job := l.children("box", "desk")[0]
		l.devs["desk"].wait(t, l.devs["desk"].boss.ID, protocol.TaskIdle)
		next, err := l.devs["rack"].m.StartBoss(context.Background(), "work", protocol.StartBossRequest{Fresh: true})
		if err != nil {
			t.Fatal(err)
		}
		was := l.devs["desk"].boss.ID
		l.devs["rack"].boss = next
		l.agree("rack", "desk")
		if knew {
			l.agree("rack", "box")
		}
		eventuallyTrue(t, "desk puts its own away", func() bool { return l.archived("desk", was) })
		t.Setenv("HOME", l.devs["rack"].opt.DataDir)
		l.devs["rack"].send(t, next.ID, "你好")
		eventuallyTrue(t, "the new one hears of it", func() bool { return strings.Contains(l.told("rack"), "d_box done") })
		time.Sleep(300 * time.Millisecond)
		if n := strings.Count(l.told("rack"), "d_box done"); n != 1 {
			t.Errorf("box knew %v: told %d times", knew, n)
		}
		if said := l.told("desk"); strings.Contains(said, "d_box done") {
			t.Errorf("box knew %v: the old one was told: %s", knew, said)
		}
		if knew {
			l.devs["rack"].wait(t, next.ID, protocol.TaskIdle)
			if out, err := l.boss("rack", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "再改改"}); err != nil {
				t.Errorf("no say in it: %s %v", out, err)
			}
		}
	}
}

// The device of the old boss is off while another takes over; once back, it gives up its place, after the turn it is at.
func TestTheOldBossHearsLater(t *testing.T) {
	l := one(t, "desk", "box")
	desk := l.devs["desk"]
	next, err := l.devs["box"].m.StartBoss(context.Background(), "work", protocol.StartBossRequest{Fresh: true})
	if err != nil {
		t.Fatal(err)
	}
	if l.archived("desk", desk.boss.ID) {
		t.Fatal("put away before it heard")
	}
	t.Setenv("HOME", desk.opt.DataDir)
	desk.send(t, desk.boss.ID, "[[slow 1200]]")
	desk.wait(t, desk.boss.ID, protocol.TaskRunning)
	l.agree("box", "desk")
	if l.archived("desk", desk.boss.ID) {
		t.Fatal("cut off at its work")
	}
	eventuallyTrue(t, "it is put away when done", func() bool { return l.archived("desk", desk.boss.ID) })
	if c, _ := desk.cats.Get("work"); c.BossTaskID != next.ID || c.HomeDeviceID != "d_box" {
		t.Fatalf("%+v", c)
	}
}

func TestWaysChangedElsewhereReachTheBoss(t *testing.T) {
	l := one(t, "desk", "box")
	if _, err := l.devs["box"].m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Name: ptr("北北"), AddWish: "先看稿子"}}); err != nil {
		t.Fatal(err)
	}
	l.agree("box", "desk")
	desk := l.devs["desk"]
	if got, _ := desk.m.Task(context.Background(), desk.boss.ID); got.Title != "北北" {
		t.Errorf("it is still called %s", got.Title)
	}
	desk.lockBoss(t, func(x *task) {
		if !x.stale || !strings.Contains(desk.m.guide(x), "先看稿子") {
			t.Error("it does not go by them")
		}
	})
}

func TestDoingWithoutTheBoss(t *testing.T) {
	l := one(t, "desk", "box")
	desk, ctx := l.devs["desk"], context.Background()
	desk.workdir = desk.app
	talk, err := desk.m.StartBossChat(ctx, "work")
	if err != nil {
		t.Fatal(err)
	}
	earlier := desk.begin(t, protocol.PermissionAuto, "hi", lineage{parent: desk.boss.ID, giver: protocol.RoleBoss})
	desk.wait(t, earlier.ID, protocol.TaskIdle)
	child := desk.begin(t, protocol.PermissionAuto, "[[slow 1500]]", lineage{parent: desk.boss.ID, giver: protocol.RoleBoss})
	// What was done before waits for its word.
	add := func(title string) protocol.Todo {
		t.Helper()
		x, err := desk.m.AddTodo(ctx, protocol.TodoChange{Title: &title, Project: &desk.app})
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	before, during := add("做好的"), add("在做的")
	for id, by := range map[string]string{before.ID: earlier.ID, during.ID: child.ID} {
		if _, err := desk.m.opt.Store.ChangeTodo(ctx, id, 0, func(x *protocol.Todo) error {
			x.State, x.TaskID = protocol.TodoDoing, by
			if by == earlier.ID {
				x.Result = "好了"
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := desk.m.loadBoard(ctx); err != nil {
		t.Fatal(err)
	}
	// Told on box, where the boss is not.
	off := true
	if _, err := l.devs["box"].m.UpdateCategory(ctx, "work", protocol.CategoryChange{Off: &off}); err != nil {
		t.Fatal(err)
	}
	l.agree("desk", "box")
	eventuallyTrue(t, "the boss is put away", func() bool { return l.archived("desk", desk.boss.ID) })
	eventuallyTrue(t, "and the talk beside it", func() bool { return l.archived("desk", talk.ID) })
	ready := func(id string) bool {
		x, err := desk.m.opt.Store.Todo(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return x.Ready != ""
	}
	eventuallyTrue(t, "what was done is for the user", func() bool { return ready(before.ID) })
	if ready(during.ID) {
		t.Error("what goes on is said to be done")
	}
	desk.wait(t, child.ID, protocol.TaskIdle)
	eventuallyTrue(t, "so is what came of the rest", func() bool { return ready(during.ID) })
	if done, _ := desk.m.Task(ctx, child.ID); desk.m.hushed(done) {
		t.Error("nobody tells the user that it is done")
	}
	if c := desk.m.Categories()[0]; !c.Off || c.BossTaskID != "" {
		t.Errorf("%+v", c)
	}
	next, err := desk.m.StartBoss(ctx, "work", protocol.StartBossRequest{})
	if err != nil || next.ID == desk.boss.ID {
		t.Fatalf("back again: %+v %v", next, err)
	}
	if c := desk.m.Categories()[0]; c.Off || c.BossTaskID != next.ID {
		t.Errorf("%+v", c)
	}
	if done, _ := desk.m.Task(ctx, child.ID); !desk.m.hushed(done) {
		t.Error("its boss is there again to tell of it")
	}
}
