package memory

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
)

const (
	syncTimeout = 20 * time.Second
	retryEvery  = time.Minute
	// lookAgain is how often devices compare when neither has told the other of a change.
	lookAgain = 10 * time.Minute
	// maxBatch bounds the text in one message, in bytes; what does not fit goes in the next.
	maxBatch = 1 << 20
	// maxRounds is more than the fullest scope needs.
	maxRounds   = 64
	maxDevices  = 200
	maxChanges  = 1 << 40
	maxDeviceID = 100
	// MaxSyncBody bounds what is read of one message: the marks of many deleted memories come on top of a batch.
	MaxSyncBody = 16 << 20
)

var (
	memoryIDs = regexp.MustCompile(`^m_[0-9a-f]{18}$`)

	errNotShared = &Error{http.StatusForbidden, "这两台设备之间没有共享这份记忆"}
	errTooOld    = errors.New("its Rift does not share memories yet")
	errNoAnswer  = errors.New("no answer")
)

// meeting is how it went the last time this device talked to another about a scope.
type meeting struct {
	rev     int64 // the local changes it covered
	at      time.Time
	settled bool // neither lacked anything afterwards
	keeps   bool // the other stays, and said that it has everything
	tooOld  bool
	held    bool   // no text may go between the two now
	stood   string // how this device stood to the scope then
	away    bool   // the other was offline when last looked for
	silent  bool   // it was online and did not answer
	// apart is set while the other has memories of its own that the user has not agreed to mix.
	apart *protocol.MemorySyncReply
}

func meetingKey(scope, device string) string { return device + " " + scope }

// touched notes a change to scope that other devices may want. Caller holds s.mu.
func (s *Service) touched(scope string) {
	if s.revs == nil {
		s.revs = map[string]int64{}
	}
	s.revs[scope]++
	if s.Nudge != nil {
		go s.Nudge()
	}
}

// newer is which of two entries for one device holds.
func newer(a, b protocol.MemoryMember) protocol.MemoryMember {
	switch {
	case a.N != b.N:
		if b.N > a.N {
			return b
		}
		return a
	case a.In != b.In:
		if a.In {
			return b
		}
		return a
	case b.KeyHash < a.KeyHash:
		a.KeyHash = b.KeyHash
	}
	a.Gone = a.Gone || b.Gone
	return a
}

func (sh share) list() []protocol.MemoryMember {
	out := make([]protocol.MemoryMember, 0, len(sh.members))
	for _, id := range slices.Sorted(maps.Keys(sh.members)) {
		out = append(out, sh.members[id].MemoryMember)
	}
	return out
}

// join adds what another device says about who shares a scope; changed is false when that is nothing new.
func (sh share) join(group string, list []protocol.MemoryMember) (next share, changed bool) {
	next = share{sh.group, maps.Clone(sh.members)}
	if next.members == nil {
		next.members = map[string]member{}
	}
	if next.group == "" || group != "" && group < next.group {
		next.group = group
	}
	for _, m := range list {
		// That is noted by itself, by whoever may say so.
		m.Picked = false
		if m.DeviceID == "" || m.KeyHash == "" || m.N < 1 || m.N > maxChanges || len(m.DeviceID) > maxDeviceID {
			continue
		}
		old, ok := next.members[m.DeviceID]
		if !ok && len(next.members) >= maxDevices {
			continue
		}
		if ok {
			now := newer(old.MemoryMember, m)
			// The user agreed to what the device had then, not to what it brings when it comes again.
			if now.N != old.N || now.In != old.In {
				old.agreed = ""
			}
			old.MemoryMember = now
		} else {
			old.MemoryMember = m
		}
		next.members[m.DeviceID] = old
	}
	return next, next.group != sh.group || !maps.Equal(next.members, sh.members)
}

// active is whether device takes part: not one that was never picked, or left and dropped everything. Such a share is
// kept only to tell others about it.
func (sh share) active(device string) bool {
	m, ok := sh.members[device]
	return ok && !(m.Gone && !m.In)
}

