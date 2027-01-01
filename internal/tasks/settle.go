package tasks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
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

// endedKnown is how long, and mostEnded how many of them, what is over is still taken for something the user may speak of.
const (
	endedKnown = 14 * 24 * time.Hour
	mostEnded  = 200
)

const askThem = "。没有收走，它还在等用户。请直接问用户一句，或者让他在任务板上点"

// notByThat says why something stays where it is.
func notByThat(why string) error { return &UserError{strings.TrimSuffix(why, "。") + askThem} }

// hubSettle ends things, or puts them aside, by what the user said to the boss from.
func (m *Manager) hubSettle(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) (string, error) {
	ch := req.Todo
	switch {
	case !me.bossy():
		return "", &UserError{"按用户的话收走一件事，只有总管能做"}
	case ch.Said == nil:
		return "", &UserError{"请在 said 里照抄用户的原话"}
	case ch.State == nil || *ch.State != protocol.TodoDone && *ch.State != protocol.TodoLater:
		return "", &UserError{"写了 said，就要用 state 说明：done 是用户说可以了，later 是用户说先不做"}
	case ch.Ready != nil || ch.Major != nil || ch.ReplacedBy != nil || ch.Approved != nil:
		return "", &UserError{"收走一件事时，不能同时写 ready、major 或 replaced_by。还没写怎么试的，先写 ready，等用户试过再收"}
	}
	if err := written(*ch); err != nil {
		return "", err
	}
	talk, err := m.talksOf(ctx, from, me)
	if err != nil {
		return "", err
	}
	ids := slices.Clone(req.TodoIDs)
	if req.TodoID != "" {
		ids = append([]string{req.TodoID}, ids...)
	}
	switch {
	case len(ids) == 0:
		return "", &UserError{"请写要收走的是哪几件"}
	case len(ids) > mostSettled:
		return "", &UserError{fmt.Sprintf("一次最多收 %d 件，分几次收", mostSettled)}
	}
	var gone []protocol.SettledNote
	var stay []string
	var first error
	done := map[string]bool{}
	for _, id := range ids {
		if done[id] {
			continue
		}
		done[id] = true
		one := req
		one.TodoID, one.TodoIDs = id, nil
		n, err := m.settleOne(ctx, from, me, one, talk, gone)
		if err != nil {
			var no *UserError
			if !errors.As(err, &no) {
				return "", err
			}
			first = cmp.Or(first, err)
			stay = append(stay, "- "+orElse(n.Title, id)+"："+strings.TrimSuffix(no.Msg, askThem))
			continue
		}
		gone = append(gone, n)
	}
	if len(done) == 1 && first != nil {
		return "", first
	}
	var b strings.Builder
	if len(gone) > 0 {
		b.WriteString(m.settledSaid(ctx, from.ID, gone))
	} else {
		b.WriteString("一件都没有收走。")
	}
	if len(stay) > 0 {
		b.WriteString("\n\n这几件没收，还在任务板上：\n" + strings.Join(stay, "\n"))
	}
	if boardWide(letters(*ch.Said)) {
		if rest, err := m.stillAsked(ctx, me, done); err != nil {
			log.Printf("task %s: say what still waits: %v", from.ID, err)
		} else if len(rest) > 0 {
			b.WriteString("\n\n另外还在等用户的：\n" + strings.Join(rest, "\n"))
			stay = append(stay, rest...)
		}
	}
	if len(stay) > 0 {
		b.WriteString("\n\n用一句话告诉用户还剩哪几件、为什么，再请他点。不要换一句话硬收。")
	}
	if len(gone) == 0 {
		return "", &UserError{b.String()}
	}
	return b.String(), nil
}

// mostSettled is how many things may go at once.
const mostSettled = 50

