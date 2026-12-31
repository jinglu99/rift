package tasks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/boss"
	"rift/internal/memory"
	"rift/internal/protocol"
	"rift/internal/store"
)

// What a boss gives away while there is no room for more waits in line on the board, in the boss's own words, and begins by
// itself as soon as there is room (decision 0270). Nothing here relies on having noticed that: each time all is worked out
// from what is stored.

const (
	lineEvery = 20 * time.Second
	// lineRetry is how often to try again what could not begin.
	lineRetry = 10 * time.Minute
	// askGrace is how long a task that waits for the user keeps its place, awayGrace one on a device that went away.
	askGrace  = 2 * time.Minute
	awayGrace = 10 * time.Minute
	// maxLine is how much may wait for one boss.
	maxLine = 30

	// inLineNote stands on what a boss said nothing more about, where a client knows of no line.
	inLineNote = "在排队，有空位自动开始"
	// stuckNote stands there before why it could not begin.
	stuckNote = "还没开始，过一会儿再试："
)

// handing is how work comes to be given away.
type handing int

const (
	// asked is a boss that wants to; agreed is the user's yes to something major, which waits for nobody; inLine is that
	// its turn has come, or that the user has it begin at once. Then the caller holds m.handMu.
	asked handing = iota
	agreed
	inLine
)

var (
	newTaskID = regexp.MustCompile(`^t_[0-9a-f]{24}$`)
	// queued finds the thing in what a boss is told of work that waits.
	queued = regexp.MustCompile(`^已排队：(todo_[0-9a-f]+)`)
)

// unsureError says that another device was asked to make a task and did not answer: it may have.
type unsureError struct{ *UserError }

func (e *unsureError) Unwrap() error { return e.UserError }

// lined is whether t begins by itself once it is its turn.
func lined(t protocol.Todo) bool {
	return t.Moving == nil && t.State == protocol.TodoNext && t.Queue != nil && !t.Queue.Off && !waitsForYes(t)
}

