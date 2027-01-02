package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/store"
)

const (
	todoTitle  = 100
	todoText   = 4000
	todoLine   = 1000
	todoResult = 2000
	// maxAdded is how many things that are not over one task may have added.
	maxAdded = 20
	donePage = 30
)

const lookAndSay = "看一下它的结论，没问题就点“没问题”"

// board keeps, in memory, which tasks do something on the board, for others to ask without reading it.
type board struct {
	// doing are tasks by what they do.
	doing map[string]string
	edits edits
	// read is what becomes of those that are only there to be read, by their ids.
	read map[string]protocol.TodoRead
	// only is, of the tasks of a boss that are at rest, whether they changed no code, as far as that is known.
	only map[string]bool
}

func (m *Manager) doingTodo(task string) string {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	return m.board.doing[task]
}

// boardChanged tells clients to read the board again, and keeps up which task does what.
func (m *Manager) boardChanged(t protocol.Todo) {
	m.boardMu.Lock()
	for task, id := range m.board.doing {
		if id == t.ID {
			delete(m.board.doing, task)
		}
	}
	if t.State == protocol.TodoDoing && t.TaskID != "" {
		m.board.doing[t.TaskID] = t.ID
	}
	m.boardMu.Unlock()
	if t.Queue != nil {
		m.fillSoon()
	}
	if t.State == protocol.TodoDoing && t.Rested {
		m.readSoon()
	}
	m.broadcast(Notice{Todos: true})
}

// loadBoard reads which task does what, and puts back what was being given to a task as riftd stopped.
func (m *Manager) loadBoard(ctx context.Context) error {
	if err := m.opt.Store.ForgetUnanswered(ctx, "Rift 重启了，没有等到回答，可以再问一次"); err != nil {
		return err
	}
	list, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	for _, t := range list {
		if settled, err := m.settleLine(ctx, t); err != nil {
			return err
		} else if settled || t.State != protocol.TodoDoing {
			continue
		}
		if _, ok := m.kinship(t.TaskID); ok {
			m.board.doing[t.TaskID] = t.ID
			continue
		}
		if m.cutShort(t) {
			continue
		}
		if _, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, putBack); err != nil {
			return err
		}
	}
	return nil
}

func putBack(t *protocol.Todo) error {
	if t.TaskID != "" {
		t.LastTaskID = t.TaskID
	}
	t.State, t.TaskID, t.Ready, t.Result, t.Rested = protocol.TodoNext, "", "", "", false
	t.Settled, t.Kept, t.Decide, t.Unsaid, t.Begin = nil, false, nil, false, nil
	return nil
}

// doers is how the tasks are that do what is on the board, and who stopped them.
type doers struct {
	tasks map[string]protocol.Task
	stops map[string]store.Stop
	// ahead is how many go before each of what waits for room.
	ahead map[string]int
}

// halt says why the task that does something stands still, as far as that is known.
func (w doers) halt(t protocol.Task) *protocol.TodoHalt {
	by, stopped := w.stops[t.ID]
	switch {
	case t.Status == protocol.TaskError:
		return &protocol.TodoHalt{Why: protocol.HaltError}
	case t.CutOff != nil:
		return &protocol.TodoHalt{Why: protocol.HaltCut, Cause: t.CutOff.Cause}
	case stopped && by.ByTask == "":
		return &protocol.TodoHalt{Why: protocol.HaltUser}
	case stopped:
		return &protocol.TodoHalt{Why: protocol.HaltTask, By: by.Title}
	}
	return nil
}

// shown works out where t stands from what its task is at.
func (m *Manager) shown(ctx context.Context, t protocol.Todo, at doers) (protocol.Todo, error) {
	t.Begin = nil
	task, there := at.tasks[t.TaskID]
	if there && task.CategoryID != "" {
		t.CategoryID = task.CategoryID
	}
	// Kept is only what another boss than the one of the project added.
	if m.ofBoss(t, t.CategoryID) {
		// The project is on another device, where it is to be done.
	} else if t.Place != nil {
		t.CategoryID = m.bossOfPlace(*t.Place)
	} else if t.CategoryID == "" || !m.looksAfter(t.CategoryID, t.Project) {
		t.CategoryID = m.categoryOfProject(t.Project)
	}
	if there {
		if t.Title == "" {
			t.Title = task.Title
		}
		card, err := m.opt.Store.Card(ctx, t.TaskID)
		if err != nil {
			return t, err
		}
		if card.UpdatedAt != "" {
			t.Card = &card
		}
	}
	you := func(w protocol.TodoWait) { t.Column, t.Wait = protocol.ColumnYou, w }
	shows := protocol.TodoColumn("")
	switch t.State {
	case protocol.TodoDone, protocol.TodoDropped:
		t.Column = protocol.ColumnDone
	case protocol.TodoLater:
		if t.Column = protocol.ColumnLater; t.RemindAt != "" && t.RemindAt <= m.now().Format(time.DateOnly) {
			you(protocol.WaitRemind)
		}
	case protocol.TodoNext:
		if t.Column = protocol.ColumnNext; t.Major != "" && !t.Approved {
			you(protocol.WaitMajor)
		}
		if t.Queue != nil {
			q := *t.Queue
			q.Ahead = at.ahead[t.ID]
			if t.Queue = &q; lined(t) && t.Text == "" && t.Why == "" {
				if t.Text = inLineNote; q.Stuck != "" {
					t.Text = stuckNote + q.Stuck
				}
			}
		}
	default:
		t.Column = protocol.ColumnNow
		switch {
		case there && task.Status == protocol.TaskWaiting:
			you(protocol.WaitAsk)
		case there && (task.Status == protocol.TaskError || task.Status == protocol.TaskInterrupted):
			you(protocol.WaitStopped)
			if t.Halt = at.halt(task); task.CutOff != nil && task.CutOff.Going {
				// It goes on by itself as soon as there is a network.
				shows = protocol.ColumnNow
			}
		case t.Ready != "":
			you(protocol.WaitTest)
			t.Read = m.readAs(t.ID)
		case there && throughWith(t, task):
			shows = protocol.ColumnFinished
		}
		t.Clash = m.clashes(t.TaskID, at.tasks)
	}
	if t.ReplaceAsk != nil && t.Column != protocol.ColumnDone {
		shows = protocol.ColumnYou
	}
	t.Work = m.workOfTodo(t)
	if there && task.WaitsFor != nil && t.State == protocol.TodoDoing && task.Status != protocol.TaskRunning {
		t.WaitsFor = task.WaitsFor
		if t.Wait == protocol.WaitStopped {
			// It had stopped, and was told something since: that goes out by itself.
			t.Column, t.Wait, t.Halt = protocol.ColumnNow, "", nil
		}
		if t.Column == protocol.ColumnNow {
			// It has yet to begin, or to go on.
			shows = protocol.ColumnNext
		}
	}
	t.Shows = protocol.TodoColumn(orElse(string(shows), string(t.Column)))
	for _, ref := range []**protocol.TodoRef{&t.ReplacedBy, &t.ReplaceAsk} {
		if *ref != nil && (*ref).DeviceID != "" {
			x := **ref
			x.Device = m.deviceName(x.DeviceID)
			*ref = &x
		}
	}
	if t.Place != nil {
		t.Place = m.whereNow(*t.Place)
	}
	if t.Moving != nil {
		mv := *t.Moving
		mv.Device = m.deviceName(mv.DeviceID)
		t.Moving = &mv
	}
	t.Ask = m.askShown(t)
	return t, nil
}

