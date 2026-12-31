package tasks

import (
	"context"
	"testing"
	"time"

	"rift/internal/protocol"
)

// What riftd may not go on with by itself is put back with the reason, and the yes of the user goes with it.
func TestWhatIsNotGoneOnWith(t *testing.T) {
	ctx := context.Background()
	began := func(l *lan) int {
		n := 0
		all, err := l.devs["box"].m.Tasks(ctx)
		if err != nil {
			l.t.Fatal(err)
		}
		for _, x := range all {
			if !x.Role.Bossy() {
				n++
			}
		}
		return n
	}
	change := func(l *lan, id string, f func(t *protocol.Todo)) {
		l.t.Helper()
		if _, err := l.devs["box"].opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
			if t.Begin == nil {
				l.t.Fatal("it does not know what the user asked for")
			}
			b := *t.Begin
			t.Begin = &b
			f(t)
			return nil
		}); err != nil {
			l.t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		state protocol.TodoState
		do    func(t *protocol.Todo)
		want  protocol.TodoState
		why   string
	}{
		"too long ago": {protocol.TodoNext, func(t *protocol.Todo) {
			t.Begin.At = time.Now().Add(-2 * againFor).UTC().Format(time.RFC3339Nano)
		}, protocol.TodoNext, "重启"},
		"tried before":     {protocol.TodoLater, func(t *protocol.Todo) { t.Begin.Again = true }, protocol.TodoLater, "重启"},
		"no longer agreed": {protocol.TodoNext, func(t *protocol.Todo) { t.Approved = false }, protocol.TodoNext, "重大"},
		"cannot be made":   {protocol.TodoNext, func(t *protocol.Todo) { t.Begin.Request.Workdir = "/nowhere" }, protocol.TodoNext, "/nowhere"},
	} {
		t.Run(name, func(t *testing.T) {
			l := movers(t)
			desk, box := l.devs["desk"], l.devs["box"]
			x := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来"), State: &c.state})
			l.cutShort(x)
			box.m.Close()
			change(l, x.ID, c.do)
			l.restart("box")
			eventuallyTrue(t, "it is put back", func() bool { got, _ := l.stored("box", x.ID); return got.State == c.want })
			got, _ := l.stored("box", x.ID)
			if got.Approved || got.TaskID != "" || got.Begin != nil {
				t.Errorf("%+v", got)
			}
			mentions(t, got.Note, "没有开始", c.why, "再点一次")
			if n := began(l); n != 0 {
				t.Errorf("%d tasks", n)
			}
			eventuallyTrue(t, "desk lets go of it", func() bool { _, still := l.stored("desk", x.ID); return !still })
		})
	}

}

// Until box knows the other devices it waits, and nobody takes the thing for lost. What the user deletes meanwhile stays
// deleted.
func TestGoingOnWaitsForTheOtherDevices(t *testing.T) {
	ctx := context.Background()
	for name, deleted := range map[string]bool{"it goes on": false, "deleted meanwhile": true} {
		t.Run(name, func(t *testing.T) {
			l := movers(t)
			desk, box := l.devs["desk"], l.devs["box"]
			x := desk.next(t, desk.app, "换个首页", protocol.TodoChange{})
			task := l.cutShort(x)
			box.m.Close()
			l.set(l.unlisted, "box", true)
			l.restart("box")
			still(t, "it began before it knows of the others", func() bool { _, err := box.m.Task(ctx, task); return err != nil })
			if got := box.at(t, x.ID); got.State != protocol.TodoDoing || got.Begin != nil {
				t.Errorf("clients see %+v", got)
			}
			if _, there := l.stored("desk", x.ID); !there {
				t.Error("desk let go of it before it began")
			}
			if deleted {
				if err := box.m.DeleteTodo(ctx, x.ID); err != nil {
					t.Fatal(err)
				}
			}
			l.set(l.unlisted, "box", false)
			if deleted {
				still(t, "it began all the same", func() bool { _, err := box.m.Task(ctx, task); return err != nil })
				return
			}
			eventuallyTrue(t, "it goes on", func() bool { _, err := box.m.Task(ctx, task); return err == nil })
			box.wait(t, task, protocol.TaskIdle)
		})
	}
}
