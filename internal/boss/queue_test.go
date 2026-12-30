package boss

import (
	"testing"

	"rift/internal/protocol"
)

func TestTheSwitchOfTheLineGoesForAllDevices(t *testing.T) {
	d := devices(t, 2)
	if err := d[0].SetBoss("work", "t_0"); err != nil {
		t.Fatal(err)
	}
	talk(t, d[0], d[1])
	if err := d[1].SetQueue("work", false); err != nil {
		t.Fatal(err)
	}
	talk(t, d[1], d[0])
	if c := work(t, d[0]); !c.QueueOff {
		t.Fatal("the other one does not know")
	}
	if s := d[0].Stops("work"); len(s) != 1 || s[0].Why != protocol.StopUser {
		t.Fatalf("%+v", s)
	}
	// The later change counts, whoever made it.
	if err := d[0].SetQueue("work", true); err != nil {
		t.Fatal(err)
	}
	_ = d[1].SetQueue("work", true)
	_ = d[1].SetQueue("work", false)
	talk(t, d[0], d[1])
	if a, b := work(t, d[0]), work(t, d[1]); !a.QueueOff || !b.QueueOff {
		t.Errorf("%v %v", a.QueueOff, b.QueueOff)
	}
	// A device from before says nothing of it, which changes nothing.
	r := d[1].said().Bosses[0]
	r.Queue = nil
	if _, err := d[0].Merge(protocol.CategorySync{Bosses: []protocol.BossRule{r}}); err != nil || !work(t, d[0]).QueueOff {
		t.Errorf("%v", err)
	}
	r.Queue = &protocol.QueueRule{N: -1}
	if _, ok := soundBoss(r); ok {
		t.Error("a rule that cannot be")
	}
}

func TestWhatStoppedTheLineIsKept(t *testing.T) {
	s := open(t)
	s.Self = func() string { return "d0" }
	if err := s.SetBoss("work", "t_0"); err != nil {
		t.Fatal(err)
	}
	spent := protocol.QueueStop{Why: protocol.StopSpent, Agent: protocol.AgentClaudeCode}
	for i, want := range []bool{true, false} {
		if news, err := s.StopQueue("work", spent); err != nil || news != want {
			t.Fatalf("%d: %v %v", i, news, err)
		}
	}
	again, err := Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Stops("work"); len(got) != 1 || got[0].Agent != protocol.AgentClaudeCode {
		t.Fatalf("%+v", got)
	}
	// Changing something else leaves it alone.
	set(t, s, "work", style(protocol.StyleClose))
	if got := s.Stops("work"); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	if err := s.SetQueue("work", true); err != nil || len(s.Stops("work")) != 0 {
		t.Fatalf("%v %+v", err, s.Stops("work"))
	}
	// The next boss has an account of its own.
	_, _ = s.StopQueue("work", spent)
	other := open(t)
	other.Self = func() string { return "d1" }
	talk(t, s, other)
	if err := other.SetBoss("work", "t_1"); err != nil {
		t.Fatal(err)
	}
	talk(t, other, s)
	if got := s.Stops("work"); len(got) != 0 {
		t.Errorf("%+v", got)
	}
	if _, err := s.StopQueue("nope", spent); err == nil {
		t.Error("the line of no boss")
	}
}