// throughWith is whether the agent of task did what it could about t, and what came of it has yet to be checked. One that
// says it is stuck did not.
func throughWith(t protocol.Todo, task protocol.Task) bool {
	if task.Status != protocol.TaskIdle || t.Card != nil && t.Card.Blocked != "" {
		return false
	}
	// Until 0.1.6 only the result was noted.
	return t.Rested || t.Result != "" && task.BackgroundRunning == 0
}

func (m *Manager) doers(ctx context.Context) (doers, error) {
	all, err := m.Tasks(ctx)
	if err != nil {
		return doers{}, err
	}
	stops, err := m.opt.Store.Stops(ctx)
	if err != nil {
		return doers{}, err
	}
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return doers{}, err
	}
	out := doers{make(map[string]protocol.Task, len(all)), stops, aheadOf(todos)}
	for _, t := range all {
		out.tasks[t.ID] = t
	}
	return out, nil
}

// Todos is Board without what was dropped.
func (m *Manager) Todos(ctx context.Context, words string, limit int) (protocol.TodoList, error) {
	return m.Board(ctx, words, limit, false)
}

// Board is all that is not over on this device, and what is, the latest first and no more than limit; words narrows both
// down. What was dropped is among the latter when dropped is set.
func (m *Manager) Board(ctx context.Context, words string, limit int, dropped bool) (protocol.TodoList, error) {
	none := protocol.TodoList{Todos: []protocol.Todo{}}
	if limit <= 0 || limit > 500 {
		limit = donePage
	}
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return none, err
	}
	var done []protocol.Todo
	if dropped {
		done, err = m.opt.Store.EndedTodos(ctx, words, limit+1)
	} else {
		done, err = m.opt.Store.OverTodos(ctx, protocol.TodoDone, words, limit+1)
	}
	if err != nil {
		return none, err
	}
	out := none
	if len(done) > limit {
		done, out.MoreDone = done[:limit], true
	}
	at, err := m.doers(ctx)
	if err != nil {
		return none, err
	}
	for _, t := range append(open, done...) {
		if t, err = m.shown(ctx, t, at); err != nil {
			return none, err
		}
		if words == "" || strings.Contains(strings.ToLower(t.Title+"\n"+t.Text+"\n"+t.Why+"\n"+t.Result+"\n"+t.Note), strings.ToLower(words)) {
			out.Todos = append(out.Todos, t)
		}
	}
	out.Hands, err = m.bossHands(ctx, open)
	return out, err
}

// Dropped lists what is not to be done, for the user to look through.
func (m *Manager) Dropped(ctx context.Context) ([]protocol.Todo, error) {
	list, err := m.opt.Store.OverTodos(ctx, protocol.TodoDropped, "", 200)
	for i := range list {
		list[i].Ask = nil
	}
	return list, err
}

func (m *Manager) oneShown(ctx context.Context, t protocol.Todo, err error) (protocol.Todo, error) {
	if err != nil {
		return protocol.Todo{}, todoErr(err)
	}
	m.boardChanged(t)
	at, err := m.doers(ctx)
	if err != nil {
		return protocol.Todo{}, err
	}
	return m.shown(ctx, t, at)
}

func todoErr(err error) error {
	if errors.Is(err, store.ErrTodoMoved) || errors.Is(err, store.ErrTodoMoving) {
		return &UserError{err.Error()}
	}
	return err
}

// written checks what is written about a thing.
func written(ch protocol.TodoChange) error {
	for _, f := range []struct {
		name string
		text *string
		most int
	}{{"标题", ch.Title, todoTitle}, {"说明", ch.Text, todoText}, {"为什么要做", ch.Why, todoLine}, {"重大的原因", ch.Major, todoLine},
		{"怎么测", ch.Ready, todoLine}, {"要用户定什么", ch.Decide, todoLine}, {"结果", ch.Result, todoResult}, {"原因", ch.Note, todoLine}} {
		if f.text == nil {
			continue
		}
		if utf8.RuneCountInString(*f.text) > f.most {
			return &UserError{fmt.Sprintf("%s最多 %d 个字", f.name, f.most)}
		}
		if memory.Secret(*f.text, nil) != "" {
			return &UserError{f.name + "里像是有密码或密钥，没有保存。请去掉再写"}
		}
	}
	if ch.Title != nil && strings.TrimSpace(*ch.Title) == "" {
		return &UserError{"请写一句话说明是什么事"}
	}
	if ch.RemindAt != nil && *ch.RemindAt != "" {
		if _, err := time.Parse(time.DateOnly, *ch.RemindAt); err != nil {
			return &UserError{"提醒日期要写成 2026-12-31"}
		}
	}
	return nil
}

// fill puts the texts of ch into t.
func fill(t *protocol.Todo, ch protocol.TodoChange) {
	for _, f := range []struct{ to, from *string }{{&t.Title, ch.Title}, {&t.Text, ch.Text}, {&t.Why, ch.Why}, {&t.Major, ch.Major},
		{&t.Ready, ch.Ready}, {&t.Result, ch.Result}, {&t.Note, ch.Note}, {&t.RemindAt, ch.RemindAt}} {
		if f.from != nil {
			*f.to = strings.TrimSpace(*f.from)
		}
	}
}

func (m *Manager) todoProject(ch protocol.TodoChange) (string, error) {
	if ch.Project == nil || *ch.Project == "" {
		return "", nil
	}
	return m.findProject(*ch.Project, m.opt.Workdirs.Projects())
}

