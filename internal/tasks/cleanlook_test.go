package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// ignoring has the project ignore what tasks leave behind, before any of them begins.
func (d *tidy) ignoring(t *testing.T, lines ...string) {
	t.Helper()
	writeFile(t, filepath.Join(d.app, ".gitignore"), strings.Join(lines, "\n")+"\n")
	d.git(t, d.app, "add", "-A")
	d.git(t, d.app, "commit", "-qm", "忽略")
}

func putFile(t *testing.T, p, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, p, text)
}

// The list may be a while old when the user clicks, and it goes by what it found before. What is deleted does not.
func TestWhatChangedSinceTheListIsNotCleaned(t *testing.T) {
	d := newTidy(t)
	d.ignoring(t, "/local/", "node_modules/")
	for name, change := range map[string]func(t *testing.T, x protocol.Task){
		"a new file":     func(t *testing.T, x protocol.Task) { putFile(t, filepath.Join(x.Workdir, "draft.txt"), "草稿") },
		"a changed file": func(t *testing.T, x protocol.Task) { putFile(t, filepath.Join(x.Workdir, x.Branch+".txt"), "改了") },
		"an ignored file": func(t *testing.T, x protocol.Task) {
			putFile(t, filepath.Join(x.Workdir, "local", "plan.md"), "计划")
		},
		"an ignored secret": func(t *testing.T, x protocol.Task) { putFile(t, filepath.Join(x.Workdir, "local", "a", ".env"), "A=1") },
		"a commit":          func(t *testing.T, x protocol.Task) { d.commit(t, x, "more.txt") },
		"changes put aside": func(t *testing.T, x protocol.Task) {
			putFile(t, filepath.Join(x.Workdir, x.Branch+".txt"), "改了")
			d.git(t, x.Workdir, "stash", "push", "-q")
		},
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
	} {
		t.Run(name, func(t *testing.T) {
			x := d.give(t, "x"+randHex(4), "改")
			d.commit(t, x, x.Branch+".txt")
			d.merge(t, x)
			d.right(t, x)
			// The project's folder has the same, so that it is no loss.
			for _, dir := range []string{d.app, x.Workdir} {
				putFile(t, filepath.Join(dir, "local", "copy.md"), "甲")
			}
			for range 2 {
				if it := d.item(t, x.ID); it.State != protocol.CleanReady {
					t.Fatalf("before: %+v", it)
				}
			}
			change(t, x)
			if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); o.Done || !strings.Contains(o.Why, "没合并或没提交的改动") {
				t.Errorf("%+v", o)
			}
			d.intact(t, name, x)
		})
	}
}

