package boss

import (
	"slices"

	"rift/internal/protocol"
)

// Whether what waits for room begins by itself (decision 0270). The user's switch goes for all devices, so that it holds
// when the boss moves; what stopped the line by itself is known on the device the boss lives on alone.

func (k *kept) queueRule() *protocol.QueueRule {
	if k.QueueN == 0 {
		return nil
	}
	return &protocol.QueueRule{N: k.QueueN, Off: k.QueueOff}
}

// meetQueue takes the later of two; of two changes made at once, the one that begins less.
func (k *kept) meetQueue(r *protocol.QueueRule) {
	if r == nil || r.N < k.QueueN || r.N == k.QueueN && !r.Off {
		return
	}
	k.QueueOff, k.QueueN = r.Off, r.N
}

func soundQueue(r *protocol.QueueRule) bool { return r == nil || r.N >= 1 && r.N <= maxN }

// Stops are what holds up the line of the category's boss, the user's switch first.
func (s *Store) Stops(id string) []protocol.QueueStop {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return nil
	}
	var out []protocol.QueueStop
	if s.list[i].QueueOff {
		out = append(out, protocol.QueueStop{Why: protocol.StopUser})
	}
	return append(out, s.list[i].Stopped...)
}

// StopQueue holds up the line until SetQueue has it go on; false means that it was held up for that already.
func (s *Store) StopQueue(id string, stop protocol.QueueStop) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return false, ErrNotFound
	}
	if slices.ContainsFunc(s.list[i].Stopped, func(x protocol.QueueStop) bool { return x.Why == stop.Why && x.Agent == stop.Agent }) {
		return false, nil
	}
	next := slices.Clone(s.list)
	next[i].Stopped = append(slices.Clone(next[i].Stopped), stop)
	return true, s.save(next)
}

// SetQueue is the user's word: on also ends whatever else had stopped the line.
func (s *Store) SetQueue(id string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 {
		return ErrNotFound
	}
	next := slices.Clone(s.list)
	if next[i].QueueOff == on {
		next[i].QueueOff, next[i].QueueN = !on, next[i].QueueN+1
		defer s.nudge()
	}
	if on {
		next[i].Stopped = nil
	}
	return s.save(next)
}
