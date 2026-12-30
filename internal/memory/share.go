package memory

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"rift/internal/protocol"
)

var (
	errLoggedOut = &Error{http.StatusConflict, "这台设备还没有登录，不能和其他设备共享记忆"}
	errFolder    = &Error{http.StatusBadRequest, "这个项目没有 git 仓库地址，认不出别的设备上哪个文件夹是同一个项目，记忆只能留在这台设备上"}
	errNobody    = &Error{http.StatusConflict, "要先有另一台选中的设备在线，把记忆收齐后，才能从这台设备上移除"}
	errCategory  = &Error{http.StatusConflict, "总管的记忆由能干它的活的设备自动共享，请在“设置 → 总管”里选设备"}
	errUnseen    = &Error{http.StatusConflict, "还不知道那台设备上有没有这个项目，等它连上以后再放"}
	errNoProject = &Error{http.StatusConflict, "那台设备上没有这个项目，不能把记忆放过去"}
	errApart     = &Error{http.StatusConflict, "这个项目归哪位总管，两台设备上还不一样，先不能放过去。请在“设置 → 总管”里把它重新归一次"}
	errRaced     = &Error{http.StatusConflict, "刚在另一台设备上改过，请重试"}
	errPaused    = &Error{http.StatusConflict, "项目的记忆还没开始自动共用。先在“设置 → 记忆”里看过会放到哪几台，再开始"}
	errTakenOff  = &Error{http.StatusConflict, "那台是你以前移除的，开始共用以后才能放回去"}
	errAskThere  = &Error{http.StatusConflict, "这个项目换过总管，以前这台设备不能放它的记忆。请在以前就能放的设备上同意"}
	errOldRift   = &Error{http.StatusConflict, "那台设备上的 Rift 是旧版，更新以后才能放过去"}
	errOutside   = &Error{http.StatusConflict, "这个项目的总管限定了设备，选中的设备不在里面，不能把记忆送过去"}
	errLeaving   = &Error{http.StatusConflict, "这份记忆正在从这台设备上移除，完成后才能重新设置"}
)

// Scope is a scope as the settings show it, without its project's name.
func (s *Service) Scope(ctx context.Context, scope string) (protocol.MemoryScopeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The user picks nothing there: the devices follow from the category.
	_, category := CategoryOf(scope)
	v := protocol.MemoryScopeView{Scope: scope, Shareable: Shareable(scope) && !category, Devices: []protocol.MemoryDevice{}, Auto: isRepo(scope) && s.Stand != nil}
	all, err := s.Store.List(ctx, scope, false)
	if err != nil {
		return v, err
	}
	v.Count = len(all)
	titles := map[string]int{}
	for _, m := range all {
		if m.Conflict {
			v.Conflicts++
		}
		titles[strings.ToLower(oneLine(m.Title))]++
	}
	for _, n := range titles {
		if n > 1 {
			v.SameTitles += n
		}
	}
	self := s.Self()
	sh, err := s.Store.Share(ctx, scope)
	if err != nil || self == "" {
		return v, err
	}
	own := s.own()
	here := protocol.MemoryDevice{DeviceID: self, State: protocol.MemoryDeviceSelf}
	if sh.active(self) && !sh.members[self].In {
		here.State = protocol.MemoryDeviceRemoving
	}
	st := s.stand(ctx, scope)
	if v.Auto {
		v.Paused = !s.begun(scope)
		v.Limited = st.Sure && st.Limit.Limited
		if st.Was != nil {
			// Its ids; whoever knows the names puts them in.
			v.WereBosses = st.Was.Whose
		}
		switch {
		case s.left(scope, self, sh):
			here.Why = protocol.MemoryOff
		case st.Sure && !within(st.Limit, self):
			here.Why = protocol.MemoryNotAllowed
		case !st.Has:
			here.Why = protocol.MemoryNoProject
		case !st.Sure:
			here.Why = protocol.MemoryApart
		}
	}
	v.Devices = append(v.Devices, here)
	if v.Auto {
		v.Elsewhere = s.elsewhere(ctx, scope, sh, own)
	}
	if !sh.active(self) {
		return v, nil
	}
	for _, id := range slices.Sorted(maps.Keys(sh.members)) {
		m, last := sh.members[id], s.met[meetingKey(scope, id)]
		d := protocol.MemoryDevice{DeviceID: id, State: protocol.MemoryDeviceWaiting}
		_, mine := own[id]
		switch {
		case m.In && id != self && st.Sure && !within(st.Limit, id):
			d.State, d.Why = protocol.MemoryDeviceOutside, protocol.MemoryNotAllowed
		case id == self || !m.In && (m.Gone || !mine):
			continue
		case !mine:
			d.State = protocol.MemoryDeviceAbsent
		case !m.In:
			d.State = protocol.MemoryDeviceRemoving
		case last.tooOld:
			d.State = protocol.MemoryDeviceOutdated
		case last.apart != nil:
			d = unmerged(id, *last.apart, sh)
		case v.Auto && s.tells(id) && s.begun(scope) && s.why(ctx, scope, id, sh) == protocol.MemoryNoProject:
			d.State, d.Why = protocol.MemoryDeviceOutside, protocol.MemoryNoProject
		case v.Auto && s.tells(id) && isAsk(s.why(ctx, scope, id, sh)):
			d.State, d.Why = protocol.MemoryDeviceOutside, s.why(ctx, scope, id, sh)
		case v.Auto && s.tells(id) && s.begun(scope) && s.why(ctx, scope, id, sh) == protocol.MemoryApart:
			d.Why = protocol.MemoryApart
		case last.settled && last.rev == s.revs[scope]:
			d.State = protocol.MemoryDeviceSynced
		}
		v.Devices = append(v.Devices, d)
	}
	return v, nil
}

