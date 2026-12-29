package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

const day = 24 * time.Hour

func (d *tidy) more(t *testing.T, idle int, match bool) {
	t.Helper()
	if _, err := d.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{CleanMore: &protocol.CleanMoreChange{IdleHours: &idle, Match: &match}}); err != nil {
		t.Fatal(err)
	}
}

// ready is a task that is done and merged and waits for the user's yes.
func (d *tidy) ready(t *testing.T, branch string) protocol.Task {
	t.Helper()
	x := d.give(t, branch, "改 "+branch)
	d.commit(t, x, strings.ReplaceAll(branch, "/", "-")+".txt")
	d.merge(t, x)
	return x
}

// squashed is a task the user said yes to and that is in the main branch as another commit.
func (d *tidy) squashed(t *testing.T, branch string) protocol.Task {
	t.Helper()
	x := d.give(t, branch, "压 "+branch)
	d.commit(t, x, branch+"-1.txt")
	d.commit(t, x, branch+"-2.txt")
	d.squash(t, x)
	d.right(t, x)
	return x
}

func (d *tidy) squash(t *testing.T, x protocol.Task) {
	t.Helper()
	d.git(t, d.app, "merge", "-q", "--squash", x.Branch)
	d.git(t, d.app, "commit", "-qm", "合成一个："+x.Branch)
}

func (d *tidy) record(t *testing.T, x protocol.Task) protocol.CleanRecord {
	t.Helper()
	list, err := d.m.Cleanable(context.Background(), "work", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list.Records {
		if r.TaskID == x.ID {
			return r
		}
	}
	t.Fatalf("no record of %s: %+v", x.ID, list.Records)
	return protocol.CleanRecord{}
}

func (d *tidy) clean(t *testing.T, p protocol.CleanPick) protocol.CleanOutcome {
	t.Helper()
	got, err := d.m.Clean(context.Background(), "work", []protocol.CleanPick{p})
	if err != nil || len(got.Outcomes) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	return got.Outcomes[0]
}

func (d *tidy) kept(t *testing.T) string {
	t.Helper()
	return d.git(t, d.app, "for-each-ref", "--format=%(objectname)", "refs/rift/cleaned")
}

func (d *tidy) tip(t *testing.T, branch string) string {
	t.Helper()
	return d.git(t, d.app, "rev-parse", "refs/heads/"+branch)
}

func TestIdleTasksWaitForTheUserUnlessTheySaidOtherwise(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	before := d.ready(t, "before")
	if it := d.item(t, before.ID); !it.Idle || it.AutoAt != "" || it.State != protocol.CleanOpen {
		t.Fatalf("by default: %+v", it)
	}
	d.later(300 * day)
	d.intact(t, "by default", before)

	d.more(t, 7*24, false)
	idle, pinned, unmerged := d.ready(t, "idle"), d.ready(t, "pinned"), d.give(t, "unmerged", "没合")
	d.commit(t, unmerged, "unmerged.txt")
	dirty, looked := d.ready(t, "dirty"), d.give(t, "looked", "只看看")
	writeFile(t, filepath.Join(dirty.Workdir, "draft.txt"), "草稿")
	if _, err := d.m.SetPinned(context.Background(), pinned.ID, true); err != nil {
		t.Fatal(err)
	}
	d.setNow(time.Now)
	at, err := time.Parse(time.RFC3339, d.item(t, idle.ID).AutoAt)
	if left := time.Until(at); err != nil || left < 7*day-time.Hour || left > 7*day {
		t.Errorf("it is to be cleaned at %v: %v", at, err)
	}
	for name, x := range map[string]protocol.Task{"from before": before, "pinned": pinned, "unmerged": unmerged, "dirty": dirty, "without a commit": looked} {
		if it := d.item(t, x.ID); it.AutoAt != "" {
			t.Errorf("%s: says %+v", name, it)
		}
	}
	d.later(6 * day)
	d.intact(t, "six days later", idle)
	d.later(8 * day)
	if !d.gone(t, idle) {
		t.Error("eight days later it is still there")
	}
	d.later(300 * day)
	for name, x := range map[string]protocol.Task{"from before": before, "pinned": pinned, "unmerged": unmerged, "dirty": dirty, "without a commit": looked} {
		d.intact(t, name, x)
	}
	if r := d.record(t, idle); !r.Idle || r.Matched || r.KeptUntil != "" {
		t.Errorf("%+v", r)
	}

	// The board has it wait all the same, and from there it goes on where it was.
	todos, _ := d.st.TodosOf(context.Background(), idle.ID)
	if len(todos) != 1 || todos[0].State != protocol.TodoDoing || todos[0].Ready == "" {
		t.Fatalf("%+v", todos)
	}
	if _, err := d.m.TodoBack(context.Background(), todos[0].ID, "还差一点"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, idle.ID, protocol.TaskIdle)
	d.intact(t, "sent back", idle)
}

// Only a rule that lets more go begins anew: what the user left alone then is never taken after all.
func TestChangingTheRulesNeverReachesBack(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	d.more(t, 30*24, false)
	x := d.ready(t, "x")
	d.more(t, 7*24, false)
	d.later(300 * day)
	d.intact(t, "over before it was made shorter", x)
	d.more(t, 0, false)
	y := d.ready(t, "y")
	d.later(300 * day)
	d.intact(t, "after it was turned back", y)
	d.more(t, 7*24, false)
	d.later(300 * day)
	d.intact(t, "over while it was off", y)

	z := d.ready(t, "z")
	if _, err := d.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Clean: &protocol.CleanChange{On: ptr(false)}}); err != nil {
		t.Fatal(err)
	}
	d.later(300 * day)
	d.intact(t, "with cleaning turned off", z)
}