// A folder is only looked into again when something changed there, in its repository or in the project's folder.
func TestTheListSeesWhatChangedSinceTheLastOne(t *testing.T) {
	d := newTidy(t)
	d.ignoring(t, "/local/", "node_modules/")
	x := d.over(t, "x")
	put := func(dir, file, text string) { putFile(t, filepath.Join(dir, file), text) }
	own := strings.TrimPrefix(strings.TrimSpace(readText(t, filepath.Join(x.Workdir, ".git"))), "gitdir: ")
	const made = "这是上次看到的"
	for _, c := range []struct {
		name string
		do   func()
		want string
	}{
		{"an ignored file", func() { put(x.Workdir, "local/plan.md", "计划") }, "local/plan.md"},
		{"written on", func() { put(x.Workdir, "local/plan.md", "计划，又写了一段") }, "local/plan.md"},
		{"and back", func() { put(x.Workdir, "local/plan.md", "计划") }, "local/plan.md"},
		{"the project has it too", func() { put(d.app, "local/plan.md", "计划") }, ""},
		{"no more", func() { _ = os.Remove(filepath.Join(d.app, "local/plan.md")) }, "local/plan.md"},
		{"it is gone", func() { _ = os.Remove(filepath.Join(x.Workdir, "local/plan.md")) }, ""},
		{"a new file", func() { put(x.Workdir, "draft.txt", "草稿") }, "draft.txt"},
		{"committed", func() { d.git(t, x.Workdir, "add", "-A"); d.git(t, x.Workdir, "commit", "-qm", "草稿") }, "1 个提交还没合进主线"},
		{"merged", func() { d.merge(t, x) }, ""},
		{"put aside", func() { put(x.Workdir, "draft.txt", "改"); d.git(t, x.Workdir, "stash", "push", "-q") }, "git stash"},
		{"thrown away", func() { d.git(t, d.app, "stash", "clear") }, ""},
		{"a file git knows", func() { put(x.Workdir, "draft.txt", "只改了内容") }, "没提交的改动 1 个文件：draft.txt"},
		{"changed on", func() { put(x.Workdir, "draft.txt", "又改了内容") }, "没提交的改动 1 个文件：draft.txt"},
		{"undone", func() { d.git(t, x.Workdir, "checkout", "-q", "--", "draft.txt") }, ""},
		{"marked as unchanged", func() { d.git(t, x.Workdir, "update-index", "--assume-unchanged", "draft.txt") }, "不看改动"},
		{"and not any more", func() { d.git(t, x.Workdir, "update-index", "--no-assume-unchanged", "draft.txt") }, ""},
		{"locked", func() { d.git(t, d.app, "worktree", "lock", x.Workdir) }, "锁住"},
		{"unlocked", func() { d.git(t, d.app, "worktree", "unlock", x.Workdir) }, ""},
		{"half merged", func() { writeFile(t, filepath.Join(own, "MERGE_HEAD"), "x") }, "做到一半"},
		{"merged after all", func() { _ = os.Remove(filepath.Join(own, "MERGE_HEAD")) }, ""},
		{"on no branch", func() {
			d.git(t, x.Workdir, "checkout", "-q", "--detach")
			d.git(t, x.Workdir, "commit", "-q", "--allow-empty", "-m", "游离")
		}, "不在任何分支上"},
		{"back on it", func() { d.git(t, x.Workdir, "checkout", "-q", x.Branch) }, ""},
	} {
		c.do()
		it := d.item(t, x.ID)
		got := strings.Join(slices.Concat(it.Loses, it.Unmerged), "；")
		if c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if j, err := d.m.judge(context.Background(), x.ID, false); err != nil || j.mark != it.Seen {
			t.Errorf("%s: the list says something else than a look of its own: %+v %v", c.name, j, err)
		}
	}
	d.m.looked.mu.Lock()
	was, ok := d.m.looked.seen[x.Workdir]
	was.held.loses = []string{made}
	d.m.looked.seen[x.Workdir] = was
	d.m.looked.mu.Unlock()
	if it := d.item(t, x.ID); !ok || !slices.Contains(it.Loses, made) {
		t.Errorf("looked into again although nothing changed: %+v", it)
	}
	if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); !o.Done {
		t.Errorf("cleaning went by what the list had found: %+v", o)
	}
	if n := len(d.m.looked.seen) + len(d.m.sizes.of); n != 0 {
		t.Errorf("%d folders remembered that are gone", n)
	}
}

// What cannot be looked into is never on the list as safe, not even when it was the time before, and that is not
// remembered either.
func TestWhatCannotBeToldIsNotSafeToClean(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	d := newTidy(t)
	d.ignoring(t, "/local/")
	x := d.over(t, "x")
	putFile(t, filepath.Join(d.app, "local", "in", "a.md"), "甲")
	putFile(t, filepath.Join(x.Workdir, "local", "in", "a.md"), "甲")
	own, common, err := gitDirs(x.Workdir)
	if err != nil {
		t.Fatal(err)
	}
	shut := func(p string) (do, undo func()) {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		undo = func() { _ = os.Chmod(p, fi.Mode().Perm()) }
		t.Cleanup(undo)
		return func() { _ = os.Chmod(p, 0) }, undo
	}
	for name, p := range map[string]string{
		"an ignored folder": filepath.Join(x.Workdir, "local", "in"),
		"an ignored file":   filepath.Join(x.Workdir, "local", "in", "a.md"),
		"git's index":       filepath.Join(own, "index"),
		"the worktree":      own,
		"the branches":      filepath.Join(common, "refs", "heads"),
		"the commits":       filepath.Join(common, "objects"),
	} {
		do, undo := shut(p)
		if it := d.item(t, x.ID); it.State != protocol.CleanReady {
			t.Fatalf("%s, before: %+v", name, it)
		}
		do()
		for _, it := range []protocol.CleanItem{d.item(t, x.ID), d.item(t, x.ID), d.looked(t, x.ID, 0)} {
			if it.State != protocol.CleanCareful && it.State != protocol.CleanBusy {
				t.Errorf("%s cannot be read, but it is %s: %+v", name, it.State, it)
			}
		}
		if o := d.clean(t, protocol.CleanPick{TaskID: x.ID}); o.Done {
			t.Errorf("%s: cleaned", name)
		}
		undo()
		d.intact(t, name, x)
	}
	// Out of time: no list at all rather than half of one.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if list, err := d.m.Cleanable(ctx, "work", false); err == nil {
		t.Errorf("%+v", list)
	}
	if it := d.item(t, x.ID); it.State != protocol.CleanReady {
		t.Errorf("in the end: %+v", it)
	}
}

