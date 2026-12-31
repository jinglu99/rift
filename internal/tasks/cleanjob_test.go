package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (d *tidy) begun(t *testing.T, picks ...protocol.CleanPick) protocol.CleanJob {
	t.Helper()
	j, err := d.m.CleanLater(context.Background(), "work", picks)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func (d *tidy) job(t *testing.T) protocol.CleanJob {
	t.Helper()
	j, err := d.m.CleanJob("work")
	if err != nil || j == nil {
		t.Fatal("no job: ", err)
	}
	return *j
}

func (d *tidy) ended(t *testing.T) (j protocol.CleanJob) {
	t.Helper()
	eventuallyTrue(t, "the job ends", func() bool { j = d.job(t); return j.Ended != "" })
	return j
}

func stepOf(t *testing.T, j protocol.CleanJob, x protocol.Task) protocol.CleanJobItem {
	t.Helper()
	i := slices.IndexFunc(j.Items, func(i protocol.CleanJobItem) bool { return i.TaskID == x.ID })
	if i < 0 {
		t.Fatalf("%s is not among %+v", x.Title, j.Items)
	}
	return j.Items[i]
}

// said waits for a line about a job in the boss's conversation.
func (d *tidy) said(t *testing.T, words ...string) {
	t.Helper()
	eventuallyTrue(t, "the boss's conversation has "+strings.Join(words, "…"), func() bool {
		evs, err := d.st.Events(context.Background(), d.boss.ID, 0, 0)
		return err == nil && slices.ContainsFunc(evs, func(e protocol.Event) bool {
			return e.Type == protocol.EventNotice && e.CleanJob != "" && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(e.Text, w) })
		})
	})
}

// waits has every folder wait before it is touched, until the returned function is called.
func (d *tidy) waits(t *testing.T) (free func()) {
	t.Helper()
	m := d.m
	m.dirMu.Lock()
	free = sync.OnceFunc(m.dirMu.Unlock)
	t.Cleanup(free)
	return free
}

func TestCleaningGoesOnWithTheWindowClosed(t *testing.T) {
	d := newTidy(t)
	x, y, z := d.over(t, "x"), d.over(t, "y"), d.over(t, "z")
	putFile(t, filepath.Join(z.Workdir, "草稿.md"), "还没写完")
	seen := d.item(t, z.ID)
	ctx, closed := context.WithCancel(context.Background())
	free := d.waits(t)
	first, err := d.m.CleanLater(ctx, "work", []protocol.CleanPick{{TaskID: x.ID}, {TaskID: y.ID}, {TaskID: "t_gone"}})
	if err != nil {
		t.Fatal(err)
	}
	closed()
	eventuallyTrue(t, "the first is begun", func() bool { return stepOf(t, d.job(t), x).State == protocol.CleanCleaning })
	if it := stepOf(t, d.job(t), y); it.State != protocol.CleanWaiting || it.Title != y.Title {
		t.Errorf("the second: %+v", it)
	}
	if b, err := d.m.Busy(context.Background()); err != nil || b != (protocol.UpdateBusy{}) {
		t.Errorf("%+v %v", b, err)
	}
	// An update that installs itself waits, but not for ever.
	if !d.m.Cleaning() {
		t.Error("it does not hold an update")
	}
	d.setNow(func() time.Time { return time.Now().Add(holdUpdate + time.Second) })
	if d.m.Cleaning() {
		t.Error("stuck, it still holds the update")
	}
	d.setNow(time.Now)
	// Said again, and one more: nothing is cleaned twice.
	more := d.begun(t, protocol.CleanPick{TaskID: x.ID}, protocol.CleanPick{TaskID: y.ID}, protocol.CleanPick{TaskID: z.ID, Lose: true, Seen: seen.Seen})
	if more.ID != first.ID || len(more.Items) != 4 {
		t.Errorf("a second job: %+v", more)
	}
	free()
	j := d.ended(t)
	for _, k := range []protocol.Task{x, y, z} {
		if it := stepOf(t, j, k); it.State != protocol.CleanCleaned || it.Bytes == 0 || it.Why != "" {
			t.Errorf("%+v", it)
		}
		if !d.gone(t, k) || !missing(k.Workdir) {
			t.Errorf("%s is still there", k.Title)
		}
	}
	if it := stepOf(t, j, protocol.Task{ID: "t_gone"}); it.State != protocol.CleanLeft || it.Why != leftGone {
		t.Errorf("%+v", it)
	}
	d.said(t, "你清理了 3 个已结束的任务，腾出约", "；1 个没清")
	if d.m.Cleaning() {
		t.Error("over, it still holds an update")
	}
	list, err := d.m.Cleanable(context.Background(), "work", false)
	if err != nil || len(list.Records) != 3 || list.Job == nil || list.Job.Ended != protocol.CleanEndDone {
		t.Errorf("%d records, job %+v, %v", len(list.Records), list.Job, err)
	}
	if again := d.begun(t, protocol.CleanPick{TaskID: x.ID}); again.ID == first.ID {
		t.Error("the next one goes on with the old job")
	}
	if it := stepOf(t, d.ended(t), x); it.State != protocol.CleanLeft {
		t.Errorf("cleaned twice: %+v", it)
	}
}

