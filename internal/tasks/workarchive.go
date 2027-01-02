package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	reg "rift/internal/works"
)

// Only archiving a work does away with its folders, and only with those that hold nothing but what is in their projects.
// Before each goes it is moved aside in one step: a riftd that stops in the middle finds it either as it was, and looks
// anew, or aside, and deletes the rest.

// ArchiveWork says what would become of the folders of a work, and with Confirm does it.
func (m *Manager) ArchiveWork(ctx context.Context, id string, req protocol.ArchiveWorkRequest) (protocol.ArchiveWorkResponse, error) {
	none := protocol.ArchiveWorkResponse{}
	w, err := m.opt.Works.Get(id)
	if err != nil || w.Making {
		return none, ErrNoWork
	}
	if why := m.opt.Works.Broken(); why != "" {
		return none, &UserError{why}
	}
	if req.Version == 0 || req.Version != w.Version {
		return none, workErr(reg.ErrMoved)
	}
	out := protocol.ArchiveWorkResponse{Fates: []protocol.WorkFate{}}
	if !w.Open() {
		out.Work, err = m.Work(ctx, id)
		return out, err
	}
	if out.Busy, err = m.workBusy(ctx, w); err != nil {
		return none, err
	}
	if out.Busy != "" && req.Confirm {
		return none, &ConflictError{Msg: out.Busy}
	}
	if out.Busy == "" && !req.Confirm {
		out.Fates = m.fatesOf(ctx, w)
	}
	if req.Confirm {
		if out.Fates, err = m.archiveWork(ctx, w, false); err != nil {
			return none, err
		}
	}
	out.Work, err = m.Work(ctx, id)
	return out, err
}

// workBusy says why a work cannot be archived now.
func (m *Manager) workBusy(ctx context.Context, w reg.Work) (string, error) {
	b, err := m.worksBoard(ctx)
	if err != nil {
		return "", err
	}
	tasks, parts := m.partsOf(ctx, w, b)
	for i, p := range parts {
		t, there := b.tasks[p.TaskID]
		switch {
		case p.Dropped:
		case there && (works(t) || t.Status == protocol.TaskWaiting || t.WaitsFor != nil):
			return "「" + tasks[i].Title + "」还在做，等它做完或先停下再归档", nil
		case p.Column == protocol.ColumnNext && p.TaskID == "":
			return "「" + tasks[i].Title + "」还在排队，先取消或等它做完再归档", nil
		}
	}
	for _, p := range w.Places {
		if by := m.opt.Works.Holder(p.Real); p.Changed() && by != "" {
			if t, ok := b.tasks[by]; ok && (works(t) || t.Status == protocol.TaskWaiting) {
				return "「" + t.Title + "」还在 " + p.Name + " 里做，等它做完或先停下再归档", nil
			}
		}
	}
	return "", nil
}

// fatesOf is what would become of each folder of w. What cannot be found out keeps it.
func (m *Manager) fatesOf(ctx context.Context, w reg.Work) []protocol.WorkFate {
	out := make([]protocol.WorkFate, 0, len(w.Places))
	for _, p := range w.Places {
		if p.Dropped {
			continue
		}
		f := protocol.WorkFate{PlaceID: p.ID, Name: p.Name, Kind: protocol.WorkFateLink}
		if p.How == protocol.WorkCopy {
			if f.Kind, f.Why = m.fateOf(ctx, w, p); f.Kind == protocol.WorkFateStays {
				f.Dir = p.Dir
				for _, t := range w.Tasks {
					if slices.Contains(t.Changes, p.ID) {
						f.TaskIDs = append(f.TaskIDs, t.TaskID)
					}
				}
			}
		}
		out = append(out, f)
	}
	return out
}

