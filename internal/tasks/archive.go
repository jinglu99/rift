package tasks

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"rift/internal/protocol"
)

var (
	ErrArchiveRunning = errors.New("任务正在运行，等它做完或先停下再归档")
	ErrArchiveWaiting = errors.New("任务在等你处理，处理完再归档")
	ErrChatArchiveOld = errors.New("归档对话会删除它的文件夹，请先把 Rift 更新到最新版本")
)

// SetArchived archives or unarchives one task; a task that is running or waiting cannot be archived.
// A chat is archived only when deleteChatFolder confirms that its folder goes with it.
func (m *Manager) SetArchived(ctx context.Context, id string, archived, deleteChatFolder bool) (protocol.Task, error) {
	if !archived {
		// Once it is out of the archive its folder is in use, which must not come about while that is being deleted.
		m.dirMu.Lock()
		defer m.dirMu.Unlock()
		return m.unarchive(ctx, id)
	}
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	if t.t.Chat && !t.t.Archived && !deleteChatFolder {
		t.mu.Unlock()
		return protocol.Task{}, ErrChatArchiveOld
	}
	if err := archivable(t); err != nil || !t.t.Chat || t.t.Archived {
		defer t.mu.Unlock()
		if err != nil {
			return protocol.Task{}, err
		}
		return m.saveArchived(ctx, t, true)
	}
	// A chat's idle process may still run background commands in the folder: end it before deleting.
	// Close waits for the process, whose pump needs t.mu, so it runs unlocked. A message that comes meanwhile starts
	// another one.
	sess := m.retire(ctx, t)
	snap := t.t
	t.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	// Looked up before taking t.mu: chatFolderUsers locks the other tasks.
	maker, inUse, err := m.chatFolderUsers(ctx, snap)
	if err != nil {
		return protocol.Task{}, err
	}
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
	saved, err := m.saveArchived(ctx, t, true)
	if err != nil {
		return protocol.Task{}, err
	}
	m.dropChatFolder(saved.Workdir, maker, inUse)
	m.forgetFolder(ctx, saved.Workdir)
	return saved, nil
}

// unarchive takes one task out of the archive. Caller holds dirMu.
func (m *Manager) unarchive(ctx context.Context, id string) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	if chatArchived(t) {
		return protocol.Task{}, ErrChatArchived
	}
	back := t.t.Archived && t.kin.parent != "" && m.cleans != nil
	saved, err := m.saveArchived(ctx, t, false)
	if err == nil && back {
		err = m.cleans.back(id)
	}
	return saved, err
}

// archivable says why a task cannot be archived now, if it cannot. Caller holds t.mu.
func archivable(t *task) error {
	switch t.t.Status {
	case protocol.TaskRunning:
		return ErrArchiveRunning
	case protocol.TaskWaiting:
		return ErrArchiveWaiting
	}
	return nil
}

// RunningIn says whether a task in workdir is still running or waiting on someone; such a project must not be taken off
// the list (decision 0111). Folders are compared with their links resolved: a task may name a project by a link to it.
func (m *Manager) RunningIn(ctx context.Context, workdir string) (bool, error) {
	real := func(dir string) string {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return r
		}
		return filepath.Clean(dir)
	}
	want := real(workdir)
	list, err := m.opt.Store.Tasks(ctx)
	if err != nil {
		return false, err
	}
	for _, t := range list {
		if real(t.Workdir) == want && (t.Status == protocol.TaskRunning || t.Status == protocol.TaskWaiting) {
			return true, nil
		}
	}
	return false, nil
}

// ArchiveWorkdir archives every finished task in workdir or in one of its worktrees and returns their IDs; running and
// waiting tasks stay.
func (m *Manager) ArchiveWorkdir(ctx context.Context, workdir string) ([]string, error) {
	workdir = strings.TrimSpace(workdir)
	if workdir == "" {
		return nil, &UserError{"缺少项目路径"}
	}
	m.mu.Lock()
	var list []*task
	for _, t := range m.tasks {
		list = append(list, t)
	}
	m.mu.Unlock()
	ids := []string{}
	for _, t := range list {
		id, err := m.archiveIfFinished(ctx, t, workdir)
		if err != nil {
			return ids, err
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (m *Manager) archiveIfFinished(ctx context.Context, t *task, workdir string) (string, error) {
	if t.lock() != nil {
		return "", nil
	}
	defer t.mu.Unlock()
	// Archiving a chat deletes its folder, so chats are only archived one at a time.
	// A worktree task belongs to its project; only its own archive dialog can delete the worktree.
	if (t.t.Workdir != workdir && t.t.WorktreeOf != workdir) || t.t.Archived || t.t.Chat || active(t) {
		return "", nil
	}
	if _, err := m.saveArchived(ctx, t, true); err != nil {
		return "", err
	}
	return t.t.ID, nil
}

// saveArchived writes only the flag so updated_at and the list order stay put. Caller holds t.mu.
func (m *Manager) saveArchived(ctx context.Context, t *task, archived bool) (protocol.Task, error) {
	if t.t.Archived == archived {
		return t.t, nil
	}
	saved, err := m.opt.Store.SetArchived(ctx, t.t.ID, archived)
	if err != nil {
		return protocol.Task{}, err
	}
	if archived && t.waitsPlace {
		// It is not to begin out of the archive.
		t.next = nil
		m.noLongerWaits(t)
		if err := m.pauseQueue(ctx, t); err != nil {
			return protocol.Task{}, err
		}
	}
	m.stored(t, saved)
	m.know(t)
	if archived && t.kin.role == protocol.RoleBossChat {
		if err := m.passOnReports(ctx, t.t.ID); err != nil {
			return t.t, err
		}
	}
	return t.t, nil
}