// settleOne does that with one thing, once others are gone. What is refused still says what it is called.
func (m *Manager) settleOne(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest, talk talks, gone []protocol.SettledNote) (n protocol.SettledNote, err error) {
	ch, id := req.Todo, req.TodoID
	n.ID, n.State = id, *ch.State
	todo, err := m.opt.Store.Todo(ctx, id)
	if err == nil {
		if todo, err = m.visibleTodo(ctx, me, id); err != nil {
			return n, err
		}
		about := m.thingOf(ctx, todo)
		n.Title = about.title
		words, err := m.settlingWords(ctx, me, about, todo.ReplaceAsk, *ch.Said, *ch.State, talk, gone)
		if err != nil {
			return n, err
		}
		if n.Title, err = m.settleHere(ctx, from, me, id, ch, words); err != nil {
			n.Title = about.title
			return n, err
		}
		n.Words = words
		return settledAs(n, todo.ReplaceAsk), nil
	}
	if !errors.Is(err, store.ErrNoTodo) {
		return n, err
	}
	if m.opt.Peers == nil {
		return n, &UserError{"任务板上没有这件事"}
	}
	d, _, err := m.far(ctx, from, me, id)
	if err != nil {
		return n, err
	}
	if !d.Info.Settles {
		return n, &UserError{"这件事在「" + d.Info.Name + "」上，那里的 Rift 是旧版，不能替用户收走。请用户在任务板上点一下，或者更新那台设备上的 Rift"}
	}
	said := letters(*ch.Said)
	if _, clears := (spoken{message: said, words: said}).clears(from.Title); clears && !d.Info.ClearsTodos {
		// It does not even say whether it asks about another thing.
		return n, tooOldToClear(d)
	}
	call := func(c protocol.HubCall) (protocol.HubAnswer, error) {
		ctx, cancel := context.WithTimeout(ctx, doWait)
		defer cancel()
		c.Caller = m.callerOf(from, me, m.categoryOf(me), "")
		return m.opt.Peers.Call(ctx, d.Info.DeviceID, c)
	}
	there, err := call(protocol.HubCall{Find: id})
	if err != nil {
		return n, m.unreached(d, err)
	}
	n.Title = there.Title
	words, err := m.settlingWords(ctx, me, thingNamed{[]string{id, there.TaskID}, there.Title}, there.ReplaceAsk, *ch.Said, *ch.State, talk, gone)
	if err != nil {
		return n, err
	}
	if words.Clears != "" && !d.Info.ClearsTodos {
		// It would take it for a word about this very thing.
		return n, tooOldToClear(d)
	}
	words.DeviceID = m.self()
	ans, err := call(protocol.HubCall{ID: "call_" + randHex(12), Request: req, Words: &words})
	if err != nil {
		var no *UserError
		if !errors.As(err, &no) {
			log.Printf("settle %s on %s: %v", id, d.Info.DeviceID, err)
			return n, &UserError{"「" + d.Info.Name + "」没有回应，不确定收走了没有。先用 list_todos 看看，还在等用户再收一次"}
		}
		return n, m.unreached(d, err)
	}
	words.DeviceID = ""
	n.DeviceID, n.Title, n.Words = d.Info.DeviceID, orElse(ans.Title, there.Title), words
	return settledAs(n, there.ReplaceAsk), nil
}

func tooOldToClear(d protocol.Device) error {
	return &UserError{"这件事在「" + d.Info.Name + "」上，那里的 Rift 是旧版，不能跟着任务板一起清。请用户点一下，或者更新那台设备上的 Rift"}
}

// settledAs is n as it is told: something the board was cleared of because of another thing is not done, but replaced.
func settledAs(n protocol.SettledNote, asked *protocol.TodoRef) protocol.SettledNote {
	if n.Words.Clears != "" && asked != nil {
		n.State = protocol.TodoDropped
	}
	n.Words = kept(n.Words)
	return n
}

// kept is w without what is only for the device that keeps the thing.
func kept(w protocol.TodoWords) protocol.TodoWords {
	w.Untried, w.Plain, w.Clears, w.Wrote = "", false, "", ""
	return w
}

// settlingWords finds what the user said that ends a thing, or puts it aside. To have the board cleared is one way; that says
// nothing about the thing itself, so that it goes only as far as decision 0287 has it.
func (m *Manager) settlingWords(ctx context.Context, me kin, about thingNamed, asked *protocol.TodoRef, said string, to protocol.TodoState, talk talks, gone []protocol.SettledNote) (protocol.TodoWords, error) {
	about.keys = slices.DeleteFunc(about.keys, func(k string) bool { return k == "" })
	if said = letters(said); said == "" {
		return protocol.TodoWords{}, &UserError{"请在 said 里照抄用户的原话"}
	}
	all, clears, no := protocol.TodoWords{}, false, error(nil)
	if to == protocol.TodoDone {
		all, clears, no = m.clearing(ctx, about, asked, said, talk, gone)
		if clears {
			return all, no
		}
	}
	w, err := m.wordsOn(ctx, me, about, asked, said, to, talk, gone)
	if to != protocol.TodoDone || no != nil || err == nil && (asked == nil || w.Plain) {
		return w, err
	}
	return all, nil
}

