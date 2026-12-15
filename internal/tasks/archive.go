package tasks

import (
	"context"
	"errors"
	"sort"
	"strings"

	"rift/internal/protocol"
)

var (
	ErrArchiveRunning = errors.New("任务正在运行，等它做完或先停下再归档")
	ErrArchiveWaiting = errors.New("任务在等你处理，处理完再归档")
)

// SetArchived archives or unarchives one task; a task that is running or waiting cannot be archived.
func (m *Manager) SetArchived(ctx context.Context, id string, archived bool) (protocol.Task, error) {
	t, err := m.get(id)
	if err != nil {
		return protocol.Task{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if archived {
		switch t.t.Status {
		case protocol.TaskRunning:
			return protocol.Task{}, ErrArchiveRunning
		case protocol.TaskWaiting:
			return protocol.Task{}, ErrArchiveWaiting
		}
	}
	return m.saveArchived(ctx, t, archived)
}

// ArchiveWorkdir archives every finished task in workdir and returns their IDs; running and waiting tasks stay.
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
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.t.Workdir != workdir || t.t.Archived || active(t) {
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
	t.t = saved
	snap := saved
	m.broadcast(Notice{Task: &snap})
	return saved, nil
}
