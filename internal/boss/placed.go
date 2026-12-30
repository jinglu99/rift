package boss

import "slices"

// AnyDevice is more devices than the work of a category can be kept to.
const AnyDevice = maxDevices + 1

// Placed is the category the user put a project of this device in, and those that look after it as well, whether the user
// does without their bosses or not.
func (s *Store) Placed(project string) (category string, also []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.list {
		if slices.Contains(k.Projects, project) {
			category = k.ID
		}
		if slices.Contains(k.Also, project) {
			also = append(also, k.ID)
		}
	}
	return category, also
}

// Place puts a project where the user put it on another device. It is no change made here: there is nothing to undo, and
// what was before each change is told as if the project had always been there, so that undoing another change does not
// take it out again.
func (s *Store) Place(project, category string, also []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if category != "" && s.find(category) < 0 {
		return ErrNotFound
	}
	put := func(list []string, in bool) []string {
		if slices.Contains(list, project) == in {
			return list
		}
		if in {
			return append(slices.Clone(list), project)
		}
		return slices.DeleteFunc(slices.Clone(list), func(p string) bool { return p == project })
	}
	next := slices.Clone(s.list)
	for i := range next {
		k := &next[i]
		main := k.ID == category
		beside := !main && slices.Contains(also, k.ID)
		k.Projects, k.Also = put(k.Projects, main), put(k.Also, beside)
		k.Before = slices.Clone(k.Before)
		for j := range k.Before {
			k.Before[j].Projects, k.Before[j].Also = put(k.Before[j].Projects, main), put(k.Before[j].Also, beside)
		}
	}
	return s.save(next)
}

// Rebase makes the change a client made to a list, from what that was when it read it, to the list as it is now: a project
// another device put there meanwhile stays.
func Rebase(want, was *[]string, now []string) *[]string {
	if want == nil || was == nil {
		return want
	}
	out := []string{}
	for _, p := range now {
		if slices.Contains(*want, p) || !slices.Contains(*was, p) {
			out = append(out, p)
		}
	}
	for _, p := range *want {
		if !slices.Contains(out, p) && !slices.Contains(*was, p) {
			out = append(out, p)
		}
	}
	return &out
}