// inLineFor is what waits for the boss of a category, what goes first at the front.
func inLineFor(todos []protocol.Todo, category string) []protocol.Todo {
	var out []protocol.Todo
	for _, t := range todos {
		if lined(t) && t.Queue.Start.Caller.CategoryID == category {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b protocol.Todo) int {
		return cmp.Or(cmp.Compare(a.Queue.At, b.Queue.At), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// aheadOf is how many go before each of what waits. What is stuck keeps nobody waiting.
func aheadOf(todos []protocol.Todo) map[string]int {
	out, n := map[string]int{}, map[string]int{}
	var categories []string
	for _, t := range todos {
		if lined(t) && !slices.Contains(categories, t.Queue.Start.Caller.CategoryID) {
			categories = append(categories, t.Queue.Start.Caller.CategoryID)
		}
	}
	for _, c := range categories {
		for _, t := range inLineFor(todos, c) {
			if out[t.ID] = n[c]; t.Queue.Stuck == "" {
				n[c]++
			}
		}
	}
	return out
}

// pending is whether another device was asked to make the task for t, and nobody knows yet whether it did.
func pending(t protocol.Todo) bool {
	return t.Moving != nil || t.Queue != nil && t.Queue.DeviceID != "" && !t.Queue.Unsure
}

// leaveLine settles what is to become of what a boss wrote once t is no longer to begin by itself.
func leaveLine(t *protocol.Todo) {
	q := t.Queue
	if q == nil {
		return
	}
	switch {
	case waitsForYes(*t) && pending(*t):
		// Once the user agrees it is back in line, and that is found out first.
	case waitsForYes(*t):
		// It turned out to be major: it begins in these words once the user agrees.
		s := q.Start
		t.Ask, t.Queue = &protocol.TodoAsk{TaskID: s.Caller.TaskID, Start: &s}, nil
	case t.State == protocol.TodoLater:
		kept := *q
		kept.Off, kept.Stuck = true, ""
		t.Queue = &kept
	case t.State != protocol.TodoNext:
		t.Queue = nil
	}
}

// ofBoss is whether a thing without a project here waits for the boss of a category.
func (m *Manager) ofBoss(t protocol.Todo, category string) bool {
	if t.Project == "" && t.Place != nil {
		return m.ofPlace(category, *t.Place, t.CategoryID == category)
	}
	return t.Project == "" && t.Queue != nil && category != "" && t.Queue.Start.Caller.CategoryID == category
}

// fillSoon has the line looked at. It takes no lock and never waits.
func (m *Manager) fillSoon() {
	select {
	case m.lineCall <- struct{}{}:
	default:
	}
}

// lineAgain has what could not begin tried again: something about the devices changed, or the user says so.
func (m *Manager) lineAgain() {
	m.lineMu.Lock()
	m.tried = map[string]time.Time{}
	m.lineMu.Unlock()
	m.fillSoon()
}

// sawOthers has what could not begin tried again once other devices are there than before.
func (m *Manager) sawOthers() {
	var on []string
	for _, d := range m.opt.Peers.List() {
		if d.Online {
			on = append(on, d.Info.DeviceID)
		}
	}
	slices.Sort(on)
	now := strings.Join(on, " ")
	m.lineMu.Lock()
	changed := m.there != now
	m.there = now
	m.lineMu.Unlock()
	if changed {
		m.lineAgain()
	}
}

// lineLoop fills the hands of the bosses that live here, whenever something changed and once in a while besides.
func (m *Manager) lineLoop(every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		m.settleMoves(m.cloneCtx)
		m.beginAgain(m.cloneCtx)
		m.fillHands(m.cloneCtx)
		select {
		case <-m.cloneCtx.Done():
			return
		case <-tick.C:
		case <-m.lineCall:
		}
	}
}

// fillHands begins what waits in line as far as there is room.
func (m *Manager) fillHands(ctx context.Context) {
	if m.opt.Bosses == nil {
		return
	}
	m.afterQuiet()
	for ctx.Err() == nil && !m.closing.Load() {
		todos, err := m.opt.Store.OpenTodos(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("look at what waits for room: %v", err)
			}
			return
		}
		began := false
		for _, c := range m.opt.Bosses.List() {
			line := inLineFor(todos, c.ID)
			if len(line) == 0 {
				continue
			}
			if home, id := m.theBoss(c.ID, ""); home != "" && id != "" {
				// As riftd starts it does not know its own device yet, and any home looks like another one.
				if m.self() != "" {
					m.leaveBehind(ctx, c, line)
				}
				continue
			}
			ok, err := m.beginNext(ctx, c)
			if err != nil && ctx.Err() == nil {
				log.Printf("begin what waits for %s: %v", c.ID, err)
			}
			began = began || ok
		}
		if !began {
			return
		}
	}
}

// beginNext tries the first of c's line whose turn it is; false when there is none, or no room.
func (m *Manager) beginNext(ctx context.Context, c protocol.Category) (bool, error) {
	m.handMu.Lock()
	defer m.handMu.Unlock()
	id, me, ok := m.bossHere(c)
	if !ok {
		return false, nil
	}
	h, err := m.handsOf(ctx, id, me)
	if err != nil || h.room(c.Ways.Hands) != "" {
		return false, err
	}
	// Read under the lock: what began meanwhile is no longer in it.
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return false, err
	}
	stops := m.opt.Bosses.Stops(c.ID)
	for _, t := range inLineFor(todos, c.ID) {
		if !m.dueNow(t) {
			continue
		}
		from, by, err := m.givesIt(ctx, c, t)
		if err != nil {
			return false, err
		}
		if len(stops) > 0 && stopped(stops, m.sourceOf(ctx, from, by, t.Queue.Start.Request)) {
			continue
		}
		m.lineMu.Lock()
		m.tried[t.ID] = m.now()
		m.lineMu.Unlock()
		if err := m.beginLined(ctx, c, t, from, by, true); err != nil {
			log.Printf("begin %s: %v", t.ID, err)
		}
		return true, nil
	}
	return false, nil
}

// dueNow is whether to try t now: what could not begin is tried again only after a while, even when that could not be
// noted.
func (m *Manager) dueNow(t protocol.Todo) bool {
	m.lineMu.Lock()
	defer m.lineMu.Unlock()
	at, ok := m.tried[t.ID]
	return !t.Queue.Unsure && (!ok || m.now().Sub(at) >= m.opt.LineRetry)
}

// modelSource is whose model work goes to: an agent's own login, or a provider.
type modelSource struct {
	agent    protocol.AgentKind
	provider string
}

// sourceOf is that for work that from gives away, as things are set now; nothing when it cannot go to any.
func (m *Manager) sourceOf(ctx context.Context, from protocol.Task, me kin, req protocol.AgentHubRequest) modelSource {
	pick, err := m.workModel(ctx, from, me, req)
	if err != nil {
		return modelSource{}
	}
	return modelSource{pick.Agent, pick.ProviderID}
}

// stopped is whether stops hold up what goes to s.
func stopped(stops []protocol.QueueStop, s modelSource) bool {
	return slices.ContainsFunc(stops, func(x protocol.QueueStop) bool {
		return x.Why != protocol.StopSpent || x.Agent == s.agent && s.provider == ""
	})
}

// stopWhy says that to the boss.
func stopWhy(stops []protocol.QueueStop, s modelSource) string {
	for _, x := range stops {
		if stopped([]protocol.QueueStop{x}, s) {
			return stopText(x)
		}
	}
	return ""
}

// givesIt is the conversation that t's work is given by now: the one that wrote it, or the boss when that is over.
func (m *Manager) givesIt(ctx context.Context, c protocol.Category, t protocol.Todo) (protocol.Task, kin, error) {
	home, id := m.inCharge(t.Queue.Start.Caller.TaskID)
	k, ok := m.kinship(id)
	if !ok || home != "" || !k.bossy() || k.category != c.ID {
		if id, k, ok = m.bossHere(c); !ok {
			return protocol.Task{}, k, &UserError{"现在没有总管"}
		}
	}
	from, err := m.Task(ctx, id)
	return from, k, err
}

// changeLined edits what is stored of t's place in the line; nil from change leaves it as it is.
func (m *Manager) changeLined(ctx context.Context, id string, version int64, change func(t *protocol.Todo, q *protocol.TodoQueue) error) (protocol.Todo, error) {
	now, err := m.opt.Store.ChangeTodo(ctx, id, version, func(t *protocol.Todo) error {
		if t.Queue == nil || t.State != protocol.TodoNext && t.State != protocol.TodoLater {
			return &UserError{"这件事没有在排队"}
		}
		q := *t.Queue
		if err := change(t, &q); err != nil {
			return err
		}
		t.Queue = &q
		return nil
	})
	if err != nil {
		return now, todoErr(err)
	}
	m.boardChanged(now)
	return now, nil
}

// beginLined begins t, whose turn it is, for from. Without auto the user has it begin at once, and hears themselves why it
// cannot. Caller holds m.handMu.
func (m *Manager) beginLined(ctx context.Context, c protocol.Category, t protocol.Todo, from protocol.Task, me kin, auto bool) error {
	if pending(t) {
		if done, err := m.lookThere(ctx, c, t, from); done || err != nil {
			return err
		}
	}
	if t.Project != "" && !m.looksAfter(c.ID, t.Project) {
		why := "这个项目不归" + c.Ways.Name + "管了"
		if now, ok := m.opt.Bosses.Get(m.categoryOfProject(t.Project)); ok {
			why = "这个项目现在归" + now.Ways.Name + "管，不归" + c.Ways.Name + "管了"
		}
		return m.notBegun(ctx, t, from, &UserError{why}, auto)
	}
	if auto {
		if err := m.stillAtIt(ctx, t); err != nil {
			return m.notBegun(ctx, t, from, err, auto)
		}
	}
	id := "t_" + randHex(12)
	t, err := m.changeLined(ctx, t.ID, 0, func(t *protocol.Todo, q *protocol.TodoQueue) error {
		if auto && !lined(*t) {
			return &UserError{"它已经不在排队了"}
		}
		q.TaskID, q.DeviceID, q.AskedAt, q.Unsure = id, "", "", false
		return nil
	})
	if err != nil {
		return err
	}
	w, req := t.Queue.Start.Caller, t.Queue.Start.Request
	req.NewID, req.TodoID = id, t.ID
	if req.OffBoard {
		req.TodoID = ""
	}
	req.Text += m.writtenAt(t.Queue.QueuedAt)
	from.PermissionMode = boss.Stricter(cmp.Or(w.Mode, c.Ways.WorkerMode), c.Ways.WorkerMode)
	if auto {
		// Before it can break down.
		m.setBegun(id)
	}
	out, err := m.giveAway(ctx, from, me, w.Said, req, inLine)
	if err != nil {
		m.lineMu.Lock()
		delete(m.begun, id)
		m.lineMu.Unlock()
		return m.notBegun(ctx, t, from, err, auto)
	}
	task := id
	if got := handed.FindStringSubmatch(out); got != nil && got[1] != id {
		// A Rift from before chose one of its own.
		m.lineMu.Lock()
		delete(m.begun, id)
		m.lineMu.Unlock()
		if task = got[1]; auto {
			m.setBegun(task)
		}
	}
	if req.OffBoard {
		if err := m.dropTodo(ctx, t); err != nil && !errors.Is(err, store.ErrNoTodo) {
			return err
		}
		t.State = protocol.TodoDropped
		m.boardChanged(t)
	}
	m.didBegin(ctx, t, from.ID, task)
	return nil
}

// setBegun notes that a task begins by itself now, to see whether it breaks down at once.
func (m *Manager) setBegun(task string) {
	m.lineMu.Lock()
	defer m.lineMu.Unlock()
	m.begun[task] = m.now()
}

// writtenAt goes after what was written a while ago.
func (m *Manager) writtenAt(stamp string) string {
	at, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || m.now().Sub(at) < time.Minute {
		return ""
	}
	return "\n\n（这份要求写于 " + at.Local().Format("1 月 2 日 15:04 MST") + "，之后一直在排队。动手前先看最新的代码，和要求对不上就以现在的为准；差得太多就先说清楚，不要硬做。）"
}

// didBegin tells the conversation that gave t away that its turn came. Its agent is not woken for that.
func (m *Manager) didBegin(ctx context.Context, t protocol.Todo, conv, task string) {
	m.lineMu.Lock()
	delete(m.tried, t.ID)
	m.lineMu.Unlock()
	device := ""
	if a, away, err := m.opt.Store.AwayTask(ctx, task); err == nil && away {
		device = a.DeviceID
	}
	words, _, err := m.wordsIn(ctx, conv, t.ID)
	noted := false
	if err == nil {
		noted, err = m.notedIn(ctx, conv, t.ID)
	}
	if err != nil {
		log.Printf("task %s: look for what the user asked of %s: %v", conv, t.ID, err)
	}
	o, err := m.lock(conv)
	if err != nil {
		return
	}
	defer o.mu.Unlock()
	line := "「" + t.Title + "」排到了，已经开始"
	o.heard = append(o.heard, line+"（"+task+"）。做完 Rift 会叫你，不要再派")
	err = m.emit(ctx, o, protocol.Event{Type: protocol.EventNotice, Text: line, From: []protocol.MessageFrom{{TaskID: task, DeviceID: device, Title: t.Title, Kind: protocol.MessageNote}}})
	if err == nil && noted {
		err = m.emit(ctx, o, protocol.Event{Type: protocol.EventAsked, Asked: []protocol.AskedFor{{TaskID: task, Words: words}}})
	}
	if err != nil {
		log.Printf("task %s: note that %s began: %v", conv, t.ID, err)
	}
}

// notBegun keeps t in its place with why it could not begin, and tells the boss the first time: to wake it costs as well,
// and the board has the reason as it is now.
func (m *Manager) notBegun(ctx context.Context, t protocol.Todo, from protocol.Task, why error, auto bool) error {
	ctx = context.WithoutCancel(ctx)
	if m.closing.Load() {
		// Not for a reason of its own: riftd looks again when it is back.
		return why
	}
	var moving *movingError
	if errors.As(why, &moving) {
		// The board says so, until settleMoves knows more.
		return why
	}
	var unsure *unsureError
	isUnsure := errors.As(why, &unsure)
	told, text := t.Queue.Stuck != "", clipped(reason(why, "没能建好任务"), 300)
	now, err := m.changeLined(ctx, t.ID, 0, func(_ *protocol.Todo, q *protocol.TodoQueue) error {
		if q.Off {
			// The user took it out meanwhile, or it was out before they had it begin.
			text = ""
		}
		if q.Stuck = text; !isUnsure {
			q.TaskID, q.DeviceID, q.AskedAt = "", "", ""
			return nil
		}
		// One that knows of no such ids cannot be asked about it later.
		q.Unsure = m.olderThere(q.DeviceID)
		return nil
	})
	if err != nil {
		return errors.Join(why, err)
	}
	// That nobody can tell is news even to one that heard of it: Rift does not look any more.
	if auto && (!told || now.Queue.Unsure) && lined(now) {
		m.tellStuck(ctx, now, from.ID)
	}
	return why
}

func (m *Manager) tellStuck(ctx context.Context, t protocol.Todo, conv string) {
	text := "还没开始，原因：" + strings.TrimRight(t.Queue.Stuck, "。") + "。"
	if t.Queue.Unsure {
		text += "先用 list_tasks 看看有没有人在做；没有就带上 todo_id 再调用一次 start_task。"
	} else {
		text += "它还排着，Rift 过一会儿会再试，后面的照常开始。要改要求，就带上 todo_id 再调用一次 start_task；要用户处理的，告诉用户。"
	}
	from := protocol.MessageFrom{TaskID: t.ID, Title: t.Title, Kind: protocol.MessageFailed}
	if err := m.opt.Store.Tell(ctx, conv, from, text); err != nil {
		log.Printf("task %s: tell it that %s did not begin: %v", conv, t.ID, err)
		return
	}
	m.rested(conv)
}

// olderThere is whether device runs a Rift that makes no task under the id it is told. Of one that is off nothing is known.
func (m *Manager) olderThere(device string) bool {
	return slices.ContainsFunc(m.opt.Peers.List(), func(d protocol.Device) bool { return d.Info.DeviceID == device && d.Online && !d.Info.Queues })
}

// asksThere notes that device is about to be asked to make the task with id, so that a stop in between is not taken for a
// no.
func (m *Manager) asksThere(ctx context.Context, id, device string) error {
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	for _, t := range todos {
		if t.Queue == nil || t.Queue.TaskID != id {
			continue
		}
		_, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error {
			if t.Queue != nil {
				q := *t.Queue
				q.DeviceID, q.AskedAt = device, m.now().UTC().Format(time.RFC3339Nano)
				t.Queue = &q
			}
			return nil
		})
		return err
	}
	return nil
}

