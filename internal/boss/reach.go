package boss

import (
	"cmp"
	"maps"
	"slices"

	"rift/internal/protocol"
)

// reachOf is what k keeps of whom its boss may ask, for others to change.
func reachOf(k kept) map[string]protocol.BossReach {
	out := map[string]protocol.BossReach{}
	for id, r := range k.Reach {
		r.Devices = append([]string{}, r.Devices...)
		if r.Models != nil {
			l := *r.Models
			l.Sources = append([]protocol.AllowedSource{}, l.Sources...)
			r.Models = &l
		}
		out[id] = r
	}
	return out
}

func (k *kept) reachRule() *protocol.ReachRule {
	if k.ReachN == 0 {
		return nil
	}
	return &protocol.ReachRule{N: k.ReachN, To: reachOf(*k)}
}

// setReach says how k's boss may ask others for help. Without a question holds for the devices and models the other can
// use now.
func (s *Store) setReach(next []kept, i int, to map[string]protocol.ReachMode) (bool, error) {
	was := written(reachOf(next[i]))
	reach := reachOf(next[i])
	for id, mode := range to {
		j := slices.IndexFunc(next, func(k kept) bool { return k.ID == id })
		if j < 0 || j == i {
			return false, &ValidationError{"没有这个总管"}
		}
		switch mode {
		case protocol.ReachAsk, protocol.ReachNever:
			reach[id] = protocol.BossReach{Mode: mode, Devices: []string{}}
		case protocol.ReachFree:
			reach[id] = protocol.BossReach{Mode: mode, Devices: append([]string{}, next[j].Devices...), Models: modelsOf(next[j])}
		default:
			return false, &ValidationError{"只能是 ask、free 或 never"}
		}
	}
	if written(reach) == was {
		return false, nil
	}
	next[i].Reach, next[i].ReachN = reach, next[i].ReachN+1
	return true, nil
}

var stricter = []protocol.ReachMode{protocol.ReachNever, protocol.ReachAsk, protocol.ReachFree}

// meetReach takes the later of two; of two changes made at once, for each the one that lets it do less.
func (k *kept) meetReach(r *protocol.ReachRule) {
	switch {
	case r == nil || r.N < k.ReachN:
		return
	case r.N > k.ReachN:
		k.Reach, k.ReachN = maps.Clone(r.To), r.N
		return
	}
	out := reachOf(*k)
	for id, theirs := range r.To {
		mine, ok := out[id]
		if !ok || cmp.Or(cmp.Compare(slices.Index(stricter, theirs.Mode), slices.Index(stricter, mine.Mode)), cmp.Compare(written(theirs), written(mine))) < 0 {
			out[id] = theirs
		}
	}
	k.Reach = out
}

func soundReach(r *protocol.ReachRule) bool {
	if r == nil {
		return true
	}
	if r.N < 1 || r.N > maxN || len(r.To) > maxSynced {
		return false
	}
	for id, x := range r.To {
		if !categoryIDs.MatchString(id) || !slices.Contains(stricter, x.Mode) || len(x.Devices) > maxDevices || x.Models != nil && !soundModels(&protocol.ModelLimitRule{N: 1, Limit: *x.Models}, nil) || slices.ContainsFunc(x.Devices, func(d string) bool { return len(d) > maxID }) {
			return false
		}
	}
	return true
}