// It may take minutes until one has its turn. What came up since the click keeps it.
func TestWhatChangedBeforeItsTurnStays(t *testing.T) {
	d := newTidy(t)
	terms := &openTerminals{}
	d.opt.Terminals = terms
	d.restart(t)
	d.ignoring(t, "/local/")
	for name, change := range map[string]func(t *testing.T, x protocol.Task){
		"a new file":      func(t *testing.T, x protocol.Task) { putFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿") },
		"an ignored file": func(t *testing.T, x protocol.Task) { putFile(t, filepath.Join(x.Workdir, "local", "a.md"), "计划") },
		"a commit":        func(t *testing.T, x protocol.Task) { d.commit(t, x, x.Branch+"-more.txt") },
		"it went on and is done again": func(t *testing.T, x protocol.Task) {
			d.send(t, x.ID, "还有一件事")
			d.wait(t, x.ID, protocol.TaskIdle)
			d.settled(t, x.ID)
		},
		"it is at it": func(t *testing.T, x protocol.Task) {
			d.send(t, x.ID, "[[slow 1500]]")
			d.wait(t, x.ID, protocol.TaskRunning)
		},
		"pinned": func(t *testing.T, x protocol.Task) {
			if _, err := d.m.SetPinned(context.Background(), x.ID, true); err != nil {
				t.Fatal(err)
			}
		},
		"another commit, merged as well": func(t *testing.T, x protocol.Task) { d.commit(t, x, x.Branch+"-more.txt"); d.merge(t, x) },
		// The list cannot tell; whoever deletes it can.
		"a file of the same size and time": func(t *testing.T, x protocol.Task) {
			p := filepath.Join(x.Workdir, "local", "copy.md")
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, p, "乙")
			if err := os.Chtimes(p, fi.ModTime(), fi.ModTime()); err != nil {
				t.Fatal(err)
			}
		},
		"a terminal": func(t *testing.T, x protocol.Task) { terms.open.Store(x.ID, true) },
		"more would be lost than they saw": func(t *testing.T, x protocol.Task) {
			putFile(t, filepath.Join(x.Workdir, "careful.txt"), "写了更多")
		},
	} {
		t.Run(name, func(t *testing.T) {
			x := d.over(t, "x"+randHex(4))
			// The project's folder has the same, so that it is no loss.
			for _, dir := range []string{d.app, x.Workdir} {
				putFile(t, filepath.Join(dir, "local", "copy.md"), "甲")
			}
			p := protocol.CleanPick{TaskID: x.ID, Seen: d.item(t, x.ID).Seen}
			if strings.HasPrefix(name, "more") {
				putFile(t, filepath.Join(x.Workdir, "careful.txt"), "写了")
				p.Lose, p.Seen = true, d.item(t, x.ID).Seen
			}
			free := d.waits(t)
			d.begun(t, p)
			change(t, x)
			free()
			j := d.ended(t)
			if it := stepOf(t, j, x); it.State != protocol.CleanLeft || it.Why == "" {
				t.Errorf("%+v", it)
			}
			d.intact(t, name, x)
			d.wait(t, x.ID, protocol.TaskIdle)
		})
	}
}

