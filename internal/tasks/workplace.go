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
	reg "rift/internal/works"
)

// Only one task at a time may change a folder of a work (decision 0296). Whatever begins a turn takes the folder first, all
// of it goes through occupy, and begins is where that has to have happened. The folder is let go of once the task has come
// to rest; one that stopped half way keeps it until the user has others go first.

// heldError says that a task may not begin yet: another one is changing its folder. It is no failure, it waits for its turn.
type heldError struct{ wait protocol.PlaceWait }

func (e *heldError) Error() string {
	if e.wait.TaskID == "" {
		return "这个工作正在建或者正在归档，先等一下"
	}
	if e.wait.Halfway {
		return fmt.Sprintf("「%s」停在半路，还占着 %s。它做完，或者用户点了“让别的先做”，才能开始", e.wait.Title, e.wait.Place)
	}
	return fmt.Sprintf("在等「%s」改完 %s", e.wait.Title, e.wait.Place)
}

// errNotItsTurn is that an agent went on by itself in a folder that another task is changing, and was stopped.
var errNotItsTurn = errors.New("its folder is another task's now")

// occupy has t take the folder it is about to work in, or says whom it waits for. It is asked as often as there is a chance
// to begin; once t has the folder, that changes nothing. Caller holds t.mu and defers notBegunIn.
func (m *Manager) occupy(ctx context.Context, t *task) error {
	w := m.opt.Works.Take(t.t.ID, realOrClean(t.t.Workdir), t.taking)
	if w == nil {
		t.taking = true
		if t.waitsPlace {
			t.waitsPlace = false
			m.sayAgain(t)
		}
		return nil
	}
	held := &heldError{m.placeWait(ctx, *w)}
	if !t.waitsPlace {
		t.waitsPlace = true
		m.sayAgain(t)
		// Whom it waits for shows that somebody does.
		m.pumps.Go(func() { m.sayAgainOf(w.By) })
	}
	return held
}

// inPlace is occupy for where it is enough to know whether to begin: a task that waits is no error there.
func (m *Manager) inPlace(ctx context.Context, t *task) (ok bool, err error) {
	var held *heldError
	if err = m.occupy(ctx, t); errors.As(err, &held) {
		return false, nil
	}
	return err == nil, err
}

// placeWait puts what the register knows in the user's words. It takes no task's lock.
func (m *Manager) placeWait(ctx context.Context, w reg.Wait) protocol.PlaceWait {
	out := protocol.PlaceWait{WorkID: w.WorkID, Place: w.Place, TaskID: w.By}
	if w.By == "" {
		return out
	}
	if t, err := m.opt.Store.Task(ctx, w.By); err == nil {
		out.Title, out.Halfway = m.boardTitle(ctx, t), t.Status != protocol.TaskRunning && stopsHalfway(t)
	}
	return out
}

// waitNote says to whoever gave a task its work that it has yet to begin, and why.
func (m *Manager) waitNote(ctx context.Context, task string) string {
	w := m.opt.Works.WaitOf(task)
	if w == nil {
		return ""
	}
	return "它还没开始：" + (&heldError{m.placeWait(ctx, *w)}).Error() + "。轮到它就自动开始，不要再派一份。"
}

// stopsHalfway is whether t, not at work, is still in the middle of what it was doing.
func stopsHalfway(t protocol.Task) bool {
	return t.Status == protocol.TaskWaiting || t.CutOff != nil || t.Status == protocol.TaskInterrupted && t.LastError == askGone
}

// notBegunIn lets go of a folder that was taken for a turn which did not begin after all. Caller holds t.mu.
func (m *Manager) notBegunIn(t *task) {
	if t.taking {
		t.taking = false
		m.settlePlace(t)
	}
}

// begunIn is that t is at work where it took the folder. Caller holds t.mu.
func (m *Manager) begunIn(t *task) {
	t.taking = false
	if err := m.opt.Works.Began(t.t.ID); err != nil {
		// At worst others may still go before it once it is cut off again.
		log.Printf("task %s: note that it is at it again: %v", t.t.ID, err)
	}
}

// settlePlace lets go of t's folder once it has come to rest. Caller holds t.mu.
func (m *Manager) settlePlace(t *task) {
	if t.taking || active(t) {
		return
	}
	if _, _, has := m.opt.Works.Held(t.t.ID); !has {
		return
	}
	letGo := m.opt.Works.IsLetGo(t.t.ID)
	if t.backgroundRunning() {
		if letGo && !t.endingBehind {
			// What still runs could write there when others are at it.
			t.endingBehind = true
			m.pumps.Go(func() { m.endBehind(t) })
		}
		return
	}
	if stopsHalfway(t.t) && !letGo && !t.t.Archived {
		return
	}
	if t.sess != nil && time.Now().Before(t.woken) {
		return
	}
	m.letPlace(t.t.ID)
}

