package tasks

import (
	"context"
	"os"

	"rift/internal/protocol"
)

// worktreeRefusalIn says why by cannot make a new worktree of the project in dir, or "" when they can.
func (m *Manager) worktreeRefusalIn(ctx context.Context, by Creator, dir string) string {
	switch {
	case by.UserID != "":
		return ErrWorktreeOwnerOnly.Error()
	case m.worktreeRoot() == "":
		return "这台设备不支持新建 worktree"
	}
	return worktreeBlocker(ctx, dir)
}

// WorktreeOptions tells the new-task page whether a task in workdir can get a new worktree, and from which branches.
func (m *Manager) WorktreeOptions(ctx context.Context, by Creator, workdir string) (protocol.WorktreeOptions, error) {
	if fi, err := os.Stat(workdir); err != nil || !fi.IsDir() || !m.allowed(by.UserID, workdir, "") {
		return protocol.WorktreeOptions{}, &UserError{"这个目录不在允许的工作目录里：" + workdir}
	}
	opts := protocol.WorktreeOptions{DefaultBranch: "rift/" + randHex(3), Root: m.worktreeRoot()}
	if repos, ok := m.groupRepos(workdir); ok {
		m.groupOptions(ctx, by, workdir, repos, &opts)
		return opts, nil
	}
	if opts.Reason = m.worktreeRefusalIn(ctx, by, workdir); opts.Reason != "" {
		return opts, nil
	}
	var err error
	if opts.Current, opts.Branches, err = listBranches(ctx, workdir); err != nil {
		return protocol.WorktreeOptions{}, err
	}
	if opts.HasChanges, err = dirty(ctx, workdir); err != nil {
		return protocol.WorktreeOptions{}, err
	}
	opts.OK = true
	return opts, nil
}

// worktreePlan is a checked request for a new worktree, made once the task is sure to be created.
type worktreePlan struct {
	project, dir, branch, base, start string
	carry                             bool
	// repos are the ones to make worktrees of when project is a project group; base, start and carry are theirs then.
	repos []repoPlan
}

// makeWorktree makes what p plans; undoWorktree takes it back.
func makeWorktree(ctx context.Context, p worktreePlan) error {
	if len(p.repos) > 0 {
		return makeGroupWorktree(ctx, p)
	}
	return addWorktree(ctx, p.project, p.dir, p.branch, p.start, p.carry)
}

func undoWorktree(p worktreePlan) {
	if len(p.repos) > 0 {
		undoGroupWorktree(p)
		return
	}
	removeWorktree(context.Background(), p.project, p.dir, p.branch)
}

// planWorktree checks a new task's worktree request against the project in workdir.
func (m *Manager) planWorktree(ctx context.Context, by Creator, workdir string, wt protocol.NewWorktree) (worktreePlan, error) {
	if by.UserID != "" {
		return worktreePlan{}, ErrWorktreeOwnerOnly
	}
	if repos, ok := m.groupRepos(workdir); ok {
		return m.planGroupWorktree(ctx, by, workdir, repos, wt)
	}
	if reason := m.worktreeRefusalIn(ctx, by, workdir); reason != "" {
		return worktreePlan{}, &UserError{reason}
	}
	if err := checkBranch(ctx, workdir, wt.Branch); err != nil {
		return worktreePlan{}, err
	}
	start, err := resolveBase(ctx, workdir, wt.Base)
	if err != nil {
		return worktreePlan{}, err
	}
	if wt.CarryChanges && wt.Base != "" {
		// The changes are relative to the project's HEAD, so they only make sense on top of the branch it is on.
		if current, _, err := listBranches(ctx, workdir); err != nil || current != wt.Base {
			return worktreePlan{}, &UserError{"只有基于当前分支时才能带上未提交的改动"}
		}
	}
	return worktreePlan{project: workdir, dir: worktreeDir(m.worktreeRoot(), workdir, wt.Branch), branch: wt.Branch,
		base: wt.Base, start: start, carry: wt.CarryChanges}, nil
}
