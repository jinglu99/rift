package boss

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"rift/internal/protocol"
)

func more(idle int, match bool) protocol.CategoryChange {
	return protocol.CategoryChange{CleanMore: &protocol.CleanMoreChange{IdleHours: &idle, Match: &match}}
}

func after(a, b string) bool { return a != b && later(a, b) == a }

func TestCleaningNoMoreUntilTheUserSaysSo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "categories.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if c := work(t, s); c.CleanMore == nil || *c.CleanMore != (protocol.CleanMore{}) || s.bossRule(s.list[0]).CleanMore != nil {
		t.Fatalf("%+v", c.CleanMore)
	}
	for _, h := range []int{-1, 1, 23, maxIdle + 1} {
		if _, err := s.Update("work", more(h, false)); !refused(err) {
			t.Errorf("%d hours: %v", h, err)
		}
	}
	first := *set(t, s, "work", more(30*24, true)).CleanMore
	if first.IdleSince == "" || first.MatchSince == "" {
		t.Fatalf("%+v", first)
	}
	// Shorter lets more go and begins anew; longer goes on, and the other rule is as it was.
	short := *set(t, s, "work", more(7*24, true)).CleanMore
	if !after(short.IdleSince, first.IdleSince) || short.MatchSince != first.MatchSince {
		t.Errorf("%+v then %+v", first, short)
	}
	if long := *set(t, s, "work", more(30*24, true)).CleanMore; long.IdleSince != short.IdleSince {
		t.Errorf("%+v then %+v", short, long)
	}
	// Other changes leave it alone, and it is there after a restart.
	set(t, s, "work", style(protocol.StyleQuiet))
	was := *work(t, s).CleanMore
	if s, err = Open(path); err != nil || *work(t, s).CleanMore != was || !was.Match {
		t.Fatalf("%+v %v", was, err)
	}
	if off := *set(t, s, "work", more(0, false)).CleanMore; off != (protocol.CleanMore{}) {
		t.Errorf("%+v", off)
	}
	// Taking that back is saying so once more: it does not reach back.
	if c, err := s.Undo("work"); err != nil || !c.CleanMore.Match || !after(c.CleanMore.MatchSince, was.MatchSince) || !after(c.CleanMore.IdleSince, was.IdleSince) {
		t.Errorf("%+v %v", c.CleanMore, err)
	}
}

func TestDevicesAgreeOnCleaningMore(t *testing.T) {
	d := devices(t, 2)
	set(t, d[0], "work", more(7*24, true))
	talk(t, d[0], d[1])
	if a, b := work(t, d[0]).CleanMore, work(t, d[1]).CleanMore; *a != *b || !b.Match || b.IdleHours != 7*24 {
		t.Fatalf("%+v %+v", a, b)
	}
	// Changed on both at once, of each rule what cleans less counts.
	set(t, d[0], "work", more(0, true))
	set(t, d[1], "work", more(7*24, false))
	talk(t, d[1], d[0])
	for _, s := range d {
		if c := *work(t, s).CleanMore; c != (protocol.CleanMore{}) {
			t.Errorf("%+v", c)
		}
	}
	a := protocol.CleanMore{IdleHours: 168, IdleSince: "2026-12-29T10:00:00Z", Match: true, MatchSince: "2026-12-29T10:00:00.5Z"}
	b := protocol.CleanMore{IdleHours: 720, IdleSince: "2026-12-29T09:00:00Z", Match: true, MatchSince: "2026-12-29T10:00:00Z"}
	want := protocol.CleanMore{IdleHours: 720, IdleSince: a.IdleSince, Match: true, MatchSince: a.MatchSince}
	if x, y := lessOf(a, b), lessOf(b, a); x != want || y != want {
		t.Errorf("%+v, the other way around %+v", x, y)
	}
	for name, how := range map[string]protocol.CleanMore{
		"idle since nobody knows":  {IdleHours: 168},
		"idle at once":             {IdleHours: 1, IdleSince: "2026-12-28T00:00:00Z"},
		"match since nobody knows": {Match: true},
		"match some day":           {Match: true, MatchSince: "昨天"},
		"since without a rule":     {IdleSince: "2026-12-28T00:00:00Z"},
	} {
		if _, ok := soundBoss(protocol.BossRule{ID: "work", Ways: steady("小北"), CleanMore: &protocol.CleanMoreRule{N: 9, How: how}}); ok {
			t.Errorf("%s: taken", name)
		}
	}
}

// 0.1.7 knows how to clean but not of these rules: it passes on what it knows, which must neither undo nor widen them.
func TestADeviceThatKnowsLessLeavesTheRulesAlone(t *testing.T) {
	a, old := open(t), open(t)
	a.Self, old.Self = func() string { return "a" }, func() string { return "old" }
	w := wire{"old": func(req protocol.CategorySync) (int, protocol.CategorySync) {
		for i := range req.Bosses {
			req.Bosses[i].CleanMore = nil
		}
		v, err := old.Merge(req)
		if err != nil {
			t.Error(err)
		}
		return 200, v
	}}
	y := &Syncer{Store: a, Self: a.Self, Dial: func() http.RoundTripper { return w }, Devices: func() []protocol.Device {
		return []protocol.Device{{Kind: protocol.KindServer, Mine: true, Online: true, Info: protocol.Info{DeviceID: "old"}}}
	}}
	set(t, a, "work", clean(true, 24))
	set(t, a, "work", more(7*24, true))
	was := *work(t, a).CleanMore
	if err := y.meet(context.Background(), "old"); err != nil {
		t.Fatal(err)
	}
	// Changed there, again and again.
	for _, h := range []int{72, 168, 24} {
		time.Sleep(time.Millisecond)
		set(t, old, "work", clean(true, h))
	}
	y.Store.told = nil
	if err := y.meet(context.Background(), "old"); err != nil {
		t.Fatal(err)
	}
	if c := work(t, a); *c.CleanMore != was || c.Clean.AfterHours != 24 {
		t.Errorf("%+v %+v, was %+v", c.Clean, c.CleanMore, was)
	}
	if c := work(t, old); *c.CleanMore != (protocol.CleanMore{}) || !c.Clean.On {
		t.Errorf("there: %+v %+v", c.Clean, c.CleanMore)
	}
}
