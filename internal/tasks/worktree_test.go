package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gitRepo makes a repository with one commit: kept.txt and gone.txt tracked, *.log ignored.
func gitRepo(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		if _, err := git(context.Background(), dir, []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"},
			append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "init.defaultBranch=main"}, args...)...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	run("init", "-q")
	writeFile(t, filepath.Join(dir, "kept.txt"), "原样\n")
	writeFile(t, filepath.Join(dir, "gone.txt"), "要删\n")
	writeFile(t, filepath.Join(dir, ".gitignore"), "*.log\n")
	run("add", "-A")
	run("commit", "-qm", "first")
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

// muddle leaves src with a staged edit, an unstaged edit, a deletion, an untracked and an ignored file.
func muddle(t *testing.T, src string) string {
	t.Helper()
	writeFile(t, filepath.Join(src, "kept.txt"), "改过\n")
	if _, err := git(context.Background(), src, nil, "add", "kept.txt"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(src, "kept.txt"), "又改过\n")
	if err := os.Remove(filepath.Join(src, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(src, "new.txt"), "新文件\n")
	writeFile(t, filepath.Join(src, "debug.log"), "忽略\n")
	status, err := git(context.Background(), src, nil, "status", "--porcelain")
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func TestAddWorktreeCarriesChanges(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "proj")
	gitRepo(t, src)
	before := muddle(t, src)
	dst := worktreeDir(filepath.Join(t.TempDir(), "worktrees"), src, "rift/fix")
	if err := addWorktree(ctx, src, dst, "rift/fix", "HEAD", true); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"kept.txt": "又改过\n", "gone.txt": "<missing>", "new.txt": "新文件\n", "debug.log": "<missing>"} {
		if got := readFile(t, filepath.Join(dst, name)); got != want {
			t.Errorf("worktree %s = %q, want %q", name, got, want)
		}
	}
	if branch, _ := git(ctx, dst, nil, "branch", "--show-current"); branch != "rift/fix" {
		t.Errorf("branch %q", branch)
	}
	// The changes stay uncommitted in the worktree; the source keeps its index and files.
	if status, _ := git(ctx, dst, nil, "status", "--porcelain"); !strings.Contains(status, " M kept.txt") || !strings.Contains(status, "?? new.txt") {
		t.Errorf("worktree status %q", status)
	}
	if after, _ := git(ctx, src, nil, "status", "--porcelain"); after != before {
		t.Errorf("source status %q, was %q", after, before)
	}
	if got := readFile(t, filepath.Join(src, "debug.log")); got != "忽略\n" {
		t.Errorf("source ignored file %q", got)
	}
}

func TestAddWorktreeWithoutChanges(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "proj")
	gitRepo(t, src)
	muddle(t, src)
	dst := filepath.Join(t.TempDir(), "wt")
	if err := addWorktree(ctx, src, dst, "plain", "HEAD", false); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dst, "kept.txt")) != "原样\n" || readFile(t, filepath.Join(dst, "new.txt")) != "<missing>" {
		t.Fatal("worktree does not match HEAD")
	}
	if status, _ := git(ctx, dst, nil, "status", "--porcelain"); status != "" {
		t.Fatalf("worktree status %q", status)
	}
}

// A worktree that fails halfway leaves neither its folder nor its branch behind.
func TestAddWorktreeRollsBack(t *testing.T) {
	ctx := context.Background()
	src := filepath.Join(t.TempDir(), "proj")
	gitRepo(t, src)
	dst := filepath.Join(t.TempDir(), "wt")
	// A tree from another repository makes read-tree fail after the worktree exists.
	other := filepath.Join(t.TempDir(), "other")
	gitRepo(t, other)
	writeFile(t, filepath.Join(other, "only-here.txt"), "x\n")
	foreign, err := changesTree(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	err = addWorktreeTree(ctx, src, dst, "half", "HEAD", foreign)
	var ge *GitError
	if !errors.As(err, &ge) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dst); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("worktree folder left: %v", err)
	}
	if _, err := git(ctx, src, nil, "rev-parse", "--verify", "--quiet", "refs/heads/half"); err == nil {
		t.Error("branch left")
	}
	if list, _ := git(ctx, src, nil, "worktree", "list"); strings.Contains(list, dst) {
		t.Errorf("worktree still listed: %s", list)
	}
}