func TestTheListDoesNotWaitForSizes(t *testing.T) {
	d := newTidy(t)
	x := d.over(t, "x")
	// Whoever measures has its hands full.
	d.m.sizes.gate.in += 100
	it := d.item(t, x.ID)
	if it.State != protocol.CleanReady || it.Folder == "" || it.Bytes != 0 || !it.Sizing {
		t.Errorf("%+v", it)
	}
	d.m.sizes.gate.mu.Lock()
	d.m.sizes.gate.in -= 100
	d.m.sizes.gate.mu.Unlock()
	eventuallyTrue(t, "it is measured", func() bool { it = d.item(t, x.ID); return !it.Sizing })
	if it.Bytes == 0 {
		t.Errorf("%+v", it)
	}
}

// What git lists of the ignored files leaves out none, however folders and rules are nested.
func TestNoIgnoredFileIsOverlooked(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	gitRepo(t, src)
	dir := filepath.Join(t.TempDir(), "w")
	if _, err := git(ctx, src, nil, "worktree", "add", "-q", "-b", "w", dir); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, ".gitignore"), "/whole/\nparts/*\n!parts/kept/\nparts/kept/*.md\n*.tmp\nnode_modules/\n*.sock\n")
	putFile(t, filepath.Join(dir, "inner", ".gitignore"), "*\n!.gitignore\n")
	want := []string{"whole/a.md", "whole/deep/b.md", "parts/c.md", "parts/kept/d.md", "only/ignored/e.tmp", "new/f.tmp", "inner/g.md", "inner/deep/h.md",
		"whole/tracked/i.md", "whole/.env", "名字/有 空格.tmp", "whole/program.md"}
	for _, f := range want {
		putFile(t, filepath.Join(dir, f), f)
	}
	writeFile(t, filepath.Join(dir, "whole", "program.md"), "\x7fELF")
	// None of these is worth keeping or ignored.
	for _, f := range []string{"whole/node_modules/x/index.js", "node_modules/y/index.js", "whole/made.log", "whole/build/z.js", "new/seen.txt", "whole/tracked/in.md"} {
		putFile(t, filepath.Join(dir, f), f)
	}
	writeFile(t, filepath.Join(dir, "whole", "program"), "\x7fELF and more")
	putFile(t, filepath.Join(src, "whole", "both.md"), "一样")
	putFile(t, filepath.Join(dir, "whole", "both.md"), "一样")
	for _, repo := range []string{"whole/repo", "whole/deep/bare-of-files"} {
		if _, err := git(ctx, dir, nil, "init", "-q", repo); err != nil {
			t.Fatal(err)
		}
		want = append(want, repo+"/.git/")
	}
	putFile(t, filepath.Join(dir, "whole/repo/j.md"), "j")
	want = append(want, "whole/repo/j.md")
	if _, err := git(ctx, dir, nil, "add", "-f", ".gitignore", "inner/.gitignore", "whole/tracked/in.md"); err != nil {
		t.Fatal(err)
	}
	d := readDisk(ctx, dir)
	if d.err != nil || d.ignoredErr != nil {
		t.Fatal(d.err, d.ignoredErr)
	}
	got := d.worthKeeping(ctx, src, dir)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	if !slices.Equal(d.fresh, []string{"new/seen.txt"}) {
		t.Errorf("new files: %q", d.fresh)
	}
}

// Sixty finished tasks with what theirs leave behind: dependencies, and in one of them thousands of ignored files. It
// takes a while to make and only tells how long the list takes. RIFT_CLEAN_BENCH=3000 go test -v -run TestSixtyToClean
// has each depend on that many files.
func TestSixtyToClean(t *testing.T) {
	deps, err := strconv.Atoi(os.Getenv("RIFT_CLEAN_BENCH"))
	if err != nil {
		t.Skip("only on demand")
	}
	d := newTidy(t)
	writeFile(t, filepath.Join(d.app, ".gitignore"), "node_modules/\n/bin/\n")
	d.git(t, d.app, "add", "-A")
	d.git(t, d.app, "commit", "-qm", "忽略")
	var all []protocol.Task
	for i := range 60 {
		all = append(all, d.over(t, fmt.Sprintf("x%d", i)))
	}
	for i, x := range all {
		for k := range deps {
			p := filepath.Join(x.Workdir, "node_modules", fmt.Sprintf("p%d", k/10), fmt.Sprintf("f%d.js", k))
			if k%10 == 0 {
				if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			writeFile(t, p, "x")
		}
		n := 100
		if i == 0 {
			n = 9000
		}
		if err := os.MkdirAll(filepath.Join(x.Workdir, "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
		for k := range n {
			writeFile(t, filepath.Join(x.Workdir, "bin", fmt.Sprintf("f%d.go", k)), "package x")
		}
	}
	for range 3 {
		began := time.Now()
		list, err := d.m.Cleanable(context.Background(), "work", false)
		if err != nil || len(list.Items) != 60 {
			t.Fatal(len(list.Items), err)
		}
		t.Logf("%d tasks in %v", len(list.Items), time.Since(began).Round(time.Millisecond))
	}
}
