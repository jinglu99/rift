package works

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func open(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func place(id, real string, how protocol.WorkHow) Place {
	return Place{WorkPlace: protocol.WorkPlace{ID: id, Name: filepath.Base(real), How: how, Project: real, Dir: real}, Real: real}
}

func TestWorksAreKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "works.json")
	s := open(t, path)
	if err := s.Add(Work{ID: "w_1", Title: "one", Making: true, Places: []Place{place("p1", "/a", protocol.WorkCopy)}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(Work{ID: "w_1"}); err == nil {
		t.Error("the same one twice")
	}
	w, err := s.Change("w_1", 1, func(w *Work) (bool, error) { w.Title = "two"; return true, nil })
	if err != nil || w.Version != 2 {
		t.Fatalf("%+v %v", w, err)
	}
	if _, err := s.Change("w_1", 1, func(*Work) (bool, error) { return true, nil }); !errors.Is(err, ErrMoved) {
		t.Errorf("changed as it was before: %v", err)
	}
	if w, err := s.Change("w_1", 0, func(*Work) (bool, error) { return false, nil }); err != nil || w.Version != 2 {
		t.Errorf("what only riftd notes counts as a change: %+v %v", w, err)
	}
	no := errors.New("no")
	if _, err := s.Change("w_1", 0, func(w *Work) (bool, error) { w.Title = "three"; return true, no }); !errors.Is(err, no) {
		t.Error(err)
	}
	w.Title = "what is handed out is a copy"
	if err := s.LetGo("t_1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLink(Link{TaskID: "t_9", WorkID: "w_9", Title: "far", DeviceID: "d_1"}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", fi.Mode(), err)
	}
	s = open(t, path)
	if got, err := s.Get("w_1"); err != nil || got.Title != "two" || !got.Making || got.Places[0].Real != "/a" {
		t.Errorf("%+v %v", got, err)
	}
	if l, ok := s.TalkOf("t_9"); !ok || l.WorkID != "w_9" || !s.IsLetGo("t_1") {
		t.Errorf("%+v", l)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".works-*")); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

func TestPlacesAreTakenByTheirPath(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "works.json"))
	for _, w := range []Work{
		{ID: "w_1", Places: []Place{place("p1", "/code/app", protocol.WorkCopy), place("p2", "/docs", protocol.WorkDirect), place("p3", "/ref", protocol.WorkLook)},
			Tasks: []protocol.WorkTask{{TaskID: "look"}, {TaskID: "one", Changes: []string{"p1"}}, {TaskID: "elsewhere", Changes: []string{"p2"}}}},
		{ID: "w_2", Places: []Place{place("p1", "/docs/in", protocol.WorkDirect)}},
		{ID: "w_3", ArchivedAt: "2027-01-01T00:00:00Z", Places: []Place{place("p1", "/old", protocol.WorkCopy)}},
	} {
		if err := s.Add(w); err != nil {
			t.Fatal(err)
		}
	}
	free := func(task, dir string) {
		t.Helper()
		if w := s.Take(task, dir, false); w != nil {
			t.Errorf("%s waits for %s in %s", task, w.By, dir)
		}
	}
	waits := func(task, dir, by string) {
		t.Helper()
		if w := s.Take(task, dir, false); w == nil || w.By != by {
			t.Errorf("%s in %s: %+v, want it to wait for %s", task, dir, w, by)
		}
	}
	free("one", "/code/app")
	free("one", "/code/app")
	waits("two", "/code/app/sub", "one")
	free("look", "/code/app")
	free("other", "/code/application")
	free("other", "/ref")
	free("other", "/old")
	// A folder in another that is taken is taken, whichever work it is of, and the other way round.
	free("deep", "/docs/in/side")
	waits("wide", "/docs", "deep")
	waits("elsewhere", "/somewhere", "deep")
	if got := s.Waiting(); !slices.Equal(got, []string{"two", "wide", "elsewhere"}) {
		t.Errorf("%v", got)
	}
	if at, n, ok := s.Held("deep"); !ok || n != 2 || at.WorkID == "" {
		t.Errorf("%+v %d", at, n)
	}
	if !s.Release("one") || s.Release("one") {
		t.Error("let go of twice")
	}
	free("two", "/code/app/sub")
	if got := s.Waiting(); slices.Contains(got, "two") {
		t.Errorf("%v", got)
	}
	s.Shut("/docs")
	s.Release("deep")
	if w := s.Take("wide", "/docs", false); w == nil || w.By != "" {
		t.Errorf("taken although it is shut: %+v", w)
	}
	if w := s.Take("wide", "/docs", true); w != nil {
		t.Errorf("one that is starting is held up by what was shut since: %+v", w)
	}
	s.Release("wide")
	// Two may shut the same one: it is open once both are through.
	s.Shut("/docs")
	s.Opened("/docs")
	waits("wide", "/docs", "")
	s.Opened("/docs")
	free("wide", "/docs")
	// Two that were at it before it was anybody's both have it, and a third waits for both.
	s.Adopt("deep", "/docs/in")
	s.Release("wide")
	waits("third", "/docs", "deep")
	if !s.Keeps("/code/app") || !s.Keeps("/code/app/sub") || s.Keeps("/docs") || s.Keeps("/old") || s.Keeps("/code") == false {
		t.Error("the wrong folders are kept")
	}
}