func TestMatchingIsUpToTheUser(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	ctx := context.Background()
	before := d.squashed(t, "before")
	d.later(300 * day)
	d.intact(t, "by default", before)
	if it := d.item(t, before.ID); it.State != protocol.CleanCareful || len(it.Matched) != 0 || !it.BranchUnmerged {
		t.Errorf("by default: %+v", it)
	}
	// Before they decide they see which ones that would be.
	list, err := d.m.Cleanable(ctx, "work", true)
	if err != nil || len(list.Items) != 1 || list.Items[0].State != protocol.CleanOpen || len(list.Items[0].Matched) != 1 || !strings.Contains(list.Items[0].Matched[0], "「合成一个：before」一样，改了 2 个文件") {
		t.Fatalf("%+v %v", list, err)
	}
	if c, _ := d.cats.Get("work"); c.CleanMore.Match {
		t.Error("looking turned it on")
	}
	if o := d.clean(t, protocol.CleanPick{TaskID: before.ID}); o.Done {
		t.Error("cleaned by a rule that is not in force")
	}

	d.more(t, 0, true)
	after := d.squashed(t, "after")
	tip := d.tip(t, "after")
	d.later(300 * day)
	d.intact(t, "over before that", before)
	// Not even once the user says yes to it: they were shown it, and left it.
	if it := d.item(t, before.ID); it.State != protocol.CleanOpen || !slices.Contains(it.Why, saysMatched) {
		t.Errorf("not to be picked without the user: %+v", it)
	}
	if look := d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true}); !strings.Contains(look, saysMatched) {
		t.Error(look)
	}
	d.intact(t, "asked by the boss", before)
	if !d.gone(t, after) || hasBranch(t, d.app, "after") {
		t.Fatal("what is in the main branch as another commit was not cleaned")
	}
	r := d.record(t, after)
	if !r.Matched || r.KeptUntil == "" || r.BranchKept || d.kept(t) != tip {
		t.Fatalf("%+v, kept %q", r, d.kept(t))
	}
	if _, err := d.m.Restore(ctx, "work", r.ID); err != nil {
		t.Fatal(err)
	}
	d.intact(t, "brought back", after)
	if d.tip(t, "after") != tip || d.kept(t) != "" {
		t.Error("the branch is not what it was, or is still held on to")
	}
	if o := d.clean(t, protocol.CleanPick{TaskID: before.ID}); !o.Done {
		t.Errorf("by the user: %+v", o)
	}
}

