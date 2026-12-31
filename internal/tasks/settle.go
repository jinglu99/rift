package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// A boss takes from the board what the user already settled in words, so that they need not click as well (decision
// 0271). The boss says which words; the device it lives on finds them in the conversation, and the one that keeps the
// thing sees to it that the thing may end by them.

// changeTool is how the agent of a boss calls the tool that says how something can be tried.
const changeTool = "mcp__rift__change_todo"

// messageLen bounds, in characters, what is kept of the message the words are from.
const messageLen = 500

// stillWaits is how long something another device keeps is taken to wait for the user after its result was told.
const stillWaits = 3 * 24 * time.Hour

const askThem = "。没有收走，它还在等用户。请直接问用户一句，或者让他在任务板上点"

// notByThat says why something stays where it is.
func notByThat(why string) error { return &UserError{strings.TrimSuffix(why, "。") + askThem} }

// hubSettle ends something, or puts it aside, by what the user said to the boss from.
func (m *Manager) hubSettle(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (string, error) {
	ch := req.Todo
	switch {
	case !me.bossy():
		return "", &UserError{"按用户的话收走一件事，只有总管能做"}
	case ch.State == nil || *ch.State != protocol.TodoDone && *ch.State != protocol.TodoLater:
		return "", &UserError{"写了 said，就要用 state 说明：done 是用户说可以了，later 是用户说先不做"}
	case ch.Ready != nil || ch.Major != nil || ch.ReplacedBy != nil || ch.Approved != nil:
		return "", &UserError{"收走一件事时，不能同时写 ready、major 或 replaced_by。还没写怎么试的，先写 ready，等用户试过再收"}
	}
	if err := written(*ch); err != nil {
		return "", err
	}
	id := req.TodoID
	todo, err := m.opt.Store.Todo(ctx, id)
	if err == nil {
		if todo, err = m.visibleTodo(ctx, me, id); err != nil {
			return "", err
		}
		words, err := m.wordsOn(ctx, from, me, m.thingOf(ctx, todo), todo.ReplaceAsk, *ch.Said, *ch.State)
		if err != nil {
			return "", err
		}
		title, err := m.settleHere(ctx, from, me, id, ch, words)
		if err != nil {
			return "", err
		}
		return m.settledSaid(ctx, from.ID, protocol.SettledNote{ID: id, Title: title, State: *ch.State, Words: words}), nil
	}
	if !errors.Is(err, store.ErrNoTodo) {
		return "", err
	}
	if m.opt.Peers == nil {
		return "", &UserError{"任务板上没有这件事"}
	}
	d, _, err := m.far(ctx, from, me, id)
	if err != nil {
		return "", err
	}
	if !d.Info.Settles {
		return "", &UserError{"这件事在「" + d.Info.Name + "」上，那里的 Rift 是旧版，不能替用户收走。请用户在任务板上点一下，或者更新那台设备上的 Rift"}
	}
	call := func(c protocol.HubCall) (protocol.HubAnswer, error) {
		ctx, cancel := context.WithTimeout(ctx, doWait)
		defer cancel()
		c.Caller = m.callerOf(from, me, m.categoryOf(me), "")
		return m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
	}
	there, err := call(protocol.HubCall{Find: id})
	if err != nil {
		return "", m.unreached(d, err)
	}
	words, err := m.wordsOn(ctx, from, me, thingNamed{[]string{id, there.TaskID}, there.Title}, there.ReplaceAsk, *ch.Said, *ch.State)
	if err != nil {
		return "", err
	}
	words.DeviceID = m.self()
	ans, err := call(protocol.HubCall{ID: "call_" + randHex(12), Request: req, Words: &words})
	if err != nil {
		var no *UserError
		if !errors.As(err, &no) {
			log.Printf("settle %s on %s: %v", id, d.Info.DeviceID, err)
			return "", &UserError{"「" + d.Info.Name + "」没有回应，不确定收走了没有。先用 list_todos 看看，还在等用户再收一次"}
		}
		return "", m.unreached(d, err)
	}
	words.DeviceID = ""
	return m.settledSaid(ctx, from.ID, protocol.SettledNote{ID: id, DeviceID: d.Info.DeviceID, Title: orElse(ans.Title, there.Title), State: *ch.State, Words: words}), nil
}

// settledSaid leaves in the conversation of the boss what it took away, for the user to see and take back.
func (m *Manager) settledSaid(ctx context.Context, boss string, n protocol.SettledNote) string {
	n.Words.Untried, n.Words.Plain = "", false
	to := "已结束"
	if n.State == protocol.TodoLater {
		to = "暂时不做"
	}
	said := "已按用户说的“" + n.Words.Text + "”把「" + n.Title + "」放进“" + to + "”。"
	t, err := m.lock(boss)
	if err == nil {
		defer t.mu.Unlock()
		err = m.emit(ctx, t, protocol.Event{Type: protocol.EventSettled, Settled: &n})
	}
	if err != nil {
		// What is on the board counts; there the user can take it back all the same.
		log.Printf("task %s: say that %s was taken away: %v", boss, n.ID, err)
	}
	return said + "用户不用再点“没问题”，收错了他能拿回来。回答里用一句话告诉他收走了哪件。"
}

// thingOf is what the user would call t, and the ids it goes by.
func (m *Manager) thingOf(ctx context.Context, t protocol.Todo) thingNamed {
	title := t.Title
	if title == "" && t.TaskID != "" {
		if x, err := m.Task(ctx, t.TaskID); err == nil {
			title = x.Title
		}
	}
	keys := []string{t.ID}
	if t.TaskID != "" {
		keys = append(keys, t.TaskID)
	}
	return thingNamed{keys, title}
}

// wordsOn finds said among what the user wrote to the boss from since it told them of the thing. Whatever leaves a doubt
// that they said it, that it is about the thing and that it settles that is an error. asked is what the board asks about
// doing instead, if it does.
func (m *Manager) wordsOn(ctx context.Context, from protocol.Task, me kin, about thingNamed, asked *protocol.TodoRef, said string, to protocol.TodoState) (w protocol.TodoWords, err error) {
	about.keys = slices.DeleteFunc(about.keys, func(k string) bool { return k == "" })
	said = letters(said)
	if said == "" {
		return w, &UserError{"请在 said 里照抄用户的原话"}
	}
	evs, err := m.opt.Store.BossTalk(ctx, from.ID, changeTool)
	if err != nil {
		return w, err
	}
	evs = visibleEvents(evs)
	told, shown := lastTold(evs, about)
	if told < 0 {
		return w, notByThat("这段对话里没有这件事交回来的结果，用户可能是在别处看到的")
	}
	at, early := -1, false
	for i, ev := range evs {
		if ev.Type != protocol.EventUserMessage || !byUser(ev.From) || ev.Resumed {
			continue
		}
		text, _ := protocol.SplitMessage(ev.Text)
		if !strings.Contains(letters(text), said) {
			continue
		}
		if early = i < told; !early {
			at = i
		}
	}
	switch {
	case at < 0 && early:
		return w, notByThat("用户那句话是在这件事最近一次交回、或者你写明怎么试之前说的，不算")
	case at < 0:
		return w, notByThat("没有找到用户说过这句。said 要一字不差照抄他自己写的话，引用的旧话、粘贴的内容、任务和你说的都不算")
	}
	// The boss has to have told them in between, and they to have seen that before they wrote.
	answer := slices.IndexFunc(evs[told:at], func(ev protocol.Event) bool {
		return ev.Type == protocol.EventAssistantText && strings.TrimSpace(ev.Text) != ""
	})
	if answer < 0 {
		return w, notByThat("用户说这句时，你还没把这件事的结果告诉他")
	}
	msg := evs[at]
	queue, err := m.opt.Store.QueueBefore(ctx, from.ID, msg.Seq)
	if err != nil {
		return w, err
	}
	for _, q := range queue {
		if q.Text == msg.Text && len(q.From) == 0 && !later1(q.CreatedAt, evs[told+answer].TS) {
			return w, notByThat("用户那句话是在你把结果告诉他之前就写好、排着队的，不算")
		}
	}
	text, _ := protocol.SplitMessage(msg.Text)
	text = strings.TrimSpace(text)
	s := spoken{message: lettersByLine(text), words: said, quotes: protocol.Quotes(msg.Text)}
	s.reply, s.about = replyBefore(evs[:at])
	if s.others, s.known, err = m.othersThan(ctx, me, about, evs, told); err != nil {
		return w, err
	}
	for _, o := range append([]thingNamed{about}, s.others...) {
		if o.title != "" && strings.Contains(s.reply, o.title) {
			s.about = append(s.about, o.keys[0])
		}
	}
	if asked != nil {
		// What both are called names neither.
		s.others = append(s.others, thingNamed{[]string{asked.ID}, asked.Title})
	}
	if why := s.doubt(about, to); why != "" {
		return w, notByThat(why)
	}
	if why := s.unclear(about); why != "" {
		return w, notByThat(why)
	}
	w = protocol.TodoWords{Text: m.hide(said), Message: m.hide(clipped(text, messageLen)), Seq: msg.Seq, TS: msg.TS, ChatID: from.ID, Chat: from.Title, Plain: s.plain(about, to)}
	if to == protocol.TodoDone {
		if !shown {
			w.Untried = "你还没写明用户怎么试，或者写了以后它又接着做过"
		} else {
			w.Untried = s.untried(about)
		}
	}
	return w, nil
}

// later1 is whether the time a is after b.
func later1(a, b string) bool {
	x, err1 := time.Parse(time.RFC3339Nano, a)
	y, err2 := time.Parse(time.RFC3339Nano, b)
	return err1 == nil && err2 == nil && x.After(y)
}

// lastTold is where in evs the boss last got something new to tell about a thing: its result, or, when shown, how it can
// be tried, which the boss wrote after that. It is -1 when it never did.
func lastTold(evs []protocol.Event, about thingNamed) (at int, shown bool) {
	failed := map[string]bool{}
	for _, ev := range evs {
		if ev.Type == protocol.EventToolResult && ev.IsError {
			failed[ev.ToolUseID] = true
		}
	}
	at = -1
	for i, ev := range evs {
		switch ev.Type {
		case protocol.EventUserMessage:
			if slices.ContainsFunc(resultsIn(ev.From), about.is) {
				at, shown = i, false
			}
		case protocol.EventToolCall:
			if id, ready := readyIn(ev); ready && about.is(id) && !failed[ev.ToolUseID] {
				at, shown = i, true
			}
		}
	}
	return at, shown
}

// readyIn is which thing a call of the boss says how to try.
func readyIn(ev protocol.Event) (id string, ready bool) {
	if ev.Type != protocol.EventToolCall || ev.Tool != changeTool {
		return "", false
	}
	id, _ = ev.Input["todo_id"].(string)
	how, _ := ev.Input["ready"].(string)
	return id, id != "" && strings.TrimSpace(how) != ""
}

// replyBefore is all the boss said in evs since the user last wrote, and the keys of what that was about: what it names,
// what it was told of and what it said how to try.
func replyBefore(evs []protocol.Event) (reply string, about []string) {
	for i := len(evs) - 1; i >= 0; i-- {
		ev := evs[i]
		switch ev.Type {
		case protocol.EventAssistantText:
			reply = ev.Text + "\n" + reply
			for _, m := range taskNamed.FindAllStringSubmatch(ev.Text, -1) {
				about = append(about, m[1])
			}
		case protocol.EventToolCall:
			if id, ready := readyIn(ev); ready {
				about = append(about, id)
			}
		case protocol.EventUserMessage:
			about = append(about, resultsIn(ev.From)...)
			// With nothing said since, the user wrote twice before the boss answered.
			if byUser(ev.From) && strings.TrimSpace(reply) != "" {
				return reply, about
			}
		}
	}
	return reply, about
}

// othersThan is what else the user may mean: what waits for them on this device, and what the boss heard of since told, or
// not long before when another device keeps it, where nobody here can tell whether it still waits. known is what else is
// on the board here.
func (m *Manager) othersThan(ctx context.Context, me kin, about thingNamed, evs []protocol.Event, told int) (others, known []thingNamed, err error) {
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return nil, nil, err
	}
	add := func(to *[]thingNamed, t thingNamed) {
		if !slices.ContainsFunc(t.keys, about.is) && !slices.ContainsFunc(*to, func(o thingNamed) bool { return slices.ContainsFunc(t.keys, o.is) }) {
			*to = append(*to, t)
		}
	}
	for _, t := range open {
		switch {
		case !m.looksAfter(m.categoryOf(me), t.Project):
		case t.State == protocol.TodoDoing && t.Ready != "":
			add(&others, m.thingOf(ctx, t))
		default:
			add(&known, m.thingOf(ctx, t))
		}
	}
	since, over := m.now().Add(-stillWaits).UTC().Format(time.RFC3339Nano), map[string]bool{}
	for i := len(evs) - 1; i >= 0; i-- {
		if n := evs[i].Settled; n != nil {
			over[n.Title] = true
		}
		for _, f := range evs[i].From {
			if isResult(f) && !over[f.Title] && (i >= told || f.DeviceID != "" && later1(evs[i].TS, since)) {
				add(&others, thingNamed{[]string{f.TaskID}, f.Title})
			}
		}
	}
	return others, known, nil
}