// alone is whether device is the only one in.
func (sh share) alone(device string) bool {
	for id, m := range sh.members {
		if m.In != (id == device) {
			return false
		}
	}
	return true
}

// says is what list has for device, and whether that puts it in for sh as well.
func (sh share) says(list []protocol.MemoryMember, device string) (m protocol.MemoryMember, ok, puts bool) {
	i := slices.IndexFunc(list, func(o protocol.MemoryMember) bool { return o.DeviceID == device })
	if i < 0 {
		return m, false, false
	}
	m = list[i]
	if known, listed := sh.members[device]; listed {
		return m, true, newer(known.MemoryMember, m).In
	}
	return m, true, m.In
}

func in(list []protocol.MemoryMember, device string) bool {
	return slices.ContainsFunc(list, func(m protocol.MemoryMember) bool { return m.DeviceID == device && m.In })
}

func marks(all map[string]protocol.Memory) []protocol.MemoryMark {
	out := make([]protocol.MemoryMark, 0, len(all))
	for _, id := range slices.Sorted(maps.Keys(all)) {
		m := all[id]
		out = append(out, protocol.MemoryMark{ID: id, Clock: m.Clock, N: m.N, By: m.By, Deleted: m.Deleted})
	}
	return out
}

// toDrop are the ids of memories here that another device says were deleted, by someone who had seen what is here.
func toDrop(all map[string]protocol.Memory, have []protocol.MemoryMark) (out []string) {
	for _, h := range have {
		if m, ok := all[h.ID]; ok && h.Deleted && !m.Deleted && Compare(m.Clock, h.Clock) == Before {
			out = append(out, h.ID)
		}
	}
	return out
}

// noText leaves only what says that something was deleted.
func noText(ms []protocol.Memory) []protocol.Memory {
	return slices.DeleteFunc(slices.Clone(ms), func(m protocol.Memory) bool { return !m.Deleted })
}

// gone are the ids of all that are deleted.
func gone(all map[string]protocol.Memory, ids []string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !all[id].Deleted })
}

// differ compares what is here with the marks of another device: lacks are the ids whose text it has and this device
// does not, gives those it lacks. Text written apart goes both ways, so that each side keeps the one that loses.
func differ(all map[string]protocol.Memory, have []protocol.MemoryMark) (lacks, gives []string) {
	seen := map[string]bool{}
	for _, h := range have {
		seen[h.ID] = true
		m, ok := all[h.ID]
		if !ok {
			lacks = append(lacks, h.ID)
			continue
		}
		switch Compare(m.Clock, h.Clock) {
		case Before:
			lacks = append(lacks, h.ID)
		case After:
			gives = append(gives, h.ID)
		case Same:
			if m.N == h.N && m.By == h.By {
				continue
			}
			fallthrough
		case Apart:
			lacks, gives = append(lacks, h.ID), append(gives, h.ID)
		}
	}
	for id := range all {
		if !seen[id] {
			gives = append(gives, id)
		}
	}
	return lacks, gives
}

// batch takes as many of ids as one message may hold.
func batch(all map[string]protocol.Memory, ids []string) (out []protocol.Memory, more bool) {
	size := 0
	for _, id := range ids {
		m, ok := all[id]
		if !ok {
			continue
		}
		n := len(m.Title) + len(m.Summary) + len(m.Body) + 1000
		if len(out) > 0 && size+n > maxBatch {
			return out, true
		}
		out, size = append(out, m), size+n
	}
	return out, false
}

// sound is whether a memory from another device is one this device could have made.
func sound(m protocol.Memory, scope string) bool {
	if m.Scope != scope || !memoryIDs.MatchString(m.ID) || len(m.Clock) > maxDevices || len(m.By) > maxDeviceID {
		return false
	}
	sum := int64(0)
	for d, n := range m.Clock {
		if d == "" || len(d) > maxDeviceID || n < 1 || n > maxChanges {
			return false
		}
		sum += n
	}
	if m.N < 1 || m.N > sum {
		return false
	}
	if m.Deleted {
		return m.Title+m.Summary+m.Body == ""
	}
	return Validate(m) == nil
}