// lookThere finds out whether the device that was asked for t's task made it; done means that t is not to begin now.
func (m *Manager) lookThere(ctx context.Context, c protocol.Category, t protocol.Todo, from protocol.Task) (done bool, err error) {
	q := t.Queue
	name := m.deviceName(q.DeviceID)
	stuck := func(why string) error {
		_, err := m.changeLined(ctx, t.ID, 0, func(_ *protocol.Todo, q *protocol.TodoQueue) error { q.Stuck = why; return nil })
		return err
	}
	if m.opt.Peers == nil {
		return true, stuck("「" + name + "」现在连不上，还不知道开始了没有")
	}
	// Word on it that came meanwhile says as much, even once that device has cleaned it up.
	_, told, err := m.opt.Store.AwayTask(ctx, q.TaskID)
	if err != nil {
		return true, err
	}
	ans := protocol.HubAnswer{Found: told}
	if !told {
		if m.olderThere(q.DeviceID) {
			// It chose an id of its own: nobody can tell.
			unsure := &unsureError{&UserError{"「" + name + "」没有回应，还不知道开始了没有"}}
			return true, m.notBegun(ctx, t, from, unsure, true)
		}
		k, _ := m.kinship(from.ID)
		cctx, cancel := context.WithTimeout(ctx, lookWait)
		defer cancel()
		ans, err = m.opt.Peers.Call(cctx, q.DeviceID, protocol.HubCall{Caller: m.callerOf(from, k, c.ID, ""), Find: q.TaskID})
	}
	switch {
	case err != nil:
		return true, stuck("「" + name + "」没有回应，还不知道开始了没有，连上后会核对")
	case ans.Found:
		title := orElse(ans.Title, t.Title)
		if err := m.opt.Store.PutAway(ctx, store.Away{TaskID: q.TaskID, ParentID: from.ID, DeviceID: q.DeviceID, Title: title}); err != nil {
			return true, err
		}
		if err := m.dropTodo(ctx, t); err != nil && !errors.Is(err, store.ErrNoTodo) {
			return true, err
		}
		gone := t
		gone.State = protocol.TodoDropped
		m.boardChanged(gone)
		m.didBegin(ctx, t, from.ID, q.TaskID)
		return true, nil
	case m.since(q.AskedAt) < callsKept:
		// It may still be at it: checking out a large project takes a while.
		return true, stuck("「" + name + "」还没说开始了没有，过一会儿再核对")
	}
	return false, nil
}

