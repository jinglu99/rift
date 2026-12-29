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

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

// reap ends the process of a task at rest, as happens after a while without a message.
func (d *tidy) reap(t *testing.T, id string) {
	t.Helper()
	x, err := d.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	x.mu.Lock()
	sess := x.sess
	x.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
	d.waitReaped(t, id)
}

// cleanWhile cleans x, with something happening right after it was found that nothing speaks against that.
func (d *tidy) cleanWhile(t *testing.T, x protocol.Task, by protocol.CleanedBy, do func()) protocol.CleanOutcome {
	t.Helper()
	d.reap(t, x.ID)
	let := false
	out := d.m.cleanOne(context.Background(), "work", x.ID, by, false, func(j judged, c protocol.Category) string {
		why := j.busy
		if by != protocol.CleanedByUser {
			why = d.m.keeps(j, c, by)
		}
		if why == "" && !let {
			let = true
			do()
		}
		return why
	})
	if !let {
		t.Fatalf("it was never let go: %+v", out)
	}
	return out
}

type openTerminals struct{ open sync.Map }

func (o *openTerminals) Open(task string) bool { _, ok := o.open.Load(task); return ok }
func (o *openTerminals) CloseTask(task string) { o.open.Delete(task) }

// The look at a folder takes a while. What comes up in the meantime keeps the task all the same, also where it leaves no
// event in its conversation.
func TestWhatComesUpWhileLookingKeepsTheTask(t *testing.T) {
	d := newTidy(t)
	terms := &openTerminals{}
	d.opt.Terminals = terms
	d.restart(t)
	ctx := context.Background()
	check := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, do := range map[string]func(t *testing.T, x protocol.Task){
		"nothing": nil,
		"pinned": func(t *testing.T, x protocol.Task) {
			_, err := d.m.SetPinned(ctx, x.ID, true)
			check(t, err)
		},
		"queued": func(t *testing.T, x protocol.Task) {
			_, err := d.st.Enqueue(ctx, x.ID, "q_"+x.ID, "还有一件事")
			check(t, err)
		},
		"told of others' work": func(t *testing.T, x protocol.Task) {
			_, err := d.st.Take(ctx, "r_"+x.ID, x.ID, protocol.MessageFrom{TaskID: "far_" + x.ID, DeviceID: "d_box", Title: "帮手", Kind: protocol.MessageDone}, "好了")
			check(t, err)
		},
		"not begun": func(t *testing.T, x protocol.Task) {
			d.lockTask(t, x.ID, func(x *task) { x.firstPending = true })
		},
		"a command in the background": func(t *testing.T, x protocol.Task) {
			d.lockTask(t, x.ID, func(x *task) { x.step("tool_late").background = true })
		},
		"about to go on": func(t *testing.T, x protocol.Task) {
			d.lockTask(t, x.ID, func(x *task) { x.t.CutOff = &protocol.CutOff{ID: "cut_late", Going: true} })
		},
		"a terminal": func(t *testing.T, x protocol.Task) { terms.open.Store(x.ID, true) },
		"brought back before": func(t *testing.T, x protocol.Task) {
			check(t, d.m.cleans.back(x.ID))
		},
		"a helper": func(t *testing.T, x protocol.Task) {
			h := d.begin(t, protocol.PermissionAuto, "[[slow 3000]]", lineage{parent: x.ID})
			d.wait(t, h.ID, protocol.TaskRunning)
		},
	} {
		// By a boss it goes by the same rules as by riftd, but for the time that has to pass.
		for _, by := range []protocol.CleanedBy{protocol.CleanedByBoss, protocol.CleanedByUser} {
			if name == "a terminal" && by == protocol.CleanedByUser {
				continue // closed with it, as they asked for
			}
			t.Run(name+" by "+string(by), func(t *testing.T) {
				x := d.over(t, "x"+randHex(4))
				o := d.cleanWhile(t, x, by, func() {
					if do != nil {
						do(t, x)
					}
				})
				if do == nil {
					if !o.Done || !d.gone(t, x) {
						t.Fatalf("not cleaned: %+v", o)
					}
					return
				}
				if o.Done || o.Why == "" {
					t.Errorf("%+v", o)
				}
				d.intact(t, name, x)
			})
		}
	}
}

