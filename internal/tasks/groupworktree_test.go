package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(context.Background(), dir, []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"},
		append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// devGroup is a project group of repositories a, b and c next to instructions and shared folders. a's local main is
// behind origin's; b has dev on origin; c has no origin.
func devGroup(t *testing.T) (*env, string) {
	t.Helper()
	e, _ := groupEnv(t)
	dir := filepath.Join(realDir(t, filepath.Dir(e.workdir)), "dev")
	for _, n := range []string{"a", "b", "c"} {
		gitRepo(t, filepath.Join(dir, n))
	}
	for n, main := range map[string]string{"a": "main", "b": "main"} {
		at := filepath.Join(dir, n)
		old := gitIn(t, at, "rev-parse", "HEAD")
		writeFile(t, filepath.Join(at, "newer.txt"), "远端更新\n")
		gitIn(t, at, "add", "-A")
		gitIn(t, at, "commit", "-qm", "newer")
		gitIn(t, at, "update-ref", "refs/remotes/origin/"+main, "HEAD")
		gitIn(t, at, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/"+main)
		gitIn(t, at, "reset", "-q", "--hard", old)
	}
	b := filepath.Join(dir, "b")
	gitIn(t, b, "switch", "-qc", "dev")
	writeFile(t, filepath.Join(b, "dev.txt"), "dev\n")
	gitIn(t, b, "add", "-A")
	gitIn(t, b, "commit", "-qm", "dev")
	gitIn(t, b, "update-ref", "refs/remotes/origin/dev", "HEAD")
	gitIn(t, b, "switch", "-q", "main")
	gitIn(t, b, "branch", "-qD", "dev")
	writeFile(t, filepath.Join(dir, "agent.md"), "规范\n")
	writeFile(t, filepath.Join(dir, ".DS_Store"), "")
	writeFile(t, filepath.Join(mkdir(t, filepath.Join(dir, ".claude")), "settings.json"), "{}\n")
	writeFile(t, filepath.Join(mkdir(t, filepath.Join(dir, "docs")), "a.md"), "文档\n")
	mkdir(t, filepath.Join(dir, cloneTemp+"d"))
	if _, err := e.wd.Add(dir); err != nil {
		t.Fatal(err)
	}
	e.workdir = dir
	return e, dir
}

func (e *env) groupTask(t *testing.T, wt protocol.NewWorktree) protocol.Task {
	t.Helper()
	task, err := e.createIn(Creator{}, &wt, false)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	return task
}

func names(t *testing.T, dir string) string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return strings.Join(out, " ")
}

func TestGroupWorktreeOptions(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	writeFile(t, filepath.Join(dir, "c", "draft.txt"), "草稿\n")
	gitIn(t, mkdir(t, filepath.Join(dir, "empty")), "init", "-q")
	bases := func() string {
		opts, err := e.m.WorktreeOptions(ctx, Creator{}, dir)
		if err != nil || !opts.OK || len(opts.Repos) != 4 {
			t.Fatalf("options = %+v %v", opts, err)
		}
		if !opts.Repos[2].HasChanges || opts.Repos[0].HasChanges || opts.Repos[3].Reason == "" || opts.Repos[0].Current != "main" {
			t.Fatalf("options = %+v", opts.Repos)
		}
		var out []string
		for _, o := range opts.Repos[:3] {
			out = append(out, fmt.Sprint(o.Name, "=", o.Base, " ", o.NoDefault))
		}
		return strings.Join(out, ", ")
	}
	if got := bases(); got != "a=origin/main false, b=origin/main false, c= false" {
		t.Fatalf("without a default branch: %s", got)
	}
	for branch, want := range map[string]string{
		"dev":        "a=origin/main true, b=origin/dev false, c= true",
		"main":       "a=origin/main false, b=origin/main false, c=main false",
		"origin/dev": "a=origin/main true, b=origin/dev false, c= true",
	} {
		if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: dir, DefaultBranch: &branch}); err != nil {
			t.Fatal(err)
		}
		if got := bases(); got != want {
			t.Errorf("default %s: %s, want %s", branch, got, want)
		}
	}
	if opts, err := e.m.WorktreeOptions(ctx, Creator{UserID: "u_amy"}, dir); err == nil && opts.OK {
		t.Fatalf("a shared user may make worktrees: %+v", opts)
	}
}

