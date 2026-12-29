package tasks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// tidy is a bossed whose project app is a repository, with a boss that can give out worktrees of it.
type tidy struct{ *bossed }

func newTidy(t *testing.T) *tidy {
	t.Helper()
	b := newBossed(t)
	gitRepo(t, b.app)
	b.opt.WorktreeRoot = filepath.Join(filepath.Dir(b.app), "Rift", "worktrees")
	d := &tidy{b}
	d.restart(t)
	return d
}

func (d *tidy) restart(t *testing.T) {
	t.Helper()
	d.m.Close()
	d.m = d.newManager(t)
	d.send(t, d.boss.ID, "你好")
	d.wait(t, d.boss.ID, protocol.TaskIdle)
}

func (d *tidy) git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(context.Background(), dir, nil, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// give has the boss give work out, on a branch of its own unless that is empty, and waits until the boss knows the end.
func (d *tidy) give(t *testing.T, branch, text string) protocol.Task {
	t.Helper()
	before, _ := d.m.Tasks(context.Background())
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: d.app, Branch: branch, Text: text, OffBoard: branch == ""})
	x := d.newest(t, before)
	if branch != "" && !strings.HasPrefix(text, "[[") {
		// It is looked into before the test changes anything there.
		eventuallyTrue(t, "it is there to be looked at", func() bool { return d.thing(t, x.ID).Ready != "" })
	}
	return x
}

func (d *tidy) newest(t *testing.T, before []protocol.Task) protocol.Task {
	t.Helper()
	all, _ := d.m.Tasks(context.Background())
	for _, x := range all {
		if slices.ContainsFunc(before, func(b protocol.Task) bool { return b.ID == x.ID }) {
			continue
		}
		d.wait(t, x.ID, protocol.TaskIdle)
		d.settled(t, x.ID)
		return d.wait(t, x.ID, protocol.TaskIdle)
	}
	t.Fatal("no new task")
	return protocol.Task{}
}

func (d *tidy) settled(t *testing.T, id string) {
	t.Helper()
	eventuallyTrue(t, "the boss hears of it", func() bool {
		owed, err := d.st.Owed(context.Background())
		return err == nil && !slices.Contains(owed, id)
	})
	d.wait(t, d.boss.ID, protocol.TaskIdle)
}

func (d *tidy) commit(t *testing.T, x protocol.Task, file string) {
	t.Helper()
	writeFile(t, filepath.Join(x.Workdir, file), file+"\n")
	d.git(t, x.Workdir, "add", "-A")
	d.git(t, x.Workdir, "commit", "-qm", "加上 "+file)
}

func (d *tidy) merge(t *testing.T, x protocol.Task) {
	t.Helper()
	d.git(t, d.app, "merge", "-q", "--no-edit", x.Branch)
}

// right is the user's 没问题.
func (d *tidy) right(t *testing.T, x protocol.Task) {
	t.Helper()
	ctx := context.Background()
	todos, err := d.st.TodosOf(ctx, x.ID)
	if err != nil || len(todos) == 0 {
		t.Fatal("not on the board: ", err)
	}
	if _, err := d.m.ChangeTodo(ctx, todos[0].ID, protocol.TodoChange{State: ptr(protocol.TodoDone)}); err != nil {
		t.Fatal(err)
	}
}

// over is a task that is done, merged and right.
func (d *tidy) over(t *testing.T, branch string) protocol.Task {
	t.Helper()
	x := d.give(t, branch, "改 "+branch)
	d.commit(t, x, strings.ReplaceAll(branch, "/", "-")+".txt")
	d.merge(t, x)
	d.right(t, x)
	return x
}

func (d *bossed) turnOn(t *testing.T) {
	t.Helper()
	if _, err := d.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Clean: &protocol.CleanChange{On: ptr(true)}}); err != nil {
		t.Fatal(err)
	}
}

// later has riftd clean by itself after some time went by.
func (d *tidy) later(by time.Duration) {
	d.setNow(func() time.Time { return time.Now().Add(by) })
	d.m.autoClean(context.Background())
}