// Two tasks work in one folder, and one is in the archive while the other is cleaned.
func TestAFolderSomeoneElseTookUpStays(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	both := func(branch string) (x, other protocol.Task) {
		x = d.over(t, branch)
		other = d.fork(t, x.ID, d.turnEnds(t, x.ID)[0])
		if other.Workdir != x.Workdir {
			t.Fatalf("not in the same folder: %+v", other)
		}
		if it := d.item(t, x.ID); it.State != protocol.CleanBusy {
			t.Fatalf("while the other works there: %+v", it)
		}
		if _, err := d.m.SetArchived(ctx, other.ID, true, false); err != nil {
			t.Fatal(err)
		}
		return x, other
	}
	t.Run("seen before it is deleted", func(t *testing.T) {
		x, other := both("one")
		o := d.cleanWhile(t, x, protocol.CleanedByUser, func() {
			d.lockTask(t, other.ID, func(o *task) { o.t.Archived = false })
		})
		if o.Done || !strings.Contains(o.Why, "还有 1 个任务在用") {
			t.Errorf("%+v", o)
		}
		d.intact(t, "in use", x)
	})
	t.Run("the archive waits its turn", func(t *testing.T) {
		x, other := both("two")
		back := make(chan error, 1)
		during := false
		o := d.cleanWhile(t, x, protocol.CleanedByUser, func() {
			go func() {
				_, err := d.m.SetArchived(ctx, other.ID, false, false)
				back <- err
			}()
			select {
			case err := <-back:
				during = true
				back <- err
			case <-time.After(300 * time.Millisecond):
			}
		})
		if err := <-back; err != nil {
			t.Fatal(err)
		}
		if during {
			t.Error("a task came out of the archive while its folder was about to be deleted")
		}
		if !o.Done {
			t.Errorf("%+v", o)
		}
	})
}

// slowEnd runs a hook as a process is being ended.
type slowEnd struct {
	agent.Adapter
	mu  sync.Mutex
	end func()
}

type slowlyEnded struct {
	agent.Session
	a     *slowEnd
	ended atomic.Bool
}

// Send fails like that of a process whose input is closed already.
func (s *slowlyEnded) Send(ctx context.Context, in agent.UserInput) error {
	if s.ended.Load() {
		return agent.ErrClosed
	}
	return s.Session.Send(ctx, in)
}

func (a *slowEnd) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	s, err := a.Adapter.Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	return &slowlyEnded{Session: s, a: a}, nil
}

func (s *slowlyEnded) Close() error {
	s.a.mu.Lock()
	end := s.a.end
	s.a.end = nil
	s.a.mu.Unlock()
	if end != nil {
		s.ended.Store(true)
		end()
	}
	return s.Session.Close()
}

func TestAMessageWhileTheProcessEndsIsAnswered(t *testing.T) {
	d := newTidy(t)
	a := &slowEnd{Adapter: d.opt.Adapters[0]}
	d.opt.Adapters = []agent.Adapter{a}
	d.restart(t)
	for _, by := range []protocol.CleanedBy{protocol.CleanedByBoss, protocol.CleanedByUser} {
		x := d.over(t, "x"+string(by))
		sent := false
		a.mu.Lock()
		a.end = func() {
			sent = true
			d.send(t, x.ID, "等等，还有一件事")
		}
		a.mu.Unlock()
		d.lockBoss(t, func(x *task) { x.byOthers = false })
		var o protocol.CleanOutcome
		if by == protocol.CleanedByUser {
			o = d.clean(t, protocol.CleanPick{TaskID: x.ID})
		} else {
			d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true, TaskIDs: []string{x.ID}})
		}
		if !sent {
			t.Fatal("its process was not ended")
		}
		if o.Done {
			t.Errorf("by %s: cleaned with a message just sent", by)
		}
		d.intact(t, "by "+string(by), x)
		eventuallyTrue(t, "it is at rest", func() bool { s := d.is(t, x.ID); return s != protocol.TaskRunning && s != protocol.TaskWaiting })
		if s := d.is(t, x.ID); s != protocol.TaskIdle {
			t.Errorf("by %s: it is %s", by, s)
		}
		if got := d.lastReply(t, x.ID); !strings.Contains(got, "还有一件事") {
			t.Errorf("by %s: the message was lost, the last answer is %q", by, got)
		}
	}
}

