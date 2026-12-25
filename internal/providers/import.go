package providers

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"rift/internal/protocol"
)

// Import moves the providers kept here while logged out into the account logged in now (decision 0187). Each leaves
// this device's own list only once the account has it, so what a broken-off import left behind can be tried again.
// renamed maps the IDs that had to change.
func (s *Service) Import(ctx context.Context) (renamed map[string]string, err error) {
	a, err := s.signedIn()
	if err != nil {
		return nil, err
	}
	renamed = map[string]string{}
	if s.Local == nil {
		return renamed, nil
	}
	s.importMu.Lock()
	defer s.importMu.Unlock()
	kept, err := s.Local.Providers(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range kept.Providers {
		k, _, err := s.LocalSecrets.Get(p.ID)
		if err != nil {
			return renamed, err
		}
		if !current(k, p) {
			k = Key{}
		}
		// It joins like any new provider; being off here is a choice for one device, which only custom keeps.
		off := Resolve(p, kept.Routes, LocalDeviceID).Mode == protocol.RouteOff
		p.Sharing = protocol.SharingPrivate
		if off {
			p.Sharing = protocol.SharingCustom
		}
		id, err := s.add(ctx, a, p, k)
		if err != nil {
			return renamed, err
		}
		if id != p.ID {
			renamed[p.ID] = id
			if err := s.moveProxy(p.ID, id); err != nil {
				return renamed, err
			}
		}
		if off {
			if err := a.b.PutProviderRoute(ctx, protocol.ProviderDeviceRoute{ProviderID: id, DeviceID: a.self, Mode: protocol.RouteOff}); err != nil {
				return renamed, err
			}
		}
		if err := s.Local.DeleteProvider(ctx, p.ID, p.Revision); err != nil {
			return renamed, err
		}
		if err := s.LocalSecrets.Delete(p.ID); err != nil {
			return renamed, err
		}
	}
	return renamed, nil
}

// add puts p, with its key k, in the account under its own ID, or a new one when a deleted provider holds that.
func (s *Service) add(ctx context.Context, a scope, p protocol.ProviderConfig, k Key) (string, error) {
	p.HomeDeviceID, p.Revision, p.UpdatedAt = a.self, 0, ""
	_, err := s.create(ctx, a, p, k)
	var refused interface{ HTTPStatus() int }
	if !errors.As(err, &refused) || refused.HTTPStatus() != http.StatusConflict {
		return p.ID, err
	}
	resp, synced, err := s.fetch(ctx, a)
	if err != nil {
		return "", err
	}
	if !synced {
		return "", errors.New("the account's providers could not be read")
	}
	at := slices.IndexFunc(resp.Providers, func(q protocol.ProviderConfig) bool { return q.ID == p.ID })
	if at < 0 {
		p.ID = "p_" + randHex(8)
		_, err := s.create(ctx, a, p, k)
		return p.ID, err
	}
	// An earlier import got it there without hearing back; the key goes with it unless the account moved on since.
	if current(k, resp.Providers[at]) {
		return p.ID, a.keys.Set(p.ID, k)
	}
	return p.ID, nil
}

// create stores a new provider and its key; when the server refuses, the key here is what it was.
func (s *Service) create(ctx context.Context, a scope, p protocol.ProviderConfig, k Key) (protocol.ProviderConfig, error) {
	if k.Value == "" {
		return a.b.PutProvider(ctx, p)
	}
	before, _, err := a.keys.Get(p.ID)
	if err != nil {
		return protocol.ProviderConfig{}, err
	}
	// Key first: a provider whose home has no key would be unusable everywhere.
	defer s.markCreating(p.ID)()
	if err := a.keys.Set(p.ID, k); err != nil {
		return protocol.ProviderConfig{}, err
	}
	stored, err := a.b.PutProvider(ctx, p)
	if err != nil {
		return protocol.ProviderConfig{}, errors.Join(err, setKey(a, p.ID, before))
	}
	return stored, nil
}

// markCreating keeps a sync from taking the key of a provider the server does not have yet for a deleted one's.
func (s *Service) markCreating(id string) (done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.creating == nil {
		s.creating = map[string]bool{}
	}
	s.creating[id] = true
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.creating, id)
	}
}