// maySayMore is that the last thing t had left in the background ended while it is at rest. Caller holds t.mu.
func (m *Manager) maySayMore(t *task) {
	if _, _, has := m.opt.Works.Held(t.t.ID); !has || t.sess == nil {
		return
	}
	t.woken = time.Now().Add(m.opt.WakeGrace)
	time.AfterFunc(m.opt.WakeGrace, func() {
		if m.closing.Load() || t.lock() != nil {
			return
		}
		defer t.mu.Unlock()
		m.settlePlace(t)
	})
}

// letPlace lets go of whatever task has, and has those that wait for it go on.
func (m *Manager) letPlace(task string) {
	m.opt.Works.Unwait(task)
	if m.opt.Works.Release(task) {
		m.pumps.Go(func() {
			m.lookedAfter(context.Background(), task)
			m.takeTurns()
		})
	}
}

// endBehind ends the process of t with all it left in the background, and only then lets go of its folder.
func (m *Manager) endBehind(t *task) {
	if t.lock() != nil {
		return
	}
	if active(t) {
		// It is at it again.
		t.endingBehind = false
		t.mu.Unlock()
		return
	}
	t.taking = true
	sess := m.retire(context.Background(), t)
	t.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
	if t.lock() != nil {
		return
	}
	defer t.mu.Unlock()
	t.endingBehind = false
	m.notBegunIn(t)
}

// takeTurns has those that wait for a folder begin where it is free now, the one that came first at the front.
func (m *Manager) takeTurns() {
	for _, id := range m.opt.Works.Waiting() {
		if m.closing.Load() {
			return
		}
		t, err := m.lock(id)
		if err != nil {
			// Not known yet: it is just being made, and looks for its turn itself once it is. One that is deleted is taken from the
			// list by that.
			continue
		}
		if err := m.takeTurn(context.Background(), t); err != nil {
			log.Printf("task %s: begin where it waited for a folder: %v", id, err)
		}
		t.mu.Unlock()
	}
}

// tryTurn has one task see whether it is its turn.
func (m *Manager) tryTurn(id string) {
	t, err := m.lock(id)
	if err != nil {
		return
	}
	defer t.mu.Unlock()
	if m.closing.Load() {
		return
	}
	if err := m.takeTurn(context.Background(), t); err != nil {
		log.Printf("task %s: begin where it waited for a folder: %v", id, err)
	}
}

// callForgotten has the tasks of works begin that have something to begin with, wait for nobody and were not called. There
// should be none: whoever lets go of a folder calls those that wait. Were one missed all the same, nothing else would ever
// get it going, and nobody could see why it stands still.
func (m *Manager) callForgotten(ctx context.Context) {
	if len(m.opt.Works.All()) == 0 {
		return
	}
	for _, id := range m.idsWhere(func(t *task) bool { return m.forgotten(ctx, t) }) {
		log.Printf("task %s: has something to begin with and was not called", id)
		m.tryTurn(id)
	}
}

// forgotten is whether t, of a work or in a folder of one, would go on by itself and does not. What holds a queue elsewhere
// holds this one too. Caller holds t.mu.
func (m *Manager) forgotten(ctx context.Context, t *task) bool {
	if active(t) || t.paused || t.t.Archived || t.t.CutOff != nil || t.interrupting || t.firstPending || t.scriptCancel != nil ||
		t.stop != nil && len(t.next) == 0 || t.t.Status != protocol.TaskIdle && len(t.next) == 0 {
		return false
	}
	if !m.inWork(t.t.ID) && !m.opt.Works.Needs(t.t.ID, realOrClean(t.t.Workdir)) || m.opt.Works.WaitOf(t.t.ID) != nil {
		return false
	}
	q, err := m.opt.Store.Queue(ctx, t.t.ID)
	// After many turns in a row without a word of the user it is for them to have it go on: see wake.
	return err == nil && len(q) > 0 && (byUser(q[0].From) || t.wakes < maxWakes)
}

// takeTurn has t, which waited for a folder, go on with what is queued for it. Caller holds t.mu.
func (m *Manager) takeTurn(ctx context.Context, t *task) error {
	if active(t) {
		return nil
	}
	next := t.next
	t.next = nil
	for _, id := range next {
		q, err := m.opt.Store.Queued(ctx, t.t.ID, id)
		if err != nil {
			continue // withdrawn
		}
		if err := m.deliverQueued(ctx, t, q); err != nil {
			return err
		}
	}
	if active(t) {
		return nil
	}
	err := m.advance(ctx, t)
	m.waitsOnlyWithWords(t)
	return err
}

// waitsOnlyWithWords has t wait no longer when it has nothing that would go out by itself once its folder is free. Caller
// holds t.mu.
func (m *Manager) waitsOnlyWithWords(t *task) {
	if q, err := m.opt.Store.Queue(context.Background(), t.t.ID); err == nil && (len(q) == 0 || t.paused && len(t.next) == 0) {
		m.noLongerWaits(t)
	}
}