func (d *tidy) gone(t *testing.T, x protocol.Task) bool {
	t.Helper()
	now, err := d.m.Task(context.Background(), x.ID)
	if err != nil {
		t.Fatal(err)
	}
	return now.Archived
}

// intact fails unless all of x is still there.
func (d *tidy) intact(t *testing.T, name string, x protocol.Task) {
	t.Helper()
	if d.gone(t, x) || missing(x.Workdir) || x.Branch != "" && !hasBranch(t, d.app, x.Branch) {
		t.Errorf("%s: cleaned", name)
	}
}

func (d *tidy) item(t *testing.T, id string) protocol.CleanItem {
	t.Helper()
	list, err := d.m.Cleanable(context.Background(), "work", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range list.Items {
		if x.TaskID == id {
			return x
		}
	}
	t.Fatalf("%s is not on the list: %+v", id, list.Items)
	return protocol.CleanItem{}
}

func TestAutoCleanLeavesWhatIsNotOver(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	writeFile(t, filepath.Join(d.app, ".gitignore"), "*.log\n.env.local\nshared.conf\nnode_modules/\nbin/\n")
	writeFile(t, filepath.Join(d.app, "shared.conf"), "一样的\n")
	d.git(t, d.app, "commit", "-qam", "忽略")
	why := map[string]string{}
	all := map[string]protocol.Task{}
	add := func(name, want string, x protocol.Task) { all[name], why[name] = x, want }

	x := d.over(t, "a/uncommitted")
	writeFile(t, filepath.Join(x.Workdir, "kept.txt"), "改了\n")
	add("uncommitted", "没提交的改动 1 个文件：kept.txt", x)
	x = d.over(t, "a/untracked")
	writeFile(t, filepath.Join(x.Workdir, "新 文件.txt"), "新\n")
	add("untracked", "没提交的新文件 1 个：新 文件.txt", x)
	x = d.over(t, "a/ignored")
	writeFile(t, filepath.Join(x.Workdir, ".env.local"), "PORT=1\n")
	add("ignored settings", "重新生成不了的 1 个文件：.env.local", x)
	x = d.over(t, "a/script")
	if err := os.Mkdir(filepath.Join(x.Workdir, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(x.Workdir, "bin", "try.sh"), "#!/bin/sh\n")
	add("ignored script", "bin/try.sh", x)
	x = d.over(t, "a/stashed")
	writeFile(t, filepath.Join(x.Workdir, "kept.txt"), "先放一放\n")
	d.git(t, x.Workdir, "stash")
	add("stashed", "储藏了 1 份改动", x)
	x = d.over(t, "a/detached")
	d.git(t, x.Workdir, "checkout", "-q", "--detach")
	d.commit(t, x, "loose.txt")
	add("commits on no branch", "1 个不在任何分支上的提交：加上 loose.txt", x)
	x = d.over(t, "a/hidden")
	d.git(t, x.Workdir, "update-index", "--assume-unchanged", "kept.txt")
	writeFile(t, filepath.Join(x.Workdir, "kept.txt"), "悄悄改\n")
	add("a change git does not look at", "不看改动", x)
	x = d.over(t, "a/locked")
	d.git(t, d.app, "worktree", "lock", x.Workdir)
	add("locked", "被锁住了", x)

	x = d.give(t, "a/unmerged", "没合")
	d.commit(t, x, "unmerged.txt")
	d.right(t, x)
	add("unmerged", "1 个提交还没合进主线：加上 unmerged.txt", x)
	x = d.give(t, "a/squashed", "压成一个")
	d.commit(t, x, "squashed.txt")
	d.right(t, x)
	d.git(t, d.app, "merge", "-q", "--squash", x.Branch)
	d.git(t, d.app, "commit", "-qm", "压过的")
	add("squashed", "还没合进主线", x)
	x = d.give(t, "a/not-right", "没点没问题")
	d.commit(t, x, "not-right.txt")
	d.merge(t, x)
	add("without a yes", "你还没在任务板上点“没问题”", x)
	x = d.give(t, "a/unchecked", "[[edit new.go package x]]")
	d.git(t, x.Workdir, "add", "-A")
	d.git(t, x.Workdir, "commit", "-qm", "加上 new.go")
	d.merge(t, x)
	add("not checked by the boss", "任务板上这件事还没结束", x)
	x = d.over(t, "a/pinned")
	if _, err := d.m.SetPinned(context.Background(), x.ID, true); err != nil {
		t.Fatal(err)
	}
	add("pinned", "置顶", x)
	x = d.give(t, "", "[[write 直接改.txt]]")
	add("changed the project itself", "直接在项目文件夹里改过文件", x)

	// The user's own ones are not even on the list.
	own := d.in(t, d.app, "用户自己的")

	seen, _ := d.m.Tasks(context.Background())
	d.must(t, own.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Branch: "a/helper", Text: "帮用户自己的会话做"})
	helper := d.newest(t, seen)

	good, looked := d.over(t, "b/good"), d.give(t, "", "查一下资料")
	for _, dir := range []string{"node_modules/x", "bin"} {
		if err := os.MkdirAll(filepath.Join(good.Workdir, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(good.Workdir, "node_modules/x/index.js"), "x")
	writeFile(t, filepath.Join(good.Workdir, "bin/app"), "\x7fELF----")
	writeFile(t, filepath.Join(good.Workdir, "run.log"), "日志")
	writeFile(t, filepath.Join(good.Workdir, "shared.conf"), "一样的\n")

	c, _ := d.cats.Get("work")
	for name, x := range all {
		j, err := d.m.judge(context.Background(), x.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.m.keeps(j, c, protocol.CleanedByBoss); !strings.Contains(got, why[name]) {
			t.Errorf("%s: kept because %q, want it to say %q", name, got, why[name])
		}
	}
	d.later(30 * 24 * time.Hour)
	for name, x := range all {
		d.intact(t, name, x)
	}
	d.intact(t, "the user's own", own)
	d.intact(t, "a helper of that", helper)
	if !d.gone(t, good) || !missing(good.Workdir) || hasBranch(t, d.app, good.Branch) || registered(t, d.app, good.Workdir) {
		t.Error("what is over was not cleaned")
	}
	if !d.gone(t, looked) || missing(d.app) {
		t.Error("what changed nothing was not put away")
	}
	list, err := d.m.Cleanable(context.Background(), "work", false)
	if err != nil || len(list.Records) != 2 || slices.ContainsFunc(list.Items, func(i protocol.CleanItem) bool { return i.TaskID == own.ID }) {
		t.Fatalf("%v %+v", err, list)
	}
	if evs := find(d.events(t, d.boss.ID), protocol.EventNotice); len(evs) != 1 || !strings.Contains(evs[0].Text, "自动清理了 2 个已结束的任务") {
		t.Errorf("the boss's conversation says %+v", evs)
	}
}

func TestAutoCleanWaitsAndLeavesWhatWasBefore(t *testing.T) {
	d := newTidy(t)
	before := d.over(t, "before")
	d.later(30 * 24 * time.Hour)
	d.intact(t, "while it is off", before)
	d.turnOn(t)
	after, looked := d.over(t, "after"), d.give(t, "", "查一下")
	d.later(5 * time.Minute)
	d.intact(t, "right after the yes", after)
	d.later(time.Hour)
	if !d.gone(t, after) {
		t.Error("an hour after the yes it is still there")
	}
	d.intact(t, "looked something up an hour ago", looked)
	d.later(25 * time.Hour)
	if !d.gone(t, looked) {
		t.Error("a day later it is still there")
	}
	d.later(300 * 24 * time.Hour)
	d.intact(t, "what was done before it was turned on", before)
	// Clients read lists, never null.
	if x := d.item(t, before.ID); x.State != protocol.CleanReady || x.Bytes == 0 || x.Why == nil || x.Loses == nil || x.Unmerged == nil {
		t.Errorf("for the user to clean: %+v", x)
	}
	// Turned on again, it begins anew.
	if _, err := d.m.UpdateCategory(context.Background(), "work", protocol.CategoryChange{Clean: &protocol.CleanChange{On: ptr(false)}}); err != nil {
		t.Fatal(err)
	}
	mid := d.over(t, "mid")
	d.turnOn(t)
	d.later(300 * 24 * time.Hour)
	d.intact(t, "what was done while it was off", mid)
}

func TestAutoCleanLeavesWhatIsAtWork(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	ctx := context.Background()
	x := d.over(t, "busy")
	d.send(t, x.ID, "[[slow 60]]")
	d.wait(t, x.ID, protocol.TaskRunning)
	if _, err := d.m.Send(ctx, x.ID, protocol.SendMessageRequest{Text: "接着", ClientMsgID: "q1", Mode: protocol.SendQueue}); err != nil {
		t.Fatal(err)
	}
	d.later(48 * time.Hour)
	d.intact(t, "at work", x)
	if err := d.m.Interrupt(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	d.wait(t, x.ID, protocol.TaskInterrupted)
	d.later(48 * time.Hour)
	d.intact(t, "with a message in the queue", x)
	if it := d.item(t, x.ID); it.State != protocol.CleanBusy || !strings.Contains(it.Why[0], "排队") {
		t.Errorf("%+v", it)
	}
	got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: x.ID, Lose: true}})
	if err != nil || got.Outcomes[0].Done {
		t.Errorf("cleaned with a message waiting: %+v %v", got, err)
	}
	d.intact(t, "asked by the user", x)
}

func TestCleanedIsBroughtBack(t *testing.T) {
	d := newTidy(t)
	d.turnOn(t)
	ctx := context.Background()
	x := d.over(t, "back")
	d.later(time.Hour)
	if !d.gone(t, x) {
		t.Fatal("not cleaned")
	}
	list, _ := d.m.Cleanable(ctx, "work", false)
	r := list.Records[0]
	if r.Branch != "back" || r.BranchKept || r.By != protocol.CleanedByRift || r.Folder != x.Workdir || r.Bytes == 0 {
		t.Fatalf("%+v", r)
	}
	if _, err := d.m.Restore(ctx, "personal", r.ID); !isUserError(err) {
		t.Errorf("by another boss: %v", err)
	}
	if _, err := d.m.Restore(ctx, "work", r.ID); err != nil {
		t.Fatal(err)
	}
	d.intact(t, "brought back", x)
	if readFile(t, filepath.Join(x.Workdir, "back.txt")) != "back.txt\n" || d.git(t, x.Workdir, "symbolic-ref", "--short", "HEAD") != "back" {
		t.Error("the folder is not what it was")
	}
	d.send(t, x.ID, "接着说")
	d.wait(t, x.ID, protocol.TaskIdle)
	if _, err := d.m.Restore(ctx, "work", r.ID); !isUserError(err) {
		t.Errorf("twice: %v", err)
	}
	d.settled(t, x.ID)
	d.later(300 * 24 * time.Hour)
	d.intact(t, "what the user brought back", x)
	if it := d.item(t, x.ID); it.State != protocol.CleanOpen || !slices.Contains(it.Why, "你把它找回来过") {
		t.Errorf("%+v", it)
	}
}

// The archive is where users look for it: from there it comes back whole as well.
func TestUnarchivingBringsTheFolderBack(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	x, plain := d.over(t, "found"), d.over(t, "plain")
	if got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: x.ID}}); err != nil || !got.Outcomes[0].Done {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := d.m.SetArchived(ctx, plain.ID, true, false); err != nil {
		t.Fatal(err)
	}
	for name, x := range map[string]protocol.Task{"cleaned": x, "only archived": plain} {
		if _, err := d.m.Unarchive(ctx, x.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		d.intact(t, name, x)
	}
	// Archived by hand with its folder after that, it is only a conversation again.
	if _, err := d.m.ArchiveWithWorktree(ctx, x.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := d.m.Unarchive(ctx, x.ID); err != nil || got.Archived {
		t.Fatalf("%+v %v", got, err)
	}
	// Without its repository there is only the conversation to bring back.
	lost := d.over(t, "lost")
	if got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: lost.ID}}); err != nil || !got.Outcomes[0].Done {
		t.Fatalf("%+v %v", got, err)
	}
	if err := os.Rename(d.app, d.app+"-away"); err != nil {
		t.Fatal(err)
	}
	if got, err := d.m.Unarchive(ctx, lost.ID); err != nil || got.Archived || !missing(lost.Workdir) {
		t.Fatalf("%+v %v", got, err)
	}
}