// Clicked twice, on two devices, by an old window and by riftd itself, all at once.
func TestNothingIsCleanedTwice(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	var all []protocol.Task
	var picks []protocol.CleanPick
	for i := range 4 {
		x := d.over(t, "x"+string(rune('a'+i)))
		all, picks = append(all, x), append(picks, protocol.CleanPick{TaskID: x.ID})
	}
	d.setNow(func() time.Time { return time.Now().Add(1000 * time.Hour) })
	var wg sync.WaitGroup
	var done atomic.Int32
	for range 3 {
		wg.Go(func() {
			if _, err := d.m.CleanLater(context.Background(), "work", picks); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			got, err := d.m.Clean(context.Background(), "work", picks)
			if err != nil {
				t.Error(err)
			}
			for _, o := range got.Outcomes {
				if o.Done {
					done.Add(1)
				}
			}
		})
		wg.Go(func() { d.m.autoClean(context.Background()) })
	}
	wg.Wait()
	d.ended(t)
	eventuallyTrue(t, "all is deleted", func() bool { return len(d.m.cleans.read().Doing) == 0 })
	kept := d.m.cleans.read().Done
	for _, x := range all {
		n := 0
		for _, c := range kept {
			if c.TaskID == x.ID {
				n++
			}
		}
		if n != 1 || !d.gone(t, x) || !missing(x.Workdir) {
			t.Errorf("%s was cleaned %d times", x.Title, n)
		}
	}
	if int(done.Load()) > len(all) {
		t.Errorf("the windows were told of %d", done.Load())
	}
}

// What would lose something goes only by a word on that, also when the window sends along what it showed of it.
func TestWhatLosesSomethingNeedsAWordOnIt(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "x")
	putFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿")
	seen := d.item(t, x.ID).Seen
	d.begun(t, protocol.CleanPick{TaskID: x.ID, Seen: seen})
	if it := stepOf(t, d.ended(t), x); it.State != protocol.CleanLeft || !strings.Contains(it.Why, "draft.txt") {
		t.Errorf("%+v", it)
	}
	d.intact(t, "not agreed to", x)
	d.begun(t, protocol.CleanPick{TaskID: x.ID, Seen: seen, Lose: true})
	if it := stepOf(t, d.ended(t), x); it.State != protocol.CleanCleaned {
		t.Errorf("%+v", it)
	}
}

func TestStoppingLeavesWhatIsNotBegun(t *testing.T) {
	d := newTidy(t)
	x, y := d.over(t, "x"), d.over(t, "y")
	if j, err := d.m.StopCleaning("work"); err != nil || j != nil {
		t.Errorf("with nothing to stop: %+v %v", j, err)
	}
	free := d.waits(t)
	d.begun(t, protocol.CleanPick{TaskID: x.ID}, protocol.CleanPick{TaskID: y.ID})
	eventuallyTrue(t, "the first is begun", func() bool { return stepOf(t, d.job(t), x).State == protocol.CleanCleaning })
	if j, err := d.m.StopCleaning("work"); err != nil || j.Ended != "" || stepOf(t, *j, y).State != protocol.CleanUntouched {
		t.Errorf("%+v %v", j, err)
	}
	free()
	j := d.ended(t)
	if j.Ended != protocol.CleanEndStopped || stepOf(t, j, x).State != protocol.CleanCleaned || stepOf(t, j, y).Why != leftStopped {
		t.Errorf("%+v", j)
	}
	d.intact(t, "stopped before it", y)
	d.said(t, "你停下了清理：清了 1 个，腾出约", "；1 个没清")
	if d.begun(t, protocol.CleanPick{TaskID: y.ID}); stepOf(t, d.ended(t), y).State != protocol.CleanCleaned {
		t.Errorf("said again: %+v", d.job(t))
	}
}

