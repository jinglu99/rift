package tasks

import (
	"cmp"
	"context"
	"errors"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rift/internal/policy"
	"rift/internal/protocol"
	"rift/internal/store"
	reg "rift/internal/works"
)

const stampForm = time.RFC3339Nano

// Works are those this device keeps, what happened last at the front; archived adds those that are archived.
func (m *Manager) Works(ctx context.Context, archived bool) (protocol.WorkList, error) {
	out := protocol.WorkList{Works: []protocol.Work{}, Broken: m.opt.Works.Broken()}
	list := slices.DeleteFunc(m.opt.Works.All(), func(w reg.Work) bool { return w.Making || !archived && !w.Open() })
	if len(list) == 0 {
		return out, nil
	}
	b, err := m.worksBoard(ctx)
	if err != nil {
		return out, err
	}
	for _, w := range list {
		out.Works = append(out.Works, m.workShown(ctx, w, b))
	}
	slices.SortStableFunc(out.Works, func(a, b protocol.Work) int { return cmp.Compare(b.ActiveAt, a.ActiveAt) })
	return out, nil
}

// Work is one of them.
func (m *Manager) Work(ctx context.Context, id string) (protocol.Work, error) {
	w, err := m.opt.Works.Get(id)
	if err != nil || w.Making {
		return protocol.Work{}, ErrNoWork
	}
	b, err := m.worksBoard(ctx)
	if err != nil {
		return protocol.Work{}, err
	}
	return m.workShown(ctx, w, b), nil
}

// workBoard is the board as the works need it: what each task does there, and what waits for room.
type workBoard struct {
	tasks map[string]protocol.Task
	byID  map[string]protocol.Todo
	// of are the things by the task that does or did them, lined those that wait for room, by their work.
	of    map[string]protocol.Todo
	lined map[string][]protocol.Todo
}

func (m *Manager) worksBoard(ctx context.Context) (workBoard, error) {
	b := workBoard{tasks: map[string]protocol.Task{}, byID: map[string]protocol.Todo{}, of: map[string]protocol.Todo{}, lined: map[string][]protocol.Todo{}}
	at, err := m.doers(ctx)
	if err != nil {
		return b, err
	}
	b.tasks = at.tasks
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return b, err
	}
	for _, t := range open {
		if t, err = m.shown(ctx, t, at); err != nil {
			return b, err
		}
		b.byID[t.ID] = t
		if t.TaskID != "" {
			b.of[t.TaskID] = t
		} else if id := linedWork(t); id != "" {
			b.lined[id] = append(b.lined[id], t)
		}
	}
	return b, nil
}

// linedWork is the work that something which has yet to begin belongs to.
func linedWork(t protocol.Todo) string {
	switch {
	case t.Queue != nil:
		id, _ := trapped(t.Queue.Start.Request)
		return id
	case t.Ask != nil && t.Ask.Start != nil:
		id, _ := trapped(t.Ask.Start.Request)
		return id
	}
	return ""
}

// thingOfTask is what a task of a work did on the board, also once that is over.
func (m *Manager) thingOfTask(ctx context.Context, b workBoard, task string) (protocol.Todo, bool) {
	if t, ok := b.of[task]; ok {
		return t, true
	}
	list, err := m.opt.Store.TodosOf(ctx, task)
	if err != nil || len(list) == 0 {
		return protocol.Todo{}, false
	}
	t := slices.MaxFunc(list, func(a, b protocol.Todo) int { return cmp.Compare(a.UpdatedAt, b.UpdatedAt) })
	t.Column = protocol.ColumnDone
	return t, true
}

// partsOf are the tasks of w and what is to become one, and how each of them stands.
func (m *Manager) partsOf(ctx context.Context, w reg.Work, b workBoard) (tasks []protocol.WorkTask, parts []reg.Part) {
	tasks = []protocol.WorkTask{}
	for _, x := range w.Tasks {
		task, there := b.tasks[x.TaskID]
		thing, onBoard := m.thingOfTask(ctx, b, x.TaskID)
		if !there && !onBoard {
			// Deleted.
			continue
		}
		part := reg.Part{TaskID: x.TaskID}
		if !there {
			x.TaskID, part.TaskID = "", ""
		}
		if onBoard {
			x.TodoID, x.Title = thing.ID, orElse(thing.Title, x.Title)
			part.TodoID, part.Ready, part.Wait = thing.ID, thing.Ready, thing.Wait
			part.Column, part.Dropped = protocol.TodoColumn(orElse(string(thing.Shows), string(thing.Column))), thing.State == protocol.TodoDropped
		} else {
			x.Title = orElse(task.Title, x.Title)
			part.Column, part.Wait = columnOf(task)
		}
		if x.Changes == nil {
			x.Changes = []string{}
		}
		tasks, parts = append(tasks, x), append(parts, part)
	}
	for _, t := range b.lined[w.ID] {
		x := protocol.WorkTask{TodoID: t.ID, Title: t.Title, Changes: []string{}}
		if _, change := trapped(requestOf(t)); change != "" {
			x.Changes = []string{change}
		}
		tasks = append(tasks, x)
		parts = append(parts, reg.Part{TodoID: t.ID, Column: protocol.TodoColumn(orElse(string(t.Shows), string(t.Column))), Wait: t.Wait})
	}
	return tasks, parts
}

