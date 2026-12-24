package memory

import (
	"cmp"
	"maps"

	"rift/internal/protocol"
)

// Order is how one version of a memory relates to another.
type Order int

const (
	Same Order = iota
	Before
	After
	Apart // each side has a change the other has not seen
)

func Compare(a, b protocol.MemoryClock) Order {
	aAhead, bAhead := false, false
	for d, n := range a {
		aAhead = aAhead || n > b[d]
	}
	for d, n := range b {
		bAhead = bAhead || n > a[d]
	}
	switch {
	case aAhead && bAhead:
		return Apart
	case aAhead:
		return After
	case bAhead:
		return Before
	}
	return Same
}

// Stamp marks m, changed from the version whose clock it carries, as written by device.
func Stamp(m protocol.Memory, device string) protocol.Memory {
	m.Clock = maps.Clone(m.Clock)
	if m.Clock == nil {
		m.Clock = protocol.MemoryClock{}
	}
	m.Clock[device]++
	m.N, m.By = 0, device
	for _, n := range m.Clock {
		m.N += n
	}
	return m
}

// Merge gives the same result on every device, in whatever order versions arrive. lost is the version written at the
// same time that did not win, nil when there is none worth looking back at.
func Merge(a, b protocol.Memory) (kept protocol.Memory, lost *protocol.Memory) {
	switch Compare(a.Clock, b.Clock) {
	case Before:
		return b, nil
	case After:
		return a, nil
	}
	// Equal clocks can still carry different text: two devices merged the same versions by different routes.
	kept, other := a, b
	if rank(b, a) > 0 {
		kept, other = b, a
	}
	kept.Clock = maps.Clone(a.Clock)
	if kept.Clock == nil {
		kept.Clock = protocol.MemoryClock{}
	}
	for d, n := range b.Clock {
		kept.Clock[d] = max(kept.Clock[d], n)
	}
	if other.Deleted || sameText(kept, other) {
		return kept, nil
	}
	return kept, &other
}

// rank orders versions of one memory: text beats a deletion, then the one whose writer had seen more changes.
func rank(a, b protocol.Memory) int {
	if a.Deleted != b.Deleted {
		if b.Deleted {
			return 1
		}
		return -1
	}
	return cmp.Or(cmp.Compare(a.N, b.N), cmp.Compare(a.By, b.By))
}

func sameText(a, b protocol.Memory) bool {
	return a.Title == b.Title && a.Summary == b.Summary && a.Body == b.Body
}