func TestWhatCannotBeReadIsKept(t *testing.T) {
	for name, text := range map[string]string{"half": `{"format":1,"works":[`, "no format": `{}`, "of later": `{"format":2,"works":[{"id":"w_1"}]}`, "another shape": `{"format":1,"works":{"a":1}}`} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "works.json")
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				// It stays so until somebody has seen to it, not only until the next start.
				s := open(t, path)
				if s.Broken() == "" || !s.Keeps("/anything") || len(s.All()) != 0 {
					t.Errorf("%q", s.Broken())
				}
				var broken *BrokenError
				if err := s.Add(Work{ID: "w_2"}); !errors.As(err, &broken) {
					t.Errorf("written to: %v", err)
				}
			}
			at := path
			if !strings.Contains(name, "later") {
				all, _ := filepath.Glob(path + ".broken-*")
				if len(all) != 1 {
					t.Fatalf("%v", all)
				}
				at = all[0]
			}
			if b, _ := os.ReadFile(at); string(b) != text {
				t.Errorf("it is %s now", b)
			}
		})
	}
}

// What is being made or archived is no place to begin for anybody, also right after a start: nothing but the file says so.
func TestNobodyBeginsInAWorkThatComesOrGoes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "works.json")
	s := open(t, path)
	for _, w := range []Work{
		{ID: "w_1", Talk: protocol.Asker{TaskID: "talk"}, Closing: &Closing{Goes: []string{"p1"}}, Places: []Place{place("p1", "/w1/app", protocol.WorkCopy), place("p2", "/docs", protocol.WorkDirect)},
			Tasks: []protocol.WorkTask{{TaskID: "one", Changes: []string{"p1"}}, {TaskID: "look"}, {TaskID: "docs", Changes: []string{"p2"}}}},
		{ID: "w_2", Talk: protocol.Asker{TaskID: "far", DeviceID: "d_1"}, Making: true, Places: []Place{place("p1", "/w2/app", protocol.WorkCopy)}},
	} {
		if err := s.Add(w); err != nil {
			t.Fatal(err)
		}
	}
	s = open(t, path)
	for task, dir := range map[string]string{"one": "/w1/app", "look": "/w1/app", "docs": "/docs", "talk": "/bosses/work", "fork": "/w1/app", "early": "/w2/app"} {
		for _, going := range []bool{false, true} {
			if w := s.Take(task, dir, going); w == nil || w.By != "" {
				t.Errorf("%s begins in %s: %+v", task, dir, w)
			}
		}
	}
	for task, dir := range map[string]string{"other": "/code/app", "far": "/bosses/work"} {
		if w := s.Take(task, dir, false); w != nil {
			t.Errorf("%s waits in %s: %+v", task, dir, w)
		}
	}
	if _, err := s.Change("w_1", 0, func(w *Work) (bool, error) { w.Closing, w.ArchivedAt = nil, "2027-01-02T00:00:00Z"; return true, nil }); err != nil {
		t.Fatal(err)
	}
	if w := s.Take("talk", "/bosses/work", false); w != nil {
		t.Errorf("held up by what is archived: %+v", w)
	}
}

// Without works everything is as it always was.
func TestNoWorks(t *testing.T) {
	var s *Store
	if s.Take("t", "/a", false) != nil || s.Release("t") || s.Keeps("/a") || s.Needs("t", "/a") || s.WaitOf("t") != nil || s.Broken() != "" || len(s.All()) != 0 || s.Began("t") != nil || s.Reset() != nil {
		t.Error("nothing is not nothing")
	}
}