func requestOf(t protocol.Todo) protocol.AgentHubRequest {
	if t.Queue != nil {
		return t.Queue.Start.Request
	}
	return t.Ask.Start.Request
}

// columnOf is where a task that is not on the board would stand there. shared/works.ts has the same, and both go by
// shared/examples/works/columns.json.
func columnOf(t protocol.Task) (protocol.TodoColumn, protocol.TodoWait) {
	switch {
	case t.Archived:
		// Only one at rest can be: with nothing on the board to drop, this is how the user is through with it.
		return protocol.ColumnDone, ""
	case t.Status == protocol.TaskWaiting:
		return protocol.ColumnYou, protocol.WaitAsk
	case works(t):
		return protocol.ColumnNow, ""
	case t.WaitsFor != nil:
		// Also of one that had stopped: what it was told since goes out by itself once the folder is free.
		return protocol.ColumnNext, ""
	case t.Status == protocol.TaskError, t.Status == protocol.TaskInterrupted:
		return protocol.ColumnYou, protocol.WaitStopped
	}
	return protocol.ColumnDone, ""
}

func (m *Manager) workShown(ctx context.Context, w reg.Work, b workBoard) protocol.Work {
	out := protocol.Work{ID: w.ID, Title: w.Title, Version: w.Version, CategoryID: w.CategoryID, Talk: w.Talk, CreatedAt: w.CreatedAt, ActiveAt: w.ActiveAt,
		Root: w.Root, Places: []protocol.WorkPlace{}, Record: w.Record, EndedAt: w.EndedAt, ArchivedAt: w.ArchivedAt, Left: w.Left}
	for _, p := range w.Places {
		x := p.WorkPlace
		if w.Open() {
			x.State, x.Why = m.placeState(ctx, p)
			if p.Changed() {
				x.TaskID = m.opt.Works.Holder(p.Real)
			}
		}
		out.Places = append(out.Places, x)
	}
	var parts []reg.Part
	out.Tasks, parts = m.partsOf(ctx, w, b)
	for _, x := range out.Tasks {
		if t, ok := b.tasks[x.TaskID]; ok {
			out.ActiveAt = max(out.ActiveAt, t.ActiveAt)
		}
	}
	if t, ok := b.tasks[w.Talk.TaskID]; ok {
		out.ActiveAt = max(out.ActiveAt, t.ActiveAt)
	}
	out.Stand = reg.Stand(w.EndedAt != "", parts)
	return out
}

// workOfTodo is the work something on the board belongs to.
func (m *Manager) workOfTodo(t protocol.Todo) *protocol.WorkRef {
	if m.opt.Works == nil {
		return nil
	}
	if w, x, ok := m.opt.Works.Of(t.TaskID); ok {
		return refTo(w, x)
	}
	id := linedWork(t)
	if id == "" {
		return nil
	}
	_, change := trapped(requestOf(t))
	if w, err := m.opt.Works.Get(id); err == nil {
		x := protocol.WorkTask{}
		if change != "" {
			x.Changes = []string{change}
		}
		return refTo(w, x)
	}
	ref := &protocol.WorkRef{ID: id}
	if change != "" {
		ref.Changes = []string{change}
	}
	if l, ok := m.opt.Works.Linked(id); ok {
		ref.Title, ref.DeviceID = l.Title, l.DeviceID
	}
	return ref
}

// inWork is whether a task is one of a work.
func (m *Manager) inWork(task string) bool {
	_, _, ok := m.opt.Works.Of(task)
	return ok
}

// ChangeWork renames a work for the user.
func (m *Manager) ChangeWork(ctx context.Context, id string, req protocol.ChangeWorkRequest) (protocol.Work, error) {
	if req.Version == 0 {
		return protocol.Work{}, &UserError{"缺少 version"}
	}
	if req.Title == nil {
		return protocol.Work{}, &UserError{"请写要改什么"}
	}
	w, err := m.renameWork(ctx, id, req.Version, *req.Title)
	if err != nil {
		return protocol.Work{}, err
	}
	return m.Work(ctx, w.ID)
}