// Whatever is not the very same is not merged.
func TestOnlyTheSameChangesMatch(t *testing.T) {
	d := newTidy(t)
	writeFile(t, filepath.Join(d.app, "code.py"), "if a:\n    b()\nc()\nd()\ne()\nf()\ng()\nh()\ni()\nj()\n")
	writeFile(t, filepath.Join(d.app, "bin.dat"), "\x00\x01\x02")
	writeFile(t, filepath.Join(d.app, "run.sh"), "#!/bin/sh\n")
	d.git(t, d.app, "add", "-A")
	d.git(t, d.app, "commit", "-qm", "起点")
	put := func(dir, file, text, title string) {
		t.Helper()
		writeFile(t, filepath.Join(dir, file), text)
		d.git(t, dir, "add", "-A")
		d.git(t, dir, "commit", "-qm", title)
	}
	const was = "if a:\n    b()\nc()\nd()\ne()\nf()\ng()\nh()\ni()\nj()\n"
	for i, c := range []struct {
		name string
		do   func(x protocol.Task)
		want bool
	}{
		{"squashed", func(x protocol.Task) {
			put(x.Workdir, "code.py", was+"k()\n", "一")
			put(x.Workdir, "n0.txt", "n", "二")
			d.squash(t, x)
		}, true},
		{"squashed after others changed the same file", func(x protocol.Task) {
			put(x.Workdir, "code.py", strings.Replace(was, "j()\n", "j(1)\n", 1), "尾")
			put(d.app, "code.py", "# 开头\n"+readFile(t, filepath.Join(d.app, "code.py")), "别人改开头")
			d.git(t, d.app, "cherry-pick", x.Branch)
		}, true},
		{"rebased one by one", func(x protocol.Task) {
			put(x.Workdir, "r1.txt", "1", "甲")
			put(x.Workdir, "r2.txt", "2", "乙")
			put(d.app, "other.txt", "o", "别人")
			d.git(t, d.app, "cherry-pick", x.Branch+"~1", x.Branch)
		}, true},
		{"only some of them", func(x protocol.Task) {
			put(x.Workdir, "s1.txt", "1", "甲")
			put(x.Workdir, "s2.txt", "2", "乙")
			d.git(t, d.app, "cherry-pick", x.Branch+"~1")
		}, false},
		{"changed while merging", func(x protocol.Task) {
			put(x.Workdir, "m.txt", "一\n二\n", "甲")
			put(d.app, "m.txt", "一\n二二\n", "甲")
		}, false},
		{"only the spaces differ", func(x protocol.Task) {
			put(x.Workdir, "s.py", "if a:\n    b()\n    c()\n", "甲")
			put(d.app, "s.py", "if a:\n    b()\nc()\n", "甲")
		}, false},
		{"a space at the very end", func(x protocol.Task) {
			put(x.Workdir, "end.txt", "a ", "甲")
			put(d.app, "end.txt", "a", "甲")
		}, false},
		{"other binary content", func(x protocol.Task) {
			put(x.Workdir, "bin.dat", "\x00\x01\x03", "甲")
			put(d.app, "bin.dat", "\x00\x01\x04", "甲")
		}, false},
		{"another file", func(x protocol.Task) {
			put(x.Workdir, "f1.txt", "同样\n", "甲")
			put(d.app, "f2.txt", "同样\n", "甲")
		}, false},
		{"the mode is missing", func(x protocol.Task) {
			if err := os.Chmod(filepath.Join(x.Workdir, "run.sh"), 0o755); err != nil {
				t.Fatal(err)
			}
			put(x.Workdir, "mode.txt", "m\n", "甲")
			put(d.app, "mode.txt", "m\n", "甲")
		}, false},
		{"nothing in the end", func(x protocol.Task) {
			put(x.Workdir, "t.txt", "t", "加")
			d.git(t, x.Workdir, "rm", "-q", "t.txt")
			d.git(t, x.Workdir, "commit", "-qm", "又去掉")
		}, false},
		{"the same line elsewhere", func(x protocol.Task) {
			put(x.Workdir, "code.py", strings.Replace(readFile(t, filepath.Join(x.Workdir, "code.py")), "c()\n", "c()\nnew()\n", 1), "甲")
			put(d.app, "code.py", strings.Replace(readFile(t, filepath.Join(d.app, "code.py")), "h()\n", "h()\nnew()\n", 1), "甲")
		}, false},
	} {
		x := d.give(t, fmt.Sprintf("m%d", i), c.name)
		c.do(x)
		j, err := d.m.judge(context.Background(), x.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(j.matched) > 0; got != c.want || got == (len(j.unmerged) > 0) {
			t.Errorf("%s: matched %v, not merged %v", c.name, j.matched, j.unmerged)
		}
		if j, _ := d.m.judge(context.Background(), x.ID, false); len(j.matched) > 0 || len(j.unmerged) == 0 {
			t.Errorf("%s: matched without the rule: %+v", c.name, j.held)
		}
	}
}

// More that only the task's folder or another branch has is not let go by what its own branch matches.
func TestMatchingLeavesWhatElseThereIs(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	d.more(t, 7*24, true)
	dirty, stashed, loose := d.squashed(t, "dirty"), d.squashed(t, "stashed"), d.squashed(t, "loose")
	writeFile(t, filepath.Join(dirty.Workdir, "draft.txt"), "草稿")
	writeFile(t, filepath.Join(stashed.Workdir, "kept.txt"), "先放一放")
	d.git(t, stashed.Workdir, "stash")
	d.git(t, loose.Workdir, "checkout", "-q", "--detach")
	d.commit(t, loose, "loose.txt")
	d.later(300 * day)
	for name, x := range map[string]protocol.Task{"dirty": dirty, "stashed": stashed, "loose": loose} {
		d.intact(t, name, x)
		if it := d.item(t, x.ID); it.State != protocol.CleanCareful {
			t.Errorf("%s: %+v", name, it)
		}
		if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); o.Done {
			t.Errorf("%s: cleaned without a word on it", name)
		}
	}
}