// noLongerWaits is that nothing is left for t to begin with. Caller holds t.mu.
func (m *Manager) noLongerWaits(t *task) {
	if !t.waitsPlace {
		return
	}
	by := ""
	if w := m.opt.Works.WaitOf(t.t.ID); w != nil {
		by = w.By
	}
	t.waitsPlace = false
	m.opt.Works.Unwait(t.t.ID)
	m.sayAgain(t)
	m.pumps.Go(func() { m.sayAgainOf(by) })
}

// sayAgain tells clients of t once more: what is worked out of it changed. Caller holds t.mu.
func (m *Manager) sayAgain(t *task) {
	if m.opt.Works == nil {
		return
	}
	snap := t.t
	m.broadcast(Notice{Task: &snap})
	m.broadcast(Notice{Works: true})
	if m.doingTodo(t.t.ID) != "" {
		m.broadcast(Notice{Todos: true})
	}
}

func (m *Manager) sayAgainOf(id string) {
	if t, err := m.lock(id); err == nil {
		defer t.mu.Unlock()
		m.sayAgain(t)
	}
}

// findPlaces works out, as riftd starts, who has which folder: a task that was cut off half way still does.
func (m *Manager) findPlaces(list []*task) {
	if m.opt.Works == nil {
		return
	}
	for _, t := range list {
		if stopsHalfway(t.t) && !t.t.Archived && !m.opt.Works.IsLetGo(t.t.ID) {
			m.opt.Works.Adopt(t.t.ID, realOrClean(t.t.Workdir))
		}
	}
}

// turn is a task that waited for a folder as riftd stopped, and since when.
type turn struct{ task, since string }

// stillWaits is whether what is queued for t, at rest, waited only for its folder. Caller is New.
func (m *Manager) stillWaits(t *task, evs []protocol.Event) bool {
	return !t.t.Archived && t.stop == nil && t.t.CutOff == nil && !queuePaused(evs) && m.opt.Works.Needs(t.t.ID, realOrClean(t.t.Workdir))
}

// goOnInTurn has those that waited as riftd stopped begin, in the order they came.
func (m *Manager) goOnInTurn(turns []turn) {
	slices.SortStableFunc(turns, func(a, b turn) int { return strings.Compare(a.since, b.since) })
	for _, x := range turns {
		m.sendNext(x.task)
	}
}

// LetOthers has others go before a task that keeps a folder of a work although it stands still: it is stopped first, for it
// could otherwise go on in the middle of theirs as soon as the user answers it.
func (m *Manager) LetOthers(ctx context.Context, id string) (protocol.Task, error) {
	t, err := m.lock(id)
	if err != nil {
		return protocol.Task{}, err
	}
	if _, _, has := m.opt.Works.Held(id); !has {
		defer t.mu.Unlock()
		return m.withWork(ctx, t.t), nil
	}
	if err := m.opt.Works.LetGo(id); err != nil {
		t.mu.Unlock()
		return protocol.Task{}, workErr(err)
	}
	working := active(t)
	if !working {
		m.settlePlace(t)
	}
	t.mu.Unlock()
	if working {
		if err := m.Interrupt(ctx, id); err != nil && !errors.Is(err, ErrNotRunning) {
			return protocol.Task{}, err
		}
	}
	return m.Task(ctx, id)
}

// withWork adds to t what belongs to works: which it is part of, what it waits for, and who waits for it. It takes no
// task's lock.
func (m *Manager) withWork(ctx context.Context, t protocol.Task) protocol.Task {
	if m.opt.Works == nil {
		return t
	}
	t.Work = m.workOf(t.ID)
	// Without a task to wait for it is over in a moment, and there is nothing to show.
	if w := m.opt.Works.WaitOf(t.ID); w != nil && w.By != "" {
		wait := m.placeWait(ctx, *w)
		t.WaitsFor = &wait
	}
	if at, n, ok := m.opt.Works.Held(t.ID); ok {
		t.Holds = &protocol.PlaceHold{WorkID: at.WorkID, Place: at.Place, Waiting: n, Halfway: t.Status != protocol.TaskRunning && stopsHalfway(t)}
	}
	return t
}

// workOf is the work a task is part of, or whose conversation it is.
func (m *Manager) workOf(task string) *protocol.WorkRef {
	if w, t, ok := m.opt.Works.Of(task); ok {
		return refTo(w, t)
	}
	if l, ok := m.opt.Works.TalkOf(task); ok {
		return &protocol.WorkRef{ID: l.WorkID, Title: l.Title, DeviceID: l.DeviceID, Talk: true}
	}
	return nil
}

func refTo(w reg.Work, t protocol.WorkTask) *protocol.WorkRef {
	out := &protocol.WorkRef{ID: w.ID, Title: w.Title, Changes: slices.Clone(t.Changes)}
	for _, id := range t.Changes {
		if p, ok := w.Place(id); ok {
			out.Names = append(out.Names, p.Name)
		}
	}
	return out
}