func (m *Manager) fateOf(ctx context.Context, w reg.Work, p reg.Place) (protocol.WorkFateKind, string) {
	stays := func(why string) (protocol.WorkFateKind, string) { return protocol.WorkFateStays, why }
	if state, why := m.placeState(ctx, p); state == protocol.WorkPlaceAway || state == protocol.WorkPlaceLost {
		return stays(why)
	}
	// One that forked off a task of it may go on there by itself.
	if n := m.othersIn(w, p); n > 0 {
		return stays(othersText(n))
	}
	if !ownPlace(w, p) {
		return stays("登记的路径不对，没有动")
	}
	if !missing(p.Dir) {
		fi, err := os.Lstat(p.Dir)
		if err != nil || !fi.IsDir() {
			return stays("文件夹被换成了别的东西，没有动")
		}
		if len(p.Repos) == 0 {
			if ok, err := worktreeRegistered(ctx, p.Project, p.Dir); err != nil || !ok {
				return stays("查不清：它不是项目登记过的 worktree")
			}
		}
	}
	h := m.lookInto(ctx, taskAt(p), true, nil)
	if why := strings.Join(slices.Concat(h.loses, h.unmerged), "；"); why != "" || h.vague {
		return stays(orElse(why, "查不清合没合好"))
	}
	return protocol.WorkFateGoes, ""
}

func othersText(n int) string {
	return fmt.Sprintf("还有 %d 个不属于这个工作的任务在用它", n)
}

// taskAt is p as a task that works in it would have it, for what looks into the folders of tasks.
func taskAt(p reg.Place) protocol.Task {
	return protocol.Task{Workdir: p.Dir, WorktreeOf: p.Project, Branch: p.Branch, WorktreeBase: p.Base, WorktreeRepos: p.Repos}
}

// othersIn counts the unarchived tasks that work in p and are none of w's.
func (m *Manager) othersIn(w reg.Work, p reg.Place) int {
	return len(m.idsWhere(func(t *task) bool {
		return !t.t.Archived && inDir(realOrClean(t.t.Workdir), p.Real) && !slices.ContainsFunc(w.Tasks, func(x protocol.WorkTask) bool { return x.TaskID == t.t.ID })
	}))
}

// archiveWork does away with the folders of w that hold nothing of their own, and keeps the others. With whole it does
// nothing unless all of them may go.
func (m *Manager) archiveWork(ctx context.Context, w reg.Work, whole bool) ([]protocol.WorkFate, error) {
	// Half of it would be worse than all when the client hangs up.
	ctx = context.WithoutCancel(ctx)
	var reals []string
	for _, p := range w.Places {
		if p.How == protocol.WorkCopy {
			reals = append(reals, p.Real)
		}
	}
	// Whoever wants to begin there waits, and finds it archived.
	m.opt.Works.Shut(reals...)
	defer func() {
		m.opt.Works.Opened(reals...)
		m.pumps.Go(m.takeTurns)
	}()
	fates, err := m.beginClosing(ctx, w, whole)
	if err != nil {
		return fates, err
	}
	return m.closeWork(ctx, w.ID)
}

// beginClosing settles what becomes of each folder of w and writes it down: from then on nothing begins in it.
func (m *Manager) beginClosing(ctx context.Context, w reg.Work, whole bool) ([]protocol.WorkFate, error) {
	m.workMu.Lock()
	defer m.workMu.Unlock()
	// One that took its folder just before that was shut may still be starting its agent, and looks idle until it has: with the
	// lock of each had once, all of them are through with that.
	m.idsWhere(func(*task) bool { return false })
	if busy, err := m.workBusy(ctx, w); err != nil {
		return nil, err
	} else if busy != "" {
		return nil, &ConflictError{Msg: busy}
	}
	m.endIdle(w)
	fates := m.fatesOf(ctx, w)
	closing := &reg.Closing{At: m.now().UTC().Format(stampForm)}
	for _, f := range fates {
		if f.Kind != protocol.WorkFateStays {
			closing.Goes = append(closing.Goes, f.PlaceID)
		} else if whole {
			return fates, errStays
		}
	}
	if _, err := m.opt.Works.Change(w.ID, w.Version, func(w *reg.Work) (bool, error) { w.Closing = closing; return false, nil }); err != nil {
		return nil, workErr(err)
	}
	return fates, nil
}