// take merges memories from another device into scope; stored says whether anything here changed. Caller holds s.mu.
func (s *Service) take(ctx context.Context, scope string, ms []protocol.Memory) (stored bool, err error) {
	for _, m := range ms {
		if !sound(m, scope) {
			continue
		}
		m.Conflict = false
		m.TaskTitle, m.UpdatedAt = cut(oneLine(m.TaskTitle), maxSummary), cut(m.UpdatedAt, len(timeFormat))
		old, err := s.Store.Get(ctx, m.ID)
		if errors.Is(err, ErrNotFound) {
			if err := s.Store.Put(ctx, m, nil, false); err != nil {
				return stored, err
			}
			stored = true
			continue
		}
		if err != nil {
			return stored, err
		}
		if old.Scope != scope {
			continue
		}
		order := Compare(old.Clock, m.Clock)
		if order == After || order == Same && old.N == m.N && old.By == m.By {
			continue
		}
		kept, prev := m, &old
		if order != Before {
			kept, prev = Merge(old, m)
		}
		if err := s.Store.Put(ctx, kept, prev, order != Before); err != nil {
			return stored, err
		}
		stored = true
	}
	return stored, nil
}

// adopt stores what another device says about who shares scope. Caller holds s.mu.
func (s *Service) adopt(ctx context.Context, scope string, sh share, group string, list []protocol.MemoryMember) (share, error) {
	next, changed := sh.join(group, list)
	self := s.Self()
	// One that takes no part has nothing to hand over: what it has of the scope is its own.
	if m, ok := next.members[self]; ok && !m.In && !m.Gone && !sh.active(self) {
		m.Gone = true
		next.members[self] = m
		changed = m != sh.members[self] || next.group != sh.group
	}
	// Several can leave at once, each counting on another. The last to notice stays, or what only it has would be lost.
	if m := next.members[self]; !m.In && !m.Gone && !slices.ContainsFunc(next.list(), func(o protocol.MemoryMember) bool { return o.In }) {
		m.In, m.N = true, m.N+1
		next.members[self], changed = m, true
	}
	if !changed {
		return sh, nil
	}
	if err := s.Store.PutShare(ctx, scope, next); err != nil {
		return sh, err
	}
	s.places().keepPicks(scope, func(id string) bool { return next.members[id].In })
	s.touched(scope)
	return next, nil
}

// Receive answers another of the account's computers or servers, which proved to have the key fromKey.
func (s *Service) Receive(ctx context.Context, from, fromKey string, req protocol.MemorySync) (protocol.MemorySyncReply, error) {
	r, err := s.receive(ctx, from, fromKey, req)
	if err == nil && s.Stand != nil && !r.Held && req.Stand != nil && bound(req.Scope) {
		s.mu.Lock()
		defer s.mu.Unlock()
		st := s.stand(ctx, req.Scope)
		r.Stand = &st
	}
	return r, err
}

