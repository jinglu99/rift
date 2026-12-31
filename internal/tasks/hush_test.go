package tasks

import (
	"context"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestWhatDoesNotDisturbTheUser(t *testing.T) {
	b := newBossed(t)
	ctx := context.Background()
	b.workdir = b.app
	job := b.begin(t, protocol.PermissionAuto, "一件事", lineage{parent: b.boss.ID})
	helper := protocol.Task{ID: "t_helper", ParentTaskID: job.ID}
	b.m.kinMu.Lock()
	b.m.kins[helper.ID] = kinOf(helper)
	b.m.kinMu.Unlock()
	at := func(clock string) func() time.Time {
		now, err := time.ParseInLocation("15:04", clock, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return func() time.Time { return now }
	}
	quiet := "22:00-09:00"
	if _, err := b.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Quiet: &quiet}}); err != nil {
		t.Fatal(err)
	}
	idle, waiting, failed := protocol.TaskIdle, protocol.TaskWaiting, protocol.TaskError
	for _, c := range []struct {
		name   string
		task   protocol.Task
		status protocol.TaskStatus
		clock  string
		want   bool
	}{
		{"the user's own work done", protocol.Task{ID: "t_own"}, idle, "23:00", false},
		{"work given away done", job, idle, "12:00", true},
		{"a helper done", helper, idle, "12:00", true},
		{"work given away asks by day", job, waiting, "12:00", false},
		{"work given away asks by night", job, waiting, "23:00", true},
		{"a helper asks by night", helper, waiting, "08:59", true},
		{"work given away failed by night", job, failed, "23:00", false},
		{"the boss done by day", b.boss, idle, "09:00", false},
		{"the boss done by night", b.boss, idle, "22:00", true},
		{"the boss asks by night", b.boss, waiting, "23:00", false},
		{"what a task that is gone gave away", protocol.Task{ID: "t_x", ParentTaskID: "t_gone"}, idle, "23:00", false},
	} {
		b.setNow(at(c.clock))
		c.task.Status = c.status
		if got := b.m.hushed(c.task); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	b.setNow(at("12:00"))
	// Its first turn has to be over: what is sent into it would begin another one just as the list is read.
	b.wait(t, job.ID, protocol.TaskIdle)
	ch, stop := b.m.Subscribe(64)
	defer stop()
	b.send(t, job.ID, "接着")
	for told := false; !told; {
		select {
		case n := <-ch:
			if n.Task != nil && n.Task.ID == job.ID && n.Task.Status == idle {
				if told = true; !n.Task.Hushed {
					t.Error("clients are told to disturb the user")
				}
			}
		case <-time.After(10 * time.Second):
			t.Fatal("clients did not hear that it was done")
		}
	}
	b.wait(t, job.ID, protocol.TaskIdle)
	all, err := b.m.Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range all {
		// What its boss makes of that may be nothing for the user either (decision 0289).
		if x.Hushed != (x.ID == job.ID || x.Passing) {
			t.Errorf("%s in the list: %v", x.Title, x.Hushed)
		}
	}
}