func (m *Manager) renameWork(ctx context.Context, id string, version int64, title string) (reg.Work, error) {
	title = strings.TrimSpace(title)
	if err := written(protocol.TodoChange{Title: &title}); err != nil || title == "" {
		return reg.Work{}, cmp.Or(err, error(&UserError{"工作的名字不能为空"}))
	}
	w, err := m.opt.Works.Change(id, version, func(w *reg.Work) (bool, error) {
		if w.Making {
			return false, reg.ErrNotFound
		}
		w.Title = title
		return true, nil
	})
	if err != nil {
		return w, workErr(err)
	}
	if w.Talk.DeviceID == "" {
		if _, err := m.SetTitle(ctx, w.Talk.TaskID, title); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("work %s: rename its conversation: %v", id, err)
		}
	}
	m.worksChanged()
	return w, nil
}

// unfinished says of the tasks of a work, but for that of the thing but, which are not through: in the user's words.
// lined are the works for which something waits on the device of the boss.
func (m *Manager) unfinished(ctx context.Context, w reg.Work, but string, lined []string) ([]string, error) {
	b, err := m.worksBoard(ctx)
	if err != nil {
		return nil, err
	}
	tasks, parts := m.partsOf(ctx, w, b)
	var out []string
	for i, p := range parts {
		if p.Dropped || p.TodoID != "" && p.TodoID == but {
			continue
		}
		how := ""
		switch {
		case p.Column == protocol.ColumnNow:
			how = "还在做"
		case p.Column == protocol.ColumnNext:
			how = "还没开始"
		case p.Column != protocol.ColumnYou || p.Wait == protocol.WaitTest:
		case p.Wait == protocol.WaitStopped:
			how = "停在半路"
		case p.Wait == protocol.WaitMajor:
			how = "在等用户批准"
		case p.Wait == protocol.WaitAsk:
			how = "在等用户处理"
		}
		if how != "" {
			out = append(out, "「"+tasks[i].Title+"」"+how)
		}
	}
	if slices.Contains(lined, w.ID) {
		out = append(out, "还有排着队没开始的")
	}
	return out, nil
}

// wholeWork refuses to have the user try one thing of a work while others of it are not through.
func (m *Manager) wholeWork(ctx context.Context, t protocol.Todo, lined []string) error {
	w, _, ok := m.opt.Works.Of(t.TaskID)
	if !ok {
		return nil
	}
	open, err := m.unfinished(ctx, w, t.ID, lined)
	if err != nil || len(open) == 0 {
		return err
	}
	return &UserError{"「" + w.Title + "」还没全好，现在不能写怎么试，也不要叫用户来看。还差：" + strings.Join(open, "；") + "。全好了再写，用户只试一次"}
}

// EndWork is the user saying that what a work made is right: everything of it on the board is over then.
func (m *Manager) EndWork(ctx context.Context, id string, version int64) (protocol.Work, error) {
	w, err := m.opt.Works.Get(id)
	if err != nil || w.Making {
		return protocol.Work{}, ErrNoWork
	}
	if version == 0 || version != w.Version {
		return protocol.Work{}, workErr(reg.ErrMoved)
	}
	open, err := m.unfinished(ctx, w, "", nil)
	if err != nil {
		return protocol.Work{}, err
	}
	if len(open) > 0 {
		return protocol.Work{}, &ConflictError{Msg: "还不能结束：" + strings.Join(open, "；")}
	}
	if err := m.endWork(ctx, id, nil); err != nil {
		return protocol.Work{}, err
	}
	return m.Work(ctx, id)
}

// endWork notes that the work is right, by words of the user if not by their click, and then ends what it has on the board
// one by one: a riftd that stops in between goes on with it when it is back.
func (m *Manager) endWork(ctx context.Context, id string, words *protocol.TodoWords) error {
	ctx = context.WithoutCancel(ctx)
	if _, err := m.opt.Works.Change(id, 0, func(w *reg.Work) (bool, error) {
		w.Ending, w.Words, w.EndedAt = true, words, m.now().UTC().Format(stampForm)
		return true, nil
	}); err != nil {
		return workErr(err)
	}
	return m.endThings(ctx, id)
}