func TestUnmergedBranchGoesOnlyByTheUsersWord(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	unmerged := func(branch string) protocol.Task {
		x := d.give(t, branch, "没合 "+branch)
		d.commit(t, x, branch+".txt")
		return x
	}
	pick := func(x protocol.Task) protocol.CleanPick {
		return protocol.CleanPick{TaskID: x.ID, Lose: true, Seen: d.item(t, x.ID).Seen, DropBranch: true}
	}
	x := unmerged("x")
	p := pick(x)
	p.Lose = false
	if o := d.clean(t, p); o.Done {
		t.Error("without the word on what is lost")
	}
	p = pick(x)
	d.commit(t, x, "more.txt")
	if o := d.clean(t, p); o.Done {
		t.Error("there is more on it than the user saw")
	}
	d.intact(t, "so far", x)
	tip := d.tip(t, "x")
	if o := d.clean(t, pick(x)); !o.Done || hasBranch(t, d.app, "x") || d.kept(t) != tip {
		t.Fatalf("%+v, kept %q", o, d.kept(t))
	}
	r := d.record(t, x)
	if until, err := time.Parse(time.RFC3339, r.KeptUntil); err != nil || time.Until(until) < 29*day || time.Until(until) > 30*day || r.Matched || r.BranchKept {
		t.Errorf("%+v", r)
	}
	// Git may tidy up in the meantime.
	d.git(t, d.app, "reflog", "expire", "--expire=now", "--expire-unreachable=now", "--all")
	d.git(t, d.app, "gc", "-q", "--prune=now")
	// A new branch of that name is not to be taken for the old one.
	d.git(t, d.app, "branch", "x", "main")
	if _, err := d.m.Restore(ctx, "work", r.ID); !isUserError(err) || d.kept(t) != tip {
		t.Fatalf("with another branch of that name: %v", err)
	}
	d.git(t, d.app, "branch", "-qD", "x")
	if _, err := d.m.Restore(ctx, "work", r.ID); err != nil {
		t.Fatal(err)
	}
	d.intact(t, "brought back", x)
	if d.tip(t, "x") != tip || readFile(t, filepath.Join(x.Workdir, "more.txt")) != "more.txt\n" || d.kept(t) != "" {
		t.Error("it is not what it was")
	}

	// Left to itself, the branch stays, as ever.
	y := unmerged("y")
	p = pick(y)
	p.DropBranch = false
	if o := d.clean(t, p); !o.Done || !hasBranch(t, d.app, "y") || d.record(t, y).KeptUntil != "" {
		t.Errorf("%+v", d.record(t, y))
	}
	// What cannot be held on to is not deleted.
	z := unmerged("z")
	d.git(t, d.app, "update-ref", "refs/rift", "main")
	if o := d.clean(t, pick(z)); !o.Done || !hasBranch(t, d.app, "z") {
		t.Errorf("%+v", o)
	}
	if r := d.record(t, z); !r.BranchKept || r.KeptUntil != "" {
		t.Errorf("%+v", r)
	}
}