// settleHere ends or puts aside something this device keeps by words of the user the device of the boss from found, and
// returns what it is called.
func (m *Manager) settleHere(ctx context.Context, from protocol.Task, me kin, id string, ch *protocol.TodoChange, words protocol.TodoWords) (string, error) {
	was, err := m.visibleTodo(ctx, me, id)
	if err != nil {
		return "", err
	}
	if !me.bossy() || ch == nil || ch.State == nil {
		return "", &UserError{"请求格式不对"}
	}
	to := *ch.State
	switch {
	case to != protocol.TodoDone && to != protocol.TodoLater:
		return "", &UserError{"请求格式不对"}
	case was.State == protocol.TodoDone || was.State == protocol.TodoDropped:
		return "", &UserError{"这件事已经结束了"}
	case was.State != protocol.TodoDoing:
		return "", &UserError{"这件事还没有人在做，用户说先不做的，直接写 state 和 note"}
	case was.Kept:
		return "", &UserError{"这件事用户拿回来过，只有他自己能结束。不要再收"}
	case was.ReplaceAsk != nil && !words.Plain:
		return "", notByThat("任务板上正在问用户，能不能由「" + was.ReplaceAsk.Title + "」取代它。看不出他这句说的是它本身，还是在答那个")
	case was.ReplaceAsk != nil && !later1(words.TS, orElse(was.ReplaceAsk.At, was.UpdatedAt)):
		return "", notByThat("用户这句是在问他能不能由「" + was.ReplaceAsk.Title + "」取代之前说的，不算")
	case to == protocol.TodoDone && was.Major != "":
		return "", &UserError{"这件事是重大的，要用户自己在任务板上点。他说先不做的，可以用 later 放下"}
	case !was.Rested && was.Ready == "" || to == protocol.TodoDone && was.Ready == "":
		return "", notByThat("它还没到用户能看、能试的时候。检查完、用户能试了，先写 ready")
	}
	task, err := m.atRestSince(ctx, was.TaskID, words.TS)
	if err != nil {
		return "", err
	}
	if to == protocol.TodoDone {
		only, err := m.onlyRead(ctx, was.TaskID)
		if err != nil {
			return "", err
		}
		if !only {
			if err := m.triedWell(ctx, was, task, words); err != nil {
				return "", err
			}
		}
	}
	words.Untried, words.Plain = "", false
	now, err := m.opt.Store.ChangeTodo(ctx, id, was.Version, func(t *protocol.Todo) error {
		t.Settled = &protocol.TodoSettled{By: protocol.SettledBySaid, Boss: from.Title, Words: &words, Ready: t.Ready, Note: t.Note}
		if ch.Result != nil && strings.TrimSpace(*ch.Result) != "" {
			t.Result = strings.TrimSpace(*ch.Result)
		}
		t.State, t.ReplaceAsk = to, nil
		if to == protocol.TodoDone {
			t.Ready = ""
			return nil
		}
		// A client from before shows only the note.
		t.Note, t.RemindAt = saidOn(words), ""
		if ch.Note != nil && strings.TrimSpace(*ch.Note) != "" {
			t.Note = clipped(t.Note+"。"+strings.TrimSpace(*ch.Note), todoLine)
		}
		if ch.RemindAt != nil {
			t.RemindAt = strings.TrimSpace(*ch.RemindAt)
		}
		return nil
	})
	if err != nil {
		return "", todoErr(err)
	}
	m.boardChanged(now)
	return orElse(now.Title, task.Title), nil
}

