package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// What is only there to be read goes from the board by itself a while after the user read it (decision 0271). Only the
// device that keeps a thing takes it away, so that it goes once; that of its boss tells what the user has seen of it and
// whether they wrote since. Whatever nobody can tell leaves it where it is.

const (
	readEvery = 20 * time.Second
	readWait  = 10 * time.Minute
)

// readings is what is known, in memory, of the things that are only there to be read. The wait begins anew with riftd.
type readings struct {
	// is is what becomes of each of them.
	is map[string]protocol.TodoRead
	// since is from when on nothing was said about one that they have read.
	since map[string]sinceRead
	// only is whether a task changed no code, as of how it was then.
	only map[string]onlyAt
}

// bossTalks are the conversations of bosses, as of their last event. Another device may ask for them while this one asks
// that, so they have a lock of their own, a leaf.
type bossTalks struct {
	mu sync.Mutex
	of map[string]bossTalk
}

type sinceRead struct {
	at time.Time
	// as is what the user had written by then, and the version of the thing.
	as string
}

type onlyAt struct {
	as string
	is bool
}

type bossTalk struct {
	seq  int64
	evs  []protocol.Event
	used time.Time
}

// talkKept is how long one stays in memory with nobody asking for it.
const talkKept = 2 * time.Minute

// readLoop takes away what the user has read, now and then and when they read something.
func (m *Manager) readLoop(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		m.takeRead(m.cloneCtx)
		select {
		case <-m.cloneCtx.Done():
			return
		case <-tick.C:
		case <-m.readCall:
		}
	}
}

// readSoon has that looked at. It takes no lock and never waits.
func (m *Manager) readSoon() {
	select {
	case m.readCall <- struct{}{}:
	default:
	}
}

// readAs is what becomes of a thing once the user has read it.
func (m *Manager) readAs(id string) protocol.TodoRead {
	m.boardMu.Lock()
	defer m.boardMu.Unlock()
	return m.board.read[id]
}

// takeRead looks at all that is only there to be read, and takes away what the user read long enough ago.
func (m *Manager) takeRead(ctx context.Context) {
	if m.opt.Bosses == nil || m.closing.Load() {
		return
	}
	m.readMu.Lock()
	defer m.readMu.Unlock()
	fail := func(err error) {
		if ctx.Err() == nil {
			log.Printf("look at what the user has read: %v", err)
		}
	}
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		fail(err)
		return
	}
	var list []toRead
	for _, t := range todos {
		r, ok, err := m.onlyToRead(ctx, t)
		if err != nil {
			fail(err)
			return
		}
		if ok {
			list = append(list, r)
		}
	}
	heard := m.heardOf(ctx, list)
	is := map[string]protocol.TodoRead{}
	since := map[string]sinceRead{}
	for _, r := range list {
		h, known := heard[r.task.ID]
		if r.long {
			if (r.opened || h.Long) && !(known && (h.Asks || h.Busy)) {
				is[r.todo.ID] = protocol.ReadLong
			}
			continue
		}
		is[r.todo.ID] = protocol.ReadGoes
		// Without the conversation nobody can tell whether they wrote something since.
		if !known || h.Asks || !h.Shown && !r.shown {
			continue
		}
		as := fmt.Sprintf("%s %d %d", h.Mark, r.talks, r.todo.Version)
		was := m.readings.since[r.todo.ID]
		if was.as != as {
			was = sinceRead{m.now(), as}
		}
		since[r.todo.ID] = was
		if h.Busy || m.now().Sub(was.at) < m.opt.ReadWait {
			continue
		}
		if err := m.takeOne(ctx, r); err != nil {
			fail(fmt.Errorf("take away %s: %w", r.todo.ID, err))
			continue
		}
		delete(is, r.todo.ID)
		delete(since, r.todo.ID)
	}
	m.readings.since = since
	if len(list) == 0 {
		m.readings.only = nil
	}
	m.talks.forget(time.Now().Add(-talkKept))
	m.boardMu.Lock()
	same := len(is) == len(m.board.read)
	for id, r := range is {
		same = same && m.board.read[id] == r
	}
	m.board.read = is
	m.boardMu.Unlock()
	if !same {
		m.broadcast(Notice{Todos: true})
	}
}