// One that is right and cleaned may turn out not to be: it goes on where it was.
func TestWorkSentBackAfterCleaningGoesOn(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "again")
	ctx := context.Background()
	if got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: x.ID}}); err != nil || !got.Outcomes[0].Done {
		t.Fatalf("%+v %v", got, err)
	}
	todos, _ := d.st.TodosOf(ctx, x.ID)
	if len(todos) != 1 || todos[0].State != protocol.TodoDone {
		t.Fatalf("the board: %+v", todos)
	}
	if _, err := d.m.TodoBack(ctx, todos[0].ID, "还差一点"); err != nil {
		t.Fatal(err)
	}
	d.wait(t, x.ID, protocol.TaskIdle)
	d.intact(t, "sent back", x)
}

func TestUserCleansWhatTheySaw(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	x := d.give(t, "careful", "没合")
	d.commit(t, x, "one.txt")
	writeFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿")
	clean := func(p protocol.CleanPick) protocol.CleanOutcome {
		t.Helper()
		p.TaskID = x.ID
		got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{p})
		if err != nil || len(got.Outcomes) != 1 {
			t.Fatalf("%+v %v", got, err)
		}
		return got.Outcomes[0]
	}
	seen := d.item(t, x.ID)
	if seen.State != protocol.CleanCareful || len(seen.Loses) != 1 || len(seen.Unmerged) != 1 {
		t.Fatalf("%+v", seen)
	}
	if o := clean(protocol.CleanPick{}); o.Done || !strings.Contains(o.Why, "draft.txt") {
		t.Errorf("without a word on it: %+v", o)
	}
	writeFile(t, filepath.Join(x.Workdir, "draft.txt"), "写了更多")
	if o := clean(protocol.CleanPick{Lose: true, Seen: seen.Seen}); o.Done || !strings.Contains(o.Why, "不一样") {
		t.Errorf("changed since: %+v", o)
	}
	d.intact(t, "so far", x)
	if o := clean(protocol.CleanPick{Lose: true, Seen: d.item(t, x.ID).Seen}); !o.Done {
		t.Fatalf("%+v", o)
	}
	if !missing(x.Workdir) || !hasBranch(t, d.app, "careful") {
		t.Error("the folder goes, and the branch with what is not merged stays")
	}
	list, _ := d.m.Cleanable(ctx, "work", false)
	if r := list.Records[0]; !r.BranchKept || len(r.Lost) != 1 || r.By != protocol.CleanedByUser {
		t.Errorf("%+v", r)
	}
	own := d.in(t, d.app, "用户自己的")
	got, _ := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: own.ID, Lose: true}})
	if got.Outcomes[0].Done {
		t.Error("cleaned one no boss gave")
	}
	d.intact(t, "the user's own", own)
}

