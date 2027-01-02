package works

import (
	"slices"

	"rift/internal/protocol"
)

// table is who has which folder now. It is not stored: as riftd starts it is worked out from what each task is at.
type table struct {
	// has are the folders each task has to itself.
	has map[string][]spot
	// waits are the tasks that wait for one, in the order they came.
	waits []waiting
	// shut are the folders nobody may take for now, by their path, each with how many have shut it.
	shut map[string]int
}

// spot is a folder as it is taken.
type spot struct{ work, place, name, real string }

type waiting struct {
	task string
	for_ spot
	by   string
}

// Wait is why a task may not begin: By has Place, or nobody may have it for now when By is empty.
type Wait struct{ WorkID, Place, By string }

func newTable() table { return table{has: map[string][]spot{}, shut: map[string]int{}} }

// needs are the folders task has to have to itself to work in dir, a path with all links followed. Whoever works in a folder
// of a work needs it, also one that is no task of the work; only one of which the work knows that it just looks does not.
// Caller holds s.mu.
func (s *Store) needs(task, dir string) []spot {
	var out []spot
	for _, w := range s.f.Works {
		if !w.Open() {
			continue
		}
		i := slices.IndexFunc(w.Tasks, func(t protocol.WorkTask) bool { return t.TaskID == task })
		for _, p := range w.Places {
			in := p.Changed() && !p.Dropped && p.Real != "" && within(dir, p.Real)
			if i >= 0 {
				in = slices.Contains(w.Tasks[i].Changes, p.ID) || in && len(w.Tasks[i].Changes) > 0
			}
			if in {
				out = append(out, spot{w.ID, p.ID, p.Name, p.Real})
			}
		}
	}
	return out
}

// Needs is whether task needs a folder to itself to work in dir.
func (s *Store) Needs(task, dir string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.needs(task, dir)) > 0
}

// Take has task have what it needs to work in dir, all of it or nothing: until Release nobody else gets any of that. It
// says whom it has to wait for, and keeps its place among those that do. going is that it was let in just before and is still
// starting: what was shut since does not hold it up, as whoever did that waits for it.
func (s *Store) Take(task, dir string, going bool) *Wait {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	need := s.needs(task, dir)
	if n, busy := s.busyAt(task, dir, going); busy {
		return s.wait(task, n, "")
	}
	for _, n := range need {
		if by, taken := s.takenBy(task, n, going); taken {
			return s.wait(task, n, by)
		}
	}
	s.unwait(task)
	if len(need) > 0 {
		s.has[task] = need
	}
	return nil
}

// wait notes that task waits for n, in the place it already has among those that do. Caller holds s.mu.
func (s *Store) wait(task string, n spot, by string) *Wait {
	i := slices.IndexFunc(s.waits, func(w waiting) bool { return w.task == task })
	if i < 0 {
		s.waits = append(s.waits, waiting{})
		i = len(s.waits) - 1
	}
	s.waits[i] = waiting{task, n, by}
	return &Wait{WorkID: n.work, Place: n.name, By: by}
}

// busyAt is whether task is not to begin in dir because a folder there is being made or done away with. That goes by what is
// written down, so that it holds from the moment riftd is back, and for whoever needs the folder to themselves or not: one
// that only looks is no better off in a folder that is gone. Caller holds s.mu.
func (s *Store) busyAt(task, dir string, going bool) (spot, bool) {
	for _, w := range s.f.Works {
		for _, p := range w.Places {
			at := spot{w.ID, p.ID, p.Name, p.Real}
			if p.How != protocol.WorkCopy || p.Real == "" || !w.Open() || !within(dir, p.Real) {
				continue
			}
			if w.Busy() || !going && s.shut[p.Real] > 0 {
				return at, true
			}
		}
		// Its conversation and its tasks are archived with it, wherever they are.
		if w.Closing != nil && task != "" && (w.Talk.DeviceID == "" && w.Talk.TaskID == task || slices.ContainsFunc(w.Tasks, func(t protocol.WorkTask) bool { return t.TaskID == task })) {
			return spot{work: w.ID, name: w.Title}, true
		}
	}
	return spot{}, false
}