// leaveBehind takes what waits out of the line of a boss that lives on another device now: that one counts how much is at
// work, and has it from here.
func (m *Manager) leaveBehind(ctx context.Context, c protocol.Category, line []protocol.Todo) {
	device, id := m.theBoss(c.ID, "")
	if device == "" || id == "" {
		return
	}
	why := c.Ways.Name + "搬到了「" + m.deviceName(device) + "」，要它重新派"
	for _, t := range line {
		now, err := m.changeLined(ctx, t.ID, 0, func(t *protocol.Todo, q *protocol.TodoQueue) error {
			if !lined(*t) {
				return &UserError{"它已经不在排队了"}
			}
			// Nobody looks any more whether another device made it.
			q.Off, q.Stuck, q.Unsure = true, why, q.DeviceID != ""
			return nil
		})
		if err != nil {
			continue
		}
		from := protocol.MessageFrom{TaskID: now.ID, Title: now.Title, Kind: protocol.MessageFailed}
		text := "它本来在「" + m.deviceName(m.self()) + "」上排队，你搬走以后不会自己开始了。"
		if now.Queue.Unsure {
			text += "「" + m.deviceName(now.Queue.DeviceID) + "」可能已经开始做了，先用 list_tasks 看看。"
		}
		text += "还要做的话，用 start_task 带上 todo_id 重新派。原来的要求：\n\n" + now.Queue.Start.Request.Text
		if err := m.opt.Store.PassOn(ctx, "line_"+now.ID+"_"+fmt.Sprint(now.Version), device, id, from, clipped(text, reportLen)); err != nil {
			log.Printf("tell the boss on %s of %s: %v", device, now.ID, err)
		}
	}
	m.pumps.Go(func() { m.sendOut(context.Background()) })
}