func (s *Service) receive(ctx context.Context, from, fromKey string, req protocol.MemorySync) (protocol.MemorySyncReply, error) {
	var none protocol.MemorySyncReply
	self := s.Self()
	if self == "" || from == "" || fromKey == "" || from == self || !Shareable(req.Scope) || len(req.Scope) > 1000 {
		return none, errNotShared
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.Store.Share(ctx, req.Scope)
	if err != nil {
		return none, err
	}
	known, listed := sh.members[from]
	sender, named, senderIn := sh.says(req.Members, from)
	if !named || sender.KeyHash != fromKey || listed && known.KeyHash != fromKey {
		return none, errNotShared
	}
	me, picked, selfIn := sh.says(req.Members, self)
	if picked && me.KeyHash != s.SelfKey() {
		return none, errNotShared
	}
	s.hear(ctx, req.Scope, from, req.Stand)
	s.notePicks(ctx, req.Scope, from, req.Members)
	w := s.way(ctx, req.Scope, from, req.Stand)
	// One that was taken out still has to hear of it, and to hand over what it has.
	if leaving := listed && !known.In; !leaving && w.none() {
		switch {
		case req.Stand == nil:
			return none, errNotShared
		case listed && sh.active(self):
			return s.dropped(ctx, req)
		}
		return protocol.MemorySyncReply{Held: true}, nil
	}
	// The user took this device off, and no device that shares the scope by itself may undo that.
	if isRepo(req.Scope) && req.Stand != nil && sh.off(self) && req.Group != sh.group && !me.Picked {
		return protocol.MemorySyncReply{Gone: true}, nil
	}
	// It did not answer a moment ago, but is there now: no reason to go on waiting.
	if key := meetingKey(req.Scope, from); s.met[key].silent {
		delete(s.met, key)
	}
	// Picked and taken off again before it ever heard of it.
	if req.Group != sh.group && !listed && !me.In {
		return protocol.MemorySyncReply{Gone: true}, nil
	}
	if !sh.active(self) {
		if req.Group != sh.group {
			// Whatever this device left before has nothing to do with this.
			sh, selfIn = share{}, me.In
		}
		switch {
		case !picked, sh.group == "" && !selfIn:
			return protocol.MemorySyncReply{Gone: true}, nil
		case !selfIn && !req.Probe:
			sh, err = s.adopt(ctx, req.Scope, sh, req.Group, req.Members)
			return protocol.MemorySyncReply{Group: sh.group, Members: s.members(req.Scope, sh)}, err
		}
		return s.consider(ctx, from, sh, req, w)
	}
	switch {
	case listed && !known.In && !me.In && sh.alone(self):
		// Each took the other out, and nobody else is left here to say who was first: both go on by themselves.
		known.Gone = true
		_, err = s.adopt(ctx, req.Scope, sh, sh.group, []protocol.MemoryMember{known.MemoryMember})
		return protocol.MemorySyncReply{Gone: true}, err
	case listed && known.In, req.Group == sh.group && (senderIn || !known.Gone || !sender.In):
		// It shares this, was introduced by one that does, or is on its way out, whether it knows or not.
		if req.Probe {
			return protocol.MemorySyncReply{Group: sh.group, Members: s.members(req.Scope, sh)}, nil
		}
		return s.compare(ctx, from, sh, req, w)
	}
	return s.consider(ctx, from, sh, req, w)
}

// dropped answers a device that no text may go to or come from now, but which shared the scope with this one: what was
// deleted is deleted on both. Caller holds s.mu.
func (s *Service) dropped(ctx context.Context, req protocol.MemorySync) (reply protocol.MemorySyncReply, err error) {
	reply.Held = true
	all, err := s.Store.Everything(ctx, req.Scope)
	if err != nil {
		return reply, err
	}
	stored, err := s.take(ctx, req.Scope, slices.DeleteFunc(noText(req.Memories), func(m protocol.Memory) bool { _, here := all[m.ID]; return !here }))
	if stored {
		s.touched(req.Scope)
	}
	if err == nil && req.Compare {
		reply.Want = toDrop(all, req.Have)
	}
	return reply, err
}

// consider lets a device in that this one shares nothing with so far, once the user has agreed to what that mixes.
// Caller holds s.mu.
func (s *Service) consider(ctx context.Context, from string, sh share, req protocol.MemorySync, w way) (protocol.MemorySyncReply, error) {
	mine, err := s.Store.List(ctx, req.Scope, false)
	if err != nil {
		return protocol.MemorySyncReply{}, err
	}
	// One that shares the scope already brings its other devices, so there is something to agree to even with no memory.
	apart := len(mine) > 0 || sh.active(s.Self())
	// Where the devices follow from the scope, the user has settled that once for all.
	if bound(req.Scope) && s.begun(req.Scope) && req.Stand != nil {
		apart = false
	}
	agreed := slices.Contains(req.Agreed, s.Self())
	for id, m := range sh.members {
		agreed = agreed && (!m.In || slices.Contains(req.Agreed, id) || in(req.Members, id))
	}
	if req.Probe || apart && !agreed {
		return protocol.MemorySyncReply{Group: sh.group, Members: s.members(req.Scope, sh), Unmerged: apart, Count: len(mine)}, nil
	}
	return s.compare(ctx, from, sh, req, w)
}

// compare exchanges with a device that shares the scope, or is leaving it: what that still has to hand over is taken,
// but it gets nothing. Caller holds s.mu.
func (s *Service) compare(ctx context.Context, from string, sh share, req protocol.MemorySync, w way) (reply protocol.MemorySyncReply, err error) {
	if sh, err = s.adopt(ctx, req.Scope, sh, req.Group, req.Members); err != nil {
		return reply, err
	}
	reply.Group, reply.Members = sh.group, s.members(req.Scope, sh)
	// A device on its way out has nothing to ask of others, nor should they count on it.
	if !sh.members[s.Self()].In {
		return reply, nil
	}
	if !sh.members[from].In {
		// What it hands over is taken by one that is to have it, whether or not the other still is.
		mine := s.stand(ctx, req.Scope)
		w = way{in: (mine.Has || !s.begun(req.Scope)) && s.allowed(req.Scope, mine, s.Self())}
	}
	if !w.in {
		req.Memories = noText(req.Memories)
	}
	stored, err := s.take(ctx, req.Scope, req.Memories)
	if stored {
		s.touched(req.Scope)
	}
	if err != nil || !req.Compare {
		return reply, err
	}
	all, err := s.Store.Everything(ctx, req.Scope)
	if err != nil {
		return reply, err
	}
	lacks, gives := differ(all, req.Have)
	if !w.in {
		lacks = toDrop(all, req.Have)
	}
	if !w.out {
		gives = gone(all, gives)
	}
	if reply.Want, err = s.notElsewhere(ctx, req.Scope, lacks); err != nil {
		return reply, err
	}
	reply.Keeps = w.in
	if sh.members[from].In {
		reply.Memories, reply.More = batch(all, gives)
	}
	return reply, nil
}

// notElsewhere drops ids that this device has in another scope: it would not take them.
func (s *Service) notElsewhere(ctx context.Context, scope string, ids []string) ([]string, error) {
	var out []string
	for _, id := range ids {
		if !memoryIDs.MatchString(id) {
			continue
		}
		m, err := s.Store.Get(ctx, id)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err != nil || m.Scope == scope {
			out = append(out, id)
		}
	}
	return out, nil
}

// post sends one message to a device, only to the key it was picked with.
func (s *Service) post(ctx context.Context, m protocol.MemoryMember, req protocol.MemorySync) (reply protocol.MemorySyncReply, err error) {
	key, err := s.DeviceKey(m.DeviceID)
	if err != nil {
		return reply, err
	}
	if m.KeyHash == "" || key != m.KeyHash {
		return reply, errors.New("its key is not the one it was picked with")
	}
	if s.Stand != nil && bound(req.Scope) {
		s.mu.Lock()
		st := s.stand(ctx, req.Scope)
		req.Members = slices.Clone(req.Members)
		for i, m := range req.Members {
			req.Members[i].Picked = m.In && slices.Contains(s.places().k.Picked[req.Scope], m.DeviceID)
		}
		s.mu.Unlock()
		req.Stand = &st
	}
	return reply, s.ask(ctx, m.DeviceID, "/v1/memory-sync", req, &reply)
}

// keeper is whether a device other than except may still take what this one has as it leaves.
func (s *Service) keeper(scope string, sh share, except string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, m := range sh.members {
		if m.In && id != except && s.met[meetingKey(scope, id)].apart == nil {
			return true
		}
	}
	return false
}

// exchange goes on with a device until neither lacks anything, or something stands in the way.
func (s *Service) exchange(ctx context.Context, scope, device string) (how meeting, err error) {
	self := s.Self()
	for range maxRounds {
		s.mu.Lock()
		sh, err := s.Store.Share(ctx, scope)
		var all map[string]protocol.Memory
		if err == nil {
			all, err = s.Store.Everything(ctx, scope)
		}
		s.mu.Unlock()
		to := sh.members[device]
		if err != nil || to.DeviceID == "" || self == "" {
			return how, err
		}
		s.mu.Lock()
		req := protocol.MemorySync{Scope: scope, Group: sh.group, Members: sh.list(), Agreed: strings.Fields(to.agreed)}
		stand := s.stand(ctx, scope)
		how.stood = s.stood(stand, device)
		mayGet := !bound(scope) || s.allowed(scope, stand, self) && s.allowed(scope, stand, device)
		s.mu.Unlock()
		staying := sh.members[self].In
		// One taken out is only told so; what it still has comes from it.
		if to.In && sh.active(self) {
			req.Compare, req.Have = true, marks(all)
		}
		if to.In && staying && !mayGet {
			// It is told no more than what to drop.
			req.Have = slices.DeleteFunc(req.Have, func(h protocol.MemoryMark) bool { return !h.Deleted })
			if len(req.Have) == 0 {
				how.held, how.settled = true, true
				return how, nil
			}
		}
		r, err := s.post(ctx, to.MemoryMember, req)
		if err != nil {
			return how, err
		}
		s.mu.Lock()
		s.hear(ctx, scope, device, r.Stand)
		w := s.way(ctx, scope, device, r.Stand)
		s.mu.Unlock()
		if r.Held {
			w, r.Group, r.Members, r.Memories = way{}, "", nil, nil
		}
		if r.Unmerged {
			how.apart = &r
			if sh.members[self].In || s.keeper(scope, sh, device) {
				return how, nil
			}
			// It was to keep what this device leaves behind, but would have to mix it with its own, and nobody is left
			// here to agree to that.
			r.Gone = true
		}
		if r.Gone {
			if to.In {
				to.In, to.N = false, to.N+1
			}
			to.Gone = true
			r.Group, r.Members, r.Want, r.Memories = "", []protocol.MemoryMember{to.MemoryMember}, nil, nil
		}
		// Before anything of the other is merged in here, so that it too sees texts written apart.
		if staying && !w.out {
			r.Want = gone(all, r.Want)
		}
		if !w.in {
			r.Memories = noText(r.Memories)
		}
		give, more := batch(all, r.Want)
		if len(give) > 0 {
			req.Compare, req.Have, req.Memories = false, nil, give
			if _, err := s.post(ctx, to.MemoryMember, req); err != nil {
				return how, err
			}
		}
		s.mu.Lock()
		stored := false
		if sh, err = s.Store.Share(ctx, scope); err == nil {
			s.notePicks(ctx, scope, device, r.Members)
			sh, err = s.adopt(ctx, scope, sh, r.Group, r.Members)
		}
		if err == nil && sh.members[self].In && sh.members[device].In {
			if stored, err = s.take(ctx, scope, r.Memories); stored {
				s.touched(scope)
			}
		}
		s.mu.Unlock()
		if err != nil {
			return how, err
		}
		if len(r.Want) == 0 && len(r.Memories) == 0 {
			how.settled, how.keeps, how.held = true, r.Keeps, r.Held
			return how, nil
		}
		if len(give) == 0 && !stored && !more && !r.More {
			// Either it sent the same by itself at that moment, which counts as a change here and has Sync look again, or
			// something about it is not sound.
			return how, nil
		}
	}
	return how, errors.New("there was no end to it")
}

// Sync talks to the devices that share something with this one, where there is something to say. It runs after each
// change and whenever this device saw the others anew; what fails is tried again later.
func (s *Service) Sync(ctx context.Context) {
	self := s.Self()
	if self == "" {
		return
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.tellPlaces(ctx)
	s.follow(ctx)
	shares, err := s.Store.Shares(ctx)
	if err != nil {
		log.Printf("memory: who shares what could not be read: %v", err)
		return
	}
	online := map[string]bool{}
	for id, d := range s.own() {
		online[id] = d.Online
	}
	// down are the devices that did not answer this time: the other scopes do not wait for them as well.
	down := map[string]bool{}
	for _, scope := range slices.Sorted(maps.Keys(shares)) {
		members := shares[scope].members
		if !shares[scope].active(self) {
			continue
		}
		staying := members[self].In
		for _, id := range slices.Sorted(maps.Keys(members)) {
			m := members[id]
			// Whoever is leaving hands over to one that stays; whoever stays reminds the ones leaving.
			if id == self || !m.In && (m.Gone || !staying) || m.In && s.shutOut(ctx, scope, id) || !s.due(ctx, scope, id, online[id] && !down[id]) {
				continue
			}
			down[id] = errors.Is(s.meet(ctx, scope, id), errNoAnswer)
		}
	}
}

// shutOut is whether there is nothing to say to a device about a scope: it may not have it, and would not understand to
// only drop what was deleted.
func (s *Service) shutOut(ctx context.Context, scope, device string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bound(scope) && !s.tells(device) && !s.may(ctx, scope, device)
}

// stood is what a talk with a device went by: once that is another, there is something to say again, as when the other
// was updated or put back to an earlier Rift.
func (s *Service) stood(st protocol.MemoryStand, device string) string {
	return fmt.Sprint(s.tells(device), written(st))
}

// due is whether there is a reason to talk to a device now.
func (s *Service) due(ctx context.Context, scope, device string, online bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := meetingKey(scope, device)
	last, met := s.met[key]
	if !online {
		if met && !last.away {
			last.away = true
			s.met[key] = last
		}
		return false
	}
	wait := retryEvery
	if s.RetryEvery > 0 {
		wait = s.RetryEvery
	}
	if last.settled {
		wait = lookAgain
	}
	return !met || last.away || !last.silent && (last.rev != s.revs[scope] || last.stood != "" && last.stood != s.stood(s.stand(ctx, scope), device)) || time.Since(last.at) >= wait
}

// meet exchanges with a device and notes how it went. If this device was taken out and the other stays and has
// everything now, the scope is dropped here.
func (s *Service) meet(ctx context.Context, scope, device string) error {
	s.mu.Lock()
	rev := s.revs[scope]
	s.mu.Unlock()
	how, err := s.exchange(ctx, scope, device)
	if err != nil && !errors.Is(err, errNoAnswer) && !errors.Is(err, errTooOld) {
		log.Printf("memory: could not sync with %s: %v", device, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.met == nil {
		s.met = map[string]meeting{}
	}
	how.rev, how.at, how.tooOld, how.silent = rev, time.Now(), errors.Is(err, errTooOld), errors.Is(err, errNoAnswer)
	s.met[meetingKey(scope, device)] = how
	// What was written here meanwhile has not been handed over: the next time, then.
	if err != nil || !how.keeps || s.revs[scope] != rev {
		return err
	}
	sh, err := s.Store.Share(ctx, scope)
	if err != nil || sh.members[s.Self()].In || !sh.active(s.Self()) || !sh.members[device].In {
		return err
	}
	if err := s.Store.Wipe(ctx, scope); err != nil {
		return err
	}
	me := sh.members[s.Self()]
	me.Gone = true
	sh.members[me.DeviceID] = me
	if err := s.Store.PutShare(ctx, scope, sh); err != nil {
		return err
	}
	// Should this get lost, the other asks again later and is told then.
	go func() {
		_, _ = s.post(context.WithoutCancel(ctx), sh.members[device].MemoryMember, protocol.MemorySync{Scope: scope, Group: sh.group, Members: sh.list()})
	}()
	return nil
}

// own is the account's other computers and servers: the only ones memories go to.
func (s *Service) own() map[string]protocol.Device {
	out := map[string]protocol.Device{}
	if s.Devices == nil {
		return out
	}
	for _, d := range s.Devices() {
		if d.Mine && d.Info.DeviceID != "" && (d.Kind == protocol.KindComputer || d.Kind == protocol.KindServer) {
			out[d.Info.DeviceID] = d
		}
	}
	return out
}