// AddTodo puts something on the board for the user.
func (m *Manager) AddTodo(ctx context.Context, ch protocol.TodoChange) (protocol.Todo, error) {
	if ch.Title == nil {
		ch.Title = new(string)
	}
	if err := written(ch); err != nil {
		return protocol.Todo{}, err
	}
	project, err := m.todoProject(ch)
	if err != nil {
		return protocol.Todo{}, err
	}
	t := protocol.Todo{ID: "todo_" + randHex(8), Project: project, State: protocol.TodoNext}
	if ch.State != nil && *ch.State == protocol.TodoLater {
		t.State = protocol.TodoLater
	}
	fill(&t, ch)
	added, err := m.opt.Store.AddTodo(ctx, t)
	return m.oneShown(ctx, added, err)
}

// ChangeTodo changes something for the user.
func (m *Manager) ChangeTodo(ctx context.Context, id string, ch protocol.TodoChange) (protocol.Todo, error) {
	before, _ := m.opt.Store.Todo(ctx, id)
	if err := written(ch); err != nil {
		return protocol.Todo{}, err
	}
	project, err := m.todoProject(ch)
	if err != nil {
		return protocol.Todo{}, err
	}
	if ch.Approved != nil && *ch.Approved && ch.Version == 0 {
		return protocol.Todo{}, &UserError{"看一下最新的内容再批准"}
	}
	if ch.State != nil && *ch.State == protocol.TodoNext {
		if err := m.backToWork(ctx, id); err != nil {
			return protocol.Todo{}, err
		}
	}
	if ch.Text != nil && (strings.TrimSpace(*ch.Text) == inLineNote || strings.HasPrefix(strings.TrimSpace(*ch.Text), stuckNote)) {
		// It only stood there.
		ch.Text = nil
	}
	if ch.Read && (ch.State == nil || *ch.State != protocol.TodoDone || m.readAs(id) != protocol.ReadLong) {
		return protocol.Todo{}, &UserError{"它刚变过，不是早看过的结论了。看一下再点"}
	}
	stop, left, lineOwner := "", false, ""
	t, err := m.opt.Store.ChangeTodo(ctx, id, ch.Version, func(t *protocol.Todo) error {
		if left = lined(*t); left {
			was := t.Queue.Start.Caller.TaskID
			defer func() {
				if left = !lined(*t) && !waitsForYes(*t); left {
					lineOwner = was
				}
			}()
		}
		defer m.answering(t)()
		defer leaveLine(t)
		fill(t, ch)
		if ch.Project != nil {
			t.Project = project
		}
		if ch.Approved != nil {
			t.Approved = *ch.Approved
		}
		instead := t.ReplaceAsk
		if ch.ReplacedBy != nil || ch.State != nil {
			t.ReplaceAsk = nil
		}
		if ch.State == nil || *ch.State == t.State {
			return nil
		}
		t.ReplacedBy = nil
		settled := t.Settled
		t.Settled = nil
		switch *ch.State {
		case protocol.TodoNext:
			// What was begun goes on where it was: what was there to be looked at still is.
			if _, there := m.kinship(t.TaskID); there && t.State != protocol.TodoDoing {
				t.State = protocol.TodoDoing
				takenBack(t, settled)
				return nil
			}
			err := putBack(t)
			takenBack(t, settled)
			return err
		case protocol.TodoLater, protocol.TodoDropped, protocol.TodoDone:
			if t.State == protocol.TodoDoing && *ch.State != protocol.TodoDone {
				stop = t.TaskID
			}
			if ch.Read {
				t.Settled = &protocol.TodoSettled{By: protocol.SettledBySwept, Ready: t.Ready, Note: t.Note}
			}
			if t.State = *ch.State; t.State != protocol.TodoLater {
				t.Ready = ""
			}
			if t.State == protocol.TodoDropped && ch.ReplacedBy != nil && instead != nil && *ch.ReplacedBy == instead.ID {
				t.ReplacedBy = instead
			}
			return nil
		}
		return &UserError{"不能这样改"}
	})
	if err != nil {
		return protocol.Todo{}, todoErr(err)
	}
	if stop != "" {
		if err := m.Interrupt(ctx, stop); err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrNotRunning) {
			log.Printf("stop task %s, whose work was put aside: %v", stop, err)
		}
	}
	m.answerSoon(t)
	m.lookAgain(ctx, t)
	if t.State == protocol.TodoDone {
		m.oneRight(ctx, before, nil)
	}
	if left {
		m.outOfLine(ctx, lineOwner, t)
	}
	return m.oneShown(ctx, t, nil)
}

// DeleteTodo forgets something without a trace, unlike dropping it.
func (m *Manager) DeleteTodo(ctx context.Context, id string) error {
	t, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		return err
	}
	if err := m.dropTodo(ctx, t); err != nil {
		return todoErr(err)
	}
	if lined(t) {
		m.outOfLine(ctx, t.Queue.Start.Caller.TaskID, t)
	}
	if ask := m.askOf(t); ask != nil && waitsForYes(t) && !m.closing.Load() {
		gone := t
		gone.Ask = ask
		m.pumps.Go(func() { m.passOnAnswer(context.Background(), gone, protocol.TodoAnswer{Said: protocol.SaidDeleted}) })
	}
	t.State = protocol.TodoDropped
	m.boardChanged(t)
	return nil
}

// TodoBack has the task that did something go on with what is still wrong with it, in the user's words.
func (m *Manager) TodoBack(ctx context.Context, id, text string) (protocol.Todo, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return protocol.Todo{}, &UserError{"请写一句哪里不对"}
	}
	was, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		return protocol.Todo{}, err
	}
	k, there := m.kinship(was.TaskID)
	if err := m.backToWork(ctx, id); err != nil {
		return protocol.Todo{}, err
	}
	t, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		if there {
			t.State, t.Ready, t.Result, t.Rested, t.ReplacedBy, t.ReplaceAsk = protocol.TodoDoing, "", "", false, nil, nil
			t.Settled, t.Kept, t.Decide, t.Unsaid = nil, false, nil, false
			return nil
		}
		t.Text = strings.TrimSpace(t.Text + "\n\n还有问题：" + text)
		if utf8.RuneCountInString(t.Text) > todoText {
			return &UserError{"说明已经太长，先删掉一些再写"}
		}
		return putBack(t)
	})
	if err != nil {
		return protocol.Todo{}, todoErr(err)
	}
	if there {
		if k.parent != "" {
			if err := m.opt.Store.SetOwed(ctx, was.TaskID); err != nil {
				return protocol.Todo{}, err
			}
		}
		if _, err := m.Send(ctx, was.TaskID, protocol.SendMessageRequest{Text: text, ClientMsgID: "todo_" + randHex(12), Mode: m.sendMode(was.TaskID)}); err != nil {
			return protocol.Todo{}, err
		}
	}
	return m.oneShown(ctx, t, nil)
}

