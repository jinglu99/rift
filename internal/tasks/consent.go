package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"unicode/utf8"

	"rift/internal/boss"
	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/store"
)

// What is major waits for the user's yes, which only their own click gives. A boss that brought it up has a card in its
// conversation beside the one on the board, and the work it was about to give away is kept until then (decision 0221).

// keptError says that work is kept until the user agrees.
type keptError struct{ *UserError }

func (e *keptError) Unwrap() error { return e.UserError }

// maxKept bounds, in characters, the work kept with something on the board.
const maxKept = 20000

const writeItNow = "现在就用 start_task 带上 todo_id 把完整要求写好：这时不会派出，Rift 替你留着，用户一批准就按它开工。"

// handed finds the task in what giving work away answers.
var handed = regexp.MustCompile(`^已派出：(t_[0-9a-f]+)`)

func waitsForYes(t protocol.Todo) bool {
	return t.State == protocol.TodoNext && t.Major != "" && !t.Approved
}

// askOf is where a boss brought t up: what is noted, or else the conversation that added it.
func (m *Manager) askOf(t protocol.Todo) *protocol.TodoAsk {
	if t.Ask != nil {
		a := *t.Ask
		return &a
	}
	if t.AddedBy == nil {
		return nil
	}
	if k, ok := m.kinship(t.AddedBy.TaskID); !ok || !k.bossy() {
		return nil
	}
	return &protocol.TodoAsk{TaskID: t.AddedBy.TaskID}
}

// askedIn is the conversation to tell of t, and to show its card in: whoever is boss now, on device when that is another
// one.
func (m *Manager) askedIn(t protocol.Todo, a protocol.TodoAsk) (device, task string) {
	category := t.CategoryID
	if category == "" {
		category = m.categoryOfProject(t.Project)
	}
	if a.DeviceID != "" {
		return m.bossNow(category, a.DeviceID, a.TaskID)
	}
	if _, there := m.kinship(a.TaskID); !there {
		return m.theBoss(category, a.TaskID)
	}
	return m.inCharge(a.TaskID)
}

// askShown is what clients see of it, only while there is something to show.
func (m *Manager) askShown(t protocol.Todo) *protocol.TodoAsk {
	a := m.askOf(t)
	if a == nil || !waitsForYes(t) && !a.Answered {
		return nil
	}
	a.DeviceID, a.TaskID = m.askedIn(t, *a)
	return a
}

// answering looks at t before the user changes it; what it returns notes, afterwards, that they have said what is to
// become of it.
func (m *Manager) answering(t *protocol.Todo) func() {
	waited, ask := waitsForYes(*t), m.askOf(*t)
	return func() {
		if waited && ask != nil && !waitsForYes(*t) {
			ask.Answered = true
			t.Ask = ask
		}
	}
}

// waitForYes keeps the work a boss wants to give away for todo when the user has yet to agree, and says so as an error.
func (m *Manager) waitForYes(ctx context.Context, from protocol.Task, me kin, said, dir string, mode protocol.PermissionMode, todo protocol.Todo, req protocol.AgentHubRequest) error {
	if !waitsForYes(todo) {
		return nil
	}
	switch {
	case utf8.RuneCountInString(req.Text) > maxKept:
		return &UserError{fmt.Sprintf("要求太长，最多 %d 字", maxKept)}
	case memory.Secret(req.Text, nil) != "":
		return &UserError{"要求里像是有密码或密钥，没有保存。请去掉再写"}
	}
	if me.device != "" {
		// The device that asks knows the project by another path.
		req.Project = dir
	}
	kept := protocol.KeptStart{Caller: callerOf(from, me, m.categoryOf(me), said), Request: req}
	kept.Caller.Mode = mode
	now, err := m.opt.Store.ChangeTodo(ctx, todo.ID, 0, func(t *protocol.Todo) error {
		if waitsForYes(*t) {
			t.Ask = &protocol.TodoAsk{TaskID: from.ID, DeviceID: me.device, Start: &kept}
		}
		return nil
	})
	if err != nil {
		return todoErr(err)
	}
	m.boardChanged(now)
	if !waitsForYes(now) {
		return nil
	}
	return &keptError{&UserError{"还没有派出。这件事是重大的，要等用户批准：" + strings.TrimRight(now.Major, "。. ") +
		"。你写的要求已经留着，批准卡片在这个对话里，用户点了批准 Rift 就按它开工，再告诉你结果。不要重复派，也不要换个说法另派；要改要求就再调用一次。"}}
}

