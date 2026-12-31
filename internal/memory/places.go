package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"rift/internal/protocol"
)

// Which devices have a project's memories (decision 0277): those with the project that its boss may use, but for the
// ones the user took off. Each device judges by itself, and text only goes between two that come to the same.

const maxPlaces = 5000

// kept is what this device notes of that, in a file of its own.
type kept struct {
	// Base is the limit each scope was last under with nothing left to ask: after a project went to a boss that may use
	// more devices, the ones added wait for the user.
	Base map[string]protocol.MemoryLimit `json:"base,omitempty"`
	// Picked are the devices the user had put in all the same.
	Picked map[string][]string `json:"picked,omitempty"`
	// Begun is whether the user has let the memories of projects be shared; until then only what they picked by hand
	// before goes on.
	Begun bool `json:"begun,omitempty"`
	// Out is by scope what MemoryStand.Out is.
	Out map[string]map[string]int64 `json:"out,omitempty"`
}

// Places holds it, in memory only without a path. Service.mu covers it.
type Places struct {
	path string
	k    kept
}

func OpenPlaces(path string) (*Places, error) {
	p := &Places{path: path}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read where memories may go: %w", err)
	}
	if err == nil {
		if err := json.Unmarshal(b, &p.k); err != nil {
			log.Printf("memory: where memories may go is noted anew: %v", err)
			p.k = kept{}
		}
	}
	return p, nil
}

func (p *Places) save() {
	if p.path == "" {
		return
	}
	b, err := json.Marshal(p.k)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(p.path), 0o700)
	}
	if err == nil {
		err = os.WriteFile(p.path+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(p.path+".tmp", p.path)
	}
	if err != nil {
		log.Printf("memory: note where memories may go: %v", err)
	}
}

func (p *Places) forget() error {
	p.k = kept{}
	if p.path == "" {
		return nil
	}
	if err := os.Remove(p.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("forget where memories may go: %w", err)
	}
	return nil
}

func (p *Places) base(scope string, l protocol.MemoryLimit) {
	if was, ok := p.k.Base[scope]; ok && sameLimit(was, l) {
		return
	}
	if p.k.Base == nil {
		p.k.Base = map[string]protocol.MemoryLimit{}
	}
	p.k.Base[scope] = l
	p.save()
}

func (p *Places) pick(scope, device string) {
	if slices.Contains(p.k.Picked[scope], device) {
		return
	}
	if p.k.Picked == nil {
		p.k.Picked = map[string][]string{}
	}
	p.k.Picked[scope] = append(p.k.Picked[scope], device)
	p.save()
}

// keepPicks forgets the picked devices that are not in any more.
func (p *Places) keepPicks(scope string, in func(string) bool) {
	was := p.k.Picked[scope]
	now := slices.DeleteFunc(slices.Clone(was), func(id string) bool { return !in(id) })
	if len(now) == len(was) {
		return
	}
	p.k.Picked[scope] = now
	p.save()
}

// leave notes devices as left out, or no longer.
func (p *Places) leave(scope string, ids []string, out bool) {
	for _, id := range ids {
		n := p.k.Out[scope][id]
		if n%2 == 1 == out {
			continue
		}
		p.heardOut(scope, map[string]int64{id: n + 1})
	}
}

// heardOut takes over what was changed last.
func (p *Places) heardOut(scope string, all map[string]int64) {
	changed := false
	for id, n := range all {
		if n <= p.k.Out[scope][id] || n > maxChanges || len(id) > maxDeviceID || len(p.k.Out[scope]) >= maxDevices {
			continue
		}
		if p.k.Out == nil {
			p.k.Out = map[string]map[string]int64{}
		}
		if p.k.Out[scope] == nil {
			p.k.Out[scope] = map[string]int64{}
		}
		p.k.Out[scope][id], changed = n, true
	}
	if changed {
		p.save()
	}
}

func (p *Places) begin() (news bool) {
	if p.k.Begun {
		return false
	}
	p.k.Begun = true
	p.save()
	return true
}

// begun is whether a scope is shared by the devices that fit without the user picking them. Caller holds s.mu.
func (s *Service) begun(scope string) bool {
	return !isRepo(scope) || s.Stand == nil || s.places().k.Begun
}

// Begin lets the memories of projects be shared, on all of the user's devices: those that are off hear of it later.
func (s *Service) Begin(ctx context.Context) {
	s.mu.Lock()
	news := s.places().begin()
	s.mu.Unlock()
	if news && s.Nudge != nil {
		go s.Nudge()
	}
}