// mustWait says why what from wants to give away has to wait; empty when it may begin. One that has no line is refused.
func (m *Manager) mustWait(ctx context.Context, from protocol.Task, me kin, limit int, req protocol.AgentHubRequest) (string, error) {
	h, err := m.handsOf(ctx, from.ID, me)
	if err != nil {
		return "", err
	}
	c, ok := m.bossOf(me)
	if !ok {
		if n := len(h.busy) + h.waiting; n >= limit {
			return "", &UserError{fmt.Sprintf("你派出的任务已经有 %d 个在做，最多同时 %d 个。等有的做完再派", n, limit)}
		}
		return "", nil
	}
	if _, _, here := m.bossHere(c); !here {
		// A talk that stayed here when its boss moved: the line is kept where the boss is.
		if why := h.room(limit); why != "" {
			return "", &UserError{why + "。" + c.Ways.Name + "现在不住在这台设备上，这里不能排队，等有空位再派"}
		}
		return "", nil
	}
	stops := m.opt.Bosses.Stops(c.ID)
	held := func(req protocol.AgentHubRequest) string {
		if len(stops) == 0 {
			return ""
		}
		return stopWhy(stops, m.sourceOf(ctx, from, me, req))
	}
	if why := orElse(h.room(limit), held(req)); why != "" || req.First {
		return why, nil
	}
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return "", err
	}
	n := 0
	for _, t := range inLineFor(todos, c.ID) {
		if t.ID != req.TodoID && t.Queue.Stuck == "" && held(t.Queue.Start.Request) == "" {
			n++
		}
	}
	if n > 0 {
		return fmt.Sprintf("前面还有 %d 件在排队", n), nil
	}
	return "", nil
}

