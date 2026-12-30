package projectmarks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// maxMarks bounds what is kept; far more than anyone has projects.
const maxMarks = 5000

var errFull = errors.New("too many settings of projects")

// Here is how far a project on this device and what all devices go by were brought together.
type Here struct {
	Project string `json:"project"`
	// Had is what the device had of each field then: anything else by now was changed here since.
	Had map[string]string `json:"had"`
	// Kept are the words, by Said.ID, that this device does not follow for a field.
	Kept map[string]string `json:"kept,omitempty"`
}

type kept struct {
	// Me is this device among those that say something. It is made anew with the file: numbers begun again under a name
	// others know would be taken for old ones.
	Me    string                 `json:"me"`
	Marks []protocol.ProjectMark `json:"marks"`
	Here  map[string]Here        `json:"here,omitempty"`
	// Found is what projects of other devices go by, as those said, by device and path.
	Found map[string]string `json:"found,omitempty"`
}

// Store holds them in project-marks.json.
type Store struct {
	// Nudge is called after a change other devices are to hear of, and Changed after one that came from them; nil leaves
	// it at that.
	Nudge, Changed func()
	// Self is this device as the others know it, empty while logged out; nil is always that.
	Self func() string

	path string
	mu   sync.Mutex
	me   string
	m    map[string]protocol.ProjectMark
	here map[string]Here
	// found is by device and path.
	found map[string]string
	told  map[string]agreed
	now   func() time.Time
}

func Open(path string) (*Store, error) {
	s := &Store{path: path, now: time.Now}
	s.empty()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the settings of projects: %w", err)
	}
	var k kept
	if err := json.Unmarshal(b, &k); err != nil {
		// The other devices know them, and what this one has itself is kept where it always was.
		log.Printf("the settings of projects are read anew: %v", err)
		return s, nil
	}
	if k.Me != "" {
		s.me = k.Me
	}
	for _, m := range k.Marks {
		if sound(m) {
			s.m[id(m.Project, m.Field)] = m
		}
	}
	if k.Here != nil {
		s.here = k.Here
	}
	if k.Found != nil {
		s.found = k.Found
	}
	return s, nil
}

func (s *Store) empty() {
	var b [8]byte
	_, _ = rand.Read(b[:])
	s.me = hex.EncodeToString(b[:])
	s.m, s.here, s.found, s.told = map[string]protocol.ProjectMark{}, map[string]Here{}, map[string]string{}, nil
}

// Forget starts over with nothing of the account that was.
func (s *Store) Forget() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.empty()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("forget the settings of projects: %w", err)
	}
	return nil
}

func id(project, field string) string { return project + "\n" + field }