// A process closed for being idle is off its task before it has ended.
func TestWhatAnIdleProcessDoesAsItEndsCounts(t *testing.T) {
	d := newTidy(t)
	a := &slowEnd{Adapter: d.opt.Adapters[0]}
	d.opt.Adapters = []agent.Adapter{a}
	d.restart(t)
	x := d.over(t, "x")
	ending, let := make(chan struct{}), make(chan struct{})
	free := sync.OnceFunc(func() { close(let) })
	t.Cleanup(free)
	a.mu.Lock()
	a.end = func() {
		close(ending)
		<-let
		_ = os.WriteFile(filepath.Join(x.Workdir, "late.txt"), []byte("late"), 0o600)
	}
	a.mu.Unlock()
	d.lockTask(t, x.ID, func(x *task) { x.idle.Reset(0) })
	<-ending
	o := d.m.cleanOne(context.Background(), "work", x.ID, protocol.CleanedByBoss, false, func(j judged, c protocol.Category) string {
		why := d.m.keeps(j, c, protocol.CleanedByBoss)
		if why == "" {
			free()
		}
		return why
	})
	if o.Done || o.Why == "" {
		t.Errorf("cleaned with a file just written: %+v", o)
	}
	d.intact(t, "written to as it ended", x)
}

func TestHelpersStillAtItKeepTheTask(t *testing.T) {
	d := newTidy(t)
	x, h := d.over(t, "x"), d.in(t, d.app, "hi")
	d.lockTask(t, h.ID, func(h *task) { h.kin.parent = x.ID })
	if it := d.item(t, x.ID); it.State != protocol.CleanReady {
		t.Fatalf("with its helper at rest: %+v", it)
	}
	byTheRules := func() protocol.CleanOutcome {
		return d.m.cleanOne(context.Background(), "work", x.ID, protocol.CleanedByBoss, false, func(j judged, c protocol.Category) string { return d.m.keeps(j, c, protocol.CleanedByBoss) })
	}
	for name, c := range map[string]struct{ do, undo func(*task) }{
		"a command in the background": {func(h *task) { h.step("tool_1").background = true }, func(h *task) { delete(h.steps, "tool_1") }},
		"about to go on":              {func(h *task) { h.t.CutOff = &protocol.CutOff{ID: "cut_1", Going: true} }, func(h *task) { h.t.CutOff = nil }},
	} {
		d.lockTask(t, h.ID, c.do)
		if it := d.item(t, x.ID); it.State != protocol.CleanBusy || !slices.Contains(it.Why, "它派出的帮手还在做") {
			t.Errorf("%s: %+v", name, it)
		}
		if o := byTheRules(); o.Done {
			t.Errorf("%s: %+v", name, o)
		}
		d.intact(t, name, x)
		d.lockTask(t, h.ID, c.undo)
	}

	if err := d.st.PutAway(context.Background(), store.Away{TaskID: "t_far", ParentID: x.ID, DeviceID: "d_box", Title: "帮手"}); err != nil {
		t.Fatal(err)
	}
	if it := d.item(t, x.ID); it.State != protocol.CleanOpen || !strings.Contains(strings.Join(it.Why, ""), "帮手还没说做完") {
		t.Errorf("on another device: %+v", it)
	}
	if o := byTheRules(); o.Done {
		t.Errorf("on another device: %+v", o)
	}
	d.intact(t, "on another device", x)
	// Word of it may never come: the user can clean all the same.
	if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); !o.Done {
		t.Errorf("by the user: %+v", o)
	}
}