// toRead is a thing that is only there to be read.
type toRead struct {
	todo protocol.Todo
	task protocol.Task
	kin  kin
	// long is that it was through before Rift asked whether there is something to decide; opened that the user had its task
	// open afterwards. shown is that all of its answer was on their screen.
	long, opened, shown bool
	// talks is how often they asked about it on the board.
	talks int
}

// onlyToRead is t with its task, if there is nothing in it for the user but something to read: no code that changed, no
// question, no yes to give, nothing that stands still or went wrong, and nothing they took back.
func (m *Manager) onlyToRead(ctx context.Context, t protocol.Todo) (r toRead, ok bool, err error) {
	asked := t.Decide == nil && t.Unsaid || t.Decide != nil && *t.Decide != ""
	if t.State != protocol.TodoDoing || t.TaskID == "" || !t.Rested || t.Ready != lookAndSay || asked || t.Kept || t.Major != "" || t.ReplaceAsk != nil || t.Settled != nil {
		return r, false, nil
	}
	task, end, why, err := m.atPeace(ctx, t)
	if err != nil || why != "" {
		return r, false, err
	}
	// Git is only asked again once something about it has changed.
	as := fmt.Sprintf("%d %d", t.Version, task.LastSeq)
	only, known := m.readings.only[t.ID]
	if !known || only.as != as {
		is, err := m.onlyRead(ctx, task.ID)
		if err != nil {
			return r, false, err
		}
		if m.readings.only == nil {
			m.readings.only = map[string]onlyAt{}
		}
		only = onlyAt{as, is}
		m.readings.only[t.ID] = only
	}
	if !only.is {
		return r, false, nil
	}
	shown, err := m.opt.Store.Shown(ctx, task.ID)
	if err != nil {
		return r, false, err
	}
	asks, err := m.opt.Store.TodoTalks(ctx, t.ID)
	if err != nil {
		return r, false, err
	}
	return toRead{todo: t, task: task, kin: kinOf(task), long: t.Decide == nil, shown: slices.Contains(shown, end.Seq),
		opened: !later1(end.TS, task.OpenedAt) && !later1(end.TS, task.SeenAt) && task.OpenedAt != "" && task.SeenAt != "", talks: len(asks)}, true, nil
}

// atPeace is the task that does t and the last it said, or why the user has something to do about it: it is not through, it
// stands still, or it asks them something.
func (m *Manager) atPeace(ctx context.Context, t protocol.Todo) (task protocol.Task, end protocol.Event, why string, err error) {
	task, err = m.Task(ctx, t.TaskID)
	if errors.Is(err, ErrNotFound) {
		return task, end, "做它的任务已经不在了，看不出做成了什么样", nil
	}
	if err != nil {
		return task, end, "", err
	}
	switch {
	case task.Status == protocol.TaskError || task.LastError != "":
		return task, end, "它出错停下了", nil
	case task.CutOff != nil || task.Status == protocol.TaskInterrupted:
		return task, end, "它停在半路，等用户决定要不要继续", nil
	case task.Status == protocol.TaskWaiting:
		return task, end, "它在等用户批准一步", nil
	case task.Status != protocol.TaskIdle || task.BackgroundRunning > 0:
		return task, end, "它还在做", nil
	}
	if queue, err := m.opt.Store.Queue(ctx, task.ID); err != nil || len(queue) > 0 {
		return task, end, "还有话排着队等它看", err
	}
	if card, err := m.opt.Store.Card(ctx, task.ID); err != nil || card.Blocked != "" {
		return task, end, "它被卡住了，在等别的", err
	}
	talk, err := m.opt.Store.Talk(ctx, task.ID)
	if err != nil {
		return task, end, "", err
	}
	end, found := endOfTalk(visibleEvents(talk))
	if !found || asksThem(end.Text) || asksThem(t.Result) {
		return task, end, "它的结论里像是还有要用户回答的", nil
	}
	return task, end, "", nil
}

