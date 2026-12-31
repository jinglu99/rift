package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"rift/internal/protocol"
)

// repoWorkers is how many of a project group's repositories git works on at the same time.
const repoWorkers = 4

// repoPlan is one repository of a project group's planned worktrees.
type repoPlan struct {
	name, base, start string
	carry             bool
}

// eachRepo runs f for 0..n-1, a few at a time, and waits for all of them.
func eachRepo(n int, f func(i int)) { eachOf(n, repoWorkers, f) }

// eachOf calls f for 0 to n-1, at most workers of them at the same time.
func eachOf(n, workers int, f func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(n, workers) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				f(i)
			}
		})
	}
	wg.Wait()
}

// inRepoNamed says which repository of the group err is about.
func inRepoNamed(name string, err error) error {
	var ue *UserError
	if errors.As(err, &ue) {
		return &UserError{name + "：" + ue.Msg}
	}
	var ge *GitError
	if errors.As(err, &ge) {
		return &GitError{name + "：" + ge.Msg}
	}
	return fmt.Errorf("%s: %w", name, err)
}

// defaultBase is the branch a worktree of the repository in dir starts from unless another is picked: want, on origin
// before the local one, which is often behind it; else origin's main branch; else "", the current HEAD. noDefault means
// the repository has no want.
func defaultBase(ctx context.Context, dir, want string) (base string, noDefault bool) {
	exists := func(ref string) bool {
		_, err := git(ctx, dir, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return err == nil
	}
	if want != "" {
		for _, c := range []struct{ ref, name string }{
			{"refs/remotes/origin/" + want, "origin/" + want}, {"refs/remotes/" + want, want}, {"refs/heads/" + want, want},
		} {
			if exists(c.ref) {
				return c.name, false
			}
		}
	}
	main, err := git(ctx, dir, nil, "symbolic-ref", "--quiet", "refs/remotes/origin/HEAD")
	if name, ok := strings.CutPrefix(main, "refs/remotes/"); err == nil && ok && exists(main) {
		return name, want != ""
	}
	return "", want != ""
}

// groupOptions fills in opts for the project group in dir.
func (m *Manager) groupOptions(ctx context.Context, by Creator, dir string, repos []string, opts *protocol.WorktreeOptions) {
	p, _ := m.opt.Workdirs.ProjectFor(dir)
	m.cloneMu.Lock()
	var loading []string
	for name, j := range m.clones[dir] {
		if j.err == "" && !slices.Contains(repos, name) {
			loading = append(loading, name)
		}
	}
	m.cloneMu.Unlock()
	slices.Sort(loading)
	switch {
	case by.UserID != "":
		opts.Reason = ErrWorktreeOwnerOnly.Error()
	case m.worktreeRoot() == "":
		opts.Reason = "这台设备不支持新建 worktree"
	case len(repos) > maxGroupRepos:
		opts.Reason = fmt.Sprintf("项目组里有 %d 个仓库，超过 %d 个不能一起新建 worktree", len(repos), maxGroupRepos)
	}
	if opts.Reason != "" {
		return
	}
	opts.Repos = make([]protocol.WorktreeRepoOption, len(repos))
	eachRepo(len(repos), func(i int) {
		at := filepath.Join(dir, repos[i])
		o := protocol.WorktreeRepoOption{Name: repos[i], Reason: worktreeBlocker(ctx, at)}
		if o.Reason == "" {
			o.Current, _ = git(ctx, at, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
			o.Base, o.NoDefault = defaultBase(ctx, at, p.DefaultBranch)
			o.HasChanges, _ = dirty(ctx, at)
		}
		opts.Repos[i] = o
	})
	for _, o := range opts.Repos {
		opts.OK = opts.OK || o.Reason == ""
	}
	for _, name := range loading {
		opts.Repos = append(opts.Repos, protocol.WorktreeRepoOption{Name: name, Reason: "正在下载"})
	}
	switch {
	case opts.OK:
	case len(loading) > 0:
		opts.Reason = "仓库还在下载，下载完才能新建 worktree"
	case len(repos) == 0:
		opts.Reason = "项目组里还没有仓库"
	default:
		opts.Reason = opts.Repos[0].Name + "：" + opts.Repos[0].Reason
	}
}

// planGroupWorktree checks everything about a new task's worktrees in the project group in dir before any is made.
func (m *Manager) planGroupWorktree(ctx context.Context, by Creator, dir string, repos []string, wt protocol.NewWorktree) (worktreePlan, error) {
	var opts protocol.WorktreeOptions
	if m.groupOptions(ctx, by, dir, repos, &opts); !opts.OK {
		return worktreePlan{}, &UserError{opts.Reason}
	}
	byName := map[string]protocol.WorktreeRepoOption{}
	for _, o := range opts.Repos {
		byName[o.Name] = o
	}
	want := wt.Repos
	if len(want) == 0 {
		for _, o := range opts.Repos {
			if o.Reason == "" {
				want = append(want, protocol.NewWorktreeRepo{Name: o.Name})
			}
		}
	}
	plan := worktreePlan{project: dir, dir: worktreeDir(m.worktreeRoot(), dir, wt.Branch), branch: wt.Branch,
		repos: make([]repoPlan, len(want))}
	errs := make([]error, len(want))
	seen := map[string]bool{}
	for i, w := range want {
		o, ok := byName[w.Name]
		switch {
		case !ok:
			return worktreePlan{}, &UserError{"项目组里没有这个仓库：" + w.Name}
		case seen[w.Name]:
			return worktreePlan{}, &UserError{"仓库重复了：" + w.Name}
		case o.Reason != "":
			return worktreePlan{}, &UserError{w.Name + "：" + o.Reason}
		}
		seen[w.Name] = true
		if w.Base == "" {
			w.Base = o.Base
		}
		if w.CarryChanges && w.Base != "" && w.Base != o.Current {
			return worktreePlan{}, &UserError{w.Name + "：只有基于当前分支时才能带上未提交的改动"}
		}
		plan.repos[i] = repoPlan{name: w.Name, base: w.Base, carry: w.CarryChanges}
	}
	eachRepo(len(want), func(i int) {
		at := filepath.Join(dir, plan.repos[i].name)
		if errs[i] = checkBranch(ctx, at, wt.Branch); errs[i] == nil {
			plan.repos[i].start, errs[i] = resolveBase(ctx, at, plan.repos[i].base)
		}
	})
	for i, err := range errs {
		if err != nil {
			return worktreePlan{}, inRepoNamed(plan.repos[i].name, err)
		}
	}
	if _, err := os.Lstat(plan.dir); err == nil {
		return worktreePlan{}, &UserError{"这个文件夹已经存在，请换一个分支名：" + plan.dir}
	}
	return plan, nil
}

// makeGroupWorktree makes p's folder: a worktree of each repository, and links to whatever else the group holds. When
// anything fails nothing of it stays.
func makeGroupWorktree(ctx context.Context, p worktreePlan) (err error) {
	if err := os.MkdirAll(filepath.Dir(p.dir), 0o700); err != nil {
		return fmt.Errorf("create worktree folder: %w", err)
	}
	if err := os.Mkdir(p.dir, 0o700); err != nil {
		return fmt.Errorf("create worktree folder: %w", err)
	}
	made := make([]bool, len(p.repos))
	defer func() {
		if err == nil {
			return
		}
		done := p
		done.repos = nil
		for i, r := range p.repos {
			// A git stopped halfway may have made the worktree all the same; the branch is only ours if it did.
			if !made[i] {
				made[i], _ = worktreeRegistered(context.Background(), filepath.Join(p.project, r.name), filepath.Join(p.dir, r.name))
			}
			if made[i] {
				done.repos = append(done.repos, r)
			}
		}
		undoGroupWorktree(done)
	}()
	errs := make([]error, len(p.repos))
	// A client that hangs up must not kill git in the middle of a checkout; it is looked at once all are done.
	whole := context.WithoutCancel(ctx)
	eachRepo(len(p.repos), func(i int) {
		if ctx.Err() != nil {
			return
		}
		r := p.repos[i]
		errs[i] = addWorktree(whole, filepath.Join(p.project, r.name), filepath.Join(p.dir, r.name), p.branch, r.start, r.carry)
		made[i] = errs[i] == nil
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	for i, err := range errs {
		if err != nil {
			return inRepoNamed(p.repos[i].name, err)
		}
	}
	return linkGroup(p.project, p.dir)
}

// undoGroupWorktree removes p's worktrees with their branches, and its folder.
func undoGroupWorktree(p worktreePlan) {
	eachRepo(len(p.repos), func(i int) {
		removeWorktree(context.Background(), filepath.Join(p.project, p.repos[i].name), filepath.Join(p.dir, p.repos[i].name), p.branch)
	})
	// The links go, not what they lead to.
	_ = os.RemoveAll(p.dir)
}

// linkGroup links everything directly in the project group that is not a repository into dir, so instructions, agent
// settings and shared files are the group's own (decision 0138).
func linkGroup(group, dir string) error {
	ents, err := os.ReadDir(group)
	if err != nil {
		return fmt.Errorf("read project group: %w", err)
	}
	repos := reposIn(group)
	// Claude Code asks before it reads what a file names outside its folder, and nobody is there to answer. Without that
	// file it reads AGENTS.md by itself (decision 0283).
	skipClaude := onlyNamesAgents(group)
	for _, e := range ents {
		name := e.Name()
		if skipClaude && name == protocol.RulesClaude {
			continue
		}
		if name == ".DS_Store" || strings.HasPrefix(name, cloneTemp) || strings.HasPrefix(name, rulesTemp) || slices.Contains(repos, name) {
			continue
		}
		if err := os.Symlink(filepath.Join(group, name), filepath.Join(dir, name)); err != nil {
			return fmt.Errorf("link %s: %w", name, err)
		}
	}
	return nil
}

// linksTo reports whether link is a symbolic link to exactly target.
func linksTo(link, target string) bool {
	to, err := os.Readlink(link)
	return err == nil && (to == target || realOrClean(filepath.Dir(to)) == filepath.Dir(target) && filepath.Base(to) == filepath.Base(target))
}

// groupExtras lists what is in a project group task's folder besides its worktrees and the links riftd made.
func groupExtras(t protocol.Task) []string {
	ents, _ := os.ReadDir(t.Workdir)
	group := realOrClean(t.WorktreeOf)
	var out []string
	for _, e := range ents {
		name := e.Name()
		if name == ".DS_Store" || slices.ContainsFunc(t.WorktreeRepos, func(r protocol.TaskRepo) bool { return r.Name == name }) ||
			linksTo(filepath.Join(t.Workdir, name), filepath.Join(group, name)) {
			continue
		}
		out = append(out, name)
	}
	return out
}

// groupStatus fills in what deleting a project group task's folder would lose.
func groupStatus(ctx context.Context, t protocol.Task, st *protocol.WorktreeStatus) {
	fi, err := os.Stat(t.Workdir)
	st.Exists = err == nil && fi.IsDir()
	st.Repos = make([]protocol.RepoWorktreeStatus, len(t.WorktreeRepos))
	eachRepo(len(t.WorktreeRepos), func(i int) {
		r := t.WorktreeRepos[i]
		src, dir := filepath.Join(t.WorktreeOf, r.Name), filepath.Join(t.Workdir, r.Name)
		s := protocol.RepoWorktreeStatus{Name: r.Name}
		if !missing(dir) {
			changed, err := dirty(ctx, dir)
			// When git cannot tell, as once the repository was deleted from the group, assume there is something to lose.
			s.HasChanges = changed || err != nil
		}
		s.BranchMerged = missing(src) || branchMerged(ctx, src, t.Branch, r.Base) || !hasLocalBranch(ctx, src, t.Branch)
		st.Repos[i] = s
	})
	st.BranchMerged = true
	for _, s := range st.Repos {
		st.HasChanges = st.HasChanges || s.HasChanges
		st.BranchMerged = st.BranchMerged && s.BranchMerged
	}
	if st.Exists {
		st.ExtraFiles = groupExtras(t)
		st.HasChanges = st.HasChanges || len(st.ExtraFiles) > 0
	}
}

func hasLocalBranch(ctx context.Context, dir, branch string) bool {
	_, err := git(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// taskDirty reports whether a worktree task's folder holds anything that is not committed.
func taskDirty(ctx context.Context, t protocol.Task) (bool, error) {
	if len(t.WorktreeRepos) == 0 {
		return dirty(ctx, t.Workdir)
	}
	var st protocol.WorktreeStatus
	groupStatus(ctx, t, &st)
	return st.HasChanges, nil
}

// groupBlocked says why a project group task's folder must not be deleted, or "" when it may: every worktree in it must
// be one git knows, so that nothing goes unless all of it can.
func groupBlocked(ctx context.Context, n *gitNotes, t protocol.Task) (string, error) {
	if !ownGroupDir(t) {
		return "这个目录不是 Rift 建的 worktree，没有删除", nil
	}
	why := make([]string, len(t.WorktreeRepos))
	errs := make([]error, len(t.WorktreeRepos))
	eachRepo(len(t.WorktreeRepos), func(i int) {
		name := t.WorktreeRepos[i].Name
		src, dir := filepath.Join(t.WorktreeOf, name), filepath.Join(t.Workdir, name)
		switch {
		case missing(src) && !folderGone(src):
			why[i] = folderAway
		case missing(src), missing(dir):
		default:
			ok, err := n.registered(ctx, src, dir)
			if err != nil {
				errs[i] = inRepoNamed(name, err)
			} else if !ok {
				why[i] = name + " 不是项目登记过的 worktree，没有删除"
			}
		}
	})
	if err := errors.Join(errs...); err != nil {
		return "", err
	}
	for _, w := range why {
		if w != "" {
			return w, nil
		}
	}
	return "", nil
}

// ownGroupDir reports whether t works in the folder riftd names for its group and branch, the only kind deleted whole.
func ownGroupDir(t protocol.Task) bool {
	return worktreeDir(filepath.Dir(filepath.Dir(t.Workdir)), t.WorktreeOf, t.Branch) == t.Workdir
}

// dropTaskWorktree deletes what worktreeBlocked let go: a worktree task's worktree, or all of a project group task's
// with their folder. It stops at the first repository git fails on; asking again goes on with the rest.
func dropTaskWorktree(ctx context.Context, t protocol.Task, keepBranch bool) error {
	if len(t.WorktreeRepos) == 0 {
		return dropWorktree(ctx, t.WorktreeOf, t.Workdir, t.Branch, t.WorktreeBase, keepBranch)
	}
	for _, r := range t.WorktreeRepos {
		src := filepath.Join(t.WorktreeOf, r.Name)
		if missing(src) {
			continue
		}
		if err := dropWorktree(ctx, src, filepath.Join(t.Workdir, r.Name), t.Branch, r.Base, keepBranch); err != nil {
			return inRepoNamed(r.Name, err)
		}
	}
	if fi, err := os.Lstat(t.Workdir); err != nil || !fi.IsDir() || !ownGroupDir(t) {
		return nil
	}
	// The links go, not what they lead to.
	if err := os.RemoveAll(t.Workdir); err != nil {
		return &GitError{"worktree 都删了，但文件夹没删干净：" + t.Workdir}
	}
	return nil
}

// groupGit tells which branch each repository of a project group's task is on now.
func groupGit(ctx context.Context, t protocol.Task) protocol.TaskGit {
	out := protocol.TaskGit{Worktree: true, Repos: make([]protocol.RepoGit, len(t.WorktreeRepos))}
	eachRepo(len(t.WorktreeRepos), func(i int) {
		g := protocol.RepoGit{Name: t.WorktreeRepos[i].Name}
		dir := filepath.Join(t.Workdir, g.Name)
		var err error
		if g.Branch, err = git(ctx, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD"); err != nil {
			g.Branch = ""
			g.Commit, _ = git(ctx, dir, nil, "rev-parse", "--short", "HEAD")
		}
		out.Repos[i] = g
	})
	return out
}