// riftd may stop at any moment: what had not begun is as it was, and what had is finished.
func TestCleaningGoesOnAfterARestart(t *testing.T) {
	for name, stop := range map[string]func(d *tidy, x protocol.Task, c *cleaning){
		"before the folder is moved": func(*tidy, protocol.Task, *cleaning) {},
		"after it": func(_ *tidy, x protocol.Task, c *cleaning) {
			if err := os.Rename(x.Workdir, c.Aside); err != nil {
				panic(err)
			}
		},
		"half deleted": func(d *tidy, x protocol.Task, c *cleaning) {
			if err := os.Rename(x.Workdir, c.Aside); err != nil {
				panic(err)
			}
			d.m.unhook(context.Background(), c)
			_ = os.Remove(filepath.Join(c.Aside, ".git"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newTidy(t)
			x := d.over(t, "half")
			j, err := d.m.judge(context.Background(), x.ID, false)
			if err != nil {
				t.Fatal(err)
			}
			c := cleaning{CleanRecord: protocol.CleanRecord{ID: "clean_1", TaskID: x.ID, CategoryID: "work", Title: x.Title, Folder: x.Workdir, Branch: x.Branch}, Aside: filepath.Join(filepath.Dir(x.Workdir), ".cleaning-1"), Tips: j.tips}
			if err := d.m.cleans.begin(c); err != nil {
				t.Fatal(err)
			}
			stop(d, x, &c)
			d.restart(t)
			if strings.HasPrefix(name, "before") {
				d.intact(t, name, x)
				if n := len(d.m.cleans.read().Doing); n != 0 {
					t.Errorf("%d still under way", n)
				}
				return
			}
			eventuallyTrue(t, "it is finished", func() bool { return len(d.m.cleans.read().Done) == 1 })
			if !d.gone(t, x) || !missing(c.Aside) || !missing(x.Workdir) || registered(t, d.app, x.Workdir) || hasBranch(t, d.app, "half") {
				t.Error("something is left")
			}
			if _, err := d.m.Restore(context.Background(), "work", "clean_1"); err != nil {
				t.Fatal(err)
			}
			d.intact(t, "brought back", x)
		})
	}
}

func TestBrokenCleaningRecordsAreNoReasonNotToStart(t *testing.T) {
	d := newTidy(t)
	path := filepath.Join(d.opt.DataDir, "cleanups.json")
	writeFile(t, path, "{")
	d.restart(t)
	if n := len(d.m.cleans.read().Done); n != 0 || missing(path+".bad") {
		t.Errorf("%d records, the old file missing: %v", n, missing(path+".bad"))
	}
}

func TestFolderThatCannotBeMovedStays(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "stuck")
	up := filepath.Dir(x.Workdir)
	if err := os.Chmod(up, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(up, 0o700)
	got, err := d.m.Clean(context.Background(), "work", []protocol.CleanPick{{TaskID: x.ID}})
	if err != nil || got.Outcomes[0].Done || got.Outcomes[0].Why != "它的文件夹现在动不了，可能正被别的程序用着" {
		t.Fatalf("%+v %v", got, err)
	}
	d.intact(t, "stuck", x)
	if n := len(d.m.cleans.read().Doing); n != 0 {
		t.Errorf("%d still under way", n)
	}
}

func TestBossCleansByTheRules(t *testing.T) {
	d := newTidy(t)
	good, bad := d.over(t, "good"), d.over(t, "bad")
	writeFile(t, filepath.Join(bad.Workdir, "draft.txt"), "草稿")
	boss := d.boss.ID
	look := d.must(t, boss, protocol.AgentHubRequest{Action: protocol.HubClean})
	if !strings.Contains(look, "可以清理的：\n- "+good.ID) || !strings.Contains(look, "draft.txt") || !strings.Contains(look, "自动清理没有打开") {
		t.Fatal(look)
	}
	d.intact(t, "only looked", good)
	byOthers := func(on bool) { d.lockBoss(t, func(x *task) { x.byOthers = on }) }
	byOthers(true)
	// Asked is riftd's to say.
	if _, err := d.call(boss, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true, Asked: true}); !isUserError(err) {
		t.Errorf("without the user, while it is off: %v", err)
	}
	d.intact(t, "without the user", good)
	byOthers(false)
	out := d.must(t, boss, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true})
	if !d.gone(t, good) || !strings.Contains(out, "已清理 1 个") || !strings.Contains(out, "draft.txt") {
		t.Fatal(out)
	}
	d.intact(t, "it would lose something", bad)
	if _, err := d.call(bad.ID, protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true}); err == nil {
		t.Error("a task that is no boss cleaned")
	}
}