// sendMode queues what is sent to a task that is at work.
func (m *Manager) sendMode(id string) protocol.SendMode {
	if t, err := m.lock(id); err == nil {
		defer t.mu.Unlock()
		if active(t) {
			return protocol.SendQueue
		}
	}
	return ""
}

// holdTodo keeps something for the task that is about to be made for it, so that no other takes it meanwhile. done
// says which task that is; empty puts it back.
func (m *Manager) holdTodo(ctx context.Context, id string, byUser bool) (t protocol.Todo, done func(task string), err error) {
	var was protocol.Todo
	t, err = m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		was = *t
		defer m.answering(t)()
		return takeable(t, byUser)
	})
	if err != nil {
		return t, nil, todoErr(err)
	}
	return t, func(task string) {
		ctx := context.WithoutCancel(ctx)
		now, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
			if t.TaskID = task; task == "" {
				t.State, t.Approved = was.State, was.Approved
			} else {
				t.LastTaskID, t.Queue = "", nil
				if t.Ask != nil {
					t.Ask.Start = nil
				}
			}
			return nil
		})
		if err != nil {
			log.Printf("note who does %s: %v", id, err)
			return
		}
		m.boardChanged(now)
		m.answerSoon(now)
	}, nil
}

// takeable begins t, or says why it cannot be begun.
func takeable(t *protocol.Todo, byUser bool) error {
	switch {
	case t.State == protocol.TodoDoing:
		return &UserError{"已经有任务在做这件事了"}
	case t.State == protocol.TodoDone || t.State == protocol.TodoDropped:
		return &UserError{"这件事已经结束了"}
	case pending(*t):
		return &UserError{"另一台设备可能已经开始做这件事了，Rift 正在核对，先等一下，不要另外开始"}
	case byUser:
		// To begin it is to agree to it.
		t.Approved = t.Major != ""
	case t.State == protocol.TodoLater:
		return &UserError{"用户说这件事暂时不做，要做先问用户"}
	case t.Major != "" && !t.Approved:
		return &UserError{"这件事是重大的，要等用户批准：" + t.Major}
	}
	t.State, t.Ready, t.Result, t.TaskID, t.Rested, t.ReplaceAsk = protocol.TodoDoing, "", "", "", false, nil
	t.Note = withoutWhy(t.Note)
	t.Settled, t.Kept, t.Decide, t.Unsaid = nil, false, nil, false
	return nil
}

// todoMoves keeps something up with the task that does it. Caller holds t.mu.
func (m *Manager) todoMoves(ctx context.Context, t *task) {
	if t.t.Status == protocol.TaskRunning {
		m.forgetOnly(t.t.ID)
	}
	id := m.doingTodo(t.t.ID)
	if id == "" {
		return
	}
	if t.t.Status != protocol.TaskRunning {
		m.broadcast(Notice{Todos: true})
		return
	}
	// It is at it again.
	now, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(x *protocol.Todo) error {
		x.Ready, x.Result, x.Rested, x.Kept, x.Decide, x.Unsaid, x.Begin = "", "", false, false, nil, false, nil
		return nil
	})
	if err != nil {
		log.Printf("todo %s: note that its task goes on: %v", id, err)
		return
	}
	m.boardChanged(now)
}

// todoRests notes what came of something once its task is finished with it. Work of a boss is for the boss to check, which
// then says how the user can try it; anything else is for the user to look at. Caller holds t.mu.
func (m *Manager) todoRests(ctx context.Context, t *task) error {
	id := m.doingTodo(t.t.ID)
	if id == "" || t.t.Status != protocol.TaskIdle {
		return nil
	}
	talk, err := m.opt.Store.Talk(ctx, t.t.ID)
	if err != nil {
		return err
	}
	said := lastAnswer(talk)
	given := m.forABoss(t.kin)
	now, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(x *protocol.Todo) error {
		if x.State != protocol.TodoDoing || x.TaskID != t.t.ID {
			return nil
		}
		if x.Result == "" {
			x.Result = clipped(said, todoResult)
		}
		if !x.Rested {
			x.Unsaid = x.Decide == nil
		}
		x.Begin = nil
		if x.Rested = true; x.Ready == "" && !given {
			x.Ready = lookAndSay
		}
		return nil
	})
	if err != nil {
		return err
	}
	m.boardChanged(now)
	return nil
}

// forABoss is whether there is a boss that checks what a task of kind k did.
func (m *Manager) forABoss(k kin) bool {
	giver, given := m.givenBy(k)
	return given && giver.Bossy() && !m.leaderless(k)
}

// showOnlyRead has the user look at once at what a task of a boss is through with, when there is nothing in it to check:
// it changed no code. Whatever cannot be told stays with the boss (decision 0229).
func (m *Manager) showOnlyRead(ctx context.Context, task string) error {
	id := m.doingTodo(task)
	if id == "" {
		if k, ok := m.kinship(task); !ok || !m.forABoss(k) {
			return nil
		}
		only, err := m.onlyRead(ctx, task)
		if err == nil {
			m.setOnly(task, only)
		}
		return err
	}
	was, err := m.opt.Store.Todo(ctx, id)
	if err != nil || !was.Rested || was.Ready != "" || was.Result == "" {
		return err
	}
	if c, err := m.opt.Store.Card(ctx, task); err != nil || c.Blocked != "" {
		return err
	}
	only, err := m.onlyRead(ctx, task)
	if err != nil {
		return err
	}
	if m.setOnly(task, only); !only {
		return nil
	}
	if m.inWork(task) {
		// The user looks at a work once, as a whole: its boss says when.
		return nil
	}
	now, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(x *protocol.Todo) error {
		// Meanwhile it may have gone on.
		if x.State == protocol.TodoDoing && x.TaskID == task && x.Rested && x.Ready == "" && x.Result == was.Result {
			x.Ready = lookAndSay
		}
		return nil
	})
	if err == nil {
		m.boardChanged(now)
	}
	return err
}

// lookAgain sorts something whose task has been at rest for a while, as after a restart or once the user took it up again.
func (m *Manager) lookAgain(ctx context.Context, t protocol.Todo) {
	if t.State != protocol.TodoDoing || t.Ready != "" {
		return
	}
	if task, err := m.Task(ctx, t.TaskID); err == nil && task.Status == protocol.TaskIdle {
		m.rested(t.TaskID)
	}
}

