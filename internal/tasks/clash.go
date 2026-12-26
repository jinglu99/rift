package tasks

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"rift/internal/policy"
	"rift/internal/protocol"
)

// edits are the files tasks change: by the file, as it is called in its project, the tasks that changed it.
type edits map[string]map[string]bool

func fileKey(project, rel string) string { return project + "\x00" + rel }

// edited notes that t changes a file, and says so in both conversations when another task at work changes it as well.
// Each pair hears of one file once. Caller holds t.mu.
func (m *Manager) edited(t *task, ev protocol.Event) {
	p, ok := policy.ToolPath(ev.Tool, ev.Input)
	project := m.projectOf(t.kin.place)
	if !ok || p == "" || !policy.Writes(ev.Tool) || project == "" || !t.kin.owner {
		return
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(t.t.Workdir, p)
	}
	rel, err := filepath.Rel(t.t.Workdir, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return
	}
	key, id := fileKey(project, rel), t.t.ID
	m.boardMu.Lock()
	if m.board.edits == nil {
		m.board.edits = edits{}
	}
	by := m.board.edits[key]
	if by == nil {
		by = map[string]bool{}
		m.board.edits[key] = by
	}
	news := !by[id]
	by[id] = true
	var others []string
	for o := range by {
		if o != id {
			others = append(others, o)
		}
	}
	m.boardMu.Unlock()
	if !news || len(others) == 0 {
		return
	}
	title := t.t.Title
	m.pumps.Go(func() {
		for _, o := range others {
			m.warnClash(context.Background(), rel, id, title, o)
		}
	})
}

func (m *Manager) warnClash(ctx context.Context, rel, id, title, other string) {
	o, err := m.lock(other)
	if err != nil {
		return
	}
	atIt, its := m.working(o), o.t.Title
	if atIt {
		o.heard = append(o.heard, fmt.Sprintf("任务「%s」（%s）也在改 %s。改动合在一起时可能冲突，需要的话用 message_task 和它商量。", title, id, rel))
		_ = m.emit(ctx, o, protocol.Event{Type: protocol.EventNotice, Text: fmt.Sprintf("「%s」也在改 %s，合在一起时可能冲突", title, rel)})
	}
	o.mu.Unlock()
	if !atIt {
		return
	}
	if t, err := m.lock(id); err == nil {
		_ = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: fmt.Sprintf("「%s」也在改 %s，合在一起时可能冲突", its, rel)})
		t.mu.Unlock()
	}
	m.broadcast(Notice{Todos: true})
}

// working is whether what t changes may still meet what another changes. Caller holds t.mu.
func (m *Manager) working(t *task) bool { return active(t) || m.doingTodo(t.t.ID) != "" }

// clashes are the files that task id and others at work both change.
func (m *Manager) clashes(id string, tasks map[string]protocol.Task) []protocol.TodoClash {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	var out []protocol.TodoClash
	for key, by := range m.board.edits {
		if !by[id] || len(by) < 2 {
			continue
		}
		_, rel, _ := strings.Cut(key, "\x00")
		for o := range by {
			t, ok := tasks[o]
			if o == id || !ok || m.board.doing[o] == "" && t.Status != protocol.TaskRunning && t.Status != protocol.TaskWaiting {
				continue
			}
			out = append(out, protocol.TodoClash{File: rel, TaskID: o, Title: t.Title})
		}
	}
	slices.SortFunc(out, func(a, b protocol.TodoClash) int { return strings.Compare(a.File+a.TaskID, b.File+b.TaskID) })
	return out[:min(len(out), 10)]
}

// forgetEdits drops what a deleted task changed.
func (m *Manager) forgetEdits(id string) {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	for key, by := range m.board.edits {
		if delete(by, id); len(by) == 0 {
			delete(m.board.edits, key)
		}
	}
}