func TestCleaningAGroup(t *testing.T) {
	d := newTidy(t)
	ctx := context.Background()
	group := filepath.Join(filepath.Dir(d.app), "group")
	for _, r := range []string{"web", "api"} {
		gitRepo(t, filepath.Join(group, r))
	}
	writeFile(t, filepath.Join(group, "AGENTS.md"), "说明")
	if _, err := d.wd.Add(group); err != nil {
		t.Fatal(err)
	}
	if err := d.wd.MarkMultiRepo(group, ""); err != nil {
		t.Fatal(err)
	}
	p, _ := d.wd.ProjectFor(group)
	if _, err := d.m.UpdateCategory(ctx, "work", protocol.CategoryChange{Projects: &[]string{d.app, p.Path}}); err != nil {
		t.Fatal(err)
	}
	before, _ := d.m.Tasks(ctx)
	d.must(t, d.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Project: p.Path, Branch: "both", Text: "两个一起"})
	x := d.newest(t, before)
	d.right(t, x)
	extra := filepath.Join(x.Workdir, "note.txt")
	writeFile(t, extra, "记一下")
	if it := d.item(t, x.ID); it.State != protocol.CleanCareful || !strings.Contains(strings.Join(it.Loses, ""), "note.txt") {
		t.Fatalf("%+v", it)
	}
	_ = os.Remove(extra)
	got, err := d.m.Clean(ctx, "work", []protocol.CleanPick{{TaskID: x.ID}})
	if err != nil || !got.Outcomes[0].Done || !missing(x.Workdir) || hasBranch(t, filepath.Join(group, "web"), "both") || missing(filepath.Join(group, "AGENTS.md")) {
		t.Fatalf("%+v %v", got, err)
	}
	list, _ := d.m.Cleanable(ctx, "work", false)
	if _, err := d.m.Restore(ctx, "work", list.Records[0].ID); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"web/kept.txt", "api/kept.txt", "AGENTS.md"} {
		if missing(filepath.Join(x.Workdir, f)) {
			t.Error(f, " did not come back")
		}
	}
}