func (m *Manager) endThings(ctx context.Context, id string) error {
	w, err := m.opt.Works.Get(id)
	if err != nil {
		return workErr(err)
	}
	for _, x := range w.Tasks {
		list, err := m.opt.Store.TodosOf(ctx, x.TaskID)
		if err != nil {
			return err
		}
		for _, t := range list {
			if t.State != protocol.TodoDoing || !t.Rested && t.Ready == "" {
				// What began again since is not what they meant.
				continue
			}
			now, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error {
				if t.State != protocol.TodoDoing || !t.Rested && t.Ready == "" {
					return errStays
				}
				t.Settled, t.ReplaceAsk, t.ReplacedBy = nil, nil, nil
				if w.Words != nil {
					t.Settled = &protocol.TodoSettled{By: protocol.SettledBySaid, Boss: w.Title, Words: w.Words, Ready: t.Ready, Note: t.Note}
				}
				t.State, t.Ready = protocol.TodoDone, ""
				return nil
			})
			if errors.Is(err, errStays) || errors.Is(err, store.ErrNoTodo) {
				continue
			} else if err != nil {
				return todoErr(err)
			}
			m.boardChanged(now)
		}
	}
	_, err = m.opt.Works.Change(id, 0, func(w *reg.Work) (bool, error) { w.Ending, w.Words = false, nil; return false, nil })
	m.worksChanged()
	return workErr(err)
}

var errStays = errors.New("stays as it is")

// oneRight is that the user said of one thing that it is right. The user tries a work once, as a whole: with the thing that
// says how, all of it is over. A client from before knows only of the thing.
func (m *Manager) oneRight(ctx context.Context, was protocol.Todo, words *protocol.TodoWords) {
	w, _, ok := m.opt.Works.Of(was.TaskID)
	if !ok || was.Ready == "" || was.State != protocol.TodoDoing {
		return
	}
	open, err := m.unfinished(ctx, w, was.ID, nil)
	if err == nil && len(open) == 0 {
		err = m.endWork(ctx, w.ID, words)
	}
	if err != nil {
		log.Printf("work %s: end it with %s: %v", w.ID, was.ID, err)
	}
}

// notItsPlace says why a tool may not write where it is pointed at: a task of a work changes only what it was given of it.
func (m *Manager) notItsPlace(t *task, tool string, input map[string]any) string {
	p, ok := policy.ToolPath(tool, input)
	if !ok || p == "" || !policy.Writes(tool) {
		return ""
	}
	w, x, ok := m.opt.Works.Of(t.t.ID)
	if !ok || !w.Open() {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(runsIn(t, input), p)
	}
	real := realOrClean(p)
	for _, pl := range w.Places {
		if slices.Contains(x.Changes, pl.ID) || !inDir(real, pl.Real) {
			continue
		}
		if pl.How == protocol.WorkLook {
			return "「" + pl.Name + "」在这个工作里只看不改。要改，先告诉总管"
		}
		return "这个任务不改「" + pl.Name + "」，同一份文件夹同时只有一个任务能改。要改，先告诉总管，由它另派"
	}
	return ""
}

// seesPlace is whether p is in a folder of the work t belongs to: each of its tasks may look at all of them.
func (m *Manager) seesPlace(t *task, p string) bool {
	w, _, ok := m.opt.Works.Of(t.t.ID)
	if !ok || !w.Open() {
		return false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(t.t.Workdir, p)
	}
	real := realOrClean(p)
	return slices.ContainsFunc(w.Places, func(x reg.Place) bool { return inDir(real, x.Real) })
}

func inDir(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return dir != "" && err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// noScriptIn is whether the project's init script is not to run for t: it did in that copy, or t only looks at a folder
// that the script would change.
func (m *Manager) noScriptIn(t protocol.Task) bool {
	w, x, ok := m.opt.Works.Of(t.ID)
	if ok && len(x.Changes) == 0 {
		return true
	}
	if !ok {
		return false
	}
	return slices.ContainsFunc(w.Places, func(p reg.Place) bool { return p.SetUp && p.Dir == t.Workdir })
}

// wasSetUp notes that the init script went through in the copy t works in.
func (m *Manager) wasSetUp(t protocol.Task) {
	w, _, ok := m.opt.Works.Of(t.ID)
	if !ok {
		return
	}
	if _, err := m.opt.Works.Change(w.ID, 0, func(w *reg.Work) (bool, error) {
		for i := range w.Places {
			if p := &w.Places[i]; p.How == protocol.WorkCopy && p.Dir == t.Workdir {
				p.SetUp = true
			}
		}
		return false, nil
	}); err != nil {
		// It runs once more then.
		log.Printf("work %s: note that the init script went through: %v", w.ID, err)
	}
}