// notInLine refuses new work that is what waits already.
func (m *Manager) notInLine(ctx context.Context, me kin, req protocol.AgentHubRequest) error {
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return err
	}
	for _, t := range inLineFor(todos, m.categoryOf(me)) {
		if about(t.Title, req) {
			return &UserError{fmt.Sprintf("%s「%s」就是这件事，已经在排队，有空位会自动开始，不要再派一份。要改要求就带上 todo_id 再调用一次；确实是另一件事，就把 title 写清楚些", t.ID, t.Title)}
		}
	}
	return nil
}

// mayTakeUp says why a boss may not give t away now although nobody seems to be at it.
func (m *Manager) mayTakeUp(ctx context.Context, t protocol.Todo, said string) error {
	if q := t.Queue; q != nil && q.Off && q.Stuck == "" && said == "" {
		return &UserError{"用户取消了这件事的排队，用户说要做再派"}
	}
	return m.stillAtIt(ctx, t)
}

// stillAtIt refuses to begin t anew while the task that did it before is at work again: that may well be what for.
func (m *Manager) stillAtIt(ctx context.Context, t protocol.Todo) error {
	if t.LastTaskID == "" {
		return nil
	}
	was, err := m.Task(ctx, t.LastTaskID)
	if err != nil || !works(was) && was.Status != protocol.TaskWaiting {
		return nil
	}
	return &UserError{"以前做这件事的任务「" + was.Title + "」（" + was.ID + "）又在做了，没有另外开始。先看看它是不是在接着做这件；不是的话，等它停下来再开始"}
}

// lineUp keeps what from gives away until there is room. why says what it waits for. Caller holds m.handMu.
func (m *Manager) lineUp(ctx context.Context, from protocol.Task, me kin, said, dir string, mode protocol.PermissionMode, why string, req protocol.AgentHubRequest) (string, error) {
	switch {
	case utf8.RuneCountInString(req.Text) > maxKept:
		return "", &UserError{fmt.Sprintf("%s，要先排队，但要求太长，最多 %d 字", why, maxKept)}
	case memory.Secret(req.Text, nil) != "":
		return "", &UserError{"要求里像是有密码或密钥，没有保存。请去掉再写"}
	}
	category := m.categoryOf(me)
	m.placeMu.Lock()
	defer m.placeMu.Unlock()
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return "", err
	}
	line := inLineFor(todos, category)
	if len(line) >= maxLine {
		return "", &UserError{fmt.Sprintf("已经排了 %d 件，先不要再加", len(line))}
	}
	q := protocol.TodoQueue{At: lastPlace(line) + 1, QueuedAt: m.now().UTC().Format(time.RFC3339Nano)}
	if req.First {
		q.At = firstPlace(line) - 1
	}
	title, onBoard, first := req.Title, req.TodoID, req.First
	req.First = false
	thing := cmp.Or(onBoard, "todo_"+randHex(8))
	// Should it turn out to be major, it begins for this very thing once the user agrees.
	req.TodoID = thing
	q.Start = protocol.KeptStart{Caller: m.callerOf(from, me, category, said), Request: req}
	q.Start.Caller.Mode = mode
	var now protocol.Todo
	if onBoard != "" {
		now, err = m.opt.Store.ChangeTodo(ctx, onBoard, 0, func(t *protocol.Todo) error {
			free := *t
			if err := takeable(&free, false); err != nil {
				return err
			}
			old := t.Queue
			if old != nil && !old.Off && !first {
				q.At = old.At
			}
			// What the user has on the board stays there.
			q.Start.Request.OffBoard = old != nil && old.Start.Request.OffBoard
			if t.Ask != nil {
				t.Ask.Start = nil
			}
			t.Queue = &q
			return nil
		})
		if err != nil {
			return "", todoErr(err)
		}
	} else {
		t := protocol.Todo{ID: thing, Project: dir, CategoryID: category, State: protocol.TodoNext, Queue: &q,
			AddedBy: &protocol.MessageFrom{TaskID: from.ID, Title: from.Title, Kind: protocol.MessageNote}}
		if title = strings.TrimSpace(title); title == "" || written(protocol.TodoChange{Title: &title}) != nil {
			title = taskTitle(req.Text, nil)
		}
		t.Title = title
		if now, err = m.opt.Store.AddTodo(ctx, t); err != nil {
			return "", err
		}
	}
	m.lineMu.Lock()
	delete(m.tried, now.ID)
	m.lineMu.Unlock()
	m.boardChanged(now)
	if todos, err = m.opt.Store.OpenTodos(ctx); err != nil {
		return "", err
	}
	place := "，它是下一个"
	if n := aheadOf(todos)[now.ID]; n > 0 {
		place = fmt.Sprintf("，前面还有 %d 件", n)
	}
	return fmt.Sprintf("已排队：%s「%s」%s。%s。一有空位 Rift 就按你写的要求自动开始，并在对话里留一行；不要再派一份，也不用等。要改要求，就带上 todo_id 再调用一次 start_task。告诉用户它在排队，没有开始。", now.ID, now.Title, place, strings.TrimRight(why, "。")), nil
}

