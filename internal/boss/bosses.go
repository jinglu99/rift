package boss

import (
	"cmp"
	"slices"

	"rift/internal/protocol"
)

// One boss for all of the user's devices (decision 0213): how it works is the same everywhere, and it lives on one of
// them.

const (
	maxBosses = 50
	// maxGone bounds what is remembered of bosses that handed over.
	maxGone = 1000
	maxID   = 100
)

func (s *Store) self() string {
	if s.Self == nil {
		return ""
	}
	return s.Self()
}

func (s *Store) changed() {
	if s.Changed != nil {
		go s.Changed()
	}
}

// join notes a boss from before there was one for all devices as one at work.
func (k *kept) join() {
	id := k.BossTaskID
	k.BossTaskID = ""
	if id != "" && len(k.Living) == 0 && !slices.Contains(k.Gone, id) {
		k.Living = []protocol.BossAt{{TaskID: id, N: 1, Ways: k.Ways}}
	}
	// What the user changed before is worth telling the others.
	if k.B == 0 && (id != "" || written(k.Ways) != written(steady(k.Ways.Name))) {
		k.B = 1
	}
}

// living are the bosses at work, with this device under the name the others know it by.
func (s *Store) living(k kept) []protocol.BossAt {
	out := []protocol.BossAt{}
	for _, b := range k.Living {
		b.DeviceID = cmp.Or(b.DeviceID, s.self())
		b.Ways.Wishes = append([]string{}, b.Ways.Wishes...)
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b protocol.BossAt) int { return cmp.Compare(a.TaskID, b.TaskID) })
	return out
}

// own is where in k.Living the boss on this device is; -1 when it is on another.
func (s *Store) own(k kept) int {
	self := s.self()
	return slices.IndexFunc(k.Living, func(b protocol.BossAt) bool { return b.DeviceID == "" || b.DeviceID == self })
}

func (s *Store) main(k kept) (task, device string) {
	all := s.living(k)
	if len(all) == 0 {
		return "", ""
	}
	if i := s.own(k); i >= 0 {
		return k.Living[i].TaskID, cmp.Or(k.Living[i].DeviceID, s.self())
	}
	return all[0].TaskID, all[0].DeviceID
}

// waysOf is how the boss works as this device sees it: until the user picked one of several, each goes on as it was.
func (s *Store) waysOf(k kept) protocol.BossWays {
	if i := s.own(k); i >= 0 && len(k.Living) > 1 {
		return k.Living[i].Ways
	}
	return k.Ways
}

// setWays says whether there is something to tell the other devices.
func (s *Store) setWays(k *kept, w protocol.BossWays) bool {
	if written(s.waysOf(*k)) == written(w) {
		return false
	}
	if i := s.own(*k); i >= 0 && len(k.Living) > 1 {
		k.Living = slices.Clone(k.Living)
		k.Living[i].Ways, k.Living[i].N = w, k.Living[i].N+1
		return true
	}
	k.Ways, k.B = w, k.B+1
	return true
}

// leave has all bosses but the one of task hand over.
func (s *Store) leave(k *kept, task string) {
	gone, living := slices.Clone(k.Gone), []protocol.BossAt{}
	for _, b := range k.Living {
		if b.TaskID == task {
			living = append(living, b)
		} else if !slices.Contains(gone, b.TaskID) {
			gone = append(gone, b.TaskID)
		}
	}
	slices.Sort(gone)
	k.Gone, k.Living = gone, living
	// What stopped the line of the one before is nothing the next one knows of.
	if s.own(*k) < 0 {
		k.Stopped = nil
	}
}

func (s *Store) keep(k *kept, task string) error {
	i := slices.IndexFunc(k.Living, func(b protocol.BossAt) bool { return b.TaskID == task })
	if i < 0 {
		return &ValidationError{"这个总管已经不在工作了，刷新后再选"}
	}
	if len(k.Living) > 1 {
		k.Ways, k.B = k.Living[i].Ways, k.B+1
	}
	s.leave(k, task)
	// What was before was of another boss.
	k.Before = nil
	return nil
}

