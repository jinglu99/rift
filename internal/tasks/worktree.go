package tasks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// gitTimeout bounds each git command riftd runs for a worktree.
const gitTimeout = 30 * time.Second

var (
	branchName = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,64}$`)
	// baseName also admits remote-tracking names such as origin/feature/x, which may run longer than a new branch.
	// Any name git allows for a branch will do: riftd only looks it up, and people name branches in their own language.
	baseName = regexp.MustCompile(`^[^\s\x00-\x20\x7f~^:?*\[\\]{1,200}$`)
)

// maxBranches caps the branch list the new-task page shows.
const maxBranches = 500

// GitError is git's own complaint, shown to the user as is.
type GitError struct{ Msg string }

func (e *GitError) Error() string { return e.Msg }

// git runs one git command in dir without a shell; extra adds environment variables.
func git(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}, extra...)...)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", err
		}
		msg := strings.TrimSpace(errOut.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", &GitError{"git " + args[0] + " 失败：" + msg}
	}
	return strings.TrimSpace(out.String()), nil
}

// worktreeBlocker says why dir cannot get a new worktree, or "" when it can.
func worktreeBlocker(ctx context.Context, dir string) string {
	top, err := git(ctx, dir, nil, "rev-parse", "--show-toplevel")
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "这台设备没有安装 git"
	case err != nil:
		return "任务目录不是 git 仓库"
	}
	a, err1 := filepath.EvalSymlinks(top)
	b, err2 := filepath.EvalSymlinks(dir)
	if err1 != nil || err2 != nil || a != b {
		return "任务目录不是 git 仓库的根目录"
	}
	if _, err := git(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return "仓库还没有提交，不能新建 worktree"
	}
	return ""
}

// dirty reports whether dir has changes git would carry: edits, deletions or untracked files that are not ignored.
func dirty(ctx context.Context, dir string) (bool, error) {
	out, err := git(ctx, dir, nil, "status", "--porcelain", "--untracked-files=all")
	return out != "", err
}

// checkBranch refuses names git or riftd cannot use, and branches that already exist.
func checkBranch(ctx context.Context, dir, name string) error {
	if !branchName.MatchString(name) || strings.HasPrefix(name, "-") {
		return &UserError{"分支名只能用字母、数字和 - _ . /，最长 64 个字符，不能以 - 开头"}
	}
	if _, err := git(ctx, dir, nil, "check-ref-format", "--branch", name); err != nil {
		return &UserError{"分支名不合法：" + name}
	}
	if _, err := git(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
		return &UserError{"分支 " + name + " 已存在"}
	}
	return nil
}

// worktreeDir is where a project's worktree for branch lives: the hash keeps two projects with one name apart.
func worktreeDir(root, project, branch string) string {
	sum := sha256.Sum256([]byte(project))
	return filepath.Join(root, filepath.Base(project)+"-"+hex.EncodeToString(sum[:])[:6], strings.ReplaceAll(branch, "/", "-"))
}

// listBranches returns the branch dir is on ("" when detached), then its local branches and its remote-tracking
// branches without their HEAD aliases.
func listBranches(ctx context.Context, dir string) (string, []string, error) {
	current, err := git(ctx, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		current = ""
	}
	out, err := git(ctx, dir, nil, "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return "", nil, err
	}
	var local, remote []string
	for _, ref := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(ref, "refs/heads/"):
			local = append(local, strings.TrimPrefix(ref, "refs/heads/"))
		case strings.HasPrefix(ref, "refs/remotes/") && !strings.HasSuffix(ref, "/HEAD"):
			remote = append(remote, strings.TrimPrefix(ref, "refs/remotes/"))
		}
	}
	all := append(local, remote...)
	if len(all) > maxBranches {
		all = all[:maxBranches]
	}
	return current, all, nil
}

// lookupName reports whether name can be a branch's, so git reads it as that and not as an option or an expression.
func lookupName(name string) bool {
	return baseName.MatchString(name) && !strings.HasPrefix(name, "-") && !strings.Contains(name, "..") && !strings.Contains(name, "@{")
}

// resolveBase is the ref a new worktree starts from: "" is HEAD, otherwise a local branch, else a remote-tracking one.
func resolveBase(ctx context.Context, dir, base string) (string, error) {
	if base == "" {
		return "HEAD", nil
	}
	if !lookupName(base) {
		return "", &UserError{"找不到分支：" + base}
	}
	for _, ref := range []string{"refs/heads/" + base, "refs/remotes/" + base} {
		if _, err := git(ctx, dir, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref, nil
		}
	}
	return "", &UserError{"找不到分支：" + base}
}

// addWorktree checks out a new branch at start (a ref of src) into dst; carry brings src's uncommitted changes
// along as uncommitted changes, read through a scratch index so src's own index and files stay untouched.
func addWorktree(ctx context.Context, src, dst, branch, start string, carry bool) error {
	tree := ""
	if carry {
		var err error
		if tree, err = changesTree(ctx, src); err != nil {
			return err
		}
	}
	return addWorktreeTree(ctx, src, dst, branch, start, tree)
}

// addWorktreeTree is addWorktree with the changes already written as tree ("" for none). The new branch
// tracks nothing, even when it starts from a remote-tracking branch.
func addWorktreeTree(ctx context.Context, src, dst, branch, start, tree string) (err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("create worktree folder: %w", err)
	}
	if _, err := git(ctx, src, nil, "worktree", "add", "--no-track", "-b", branch, "--", dst, start); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			removeWorktree(context.Background(), src, dst, branch)
		}
	}()
	if tree == "" {
		return nil
	}
	if _, err := git(ctx, dst, nil, "read-tree", "-m", "-u", "HEAD", tree); err != nil {
		return err
	}
	_, err = git(ctx, dst, nil, "reset", "-q")
	return err
}

// changesTree writes src's working files, minus what git ignores, as a tree object.
func changesTree(ctx context.Context, src string) (string, error) {
	scratch, err := os.MkdirTemp("", "rift-index-")
	if err != nil {
		return "", fmt.Errorf("scratch index: %w", err)
	}
	defer os.RemoveAll(scratch)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(scratch, "index")}
	if _, err := git(ctx, src, env, "read-tree", "HEAD"); err != nil {
		return "", err
	}
	if _, err := git(ctx, src, env, "add", "-A"); err != nil {
		return "", err
	}
	return git(ctx, src, env, "write-tree")
}

// removeWorktree undoes addWorktree as far as it got.
func removeWorktree(ctx context.Context, src, dst, branch string) {
	_, _ = git(ctx, src, nil, "worktree", "remove", "--force", "--", dst)
	_, _ = git(ctx, src, nil, "branch", "-D", "--", branch)
	_ = os.RemoveAll(dst)
	_, _ = git(ctx, src, nil, "worktree", "prune")
}

// worktreeRegistered reports whether git lists dir as one of project's linked worktrees.
func worktreeRegistered(ctx context.Context, project, dir string) (bool, error) {
	return (*gitNotes)(nil).registered(ctx, project, dir)
}

func (n *gitNotes) registered(ctx context.Context, project, dir string) (bool, error) {
	out, err := n.look(ctx, project, "worktree", "list", "--porcelain")
	if err != nil {
		return false, err
	}
	want := realOrClean(dir)
	var others []string
	for i, line := range strings.Split(out, "\n") {
		p, ok := strings.CutPrefix(line, "worktree ")
		// The first entry is the project's own checkout.
		if !ok || i == 0 {
			continue
		}
		if p == want {
			return true, nil
		}
		others = append(others, p)
	}
	return slices.ContainsFunc(others, func(p string) bool { return realOrClean(p) == want }), nil
}

// realOrClean resolves the links in p, or in the nearest folder above that is still there.
func realOrClean(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if up := filepath.Dir(p); up != p {
		return filepath.Join(realOrClean(up), filepath.Base(p))
	}
	return p
}

// branchMerged reports whether deleting branch loses nothing: it is part of project's HEAD, of origin's main branch, or
// of base, the branch it started from. HEAD alone would keep every branch started from an origin the local one is behind.
func branchMerged(ctx context.Context, project, branch, base string) bool {
	into := []string{"HEAD", "refs/remotes/origin/HEAD"}
	if base != "" {
		if ref, err := resolveBase(ctx, project, base); err == nil {
			into = append(into, ref)
		}
	}
	for _, ref := range into {
		if _, err := git(ctx, project, nil, "merge-base", "--is-ancestor", "refs/heads/"+branch, ref); err == nil {
			return true
		}
	}
	return false
}

// dropWorktree removes project's worktree in dir, changes and all, then deletes branch if it is merged. It leaves the
// project's other worktrees alone: git worktree prune would also take those on a disk that is not connected.
func dropWorktree(ctx context.Context, project, dir, branch, base string, keepBranch bool) error {
	listed, err := worktreeRegistered(ctx, project, dir)
	if err != nil {
		return err
	}
	if listed {
		// Once the folder is gone, an entry an old git cannot take off the list does no harm.
		if _, err := git(ctx, project, nil, "worktree", "remove", "--force", "--", dir); err != nil && !missing(dir) {
			return err
		}
	}
	if !keepBranch && branch != "" && branchMerged(ctx, project, branch, base) {
		// -d would only compare with HEAD. -D still refuses a branch another worktree has checked out.
		_, _ = git(ctx, project, nil, "branch", "-D", "--", branch)
	}
	return nil
}
