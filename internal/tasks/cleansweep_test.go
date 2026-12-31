package tasks

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// now is what a window shows that has the list since then.
func (d *tidy) now(t *testing.T, since int64) protocol.CleanList {
	t.Helper()
	list, err := d.m.CleanableNow(context.Background(), "work", false, since)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (d *tidy) on(t *testing.T, list protocol.CleanList, id string) protocol.CleanItem {
	t.Helper()
	i := slices.IndexFunc(list.Items, func(i protocol.CleanItem) bool { return i.TaskID == id })
	if i < 0 {
		t.Fatalf("%s is not on the list: %+v", id, list.Items)
	}
	return list.Items[i]
}

// looked is what such a window shows of a task in the end.
func (d *tidy) looked(t *testing.T, id string, since int64) (it protocol.CleanItem) {
	t.Helper()
	eventuallyTrue(t, "it is looked into", func() bool {
		list := d.now(t, since)
		since = list.Since
		it = d.on(t, list, id)
		return it.State != protocol.CleanChecking
	})
	return it
}

// full leaves no room to look into anything until the returned function is called.
func (d *tidy) full() (free func()) {
	g := &d.m.sweeps.gate
	add := func(n int) {
		g.mu.Lock()
		g.in += n
		g.mu.Unlock()
	}
	add(100)
	return func() { add(-100) }
}

func (d *tidy) under() (n int) {
	d.m.sweeps.mu.Lock()
	defer d.m.sweeps.mu.Unlock()
	return len(d.m.sweeps.under)
}

func TestTheWindowShowsWhatIsDoneBeforeItIsLookedInto(t *testing.T) {
	d := newTidy(t)
	x, y := d.over(t, "x"), d.over(t, "y")
	putFile(t, filepath.Join(y.Workdir, "draft.txt"), "草稿")
	free := d.full()
	list := d.now(t, 0)
	for _, id := range []string{x.ID, y.ID} {
		it := d.on(t, list, id)
		if it.State != protocol.CleanChecking || it.Title == "" || it.Folder == "" || it.FinishedAt == "" || it.Seen != "" || len(it.Loses)+len(it.Unmerged)+len(it.Why) != 0 {
			t.Errorf("not looked into yet: %+v", it)
		}
	}
	if b, err := d.m.Busy(context.Background()); err != nil || b != (protocol.UpdateBusy{}) {
		t.Errorf("an update waits for it: %+v %v", b, err)
	}
	// However often it is opened meanwhile, all of them wait for the same look.
	for range 5 {
		if again := d.now(t, 0); again.Since != list.Since {
			t.Errorf("looked into again: %d, before %d", again.Since, list.Since)
		}
		d.now(t, list.Since)
	}
	d.m.sweeps.mu.Lock()
	looks := map[*sweep]bool{}
	for _, w := range d.m.sweeps.under {
		looks[w] = true
	}
	d.m.sweeps.mu.Unlock()
	if len(looks) != 1 {
		t.Errorf("%d looks at the same time", len(looks))
	}
	// Nobody asks any more, and it goes on.
	free()
	eventuallyTrue(t, "all is looked into with the window closed", func() bool { return d.under() == 0 })
	eventuallyTrue(t, "and measured", func() bool {
		d.m.sizes.mu.Lock()
		defer d.m.sizes.mu.Unlock()
		return len(d.m.sizes.of) == 2
	})
	list = d.now(t, list.Since)
	if it := d.on(t, list, x.ID); it.State != protocol.CleanReady {
		t.Errorf("%+v", it)
	}
	if it := d.on(t, list, y.ID); it.State != protocol.CleanCareful || !strings.Contains(strings.Join(it.Loses, ""), "draft.txt") {
		t.Errorf("%+v", it)
	}
	// It says the same as the list that waits for all.
	eventuallyTrue(t, "both are measured", func() bool {
		list = d.now(t, list.Since)
		return !slices.ContainsFunc(list.Items, func(i protocol.CleanItem) bool { return i.Sizing })
	})
	whole, err := d.m.Cleanable(context.Background(), "work", false)
	if err != nil || !reflect.DeepEqual(whole.Items, list.Items) {
		t.Errorf("%+v\n%+v %v", list.Items, whole.Items, err)
	}
}

func TestAWindowOpenedAgainShowsNothingThatIsOlder(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "x")
	first := d.now(t, 0)
	if it := d.looked(t, x.ID, first.Since); it.State != protocol.CleanReady {
		t.Fatalf("%+v", it)
	}
	time.Sleep(2 * time.Millisecond)
	putFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿")
	free := d.full()
	again := d.now(t, 0)
	if it := d.on(t, again, x.ID); it.State != protocol.CleanChecking || again.Since <= first.Since {
		t.Errorf("opened again: %+v", it)
	}
	// The one still open elsewhere keeps what it shows until there is something newer.
	if it := d.on(t, d.now(t, first.Since), x.ID); it.State != protocol.CleanReady {
		t.Errorf("open all along: %+v", it)
	}
	// Whatever it shows, that goes for nothing once it is to be deleted.
	if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); o.Done {
		t.Error("cleaned")
	}
	d.intact(t, "changed", x)
	if it := d.on(t, d.now(t, first.Since), x.ID); it.State != protocol.CleanChecking {
		t.Errorf("after it was refused: %+v", it)
	}
	free()
	if it := d.looked(t, x.ID, first.Since); it.State != protocol.CleanCareful {
		t.Errorf("looked into again: %+v", it)
	}
	// A clock that was set back is no reason to look for ever.
	if it := d.looked(t, x.ID, time.Now().Add(time.Hour).UnixMilli()); it.State != protocol.CleanCareful {
		t.Errorf("%+v", it)
	}
	// What the task did since counts as well.
	d.git(t, x.Workdir, "clean", "-qf")
	d.send(t, x.ID, "还有一件事")
	d.wait(t, x.ID, protocol.TaskIdle)
	d.settled(t, x.ID)
	if it := d.looked(t, x.ID, first.Since); len(it.Loses) != 0 {
		t.Errorf("after it went on: %+v", it)
	}
}

func TestLookingStopsAtOnceWithRift(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "x")
	d.full()
	d.now(t, 0)
	done := make(chan struct{})
	go func() { d.m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("riftd does not stop while there is something to look into")
	}
	d.m.forgetSweep(x.ID)
	if d.now(t, 0); d.under() != 0 {
		t.Errorf("begun anew on the way out: %d", d.under())
	}
	d.m = d.newManager(t)
}

func TestLookingMakesRoomForTasks(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "x")
	room := d.m.beside(8, 3)
	if n := room(); n != 8 {
		t.Errorf("with nothing to do: %d", n)
	}
	d.send(t, x.ID, "[[slow 3000]]")
	d.wait(t, x.ID, protocol.TaskRunning)
	if n := room(); n != 3 {
		t.Errorf("beside a task: %d", n)
	}
	d.wait(t, x.ID, protocol.TaskIdle)
}
