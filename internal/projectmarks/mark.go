// Package projectmarks keeps what the user said of a project once for all of their devices: whose it is, its name and
// whether they want to hear of it. Changes made apart from each other are put together the same way everywhere, whatever
// the clocks say (decision 0270).
package projectmarks

import (
	"cmp"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"rift/internal/protocol"
)

const (
	maxKey   = 4300
	maxSaid  = 100
	maxCount = 1 << 53
	maxName  = 40
)

var category = regexp.MustCompile(`^(work|personal|c_[0-9a-f]{12})$`)

// RepoKey is what a project in a repository goes by on every device.
func RepoKey(repo, dir string) string { return "repo:" + repo + "#" + dir }

// DirKey is what a folder goes by that only its place tells.
func DirKey(device, path string) string { return "dir:" + device + ":" + path }

// join puts together what two devices know of one setting: a word stays unless the other device knew it and has another
// by now. It gives the same whichever way and however often devices meet.
func join(a, b protocol.ProjectMark) protocol.ProjectMark {
	out := protocol.ProjectMark{Project: a.Project, Field: a.Field, Seen: maps.Clone(a.Seen)}
	if out.Seen == nil {
		out.Seen = map[string]int64{}
	}
	for by, n := range b.Seen {
		out.Seen[by] = max(out.Seen[by], n)
	}
	keep := func(from, other protocol.ProjectMark) {
		for _, s := range from.Said {
			if !slices.Contains(out.Said, s) && (s.N > other.Seen[s.By] || slices.Contains(other.Said, s)) {
				out.Said = append(out.Said, s)
			}
		}
	}
	keep(a, b)
	keep(b, a)
	out.Said = tidy(out.Said)
	return out
}

func tidy(said []protocol.MarkSaid) []protocol.MarkSaid {
	if slices.ContainsFunc(said, func(s protocol.MarkSaid) bool { return !s.Early }) {
		said = slices.DeleteFunc(said, func(s protocol.MarkSaid) bool { return s.Early })
	}
	slices.SortFunc(said, func(a, b protocol.MarkSaid) int {
		return cmp.Or(cmp.Compare(a.By, b.By), cmp.Compare(a.N, b.N), cmp.Compare(a.Text, b.Text), cmp.Compare(a.At, b.At))
	})
	return said
}

// Said is what there is to choose from for one setting.
type Said struct {
	// Texts are what was said, each once, the latest by the clocks first.
	Texts []string
	// Early means that nobody said anything since devices tell each other.
	Early bool
	// ID tells these words from any others.
	ID string
}

func saidOf(m protocol.ProjectMark) Said {
	all := slices.Clone(m.Said)
	slices.SortFunc(all, func(a, b protocol.MarkSaid) int {
		return cmp.Or(cmp.Compare(b.At, a.At), cmp.Compare(b.N, a.N), cmp.Compare(b.By, a.By))
	})
	out := Said{Early: len(all) > 0 && all[0].Early, ID: written(m.Said)}
	for _, s := range all {
		if !slices.Contains(out.Texts, s.Text) {
			out.Texts = append(out.Texts, s.Text)
		}
	}
	return out
}

// Plain is what counts for a setting that needs no rules of bosses to choose; ok is false while nothing does. mine is
// what the device that asks has.
func (s Said) Plain(field, mine string) (text string, ok bool) {
	switch {
	case len(s.Texts) == 0:
		return "", false
	case strings.HasPrefix(field, protocol.MarkAlso) && slices.Contains(s.Texts, "0"):
		// Said to be both at the same time, the boss sees less.
		return "0", true
	case s.Early && len(s.Texts) > 1 && slices.Contains(s.Texts, mine):
		return mine, true
	case s.Early && len(s.Texts) > 1:
		return "", false
	}
	return s.Texts[0], true
}

// sound is whether another device may have written m.
func sound(m protocol.ProjectMark) bool {
	if !soundKey(m.Project) || len(m.Seen) == 0 || len(m.Seen) > maxSaid || len(m.Said) == 0 || len(m.Said) > maxSaid {
		return false
	}
	for by, n := range m.Seen {
		if by == "" || len(by) > 64 || n < 1 || n > maxCount {
			return false
		}
	}
	for _, s := range m.Said {
		if s.N < 1 || s.N > m.Seen[s.By] || s.At < 0 || s.At > maxCount || !soundText(m.Field, s.Text) {
			return false
		}
	}
	return true
}

func soundKey(key string) bool {
	return len(key) <= maxKey && (strings.HasPrefix(key, "repo:") || strings.HasPrefix(key, "dir:")) && utf8.ValidString(key) &&
		!strings.ContainsFunc(key, func(r rune) bool { return r < ' ' || r == 0x7f })
}

func soundText(field, text string) bool {
	id, also := strings.CutPrefix(field, protocol.MarkAlso)
	switch {
	case field == protocol.MarkName:
		return utf8.RuneCountInString(text) <= maxName && text == strings.TrimSpace(text) && !strings.ContainsFunc(text, func(r rune) bool { return r < ' ' })
	case field == protocol.MarkBoss:
		return text == "" || category.MatchString(text)
	case field == protocol.MarkMuted, also && category.MatchString(id):
		return text == "0" || text == "1"
	}
	return false
}
