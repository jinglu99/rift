package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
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
		if t.State != protocol.TodoDoing {
			continue
		}
		if _, ok := m.kinship(t.TaskID); ok {
			m.board.doing[t.TaskID] = t.ID
			continue
		}
		if _, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, putBack); err != nil {
			return err
		}
	}
	return nil
}

func putBack(t *protocol.Todo) error {
	t.State, t.TaskID, t.Ready, t.Result = protocol.TodoNext, "", "", ""
	return nil
}

// shown works out where t stands from what its task is at.
func (m *Manager) shown(ctx context.Context, t protocol.Todo, tasks map[string]protocol.Task) (protocol.Todo, error) {
	task, there := tasks[t.TaskID]
	if there && task.CategoryID != "" {
		t.CategoryID = task.CategoryID
	}
	// Kept is only what another boss than the one of the project added.
	if t.CategoryID == "" || !m.looksAfter(t.CategoryID, t.Project) {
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
	default:
		t.Column = protocol.ColumnNow
		switch {
		case there && task.Status == protocol.TaskWaiting:
			you(protocol.WaitAsk)
		case there && (task.Status == protocol.TaskError || task.Status == protocol.TaskInterrupted):
			you(protocol.WaitStopped)
		case t.Ready != "":
			you(protocol.WaitTest)
		}
		t.Clash = m.clashes(t.TaskID, tasks)
	}
	t.Ask = m.askShown(t)
	return t, nil
}

func (m *Manager) taskMap(ctx context.Context) (map[string]protocol.Task, error) {
	all, err := m.opt.Store.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]protocol.Task, len(all))
	for _, t := range all {
		out[t.ID] = t
	}
	return out, nil
}

// Todos is the board of this device: all that is not over, and what is done, the latest first and no more than limit;
// words narrows both down.
func (m *Manager) Todos(ctx context.Context, words string, limit int) (protocol.TodoList, error) {
	none := protocol.TodoList{Todos: []protocol.Todo{}}
	if limit <= 0 || limit > 500 {
		limit = donePage
	}
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return none, err
	}
	done, err := m.opt.Store.OverTodos(ctx, protocol.TodoDone, words, limit+1)
	if err != nil {
		return none, err
	}
	out := none
	if len(done) > limit {
		done, out.MoreDone = done[:limit], true
	}
	tasks, err := m.taskMap(ctx)
	if err != nil {
		return none, err
	}
	for _, t := range append(open, done...) {
		if t, err = m.shown(ctx, t, tasks); err != nil {
			return none, err
		}
		if words == "" || strings.Contains(strings.ToLower(t.Title+"\n"+t.Text+"\n"+t.Why+"\n"+t.Result), strings.ToLower(words)) {
			out.Todos = append(out.Todos, t)
		}
	}
	return out, nil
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
	tasks, err := m.taskMap(ctx)
	if err != nil {
		return protocol.Todo{}, err
	}
	return m.shown(ctx, t, tasks)
}