func TestWorktreeBlocker(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	gitRepo(t, repo)
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(base, "plain")
	if err := os.Mkdir(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(base, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := git(ctx, empty, nil, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{repo: "", sub: "根目录", plain: "不是 git 仓库", empty: "还没有提交"} {
		if got := worktreeBlocker(ctx, dir); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", filepath.Base(dir), got, want)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if got := worktreeBlocker(ctx, repo); got != "这台设备没有安装 git" {
		t.Errorf("no git: %q", got)
	}
}

func TestCheckBranch(t *testing.T) {
	ctx := context.Background()
	repo := filepath.Join(t.TempDir(), "repo")
	gitRepo(t, repo)
	if _, err := git(ctx, repo, nil, "branch", "taken"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, want string
	}{
		{"rift/fix-login_2.0", ""},
		{"-x", "不能以 -"},
		{"a b", "只能用"},
		{"a;rm", "只能用"},
		{strings.Repeat("a", 65), "最长 64"},
		{"a..b", "不合法"},
		{"a.lock", "不合法"},
		{"taken", "已存在"},
	} {
		err := checkBranch(ctx, repo, tc.name)
		var ue *UserError
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%q: %v", tc.name, err)
		case tc.want != "" && (!errors.As(err, &ue) || !strings.Contains(ue.Msg, tc.want)):
			t.Errorf("%q: %v, want %q", tc.name, err, tc.want)
		}
	}
}

func TestWorktreeDir(t *testing.T) {
	a := worktreeDir("/w", "/x/proj", "rift/fix")
	b := worktreeDir("/w", "/y/proj", "rift/fix")
	if filepath.Base(a) != "rift-fix" || !strings.HasPrefix(a, "/w/proj-") || filepath.Dir(a) == filepath.Dir(b) {
		t.Fatalf("%s %s", a, b)
	}
}

// branchy gives the repository in dir a feature branch one commit ahead, a remote-tracking origin/dev at that
// commit and origin's HEAD alias, and returns the feature commit.
func branchy(t *testing.T, dir string) string {
	t.Helper()
	ctx := context.Background()
	env := []string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	id := []string{"-c", "user.name=t", "-c", "user.email=t@example.com"}
	run := func(args ...string) string {
		t.Helper()
		out, err := git(ctx, dir, env, append(id, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("switch", "-q", "-c", "feature")
	writeFile(t, filepath.Join(dir, "feature.txt"), "新功能\n")
	run("add", "feature.txt")
	run("commit", "-qm", "feature")
	head := run("rev-parse", "HEAD")
	run("switch", "-q", "main")
	run("remote", "add", "origin", "https://example.invalid/rift.git")
	run("update-ref", "refs/remotes/origin/dev", head)
	run("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/dev")
	return head
}

func TestListBranches(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	gitRepo(t, dir)
	head := branchy(t, dir)
	current, all, err := listBranches(ctx, dir)
	if err != nil || current != "main" || strings.Join(all, " ") != "feature main origin/dev" {
		t.Fatalf("listBranches = %q %v %v", current, all, err)
	}
	if _, err := git(ctx, dir, nil, "checkout", "-q", head); err != nil {
		t.Fatal(err)
	}
	if current, _, err := listBranches(ctx, dir); err != nil || current != "" {
		t.Fatalf("detached: current %q %v", current, err)
	}
}

func TestResolveBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	gitRepo(t, dir)
	branchy(t, dir)
	for base, want := range map[string]string{"": "HEAD", "main": "refs/heads/main", "origin/dev": "refs/remotes/origin/dev"} {
		if got, err := resolveBase(ctx, dir, base); err != nil || got != want {
			t.Errorf("resolveBase(%q) = %q %v, want %q", base, got, err, want)
		}
	}
	for _, bad := range []string{"nope", "-x", "--orphan", "main..feature", "HEAD~1", "main^{tree}", "a b", "@{-1}", "main:kept.txt"} {
		var ue *UserError
		if _, err := resolveBase(ctx, dir, bad); !errors.As(err, &ue) {
			t.Errorf("resolveBase(%q) = %v, want UserError", bad, err)
		}
	}
}

func TestAddWorktreeFromARemoteBranch(t *testing.T) {
	ctx := context.Background()
	src := t.TempDir()
	gitRepo(t, src)
	head := branchy(t, src)
	dst := filepath.Join(t.TempDir(), "wt")
	if err := addWorktree(ctx, src, dst, "rift/r", "refs/remotes/origin/dev", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := git(ctx, dst, nil, "rev-parse", "HEAD"); got != head {
		t.Fatalf("worktree at %q, want %q", got, head)
	}
	if readFile(t, filepath.Join(dst, "feature.txt")) != "新功能\n" {
		t.Fatal("feature.txt missing from the worktree")
	}
	if up, err := git(ctx, src, nil, "config", "--get", "branch.rift/r.remote"); err == nil {
		t.Fatalf("new branch tracks %q", up)
	}
}
