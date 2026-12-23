package tasks

import (
	"context"
	"path/filepath"
	"strings"

	"rift/internal/protocol"
)

// Git tells which branch the task's folder is on now, which the agent may have changed since the task began.
func (m *Manager) Git(ctx context.Context, id string) (protocol.TaskGit, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.TaskGit{}, err
	}
	snap := t.t
	t.mu.Unlock()
	if snap.Chat {
		return protocol.TaskGit{}, nil
	}
	if _, err := m.browseRoot(snap); err != nil {
		return protocol.TaskGit{}, err
	}
	if len(snap.WorktreeRepos) > 0 {
		return groupGit(ctx, snap), nil
	}
	dir := snap.Workdir
	dirs, err := git(ctx, dir, nil, "rev-parse", "--git-dir", "--git-common-dir")
	if err != nil {
		return protocol.TaskGit{}, nil // no git here, or not a repository
	}
	own, common, _ := strings.Cut(dirs, "\n")
	out := protocol.TaskGit{Worktree: gitDirPath(dir, own) != gitDirPath(dir, common)}
	if out.Branch, err = git(ctx, dir, nil, "symbolic-ref", "--quiet", "--short", "HEAD"); err != nil {
		out.Branch = ""
		out.Commit, _ = git(ctx, dir, nil, "rev-parse", "--short", "HEAD")
	}
	return out, nil
}

// gitDirPath makes what git printed in dir comparable: from a subfolder it may give one absolute and one relative.
func gitDirPath(dir, p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return filepath.Clean(p)
}