// Begun is whether that is so.
func (s *Service) Begun() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.places().k.Begun
}

func (s *Service) places() *Places {
	if s.Kept == nil {
		s.Kept = &Places{}
	}
	return s.Kept
}

// bound is whether the devices of a scope follow from what it is about; the user picks those of their own.
func bound(scope string) bool { return scope != UserScope }

func isRepo(scope string) bool { return strings.HasPrefix(scope, repoPrefix) }

func sameLimit(a, b protocol.MemoryLimit) bool {
	return slices.Equal(a.Whose, b.Whose) && a.Limited == b.Limited && slices.Equal(a.Devices, b.Devices)
}

func within(l protocol.MemoryLimit, device string) bool {
	return !l.Limited || slices.Contains(l.Devices, device)
}

// wider is whether l allows a device that was does not.
func wider(l, was protocol.MemoryLimit) bool {
	return was.Limited && (!l.Limited || slices.ContainsFunc(l.Devices, func(id string) bool { return !within(was, id) }))
}

// was is the limit that still holds for a scope under l besides that; nil when there is none.
func (s *Service) was(scope string, l protocol.MemoryLimit) *protocol.MemoryLimit {
	b, ok := s.places().k.Base[scope]
	// The user naming more devices for the same boss has said so already.
	if !ok || !isRepo(scope) || slices.Equal(b.Whose, l.Whose) || !wider(l, b) {
		return nil
	}
	return &b
}

// stand is how this device stands to a scope now. Caller holds s.mu.
func (s *Service) stand(ctx context.Context, scope string) protocol.MemoryStand {
	st := protocol.MemoryStand{Has: true, Sure: true}
	if s.Stand == nil || !bound(scope) {
		return st
	}
	st = s.Stand(scope)
	if !st.Sure || !isRepo(scope) {
		return st
	}
	was := s.was(scope, st.Limit)
	if was != nil && s.holds(ctx, scope) {
		st.Was = was
		return st
	}
	if b, ok := s.places().k.Base[scope]; ok && !sameLimit(b, st.Limit) || !ok && s.holds(ctx, scope) {
		s.places().base(scope, st.Limit)
	}
	return st
}

// holds is whether anything of a scope is here that was noted or shared under an earlier limit.
func (s *Service) holds(ctx context.Context, scope string) bool {
	all, _, err := s.Store.Count(ctx, scope, "")
	if err != nil || all > 0 {
		return true
	}
	sh, err := s.Store.Share(ctx, scope)
	return err != nil || sh.active(s.Self())
}

// allowed is whether, by what this device knows, device may have text of scope.
func (s *Service) allowed(scope string, st protocol.MemoryStand, device string) bool {
	if !st.Sure || !within(st.Limit, device) {
		return false
	}
	return st.Was == nil || within(*st.Was, device) || slices.Contains(s.places().k.Picked[scope], device)
}

// may is whether text of scope may be on both this device and another. Caller holds s.mu.
func (s *Service) may(ctx context.Context, scope, device string) bool {
	st := s.stand(ctx, scope)
	return s.allowed(scope, st, s.Self()) && s.allowed(scope, st, device)
}

// way is in which directions text of a scope may go between this device and another.
type way struct{ in, out bool }

func (w way) none() bool { return !w.in && !w.out }

// way is worked out anew for every message: theirs is what the other said with it. Caller holds s.mu.
func (s *Service) way(ctx context.Context, scope, device string, theirs *protocol.MemoryStand) way {
	if !bound(scope) {
		return way{true, true}
	}
	mine := s.stand(ctx, scope)
	if !s.allowed(scope, mine, s.Self()) || !s.allowed(scope, mine, device) {
		return way{}
	}
	if !s.begun(scope) {
		// What the user picked by hand goes on by the rules it went by, and nothing begins.
		sh, err := s.Store.Share(ctx, scope)
		both := err == nil && sh.members[device].In && sh.members[s.Self()].In
		if theirs != nil && (!both || !theirs.Sure) || theirs == nil && s.tells(device) {
			return way{}
		}
		return way{true, true}
	}
	if theirs == nil {
		// A Rift from before cannot say. What the user picked for it by hand goes on until it is updated.
		if s.tells(device) {
			return way{}
		}
		return way{in: mine.Has, out: true}
	}
	if !theirs.Sure || !sameLimit(mine.Limit, theirs.Limit) {
		return way{}
	}
	return way{in: mine.Has, out: theirs.Has}
}