func (k *kept) offRule() *protocol.OffRule {
	if k.OffN == 0 {
		return nil
	}
	return &protocol.OffRule{N: k.OffN, On: k.Off}
}

// turnOff has the user do without the boss, or have it back, and says whether that is a change. What limits where its
// work may be done stays.
func (s *Store) turnOff(k *kept, off bool) bool {
	if k.Off == off {
		return false
	}
	if off {
		k.Ways = s.waysOf(*k)
		k.B++
		s.leave(k, "")
		k.Auto.On = false
	}
	// Nobody is there to say what was done meanwhile: the user turns it on again.
	no := false
	_, _ = k.setClean(protocol.CleanChange{On: &no})
	k.Off, k.OffN = off, k.OffN+1
	return true
}

// Lose notes that a boss's conversation is no more, without another having taken over.
func (s *Store) Lose(id, task string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	if i < 0 || !slices.ContainsFunc(s.list[i].Living, func(b protocol.BossAt) bool { return b.TaskID == task }) {
		return nil
	}
	next := slices.Clone(s.list)
	k := &next[i]
	ways := s.waysOf(*k)
	k.Living = slices.DeleteFunc(slices.Clone(k.Living), func(b protocol.BossAt) bool { return b.TaskID == task })
	k.Gone = append(slices.Clone(k.Gone), task)
	slices.Sort(k.Gone)
	if len(k.Living) == 0 {
		s.setWays(k, ways)
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.nudge()
	return nil
}

// HandedOver is whether the boss of task is known to have given its place to another. One this device knows nothing of
// may just not have been told of yet.
func (s *Store) HandedOver(id, task string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.find(id)
	return i >= 0 && slices.Contains(s.list[i].Gone, task)
}

// said is what other devices are told.
func (s *Store) said() protocol.CategorySync {
	out := protocol.CategorySync{Rules: s.rules(), Bosses: []protocol.BossRule{}}
	for _, k := range s.list {
		if k.B > 0 || k.AvatarN > 0 || k.OffN > 0 || k.ReachN > 0 || k.CleanN > 0 || k.MoreN > 0 || k.ModelsN > 0 || k.WorkerModelN > 0 || k.QueueN > 0 || len(k.Living)+len(k.Gone) > 0 {
			out.Bosses = append(out.Bosses, s.bossRule(k))
		}
	}
	slices.SortFunc(out.Bosses, func(a, b protocol.BossRule) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (s *Store) bossRule(k kept) protocol.BossRule {
	w := k.Ways
	w.Wishes = append([]string{}, w.Wishes...)
	w.WorkerMode = cmp.Or(w.WorkerMode, protocol.PermissionAuto)
	return protocol.BossRule{ID: k.ID, N: k.B, Ways: w, Living: s.living(k), Gone: append([]string{}, k.Gone...), Avatar: k.avatarRule(), Off: k.offRule(), Reach: k.reachRule(), Clean: k.cleanRule(), CleanMore: k.moreRule(),
		Models: k.modelsRule(), WorkerModel: k.workerModelRule(), Queue: k.queueRule()}
}

// waysAhead orders two ways of one boss like ahead: the later change first, then what lets it do less.
func waysAhead(n int64, a protocol.BossWays, m int64, b protocol.BossWays) int {
	return cmp.Or(cmp.Compare(m, n), cmp.Compare(slices.Index(freer, a.WorkerMode), slices.Index(freer, b.WorkerMode)), cmp.Compare(a.Hands, b.Hands), cmp.Compare(written(a), written(b)))
}

// meetBoss takes in what another device knows of k's boss and says whether that was news.
func (s *Store) meetBoss(k *kept, r protocol.BossRule) bool {
	was := *k
	mine := s.bossRule(was)
	gone := append(slices.Clone(mine.Gone), r.Gone...)
	slices.Sort(gone)
	gone = slices.Compact(gone)
	living := []protocol.BossAt{}
	for _, b := range append(mine.Living, r.Living...) {
		if slices.Contains(gone, b.TaskID) {
			continue
		}
		i := slices.IndexFunc(living, func(x protocol.BossAt) bool { return x.TaskID == b.TaskID })
		switch {
		case i < 0:
			living = append(living, b)
		case cmp.Or(waysAhead(b.N, b.Ways, living[i].N, living[i].Ways), cmp.Compare(b.DeviceID, living[i].DeviceID)) < 0:
			living[i] = b
		}
	}
	k.Gone, k.Living = gone, living
	if len(was.Living) <= 1 && len(living) > 1 {
		// Each goes on as it was, also as changed since it began.
		if i := s.own(*k); i >= 0 && written(living[i].Ways) != written(mine.Ways) {
			living[i].Ways, living[i].N = mine.Ways, living[i].N+1
		}
	}
	if waysAhead(r.N, r.Ways, mine.N, mine.Ways) < 0 {
		k.Ways, k.B = r.Ways, r.N
	}
	k.meetAvatar(r.Avatar)
	k.meetReach(r.Reach)
	k.meetClean(r.Clean)
	k.meetMore(r.CleanMore)
	k.meetModels(r.Models, r.WorkerModel)
	k.meetQueue(r.Queue)
	if s.own(*k) < 0 {
		k.Stopped = nil
	}
	if r.Off != nil && (r.Off.N > k.OffN || r.Off.N == k.OffN && r.Off.On && !k.Off) {
		k.Off, k.OffN = r.Off.On, r.Off.N
	}
	if k.Off {
		s.leave(k, "")
		k.Auto.On = false
	}
	if written(s.bossRule(*k)) == written(mine) {
		*k = was
		return false
	}
	if written(s.waysOf(*k)) != written(s.waysOf(was)) {
		k.Before = nil
	}
	return true
}

func soundWays(w protocol.BossWays) (protocol.BossWays, bool) {
	quiet := ""
	if w.QuietFrom != "" {
		quiet = w.QuietFrom + "-" + w.QuietTo
	}
	out, err := Apply(protocol.BossWays{Wishes: w.Wishes}, protocol.WaysChange{Name: &w.Name, Style: &w.Style, Talk: &w.Talk, Batch: &w.Batch, Worker: &w.Worker,
		WorkerMode: &w.WorkerMode, Hands: &w.Hands, Quiet: &quiet})
	return out, err == nil && len([]rune(written(w.Wishes))) <= 2*maxWishes
}

// soundBoss is r as this device would have written it, or not at all.
func soundBoss(r protocol.BossRule) (protocol.BossRule, bool) {
	id := func(s string) bool { return s != "" && len(s) <= maxID }
	if !categoryIDs.MatchString(r.ID) || r.N < 0 || r.N > maxN || len(r.Living) > maxBosses || len(r.Gone) > maxGone || slices.ContainsFunc(r.Gone, func(s string) bool { return !id(s) }) {
		return r, false
	}
	if !soundAvatar(r.Avatar) || !soundReach(r.Reach) || !soundClean(r.Clean) || !soundMore(r.CleanMore) || !soundModels(r.Models, r.WorkerModel) || !soundQueue(r.Queue) || r.Off != nil && (r.Off.N < 1 || r.Off.N > maxN) {
		return r, false
	}
	var ok bool
	if r.Ways, ok = soundWays(r.Ways); !ok {
		return r, false
	}
	r.Living = slices.Clone(r.Living)
	for i, b := range r.Living {
		if !id(b.TaskID) || !id(b.DeviceID) || b.N < 0 || b.N > maxN {
			return r, false
		}
		if r.Living[i].Ways, ok = soundWays(b.Ways); !ok {
			return r, false
		}
	}
	return r, true
}