func TestGroupTaskGetsAWorktreeOfEachRepository(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	branch := "dev"
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: dir, DefaultBranch: &branch, InitScript: "ls > ran.txt"}); err != nil {
		t.Fatal(err)
	}
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/g"})
	if task.WorktreeOf != dir || task.Branch != "rift/g" || filepath.Dir(filepath.Dir(task.Workdir)) != e.opt.WorktreeRoot ||
		!slices.Equal(task.WorktreeRepos, []protocol.TaskRepo{{Name: "a", Base: "origin/main"}, {Name: "b", Base: "origin/dev"}, {Name: "c"}}) {
		t.Fatalf("task = %+v", task)
	}
	if got := names(t, task.Workdir); got != ".claude a agent.md b c docs ran.txt" {
		t.Fatalf("folder holds %s", got)
	}
	if readFile(t, filepath.Join(task.Workdir, "a", "newer.txt")) != "远端更新\n" || readFile(t, filepath.Join(task.Workdir, "b", "dev.txt")) != "dev\n" {
		t.Fatal("worktrees do not start from the default branches")
	}
	writeFile(t, filepath.Join(task.Workdir, "agent.md"), "改过\n")
	if readFile(t, filepath.Join(dir, "agent.md")) != "改过\n" {
		t.Fatal("agent.md is a copy, want the group's own")
	}
	again, err := e.st.Task(ctx, task.ID)
	if err != nil || !slices.Equal(again.WorktreeRepos, task.WorktreeRepos) {
		t.Fatalf("stored = %+v %v", again, err)
	}
	if at, err := e.m.TerminalDir(ctx, task.ID); err != nil || at != task.Workdir {
		t.Fatalf("terminal = %s %v", at, err)
	}

	gitIn(t, filepath.Join(task.Workdir, "a"), "switch", "-qc", "other")
	gitIn(t, filepath.Join(task.Workdir, "b"), "switch", "-q", "--detach")
	g, err := e.m.Git(ctx, task.ID)
	if err != nil || !g.Worktree || len(g.Repos) != 3 || g.Repos[0].Branch != "other" || g.Repos[1].Commit == "" || g.Repos[2].Branch != "rift/g" {
		t.Fatalf("git = %+v %v", g, err)
	}
}

func TestGroupTaskWithChosenRepositories(t *testing.T) {
	e, dir := devGroup(t)
	writeFile(t, filepath.Join(dir, "c", "draft.txt"), "草稿\n")
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/some", Repos: []protocol.NewWorktreeRepo{
		{Name: "c", Base: "main", CarryChanges: true}, {Name: "b", Base: "main"}}})
	if got := names(t, task.Workdir); got != ".claude agent.md b c docs" {
		t.Fatalf("folder holds %s", got)
	}
	if readFile(t, filepath.Join(task.Workdir, "c", "draft.txt")) != "草稿\n" || !missing(filepath.Join(task.Workdir, "b", "newer.txt")) {
		t.Fatal("want c's changes along and b from its local main")
	}
	if hasBranch(t, filepath.Join(dir, "a"), "rift/some") {
		t.Fatal("a was not chosen")
	}
}