// notAround refuses work that is on the board as something major the user has not agreed to: leaving out its id must not
// lead around them.
func (m *Manager) notAround(ctx context.Context, me kin, title string) error {
	if strings.TrimSpace(title) == "" {
		return nil
	}
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	dropped, err := m.Dropped(ctx)
	if err != nil {
		return err
	}
	for _, t := range append(open, dropped...) {
		if t.Major == "" || t.Approved || !m.looksAfter(m.categoryOf(me), t.Project) || !alike(t.Title, title) {
			continue
		}
		switch t.State {
		case protocol.TodoNext:
			return &UserError{fmt.Sprintf("任务板上的 %s「%s」就是这件事，还在等用户批准。带上 todo_id 再派，你写的要求会留到用户批准", t.ID, t.Title)}
		case protocol.TodoLater, protocol.TodoDropped:
			return &UserError{fmt.Sprintf("用户没有同意做「%s」：%s。用户想做时会自己在任务板上拿出来", t.Title, orElse(t.Note, "没写原因"))}
		}
	}
	return nil
}

// answerSoon acts on what the user said of t, if that is still to be done.
func (m *Manager) answerSoon(t protocol.Todo) {
	if t.Ask == nil || !t.Ask.Answered || m.closing.Load() {
		return
	}
	m.pumps.Go(func() {
		if err := m.answeredTodo(context.Background(), t.ID); err != nil {
			log.Printf("begin %s, which the user agreed to: %v", t.ID, err)
		}
	})
}

// answeredBefore acts on what the user had said as riftd last stopped.
func (m *Manager) answeredBefore(ctx context.Context) error {
	list, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	for _, state := range []protocol.TodoState{protocol.TodoDropped, protocol.TodoDone} {
		over, err := m.opt.Store.OverTodos(ctx, state, "", donePage)
		if err != nil {
			return err
		}
		list = append(list, over...)
	}
	for _, t := range list {
		m.answerSoon(t)
	}
	return nil
}

// answeredTodo begins what the user agreed to, once, and tells whoever asked. The error is why it did not begin.
func (m *Manager) answeredTodo(ctx context.Context, id string) error {
	m.yesMu.Lock()
	defer m.yesMu.Unlock()
	t, err := m.opt.Store.Todo(ctx, id)
	if errors.Is(err, store.ErrNoTodo) {
		return nil
	}
	if err != nil {
		return err
	}
	if t.Ask == nil || !t.Ask.Answered || waitsForYes(t) {
		return nil
	}
	a := protocol.TodoAnswer{Said: protocol.SaidYes, TaskID: t.TaskID}
	var failed error
	switch t.State {
	case protocol.TodoLater:
		a.Said, a.Note = protocol.SaidLater, t.Note
	case protocol.TodoDropped:
		if a.Said, a.Note = protocol.SaidNo, t.Note; t.ReplacedBy != nil {
			a.Said = protocol.SaidDone
		}
	case protocol.TodoDone:
		a.Said = protocol.SaidDone
	case protocol.TodoDoing:
		if t.TaskID == "" {
			// It is being given to a task right now: that looks again.
			return nil
		}
	default:
		if t.Ask.Start == nil {
			break
		}
		if a.TaskID, a.DeviceID, failed = m.beginKept(ctx, t); failed != nil {
			log.Printf("begin %s: %v", id, failed)
			a.Failed, a.Note = true, clipped(inWords(failed, "没能建好任务"), 300)
		}
	}
	m.passOnAnswer(ctx, t, a)
	now, err := m.opt.Store.ChangeTodo(ctx, id, 0, func(t *protocol.Todo) error {
		if t.Ask != nil {
			t.Ask.Answered = false
		}
		if a.Failed && t.State == protocol.TodoNext {
			t.Note = "没能开始：" + a.Note
		}
		return nil
	})
	if err == nil {
		m.boardChanged(now)
	} else if !errors.Is(err, store.ErrNoTodo) {
		return errors.Join(failed, err)
	}
	return failed
}