func TestEachDeviceCleansItsOwn(t *testing.T) {
	l := one(t, "desk", "box", "rack")
	for _, b := range l.devs {
		gitRepo(t, b.app)
	}
	// The boss that is told finds its conversation.
	t.Setenv("HOME", l.devs["desk"].opt.DataDir)
	ctx := context.Background()
	give := func(on string) protocol.Task {
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Project: "app", Device: on, Text: "查一下", OffBoard: true}); err != nil {
			t.Fatal(err)
		}
		x := l.children(on, "desk")[0]
		l.devs[on].wait(t, x.ID, protocol.TaskIdle)
		eventuallyTrue(t, "it is told", func() bool {
			owed, err := l.devs[on].st.Owed(ctx)
			return err == nil && len(owed) == 0
		})
		return x
	}
	box, rack := give("box"), give("rack")
	l.devs["desk"].wait(t, l.devs["desk"].boss.ID, protocol.TaskIdle)
	archived := func(n string, x protocol.Task) bool { return l.archived(n, x.ID) }

	l.set(l.off, "box", true)
	l.set(l.old, "rack", true)
	// An old one that takes work all the same, as 0.1.6 does.
	l.set(l.hub, "rack", true)
	ask := func() (string, error) {
		// In a turn the user began.
		l.devs["desk"].lockBoss(t, func(x *task) { x.byOthers = false })
		return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubClean, Clean: true})
	}
	out, err := ask()
	if err != nil || !strings.Contains(out, "「box」离线，看不到，它上面的先不清") || !strings.Contains(out, "# 「rack」\n需要更新 Rift") {
		t.Fatalf("%v\n%s", err, out)
	}
	if archived("box", box) || archived("rack", rack) {
		t.Fatal("cleaned on a device that is off or too old")
	}
	l.set(l.off, "box", false)
	if out, err = ask(); err != nil || !archived("box", box) || archived("rack", rack) {
		t.Fatalf("%v\n%s", err, out)
	}

	// Turned on at one device, each goes by it for its own.
	again := give("box")
	l.devs["desk"].turnOn(t)
	l.agree("desk", "box")
	if c, _ := l.devs["box"].cats.Get("work"); c.Clean == nil || !c.Clean.On {
		t.Fatalf("box does not know: %+v", c.Clean)
	}
	newer := give("box")
	b := l.devs["box"]
	b.setNow(func() time.Time { return time.Now().Add(48 * time.Hour) })
	b.m.autoClean(ctx)
	if archived("box", again) || !archived("box", newer) {
		t.Errorf("done before %v, after %v", archived("box", again), archived("box", newer))
	}
}