// What stopped halfway while riftd ran on is finished with all that belongs to it, not only the files.
func TestCleaningIsFinishedWithoutARestart(t *testing.T) {
	begin := func(t *testing.T, d *tidy, x protocol.Task) cleaning {
		t.Helper()
		j, err := d.m.judge(context.Background(), x.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		c := cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_1", TaskID: x.ID, CategoryID: "work", Title: x.Title, Folder: x.Workdir, Branch: x.Branch, At: time.Now().UTC().Format(time.RFC3339)},
			Aside: filepath.Join(filepath.Dir(x.Workdir), ".cleaning-1"), Tips: j.tips}
		if err := d.m.cleans.begin(c); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(c.Folder, c.Aside); err != nil {
			t.Fatal(err)
		}
		return c
	}
	t.Run("it goes to the archive too", func(t *testing.T) {
		d := newTidy(t)
		x := d.over(t, "half")
		d.reap(t, x.ID)
		c := begin(t, d, x)
		d.m.autoClean(context.Background())
		if !d.gone(t, x) || hasBranch(t, d.app, "half") || registered(t, d.app, x.Workdir) || !missing(c.Aside) || len(d.m.cleans.read().Done) != 1 {
			t.Fatalf("in the archive: %v; still to do: %+v", d.gone(t, x), d.m.cleans.read().Doing)
		}
		if _, err := d.m.Restore(context.Background(), "work", c.ID); err != nil {
			t.Fatal(err)
		}
		d.intact(t, "brought back", x)
	})
	t.Run("not while it is at work", func(t *testing.T) {
		d := newTidy(t)
		x := d.over(t, "busy")
		c := begin(t, d, x)
		d.lockTask(t, x.ID, func(x *task) { x.t.Status = protocol.TaskRunning })
		d.m.autoClean(context.Background())
		if d.gone(t, x) || missing(c.Aside) {
			t.Error("put away while it was at work")
		}
		d.lockTask(t, x.ID, func(x *task) { x.t.Status = protocol.TaskIdle })
	})
	t.Run("what came out of the archive since stays out", func(t *testing.T) {
		d := newTidy(t)
		x := d.over(t, "out")
		c := begin(t, d, x)
		d.m.unhook(context.Background(), &c)
		d.m.notePut(&c)
		d.m.autoClean(context.Background())
		if d.gone(t, x) || !missing(c.Aside) {
			t.Errorf("in the archive again: %v", d.gone(t, x))
		}
	})
}

// group makes the boss look after a group of two repositories and gives out one task in both.
func (d *tidy) group(t *testing.T) (dir string, x protocol.Task) {
	t.Helper()
	ctx := context.Background()
	dir = filepath.Join(filepath.Dir(d.app), "group")
	for _, r := range []string{"web", "api"} {
		gitRepo(t, filepath.Join(dir, r))
	}
	if _, err := d.wd.Add(dir); err != nil {
		t.Fatal(err)
	}
	if err := d.wd.MarkMultiRepo(dir, ""); err != nil {
		t.Fatal(err)
	}
	p, _ := d.wd.ProjectFor(dir)
	if _, err := d.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Projects: &[]string{d.app, p.Path}}); err != nil {
		t.Fatal(err)
	}
	before, _ := d.m.Tasks(ctx)
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: p.Path, Branch: "both", Text: "两个一起"})
	x = d.newest(t, before)
	d.right(t, x)
	return dir, x
}

