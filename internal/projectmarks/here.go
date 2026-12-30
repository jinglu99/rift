package projectmarks

import (
	"maps"
	"strings"

	"rift/internal/protocol"
)

// none is what a field says of a project the user has set nothing for.
func none(field string) string {
	if field == protocol.MarkMuted || strings.HasPrefix(field, protocol.MarkAlso) {
		return "0"
	}
	return ""
}

// Take notes what the device has of the project at path, by field: what differs from when it was looked at last the user
// changed here since, and all devices go by it from now on. What it had before it was ever looked at counts only where
// nobody has said anything yet, and what it had as another project for nothing: an agent can give a folder another
// address, which must not say anything of the project that has it. fresh are the fields that is not from the user for.
func (s *Store) Take(path, project string, has map[string]string) (fresh map[string]bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, met := s.here[path]
	moved := met && h.Project != project
	met = met && !moved
	fresh = map[string]bool{}
	save, news := s.own(), false
	had := maps.Clone(h.Had)
	for f, text := range has {
		before, known := had[f]
		if met && !known && strings.HasPrefix(f, protocol.MarkAlso) {
			// Its boss is new.
			before, known = none(f), true
		}
		fresh[f] = !met || !known
		if fresh[f] && (moved || text == none(f)) || !fresh[f] && text == before {
			continue
		}
		said, err := s.say(project, f, text, fresh[f])
		if err != nil {
			return fresh, err
		}
		news = news || said
		if !fresh[f] {
			had[f], save = text, true
		}
	}
	if !news && !save {
		return fresh, nil
	}
	if met {
		h.Had = had
		s.here[path] = h
	}
	if err := s.save(); err != nil {
		return fresh, err
	}
	if news {
		s.nudge()
	}
	return fresh, nil
}

// Keeps is whether the device goes on without what was said of a field.
func (s *Store) Keeps(path, project, field, said string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.here[path]
	return said != "" && h.Project == project && h.Kept[field] == said
}

// Done notes what the device has now that it follows what was said, but for what it keeps to itself.
func (s *Store) Done(path, project string, has, keeps map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.here[path]
	if ok && h.Project == project && maps.Equal(h.Had, has) && maps.Equal(h.Kept, keeps) {
		return nil
	}
	s.here[path] = Here{Project: project, Had: maps.Clone(has), Kept: maps.Clone(keeps)}
	return s.save()
}

// Gone forgets the places that are no projects any more, all but there.
func (s *Store) Gone(there func(path string) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.here)
	maps.DeleteFunc(s.here, func(path string, _ Here) bool { return !there(path) })
	if len(s.here) == n {
		return nil
	}
	return s.save()
}

// Found is what the project at path on another device goes by, "" when that device says it is none; ok is false while it
// has not said.
func (s *Store) Found(device, path string) (project string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	project, ok = s.found[id(device, path)]
	return project, ok
}
