package boss

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// devices are stores of the user's devices, called d0, d1 and so on.
func devices(t *testing.T, n int) []*Store {
	t.Helper()
	var out []*Store
	for i := range n {
		s, id := open(t), "d"+string(rune('0'+i))
		s.Self = func() string { return id }
		out = append(out, s)
	}
	return out
}

// talk has a and b agree, and fails when they do not come to an end.
func talk(t *testing.T, a, b *Store) {
	t.Helper()
	for range 5 {
		was, err := b.Merge(a.said())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Merge(was); err != nil {
			t.Fatal(err)
		}
		if written(a.said()) == written(b.said()) {
			return
		}
	}
	t.Fatalf("no end to it:\n%s\n%s", written(a.said()), written(b.said()))
}

func work(t *testing.T, s *Store) protocol.Category {
	t.Helper()
	c, ok := s.Get("work")
	if !ok {
		t.Fatal("no such category")
	}
	return c
}

func style(s protocol.BossStyle) protocol.CategoryChange {
	return protocol.CategoryChange{Ways: &protocol.WaysChange{Style: &s}}
}

func TestOneBossForAllDevices(t *testing.T) {
	d := devices(t, 3)
	set(t, d[0], "work", protocol.CategoryChange{Ways: &protocol.WaysChange{AddWish: "先看稿子"}})
	if err := d[1].SetBoss("work", "t_1"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	talk(t, d[1], d[2])
	for i, s := range d {
		if c := work(t, s); c.BossTaskID != "t_1" || c.HomeDeviceID != "d1" || len(c.Bosses) != 1 || !slices.Equal(c.Ways.Wishes, []string{"先看稿子"}) {
			t.Fatalf("device %d: %+v", i, c)
		}
	}
	// Changed on a device it is not on, that counts for it too, and what was before is not brought back there.
	set(t, d[1], "work", style(protocol.StyleQuiet))
	talk(t, d[0], d[1])
	set(t, d[0], "work", style(protocol.StyleClose))
	talk(t, d[0], d[1])
	if c := work(t, d[1]); c.Ways.Style != protocol.StyleClose || c.CanUndo {
		t.Fatalf("%+v", c)
	}
	if _, err := d[0].Undo("work"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	if c := work(t, d[1]); c.Ways.Style != protocol.StyleQuiet {
		t.Fatalf("undone elsewhere: %+v", c.Ways)
	}
}

func TestAnotherDeviceTakesOver(t *testing.T) {
	d := devices(t, 3)
	if err := d[0].SetBoss("work", "t_0"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	talk(t, d[0], d[2])
	set(t, d[2], "work", style(protocol.StyleClose))
	talk(t, d[1], d[2])
	// The old one is away meanwhile.
	if err := d[1].SetBoss("work", "t_1"); err != nil {
		t.Fatal(err)
	}
	if d[0].HandedOver("work", "t_0") {
		t.Fatal("it stopped before it heard of the other")
	}
	talk(t, d[1], d[2])
	heard := make(chan bool, 1)
	d[0].Changed = func() { heard <- true }
	talk(t, d[2], d[0])
	<-heard
	for i, s := range d {
		if c := work(t, s); c.BossTaskID != "t_1" || c.HomeDeviceID != "d1" || len(c.Bosses) != 1 || c.Ways.Style != protocol.StyleClose || !s.HandedOver("work", "t_0") {
			t.Fatalf("device %d: %+v", i, c)
		}
	}
	// Hearing old news does not bring it back.
	if _, err := d[1].Merge(protocol.CategorySync{Bosses: []protocol.BossRule{{ID: "work", N: 1, Ways: steady("小北"), Living: []protocol.BossAt{{TaskID: "t_0", DeviceID: "d0", N: 1, Ways: steady("小北")}}, Gone: []string{}}}}); err != nil {
		t.Fatal(err)
	}
	if c := work(t, d[1]); len(c.Bosses) != 1 || c.Bosses[0].TaskID != "t_1" {
		t.Fatalf("back again: %+v", c.Bosses)
	}
}

// Before there was one for all of them, each device had its own.
func TestTheUserPicksOneOfSeveral(t *testing.T) {
	for _, order := range [][2]int{{0, 1}, {1, 0}} {
		var d []*Store
		for i, before := range []string{
			`[{"id":"work","name":"工作","projects":["/a"],"boss_task_id":"t_0","ways":{"name":"小北","style":"close","talk":"短","batch":"看着办","worker":"claude-code","worker_mode":"ask","hands":2,"wishes":["先看稿子"]}}]`,
			`[{"id":"work","name":"工作","projects":["/b"],"boss_task_id":"t_1","ways":{"name":"北北","style":"quiet","talk":"短","batch":"看着办","worker":"claude-code","worker_mode":"auto","hands":6,"wishes":[]}}]`,
			`[{"id":"work","name":"工作","projects":[],"ways":{"name":"小北","style":"steady","talk":"简短，说人话","batch":"由你判断","worker":"claude-code","worker_mode":"auto","hands":4,"wishes":[]}}]`,
		} {
			path := filepath.Join(t.TempDir(), "categories.json")
			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path)
			if err != nil {
				t.Fatal(err)
			}
			id := "d" + string(rune('0'+i))
			s.Self = func() string { return id }
			d = append(d, s)
		}
		talk(t, d[order[0]], d[order[1]])
		talk(t, d[1], d[2])
		talk(t, d[2], d[0])
		// Until then each goes on in its own way.
		if a, b := work(t, d[0]), work(t, d[1]); a.BossTaskID != "t_0" || b.BossTaskID != "t_1" || a.Ways.Name != "小北" || a.Ways.Hands != 2 || b.Ways.Name != "北北" || b.Ways.Hands != 6 || len(a.Bosses) != 2 || len(b.Bosses) != 2 {
			t.Fatalf("%+v\n%+v", a, b)
		}
		set(t, d[1], "work", protocol.CategoryChange{Ways: &protocol.WaysChange{AddWish: "周五不合并"}})
		talk(t, d[1], d[2])
		if c := work(t, d[2]); !slices.ContainsFunc(c.Bosses, func(b protocol.BossAt) bool { return b.TaskID == "t_1" && len(b.Ways.Wishes) == 1 }) {
			t.Fatalf("%+v", c.Bosses)
		}
		var bad *ValidationError
		if _, err := d[2].Update("work", protocol.CategoryChange{KeepBoss: "t_9"}); !errors.As(err, &bad) {
			t.Fatalf("kept one that is not: %v", err)
		}
		set(t, d[2], "work", protocol.CategoryChange{KeepBoss: "t_1"})
		talk(t, d[2], d[0])
		talk(t, d[2], d[1])
		for i, s := range d {
			c := work(t, s)
			if c.BossTaskID != "t_1" || c.HomeDeviceID != "d1" || len(c.Bosses) != 1 || c.Ways.Name != "北北" || !slices.Equal(c.Ways.Wishes, []string{"周五不合并"}) || c.CanUndo && i != 1 {
				t.Fatalf("device %d: %+v", i, c)
			}
		}
		if a, b := work(t, d[0]), work(t, d[1]); !slices.Equal(a.Projects, []string{"/a"}) || !slices.Equal(b.Projects, []string{"/b"}) {
			t.Fatalf("projects picked by hand: %v %v", a.Projects, b.Projects)
		}
	}
}

func TestAllAgreeWhateverTheOrder(t *testing.T) {
	for _, order := range [][][2]int{{{0, 1}, {1, 2}, {2, 0}}, {{2, 1}, {0, 2}, {1, 0}}, {{1, 0}, {2, 0}, {1, 2}}} {
		d := devices(t, 3)
		_ = d[0].SetBoss("work", "t_0")
		_ = d[1].SetBoss("work", "t_1")
		set(t, d[2], "work", style(protocol.StyleClose))
		mode := protocol.PermissionAll
		set(t, d[1], "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &mode}})
		for range 2 {
			for _, p := range order {
				talk(t, d[p[0]], d[p[1]])
			}
		}
		if a, b, c := written(d[0].said()), written(d[1].said()), written(d[2].said()); a != b || b != c {
			t.Fatalf("%v:\n%s\n%s\n%s", order, a, b, c)
		}
	}
}

// Of two changes nobody knows the order of, the one that lets the boss do less counts.
func TestLessLeaveWinsATie(t *testing.T) {
	d := devices(t, 2)
	mode, hands := protocol.PermissionAll, 1
	set(t, d[0], "work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &mode}})
	set(t, d[1], "work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &hands}})
	talk(t, d[0], d[1])
	for _, s := range d {
		if w := work(t, s).Ways; w.WorkerMode != protocol.PermissionAuto || w.Hands != 1 {
			t.Fatalf("%+v", w)
		}
	}
}

func TestTheBossKeepsItsDevice(t *testing.T) {
	d := devices(t, 2)
	_ = d[0].SetBoss("work", "t_0")
	talk(t, d[0], d[1])
	var bad *ValidationError
	if _, err := d[1].Update("work", protocol.CategoryChange{Devices: &[]string{"d1"}}); !errors.As(err, &bad) || !strings.Contains(bad.Msg, "住") {
		t.Fatalf("its device was taken out: %v", err)
	}
	set(t, d[1], "work", protocol.CategoryChange{Devices: &[]string{"d0", "d1"}})
	if err := d[1].Lose("work", "t_0"); err != nil {
		t.Fatal(err)
	}
	set(t, d[1], "work", protocol.CategoryChange{Devices: &[]string{"d1"}})
	talk(t, d[0], d[1])
	if c := work(t, d[0]); c.BossTaskID != "" || len(c.Bosses) != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestADeviceThatKnowsNoSharedBoss(t *testing.T) {
	d := devices(t, 1)
	_ = d[0].SetBoss("work", "t_0")
	var in protocol.CategorySync
	if err := json.Unmarshal([]byte(`{"rules":[{"id":"work","n":4,"name":"工作","repos":[],"devices":[],"extensions":[]}]}`), &in); err != nil {
		t.Fatal(err)
	}
	if in.Bosses != nil {
		t.Fatal("told from one that knows of none yet")
	}
	if _, err := d[0].Merge(in); err != nil {
		t.Fatal(err)
	}
	if c := work(t, d[0]); c.BossTaskID != "t_0" {
		t.Fatalf("%+v", c)
	}
}

func TestBossesOfOthersAreChecked(t *testing.T) {
	good := func() protocol.BossRule {
		return protocol.BossRule{ID: "work", N: 9, Ways: steady("别的"), Living: []protocol.BossAt{{TaskID: "t_x", DeviceID: "d9", N: 1, Ways: steady("别的")}}, Gone: []string{}}
	}
	for name, spoil := range map[string]func(*protocol.BossRule){
		"category": func(r *protocol.BossRule) { r.ID = "../x" },
		"count":    func(r *protocol.BossRule) { r.N = maxN + 1 },
		"hands":    func(r *protocol.BossRule) { r.Ways.Hands = 99 },
		"mode":     func(r *protocol.BossRule) { r.Ways.WorkerMode = "anything" },
		"device":   func(r *protocol.BossRule) { r.Living[0].DeviceID = "" },
		"its ways": func(r *protocol.BossRule) { r.Living[0].Ways.Name = "" },
		"gone":     func(r *protocol.BossRule) { r.Gone = []string{strings.Repeat("x", 500)} },
	} {
		s := devices(t, 1)[0]
		r := good()
		spoil(&r)
		if _, err := s.Merge(protocol.CategorySync{Bosses: []protocol.BossRule{r}}); err != nil {
			t.Fatal(err)
		}
		if c := work(t, s); c.Ways.Name != "小北" || len(c.Bosses) != 0 {
			t.Errorf("a wrong %s was taken: %+v", name, c)
		}
	}
	s := devices(t, 1)[0]
	if _, err := s.Merge(protocol.CategorySync{Bosses: []protocol.BossRule{good()}}); err != nil {
		t.Fatal(err)
	}
	if c := work(t, s); c.Ways.Name != "别的" || c.HomeDeviceID != "d9" {
		t.Fatalf("%+v", c)
	}
}

func TestDoingWithoutABoss(t *testing.T) {
	d := devices(t, 2)
	off, on := true, false
	set(t, d[0], "work", protocol.CategoryChange{Projects: &[]string{"/a"}, Devices: &[]string{"d0"}, Auto: &protocol.AutoStart{On: true, PerDay: 3}, Ways: &protocol.WaysChange{AddWish: "先看稿子"}})
	set(t, d[1], "work", protocol.CategoryChange{Auto: &protocol.AutoStart{On: true, PerDay: 3}})
	if err := d[0].SetBoss("work", "t_1"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	set(t, d[1], "work", protocol.CategoryChange{Off: &off})
	talk(t, d[0], d[1])
	for i, s := range d {
		c := work(t, s)
		if !c.Off || len(c.Bosses) != 0 || c.Auto.On || !s.HandedOver("work", "t_1") {
			t.Errorf("device %d: %+v", i, c)
		}
		// What keeps its work to some devices is still in force, and the rest is there for later.
		if !slices.Equal(c.Devices, []string{"d0"}) || len(c.Ways.Wishes) != 1 {
			t.Errorf("device %d lost %+v", i, c)
		}
	}
	if d[0].Of("/a") != "work" {
		t.Error("its project may be worked on anywhere now")
	}
	// One started before it was known elsewhere does not bring it back.
	late := protocol.BossRule{ID: "work", N: 1, Ways: steady("小北"), Living: []protocol.BossAt{{TaskID: "t_2", DeviceID: "d9", N: 1, Ways: steady("小北")}}, Gone: []string{}}
	if _, err := d[0].Merge(protocol.CategorySync{Bosses: []protocol.BossRule{late}}); err != nil {
		t.Fatal(err)
	}
	if c := work(t, d[0]); len(c.Bosses) != 0 || !d[0].HandedOver("work", "t_2") {
		t.Errorf("it is back: %+v", c.Bosses)
	}
	set(t, d[0], "work", protocol.CategoryChange{Off: &on})
	talk(t, d[0], d[1])
	if err := d[1].SetBoss("work", "t_3"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	if c := work(t, d[0]); c.Off || c.BossTaskID != "t_3" || len(c.Ways.Wishes) != 1 {
		t.Errorf("back again: %+v", c)
	}
	// Starting one is having it back as well.
	set(t, d[0], "work", protocol.CategoryChange{Off: &off})
	if err := d[0].SetBoss("work", "t_4"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	if c := work(t, d[1]); c.Off || c.BossTaskID != "t_4" {
		t.Errorf("started: %+v", c)
	}
}

func TestWhomABossMayAsk(t *testing.T) {
	d := devices(t, 2)
	reach := func(s *Store, id string, to map[string]protocol.ReachMode) {
		t.Helper()
		set(t, s, id, protocol.CategoryChange{Reach: to})
	}
	set(t, d[0], "personal", protocol.CategoryChange{Devices: &[]string{"d0", "d1"}})
	reach(d[0], "work", map[string]protocol.ReachMode{"personal": protocol.ReachFree})
	talk(t, d[0], d[1])
	if r := work(t, d[1]).Reach["personal"]; r.Mode != protocol.ReachFree || !slices.Equal(r.Devices, []string{"d0", "d1"}) {
		t.Fatalf("%+v", r)
	}
	// Both at once: the one that lets it do less.
	reach(d[0], "work", map[string]protocol.ReachMode{"personal": protocol.ReachNever})
	reach(d[1], "work", map[string]protocol.ReachMode{"personal": protocol.ReachAsk})
	talk(t, d[0], d[1])
	for i, s := range d {
		if r := work(t, s).Reach["personal"]; r.Mode != protocol.ReachNever {
			t.Errorf("device %d: %+v", i, r)
		}
	}
	for name, to := range map[string]map[string]protocol.ReachMode{
		"itself": {"work": protocol.ReachFree}, "nobody": {"c_000000000000": protocol.ReachFree}, "no such mode": {"personal": "all"},
	} {
		if _, err := d[0].Update("work", protocol.CategoryChange{Reach: to}); !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