// unmerged describes a device whose own memories the user has not agreed to mix with those of sh.
func unmerged(id string, r protocol.MemorySyncReply, sh share) protocol.MemoryDevice {
	d := protocol.MemoryDevice{DeviceID: id, State: protocol.MemoryDeviceUnmerged, Count: r.Count}
	for _, m := range r.Members {
		if m.In && m.DeviceID != id && !sh.members[m.DeviceID].In {
			d.Others = append(d.Others, m.DeviceID)
		}
	}
	return d
}

func isAsk(why protocol.MemoryWhy) bool {
	return why == protocol.MemoryAsk || why == protocol.MemoryAskThere
}

// elsewhere are the user's other devices that do not have a project's memories, with why. Caller holds s.mu.
func (s *Service) elsewhere(ctx context.Context, scope string, sh share, own map[string]protocol.Device) []protocol.MemoryDevice {
	out := []protocol.MemoryDevice{}
	for _, id := range slices.Sorted(maps.Keys(own)) {
		// One on its way out is still among those that have them.
		if m, listed := sh.members[id]; listed && !m.Gone && sh.active(s.Self()) {
			continue
		}
		d := protocol.MemoryDevice{DeviceID: id, State: protocol.MemoryDeviceAbsent, Why: s.why(ctx, scope, id, sh)}
		if d.Why == "" {
			d.State, d.Why = protocol.MemoryDeviceWaiting, protocol.MemorySoon
		}
		out = append(out, d)
	}
	return out
}

// covers is whether the user has agreed knowing of d and of every device it brings.
func covers(agreed []string, d protocol.MemoryDevice) bool {
	return !slices.ContainsFunc(append([]string{d.DeviceID}, d.Others...), func(id string) bool { return !slices.Contains(agreed, id) })
}

// SetDevices makes the picked devices the ones that share a scope. Where one has memories of its own, nothing changes
// until the user has agreed to mix them.
func (s *Service) SetDevices(ctx context.Context, req protocol.SetMemoryDevicesRequest) (protocol.SetMemoryDevicesResponse, error) {
	if _, ok := CategoryOf(req.Scope); ok {
		return protocol.SetMemoryDevicesResponse{}, errCategory
	}
	if isRepo(req.Scope) && s.Stand != nil {
		if err := s.putIn(ctx, req.Scope, req.DeviceIDs); err != nil {
			return protocol.SetMemoryDevicesResponse{}, err
		}
		if len(req.LeaveOut)+len(req.TakeBack) > 0 {
			s.mu.Lock()
			if sh, err := s.Store.Share(ctx, req.Scope); err != nil || slices.ContainsFunc(req.TakeBack, sh.off) {
				s.mu.Unlock()
				return protocol.SetMemoryDevicesResponse{}, cmp.Or(err, error(errTakenOff))
			}
			s.places().leave(req.Scope, req.LeaveOut, true)
			s.places().leave(req.Scope, req.TakeBack, false)
			s.touched(req.Scope)
			s.mu.Unlock()
			v, err := s.Scope(ctx, req.Scope)
			return protocol.SetMemoryDevicesResponse{Scope: v}, err
		}
		return s.changeDevices(ctx, req)
	}
	return s.setDevices(ctx, req, true)
}