func TestGroupTaskIsAllOrNothing(t *testing.T) {
	e, dir := devGroup(t)
	gitIn(t, filepath.Join(dir, "c"), "branch", "taken")
	one := func(r protocol.NewWorktreeRepo) []protocol.NewWorktreeRepo { return []protocol.NewWorktreeRepo{r} }
	for name, c := range map[string]struct {
		wt   protocol.NewWorktree
		want string
	}{
		"a branch one has":    {protocol.NewWorktree{Branch: "taken"}, "c：分支 taken 已存在"},
		"an unknown one":      {protocol.NewWorktree{Branch: "x", Repos: one(protocol.NewWorktreeRepo{Name: "zz"})}, "zz"},
		"a path":              {protocol.NewWorktree{Branch: "x", Repos: one(protocol.NewWorktreeRepo{Name: "../proj"})}, "../proj"},
		"a folder with none":  {protocol.NewWorktree{Branch: "x", Repos: one(protocol.NewWorktreeRepo{Name: "docs"})}, "docs"},
		"one twice":           {protocol.NewWorktree{Branch: "x", Repos: []protocol.NewWorktreeRepo{{Name: "a"}, {Name: "a"}}}, "重复"},
		"a missing base":      {protocol.NewWorktree{Branch: "x", Repos: one(protocol.NewWorktreeRepo{Name: "a", Base: "nope"})}, "a：找不到分支"},
		"changes from others": {protocol.NewWorktree{Branch: "x", Repos: one(protocol.NewWorktreeRepo{Name: "a", Base: "origin/main", CarryChanges: true})}, "a：只有基于当前分支"},
	} {
		var ue *UserError
		if _, err := e.createIn(Creator{}, &c.wt, false); !errors.As(err, &ue) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if _, err := e.createIn(Creator{UserID: "u_amy"}, &protocol.NewWorktree{Branch: "x"}, false); err == nil {
		t.Error("a shared user made worktrees")
	}

	// b fails while git is at work: its hook refuses the checkout.
	hook := filepath.Join(dir, "b", ".git", "hooks", "post-checkout")
	mkdir(t, filepath.Dir(hook))
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var ge *GitError
	if _, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/half"}, false); !errors.As(err, &ge) || !strings.HasPrefix(err.Error(), "b：") {
		t.Fatalf("a failing repository = %v", err)
	}
	for _, n := range []string{"a", "b", "c"} {
		at := filepath.Join(dir, n)
		if hasBranch(t, at, "rift/half") || hasBranch(t, at, "x") || strings.Count(gitIn(t, at, "worktree", "list", "--porcelain"), "worktree ") != 1 {
			t.Errorf("%s keeps something of a task that was not made", n)
		}
	}
	if left := worktrees(t, e.opt.WorktreeRoot); len(left) != 0 {
		t.Fatalf("folders left: %v", left)
	}
	if readFile(t, filepath.Join(dir, "docs", "a.md")) != "文档\n" {
		t.Fatal("undoing went through a link")
	}
}

func TestArchiveDeletesAGroupTasksFolder(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/g"})
	st, err := e.m.WorktreeStatus(ctx, task.ID)
	// a and b start from an origin their local main is behind: nothing new on them all the same.
	if err != nil || !st.Exists || st.HasChanges || !st.BranchMerged || st.Blocker != "" || len(st.Repos) != 3 || len(st.ExtraFiles) != 0 {
		t.Fatalf("status = %+v %v", st, err)
	}
	b := filepath.Join(task.Workdir, "b")
	writeFile(t, filepath.Join(b, "work.txt"), "做完\n")
	gitIn(t, b, "add", "-A")
	gitIn(t, b, "commit", "-qm", "work")
	writeFile(t, filepath.Join(task.Workdir, "c", "draft.txt"), "草稿\n")
	writeFile(t, filepath.Join(task.Workdir, "notes.txt"), "笔记\n")
	st, err = e.m.WorktreeStatus(ctx, task.ID)
	want := []protocol.RepoWorktreeStatus{{Name: "a", BranchMerged: true}, {Name: "b"}, {Name: "c", HasChanges: true, BranchMerged: true}}
	if err != nil || !st.HasChanges || st.BranchMerged || !slices.Equal(st.Repos, want) || !slices.Equal(st.ExtraFiles, []string{"notes.txt"}) {
		t.Fatalf("status = %+v %v", st, err)
	}
	if got, err := e.m.ArchiveWithWorktree(ctx, task.ID); err != nil || !got.Archived {
		t.Fatalf("archive = %+v %v", got, err)
	}
	if !missing(task.Workdir) {
		t.Fatal("folder left behind")
	}
	for n, kept := range map[string]bool{"a": false, "b": true, "c": false} {
		at := filepath.Join(dir, n)
		if hasBranch(t, at, "rift/g") != kept || registered(t, at, filepath.Join(task.Workdir, n)) {
			t.Errorf("%s: branch kept %v, want %v", n, !kept, kept)
		}
	}
	if readFile(t, filepath.Join(dir, "docs", "a.md")) != "文档\n" || readFile(t, filepath.Join(dir, ".claude", "settings.json")) != "{}\n" {
		t.Fatal("deleting went through a link")
	}
}

