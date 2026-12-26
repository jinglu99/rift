package memory

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"

	"rift/internal/protocol"
)

var errChanged = &Error{http.StatusConflict, "这条记忆刚刚又改过，请看过最新内容再操作"}

// What follows is for the user, who may reach every scope on this device.

// List is what is remembered in a scope, or with deleted what was, as it last read, as long as it can be brought back.
func (s *Service) List(ctx context.Context, scope string, deleted bool) ([]protocol.Memory, error) {
	all, err := s.Store.List(ctx, scope, deleted)
	if err != nil {
		return nil, err
	}
	out := []protocol.Memory{}
	for _, m := range all {
		if deleted {
			old, err := s.Store.Versions(ctx, m.ID)
			if err != nil {
				return nil, err
			}
			if len(old) == 0 {
				continue
			}
			last := old[0].Memory
			m.Title, m.Summary, m.Body = last.Title, last.Summary, last.Body
		}
		m.Version = version(m)
		out = append(out, m)
	}
	return out, nil
}

func (s *Service) Scopes(ctx context.Context) ([]string, error) { return s.Store.Scopes(ctx) }

func (s *Service) Versions(ctx context.Context, id string) ([]protocol.MemoryVersion, error) {
	old, err := s.Store.Versions(ctx, id)
	for i := range old {
		old[i].Memory.Version = version(old[i].Memory)
	}
	return old, err
}

// Save adds a memory, or changes the one named by ID, as the user wrote it.
func (s *Service) Save(ctx context.Context, req protocol.SaveMemoryRequest) (protocol.Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var prev *protocol.Memory
	next := protocol.Memory{ID: "m_" + randomID(), Scope: req.Scope}
	if req.ID != "" {
		m, err := s.Store.Get(ctx, req.ID)
		if errors.Is(err, ErrNotFound) || err == nil && m.Deleted {
			return m, errGone
		}
		if err != nil {
			return m, err
		}
		if req.Version != version(m) {
			return m, errChanged
		}
		prev, next = &m, m
	} else {
		if _, category := CategoryOf(req.Scope); !Shareable(req.Scope) && !category && !strings.HasPrefix(req.Scope, folderPrefix) {
			return next, &Error{http.StatusBadRequest, "请选择记到哪里"}
		}
		if err := s.room(ctx, req.Scope); err != nil {
			return next, err
		}
	}
	next.Title, next.Summary, next.Body = oneLine(req.Title), oneLine(req.Summary), strings.TrimSpace(req.Body)
	if err := s.check(next, req.NotASecret); err != nil {
		return next, err
	}
	return s.saved(s.write(ctx, next, prev, Writer{}))
}

func (s *Service) saved(m protocol.Memory, err error) (protocol.Memory, error) {
	m.Version = version(m)
	return m, err
}

func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) || err == nil && m.Deleted {
		return errGone
	}
	if err != nil {
		return err
	}
	_, err = s.erase(ctx, m, Writer{})
	return err
}

// Restore has a memory read again as it did in an old version, also after it was deleted.
func (s *Service) Restore(ctx context.Context, id, want string) (protocol.Memory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.restore(ctx, id, func(v protocol.MemoryVersion) bool { return version(v.Memory) == want })
}

// restore writes the newest old version that fits as the current one. The user has looked, so nothing is in conflict
// any more. Caller holds s.mu.
func (s *Service) restore(ctx context.Context, id string, fits func(protocol.MemoryVersion) bool) (protocol.Memory, error) {
	m, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return m, errGone
	}
	if err != nil {
		return m, err
	}
	old, err := s.Store.Versions(ctx, id)
	if err != nil {
		return m, err
	}
	i := slices.IndexFunc(old, fits)
	if i < 0 {
		return m, &Error{http.StatusNotFound, "这个旧版本已经清理掉了"}
	}
	if m.Deleted {
		if err := s.room(ctx, m.Scope); err != nil {
			return m, err
		}
	}
	next, from := m, old[i].Memory
	next.Title, next.Summary, next.Body, next.Deleted = from.Title, from.Summary, from.Body, false
	if next, err = s.write(ctx, next, &m, Writer{}); err != nil {
		return next, err
	}
	return s.saved(next, s.Store.Settle(ctx, id))
}

// KeepCurrent settles a conflict in favour of how the memory reads now.
func (s *Service) KeepCurrent(ctx context.Context, id string) error {
	return s.Store.Settle(ctx, id)
}

// Undo takes back the change that made version want, unless there has been another since.
func (s *Service) Undo(ctx context.Context, id, want string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.Store.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return errGone
	}
	if err != nil {
		return err
	}
	if version(m) != want {
		return errChanged
	}
	if m.N == 1 {
		_, err = s.erase(ctx, m, Writer{})
		return err
	}
	// The one it was written over, not one that came from elsewhere since.
	_, err = s.restore(ctx, id, func(v protocol.MemoryVersion) bool {
		sum := int64(0)
		for _, n := range v.Memory.Clock {
			sum += n
		}
		return sum == m.N-1 && v.Memory.Clock[m.By] == m.Clock[m.By]-1
	})
	return err
}

// startSharing gives a project that has just got its first memory to the devices the user usually shares with. Where
// one has memories of its own, the settings show it as waiting for the user.
func (s *Service) startSharing(scope string) {
	if s.Usual == nil || !strings.HasPrefix(scope, repoPrefix) {
		return
	}
	self, own := s.Self(), s.own()
	ids := []string{self}
	for _, id := range s.Usual() {
		if _, ok := own[id]; ok && id != self && s.may(scope, id) {
			ids = append(ids, id)
		}
	}
	if self == "" || len(ids) < 2 {
		return
	}
	if _, err := s.setDevices(context.Background(), protocol.SetMemoryDevicesRequest{Scope: scope, DeviceIDs: ids}, false); err != nil {
		log.Printf("memory: a new project is not shared: %v", err)
	}
}