// Whatever was not begun waits for the user; what was is there as a whole, or gone.
func TestARestartInTheMiddleOfCleaning(t *testing.T) {
	d := newTidy(t)
	x, y := d.over(t, "x"), d.over(t, "y")
	d.waits(t)
	d.begun(t, protocol.CleanPick{TaskID: x.ID}, protocol.CleanPick{TaskID: y.ID})
	eventuallyTrue(t, "the first is begun", func() bool { return stepOf(t, d.job(t), x).State == protocol.CleanCleaning })
	old := d.m
	stopped := make(chan struct{})
	go func() { old.Close(); close(stopped) }()
	eventuallyTrue(t, "it is on its way out", func() bool { return old.cloneCtx.Err() != nil })
	old.dirMu.Unlock()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("riftd does not stop while there is something to clean")
	}
	old.dirMu.Lock() // for the cleanup of the test
	if _, err := old.CleanLater(context.Background(), "work", []protocol.CleanPick{{TaskID: y.ID}}); !isUserError(err) {
		t.Errorf("begun on the way out: %v", err)
	}
	d.m = d.newManager(t)
	j := d.job(t)
	if j.Ended != protocol.CleanEndCut || stepOf(t, j, x).Why != leftBack || stepOf(t, j, y).Why != leftCut {
		t.Errorf("%+v", j)
	}
	d.said(t, "清到一半 Rift 重启了：清了 0 个；2 个没清")
	time.Sleep(300 * time.Millisecond)
	d.intact(t, "it was about to be cleaned", x)
	d.intact(t, "it had not had its turn", y)
}

func TestWhatWasBeingDeletedAsRiftStopped(t *testing.T) {
	for name, c := range map[string]struct {
		do   func(t *testing.T, d *tidy, c *cleaning)
		gone bool
	}{
		// Whatever was saved there just before nobody has seen.
		"moved and not looked at": {func(t *testing.T, d *tidy, c *cleaning) { c.Unsure = true }, false},
		"looked at":               {func(t *testing.T, d *tidy, c *cleaning) {}, true},
		"half deleted": {func(t *testing.T, d *tidy, c *cleaning) {
			d.m.unhook(context.Background(), c)
			c.Bytes = 1 << 20
			_ = os.Remove(filepath.Join(c.Aside, ".git"))
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			d := newTidy(t)
			x := d.over(t, "half")
			j, err := d.m.judge(context.Background(), x.ID, false)
			if err != nil {
				t.Fatal(err)
			}
			at := time.Now().UTC().Format(time.RFC3339)
			rec := cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_1", TaskID: x.ID, CategoryID: "work", Title: x.Title, Folder: x.Workdir, Branch: x.Branch, At: at, By: protocol.CleanedByUser},
				Aside: filepath.Join(filepath.Dir(x.Workdir), ".cleaning-1"), Tips: j.tips}
			if err := d.m.keepJob("work", protocol.CleanJob{ID: "job_1", At: at, Items: []protocol.CleanJobItem{{TaskID: x.ID, Title: x.Title, State: protocol.CleanCleaning}}}); err != nil {
				t.Fatal(err)
			}
			if err := d.m.cleans.begin(rec); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(rec.Folder, rec.Aside); err != nil {
				t.Fatal(err)
			}
			c.do(t, d, &rec)
			if err := d.m.cleans.note(rec); err != nil {
				t.Fatal(err)
			}
			d.restart(t)
			if !c.gone {
				d.intact(t, name, x)
				if it := stepOf(t, d.job(t), x); it.State != protocol.CleanLeft || it.Why != leftBack || len(d.m.cleans.read().Doing) != 0 {
					t.Errorf("%+v", it)
				}
				if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); !o.Done {
					t.Errorf("it cannot be cleaned any more: %+v", o)
				}
				return
			}
			eventuallyTrue(t, "it is deleted", func() bool { return len(d.m.cleans.read().Done) == 1 })
			if it := stepOf(t, d.job(t), x); it.State != protocol.CleanCleaned || it.Bytes == 0 || !missing(rec.Aside) || !d.gone(t, x) {
				t.Errorf("%+v", it)
			}
		})
	}
}

// Riftd looks after what is under way again and again, also while somebody deletes it.
func TestOnlyOneDeletesAFolder(t *testing.T) {
	d := newTidy(t)
	c := cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_1", TaskID: "t_x", CategoryID: "work"}, Aside: filepath.Join(t.TempDir(), ".cleaning-1"), Put: true}
	putFile(t, filepath.Join(c.Aside, "a.txt"), "a")
	if err := d.m.cleans.begin(c); err != nil {
		t.Fatal(err)
	}
	d.m.jobs.deleting.Store(c.ID, true)
	d.m.autoClean(context.Background())
	if missing(filepath.Join(c.Aside, "a.txt")) || len(d.m.cleans.read().Done) != 0 {
		t.Error("two delete the same folder")
	}
	d.m.jobs.deleting.Delete(c.ID)
	d.m.autoClean(context.Background())
	if !missing(c.Aside) || len(d.m.cleans.read().Done) != 1 {
		t.Error("it is not deleted")
	}
}