// A task whose folder is gone already still has its branch held on to.
func TestBranchWithoutAFolderComesBack(t *testing.T) {
	d := newTidy(t)
	x := d.give(t, "bare", "没合")
	d.commit(t, x, "bare.txt")
	tip := d.tip(t, "bare")
	if err := os.RemoveAll(x.Workdir); err != nil {
		t.Fatal(err)
	}
	if o := d.clean(t, protocol.CleanPick{TaskID: x.ID, Lose: true, Seen: d.item(t, x.ID).Seen, DropBranch: true}); !o.Done || hasBranch(t, d.app, "bare") {
		t.Fatalf("%+v", o)
	}
	if _, err := d.m.Restore(context.Background(), "work", d.record(t, x).ID); err != nil {
		t.Fatal(err)
	}
	if d.tip(t, "bare") != tip {
		t.Error("its branch did not come back")
	}
}

func TestKeepingEnds(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	x := d.give(t, "x", "没合")
	d.commit(t, x, "x.txt")
	if o := d.clean(t, protocol.CleanPick{TaskID: x.ID, Lose: true, Seen: d.item(t, x.ID).Seen, DropBranch: true}); !o.Done {
		t.Fatalf("%+v", o)
	}
	// Many others do not push it off the list while that is all that leads back to it.
	for i := range maxCleaned + 5 {
		if err := d.m.cleans.done(cleaning{CleanRecord: protocol.CleanRecord{ID: fmt.Sprint("other", i), CategoryID: "work"}}); err != nil {
			t.Fatal(err)
		}
	}
	r := d.record(t, x)
	d.later(29 * day)
	if d.kept(t) == "" {
		t.Fatal("let go too early")
	}
	d.later(31 * day)
	if d.kept(t) != "" {
		t.Error("still held on to")
	}
	got, err := d.m.Restore(ctx, "work", r.ID)
	if err != nil || got.Archived || !missing(x.Workdir) {
		t.Errorf("the conversation alone: %+v %v", got, err)
	}
}

func TestDroppingABranchGoesOnAfterARestart(t *testing.T) {
	for _, deleted := range []bool{false, true} {
		d := newTidy(t)
		x := d.give(t, "half", "没合")
		d.commit(t, x, "half.txt")
		tip := d.tip(t, "half")
		j, err := d.m.judge(context.Background(), x.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		j.tips[0].Drop, j.tips[0].Keep = true, true
		c := cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_1", TaskID: x.ID, CategoryID: "work", Title: x.Title, Folder: x.Workdir, Branch: x.Branch, At: time.Now().UTC().Format(time.RFC3339)},
			Aside: filepath.Join(filepath.Dir(x.Workdir), ".cleaning-1"), Tips: j.tips}
		if err := d.m.cleans.begin(c); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(x.Workdir, c.Aside); err != nil {
			t.Fatal(err)
		}
		if deleted {
			d.m.unhook(context.Background(), &c)
		}
		d.restart(t)
		eventuallyTrue(t, "it is finished", func() bool { return len(d.m.cleans.read().Done) == 1 })
		if r := d.record(t, x); hasBranch(t, d.app, "half") || d.kept(t) != tip || r.KeptUntil == "" || r.BranchKept {
			t.Fatalf("deleted before %v: %+v, kept %q", deleted, r, d.kept(t))
		}
		if _, err := d.m.Restore(context.Background(), "work", "clean_1"); err != nil {
			t.Fatal(err)
		}
		d.intact(t, "brought back", x)
	}
}

// A boss has no way to have a branch deleted that is not merged.
func TestBossNeverDropsABranch(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	d.more(t, 24, true)
	x := d.give(t, "x", "没合")
	d.commit(t, x, "x.txt")
	d.right(t, x)
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true, TaskIDs: []string{x.ID}})
	d.later(300 * day)
	d.intact(t, "not merged", x)
}