// settledSaid leaves in the conversation of the boss what it took away, for the user to see and take back.
func (m *Manager) settledSaid(ctx context.Context, boss string, gone []protocol.SettledNote) string {
	var b strings.Builder
	fmt.Fprintf(&b, "已按用户说的“%s”收走 %d 件：\n", gone[0].Words.Text, len(gone))
	for _, n := range gone {
		to := "放进“已结束”"
		switch n.State {
		case protocol.TodoLater:
			to = "放进“暂时不做”"
		case protocol.TodoDropped:
			to += "，写明由另一件取代"
		}
		fmt.Fprintf(&b, "- 「%s」%s\n", n.Title, to)
	}
	t, err := m.lock(boss)
	if err == nil {
		defer t.mu.Unlock()
		for i := range gone {
			if err = m.emit(ctx, t, protocol.Event{Type: protocol.EventSettled, Settled: &gone[i]}); err != nil {
				break
			}
		}
	}
	if err != nil {
		// What is on the board counts; there the user can take it back all the same.
		log.Printf("task %s: say what was taken away: %v", boss, err)
	}
	b.WriteString("用户不用再点“没问题”，收错了他能拿回来。回答里用一句话告诉他收走了哪几件。")
	return b.String()
}

// stillAsked is what else on this device waits for the user, without those already spoken of, and why it stays.
func (m *Manager) stillAsked(ctx context.Context, me kin, but map[string]bool) ([]string, error) {
	list, err := m.Board(ctx, "", 1, false)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range list.Todos {
		if t.Shows != protocol.ColumnYou || but[t.ID] || !m.looksAfter(m.categoryOf(me), t.Project) && !m.ofBoss(t, m.categoryOf(me)) {
			continue
		}
		out = append(out, "- "+m.calledHere(ctx, t)+"："+staysFor(t))
	}
	return out, nil
}