func written(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// marks are all of them in one order. Caller holds s.mu.
func (s *Store) marks() []protocol.ProjectMark {
	out := make([]protocol.ProjectMark, 0, len(s.m))
	for _, k := range slices.Sorted(maps.Keys(s.m)) {
		out = append(out, s.m[k])
	}
	return out
}

// save writes everything down. Caller holds s.mu.
func (s *Store) save() error {
	b, err := json.Marshal(kept{Me: s.me, Marks: s.marks(), Here: s.here, Found: s.found})
	if err != nil {
		return fmt.Errorf("encode the settings of projects: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("save the settings of projects: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("save the settings of projects: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("save the settings of projects: %w", err)
	}
	return nil
}

// own gives folders of this device their name among the others once it has one. Caller holds s.mu.
func (s *Store) own() bool {
	self := s.self()
	if self == "" {
		return false
	}
	moved := false
	for k, m := range s.m {
		if path, ok := strings.CutPrefix(m.Project, DirKey("", "")); ok {
			delete(s.m, k)
			m.Project = DirKey(self, path)
			if has, ok := s.m[id(m.Project, m.Field)]; ok {
				m = join(has, m)
			}
			s.m[id(m.Project, m.Field)], moved = m, true
		}
	}
	for path, h := range s.here {
		if rest, ok := strings.CutPrefix(h.Project, DirKey("", "")); ok {
			h.Project = DirKey(self, rest)
			s.here[path], moved = h, true
		}
	}
	return moved
}

func (s *Store) self() string {
	if s.Self == nil {
		return ""
	}
	return s.Self()
}

// say has text count for a setting from now on, over all this device knows. Early leaves that to whoever said something
// since. It reports whether that is news. Caller holds s.mu.
func (s *Store) say(project, field, text string, early bool) (bool, error) {
	if !soundKey(project) || !soundText(field, text) {
		return false, fmt.Errorf("no such setting of a project: %q", field)
	}
	m, ok := s.m[id(project, field)]
	if !ok {
		if len(s.m) >= maxMarks {
			return false, errFull
		}
		m = protocol.ProjectMark{Project: project, Field: field}
	}
	now := saidOf(m)
	if early && (!now.Early && len(now.Texts) > 0 || slices.Contains(now.Texts, text)) || !early && !now.Early && len(now.Texts) == 1 && now.Texts[0] == text {
		return false, nil
	}
	at := s.now().UnixMilli()
	word := protocol.MarkSaid{By: s.me, N: max(m.Seen[s.me]+1, at), At: at, Text: text, Early: early}
	m.Seen = maps.Clone(m.Seen)
	if m.Seen == nil {
		m.Seen = map[string]int64{}
	}
	m.Seen[s.me] = word.N
	if early {
		m.Said = tidy(append(slices.Clone(m.Said), word))
	} else {
		m.Said = []protocol.MarkSaid{word}
	}
	s.m[id(project, field)] = m
	return true, nil
}

// Say records what the user said of a project here just now.
func (s *Store) Say(project, field, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.own()
	if self := s.self(); self != "" {
		if path, ok := strings.CutPrefix(project, DirKey("", "")); ok {
			project = DirKey(self, path)
		}
	}
	news, err := s.say(project, field, text, false)
	if err != nil || !news {
		return err
	}
	if err := s.save(); err != nil {
		return err
	}
	s.nudge()
	return nil
}

// Mute records whether the user wants to hear nothing of projects.
func (s *Store) Mute(req protocol.MuteProjectsRequest) error {
	text := "0"
	if req.Muted {
		text = "1"
	}
	var errs []error
	for _, project := range req.Projects {
		errs = append(errs, s.Say(project, protocol.MarkMuted, text))
	}
	return errors.Join(errs...)
}

// Of is what was said of a setting.
func (s *Store) Of(project, field string) Said {
	s.mu.Lock()
	defer s.mu.Unlock()
	return saidOf(s.m[id(project, field)])
}

// In are the projects in a repository, whichever folder of it they are, that something was said of.
func (s *Store) In(repo string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.marks() {
		if strings.HasPrefix(m.Project, repo) && !slices.Contains(out, m.Project) {
			out = append(out, m.Project)
		}
	}
	return out
}

// Muted is whether the user wants to hear nothing of a project; said is false while they have not said on any device.
func (s *Store) Muted(project string) (muted, said bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := saidOf(s.m[id(project, protocol.MarkMuted)]).Plain(protocol.MarkMuted, "")
	return t == "1", ok
}

// View is what clients go by.
func (s *Store) View() []protocol.ProjectMarkView {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := map[string]int{}
	out := []protocol.ProjectMarkView{}
	for _, m := range s.marks() {
		if m.Field != protocol.MarkMuted && m.Field != protocol.MarkName {
			continue
		}
		said := saidOf(m)
		t, ok := said.Plain(m.Field, "")
		if !ok || said.Early {
			continue
		}
		i, there := at[m.Project]
		if !there {
			i = len(out)
			at[m.Project] = i
			out = append(out, protocol.ProjectMarkView{Project: m.Project})
		}
		for _, n := range m.Seen {
			out[i].Rev += n
		}
		if m.Field == protocol.MarkName {
			out[i].Name = &t
		} else {
			on := t == "1"
			out[i].Muted = &on
		}
	}
	return out
}

func (s *Store) nudge() {
	if s.Nudge != nil {
		go s.Nudge()
	}
}