func todoErr(err error) error {
	if errors.Is(err, store.ErrTodoMoved) {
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
		{"怎么测", ch.Ready, todoLine}, {"结果", ch.Result, todoResult}, {"原因", ch.Note, todoLine}} {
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
	stop := ""
	t, err := m.opt.Store.ChangeTodo(ctx, id, ch.Version, func(t *protocol.Todo) error {
		defer m.answering(t)()
		fill(t, ch)
		if ch.Project != nil {
			t.Project = project
		}
		if ch.Approved != nil {
			t.Approved = *ch.Approved
		}
		if ch.State == nil || *ch.State == t.State {
			return nil
		}
		switch *ch.State {
		case protocol.TodoNext:
			// What was begun goes on where it was.
			if _, there := m.kinship(t.TaskID); there && t.State != protocol.TodoDoing {
				t.State, t.Ready = protocol.TodoDoing, ""
				return nil
			}
			return putBack(t)
		case protocol.TodoLater, protocol.TodoDropped, protocol.TodoDone:
			if t.State == protocol.TodoDoing && *ch.State != protocol.TodoDone {
				stop = t.TaskID
			}
			t.State, t.Ready = *ch.State, ""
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
	return m.oneShown(ctx, t, nil)
}

// DeleteTodo forgets something without a trace, unlike dropping it.
func (m *Manager) DeleteTodo(ctx context.Context, id string) error {
	t, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		return err
	}
	if err := m.opt.Store.DeleteTodo(ctx, id); err != nil {
		return err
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
			t.State, t.Ready, t.Result = protocol.TodoDoing, "", ""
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
			} else if t.Ask != nil {
				t.Ask.Start = nil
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
	case byUser:
		// To begin it is to agree to it.
		t.Approved = t.Major != ""
	case t.State == protocol.TodoLater:
		return &UserError{"用户说这件事暂时不做，要做先问用户"}
	case t.Major != "" && !t.Approved:
		return &UserError{"这件事是重大的，要等用户批准：" + t.Major}
	}
	t.State, t.Ready, t.Result, t.TaskID = protocol.TodoDoing, "", "", ""
	return nil
}

// todoMoves keeps something up with the task that does it. Caller holds t.mu.
func (m *Manager) todoMoves(ctx context.Context, t *task) {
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
		x.Ready, x.Result = "", ""
		return nil
	})
	if err != nil {
		log.Printf("todo %s: note that its task goes on: %v", id, err)
		return
	}
	m.boardChanged(now)
}

// todoRests notes what came of something once its task is finished with it. Work of a boss goes on until the boss says
// that the user can try it; anything else is for the user to look at. Caller holds t.mu.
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
	giver, given := m.givenBy(t.kin)
	given = given && !m.leaderless(t.kin)
	now, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(x *protocol.Todo) error {
		if x.State != protocol.TodoDoing || x.TaskID != t.t.ID {
			return nil
		}
		if x.Result == "" {
			x.Result = clipped(said, todoResult)
		}
		if x.Ready == "" && (!given || !giver.Bossy()) {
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

// todoLoses forgets a deleted task, which storage has taken from what it did.
func (m *Manager) todoLoses(task string) {
	m.boardMu.Lock()
	delete(m.board.doing, task)
	m.boardMu.Unlock()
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

// visibleTodo is the one with id, if the agent of a task of kind me may know of it.
func (m *Manager) visibleTodo(ctx context.Context, me kin, id string) (protocol.Todo, error) {
	t, err := m.opt.Store.Todo(ctx, id)
	if errors.Is(err, store.ErrNoTodo) || err == nil && !m.looksAfter(m.categoryOf(me), t.Project) {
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
	req.Project = nameOf(req.Project)
	return m.elsewhere(ctx, from, me, req, here), nil
}

func (m *Manager) hubTodosHere(ctx context.Context, me kin, req protocol.AgentHubRequest) (string, error) {
	want := ""
	if req.Project != "" {
		var err error
		if want, err = m.findProject(req.Project, m.reach(me)); err != nil {
			return "", err
		}
	}
	list, err := m.Todos(ctx, strings.TrimSpace(req.Query), 10)
	if err != nil {
		return "", err
	}
	cat := m.categoryOf(me)
	var b strings.Builder
	for _, col := range []struct {
		is   protocol.TodoColumn
		name string
	}{{protocol.ColumnYou, "等用户"}, {protocol.ColumnNow, "正在做"}, {protocol.ColumnNext, "接下来"}, {protocol.ColumnLater, "暂时不做"}, {protocol.ColumnDone, "最近做完的"}} {
		first := true
		for _, t := range list.Todos {
			if t.Column != col.is || !m.looksAfter(cat, t.Project) || want != "" && t.Project != want {
				continue
			}
			if first {
				fmt.Fprintf(&b, "## %s\n", col.name)
				first = false
			}
			b.WriteString(todoText1(t))
		}
	}
	if b.Len() == 0 {
		return "任务板上没有符合的事。", nil
	}
	return b.String() + "\n" + notOrders, nil
}

var waitWords = map[protocol.TodoWait]string{
	protocol.WaitMajor: "等用户批准", protocol.WaitAsk: "任务在等用户批准一步操作", protocol.WaitTest: "等用户看或测", protocol.WaitStopped: "停下了", protocol.WaitRemind: "到了提醒的日子",
}

// todoText1 is one thing, for an agent.
func todoText1(t protocol.Todo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- %s「%s」", t.ID, t.Title)
	if t.Project != "" {
		fmt.Fprintf(&b, "；项目 %s", filepath.Base(t.Project))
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
	if t.Wait == protocol.WaitMajor && t.Ask != nil && t.Ask.Start != nil {
		b.WriteString("，完整要求已经留着，批准后就按它开工")
	}
	b.WriteString("\n")
	for _, l := range []struct{ name, text string }{{"说明", t.Text}, {"为什么", t.Why}, {"重大，因为", t.Major}, {"备注", t.Note}, {"结果", t.Result}} {
		if l.text != "" {
			fmt.Fprintf(&b, "  %s：%s\n", l.name, clipped(strings.Join(strings.Fields(l.text), " "), 400))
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
	project := m.projectOf(me.place)
	if ch.Project != nil && *ch.Project != "" {
		var err error
		if project, err = m.findProject(*ch.Project, m.reach(me)); err != nil {
			return "", err
		}
	}
	if !m.looksAfter(m.categoryOf(me), project) {
		return "", &UserError{"请用 project 说明是哪个项目的事"}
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
		if !m.looksAfter(m.categoryOf(me), t.Project) {
			continue
		}
		over := t.State == protocol.TodoDropped
		if !over && t.AddedBy != nil && t.AddedBy.TaskID == from.ID {
			mine++
		}
		if !alike(t.Title, *ch.Title) {
			continue
		}
		if over {
			return "", &UserError{fmt.Sprintf("用户说过不做「%s」：%s。要重新提就直接问用户", t.Title, orElse(t.Note, "没写原因"))}
		}
		return "", &UserError{fmt.Sprintf("任务板上已经有差不多的一件：%s「%s」。同一件事就用 change_todo 补充它，不同的事把标题写清楚些", t.ID, t.Title)}
	}
	if mine >= maxAdded {
		return "", &UserError{fmt.Sprintf("你加的事已经有 %d 件没做完，先不要再加", mine)}
	}
	t := protocol.Todo{ID: "todo_" + randHex(8), Project: project, CategoryID: m.categoryOf(me), State: protocol.TodoNext, AddedBy: &protocol.MessageFrom{TaskID: from.ID, Title: from.Title, Kind: protocol.MessageNote}}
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
	if added.Major != "" {
		out += "它是重大的，等用户批准后才能开始。"
		if me.bossy() {
			out += "批准卡片已经出现在这个对话里。" + writeItNow
		}
	}
	return out, nil
}

func (m *Manager) hubTodoTake(ctx context.Context, from protocol.Task, me kin, id string) (string, error) {
	if _, err := m.visibleTodo(ctx, me, id); err != nil {
		return "", err
	}
	if me.bossy() {
		return "", &UserError{"你不自己做事，用 start_task 带上 todo_id 派出去"}
	}
	if has := m.doingTodo(from.ID); has != "" && has != id {
		return "", &UserError{"你手上已经有一件：" + has + "。先做完它，或者用 change_todo 把它放回 next"}
	}
	t, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		if t.State == protocol.TodoDoing && t.TaskID == from.ID {
			return nil
		}
		if err := takeable(t, false); err != nil {
			return err
		}
		if t.TaskID = from.ID; t.Ask != nil {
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

func (m *Manager) hubTodoChange(ctx context.Context, from protocol.Task, me kin, id string, ch *protocol.TodoChange) (string, error) {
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
	if k, ok := m.kinship(was.TaskID); ok && !doer {
		doer = m.gave(from.ID, me, k)
	}
	added := was.AddedBy != nil
	branch := false
	if doer {
		if t, err := m.Task(ctx, was.TaskID); err == nil {
			branch = t.Branch != "" || t.WorktreeOf != ""
		}
	}
	said := "已改好。"
	t, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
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
				return &UserError{"已经在做的事，要放下先问用户"}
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
			if branch || t.Ready != "" {
				t.Ready = orElse(t.Ready, lookAndSay)
				said = "已放到“等你”，用户点“没问题”才算做完。"
				return nil
			}
			t.State = protocol.TodoDone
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
	return said, nil
}
