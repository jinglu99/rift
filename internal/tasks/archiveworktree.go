package tasks

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"

	"rift/internal/protocol"
)

// ConflictError is a request the task's current state does not allow; the message says why, and Code tells clients when
// there is something they can do about it.
type ConflictError struct {
	Msg  string
	Code protocol.ErrorCode
}

func (e *ConflictError) Error() string { return e.Msg }

// worktreeSharers counts the other unarchived tasks that work in snap's worktree, and those on its branch.
func (m *Manager) worktreeSharers(snap protocol.Task) (inDir, onBranch int) {
	m.mu.Lock()
	list := make([]*task, 0, len(m.tasks))
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()
	if snap.WorktreeOf != "" && m.opt.Works.Keeps(realOrClean(snap.Workdir)) {
		// Only archiving the work does away with it (decision 0296).
		return keptByWork, keptByWork
	}
	for _, t := range list {
		t.mu.Lock()
		o := t.t
		t.mu.Unlock()
		if o.ID == snap.ID || o.Archived {
			continue
		}
		if worksIn(o, snap.Workdir) {
			inDir++
		}
		if o.WorktreeOf == snap.WorktreeOf && o.Branch == snap.Branch {
			onBranch++
		}
	}
	return inDir, onBranch
}

// keptByWork is what worktreeSharers counts for a folder that belongs to a work, or may do so.
const keptByWork = 1 << 20

func sharedText(n int) string {
	if n >= keptByWork {
		return "这个文件夹是一个工作的，归档那个工作时才清理"
	}
	return fmt.Sprintf("还有 %d 个任务在用这个 worktree，不能删除", n)
}

// worktreeBlocked says why snap's worktree must not be deleted, or "" when it may.
func (m *Manager) worktreeBlocked(ctx context.Context, snap protocol.Task) (string, error) {
	return m.blockedBy(ctx, nil, snap)
}

func (m *Manager) blockedBy(ctx context.Context, n *gitNotes, snap protocol.Task) (string, error) {
	if inDir, _ := m.worktreeSharers(snap); inDir > 0 {
		return sharedText(inDir), nil
	}
	switch fi, err := os.Lstat(snap.Workdir); {
	case folderGone(snap.Workdir):
		if m.setAsideBefore(snap.ID) {
			return "上次清到一半，它的文件夹还没放回原来的位置，先不动", nil
		}
		return "", nil
	case errors.Is(err, fs.ErrNotExist):
		return folderAway, nil
	case err != nil:
		log.Printf("task %s: look at its folder: %v", snap.ID, err)
		return "读不了它的文件夹", nil
	case !fi.IsDir():
		return "worktree 目录被换成了别的东西，没有删除", nil
	}
	if len(snap.WorktreeRepos) > 0 {
		return groupBlocked(ctx, n, snap)
	}
	ok, err := n.registered(ctx, snap.WorktreeOf, snap.Workdir)
	if err != nil {
		return "", err
	}
	if !ok {
		return "这个目录不是项目登记过的 worktree，没有删除", nil
	}
	return "", nil
}

// WorktreeStatus tells the archive dialog what deleting a worktree task's worktree would lose.
func (m *Manager) WorktreeStatus(ctx context.Context, id string) (protocol.WorktreeStatus, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.WorktreeStatus{}, err
	}
	snap := t.t
	t.mu.Unlock()
	if snap.WorktreeOf == "" {
		return protocol.WorktreeStatus{}, &UserError{"这个任务不在 worktree 里"}
	}
	st := protocol.WorktreeStatus{Branch: snap.Branch}
	if len(snap.WorktreeRepos) > 0 {
		groupStatus(ctx, snap, &st)
		st.Blocker, err = m.worktreeBlocked(ctx, snap)
		return st, err
	}
	if fi, err := os.Stat(snap.Workdir); err == nil && fi.IsDir() {
		st.Exists = true
		if st.HasChanges, err = dirty(ctx, snap.Workdir); err != nil {
			return protocol.WorktreeStatus{}, err
		}
	}
	if snap.Branch != "" {
		_, onBranch := m.worktreeSharers(snap)
		st.BranchMerged = onBranch == 0 && branchMerged(ctx, snap.WorktreeOf, snap.Branch, snap.WorktreeBase)
	}
	if st.Blocker, err = m.worktreeBlocked(ctx, snap); err != nil {
		return protocol.WorktreeStatus{}, err
	}
	return st, nil
}

// ArchiveWithWorktree archives a worktree task after deleting its worktree; a merged branch goes too.
// Any other task is archived as usual.
func (m *Manager) ArchiveWithWorktree(ctx context.Context, id string) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	snap := t.t
	if err := archivable(t); err != nil {
		t.mu.Unlock()
		return protocol.Task{}, err
	}
	t.mu.Unlock()
	if snap.WorktreeOf == "" || snap.Archived {
		return m.SetArchived(ctx, id, true, false)
	}
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	reason, err := m.worktreeBlocked(ctx, snap)
	if err != nil {
		return protocol.Task{}, err
	}
	if reason != "" {
		return protocol.Task{}, &ConflictError{Msg: reason}
	}
	// Looking at the worktree took a while.
	if err := t.lock(); err != nil {
		return protocol.Task{}, err
	}
	if err := archivable(t); err != nil {
		t.mu.Unlock()
		return protocol.Task{}, err
	}
	// An idle agent may still run background commands in the worktree. Close waits for the process, whose pump
	// needs t.mu, so it runs unlocked. A message that comes meanwhile starts another one.
	sess := m.retire(ctx, t)
	t.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
	// Counted before taking t.mu: worktreeSharers locks the other tasks.
	_, onBranch := m.worktreeSharers(snap)
	if err := t.lock(); err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if err := archivable(t); err != nil {
		return protocol.Task{}, err
	}
	if t.sess != nil {
		return protocol.Task{}, ErrArchiveRunning
	}
	if err := dropTaskWorktree(ctx, snap, onBranch > 0); err != nil {
		return protocol.Task{}, err
	}
	m.forgetFolder(ctx, snap.Workdir)
	return m.saveArchived(ctx, t, true)
}