// todoLoses forgets a deleted task, which storage has taken from what it did.
func (m *Manager) todoLoses(task string) {
	m.boardMu.Lock()
	delete(m.board.doing, task)
	m.boardMu.Unlock()
	m.fillSoon()
	m.broadcast(Notice{Todos: true})
}

// boardWork puts work a boss has just given away on the board.
func (m *Manager) boardWork(ctx context.Context, from protocol.Task, me kin, child protocol.Task, project, title string) error {
	ch := protocol.TodoChange{}
	if title = strings.TrimSpace(title); title != "" && written(protocol.TodoChange{Title: &title}) == nil {
		ch.Title = &title
	}
	t := protocol.Todo{ID: "todo_" + randHex(8), Project: project, CategoryID: m.categoryOf(me), State: protocol.TodoDoing, TaskID: child.ID, AddedBy: &protocol.MessageFrom{TaskID: from.ID, Title: from.Title, Kind: protocol.MessageNote, DeviceID: me.device}}
	fill(&t, ch)
	added, err := m.opt.Store.AddTodo(ctx, t)
	if err != nil {
		return err
	}
	m.boardChanged(added)
	return nil
}

// cardMoved has clients read the board again when what a task says about its work shows there.
func (m *Manager) cardMoved(task string) {
	if m.doingTodo(task) != "" {
		m.broadcast(Notice{Todos: true})
	}
}

// alike is whether two titles are about the same thing, as far as their words tell.
func alike(a, b string) bool {
	x, y := pairs(a), pairs(b)
	if len(x) == 0 || len(y) == 0 {
		return plain(a) != "" && plain(a) == plain(b)
	}
	both := 0
	for p := range x {
		if y[p] {
			both++
		}
	}
	return float64(both)/float64(len(x)+len(y)-both) >= 0.6
}

func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// pairs are the neighbouring letters of s.
func pairs(s string) map[string]bool {
	r := []rune(plain(s))
	out := map[string]bool{}
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])] = true
	}
	return out
}

// hubTodoReplace ends something because another is done instead. A boss may do that with what it brought up itself; about
// anything else the user is asked.
func (m *Manager) hubTodoReplace(ctx context.Context, from protocol.Task, me kin, was protocol.Todo, id string, note *string) (string, error) {
	if !me.bossy() {
		return "", &UserError{"一件事被别的取代，要由总管来标"}
	}
	by, err := m.visibleTodo(ctx, me, id)
	if err != nil {
		return "", err
	}
	if by.ID == was.ID || by.State == protocol.TodoDropped {
		return "", &UserError{"取代它的要是任务板上另一件还算数的事"}
	}
	return m.replaceHere(ctx, from, me, was, protocol.TodoRef{ID: by.ID, Title: m.calledHere(ctx, by)}, note)
}

// replaceHere is that for something this device keeps, once it is known what by is.
func (m *Manager) replaceHere(ctx context.Context, from protocol.Task, me kin, was protocol.Todo, by protocol.TodoRef, note *string) (string, error) {
	own := was.AddedBy != nil && m.gaveAway(from.ID, me, was.AddedBy.TaskID)
	// Asked before the board is changed: see Store.ChangeTodo.
	busy := was.State == protocol.TodoDoing && m.atIt(was.TaskID)
	said := ""
	now, err := m.opt.Store.ChangeTodo(ctx, was.ID, 0, func(t *protocol.Todo) error {
		if t.State == protocol.TodoDone || t.State == protocol.TodoDropped {
			return &UserError{"这件事已经结束了"}
		}
		if t.State == protocol.TodoDoing && (busy || t.TaskID != was.TaskID) {
			return &UserError{"做它的任务还没停。先用 stop_task 叫停，再标"}
		}
		ref := &protocol.TodoRef{ID: by.ID, Title: by.Title, DeviceID: by.DeviceID, At: m.now().UTC().Format(time.RFC3339Nano)}
		if was := t.ReplaceAsk; was != nil && was.ID == by.ID && was.At != "" {
			// To say so once more is no new question.
			ref.At = was.At
		}
		if note != nil {
			ref.Why = strings.TrimSpace(*note)
		}
		// What the user put aside or took back only they take up or end.
		if !own || t.State == protocol.TodoLater || t.Kept {
			t.ReplaceAsk = ref
			said = "这件事要用户同意才能结束，已经在任务板上问用户。"
			if me.device == "" {
				said += "他说把重复的收掉、清理任务板，就用 settle_todos 照他的话收走，不用请他一件件点。"
			}
			return nil
		}
		t.State, t.ReplacedBy, t.ReplaceAsk, t.Ready, t.Ask, t.Queue = protocol.TodoDropped, ref, nil, "", nil, nil
		said = "已放进“已结束”，写明由「" + by.Title + "」取代。用户能拿回来。"
		return nil
	})
	if err != nil {
		return "", todoErr(err)
	}
	m.boardChanged(now)
	return said, nil
}

// atIt is whether a task works or waits for the user.
func (m *Manager) atIt(id string) bool {
	t, err := m.lock(id)
	if err != nil {
		return false
	}
	defer t.mu.Unlock()
	return active(t)
}

// visibleTodo is the one with id, if the agent of a task of kind me may know of it.
func (m *Manager) visibleTodo(ctx context.Context, me kin, id string) (protocol.Todo, error) {
	t, err := m.opt.Store.Todo(ctx, id)
	if errors.Is(err, store.ErrNoTodo) || err == nil && !m.looksAfter(m.categoryOf(me), t.Project) && !m.ofBoss(t, m.categoryOf(me)) {
		return t, &UserError{"任务板上没有这件事"}
	}
	return t, err
}

