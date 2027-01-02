package tasks

import (
	"context"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

// farWork is a boss on desk with a work that box keeps.
func farWork(t *testing.T, hands int) (l *lan, desk, box *bossed, work string) {
	t.Helper()
	l = newLan(t, "desk", "box")
	desk, box = l.devs["desk"], l.devs["box"]
	writeFile(t, filepath.Join(box.app, "first.txt"), "first\n")
	gitIn(t, box.app, "add", "-A")
	gitIn(t, box.app, "commit", "-qm", "first")
	for _, n := range []string{"box", "desk"} {
		b := l.devs[n]
		b.m.Close()
		b.opt.WorktreeRoot = filepath.Join(b.opt.DataDir, "Rift", "worktrees")
		openWorks(t, &b.opt)
		l.restart(n)
	}
	desk.hands(t, hands)
	desk.must(t, desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMakeWork, Device: "box", Work: &protocol.WorkAsk{Title: "会员", Places: putIn(protocol.WorkCopy, "app")}})
	list, err := box.m.Works(context.Background(), false)
	if err != nil || len(list.Works) != 1 {
		t.Fatalf("%+v %v", list, err)
	}
	return l, desk, box, list.Works[0].ID
}

// What waits for a folder on another device takes no place with the boss, as it takes none where the boss is; once it is at
// work it does.
func TestWhatWaitsOnAnotherDeviceTakesNoPlace(t *testing.T) {
	_, desk, box, work := farWork(t, 2)
	give := func(title, text string) string {
		t.Helper()
		out := desk.must(t, desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStartInWork, Title: title, Text: text, Work: &protocol.WorkAsk{ID: work, Change: "app"}})
		got := handed.FindStringSubmatch(out)
		if got == nil {
			t.Fatalf("%s is not begun: %s", title, out)
		}
		return got[1]
	}
	one := give("一", goesOn)
	box.waitStreaming(t, one)
	// More than there is room for, in one go.
	two, three := give("二", goesOn), give("三", "好")
	busy := func() (ids []string) {
		for _, x := range desk.atHand(t).Busy {
			ids = append(ids, x.TaskID)
		}
		return ids
	}
	if got := busy(); len(got) != 1 || got[0] != one {
		t.Errorf("at work: %v, want only %s", got, one)
	}
	look := func() {
		t.Helper()
		if err := desk.m.lookWhatRests(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	look()
	if got := busy(); len(got) != 1 || got[0] != one {
		t.Errorf("once asked: %v, want only %s", got, one)
	}
	// However long it waits, it is not over: nobody would count it when it begins.
	box.lockTask(t, two, func(x *task) { x.t.UpdatedAt = "2026-01-01T00:00:00Z" })
	look()
	for _, id := range []string{two, three} {
		if a, ok, err := desk.opt.Store.AwayTask(context.Background(), id); err != nil || !ok || !a.Busy {
			t.Errorf("%s is taken for done: %+v %v", id, a, err)
		}
	}
	if err := box.m.Interrupt(context.Background(), one); err != nil {
		t.Fatal(err)
	}
	box.waitStreaming(t, two)
	eventuallyTrue(t, "the second counts now, the third still does not", func() bool {
		look()
		got := busy()
		return len(got) == 1 && got[0] == two
	})
}