// endIdle ends the processes of the tasks of w, which are at rest: one that lingers keeps its folder open.
func (m *Manager) endIdle(w reg.Work) {
	for _, x := range w.Tasks {
		t, err := m.lock(x.TaskID)
		if err != nil {
			continue
		}
		if active(t) {
			t.mu.Unlock()
			continue
		}
		sess := m.detach(t)
		t.mu.Unlock()
		if sess != nil {
			_ = sess.Close()
		}
	}
}

// closeWork does what Closing says, as far as it still holds, and then archives the work with its conversation and tasks.
func (m *Manager) closeWork(ctx context.Context, id string) ([]protocol.WorkFate, error) {
	w, err := m.opt.Works.Get(id)
	if err != nil || w.Closing == nil {
		return nil, workErr(err)
	}
	fates := []protocol.WorkFate{}
	left := []protocol.WorkFate{}
	for _, p := range w.Places {
		if p.Dropped {
			fates = append(fates, protocol.WorkFate{PlaceID: p.ID, Name: p.Name, Kind: protocol.WorkFateGoes})
			continue
		}
		f := protocol.WorkFate{PlaceID: p.ID, Name: p.Name, Kind: protocol.WorkFateLink}
		if p.How == protocol.WorkCopy {
			f.Kind, f.Why = protocol.WorkFateGoes, ""
			if missing(asideOf(w, p)) {
				// It may have changed since it was decided on.
				f.Kind, f.Why = m.fateOf(ctx, w, p)
			}
			if f.Kind == protocol.WorkFateGoes {
				if f.Why = m.dropPlace(ctx, w, p); f.Why != "" {
					f.Kind = protocol.WorkFateStays
				}
			}
		} else if !ownPlace(w, p) {
			f.Kind, f.Why = protocol.WorkFateStays, "登记的路径不对，没有动"
		} else if why := dropLink(p.Dir); why != "" {
			f.Kind, f.Why = protocol.WorkFateStays, why
		}
		if f.Kind == protocol.WorkFateStays {
			f.Dir = p.Dir
			for _, t := range w.Tasks {
				if slices.Contains(t.Changes, p.ID) {
					f.TaskIDs = append(f.TaskIDs, t.TaskID)
				}
			}
			left = append(left, f)
		} else if _, err := m.opt.Works.Change(id, 0, func(w *reg.Work) (bool, error) {
			for i := range w.Places {
				if w.Places[i].ID == p.ID {
					w.Places[i].Dropped = true
				}
			}
			return false, nil
		}); err != nil {
			return nil, workErr(err)
		}
		fates = append(fates, f)
	}
	// Goes only when it is empty.
	_ = os.Remove(w.Root)
	if w, err = m.opt.Works.Change(id, 0, func(w *reg.Work) (bool, error) {
		w.Closing, w.Left, w.ArchivedAt = nil, left, m.now().UTC().Format(stampForm)
		return true, nil
	}); err != nil {
		return nil, workErr(err)
	}
	m.putWorkAway(ctx, w)
	m.worksChanged()
	return fates, nil
}

// asideOf is where the folder of p is while it is being deleted.
func asideOf(w reg.Work, p reg.Place) string { return filepath.Join(w.Root, goneName+p.ID) }

// dropPlace deletes the folder of p with its branch, if that is merged. It says why it could not.
func (m *Manager) dropPlace(ctx context.Context, w reg.Work, p reg.Place) string {
	aside := asideOf(w, p)
	if why := m.putAside(ctx, w, p); why != "" {
		return why
	}
	if missing(aside) {
		return ""
	}
	if err := removeTree(ctx, aside); err != nil || !missing(aside) {
		log.Printf("work %s: delete %s: %v", w.ID, aside, err)
		return "文件夹没能删干净，剩下的在 " + aside
	}
	return ""
}

