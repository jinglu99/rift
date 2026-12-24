package memory

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"testing"

	"rift/internal/protocol"
)

type clock = protocol.MemoryClock

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		name string
		a, b clock
		want Order
	}{
		{"both empty", nil, clock{}, Same},
		{"equal", clock{"a": 1, "b": 2}, clock{"b": 2, "a": 1}, Same},
		{"a zero counts as absent", clock{"a": 1, "b": 0}, clock{"a": 1}, Same},
		{"b went on", clock{"a": 1}, clock{"a": 1, "b": 1}, Before},
		{"a went on", clock{"a": 2}, clock{"a": 1}, After},
		{"each went on", clock{"a": 2, "b": 1}, clock{"a": 1, "b": 2}, Apart},
		{"strangers", clock{"a": 1}, clock{"b": 1}, Apart},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMergeKeepsAnEditOverADelete(t *testing.T) {
	first := edit(protocol.Memory{ID: "m"}, "a", "first")
	gone := edit(first, "a", "")
	gone = edit(gone, "a", "") // deleting later, or more often, does not make it win
	edited := edit(first, "b", "edited")
	for _, pair := range [][2]protocol.Memory{{gone, edited}, {edited, gone}} {
		kept, lost := Merge(pair[0], pair[1])
		if kept.Deleted || kept.Body != "edited" {
			t.Errorf("kept %+v, want the edit", kept)
		}
		if lost != nil {
			t.Errorf("a deletion is nothing to look back at, got %+v", lost)
		}
		if Compare(kept.Clock, gone.Clock) != After || Compare(kept.Clock, edited.Clock) != After {
			t.Errorf("clock %v does not cover both sides", kept.Clock)
		}
	}
}

func TestMergeOfTheSameTextIsNoConflict(t *testing.T) {
	first := edit(protocol.Memory{ID: "m"}, "a", "first")
	if _, lost := Merge(edit(first, "a", "same"), edit(first, "b", "same")); lost != nil {
		t.Errorf("lost %+v, want nothing", lost)
	}
}

// edit is what a device writes over the version it holds; an empty text deletes.
func edit(m protocol.Memory, device, text string) protocol.Memory {
	m.Body, m.Deleted = text, text == ""
	return Stamp(m, device)
}

func TestMergeAnyOrder(t *testing.T) {
	devices := []string{"a", "b", "c"}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		held := map[string]protocol.Memory{}
		first := edit(protocol.Memory{ID: "m"}, "a", "start")
		for _, d := range devices {
			held[d] = first
		}
		found := map[string]bool{"start": true} // every text that is current somewhere or was kept as an old version
		written := []string{"start"}
		put := func(d string, in protocol.Memory) {
			before := held[d]
			kept, lost := Merge(before, in)
			if lost != nil {
				found[lost.Body] = true
			}
			if Compare(before.Clock, in.Clock) == Before {
				found[before.Body] = true
			}
			held[d] = kept
		}
		for i := range 40 {
			d := devices[r.IntN(3)]
			switch r.IntN(5) {
			case 0, 1:
				text := fmt.Sprintf("%s%d", d, i)
				found[held[d].Body] = true
				held[d] = edit(held[d], d, text)
				written = append(written, text)
			case 2:
				if r.IntN(3) == 0 && !held[d].Deleted {
					found[held[d].Body] = true
					held[d] = edit(held[d], d, "")
				}
			case 3:
				// Both send before either has merged.
				o := devices[r.IntN(3)]
				mine, theirs := held[d], held[o]
				put(d, theirs)
				put(o, mine)
			default:
				put(d, held[devices[r.IntN(3)]])
			}
		}
		for range 6 {
			for _, x := range devices {
				for _, y := range devices {
					put(x, held[y])
				}
			}
		}
		a := held["a"]
		for _, d := range devices {
			m := held[d]
			if m.Body != a.Body || m.Deleted != a.Deleted || m.N != a.N || m.By != a.By || !maps.Equal(m.Clock, a.Clock) {
				t.Fatalf("seed %d: devices disagree:\na %+v\n%s %+v", seed, a, d, m)
			}
		}
		found[a.Body] = true
		for _, text := range written {
			if !found[text] {
				t.Fatalf("seed %d: %q is neither current nor among the old versions", seed, text)
			}
		}
	}
}
