package memory

import (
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
	errCategory  = &Error{http.StatusConflict, "这类事的记忆由能做它的设备自动共享，请在“设置 → 总管”里选设备"}
	errOutside   = &Error{http.StatusConflict, "这个项目属于限定了设备的分类，选中的设备不在里面，不能把记忆送过去"}
	errLeaving   = &Error{http.StatusConflict, "这份记忆正在从这台设备上移除，完成后才能重新设置"}
)

// Scope is a scope as the settings show it, without its project's name.
func (s *Service) Scope(ctx context.Context, scope string) (protocol.MemoryScopeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The user picks nothing there: the devices follow from the category.
	_, category := CategoryOf(scope)
	v := protocol.MemoryScopeView{Scope: scope, Shareable: Shareable(scope) && !category, Devices: []protocol.MemoryDevice{}}
	all, err := s.Store.List(ctx, scope, false)
	if err != nil {
		return v, err
	}
	v.Count = len(all)
	for _, m := range all {
		if m.Conflict {
			v.Conflicts++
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
	v.Devices = append(v.Devices, here)
	if !sh.active(self) {
		return v, nil
	}
	for _, id := range slices.Sorted(maps.Keys(sh.members)) {
		m, last := sh.members[id], s.met[meetingKey(scope, id)]
		d := protocol.MemoryDevice{DeviceID: id, State: protocol.MemoryDeviceWaiting}
		_, mine := own[id]
		switch {
		case m.In && id != self && !s.may(scope, id):
			d.State = protocol.MemoryDeviceOutside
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

// may is whether this device and another may tell each other of scope.
func (s *Service) may(scope, device string) bool {
	return s.May == nil || s.May(scope, device) && s.May(scope, s.Self())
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
	return s.setDevices(ctx, req, true)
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
		if id != self && !before.members[id].In && !s.may(req.Scope, id) {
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
		return &Error{http.StatusConflict, "刚在另一台设备上改过，请重试"}
	}
	if err := s.Store.PutShare(ctx, scope, next); err != nil {
		return err
	}
	for id, m := range next.members {
		if m != before.members[id] {
			delete(s.met, meetingKey(scope, id))
		}
	}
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