func firstPlace(line []protocol.Todo) int64 {
	if len(line) == 0 {
		return 1
	}
	return line[0].Queue.At
}

func lastPlace(line []protocol.Todo) int64 {
	if len(line) == 0 {
		return 0
	}
	return line[len(line)-1].Queue.At
}

// MoveTodo changes the place of something in the line for the user, takes it out or puts it back.
func (m *Manager) MoveTodo(ctx context.Context, id string, req protocol.MoveTodoRequest) (protocol.Todo, error) {
	m.placeMu.Lock()
	defer m.placeMu.Unlock()
	t, err := m.opt.Store.Todo(ctx, id)
	if err != nil {
		return protocol.Todo{}, err
	}
	if req.Version != 0 && req.Version != t.Version {
		return protocol.Todo{}, todoErr(store.ErrTodoMoved)
	}
	if t.Queue == nil {
		return protocol.Todo{}, &UserError{"这件事没有在排队"}
	}
	todos, err := m.opt.Store.OpenTodos(ctx)
	if err != nil {
		return protocol.Todo{}, err
	}
	line := inLineFor(todos, t.Queue.Start.Caller.CategoryID)
	i := slices.IndexFunc(line, func(x protocol.Todo) bool { return x.ID == id })
	if i < 0 && req.Move != protocol.QueueOn {
		return protocol.Todo{}, &UserError{"这件事没有在排队"}
	}
	at := t.Queue.At
	switch req.Move {
	case protocol.QueueFirst:
		if i > 0 {
			at = firstPlace(line) - 1
		}
	case protocol.QueueUp, protocol.QueueDown:
		o := i - 1
		if req.Move == protocol.QueueDown {
			o = i + 1
		}
		if o < 0 || o >= len(line) {
			break
		}
		other := line[o]
		at = other.Queue.At
		if _, err := m.changeLined(ctx, other.ID, 0, func(_ *protocol.Todo, q *protocol.TodoQueue) error { q.At = t.Queue.At; return nil }); err != nil {
			return protocol.Todo{}, err
		}
	case protocol.QueueOff:
	case protocol.QueueOn:
		if i < 0 {
			at = lastPlace(line) + 1
		}
	default:
		return protocol.Todo{}, &UserError{"不能这样改"}
	}
	now, err := m.changeLined(ctx, id, req.Version, func(t *protocol.Todo, q *protocol.TodoQueue) error {
		switch {
		case q.TaskID != "" && !q.Unsure && req.Move == protocol.QueueOff:
			return &UserError{"它正在开始，过一会儿再看"}
		case req.Move == protocol.QueueOn && t.State != protocol.TodoNext:
			return &UserError{"先把它从“暂时不做”里拿出来"}
		}
		q.At = at
		switch req.Move {
		case protocol.QueueOff:
			*q = protocol.TodoQueue{At: q.At, QueuedAt: q.QueuedAt, Start: q.Start, Off: true}
		case protocol.QueueOn:
			q.Off, q.Stuck = false, ""
			if q.Unsure {
				q.TaskID, q.DeviceID, q.AskedAt, q.Unsure = "", "", "", false
			}
		}
		return nil
	})
	if err != nil {
		return protocol.Todo{}, err
	}
	if req.Move == protocol.QueueOff {
		m.outOfLine(ctx, now.Queue.Start.Caller.TaskID, now)
	}
	if req.Move == protocol.QueueOn || req.Move == protocol.QueueFirst {
		m.lineMu.Lock()
		delete(m.tried, id)
		m.lineMu.Unlock()
	}
	m.fillSoon()
	return m.oneShown(ctx, now, nil)
}

// outOfLine lets the conversation that gave t away know, when it is next spoken to, that the user took it out of the line.
func (m *Manager) outOfLine(ctx context.Context, conv string, t protocol.Todo) {
	o, err := m.lock(conv)
	if err != nil {
		return
	}
	defer o.mu.Unlock()
	line := "你取消了「" + t.Title + "」的排队"
	o.heard = append(o.heard, "用户取消了「"+t.Title+"」（"+t.ID+"）的排队，它不会自己开始。用户说要做再派")
	if err := m.emit(ctx, o, protocol.Event{Type: protocol.EventNotice, Text: line}); err != nil {
		log.Printf("task %s: note that %s was taken out of the line: %v", o.t.ID, t.ID, err)
	}
}