// One that cannot be put back is no reason to leave the others, or to say for ever that it is being cleaned.
func TestARestartWithOneThatCannotBePutBack(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	d := newTidy(t)
	x, y, z := d.over(t, "x"), d.over(t, "y"), d.over(t, "z")
	at := time.Now().UTC().Format(time.RFC3339)
	shut := filepath.Join(t.TempDir(), "shut")
	if err := os.Mkdir(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) })
	begin := func(task protocol.Task, aside string, unsure bool) {
		j, err := d.m.judge(context.Background(), task.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		c := cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_" + task.Branch, TaskID: task.ID, CategoryID: "work", Title: task.Title, Folder: task.Workdir, Branch: task.Branch, At: at, By: protocol.CleanedByUser},
			Aside: aside, Tips: j.tips, Unsure: unsure}
		if err := d.m.cleans.begin(c); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(c.Folder, c.Aside); err != nil {
			t.Fatal(err)
		}
	}
	begin(x, filepath.Join(shut, ".cleaning-x"), true)
	begin(y, filepath.Join(filepath.Dir(y.Workdir), ".cleaning-y"), false)
	if err := d.m.keepJob("work", protocol.CleanJob{ID: "job_1", At: at, Items: []protocol.CleanJobItem{
		{TaskID: x.ID, Title: x.Title, State: protocol.CleanCleaning}, {TaskID: y.ID, Title: y.Title, State: protocol.CleanCleaning}, {TaskID: z.ID, Title: z.Title, State: protocol.CleanWaiting}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shut, 0o500); err != nil {
		t.Fatal(err)
	}
	d.restart(t)
	j := d.job(t)
	if it := stepOf(t, j, x); j.Ended != protocol.CleanEndCut || it.State != protocol.CleanLeft || !strings.Contains(it.Why, "没能放回原来的位置") {
		t.Errorf("what cannot be put back: %q %+v", j.Ended, it)
	}
	if it := stepOf(t, j, y); it.State != protocol.CleanCleaned || !d.gone(t, y) {
		t.Errorf("the one after it: %+v", it)
	}
	if it := stepOf(t, j, z); it.State != protocol.CleanUntouched {
		t.Errorf("the one that waited: %+v", it)
	}
	if missing(filepath.Join(shut, ".cleaning-x", "x.txt")) {
		t.Error("its files are gone")
	}
	// The window can be used, but not for the one whose folder is somewhere else.
	if it := d.item(t, x.ID); it.State != protocol.CleanBusy {
		t.Errorf("%+v", it)
	}
	d.begun(t, protocol.CleanPick{TaskID: x.ID}, protocol.CleanPick{TaskID: z.ID})
	j = d.ended(t)
	if stepOf(t, j, x).State != protocol.CleanLeft || stepOf(t, j, z).State != protocol.CleanCleaned {
		t.Errorf("%+v", j)
	}
	if err := os.Chmod(shut, 0o700); err != nil {
		t.Fatal(err)
	}
	d.m.autoClean(context.Background())
	d.intact(t, "put back later", x)
	if d.begun(t, protocol.CleanPick{TaskID: x.ID}); stepOf(t, d.ended(t), x).State != protocol.CleanCleaned {
		t.Errorf("%+v", d.job(t))
	}
}

// The disk may be full just as it ends, or riftd may not have come to write down how it did.
func TestAJobNobodyIsAtHasEnded(t *testing.T) {
	d := newTidy(t)
	x, y := d.over(t, "x"), d.over(t, "y")
	path := func(p string) (was string) {
		d.m.cleans.mu.Lock()
		defer d.m.cleans.mu.Unlock()
		was, d.m.cleans.path = d.m.cleans.path, p
		return was
	}
	free := d.waits(t)
	d.begun(t, protocol.CleanPick{TaskID: x.ID})
	eventuallyTrue(t, "it is begun", func() bool { return stepOf(t, d.job(t), x).State == protocol.CleanCleaning })
	was := path(filepath.Join(t.TempDir(), "no", "such", "folder"))
	free()
	j := d.ended(t)
	if it := stepOf(t, j, x); it.State != protocol.CleanLeft || it.Why == "" {
		t.Errorf("%+v", it)
	}
	d.intact(t, "nothing could be written down", x)
	path(was)
	if d.begun(t, protocol.CleanPick{TaskID: x.ID}); stepOf(t, d.ended(t), x).State != protocol.CleanCleaned {
		t.Errorf("said again: %+v", d.job(t))
	}

	if err := d.m.keepJob("work", protocol.CleanJob{ID: "job_lost", At: time.Now().UTC().Format(time.RFC3339), Items: []protocol.CleanJobItem{{TaskID: y.ID, Title: y.Title, State: protocol.CleanWaiting}}}); err != nil {
		t.Fatal(err)
	}
	stopped, err := d.m.StopCleaning("work")
	if err != nil {
		t.Fatal(err)
	}
	list, err := d.m.Cleanable(context.Background(), "work", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range []protocol.CleanJob{d.job(t), *stopped, *list.Job} {
		if j.ID != "job_lost" || j.Ended != protocol.CleanEndCut || stepOf(t, j, y).State != protocol.CleanUntouched {
			t.Errorf("%+v", j)
		}
	}
	if d.begun(t, protocol.CleanPick{TaskID: y.ID}); stepOf(t, d.ended(t), y).State != protocol.CleanCleaned {
		t.Errorf("%+v", d.job(t))
	}
}

func TestDeletingStopsInBetweenAndGoesOn(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	for _, f := range []string{"a/b/c/d/e/f.txt", "a/node_modules/p/index.js", "z.txt"} {
		putFile(t, filepath.Join(dir, f), f)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "a", "link")); err != nil {
		t.Fatal(err)
	}
	over, cancel := context.WithCancel(context.Background())
	cancel()
	if err := removeTree(over, dir); err == nil || missing(filepath.Join(dir, "z.txt")) {
		t.Errorf("on the way out: %v", err)
	}
	if err := os.Chmod(filepath.Join(dir, "a", "b", "c"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := removeTree(context.Background(), dir); err != nil || !missing(dir) {
		t.Errorf("%v", err)
	}
}

// Something else took its place, and nothing of it is left behind: that is for the user to clean without another thought,
// and only for them (decision 0289).
func TestReplacedWorkThatLeftNothing(t *testing.T) {
	d := newTidy(t)
	d.ignoring(t, "/local/")
	d.turnOn(t)
	ctx := context.Background()
	replaced := func(t *testing.T, x protocol.Task) {
		t.Helper()
		if _, err := d.st.ChangeTodo(ctx, d.thing(t, x.ID).ID, 0, func(t *protocol.Todo) error {
			t.State, t.Ready, t.ReplacedBy = protocol.TodoDropped, "", &protocol.TodoRef{ID: "todo_new", Title: "0.1.9 发布"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		do   func(t *testing.T, x protocol.Task)
		want protocol.CleanState
	}{
		"nothing":    {func(t *testing.T, x protocol.Task) { d.merge(t, x) }, protocol.CleanOpen},
		"not merged": {func(t *testing.T, x protocol.Task) {}, protocol.CleanCareful},
		"a file": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			putFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿")
		}, protocol.CleanCareful},
		"an ignored file": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			putFile(t, filepath.Join(x.Workdir, "local", "a.md"), "计划")
		}, protocol.CleanCareful},
		"changes put aside": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			putFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿")
			d.git(t, x.Workdir, "stash", "push", "-q", "-u")
		}, protocol.CleanCareful},
		"what cannot be told": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			d.git(t, d.app, "worktree", "lock", x.Workdir)
		}, protocol.CleanCareful},
		"only the same changes": {func(t *testing.T, x protocol.Task) { d.squash(t, x); d.more(t, 0, true) }, protocol.CleanOpen},
		// By a rule from before it was done, nothing else speaks against it.
		"only the same changes, as the rule has it": {func(t *testing.T, x protocol.Task) {
			d.more(t, 0, true)
			d.send(t, x.ID, "还有一件事")
			d.wait(t, x.ID, protocol.TaskIdle)
			d.settled(t, x.ID)
			d.squash(t, x)
		}, protocol.CleanOpen},
		"it was stopped halfway": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			d.lockTask(t, x.ID, func(x *task) { x.t.Status = protocol.TaskInterrupted })
		}, protocol.CleanOpen},
		"it broke down": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			d.lockTask(t, x.ID, func(x *task) { x.t.Status = protocol.TaskError })
		}, protocol.CleanOpen},
		"pinned": {func(t *testing.T, x protocol.Task) {
			d.merge(t, x)
			if _, err := d.m.SetPinned(ctx, x.ID, true); err != nil {
				t.Fatal(err)
			}
		}, protocol.CleanOpen},
	} {
		t.Run(name, func(t *testing.T) {
			defer d.more(t, 0, false)
			x := d.give(t, "x"+randHex(4), "改")
			d.commit(t, x, x.Branch+".txt")
			c.do(t, x)
			replaced(t, x)
			it := d.item(t, x.ID)
			if it.State != c.want || it.LeftNothing != (name == "nothing") || !strings.Contains(strings.Join(it.Why, ""), "这件事由「0.1.9 发布」取代了") {
				t.Errorf("%+v", it)
			}
			if live := d.looked(t, x.ID, 0); live.State != it.State || live.LeftNothing != it.LeftNothing || !slices.Equal(live.Why, it.Why) {
				t.Errorf("in the window: %+v", live)
			}
			// Neither riftd nor a boss goes by that.
			d.later(1000 * time.Hour)
			d.setNow(time.Now)
			d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true, TaskIDs: []string{x.ID}})
			d.intact(t, name, x)
			d.lockTask(t, x.ID, func(x *task) { x.t.Status = protocol.TaskIdle })
			if name == "nothing" {
				if d.begun(t, protocol.CleanPick{TaskID: x.ID}); stepOf(t, d.ended(t), x).State != protocol.CleanCleaned {
					t.Errorf("%+v", d.job(t))
				}
			}
		})
	}
	// One that worked right in the project's folder left nothing one could tell apart.
	x := d.give(t, "", "[[edit direct.go package x]]")
	d.lockTask(t, x.ID, func(*task) {})
	if j, err := d.m.judge(ctx, x.ID, false); err != nil || j.leftNothing() {
		t.Errorf("%+v %v", j, err)
	}
}