// staysFor is what the user has to do about something that waits for them.
func staysFor(t protocol.Todo) string {
	switch {
	case t.Halt != nil:
		return haltWord(*t.Halt)
	case t.Major != "":
		return "是重大的，要他亲手点"
	case t.Kept:
		return "他拿回来过，只有他能结束"
	case t.ReplaceAsk != nil:
		return "等他同意由「" + t.ReplaceAsk.Title + "」取代"
	case t.Wait == protocol.WaitTest && t.Decide != nil && *t.Decide != "":
		return "要他定：" + *t.Decide
	case t.Read != "":
		return "只有结论，说清理任务板就能一起收"
	case t.Wait == protocol.WaitTest && t.Ready != lookAndSay:
		return "要他试过、说可以了"
	case t.Wait == protocol.WaitTest:
		return "等他看，还看不出有没有要他定的"
	}
	return orElse(waitWords[t.Wait], "等他处理")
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

// talks are all conversations of the user with one boss that are on this device, as one: what the boss told in one of them
// they may answer in another (decision 0287).
type talks struct {
	// evs are the events of all in the order they came to be, and in the place in of of the conversation of each.
	evs []protocol.Event
	in  []int
	// of has the conversation the boss acts from first.
	of []protocol.Task
}

// talksOf reads them. Those of other bosses are not among them.
func (m *Manager) talksOf(ctx context.Context, from protocol.Task, me kin) (out talks, err error) {
	ids := m.idsWhere(func(t *task) bool {
		return t.kin.bossy() && t.kin.owner && me.category != "" && t.kin.category == me.category && t.t.ID != from.ID
	})
	slices.Sort(ids)
	type at struct {
		ev  protocol.Event
		in  int
		key time.Time
	}
	var all []at
	for _, id := range append([]string{from.ID}, ids...) {
		c, err := m.Task(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		evs, err := m.talkOf(ctx, c)
		if err != nil {
			return out, err
		}
		// Within one of them the order they are kept in counts, whatever the clock did.
		var last time.Time
		for _, ev := range evs {
			if ts, err := time.Parse(time.RFC3339Nano, ev.TS); err == nil && ts.After(last) {
				last = ts
			}
			all = append(all, at{ev, len(out.of), last})
		}
		out.of = append(out.of, c)
	}
	slices.SortStableFunc(all, func(a, b at) int { return a.key.Compare(b.key) })
	for _, x := range all {
		out.evs, out.in = append(out.evs, x.ev), append(out.in, x.in)
	}
	return out, nil
}

// one is what was said in the conversation c before the event at i.
func (k talks) one(c, i int) (out []protocol.Event) {
	for j, ev := range k.evs[:i] {
		if k.in[j] == c {
			out = append(out, ev)
		}
	}
	return out
}

// saying are the messages of the user that have said in them from the event at from on: the last of each conversation, that
// of the one the boss acts from first and then the latest. early is that they only said so before.
func (k talks) saying(said string, from int) (at []int, early bool) {
	last := map[int]int{}
	for i, ev := range k.evs {
		if ev.Type != protocol.EventUserMessage || !byUser(ev.From) || ev.Resumed {
			continue
		}
		text, _ := protocol.SplitMessage(ev.Text)
		switch {
		case !strings.Contains(letters(text), said):
		case i < from:
			early = true
		default:
			last[k.in[i]] = i
		}
	}
	at = slices.Collect(maps.Values(last))
	slices.SortFunc(at, func(a, b int) int {
		return cmp.Or(cmp.Compare(min(k.in[a], 1), min(k.in[b], 1)), cmp.Compare(b, a))
	})
	return at, early && len(at) == 0
}

const notSaid = "没有找到用户说过这句。said 要一字不差照抄他自己写的话，引用的旧话、粘贴的内容、任务和你说的都不算"

// wordsOn finds said among what the user wrote to the boss since it told them of the thing, in whichever conversation.
// Whatever leaves a doubt that they said it, that it is about the thing and that it settles that is an error. asked is what
// the board asks about doing instead, if it does.
func (m *Manager) wordsOn(ctx context.Context, me kin, about thingNamed, asked *protocol.TodoRef, said string, to protocol.TodoState, talk talks, gone []protocol.SettledNote) (w protocol.TodoWords, err error) {
	told, shown := lastTold(talk.evs, about)
	if told < 0 {
		return w, notByThat("你们的对话里都没有这件事交回来的结果，用户可能是在别处看到的")
	}
	at, early := talk.saying(said, told)
	switch {
	case early:
		return w, notByThat("用户那句话是在这件事最近一次交回、或者你写明怎么试之前说的，不算")
	case len(at) == 0:
		return w, notByThat(notSaid)
	}
	for _, i := range at {
		x, no := m.wordsAt(ctx, me, about, asked, said, to, talk, gone, told, shown, i)
		if no == nil {
			return x, nil
		}
		err = cmp.Or(err, no)
	}
	return w, err
}

// wordsAt is that for the message at i.
func (m *Manager) wordsAt(ctx context.Context, me kin, about thingNamed, asked *protocol.TodoRef, said string, to protocol.TodoState, talk talks, gone []protocol.SettledNote, told int, shown bool, i int) (w protocol.TodoWords, err error) {
	w, s, err := m.spokenAt(ctx, said, talk, i)
	if err != nil {
		return w, err
	}
	here, err := m.heardBefore(ctx, about, talk, told, i, w.Wrote)
	if err != nil {
		return w, err
	}
	if s.others, s.known, s.over, err = m.othersThan(ctx, me, about, talk, told, i, s.reply, gone); err != nil {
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
	if boardWide(s.words) {
		if this, _ := calls(textIn(first(s.covered(about))), about, s.all()); !this {
			return w, notByThat("用户那句说的是整个任务板，看不出包不包括这件")
		}
	}
	if why := s.doubt(about, to); why != "" {
		return w, notByThat(why)
	}
	if why := s.unclear(about); why != "" {
		return w, notByThat(why)
	}
	if !here {
		// That the boss mentioned it here may only have been to say where the result is.
		in, _ := s.covered(about)
		this, _ := calls(s.message, about, s.all())
		if !this && !s.quotesOnly(about) && !inAll.MatchString(textIn(in)) {
			return w, notByThat("这件事的结果是在另一段对话里说的，看不出用户说的是不是这一件")
		}
	}
	if talk.takesBack(i, about, s.others) {
		return w, notByThat(saidMore)
	}
	w.Plain = s.plain(about, to)
	if to == protocol.TodoDone {
		if !shown {
			w.Untried = "你还没写明用户怎么试，或者写了以后它又接着做过"
		} else {
			w.Untried = s.untried(about)
		}
	}
	return w, nil
}

const saidMore = "用户后来又说到它，和这句不一样"

func first[A, B any](a A, _ B) A { return a }

// spokenAt is the message of the user at i, which has said in it, and what the boss had said to them right before.
func (m *Manager) spokenAt(ctx context.Context, said string, talk talks, i int) (w protocol.TodoWords, s spoken, err error) {
	msg, c := talk.evs[i], talk.of[talk.in[i]]
	text, _ := protocol.SplitMessage(msg.Text)
	text = strings.TrimSpace(text)
	w = protocol.TodoWords{Text: m.hide(said), Message: m.hide(clipped(text, messageLen)), Seq: msg.Seq, TS: msg.TS, ChatID: c.ID, Chat: c.Title}
	queue, err := m.opt.Store.QueueBefore(ctx, c.ID, msg.Seq)
	if err != nil {
		return w, s, err
	}
	for _, q := range queue {
		if q.Text == msg.Text && len(q.From) == 0 && (w.Wrote == "" || later1(w.Wrote, q.CreatedAt)) {
			w.Wrote = q.CreatedAt
		}
	}
	s = spoken{message: lettersByLine(text), words: said, quotes: protocol.Quotes(msg.Text)}
	s.reply, s.about = replyBefore(talk.one(talk.in[i], i))
	return w, s, nil
}

// heardBefore is an error unless the boss had told the user what came of a thing, which it heard of at told, when they
// wrote the message at i, or put it in line at wrote. Where it told them in another conversation, they have to have seen that;
// here is that it was in this one.
func (m *Manager) heardBefore(ctx context.Context, about thingNamed, talk talks, told, i int, wrote string) (here bool, err error) {
	const none, unseen, line = "用户说这句时，你还没把这件事的结果告诉他", "这件事的结果在另一段对话里，看不出用户看过没有", "用户那句话是在你把结果告诉他之前就写好、排着队的，不算"
	why := none
	knows := map[int]bool{talk.in[told]: true}
	for j := told + 1; j < i; j++ {
		ev, c := talk.evs[j], talk.in[j]
		switch {
		case ev.Type == protocol.EventUserMessage && slices.ContainsFunc(resultsIn(ev.From), about.is):
			knows[c] = true
			continue
		case ev.Type != protocol.EventAssistantText || strings.TrimSpace(ev.Text) == "" || !knows[c]:
			continue
		case wrote != "" && !later1(wrote, ev.TS):
			if why != "" {
				why = line
			}
			continue
		case c == talk.in[i]:
			return true, nil
		}
		if seen, err := m.sawIn(ctx, about, talk, j, i); err != nil {
			return false, err
		} else if seen {
			// It may have been told here as well, later on.
			why = ""
		} else if why != "" {
			why = unseen
		}
	}
	if why != "" {
		return false, notByThat(why)
	}
	return false, nil
}

// namesIt is whether text says which thing it is about.
func namesIt(text string, about thingNamed) bool {
	return about.title != "" && strings.Contains(text, about.title) ||
		slices.ContainsFunc(taskNamed.FindAllStringSubmatch(text, -1), func(n []string) bool { return about.is(n[1]) })
}

// sawIn is whether the user saw what the boss said at j of a thing: they went on there before the message at i, or had all
// it said of that on their screen. To have opened that conversation is not enough.
func (m *Manager) sawIn(ctx context.Context, about thingNamed, talk talks, j, i int) (bool, error) {
	if talk.wentOn(j, i) {
		return true, nil
	}
	shown, err := m.opt.Store.Shown(ctx, talk.of[talk.in[j]].ID)
	if err != nil {
		return false, err
	}
	h := heardIn(talk.one(talk.in[j], i), about, shown)
	return h.told && h.shown, nil
}

// wentOn is whether the user wrote in the conversation of the event at j after that, before the one at i.
func (k talks) wentOn(j, i int) bool {
	for n := j + 1; n < i; n++ {
		if k.in[n] == k.in[j] && k.evs[n].Type == protocol.EventUserMessage && byUser(k.evs[n].From) {
			return true
		}
	}
	return false
}

// takesBack is whether the user wrote something else of a thing after the message at i, in any of the conversations.
func (k talks) takesBack(i int, about thingNamed, others []thingNamed) bool {
	return slices.ContainsFunc(k.evs[i+1:], func(ev protocol.Event) bool {
		if ev.Type != protocol.EventUserMessage || !byUser(ev.From) || ev.Resumed {
			return false
		}
		text, _ := protocol.SplitMessage(ev.Text)
		return slices.ContainsFunc(clausesOf(lettersByLine(text), append([]thingNamed{about}, others...)...), func(c clause) bool {
			this, _ := calls(c.text, about, others)
			rest := noProblem.ReplaceAllString(c.plain, "")
			return this && !c.asks && (turns.MatchString(rest) || refuses.MatchString(rest) || keeps.MatchString(rest))
		})
	})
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
	failed, told := map[string]bool{}, map[string]bool{}
	for _, ev := range evs {
		if ev.Type == protocol.EventToolResult && ev.IsError {
			failed[ev.ToolUseID] = true
		}
	}
	at = -1
	for i, ev := range evs {
		switch ev.Type {
		case protocol.EventUserMessage:
			for _, f := range ev.From {
				// The same report may come to several conversations, one after another.
				if !isResult(f) || !about.is(f.TaskID) || f.Report != "" && told[f.Report] {
					continue
				}
				told[f.Report] = true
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

// othersThan is what else the user may mean with the message at i: what waits for them on this device, what the boss heard
// of since told, or not long before when another device keeps it, where nobody here can tell whether it still waits. known
// is what else is on the board here or was not long ago: a word that names it is about nothing else. over is what was only
// settled since the boss last spoke to them, in reply, such as by this very message; gone is what it took away just now.
func (m *Manager) othersThan(ctx context.Context, me kin, about thingNamed, talk talks, told, i int, reply string, gone []protocol.SettledNote) (others, known, over []thingNamed, err error) {
	open, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	ended, err := m.opt.Store.EndedTodos(ctx, "", mostEnded)
	if err != nil {
		return nil, nil, nil, err
	}
	add := func(to *[]thingNamed, t thingNamed) {
		if !slices.ContainsFunc(t.keys, about.is) && !slices.ContainsFunc(*to, func(o thingNamed) bool { return slices.ContainsFunc(t.keys, o.is) }) {
			*to = append(*to, t)
		}
	}
	spoke := ""
	for j, ev := range talk.evs[:i] {
		if talk.in[j] == talk.in[i] && ev.Type == protocol.EventAssistantText && strings.TrimSpace(ev.Text) != "" {
			spoke = ev.TS
		}
	}
	long, since := m.now().Add(-endedKnown).UTC().Format(time.RFC3339Nano), m.now().Add(-stillWaits).UTC().Format(time.RFC3339Nano)
	past := func(t thingNamed, at string) {
		if later1(at, spoke) {
			add(&over, t)
		}
		if later1(at, long) {
			add(&known, t)
		}
	}
	for _, t := range append(open, ended...) {
		switch {
		case !m.looksAfter(m.categoryOf(me), t.Project):
		case t.State == protocol.TodoDoing && t.Ready != "":
			add(&others, m.thingOf(ctx, t))
		case t.State == protocol.TodoDone || t.State == protocol.TodoDropped:
			past(m.thingOf(ctx, t), t.DoneAt)
		default:
			add(&known, m.thingOf(ctx, t))
			if t.State == protocol.TodoLater {
				past(m.thingOf(ctx, t), t.UpdatedAt)
			}
		}
	}
	for _, n := range gone {
		add(&over, thingNamed{[]string{n.ID}, n.Title})
		add(&known, thingNamed{[]string{n.ID}, n.Title})
	}
	settled := map[string]bool{}
	for j := len(talk.evs) - 1; j >= 0; j-- {
		ev := talk.evs[j]
		if n := ev.Settled; n != nil {
			settled[n.Title] = true
			past(thingNamed{[]string{n.ID}, n.Title}, ev.TS)
		}
		for _, f := range ev.From {
			if isResult(f) && !settled[f.Title] && (j >= told || f.DeviceID != "" && later1(ev.TS, since)) {
				add(&others, thingNamed{[]string{f.TaskID}, f.Title})
			}
			if isResult(f) && (later1(ev.TS, long) || f.Title != "" && strings.Contains(reply, f.Title)) {
				// It may wait on another device, whose board nobody here has.
				add(&known, thingNamed{[]string{f.TaskID}, f.Title})
			}
		}
	}
	return others, known, over, nil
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
	if words.Clears != "" {
		return m.clearHere(ctx, from, was, words)
	}
	to := *ch.State
	wrote := orElse(words.Wrote, words.TS)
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
	case was.ReplaceAsk != nil && !later1(wrote, orElse(was.ReplaceAsk.At, was.UpdatedAt)):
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
	words = kept(words)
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
	if to == protocol.TodoDone {
		m.oneRight(ctx, was, &words)
	}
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
	held := m.lookInto(ctx, task, true, nil)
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
	if was.State != "" {
		t.State = was.State
	}
	if t.State == protocol.TodoDoing && t.Ready == "" {
		t.Ready = was.Ready
	}
	if was.By != protocol.SettledBySaid || was.Words == nil || strings.HasPrefix(t.Note, saidOn(*was.Words)) {
		t.Note = was.Note
	}
}