// putAside takes the folder of p out of everyone's way, and off git's list.
func (m *Manager) putAside(ctx context.Context, w reg.Work, p reg.Place) string {
	// Nobody forks into it meanwhile.
	m.dirMu.Lock()
	defer m.dirMu.Unlock()
	if aside := asideOf(w, p); missing(aside) && !missing(p.Dir) {
		// Somebody may have done so since it was looked at.
		if n := m.othersIn(w, p); n > 0 {
			return othersText(n)
		}
		if err := os.Rename(p.Dir, aside); err != nil {
			log.Printf("work %s: move %s aside: %v", w.ID, p.Dir, err)
			return "文件夹没能删掉"
		}
	}
	if err := dropTaskWorktree(ctx, taskAt(p), false); err != nil {
		// Git's note on a folder that is gone does no harm.
		log.Printf("work %s: take %s off git's list: %v", w.ID, p.Dir, err)
	}
	return ""
}

// putWorkAway archives the conversation and the tasks of a work that is archived. When the conversation is on another
// device, that one does so once it sees.
func (m *Manager) putWorkAway(ctx context.Context, w reg.Work) {
	if w.Talk.DeviceID == "" {
		m.putTalkAway(ctx, w.Talk.TaskID, protocol.WorkNote{ID: w.ID, Title: w.Title, Did: protocol.WorkArchived, TalkID: w.Talk.TaskID})
	}
	for _, x := range w.Tasks {
		m.putTaskAway(ctx, x.TaskID)
	}
}

// putTalkAway says in the conversation of a work that it is archived, and archives that as well.
func (m *Manager) putTalkAway(ctx context.Context, id string, note protocol.WorkNote) {
	t, err := m.lock(id)
	if err != nil {
		return
	}
	if !t.t.Archived {
		if err := m.emit(ctx, t, protocol.Event{Type: protocol.EventWork, Work: &note}); err != nil {
			log.Printf("work %s: note that it is archived: %v", note.ID, err)
		}
	}
	t.mu.Unlock()
	m.putTaskAway(ctx, id)
}

func (m *Manager) putTaskAway(ctx context.Context, id string) {
	if t, err := m.Task(ctx, id); err != nil || t.Role == protocol.RoleBoss || t.Chat {
		return
	}
	if _, err := m.SetArchived(ctx, id, true, false); err != nil && !errors.Is(err, ErrNotFound) {
		log.Printf("archive task %s of a work: %v", id, err)
	}
}

// archiveEnded archives the works the user said are right once all of them is in their projects: nothing is lost by that.
func (m *Manager) archiveEnded(ctx context.Context) {
	for _, w := range m.opt.Works.All() {
		if ctx.Err() != nil || m.closing.Load() {
			return
		}
		at, err := time.Parse(stampForm, w.EndedAt)
		if err != nil || !w.Open() || w.Making || w.Ending || w.Closing != nil || m.now().Sub(at) < cleanSettle {
			continue
		}
		shown, err := m.Work(ctx, w.ID)
		if err != nil || shown.Stand.Column != protocol.WorkEnded || m.talkedLately(shown) {
			continue
		}
		if _, err := m.archiveWork(ctx, w, true); err != nil && !errors.Is(err, errStays) {
			var busy *ConflictError
			if !errors.As(err, &busy) {
				log.Printf("work %s: archive it now that it is over: %v", w.ID, err)
			}
		}
	}
}

// talkedLately is whether something went on in a work only just: the user may not be through with it.
func (m *Manager) talkedLately(w protocol.Work) bool {
	at, err := time.Parse(stampForm, w.ActiveAt)
	return err != nil || m.now().Sub(at) < cleanSettle
}