// changeDevices adds and takes off devices of a project, whoever else came in by itself meanwhile.
func (s *Service) changeDevices(ctx context.Context, req protocol.SetMemoryDevicesRequest) (resp protocol.SetMemoryDevicesResponse, err error) {
	for range 5 {
		sh, err := s.Store.Share(ctx, req.Scope)
		if err != nil {
			return resp, err
		}
		now := req
		now.DeviceIDs = slices.Clone(req.DeviceIDs)
		for id, m := range sh.members {
			if m.In && !slices.Contains(now.DeviceIDs, id) {
				now.DeviceIDs = append(now.DeviceIDs, id)
			}
		}
		now.DeviceIDs = slices.DeleteFunc(now.DeviceIDs, func(id string) bool { return slices.Contains(req.TakeOff, id) })
		if resp, err = s.setDevices(ctx, now, true); !errors.Is(err, errRaced) {
			return resp, err
		}
	}
	return resp, errRaced
}

// putIn notes the devices the user adds to those of a project, or says why one cannot have its memories.
func (s *Service) putIn(ctx context.Context, scope string, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.Store.Share(ctx, scope)
	if err != nil {
		return err
	}
	self := s.Self()
	var added []string
	for _, id := range ids {
		why := s.why(ctx, scope, id, share{})
		// One that is in may wait for the user too, since the project left it out for a while.
		if id == self || sh.members[id].In && why != protocol.MemoryAsk {
			continue
		}
		if !s.begun(scope) {
			return errPaused
		}
		switch why {
		case protocol.MemoryNotAllowed:
			return errOutside
		case protocol.MemoryUnseen:
			return errUnseen
		case protocol.MemoryNoProject:
			return errNoProject
		case protocol.MemoryApart:
			return errApart
		case protocol.MemoryAskThere:
			return errAskThere
		case protocol.MemoryOld:
			return errOldRift
		}
		added = append(added, id)
	}
	s.places().leave(scope, added, false)
	for _, id := range added {
		s.places().pick(scope, id)
		delete(s.met, meetingKey(scope, id))
	}
	if len(added) > 0 {
		s.touched(scope)
	}
	return nil
}

// setDevices with wait off picks the devices even where the user has something to agree to; that waits, then.
func (s *Service) setDevices(ctx context.Context, req protocol.SetMemoryDevicesRequest, wait bool) (resp protocol.SetMemoryDevicesResponse, err error) {
	self := s.Self()
	switch {
	case self == "":
		return resp, errLoggedOut
	case !Shareable(req.Scope):
		return resp, errFolder
	case len(req.DeviceIDs) == 0:
		return resp, &Error{http.StatusBadRequest, "至少要留一台设备"}
	}
	before, err := s.Store.Share(ctx, req.Scope)
	if err != nil {
		return resp, err
	}
	for _, id := range req.DeviceIDs {
		if id != self && !before.members[id].In && !s.mayNow(ctx, req.Scope, id) {
			return resp, errOutside
		}
	}
	from := before
	if before.active(self) && !before.members[self].In {
		if s.keeperKnown(before) {
			return resp, errLeaving
		}
		// Nobody is left to hand over to, so the user may keep it here: as something new, for the others may yet be back
		// and are none of this device's business any more.
		from = share{}
		own := s.own()
		req.DeviceIDs = slices.DeleteFunc(slices.Clone(req.DeviceIDs), func(id string) bool {
			_, mine := own[id]
			return id != self && !mine
		})
		if len(req.DeviceIDs) == 0 {
			return resp, errLeaving
		}
	}
	next, added, err := s.pick(from, req.DeviceIDs, self)
	if err != nil {
		return resp, err
	}
	for _, id := range s.toAsk(req.Scope, next, added, req.Agreed) {
		r, ok := s.probe(ctx, req.Scope, next, id)
		if !ok {
			continue
		}
		d := unmerged(id, r, next)
		if r.Unmerged && d.Count+len(d.Others) > 0 && !covers(req.Agreed, d) {
			if wait {
				resp.Unmerged = append(resp.Unmerged, d)
			}
			continue
		}
		next.outdo(r.Members)
	}
	if len(req.Agreed) > 0 {
		for id, m := range next.members {
			if slices.Contains(req.Agreed, id) && m.In {
				m.agreed = strings.Join(req.Agreed, " ")
				next.members[id] = m
			}
		}
	}
	if len(resp.Unmerged) == 0 {
		if err := s.change(ctx, req.Scope, before, next); err != nil {
			return resp, err
		}
		if !slices.Contains(req.DeviceIDs, self) {
			if err := s.takeOut(ctx, req.Scope, req.DeviceIDs, self); err != nil {
				return resp, err
			}
		}
	}
	resp.Scope, err = s.Scope(ctx, req.Scope)
	return resp, err
}

func (s *Service) mayNow(ctx context.Context, scope, device string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !bound(scope) || s.may(ctx, scope, device)
}

