package boss

import (
	"errors"
	"testing"

	"rift/internal/protocol"
)

func limitOf(on bool, sources ...string) *protocol.ModelLimit {
	l := &protocol.ModelLimit{On: on, Sources: []protocol.AllowedSource{}}
	for _, s := range sources {
		l.Sources = append(l.Sources, protocol.AllowedSource{Source: protocol.ModelSource(s)})
	}
	return l
}

func limitIn(t *testing.T, s *Store) protocol.ModelLimit {
	t.Helper()
	c, ok := s.Get("work")
	if !ok || c.Models == nil {
		t.Fatal("no limit to look at")
	}
	return *c.Models
}

func TestALimitIsKeptAndToldToOthers(t *testing.T) {
	ds := devices(t, 2)
	a, b := ds[0], ds[1]
	if _, err := a.Update("work", protocol.CategoryChange{Models: limitOf(true, "provider:p_1", "login:claude-code", "provider:p_1")}); err != nil {
		t.Fatal(err)
	}
	if got := limitIn(t, a); !got.On || len(got.Sources) != 2 || got.Sources[0].Source != "login:claude-code" {
		t.Fatalf("kept as %+v", got)
	}
	talk(t, a, b)
	if written(limitIn(t, a)) != written(limitIn(t, b)) {
		t.Errorf("the other has %+v", limitIn(t, b))
	}
	again, err := Open(a.path)
	if err != nil || written(limitIn(t, again)) != written(limitIn(t, a)) {
		t.Errorf("read again: %v", err)
	}
	for _, bad := range []string{"", "claude-code", "provider:", "login:../x", "provider:a b"} {
		_, err := a.Update("work", protocol.CategoryChange{Models: limitOf(true, bad)})
		var no *ValidationError
		if !errors.As(err, &no) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// Of two changes made at once only what both allow is allowed.
func TestTwoLimitsAtOnceAllowWhatBothDo(t *testing.T) {
	for _, c := range []struct {
		what string
		a, b *protocol.ModelLimit
		want *protocol.ModelLimit
	}{
		{"two lists", limitOf(true, "login:claude-code", "provider:p_1"), limitOf(true, "login:claude-code", "provider:p_2"), limitOf(true, "login:claude-code")},
		{"one without a limit", limitOf(false, "provider:p_2"), limitOf(true, "provider:p_1"), limitOf(true, "provider:p_1")},
	} {
		ds := devices(t, 2)
		a, b := ds[0], ds[1]
		for s, l := range map[*Store]*protocol.ModelLimit{a: c.a, b: c.b} {
			if _, err := s.Update("work", protocol.CategoryChange{Models: l}); err != nil {
				t.Fatal(err)
			}
		}
		talk(t, a, b)
		for _, s := range []*Store{a, b} {
			if got := limitIn(t, s); written(got) != written(*c.want) {
				t.Errorf("%s: %+v", c.what, got)
			}
		}
	}
}

func TestUndoDoesNotLoosenALimit(t *testing.T) {
	s := open(t)
	talk := "短一点"
	if _, err := s.Update("work", protocol.CategoryChange{Ways: &protocol.WaysChange{Talk: &talk}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update("work", protocol.CategoryChange{Models: limitOf(true, "login:claude-code")}); err != nil {
		t.Fatal(err)
	}
	c, err := s.Undo("work")
	if err != nil || c.Ways.Talk == talk || !c.Models.On {
		t.Errorf("after undo %q %+v %v", c.Ways.Talk, c.Models, err)
	}
}

func TestWhatWorkIsGivenToStaysWithinTheLimit(t *testing.T) {
	s := open(t)
	pick := &protocol.ModelChoice{Agent: protocol.AgentClaudeCode, ProviderID: "p_1", Model: "m"}
	if _, err := s.Update("work", protocol.CategoryChange{Models: limitOf(true, "login:claude-code"), WorkerModel: pick}); err == nil {
		t.Error("a model outside the limit was taken")
	}
	if c, err := s.Update("work", protocol.CategoryChange{WorkerModel: pick}); err != nil || *c.WorkerModel != *pick {
		t.Fatalf("%+v %v", c.WorkerModel, err)
	}
	if c, err := s.Update("work", protocol.CategoryChange{Models: limitOf(true, "login:claude-code")}); err != nil || c.WorkerModel.Agent != "" {
		t.Errorf("once it is left out: %+v %v", c.WorkerModel, err)
	}
	if _, err := s.Update("work", protocol.CategoryChange{Models: limitOf(false), WorkerModel: pick}); err != nil {
		t.Fatal(err)
	}
	other := protocol.AgentAntigravity
	if c, err := s.Update("work", protocol.CategoryChange{Ways: &protocol.WaysChange{Worker: &other}}); err != nil || c.WorkerModel.Agent != "" {
		t.Errorf("once another agent was asked for: %+v %v", c.WorkerModel, err)
	}
}

func TestALoginIsAllowedForEachWhoGetsIt(t *testing.T) {
	ds := devices(t, 2)
	a, b := ds[0], ds[1]
	login := func(hosts ...string) *protocol.ModelLimit {
		l := &protocol.ModelLimit{On: true}
		for _, h := range hosts {
			l.Sources = append(l.Sources, protocol.AllowedSource{Source: "login:claude-code", Host: h})
		}
		return l
	}
	if _, err := a.Update("work", protocol.CategoryChange{Models: login("b.example", "", "b.example")}); err != nil {
		t.Fatal(err)
	}
	talk(t, a, b)
	got := limitIn(t, b)
	if len(got.Sources) != 2 || got.Sources[0].Host != "" || got.Sources[1].Host != "b.example" {
		t.Errorf("the other has %+v", got)
	}
	if _, err := a.Update("work", protocol.CategoryChange{Models: login(protocol.UnknownHost)}); err == nil {
		t.Error("what nobody knows was allowed")
	}
	pick := &protocol.ModelChoice{Agent: protocol.AgentClaudeCode, Model: "opus"}
	if c, err := a.Update("work", protocol.CategoryChange{Models: login("b.example"), WorkerModel: pick}); err != nil || *c.WorkerModel != *pick {
		t.Errorf("work given to a login that is allowed on some device: %+v %v", c.WorkerModel, err)
	}
}