func TestArchiveGroupTaskDeletesNothingWhenOneIsBlocked(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/g"})
	c := filepath.Join(task.Workdir, "c")
	gitIn(t, filepath.Join(dir, "c"), "worktree", "remove", "--force", c)
	mkdir(t, c)
	var ce *ConflictError
	if _, err := e.m.ArchiveWithWorktree(ctx, task.ID); !errors.As(err, &ce) || !strings.HasPrefix(ce.Msg, "c ") {
		t.Fatalf("archive = %v", err)
	}
	if missing(filepath.Join(task.Workdir, "a", "kept.txt")) {
		t.Fatal("a went although c could not")
	}
	// Asking again after a part is gone goes on with the rest.
	if err := os.Remove(c); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.ArchiveWithWorktree(ctx, task.ID); err != nil || !missing(task.Workdir) {
		t.Fatalf("archive again = %v", err)
	}
}

func TestDeleteGroupTask(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	kept := e.groupTask(t, protocol.NewWorktree{Branch: "rift/kept"})
	writeFile(t, filepath.Join(kept.Workdir, "a", "draft.txt"), "草稿\n")
	resp, err := e.m.Delete(ctx, kept.ID, DeleteOptions{Worktree: true, KeepDirty: true})
	if err != nil || resp.Worktree == nil || resp.Worktree.State != protocol.FolderKept || missing(kept.Workdir) {
		t.Fatalf("delete with changes = %+v %v", resp.Worktree, err)
	}
	gone := e.groupTask(t, protocol.NewWorktree{Branch: "rift/gone"})
	// A repository the user took out of the group must not keep the folder forever.
	if err := os.RemoveAll(filepath.Join(dir, "c")); err != nil {
		t.Fatal(err)
	}
	resp, err = e.m.Delete(ctx, gone.ID, DeleteOptions{Worktree: true})
	if err != nil || resp.Worktree == nil || resp.Worktree.State != protocol.FolderDeleted || !missing(gone.Workdir) || hasBranch(t, filepath.Join(dir, "a"), "rift/gone") {
		t.Fatalf("delete = %+v %v", resp.Worktree, err)
	}
}

func TestGroupTaskForksInPlaceOnly(t *testing.T) {
	e, _ := devGroup(t)
	ctx := context.Background()
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/g"})
	opts, err := e.m.ForkOptions(ctx, Creator{}, task.ID)
	if err != nil || opts.WorktreeOK || !strings.Contains(opts.WorktreeReason, "项目组") {
		t.Fatalf("fork options = %+v %v", opts, err)
	}
	fork := e.fork(t, task.ID, e.turnEnds(t, task.ID)[0])
	if fork.Workdir != task.Workdir || !slices.Equal(fork.WorktreeRepos, task.WorktreeRepos) {
		t.Fatalf("fork = %+v", fork)
	}
	if st, err := e.m.WorktreeStatus(ctx, task.ID); err != nil || st.Blocker == "" {
		t.Fatalf("status with a fork in the folder = %+v %v", st, err)
	}
}