// One repository that cannot be brought back must not leave the folder of the others in the way of the next try.
func TestBringingBackAGroupCanBeTriedAgain(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	dir, x := d.group(t)
	api := filepath.Join(dir, "api")
	for _, r := range []string{"web", "api"} {
		at := filepath.Join(x.Workdir, r)
		writeFile(t, filepath.Join(at, "new.txt"), r)
		d.git(t, at, "add", "-A")
		d.git(t, at, "commit", "-qm", "没合的")
	}
	// The part of api went before; its branch is still there.
	d.git(t, api, "worktree", "remove", "--force", filepath.Join(x.Workdir, "api"))
	if o := d.clean(t, protocol.CleanPick{TaskID: x.ID, Lose: true, Seen: d.item(t, x.ID).Seen, DropBranch: true}); !o.Done || hasBranch(t, api, "both") {
		t.Fatalf("%+v", o)
	}
	record := d.record(t, x).ID
	try := func(name string) {
		t.Helper()
		if _, err := d.m.Restore(ctx, "work", record); err == nil {
			t.Fatalf("%s: brought back", name)
		}
		if !missing(x.Workdir) || !d.gone(t, x) {
			t.Errorf("%s: something of it is left", name)
		}
	}
	d.git(t, api, "branch", "both", "main")
	try("the name is taken in the second one")
	d.git(t, api, "branch", "-qD", "both")
	if err := os.Rename(api, api+"-away"); err != nil {
		t.Fatal(err)
	}
	try("the second one is not there")
	if err := os.Rename(api+"-away", api); err != nil {
		t.Fatal(err)
	}
	if _, err := d.m.Restore(ctx, "work", record); err != nil {
		t.Fatal(err)
	}
	if d.gone(t, x) || readFile(t, filepath.Join(x.Workdir, "web", "new.txt")) != "web" || !hasBranch(t, api, "both") {
		t.Error("not all of it came back")
	}
}

// A boss that may not clean here without the user does not have other devices do it, which may not know that yet.
func TestWhatIsRefusedHereIsNotAskedOfOthers(t *testing.T) {
	l := one(t, "desk", "box")
	desk, box := l.devs["desk"], l.devs["box"]
	// The boss that is told finds its conversation.
	t.Setenv("HOME", desk.opt.DataDir)
	box.turnOn(t)
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Project: "app", Device: "box", Text: "查一下", OffBoard: true}); err != nil {
		t.Fatal(err)
	}
	x := l.children("box", "desk")[0]
	box.wait(t, x.ID, protocol.TaskIdle)
	eventuallyTrue(t, "it is told", func() bool {
		owed, err := box.st.Owed(context.Background())
		return err == nil && len(owed) == 0
	})
	desk.wait(t, desk.boss.ID, protocol.TaskIdle)
	box.setNow(func() time.Time { return time.Now().Add(48 * time.Hour) })
	if c, _ := desk.cats.Get("work"); c.Clean.On {
		t.Fatal("desk knows of it")
	}
	desk.lockBoss(t, func(x *task) { x.byOthers = true })
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true})
	if !isUserError(err) || !strings.Contains(err.Error(), "现在不能清") {
		t.Errorf("%q %v", out, err)
	}
	if l.archived("box", x.ID) {
		t.Error("cleaned on the other device all the same")
	}
}

// Another program may save something in the folder right after it was looked into.
func TestWhatIsSavedAfterTheLookIsKept(t *testing.T) {
	for _, by := range []protocol.CleanedBy{protocol.CleanedByBoss, protocol.CleanedByUser} {
		d := newTidy(t)
		x := d.over(t, "a/late")
		late := filepath.Join(x.Workdir, "deep", "late.txt")
		out := d.cleanWhile(t, x, by, func() {
			if err := os.Mkdir(filepath.Dir(late), 0o700); err != nil {
				t.Fatal(err)
			}
			writeFile(t, late, "刚写的")
		})
		if out.Done || !strings.Contains(out.Why, "又有了动静") {
			t.Fatalf("%s: %+v", by, out)
		}
		d.intact(t, "something was just saved in it", x)
		if b, err := os.ReadFile(late); err != nil || string(b) != "刚写的" {
			t.Errorf("%s: %q %v", by, b, err)
		}
		if n := len(d.m.cleans.read().Doing); n != 0 {
			t.Errorf("%s: %d still under way", by, n)
		}
		// Without it there is nothing against cleaning.
		if err := os.RemoveAll(filepath.Dir(late)); err != nil {
			t.Fatal(err)
		}
		if out := d.m.cleanOne(context.Background(), "work", x.ID, by, false, func(judged, protocol.Category) string { return "" }); !out.Done {
			t.Errorf("%s: %+v", by, out)
		}
	}
}
