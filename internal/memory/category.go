package memory

import (
	"context"
	"log"
	"maps"
	"slices"

	"rift/internal/protocol"
)

// follow has the memories of each category shared by the devices its business may be done on, without the user picking
// them once more (decision 0213). None is taken out here: one that may no longer do it is told nothing more by May.
func (s *Service) follow(ctx context.Context) {
	self := s.Self()
	if self == "" {
		return
	}
	s.followProjects(ctx, self)
	if s.Categories == nil {
		return
	}
	for _, id := range s.Categories() {
		scope := CategoryScope(id)
		if !s.mayNow(ctx, scope, self) {
			continue
		}
		if err := s.shareCategory(ctx, scope, self); err != nil {
			log.Printf("memory: what is known of a category is not shared: %v", err)
		}
	}
}

// followProjects does the same for what is known of each project.
func (s *Service) followProjects(ctx context.Context, self string) {
	if s.Stand == nil {
		return
	}
	scopes, err := s.Store.Scopes(ctx)
	if err != nil {
		log.Printf("memory: what there is could not be read: %v", err)
	}
	for _, scope := range scopes {
		if !isRepo(scope) {
			continue
		}
		if err := s.gather(ctx, scope, self); err != nil {
			log.Printf("memory: what is known of a project is not shared: %v", err)
		}
	}
}

func (s *Service) shareCategory(ctx context.Context, scope, self string) error {
	sh, err := s.Store.Share(ctx, scope)
	if err != nil {
		return err
	}
	want, more := map[string]bool{self: true}, false
	for id, d := range s.own() {
		// One that is off, or whose key is not known yet, comes in once it is there.
		if id == self || sh.members[id].In || !d.Online || !s.takes(ctx, scope, d) {
			continue
		}
		if key, err := s.DeviceKey(id); err == nil && key != "" {
			want[id], more = true, true
		}
	}
	agreed := maps.Clone(want)
	s.mu.Lock()
	for id, m := range sh.members {
		if !m.In {
			continue
		}
		want[id], agreed[id] = true, true
		if apart := s.met[meetingKey(scope, id)].apart; apart != nil && s.may(ctx, scope, id) {
			more = true
			for _, o := range apart.Members {
				agreed[o.DeviceID] = true
			}
		}
	}
	s.mu.Unlock()
	if !more || sh.active(self) && !sh.members[self].In {
		return nil
	}
	_, err = s.setDevices(ctx, protocol.SetMemoryDevicesRequest{Scope: scope, DeviceIDs: slices.Sorted(maps.Keys(want)), Agreed: slices.Sorted(maps.Keys(agreed))}, false)
	return err
}

// takes is whether what is known of a category may go to a device now. One with a Rift from before is taken at this
// device's word.
func (s *Service) takes(ctx context.Context, scope string, d protocol.Device) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Stand != nil && d.Info.SharesMemories {
		return s.fits(ctx, scope, d.Info.DeviceID)
	}
	return s.may(ctx, scope, d.Info.DeviceID)
}