func TestGroupTaskFilesFollowOnlyTheGroupsLinks(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/g"})
	secret := filepath.Join(filepath.Dir(dir), "secret.txt")
	writeFile(t, secret, "秘密\n")
	for link, to := range map[string]string{"out.txt": secret, "other.md": filepath.Join(dir, "agent.md")} {
		if err := os.Symlink(to, filepath.Join(task.Workdir, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(secret, filepath.Join(dir, "docs", "leak.txt")); err != nil {
		t.Fatal(err)
	}
	list, err := e.m.ListFiles(ctx, task.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]protocol.FileKind{}
	for _, f := range list.Entries {
		kinds[f.Name] = f.Kind
	}
	for n, want := range map[string]protocol.FileKind{"a": protocol.FileDir, "docs": protocol.FileDir, ".claude": protocol.FileDir,
		"agent.md": protocol.FileRegular, "out.txt": protocol.FileOther, "other.md": protocol.FileOther} {
		if kinds[n] != want {
			t.Errorf("%s is %q, want %q", n, kinds[n], want)
		}
	}
	for rel, want := range map[string]string{"agent.md": "规范\n", "docs/a.md": "文档\n", "a/kept.txt": "原样\n"} {
		if f, err := e.m.ReadFile(ctx, task.ID, rel); err != nil || f.Text != want {
			t.Errorf("%s = %q %v", rel, f.Text, err)
		}
	}
	if sub, err := e.m.ListFiles(ctx, task.ID, "docs"); err != nil || len(sub.Entries) != 2 {
		t.Errorf("docs = %+v %v", sub, err)
	}
	// A link of the right name that leads elsewhere is not the group's.
	agentMD := filepath.Join(task.Workdir, "agent.md")
	if err := errors.Join(os.Remove(agentMD), os.Symlink(secret, agentMD)); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"out.txt", "other.md", "docs/leak.txt", "agent.md"} {
		if f, err := e.m.ReadFile(ctx, task.ID, rel); err == nil {
			t.Errorf("%s opened: %q", rel, f.Text)
		}
	}
}

// A single repository's branch from an origin the local one is behind has nothing new either.
func TestArchiveDeletesAnUntouchedBranchFromOrigin(t *testing.T) {
	e, dir := devGroup(t)
	e.workdir = filepath.Join(dir, "b")
	for _, base := range []string{"origin/main", "origin/dev"} {
		task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/one", Base: base})
		if task.WorktreeBase != base || len(task.WorktreeRepos) != 0 {
			t.Fatalf("task = %+v", task)
		}
		if _, err := e.m.ArchiveWithWorktree(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		if hasBranch(t, e.workdir, "rift/one") {
			t.Fatalf("a branch from %s with nothing new was kept", base)
		}
	}
}

// Work merged on origin is safe there although neither the local HEAD nor the branch it started from has it.
func TestArchiveDeletesABranchMergedOnOrigin(t *testing.T) {
	e, dir := devGroup(t)
	e.workdir = filepath.Join(dir, "a")
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/one", Base: "main"})
	gitIn(t, task.Workdir, "commit", "-q", "--allow-empty", "-m", "work")
	if st, err := e.m.WorktreeStatus(context.Background(), task.ID); err != nil || st.BranchMerged {
		t.Fatalf("before the merge = %+v %v", st, err)
	}
	gitIn(t, e.workdir, "update-ref", "refs/remotes/origin/main", "rift/one")
	if _, err := e.m.ArchiveWithWorktree(context.Background(), task.ID); err != nil {
		t.Fatal(err)
	}
	if hasBranch(t, e.workdir, "rift/one") {
		t.Fatal("the merged branch was kept")
	}
}