func (m *Manager) hubTodos(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (string, error) {
	here, err := m.hubTodosHere(ctx, me, req)
	var no *UserError
	if err != nil && (m.opt.Peers == nil || !errors.As(err, &no)) {
		return "", err
	}
	if err != nil {
		here = no.Msg
	}
	return m.elsewhere(ctx, from, me, req, here), nil
}

func (m *Manager) hubTodosHere(ctx context.Context, me kin, req protocol.AgentHubRequest) (string, error) {
	want, far := "", (*protocol.TodoPlace)(nil)
	if req.Project != "" {
		var err error
		if want, err = m.findMine(me, req.Project); err != nil {
			if far, _, _ = m.placeElsewhere(me, req.Project); far == nil {
				return "", err
			}
		}
	}
	most := 10
	if req.Brief {
		most = doneCounted
	}
	list, err := m.Board(ctx, strings.TrimSpace(req.Query), most, true)
	if err != nil {
		return "", err
	}
	cat := m.categoryOf(me)
	var b strings.Builder
	for _, h := range list.Hands {
		if h.CategoryID != cat || !me.bossy() {
			continue
		}
		fmt.Fprintf(&b, "同时在做 %d / %d 件，排队 %d 件", len(h.Busy), h.Limit, h.Waiting)
		if h.Asking > 0 {
			fmt.Fprintf(&b, "；另有 %d 件做到一半在等用户", h.Asking)
		}
		for _, s := range h.Stops {
			b.WriteString("；" + stopText(s))
		}
		b.WriteString("\n")
	}
	columns := []struct {
		is   protocol.TodoColumn
		name string
	}{{protocol.ColumnYou, nowWaits}, {protocol.ColumnNow, nowGoes}, {protocol.ColumnFinished, nowEnds}, {protocol.ColumnNext, nowNext}, {protocol.ColumnLater, nowLater}, {protocol.ColumnDone, nowOver}}
	found, n := map[string][]protocol.Todo{}, 0
	for _, col := range columns {
		for _, t := range list.Todos {
			if t.Shows != col.is || !m.looksAfter(cat, t.Project) && !m.ofBoss(t, cat) || want != "" && t.Project != want || far != nil && !samePlace(t.Place, *far) {
				continue
			}
			found[col.name] = append(found[col.name], t)
			n++
		}
	}
	if n == 0 && !(req.Brief && list.MoreDone) {
		return b.String() + "任务板上没有符合的事。", nil
	}
	if req.Brief {
		if req.Query == "" {
			b.WriteString(boardHint)
		}
		for _, col := range columns {
			b.WriteString(column(col.name, found[col.name], col.is == protocol.ColumnDone && list.MoreDone, req, req.Query != "" && n <= foundWhole))
		}
		return b.String() + "\n" + notOrders, nil
	}
	// For a device with a Rift from before, and for riftd itself, which reads what is on the boards of others.
	for _, col := range columns {
		if len(found[col.name]) > 0 {
			fmt.Fprintf(&b, "## %s\n", col.name)
		}
		for _, t := range found[col.name] {
			b.WriteString(todoText1(t))
		}
	}
	return b.String() + "\n" + notOrders, nil
}

var waitWords = map[protocol.TodoWait]string{
	protocol.WaitMajor: "等用户批准", protocol.WaitAsk: "任务在等用户批准一步操作", protocol.WaitTest: "等用户看或测", protocol.WaitStopped: "停下了", protocol.WaitRemind: "到了提醒的日子",
}

func haltWord(h protocol.TodoHalt) string {
	switch h.Why {
	case protocol.HaltError:
		return "出错了"
	case protocol.HaltUser:
		return "用户停下的"
	case protocol.HaltTask:
		return "「" + h.By + "」停下的"
	}
	return "被打断了"
}

// settledWord is by what a thing was taken from the board: being gone does not mean that the user agreed to anything. most
// is how much of the user's words it repeats.
func settledWord(t protocol.Todo, most int) string {
	switch s := t.Settled; {
	case s == nil:
		return ""
	case s.Words != nil && s.By == protocol.SettledBySwept:
		return fmt.Sprintf("；用户说“%s”时一起收走的，不等于他同意了什么", clipped(s.Words.Text, most))
	case s.Words != nil:
		return fmt.Sprintf("；按用户说的“%s”收走的", clipped(s.Words.Text, most))
	}
	return "；只有结论，用户看过后收走的，不等于他同意了什么"
}

// todoText1 is one thing, for an agent.
func todoText1(t protocol.Todo) string { return thingText(t, boardFull) }

// thingText is todoText1 with no more of each kind of line than lens has.
func thingText(t protocol.Todo, lens lineLengths) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- %s「%s」", t.ID, t.Title)
	if t.Project != "" {
		fmt.Fprintf(&b, "；项目 %s", filepath.Base(t.Project))
	}
	if p := t.Place; p != nil {
		fmt.Fprintf(&b, "；项目 %s", p.Name)
		if len(p.On) > 0 {
			fmt.Fprintf(&b, "，在「%s」上", strings.Join(p.On, "」「"))
		}
		if p.Away {
			b.WriteString("，现在离线")
		}
	}
	if t.TaskID != "" {
		fmt.Fprintf(&b, "；由任务 %s 做", t.TaskID)
	}
	if t.AddedBy == nil {
		b.WriteString("；用户加的")
	}
	if w := waitWords[t.Wait]; w != "" {
		fmt.Fprintf(&b, "；%s", w)
	}
	if t.Halt != nil {
		fmt.Fprintf(&b, "，%s", haltWord(*t.Halt))
	}
	switch {
	case t.ReplaceAsk != nil:
		fmt.Fprintf(&b, "；等用户同意由 %s「%s」取代", t.ReplaceAsk.ID, t.ReplaceAsk.Title)
	case t.ReplacedBy != nil:
		fmt.Fprintf(&b, "；被 %s「%s」取代", t.ReplacedBy.ID, t.ReplacedBy.Title)
	case t.State == protocol.TodoDropped:
		b.WriteString("；" + userDropped)
	}
	b.WriteString(settledWord(t, math.MaxInt))
	switch {
	case t.Settled != nil:
	case t.Wait == protocol.WaitTest && t.Unsaid:
		b.WriteString("；你还没用 decide 写明有没有要用户定的")
	case t.Wait == protocol.WaitTest && t.Decide != nil && *t.Decide != "":
		fmt.Fprintf(&b, "；要用户定：%s", *t.Decide)
	case t.Read == protocol.ReadGoes:
		b.WriteString("；只有结论，用户看过后会自动收走；他说清理任务板，也能一起收")
	case t.Read == protocol.ReadLong:
		b.WriteString("；只有结论，他说清理任务板就能一起收")
	case t.ReplaceAsk != nil && t.Major == "" && !t.Kept && (t.Ready == "" || t.Ready == lookAndSay):
		b.WriteString("；他说收掉重复的、清理任务板，就能一起收")
	}
	if t.Kept {
		b.WriteString("；用户拿回来的，只有他自己能结束，不要再收")
	}
	if t.Wait == protocol.WaitMajor && t.Ask != nil && t.Ask.Start != nil {
		b.WriteString("，完整要求已经留着，批准后就按它开工")
	}
	if q := t.Queue; q != nil && t.State == protocol.TodoNext {
		switch {
		case q.Off && q.Stuck == "":
			b.WriteString("；用户取消了排队，要求还留着")
		case q.Stuck != "":
			fmt.Fprintf(&b, "；在排队，但没能开始：%s", q.Stuck)
		case q.Ahead > 0:
			fmt.Fprintf(&b, "；在排队，前面还有 %d 件，有空位自动开始", q.Ahead)
		default:
			b.WriteString("；在排队，有空位自动开始")
		}
	}
	if t.Moving != nil {
		fmt.Fprintf(&b, "；正在交给「%s」，还没核对清它接到没有，先不要再派", t.Moving.Device)
	}
	b.WriteString("\n")
	for _, l := range []struct{ name, text string }{{lineText, t.Text}, {lineWhy, t.Why}, {majorFor, t.Major}, {lineNote, t.Note}, {lineResult, t.Result}} {
		if l.text != "" && lens[l.name] > 0 {
			fmt.Fprintf(&b, "  %s：%s\n", l.name, clipped(strings.Join(strings.Fields(l.text), " "), lens[l.name]))
		}
	}
	for _, c := range t.Clash {
		fmt.Fprintf(&b, "  「%s」（%s）也在改 %s\n", c.Title, c.TaskID, c.File)
	}
	return b.String()
}