// saidOn is what the user said and when, in the words of the board.
func saidOn(w protocol.TodoWords) string {
	at, err := time.Parse(time.RFC3339Nano, w.TS)
	if err != nil {
		return "你说“" + w.Text + "”"
	}
	at = at.Local()
	return fmt.Sprintf("你 %d 月 %d 日说“%s”", int(at.Month()), at.Day(), w.Text)
}

// atRestSince is the task id, if it has been through with its work since before said, which is when the user spoke of it.
func (m *Manager) atRestSince(ctx context.Context, id, said string) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return protocol.Task{}, notByThat("做它的任务已经不在了，看不出做成了什么样")
		}
		return protocol.Task{}, err
	}
	defer t.mu.Unlock()
	done, err := m.finished(ctx, t)
	if err != nil {
		return t.t, err
	}
	if !done || t.t.Status != protocol.TaskIdle {
		return t.t, &UserError{"做它的任务现在没有做完停着。等它停下、用户看过再收"}
	}
	if !later1(said, t.t.ActiveAt) {
		return t.t, notByThat("用户说这句以后，它又接着做过，要让他再看一次")
	}
	return t.t, nil
}

// triedWell is an error unless words may stand for a click on something with code in it: the user can use it, was told
// how to try it and says that they did.
func (m *Manager) triedWell(ctx context.Context, was protocol.Todo, task protocol.Task, words protocol.TodoWords) error {
	switch {
	case words.Untried != "":
		return notByThat("它改了功能，或者看不出有没有改：" + words.Untried)
	case task.WorktreeOf == "":
		// It was done right in the user's own folder: there is nothing to merge.
		return nil
	}
	held := m.lookInto(ctx, task, true)
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(held.apart) > 0 {
		return notByThat("它还不在主线里，用户说的不能当成试过：" + strings.Join(held.apart, "；") + "。确实已经合好的，先在那个项目里取一次最新（git fetch），再收")
	}
	return nil
}

// takenBack puts t, which the user takes back, where it was before a boss took it away, for them alone to end.
func takenBack(t *protocol.Todo, was *protocol.TodoSettled) {
	if was == nil {
		return
	}
	t.Kept = true
	if t.Ready == "" {
		t.Ready = was.Ready
	}
	if was.By != protocol.SettledBySaid || was.Words == nil || strings.HasPrefix(t.Note, saidOn(*was.Words)) {
		t.Note = was.Note
	}
}
