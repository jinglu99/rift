package tasks

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// The window that cleans up shows at once what is done, and what each folder holds as that is found out. That goes on in
// the background when the window is closed; whoever opens it meanwhile, on whatever device, joins in (decision 0289).

const (
	// lookWorkers is how many folders are looked into at the same time, and sizeWorkers how many are measured. Fewer while
	// a task is at work.
	lookWorkers, lookWorkersBeside = 8, 3
	sizeWorkers, sizeWorkersBeside = 4, 1
	// gateEvery is how often who waits looks whether there is room.
	gateEvery = 100 * time.Millisecond
)

// gate lets in as many at a time as there is room for, which changes.
type gate struct {
	mu sync.Mutex
	in int
}

// enter waits for room; false when ctx is over.
func (g *gate) enter(ctx context.Context, room func() int) bool {
	for ctx.Err() == nil {
		n := room()
		g.mu.Lock()
		if g.in < n {
			g.in++
			g.mu.Unlock()
			return true
		}
		g.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(gateEvery):
		}
	}
	return false
}

func (g *gate) leave() {
	g.mu.Lock()
	g.in--
	g.mu.Unlock()
}

// beside is alone, or fewer while a task is at work.
func (m *Manager) beside(alone, fewer int) func() int {
	return func() int {
		if len(m.idsWhere(active)) > 0 {
			return fewer
		}
		return alone
	}
}

// sweeps are the looks for the window. at is always when a look began, in milliseconds: what is shown is never older than
// what the window asks for.
type sweeps struct {
	mu    sync.Mutex
	gate  gate
	found map[string]swept
	// under is what is being looked into or waits for it.
	under map[string]*sweep
}

type sweep struct {
	at int64
	of string
	n  *gitNotes
}

// swept is what a look into the folder of one task came to, as the task was at seq.
type swept struct {
	at, seq int64
	of      string
	busy    string
	held    held
}

func sweepOf(category string, match bool) string { return fmt.Sprintf("%s %t", category, match) }

// CleanableNow is Cleanable without waiting for the folders: those not looked into since then are marked, and will be.
// since is zero for a window that has just opened, and what the last answer said after that.
func (m *Manager) CleanableNow(ctx context.Context, category string, match bool, since int64) (protocol.CleanList, error) {
	if err := m.cleanFor(category); err != nil {
		return protocol.CleanList{Items: []protocol.CleanItem{}, Records: []protocol.CleanRecord{}}, err
	}
	c, _ := m.opt.Bosses.Get(category)
	match = match || moreRules(c).Match
	all := m.judgeEach(category, func(id string) (judged, error) { return m.standing(ctx, id) })
	since, checking := m.sweepFor(sweepOf(category, match), all, match, since)
	// Their sizes are measured once that is through.
	over, cancel := context.WithCancel(ctx)
	cancel()
	out, err := m.cleanList(ctx, over, category, c, all, checking)
	out.Since = since
	return out, err
}

// sweepFor fills in what was found in the folders of all, has the others looked into and says which those are.
func (m *Manager) sweepFor(of string, all []judged, match bool, since int64) (int64, map[string]bool) {
	s := &m.sweeps
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	// The clock may have been set back.
	if since <= 0 || since > now {
		since = now
		for _, w := range s.under {
			if w.of == of {
				since = min(since, w.at)
			}
		}
	}
	checking := map[string]bool{}
	listed := map[string]bool{}
	var todo []protocol.Task
	for i := range all {
		j := &all[i]
		if j.busy != "" || j.t.WorktreeOf == "" {
			continue
		}
		key := j.t.ID + " " + of
		listed[key] = true
		if f, ok := s.found[key]; ok && f.at >= since && f.seq == j.t.LastSeq {
			j.busy, j.held = f.busy, f.held
			continue
		}
		checking[j.t.ID] = true
		if w := s.under[key]; w == nil || w.at < since {
			todo = append(todo, j.t)
		}
	}
	for key, f := range s.found {
		if f.of == of && !listed[key] {
			delete(s.found, key)
		}
	}
	if len(todo) == 0 || m.cloneCtx.Err() != nil {
		return since, checking
	}
	if s.under == nil {
		s.found, s.under = map[string]swept{}, map[string]*sweep{}
	}
	w := &sweep{at: now, of: of, n: &gitNotes{}}
	for _, t := range todo {
		s.under[t.ID+" "+of] = w
	}
	m.cloneWG.Go(func() { m.sweep(m.cloneCtx, w, todo, match) })
	return since, checking
}

func (m *Manager) sweep(ctx context.Context, w *sweep, todo []protocol.Task, match bool) {
	s := &m.sweeps
	eachOf(len(todo), lookWorkers, func(i int) {
		t := todo[i]
		key := t.ID + " " + w.of
		if !s.gate.enter(ctx, m.beside(lookWorkers, lookWorkersBeside)) {
			return
		}
		defer s.gate.leave()
		s.mu.Lock()
		still := s.under[key] == w
		s.mu.Unlock()
		if !still {
			return // a later one has it
		}
		f := swept{at: w.at, seq: t.LastSeq, of: w.of}
		var err error
		if f.busy, err = m.blockedBy(ctx, w.n, t); err == nil && f.busy == "" {
			f.held = m.lookInto(ctx, t, match, w.n)
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("task %s: see whether it can be cleaned: %v", t.ID, err)
			f.busy = cannotTell
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.under[key] == w {
			s.found[key] = f
			delete(s.under, key)
		}
	})
	for _, t := range todo {
		if ctx.Err() == nil && !missing(t.Workdir) {
			m.sizeOf(t)
		}
	}
}

// forgetSweep has the folder of a task looked into anew, whatever was found there or is about to be.
func (m *Manager) forgetSweep(id string) {
	s := &m.sweeps
	s.mu.Lock()
	defer s.mu.Unlock()
	is := func(key string) bool { return strings.HasPrefix(key, id+" ") }
	for key := range s.found {
		if is(key) {
			delete(s.found, key)
		}
	}
	for key := range s.under {
		if is(key) {
			delete(s.under, key)
		}
	}
}

// judgeEach has judge look at all that is done of a category, the latest first.
func (m *Manager) judgeEach(category string, judge func(id string) (judged, error)) []judged {
	ids := m.workDone(category)
	out := make([]judged, len(ids))
	eachOf(len(ids), lookWorkers, func(i int) {
		var err error
		if out[i], err = judge(ids[i]); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("task %s: see whether it can be cleaned: %v", ids[i], err)
			out[i].busy = cannotTell
		}
	})
	out = slices.DeleteFunc(out, func(j judged) bool { return j.t.ID == "" })
	slices.SortFunc(out, func(a, b judged) int { return b.finished.Compare(a.finished) })
	return out
}