func (m *Manager) hubTodoAdd(ctx context.Context, from protocol.Task, me kin, byOthers bool, ch *protocol.TodoChange) (string, error) {
	if ch == nil || ch.Title == nil {
		return "", &UserError{"请写 title：一句话，用户看得懂"}
	}
	if err := written(*ch); err != nil {
		return "", err
	}
	project, place, on := m.projectOf(me.place), (*protocol.TodoPlace)(nil), ""
	if ch.Project != nil && *ch.Project != "" {
		var err error
		if project, err = m.findMine(me, *ch.Project); err != nil {
			var perr error
			if place, on, perr = m.placeElsewhere(me, *ch.Project); perr != nil {
				return "", perr
			}
			if place == nil {
				return "", err
			}
			project = ""
		}
	}
	if place == nil && !m.looksAfter(m.categoryOf(me), project) {
		return "", &UserError{"请用 project 说明是哪个项目的事"}
	}
	unchecked, err := m.putDownElsewhere(ctx, from, me, *ch.Title)
	if err != nil {
		return "", err
	}
	// Not two at once: each would miss the other.
	m.addMu.Lock()
	defer m.addMu.Unlock()
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return "", err
	}
	dropped, err := m.Dropped(ctx)
	if err != nil {
		return "", err
	}
	mine := 0
	for _, t := range append(open, dropped...) {
		if !m.looksAfter(m.categoryOf(me), t.Project) && !m.ofBoss(t, m.categoryOf(me)) {
			continue
		}
		over := t.State == protocol.TodoDropped
		if !over && t.AddedBy != nil && t.AddedBy.TaskID == from.ID {
			mine++
		}
		// What is done in another way may come up again, unless it takes the user's yes that it never had.
		if !alike(t.Title, *ch.Title) || t.ReplacedBy != nil && (t.Major == "" || t.Approved) {
			continue
		}
		if over {
			return "", &UserError{fmt.Sprintf("用户说过不做「%s」：%s。要重新提就直接问用户", t.Title, orElse(t.Note, "没写原因"))}
		}
		return "", &UserError{fmt.Sprintf("任务板上已经有差不多的一件：%s「%s」。同一件事就用 change_todo 补充它，不同的事把标题写清楚些", t.ID, t.Title)}
	}
	if mine >= maxAdded {
		return "", &UserError{fmt.Sprintf("你加的事已经有 %d 件没结束，先不要再加", mine)}
	}
	t := protocol.Todo{ID: "todo_" + randHex(8), Project: project, Place: place, CategoryID: m.categoryOf(me), State: protocol.TodoNext, AddedBy: &protocol.MessageFrom{TaskID: from.ID, Title: from.Title, Kind: protocol.MessageNote}}
	if ch.State != nil && *ch.State == protocol.TodoLater {
		if ch.Note == nil || strings.TrimSpace(*ch.Note) == "" {
			return "", &UserError{"放进暂时不做要在 note 里写原因"}
		}
		t.State = protocol.TodoLater
	}
	ch.Ready, ch.Result = nil, nil
	fill(&t, *ch)
	if t.Gen, err = m.genOf(ctx, from, me, byOthers); err != nil {
		return "", err
	}
	if t.Gen > maxGen && t.Major == "" {
		t.Major = outOfHand
	}
	added, err := m.opt.Store.AddTodo(ctx, t)
	if err != nil {
		return "", err
	}
	m.boardChanged(added)
	out := fmt.Sprintf("已加到任务板：%s「%s」。", added.ID, added.Title)
	if place != nil {
		out += "这个项目不在这台设备上，在" + on + "上；事情记在这里，要做时在那边做，离线的要等它上线才能开始。"
	}
	out += unchecked
	if added.Major != "" {
		out += "它是重大的，等用户批准后才能开始。"
		if me.bossy() {
			out += "批准卡片已经出现在这个对话里。" + writeItNow
		}
	}
	return out, nil
}

func (m *Manager) hubTodoTake(ctx context.Context, from protocol.Task, me kin, id string) (string, error) {
	if me.bossy() {
		return "", &UserError{"你不自己做事，用 start_task 带上 todo_id 派出去"}
	}
	if has := m.doingTodo(from.ID); has != "" && has != id {
		return "", &UserError{"你手上已经有一件：" + has + "。先做完它，或者用 change_todo 把它放回 next"}
	}
	if _, err := m.opt.Store.Todo(ctx, id); errors.Is(err, store.ErrNoTodo) && m.opt.Peers != nil {
		if err := m.takeFrom(ctx, from, me, id); err != nil {
			return "", err
		}
	}
	if _, err := m.visibleTodo(ctx, me, id); err != nil {
		return "", err
	}
	t, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		if t.State == protocol.TodoDoing && t.TaskID == from.ID {
			return nil
		}
		if err := takeable(t, false); err != nil {
			return err
		}
		if t.TaskID, t.LastTaskID, t.Queue = from.ID, "", nil; t.Ask != nil {
			t.Ask.Start = nil
		}
		return nil
	})
	if err != nil {
		return "", todoErr(err)
	}
	m.boardChanged(t)
	return "归你做了：\n" + todoText1(t) + m.settledTalk(ctx, id) + "动手前先看一遍：其实是重大的（发版、删数据、改方向、碰安全和凭证），就停下来问用户。", nil
}

// settledTalk is what the user asked about something and heard, for whoever does it.
func (m *Manager) settledTalk(ctx context.Context, id string) string {
	talk, err := m.opt.Store.TodoTalks(ctx, id)
	if err != nil || len(talk) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("用户之前就这件事问过：\n")
	for _, t := range talk[max(0, len(talk)-5):] {
		if t.Answer != "" && !t.Failed {
			fmt.Fprintf(&b, "- 问：%s\n  答：%s\n", clipped(t.Question, 300), clipped(t.Answer, 600))
		}
	}
	return b.String()
}