// beginKept gives away the work kept with t and returns the task that does it.
func (m *Manager) beginKept(ctx context.Context, t protocol.Todo) (task, device string, err error) {
	kept := *t.Ask.Start
	if kept.Tried {
		return "", "", &UserError{"Rift 上次停下时正要开工，不确定派成了没有。先用 list_tasks 看看，没有再派"}
	}
	if _, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error {
		if t.Ask != nil && t.Ask.Start != nil {
			t.Ask.Start.Tried = true
		}
		return nil
	}); err != nil {
		return "", "", err
	}
	home, id := m.askedIn(t, *t.Ask)
	w, req := kept.Caller, kept.Request
	if me, here := m.kinship(id); here && home == "" {
		from, err := m.Task(ctx, id)
		if err != nil {
			return "", "", err
		}
		said, err := m.giveAway(ctx, from, me, w.Said, req, true)
		if err != nil {
			return "", "", err
		}
		if got := handed.FindStringSubmatch(said); got != nil {
			task = got[1]
		}
		if a, away, err := m.opt.Store.AwayTask(ctx, task); err == nil && away {
			device = a.DeviceID
		}
		return task, device, nil
	}
	// It was asked for on another device, or whoever asked is gone: what is known of them is enough.
	me := kin{owner: true, role: w.Role, category: w.CategoryID, device: home}
	if home != "" {
		// The boss may live elsewhere by now, and the user may have tightened its setting since it wrote this.
		w.TaskID = id
		w.Mode = m.farMode(w, me)
	} else if c, ok := m.bossOf(me); ok {
		w.Mode = boss.Stricter(w.Mode, c.Ways.WorkerMode)
	}
	from := protocol.Task{ID: id, Title: w.Title, Role: w.Role, Agent: w.Agent, Model: w.Model, ProviderID: w.ProviderID, Effort: w.Effort, PermissionMode: w.Mode}
	dir := t.Project
	if dir == "" {
		if dir, err = m.findProject(req.Project, m.reach(me)); err != nil {
			return "", "", err
		}
	}
	child, err := m.startHere(ctx, from, me, dir, w.Mode, w.Said, req)
	return child.ID, "", err
}

// startAsAsked begins t at once in the words of the boss that brought it up: the user said so.
func (m *Manager) startAsAsked(ctx context.Context, t protocol.Todo) (protocol.Todo, error) {
	now, err := m.opt.Store.ChangeTodo(ctx, t.ID, t.Version, func(t *protocol.Todo) error {
		t.State, t.Approved = protocol.TodoNext, t.Major != ""
		t.Ask.Answered, t.Ask.Start.Tried = true, false
		return nil
	})
	if err != nil {
		return protocol.Todo{}, todoErr(err)
	}
	if err := m.answeredTodo(ctx, t.ID); err != nil {
		return protocol.Todo{}, err
	}
	after, err := m.opt.Store.Todo(ctx, t.ID)
	if errors.Is(err, store.ErrNoTodo) {
		// It went to another device, whose board has it now.
		now.State, now.Ask = protocol.TodoDoing, nil
		return now, nil
	}
	return m.oneShown(ctx, after, err)
}

// passOnAnswer tells the conversation that asked about t what the user said: a line for the user at once, and word for
// its agent as soon as that is free.
func (m *Manager) passOnAnswer(ctx context.Context, t protocol.Todo, a protocol.TodoAnswer) {
	a.ID, a.Title = t.ID, t.Title
	device, id := m.askedIn(t, *t.Ask)
	from := protocol.MessageFrom{TaskID: orElse(a.TaskID, id), Title: t.Title, Kind: protocol.MessageApproved, DeviceID: a.DeviceID, Answer: &a}
	if a.Said != protocol.SaidYes {
		from.Kind = protocol.MessageDeclined
	}
	r := protocol.HubReport{ID: "yes_" + randHex(12), ParentTaskID: id, From: from, Text: answerText(a)}
	var err error
	if device == "" {
		err = m.hearAnswer(ctx, r)
	} else if err = m.opt.Store.PassOn(ctx, r.ID, device, id, from, r.Text); err == nil {
		m.pumps.Go(func() { m.sendOut(context.Background()) })
	}
	if err != nil {
		log.Printf("tell of what the user said of %s: %v", t.ID, err)
	}
}

// takeAnswer takes such word from the device that keeps the thing, once.
func (m *Manager) takeAnswer(ctx context.Context, device string, r protocol.HubReport) error {
	if device == "" || r.ID == "" || r.From.TaskID == "" || r.From.Kind != protocol.MessageApproved && r.From.Kind != protocol.MessageDeclined {
		return &UserError{"请求格式不对"}
	}
	if fresh, err := m.opt.Store.ClaimClientMsg(ctx, "", r.ID); err != nil || !fresh {
		return err
	}
	if a := r.From.Answer; a.TaskID != "" {
		// Where the task is, as seen from here.
		a.DeviceID = orElse(a.DeviceID, device)
		if a.DeviceID == m.self() {
			a.DeviceID = ""
		}
		r.From.DeviceID = a.DeviceID
	}
	if to, id := m.inCharge(r.ParentTaskID); to != "" {
		if err := m.opt.Store.PassOn(ctx, r.ID, to, id, r.From, r.Text); err != nil {
			return err
		}
		m.pumps.Go(func() { m.sendOut(context.Background()) })
		return nil
	} else if id != "" {
		r.ParentTaskID = id
	}
	r.Text = clipped(r.Text, reportLen)
	return m.hearAnswer(ctx, r)
}