// tells is whether a device says how it stands to a scope.
func (s *Service) tells(device string) bool { return s.own()[device].Info.SharesMemories }

// hear notes how another device stands to a scope. A limit it still waits with holds here too: this device may have
// heard of the scope only after that changed. Caller holds s.mu.
func (s *Service) hear(ctx context.Context, scope, device string, theirs *protocol.MemoryStand) {
	if theirs == nil || !bound(scope) {
		return
	}
	// The rest only goes with all of them.
	was := s.told[device][scope]
	st := *theirs
	st.Off, st.Out, st.Name, st.Count = was.Off, was.Out, was.Name, was.Count
	s.hearAll(ctx, scope, device, &st)
}

func (s *Service) hearAll(ctx context.Context, scope, device string, theirs *protocol.MemoryStand) (news bool) {
	if theirs == nil || !bound(scope) {
		return false
	}
	if s.told == nil {
		s.told = map[string]map[string]protocol.MemoryStand{}
	}
	if s.told[device] == nil {
		s.told[device] = map[string]protocol.MemoryStand{}
	}
	was, ok := s.told[device][scope]
	quiet := func(st protocol.MemoryStand) string {
		// How many there are is no reason to talk of the scope again.
		st.Count = 0
		return written(st)
	}
	news = !ok || quiet(was) != quiet(*theirs)
	s.told[device][scope] = *theirs
	s.wait(ctx, scope, theirs)
	if isRepo(scope) {
		s.places().heardOut(scope, theirs.Out)
	}
	return news
}

func (s *Service) wait(ctx context.Context, scope string, theirs *protocol.MemoryStand) {
	if theirs.Was == nil || !theirs.Was.Limited || !isRepo(scope) {
		return
	}
	mine := s.stand(ctx, scope)
	if !mine.Sure || !sameLimit(mine.Limit, theirs.Limit) || slices.Equal(theirs.Was.Whose, mine.Limit.Whose) || !wider(mine.Limit, *theirs.Was) {
		return
	}
	l := *theirs.Was
	if mine.Was != nil {
		l = *mine.Was
		l.Devices = slices.DeleteFunc(slices.Clone(l.Devices), func(id string) bool { return !within(*theirs.Was, id) })
	}
	s.places().base(scope, l)
}

// notePicks takes over what the user picked on a device that has the scope itself: one that waits cannot let itself in.
// Caller holds s.mu.
func (s *Service) notePicks(ctx context.Context, scope, from string, list []protocol.MemoryMember) {
	if !isRepo(scope) || !s.allowed(scope, s.stand(ctx, scope), from) {
		return
	}
	for _, m := range list {
		if m.Picked && m.In {
			s.places().pick(scope, m.DeviceID)
		}
	}
}

// members is who has a scope, as told to other devices. Caller holds s.mu.
func (s *Service) members(scope string, sh share) []protocol.MemoryMember {
	out := sh.list()
	for i, m := range out {
		out[i].Picked = m.In && slices.Contains(s.places().k.Picked[scope], m.DeviceID)
	}
	return out
}

// left is whether the user does not want a scope on a device: taken off it, or left out before it had any of it.
func (s *Service) left(scope, device string, sh share) bool {
	return sh.off(device) || !sh.members[device].In && s.places().k.Out[scope][device]%2 == 1
}

// off is whether the user took this device off a scope.
func (sh share) off(self string) bool {
	m, ok := sh.members[self]
	return ok && !m.In
}