// hubTodoChange changes something for an agent; lined are the works for which something waits in line on the device of the
// boss that asks, when that is another one.
func (m *Manager) hubTodoChange(ctx context.Context, from protocol.Task, me kin, id string, ch *protocol.TodoChange, lined []string) (string, error) {
	if ch == nil {
		return "", &UserError{"请写要改什么"}
	}
	if err := written(*ch); err != nil {
		return "", err
	}
	if ch.Approved != nil {
		return "", &UserError{"批准只能由用户自己点"}
	}
	was, err := m.visibleTodo(ctx, me, id)
	if err != nil {
		return "", err
	}
	doer := was.TaskID == from.ID
	// Whose work a boss checks does not say itself that the user can try it.
	checked := doer && m.forABoss(me)
	if k, ok := m.kinship(was.TaskID); ok && !doer {
		doer = m.gave(from.ID, me, k)
	}
	added := was.AddedBy != nil
	if ch.ReplacedBy != nil {
		return m.hubTodoReplace(ctx, from, me, was, *ch.ReplacedBy, ch.Note)
	}
	if ch.Decide != nil && (!me.bossy() || !doer) {
		return "", &UserError{"有没有要用户定的，由派这件事的总管写"}
	}
	over := ch.State != nil && *ch.State == protocol.TodoDone
	tells := ch.Ready != nil && strings.TrimSpace(*ch.Ready) != ""
	if checked && tells {
		// It may still change code after it said so.
		return "", &UserError{"能不能给用户看，由总管检查后决定。把结果和怎么试写进结论就行；没改代码的，你停下来以后 Rift 会直接给用户看"}
	}
	if me.bossy() && doer && (tells || over) {
		if err := m.wholeWork(ctx, was, lined); err != nil {
			return "", err
		}
	}
	if doer && me.bossy() && over && !tells && was.Ready == "" {
		if only, err := m.onlyRead(ctx, was.TaskID); err != nil && !errors.Is(err, ErrNotFound) {
			return "", err
		} else if !only {
			return "", &UserError{"它改了代码，或者看不出有没有改。请在 ready 里写用户怎么试，写了才会给用户看"}
		}
	}
	// A boss on another device may be of an earlier Rift, whose tool has no said; one of today knows of it anyway.
	inWords := func(hint string) string {
		if me.device != "" || !me.bossy() {
			return ""
		}
		return hint
	}
	said := "已改好。"
	t, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		defer leaveLine(t)
		if ch.Major != nil && t.Major != "" && strings.TrimSpace(*ch.Major) == "" {
			return &UserError{"重大的只有用户能改成普通的"}
		}
		if (ch.Title != nil || ch.Text != nil || ch.Why != nil) && !added && !doer {
			return &UserError{"这是用户写的，要改先问用户"}
		}
		if (ch.Ready != nil || ch.Result != nil) && !doer {
			return &UserError{"不是你在做的事，不能写它的结果"}
		}
		if t.Major == "" && ch.Major != nil && strings.TrimSpace(*ch.Major) != "" {
			t.Approved = false
		}
		if ch.Decide != nil {
			if t.State != protocol.TodoDoing || !t.Rested {
				return &UserError{"它现在不在等用户看，不用写有没有要他定的"}
			}
			decide := strings.TrimSpace(*ch.Decide)
			t.Decide, t.Unsaid = &decide, false
		}
		c, old := *ch, *t
		c.State, c.Project = nil, nil
		fill(t, c)
		if t.State == protocol.TodoNext && t.Approved && (t.Title != old.Title || t.Text != old.Text || t.Why != old.Why || t.Major != old.Major) {
			// The yes was to what it said before.
			t.Approved = false
			said = "已改好。它是重大的，内容变了，要用户再批准一次。"
		}
		if me.bossy() && waitsForYes(*t) && m.askOf(*t) == nil {
			t.Ask = &protocol.TodoAsk{TaskID: from.ID, DeviceID: me.device}
		}
		if ch.State == nil || *ch.State == t.State {
			return nil
		}
		switch *ch.State {
		case protocol.TodoNext:
			if t.State == protocol.TodoLater {
				return &UserError{"用户放下的事，要用户同意才拿出来。你可以建议他"}
			}
			if t.State != protocol.TodoDoing || !doer {
				return &UserError{"不是你在做的事，不能放回"}
			}
			return putBack(t)
		case protocol.TodoLater:
			switch {
			case !added:
				return &UserError{"用户加的事只有用户能放下"}
			case t.State != protocol.TodoNext:
				return &UserError{"已经在做的事，要放下先问用户。" + inWords("他已经说过先不做的，用 settle_todos 照他的原话放下")}
			case t.Note == "":
				return &UserError{"放进暂时不做要在 note 里写原因"}
			}
			t.State = protocol.TodoLater
			return nil
		case protocol.TodoDone:
			switch {
			case t.State != protocol.TodoDoing || !doer:
				return &UserError{"不是你在做的事，不能说它做完了"}
			case t.Result == "":
				return &UserError{"请在 result 里写用户能感觉到的结果"}
			}
			if checked && t.Ready == "" {
				said = "结果记下了。你停下来以后由总管检查，能试了它会告诉用户。"
				return nil
			}
			t.Ready = orElse(t.Ready, lookAndSay)
			said = "已放到“等你”，用户点“没问题”才算结束。" + inWords("他在对话里已经说可以的，用 settle_todos 照他的原话收走。")
			return nil
		}
		return &UserError{"不做一件事要由用户定，你可以建议他"}
	})
	if err != nil {
		return "", todoErr(err)
	}
	m.boardChanged(t)
	if t.Ready != "" && ch.Ready != nil {
		said = "已放到“等你”，用户会看到怎么测。"
	}
	switch {
	case ch.Decide == nil && over && t.Unsaid && t.Ready == lookAndSay:
		said += inWords("还要写 decide：有要用户定的写是什么，没有就写空的。不写就当作有，它会一直等用户。")
	case ch.Decide == nil:
	case *t.Decide != "":
		said += "用户会看到要他定什么。"
	case t.Ready != "" && t.Ready != lookAndSay:
		said += "它写了怎么试，要用户试过才算，不会自动收走。"
	default:
		said += "没有要用户定的：确实没改代码、结论里也没在问他的话，他看过 10 分钟后自动收走。"
	}
	return said, nil
}