// The boss is on one device, and what is cleaned on another: its conversation tells of it.
func TestTheBossHearsWhatWasCleanedElsewhere(t *testing.T) {
	l := one(t, "desk", "box")
	for _, b := range l.devs {
		gitRepo(t, b.app)
	}
	t.Setenv("HOME", l.devs["desk"].opt.DataDir)
	ctx := context.Background()
	give := func() protocol.Task {
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Project: "app", Device: "box", Text: "查一下", OffBoard: true}); err != nil {
			t.Fatal(err)
		}
		x := l.children("box", "desk")[0]
		l.devs["box"].wait(t, x.ID, protocol.TaskIdle)
		eventuallyTrue(t, "it is told", func() bool {
			owed, err := l.devs["box"].st.Owed(ctx)
			return err == nil && len(owed) == 0
		})
		return x
	}
	lines := func() (out []string) {
		evs, err := l.devs["desk"].st.Events(ctx, l.devs["desk"].boss.ID, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range evs {
			if e.CleanJob != "" {
				out = append(out, e.Text)
			}
		}
		return out
	}
	b := l.devs["box"]
	clean := func(x protocol.Task) {
		if _, err := b.m.CleanLater(ctx, "work", []protocol.CleanPick{{TaskID: x.ID}}); err != nil {
			t.Fatal(err)
		}
		eventuallyTrue(t, "it is cleaned", func() bool { j, err := b.m.CleanJob("work"); return err == nil && j.Ended != "" })
		if !l.archived("box", x.ID) {
			t.Error("it was not cleaned")
		}
	}
	clean(give())
	eventuallyTrue(t, "the boss's conversation tells of it", func() bool { return len(lines()) == 1 })
	if got := lines()[0]; got != "你在「box」上清理了 1 个已结束的任务" {
		t.Errorf("%q", got)
	}
	// One that is away or knows nothing of that does not keep anything from being cleaned.
	x := give()
	l.set(l.off, "desk", true)
	clean(x)
	time.Sleep(100 * time.Millisecond)
	if n := len(lines()); n != 1 {
		t.Errorf("%d lines", n)
	}
}