// takenBy is who other than task has n, or that nobody may. Caller holds s.mu.
func (s *Store) takenBy(task string, n spot, going bool) (by string, taken bool) {
	for dir := range s.shut {
		if !going && overlap(dir, n.real) {
			return "", true
		}
	}
	for other, has := range s.has {
		if other != task && slices.ContainsFunc(has, func(o spot) bool { return overlap(o.real, n.real) }) {
			return other, true
		}
	}
	return "", false
}

// Adopt has task have what it is at work in already, whoever else does: it is found at it, not about to begin.
func (s *Store) Adopt(task, dir string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if need := s.needs(task, dir); len(need) > 0 {
		s.has[task] = need
	}
}

// Release takes from task what it has, and says whether that was anything.
func (s *Store) Release(task string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, had := s.has[task]
	delete(s.has, task)
	return had
}

// Unwait takes task from those that wait.
func (s *Store) Unwait(task string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unwait(task)
}

func (s *Store) unwait(task string) bool {
	n := len(s.waits)
	s.waits = slices.DeleteFunc(s.waits, func(w waiting) bool { return w.task == task })
	return len(s.waits) < n
}

// Waiting are the tasks that wait, the one that came first at the front.
func (s *Store) Waiting() []string {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.waits))
	for i, w := range s.waits {
		out[i] = w.task
	}
	return out
}

// WaitOf is what task waits for, by who has it now: that may have changed since.
func (s *Store) WaitOf(task string) *Wait {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.waits, func(w waiting) bool { return w.task == task })
	if i < 0 {
		return nil
	}
	w := s.waits[i]
	if by, taken := s.takenBy(task, w.for_, false); taken && by != "" {
		w.by = by
	}
	return &Wait{WorkID: w.for_.work, Place: w.for_.name, By: w.by}
}

// Held is what task has, if anything, and how many wait for it.
func (s *Store) Held(task string) (place Wait, waiting int, ok bool) {
	if s == nil {
		return Wait{}, 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	has := s.has[task]
	if len(has) == 0 {
		return Wait{}, 0, false
	}
	for _, w := range s.waits {
		if slices.ContainsFunc(has, func(o spot) bool { return overlap(o.real, w.for_.real) }) {
			waiting++
		}
	}
	return Wait{WorkID: has[0].work, Place: has[0].name, By: task}, waiting, true
}

// Holder is the task that has a folder now.
func (s *Store) Holder(real string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for task, has := range s.has {
		if slices.ContainsFunc(has, func(o spot) bool { return overlap(o.real, real) }) {
			return task
		}
	}
	return ""
}

// Shut keeps everyone out of folders until they are Opened: what begins there meanwhile waits.
func (s *Store) Shut(reals ...string) { s.setShut(true, reals) }

func (s *Store) Opened(reals ...string) { s.setShut(false, reals) }

func (s *Store) setShut(shut bool, reals []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range reals {
		if shut {
			s.shut[r]++
		} else if s.shut[r]--; s.shut[r] <= 0 {
			delete(s.shut, r)
		}
	}
}

// LetGo keeps that the user has others go before task, which stopped half way.
func (s *Store) LetGo(task string) error { return s.setLetGo(task, true) }

// Began forgets that: it is at it again.
func (s *Store) Began(task string) error { return s.setLetGo(task, false) }

func (s *Store) setLetGo(task string, is bool) error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Contains(s.f.LetGo, task) == is {
		return nil
	}
	next := copyOf(s.f)
	if is {
		next.LetGo = append(next.LetGo, task)
	} else {
		next.LetGo = slices.DeleteFunc(next.LetGo, func(x string) bool { return x == task })
	}
	return s.save(next)
}

func (s *Store) IsLetGo(task string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Contains(s.f.LetGo, task)
}