// startLined begins something in the line at once: the user said so, and waits for no room.
func (m *Manager) startLined(ctx context.Context, t protocol.Todo) (protocol.Todo, error) {
	c, ok := m.opt.Bosses.Get(t.Queue.Start.Caller.CategoryID)
	if _, _, here := m.bossHere(c); !ok || !here {
		if err := takeable(&t, true); err != nil {
			return protocol.Todo{}, err
		}
		// Its boss is elsewhere or gone: what it wrote is enough to begin with.
		s := t.Queue.Start
		s.Tried = false
		now, err := m.opt.Store.ChangeTodo(ctx, t.ID, t.Version, func(t *protocol.Todo) error {
			t.State, t.Queue, t.Ask = protocol.TodoNext, nil, &protocol.TodoAsk{TaskID: s.Caller.TaskID, Start: &s}
			return nil
		})
		if err != nil {
			return protocol.Todo{}, todoErr(err)
		}
		return m.startAsAsked(ctx, now)
	}
	m.handMu.Lock()
	defer m.handMu.Unlock()
	now, err := m.changeLined(ctx, t.ID, t.Version, func(t *protocol.Todo, _ *protocol.TodoQueue) error {
		// To begin it is to agree to it.
		t.State, t.Approved = protocol.TodoNext, t.Major != ""
		return nil
	})
	if err != nil {
		return protocol.Todo{}, err
	}
	from, me, err := m.givesIt(ctx, c, now)
	if err != nil {
		return protocol.Todo{}, err
	}
	if err := m.beginLined(ctx, c, now, from, me, false); err != nil {
		return protocol.Todo{}, err
	}
	after, err := m.opt.Store.Todo(ctx, t.ID)
	if errors.Is(err, store.ErrNoTodo) {
		// Another device has it on its board now, or it is no thing of its own.
		now.State, now.Queue, now.Column = protocol.TodoDoing, nil, protocol.ColumnNow
		return now, nil
	}
	if err == nil && after.Moving != nil {
		return protocol.Todo{}, todoErr(store.ErrTodoMoving)
	}
	if err == nil && pending(after) {
		return protocol.Todo{}, &UserError{after.Queue.Stuck}
	}
	return m.oneShown(ctx, after, err)
}

// settleLine finds out, as riftd starts, what became of t, which was about to begin when it stopped; true when it began.
func (m *Manager) settleLine(ctx context.Context, t protocol.Todo) (bool, error) {
	if t.Moving != nil {
		return true, m.moveLost(ctx, t.ID)
	}
	q := t.Queue
	if q == nil || q.TaskID == "" {
		return false, nil
	}
	_, here := m.kinship(q.TaskID)
	_, away, err := m.opt.Store.AwayTask(ctx, q.TaskID)
	if err != nil {
		return false, err
	}
	switch {
	case away, here && q.Start.Request.OffBoard:
		return true, m.dropTodo(ctx, t)
	case here:
		_, err := m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error {
			t.State, t.TaskID, t.Queue = protocol.TodoDoing, q.TaskID, nil
			return nil
		})
		m.board.doing[q.TaskID] = t.ID
		return true, err
	}
	_, err = m.opt.Store.ChangeTodo(ctx, t.ID, 0, func(t *protocol.Todo) error {
		if t.State == protocol.TodoDoing {
			t.State = protocol.TodoNext
		}
		if q := *t.Queue; q.DeviceID == "" {
			// Nothing here can still be at it, and no other device was asked.
			q.TaskID = ""
			t.Queue = &q
		}
		return nil
	})
	return true, err
}

// freshen gets the latest of the branch on another repository that work is to start from: it was named a while ago. What
// it returns goes with the work when that did not succeed.
func (m *Manager) freshen(ctx context.Context, dir, base string) string {
	if _, group := m.groupRepos(dir); group || !strings.Contains(base, "/") || !lookupName(base) {
		return ""
	}
	if _, err := git(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+base); err == nil {
		return ""
	}
	remotes, err := git(ctx, dir, nil, "remote")
	if err != nil {
		return ""
	}
	for _, r := range strings.Fields(remotes) {
		branch, ok := strings.CutPrefix(base, r+"/")
		if !ok {
			continue
		}
		env := []string{"GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never"}
		if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
			if _, err := git(ctx, dir, nil, "config", "--get", "core.sshCommand"); err != nil {
				env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
			}
		}
		if _, err := git(ctx, dir, env, "fetch", "--quiet", "--no-tags", "--", r, "+refs/heads/"+branch+":refs/remotes/"+r+"/"+branch); err != nil {
			log.Printf("get the latest %s in %s: %v", base, dir, err)
			return "\n\n（没能取到 " + base + " 的最新提交，你的分支是从这台设备上已有的那份开始的，动手前先自己取一次。）"
		}
		return ""
	}
	return ""
}