// pick is sh with the devices of ids in it and all others out; this one stays until the rest have everything.
func (s *Service) pick(sh share, ids []string, self string) (next share, added []string, err error) {
	next = share{sh.group, maps.Clone(sh.members)}
	if !sh.active(self) {
		next = share{"g_" + randomID(), map[string]member{self: {MemoryMember: protocol.MemoryMember{DeviceID: self, KeyHash: s.SelfKey(), In: true, N: 1}}}}
	}
	own := s.own()
	for _, id := range ids {
		m := next.members[id]
		if id == self || m.In {
			continue
		}
		d, ok := own[id]
		if !ok {
			return next, nil, &Error{http.StatusBadRequest, "只能选自己账号里的电脑和服务器设备"}
		}
		key, err := s.DeviceKey(id)
		if err != nil || key == "" {
			return next, nil, &Error{http.StatusConflict, "还不能确认 " + d.Info.Name + " 的身份，等它上线后再选"}
		}
		next.members[id] = member{MemoryMember: protocol.MemoryMember{DeviceID: id, KeyHash: key, In: true, N: m.N + 1}}
		added = append(added, id)
	}
	for id, m := range next.members {
		if m.In && id != self && !slices.Contains(ids, id) {
			m.In, m.Gone, m.agreed, m.N = false, false, "", m.N+1
			next.members[id] = m
		}
	}
	return next, added, nil
}

// keeperKnown is whether a device that stays is among the account's now.
func (s *Service) keeperKnown(sh share) bool {
	own := s.own()
	for id, m := range sh.members {
		if _, mine := own[id]; mine && m.In {
			return true
		}
	}
	return false
}

// toAsk are the devices that may have memories of their own: those just added, and of those found to have some since the
// ones the user has agreed about now. The others go on waiting.
func (s *Service) toAsk(scope string, next share, added, agreed []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := slices.Clone(added)
	for _, id := range slices.Sorted(maps.Keys(next.members)) {
		if m := next.members[id]; m.In && slices.Contains(agreed, id) && !slices.Contains(out, id) && s.met[meetingKey(scope, id)].apart != nil {
			out = append(out, id)
		}
	}
	return out
}

// probe asks a device what mixing would mean; ok is false when it cannot tell now.
func (s *Service) probe(ctx context.Context, scope string, next share, id string) (r protocol.MemorySyncReply, ok bool) {
	r, err := s.post(ctx, next.members[id].MemoryMember, protocol.MemorySync{Scope: scope, Group: next.group, Members: next.list(), Probe: true})
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		if last := s.met[meetingKey(scope, id)].apart; last != nil {
			return *last, true
		}
		return r, false
	}
	return r, true
}

// outdo has the devices picked here count for more than what list says of them: a group may have taken one out once that
// is picked again now.
func (sh share) outdo(list []protocol.MemoryMember) {
	for _, o := range list {
		if m := sh.members[o.DeviceID]; m.In && !o.In && o.N >= m.N && o.N < maxChanges {
			m.N = o.N + 1
			sh.members[o.DeviceID] = m
		}
	}
}

// change stores next, unless who shares the scope became something else since before.
func (s *Service) change(ctx context.Context, scope string, before, next share) error {
	if len(next.members) < 2 && !before.active(s.Self()) || before.group == next.group && maps.Equal(before.members, next.members) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now, err := s.Store.Share(ctx, scope)
	if err != nil {
		return err
	}
	if now.group != before.group || !maps.Equal(now.members, before.members) {
		return errRaced
	}
	if err := s.Store.PutShare(ctx, scope, next); err != nil {
		return err
	}
	for id, m := range next.members {
		if m != before.members[id] {
			delete(s.met, meetingKey(scope, id))
		}
	}
	s.places().keepPicks(scope, func(id string) bool { return next.members[id].In })
	s.touched(scope)
	return nil
}

// takeOut takes this device out, once one of those that stay has everything that is here.
func (s *Service) takeOut(ctx context.Context, scope string, ids []string, self string) error {
	own := s.own()
	keeper := ""
	for _, id := range ids {
		if !own[id].Online {
			continue
		}
		if err := s.meet(ctx, scope, id); err != nil {
			continue
		}
		s.mu.Lock()
		has := s.met[meetingKey(scope, id)].keeps
		s.mu.Unlock()
		if has {
			keeper = id
			break
		}
	}
	if keeper == "" {
		return errNobody
	}
	s.mu.Lock()
	sh, err := s.Store.Share(ctx, scope)
	if m := sh.members[self]; err == nil && m.In {
		m.In, m.N = false, m.N+1
		sh.members[self] = m
		if err = s.Store.PutShare(ctx, scope, sh); err == nil {
			s.touched(scope)
		}
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	// Whatever goes wrong from here is made up for by Sync.
	if err := s.meet(ctx, scope, keeper); err != nil && !errors.Is(err, errNoAnswer) {
		return err
	}
	return nil
}