// hearAnswer shows an answer in the conversation here that asked, and has its agent told of it.
func (m *Manager) hearAnswer(ctx context.Context, r protocol.HubReport) error {
	t, err := m.lock(r.ParentTaskID)
	if errors.Is(err, ErrNotFound) {
		// The user deleted it: nobody waits for this.
		return nil
	}
	if err != nil {
		return err
	}
	// The user's click is a word from them.
	t.wakes, t.retries = 0, 0
	err = m.emit(ctx, t, protocol.Event{Type: protocol.EventNotice, Text: answerLine(*r.From.Answer), From: []protocol.MessageFrom{r.From}})
	t.mu.Unlock()
	if err != nil {
		return err
	}
	if err := m.opt.Store.Tell(ctx, r.ParentTaskID, r.From, r.Text); err != nil {
		return err
	}
	m.rested(r.ParentTaskID)
	return nil
}

// answerLine is what the conversation shows of it where a client knows no better.
func answerLine(a protocol.TodoAnswer) string {
	switch {
	case a.Failed:
		return "你批准了「" + a.Title + "」，但没能开始：" + a.Note
	case a.Said == protocol.SaidYes && a.TaskID != "":
		return "你批准了「" + a.Title + "」，已经开始做"
	case a.Said == protocol.SaidYes:
		return "你批准了「" + a.Title + "」"
	case a.Said == protocol.SaidLater:
		return "你没有批准「" + a.Title + "」，先放着"
	case a.Said == protocol.SaidDone:
		return "「" + a.Title + "」你说不用再做，已结束"
	}
	return "你没有批准「" + a.Title + "」，不做了"
}

// answerText is it for the agent that asked.
func answerText(a protocol.TodoAnswer) string {
	head := fmt.Sprintf("- %s「%s」：", a.ID, a.Title)
	why := ""
	if a.Note != "" {
		why = "用户写的原因：" + a.Note + "。"
	}
	switch {
	case a.Failed:
		return head + "用户批准了，但没能开工：" + a.Note + "。处理好以后用 start_task 带上 todo_id 再派，不用再请用户批准。"
	case a.Said == protocol.SaidYes && a.TaskID != "":
		return head + "用户批准了，已经由任务 " + a.TaskID + " 在做。不要再派。"
	case a.Said == protocol.SaidYes:
		return head + "用户批准了，还没有任务在做。用 start_task 带上 todo_id 派出去。"
	case a.Said == protocol.SaidLater:
		return head + "用户没有批准，先放着。" + why + "不要再提，也不要换个说法另派；用户想做时会自己拿出来。"
	case a.Said == protocol.SaidDone:
		return head + "用户说不用再做，已经结束了。"
	case a.Said == protocol.SaidDeleted:
		return head + "用户没有批准，把它删掉了。不要再提，也不要换个说法另派。"
	}
	return head + "用户没有批准，不做了。" + why + "不要再提，也不要换个说法另派。"
}

// tellOfAnswers wakes t with what the user said of what it asked, as far as that comes in one piece. Caller holds t.mu.
func (m *Manager) tellOfAnswers(ctx context.Context, t *task, all []store.HubReport) error {
	var b strings.Builder
	b.WriteString("【来自 Rift，不是用户说的】用户在批准卡片或任务板上处理了你提出的事。\n\n")
	var from []protocol.MessageFrom
	var last int64
	for _, r := range all {
		if r.From.Answer == nil {
			break
		}
		b.WriteString(strings.TrimSpace(r.Text) + "\n")
		from, last = append(from, r.From), r.Seq
	}
	b.WriteString("\n用户已经看到结果，最多用一句话回应，不用重复。")
	if err := m.opt.Store.QueueReports(ctx, t.t.ID, last, "q_"+randHex(8), b.String(), from); err != nil {
		return err
	}
	return errors.Join(m.emitQueue(ctx, t), m.advance(ctx, t))
}