func written(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// standings is how this device stands to everything it has something of, or the project of.
func (s *Service) standings(ctx context.Context) map[string]protocol.MemoryStand {
	out := map[string]protocol.MemoryStand{}
	if s.Stand == nil {
		return out
	}
	scopes, err := s.Store.Scopes(ctx)
	if err != nil {
		log.Printf("memory: what there is could not be read: %v", err)
		return out
	}
	if s.Here != nil {
		scopes = append(scopes, s.Here()...)
	}
	if s.Categories != nil {
		for _, id := range s.Categories() {
			scopes = append(scopes, CategoryScope(id))
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, scope := range scopes {
		if _, done := out[scope]; done || !bound(scope) || !Shareable(scope) || len(out) >= maxPlaces {
			continue
		}
		st := s.stand(ctx, scope)
		if sh, err := s.Store.Share(ctx, scope); err == nil {
			st.Off = s.left(scope, s.Self(), sh)
		}
		if isRepo(scope) {
			st.Out = maps.Clone(s.places().k.Out[scope])
			st.Count, _, _ = s.Store.Count(ctx, scope, "")
		}
		out[scope] = st
	}
	return out
}

type toldPlaces struct {
	said string
	at   time.Time
}

// tellPlaces has the devices that are there say how they stand to each scope, where this one has news or has not asked
// for a while.
func (s *Service) tellPlaces(ctx context.Context) {
	mine := s.standings(ctx)
	if s.Stand == nil {
		return
	}
	s.mu.Lock()
	begun := s.places().k.Begun
	s.mu.Unlock()
	said := written(quietly(mine, begun))
	for id, d := range s.own() {
		s.mu.Lock()
		last := s.toldAt[id]
		s.mu.Unlock()
		if !d.Online || !d.Info.SharesMemories || last.said == said && time.Since(last.at) < lookAgain {
			continue
		}
		var theirs protocol.MemoryPlaces
		if err := s.ask(ctx, id, "/v1/memory-places", protocol.MemoryPlaces{Places: mine, Begun: begun}, &theirs); err != nil {
			if !errors.Is(err, errNoAnswer) {
				log.Printf("memory: %s did not say what it has: %v", id, err)
			}
			continue
		}
		s.mu.Lock()
		if theirs.Begun && s.places().begin() && s.Nudge != nil {
			// The others are to hear of it too.
			go s.Nudge()
		}
		s.heard(ctx, id, theirs.Places)
		if s.toldAt == nil {
			s.toldAt = map[string]toldPlaces{}
		}
		s.toldAt[id] = toldPlaces{said, time.Now()}
		s.mu.Unlock()
	}
}

// quietly leaves out how many memories there are once the user has seen that: it changes all the time.
func quietly(all map[string]protocol.MemoryStand, begun bool) any {
	if !begun {
		return all
	}
	out := map[string]protocol.MemoryStand{}
	for scope, st := range all {
		st.Count = 0
		out[scope] = st
	}
	return []any{begun, out}
}

// heard replaces what a device said before. Caller holds s.mu.
func (s *Service) heard(ctx context.Context, device string, places map[string]protocol.MemoryStand) (news bool) {
	if len(places) > maxPlaces {
		return false
	}
	before := s.told[device]
	for scope := range before {
		if _, ok := places[scope]; !ok {
			delete(before, scope)
			delete(s.met, meetingKey(scope, device))
			news = true
		}
	}
	for scope, st := range places {
		if !Shareable(scope) || len(scope) > 1000 {
			continue
		}
		if s.hearAll(ctx, scope, device, &st) {
			delete(s.met, meetingKey(scope, device))
			news = true
		}
	}
	if s.asked == nil {
		s.asked = map[string]bool{}
	}
	s.asked[device] = true
	return news
}

// ReceivePlaces answers another of the account's computers or servers.
func (s *Service) ReceivePlaces(ctx context.Context, from string, req protocol.MemoryPlaces) (protocol.MemoryPlaces, error) {
	self := s.Self()
	if self == "" || from == "" || from == self || s.Stand == nil {
		return protocol.MemoryPlaces{}, errNotShared
	}
	s.mu.Lock()
	news := req.Begun && s.places().begin()
	if s.heard(ctx, from, req.Places) || news {
		if s.Nudge != nil {
			go s.Nudge()
		}
	}
	begun := s.places().k.Begun
	s.mu.Unlock()
	// Only now: the answer may get there after what this device says by itself of the same news, and must not undo it.
	return protocol.MemoryPlaces{Places: s.standings(ctx), Begun: begun}, nil
}

// ask sends a message to a device over mutual TLS and reads what it says.
func (s *Service) ask(ctx context.Context, device, path string, req, ans any) error {
	var rt http.RoundTripper
	if s.Dial != nil {
		rt = s.Dial()
	}
	if rt == nil {
		return errors.New("not connected")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("https://%s:%d%s", device, protocol.Port, path), bytes.NewReader(body))
	if err != nil {
		return err
	}
	hr.Header.Set("Content-Type", "application/json")
	resp, err := rt.RoundTrip(hr)
	if err != nil {
		return fmt.Errorf("%w: %v", errNoAnswer, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return errTooOld
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("answered %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, MaxSyncBody)).Decode(ans); err != nil {
		return fmt.Errorf("%w: %v", errNoAnswer, err)
	}
	return nil
}

// gather has a project's memories shared by the devices they belong on. It only ever adds: one that does not fit any
// more is told no more text, and one the user took off stays off.
func (s *Service) gather(ctx context.Context, scope, self string) error {
	before, err := s.Store.Share(ctx, scope)
	if err != nil {
		return err
	}
	own := s.own()
	ids := []string{self}
	s.mu.Lock()
	if !s.begun(scope) || s.left(scope, self, before) {
		s.mu.Unlock()
		return nil
	}
	for id, m := range before.members {
		if m.In && id != self {
			ids = append(ids, id)
		}
	}
	was := len(ids)
	for _, id := range slices.Sorted(maps.Keys(own)) {
		if _, listed := before.members[id]; !listed && !s.left(scope, id, before) && own[id].Online && s.fits(ctx, scope, id) {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	if len(ids) == was {
		return nil
	}
	next, _, err := s.pick(before, ids, self)
	if err != nil {
		return err
	}
	return s.change(ctx, scope, before, next)
}

// fits is whether a device that has said how it stands to a scope is to have what is here. Caller holds s.mu.
func (s *Service) fits(ctx context.Context, scope, device string) bool {
	theirs, said := s.told[device][scope]
	if !said || theirs.Off || !s.way(ctx, scope, device, &theirs).out {
		return false
	}
	key, err := s.DeviceKey(device)
	return err == nil && key != ""
}

// why is what keeps a device from having a project's memories; empty when nothing does. Caller holds s.mu.
func (s *Service) why(ctx context.Context, scope, device string, sh share) protocol.MemoryWhy {
	mine := s.stand(ctx, scope)
	theirs, said := s.told[device][scope]
	switch {
	case mine.Sure && !within(mine.Limit, device):
		return protocol.MemoryNotAllowed
	case s.left(scope, device, sh) || said && theirs.Off:
		return protocol.MemoryOff
	case !s.tells(device):
		return protocol.MemoryOld
	case !said && !s.asked[device]:
		return protocol.MemoryUnseen
	case !said || !theirs.Has:
		return protocol.MemoryNoProject
	case !mine.Sure || !theirs.Sure || !sameLimit(mine.Limit, theirs.Limit):
		return protocol.MemoryApart
	case !s.allowed(scope, mine, s.Self()):
		return protocol.MemoryAskThere
	case !s.allowed(scope, mine, device):
		return protocol.MemoryAsk
	case !s.begun(scope):
		return protocol.MemoryPaused
	}
	return ""
}

// Plan is where the memories of every project go once the user lets them be shared, by what the devices said; names are
// left to whoever knows the bosses.
func (s *Service) Plan(ctx context.Context) (protocol.MemoryPlan, error) {
	mine, own, self := s.standings(ctx), s.own(), s.Self()
	s.mu.Lock()
	defer s.mu.Unlock()
	p := protocol.MemoryPlan{Begun: s.places().k.Begun, Projects: []protocol.MemoryPlanProject{}}
	scopes := map[string]bool{}
	note := func(all map[string]protocol.MemoryStand) {
		for scope, st := range all {
			scopes[scope] = scopes[scope] || isRepo(scope) && st.Count > 0
		}
	}
	note(mine)
	for id := range own {
		note(s.told[id])
	}
	for _, scope := range slices.Sorted(maps.Keys(scopes)) {
		if !scopes[scope] {
			continue
		}
		sh, err := s.Store.Share(ctx, scope)
		if err != nil {
			return p, err
		}
		st := s.stand(ctx, scope)
		x := protocol.MemoryPlanProject{Scope: scope, Name: mine[scope].Name, Limited: st.Sure && st.Limit.Limited}
		here := protocol.MemoryPlanDevice{DeviceID: self, Count: mine[scope].Count}
		switch {
		case st.Sure && !within(st.Limit, self):
			here.Why = protocol.MemoryNotAllowed
		case s.left(scope, self, sh):
			here.Why = protocol.MemoryOff
		case !mine[scope].Has:
			here.Why = protocol.MemoryNoProject
		case !st.Sure:
			here.Why = protocol.MemoryApart
		}
		here.Picked = sh.members[self].In && !sh.alone(self)
		x.Devices = append(x.Devices, here)
		for _, id := range slices.Sorted(maps.Keys(own)) {
			theirs := s.told[id][scope]
			d := protocol.MemoryPlanDevice{DeviceID: id, Count: theirs.Count, Why: s.why(ctx, scope, id, sh), Picked: sh.members[id].In}
			if d.Why == protocol.MemoryPaused {
				d.Why = ""
			}
			if x.Name == "" {
				x.Name = theirs.Name
			}
			x.Devices = append(x.Devices, d)
		}
		p.Projects = append(p.Projects, x)
	}
	return p, nil
}
