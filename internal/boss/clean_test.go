package boss

import (
	"context"
	"net/http"
	"testing"
	"time"

	"rift/internal/protocol"
)

func clean(on bool, hours int) protocol.CategoryChange {
	return protocol.CategoryChange{Clean: &protocol.CleanChange{On: &on, AfterHours: &hours}}
}

func TestCleaningIsOffUntilTheUserSaysSo(t *testing.T) {
	s, path := opened(t)
	c := work(t, s)
	if c.Clean == nil || c.Clean.On || c.Clean.AfterHours != 24 || c.Clean.Since != "" {
		t.Fatalf("%+v", c.Clean)
	}
	if s.bossRule(s.list[0]).Clean != nil {
		t.Error("others are told of what nobody set")
	}
	for _, hours := range []int{0, -1, 24*30 + 1} {
		if _, err := s.Update("work", clean(true, hours)); !refused(err) {
			t.Errorf("%d hours: %v", hours, err)
		}
	}
	began := time.Now()
	c = set(t, s, "work", clean(true, 72))
	since, err := time.Parse(time.RFC3339, c.Clean.Since)
	if err != nil || since.Before(began.Add(-time.Millisecond)) || !c.Clean.On {
		t.Fatalf("%+v %v", c.Clean, err)
	}
	// A change of the time does not begin it anew, and a restart keeps it.
	if again := set(t, s, "work", clean(true, 24)); again.Clean.Since != c.Clean.Since || again.Clean.AfterHours != 24 {
		t.Errorf("%+v", again.Clean)
	}
	if s, err = Open(path); err != nil || !work(t, s).Clean.On {
		t.Fatalf("after a restart: %v", err)
	}
	// Undone and done again, what was done meanwhile stays.
	set(t, s, "work", clean(false, 24))
	if c, err := s.Undo("work"); err != nil || !c.Clean.On || c.Clean.Since == since.Format(time.RFC3339Nano) {
		t.Errorf("%+v %v", c.Clean, err)
	}
	off := true
	if c := set(t, s, "work", protocol.CategoryChange{Off: &off}); c.Clean.On {
		t.Error("goes on for a boss there is not")
	}
	off = false
	if c := set(t, s, "work", protocol.CategoryChange{Off: &off}); c.Clean.On {
		t.Error("comes back on by itself")
	}
}

func TestDevicesAgreeOnCleaning(t *testing.T) {
	d := devices(t, 2)
	set(t, d[0], "work", clean(true, 24))
	talk(t, d[0], d[1])
	if a, b := work(t, d[0]).Clean, work(t, d[1]).Clean; *a != *b || !b.On {
		t.Fatalf("%+v %+v", a, b)
	}
	// Changed on both at once, the one that cleans less counts.
	set(t, d[0], "work", clean(true, 1))
	set(t, d[1], "work", clean(false, 24))
	talk(t, d[1], d[0])
	if work(t, d[0]).Clean.On || work(t, d[1]).Clean.On {
		t.Error("still on")
	}
	for name, r := range map[string]protocol.CleanRule{
		"on since nobody knows": {N: 9, How: protocol.AutoClean{On: true, AfterHours: 24}},
		"at once":               {N: 9, How: protocol.AutoClean{On: true, Since: "2026-12-28T00:00:00Z"}},
	} {
		if _, ok := soundBoss(protocol.BossRule{ID: "work", Ways: steady("小北"), Clean: &r}); ok {
			t.Errorf("%s: taken", name)
		}
	}
}

// An older Rift does not know of the setting: it leaves it out, and that is the end of it.
func TestAnOlderDeviceLeavesCleaningOut(t *testing.T) {
	a, old := open(t), open(t)
	a.Self, old.Self = func() string { return "a" }, func() string { return "old" }
	asked := 0
	w := wire{"old": func(req protocol.CategorySync) (int, protocol.CategorySync) {
		asked++
		for i := range req.Bosses {
			req.Bosses[i].Clean = nil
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
	set(t, old, "work", style(protocol.StyleQuiet))
	if err := y.meet(context.Background(), "old"); err != nil {
		t.Fatal(err)
	}
	if c := work(t, a); !c.Clean.On || c.Ways.Style != protocol.StyleQuiet {
		t.Errorf("%+v", c)
	}
	n := asked
	if err := y.meet(context.Background(), "old"); err != nil || asked != n {
		t.Errorf("asked again with nothing new: %v", err)
	}
}