// endOfTalk is the last thing an agent said since it was last written to.
func endOfTalk(talk []protocol.Event) (protocol.Event, bool) {
	for i := len(talk) - 1; i >= 0 && talk[i].Type != protocol.EventUserMessage; i-- {
		if ev := talk[i]; ev.Type == protocol.EventAssistantText && ev.ParentToolUseID == "" && strings.TrimSpace(ev.Text) != "" {
			return ev, true
		}
	}
	return protocol.Event{}, false
}

var (
	// noWords are parts of a text whose question marks ask nobody.
	noWords = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`|[a-zA-Z]+://\\S+|\\]\\([^)\n]*\\)")
	// nothingToSay says that there is nothing to decide, in words that would else ask for it.
	nothingToSay = regexp.MustCompile(`(没有?(什么|啥)?|不|无)(需要|要|用|必|须|等)?(你|您)(来|再|现在)?(定|选|拍板|决定|确认|批准|回答|回复|处理)的?(事|问题|地方)?`)
	wantsWord    = regexp.MustCompile(`(要|等|请|由|得|让)(你|您)(来|先|自己|再|们)?(定|选|拍板|决定|确认|批准|答|回复|挑|看(用|选|要|哪))|(你|您)(来|先|自己|再)?(定|选|挑|拍板|决定)(一.|下|哪|吧|要不要|用|[，。！,.!\s]|$)|你看(用|选|要不要|哪|怎么)|告诉我|[二两三四]选一|选哪|请(确认|选择|批准|决定|回复)|待(你|用户)?(确认|定|决定)`)
)

// asksThem is whether a text may want an answer from the user. Whatever looks like it counts.
func asksThem(text string) bool {
	text = nothingToSay.ReplaceAllString(noWords.ReplaceAllString(text, " "), " ")
	return strings.ContainsAny(text, "?？") || wantsWord.MatchString(text)
}

// heardOf asks the device of each boss what the user knows of what came of list, by task. What cannot be asked is not in
// it.
func (m *Manager) heardOf(ctx context.Context, list []toRead) map[string]protocol.ReadOf {
	out := map[string]protocol.ReadOf{}
	type place struct{ device, category string }
	far := map[place][]toRead{}
	for _, r := range list {
		if !m.forABoss(r.kin) {
			continue
		}
		category := m.categoryOf(r.kin)
		if r.kin.parentDevice != "" {
			at := place{r.kin.parentDevice, category}
			far[at] = append(far[at], r)
			continue
		}
		h, ok, err := m.heardHere(ctx, category, thingNamed{[]string{r.task.ID, r.todo.ID}, orElse(r.todo.Title, r.task.Title)})
		if err != nil {
			log.Printf("look at what the user heard of %s: %v", r.todo.ID, err)
		} else if ok {
			out[r.task.ID] = h
		}
	}
	for at, rs := range far {
		for _, h := range m.heardThere(ctx, at.device, at.category, rs) {
			if slices.ContainsFunc(rs, func(r toRead) bool { return r.task.ID == h.TaskID }) {
				out[h.TaskID] = h
			}
		}
	}
	return out
}

// heardThere asks another device.
func (m *Manager) heardThere(ctx context.Context, device, category string, rs []toRead) []protocol.ReadOf {
	if m.opt.Peers == nil {
		return nil
	}
	devs := m.opt.Peers.List()
	i := slices.IndexFunc(devs, func(d protocol.Device) bool { return d.Info.DeviceID == device })
	if i < 0 || !devs[i].Online || !devs[i].Info.Settles {
		return nil
	}
	c := protocol.HubCall{Caller: m.callerOf(rs[0].task, rs[0].kin, category, "")}
	for _, r := range rs {
		c.Read = append(c.Read, r.task.ID)
	}
	ctx, cancel := context.WithTimeout(ctx, lookWait)
	defer cancel()
	ans, err := m.opt.Peers.Call(ctx, device, c)
	if err != nil {
		return nil
	}
	return ans.Read
}

// heardFor answers another device about tasks a boss here gave it.
func (m *Manager) heardFor(ctx context.Context, device, category string, ids []string) ([]protocol.ReadOf, error) {
	var out []protocol.ReadOf
	for _, id := range ids {
		a, ok, err := m.opt.Store.AwayTask(ctx, id)
		if err != nil {
			return nil, err
		}
		if k, there := m.kinship(a.ParentID); !ok || a.DeviceID != device || !there || m.categoryOf(k) != category {
			continue
		}
		h, ok, err := m.heardHere(ctx, category, thingNamed{[]string{id}, a.Title})
		if err != nil {
			return nil, err
		}
		if ok {
			h.TaskID = id
			out = append(out, h)
		}
	}
	return out, nil
}

// heardHere is what the user knows of about from the conversations of the boss of a category that are on this device; ok
// is false when there is none.
func (m *Manager) heardHere(ctx context.Context, category string, about thingNamed) (h protocol.ReadOf, ok bool, err error) {
	if category == "" {
		return h, false, nil
	}
	h.TaskID = about.keys[0]
	var marks []string
	ids := m.idsWhere(func(t *task) bool { return t.kin.bossy() && t.kin.category == category && !t.t.Archived })
	// In the same order each time, for the mark to change only when they wrote.
	slices.Sort(ids)
	for _, id := range ids {
		c, err := m.Task(ctx, id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return h, false, err
		}
		evs, err := m.talkOf(ctx, c)
		if err != nil {
			return h, false, err
		}
		queue, err := m.opt.Store.Queue(ctx, id)
		if err != nil {
			return h, false, err
		}
		shown, err := m.opt.Store.Shown(ctx, id)
		if err != nil {
			return h, false, err
		}
		in := heardIn(evs, about, shown)
		marks = append(marks, fmt.Sprintf("%s:%d", id, in.wrote))
		// They wrote what it has yet to take up.
		h.Busy = h.Busy || slices.ContainsFunc(queue, func(q protocol.QueuedMessage) bool { return byUser(q.From) })
		if !in.told {
			// It may be about this all the same, until it is answered.
			h.Busy = h.Busy || c.Status != protocol.TaskIdle && !in.answered
			continue
		}
		h.Busy = h.Busy || c.Status != protocol.TaskIdle
		h.Shown = h.Shown || in.shown
		h.Asks = h.Asks || in.asks
		h.Long = h.Long || in.upTo != "" && c.OpenedAt != "" && c.ReadTo != "" && !later1(in.upTo, c.OpenedAt) && !later1(in.upTo, c.ReadTo)
	}
	h.Mark = strings.Join(marks, " ")
	return h, len(marks) > 0, nil
}

// talkOf is what was said in the conversation c of a boss, read again only once more was.
func (m *Manager) talkOf(ctx context.Context, c protocol.Task) ([]protocol.Event, error) {
	if evs, ok := m.talks.get(c.ID, c.LastSeq); ok {
		return evs, nil
	}
	evs, err := m.opt.Store.BossTalk(ctx, c.ID, changeTool)
	if err != nil {
		return nil, err
	}
	evs = visibleEvents(evs)
	m.talks.put(c.ID, bossTalk{c.LastSeq, evs, time.Now()})
	return evs, nil
}

func (b *bossTalks) get(id string, seq int64) ([]protocol.Event, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.of[id]
	if !ok || t.seq != seq {
		return nil, false
	}
	t.used = time.Now()
	b.of[id] = t
	return t.evs, true
}

func (b *bossTalks) put(id string, t bossTalk) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.of == nil {
		b.of = map[string]bossTalk{}
	}
	b.of[id] = t
}

// forget drops those nobody asked for since.
func (b *bossTalks) forget(since time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	maps.DeleteFunc(b.of, func(_ string, t bossTalk) bool { return t.used.Before(since) })
}

// toldOf is what one conversation tells of a thing.
type toldOf struct {
	// told is that the boss had its result there and said something about it; shown that all of that was on the user's
	// screen, and what it said after they last wrote as well; upTo when it ended.
	told, shown bool
	upTo        string
	// asks is that something it said last wants an answer.
	asks bool
	// wrote is the last message of the user, answered that the boss has said something since.
	wrote    int64
	answered bool
}

func heardIn(evs []protocol.Event, about thingNamed, shown []int64) (h toldOf) {
	last := -1
	for i, ev := range evs {
		if ev.Type == protocol.EventUserMessage && byUser(ev.From) && !ev.Resumed {
			last, h.wrote = i, ev.Seq
		}
	}
	// said is what the boss said from i on until it is written to again, and what came to it before it did.
	said := func(i int) (texts []protocol.Event, with []protocol.Event) {
		for _, ev := range evs[i:] {
			switch {
			case ev.Type == protocol.EventUserMessage && len(texts) > 0:
				return texts, with
			case ev.Type == protocol.EventUserMessage:
				with = append(with, ev)
			case ev.Type == protocol.EventAssistantText && strings.TrimSpace(ev.Text) != "":
				texts = append(texts, ev)
			}
		}
		return texts, with
	}
	all := func(texts []protocol.Event) bool {
		return len(texts) > 0 && !slices.ContainsFunc(texts, func(ev protocol.Event) bool { return !slices.Contains(shown, ev.Seq) })
	}
	var since []protocol.Event
	if last >= 0 {
		since, _ = said(last + 1)
	}
	h.answered = last < 0 || len(since) > 0
	at, _ := lastTold(evs, about)
	if at < 0 {
		return h
	}
	texts, with := said(at + 1)
	if !isAbout(texts, append(with, evs[at]), about) {
		return h
	}
	h.told, h.upTo = true, texts[len(texts)-1].TS
	h.shown = all(texts)
	if last > at {
		// What they wrote may be about this: then that comes first.
		texts = since
		h.shown = h.shown && all(texts)
	}
	h.asks = slices.ContainsFunc(texts, func(ev protocol.Event) bool { return asksThem(ev.Text) })
	return h
}

// isAbout is whether texts, which answer what came to a boss with them, are about a thing: it alone came, or they say so.
func isAbout(texts, with []protocol.Event, about thingNamed) bool {
	if len(texts) == 0 {
		return false
	}
	alone := !slices.ContainsFunc(with, func(ev protocol.Event) bool {
		return byUser(ev.From) && ev.Type == protocol.EventUserMessage || slices.ContainsFunc(resultsIn(ev.From), func(id string) bool { return !about.is(id) })
	})
	return alone || slices.ContainsFunc(texts, func(ev protocol.Event) bool {
		return about.title != "" && strings.Contains(ev.Text, about.title) ||
			slices.ContainsFunc(taskNamed.FindAllStringSubmatch(ev.Text, -1), func(n []string) bool { return about.is(n[1]) })
	})
}

// takeOne takes r away, unless something about it has changed by now.
func (m *Manager) takeOne(ctx context.Context, r toRead) error {
	// What a command does in the folder of a task leaves no other trace.
	if only, err := m.onlyRead(ctx, r.task.ID); err != nil || !only {
		delete(m.readings.only, r.todo.ID)
		return err
	}
	t, err := m.lock(r.task.ID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	defer t.mu.Unlock()
	if t.t.Status != protocol.TaskIdle || t.t.LastSeq != r.task.LastSeq {
		return nil
	}
	boss := ""
	if r.kin.parentDevice == "" {
		if p, err := m.opt.Store.Task(ctx, r.kin.parent); err == nil {
			boss = p.Title
		}
	}
	now, err := m.opt.Store.ChangeTodo(ctx, r.todo.ID, r.todo.Version, func(t *protocol.Todo) error {
		t.Settled = &protocol.TodoSettled{By: protocol.SettledBySeen, Boss: boss, Ready: t.Ready, Note: t.Note}
		t.State, t.Ready = protocol.TodoDone, ""
		return nil
	})
	if errors.Is(err, store.ErrTodoMoved) || errors.Is(err, store.ErrNoTodo) {
		return nil
	}
	if err != nil {
		return err
	}
	m.boardChanged(now)
	return nil
}
