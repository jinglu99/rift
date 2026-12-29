package integration

import (
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// TestWorkGoesToAnotherDevice: a boss on one device has work done on the one that has what it needs, hears of the
// result there, also when it was off meanwhile, and nothing of it is kept on rift-server.
func TestWorkGoesToAnotherDevice(t *testing.T) {
	a := newEnvAccount(t)
	a.project(a.desk)
	a.project(a.box)
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	eventually(t, "box knows whose project it is", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.ID == "work" && len(c.Matched) == 1 })
	})
	if code := a.box.do("PUT", "/v1/device-settings", protocol.DeviceSettings{Tools: &[]protocol.OwnTool{{Name: "真机", Note: "安卓手机"}}}, nil); code != 200 {
		t.Fatalf("say what box has = %d", code)
	}
	all := protocol.PermissionAll
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
		t.Fatalf("let its tasks do everything = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	a.desk.say(boss.ID, `[[rift list_devices {"query":"真机"}]]`)
	if evs := a.desk.answered(boss.ID, 1); !slices.ContainsFunc(evs, func(e protocol.Event) bool {
		return e.Type == protocol.EventAssistantText && strings.Contains(e.Text, "「box」") && strings.Contains(e.Text, "other:真机：安卓手机")
	}) {
		t.Error("the boss does not find what box has")
	}
	eventually(t, "box knows the boss and what its tasks may do", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool { return c.BossTaskID == boss.ID && c.Ways.WorkerMode == all })
	})
	const words = "check-it-on-the-real-phone"
	a.desk.say(boss.ID, `[[rift start_task {"text":"`+words+`","project":"proj","needs":["other:真机"],"title":"在真机上看一遍"}]]`)
	var child protocol.Task
	eventually(t, "box does the work", func() bool {
		var all []protocol.Task
		a.box.do("GET", "/v1/tasks", nil, &all)
		i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
		if i >= 0 {
			child = all[i]
		}
		return i >= 0
	})
	if child.ParentDeviceID != a.id[a.desk] || child.ParentRole != protocol.RoleBoss {
		t.Errorf("it does not say from where it is: %+v", child)
	}
	if child.PermissionMode != all {
		t.Errorf("the user let it do everything; it may do %s", child.PermissionMode)
	}
	heard := func(n int) bool {
		got := 0
		for _, ev := range a.desk.events(boss.ID) {
			if ev.Type == protocol.EventUserMessage && len(ev.From) > 0 && ev.From[0].Kind == protocol.MessageDone && ev.From[0].DeviceID == a.id[a.box] {
				got++
			}
		}
		return got == n
	}
	eventually(t, "the boss hears of it", func() bool { return heard(1) })

	// While the user has it do something there, the boss asks for more, and goes off before that is done.
	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.box.wait(child.ID, protocol.TaskIdle)
	a.box.say(child.ID, "[[slow 3000]]")
	a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+child.ID+`","text":"one more thing"}]]`)
	eventually(t, "it waits its turn on box", func() bool {
		return slices.ContainsFunc(a.box.events(child.ID), func(e protocol.Event) bool { return e.Type == protocol.EventQueue && len(e.Queue) == 1 })
	})
	a.desk.kill()
	eventually(t, "box is done with both", func() bool {
		done := 0
		for _, ev := range a.box.events(child.ID) {
			if ev.Type == protocol.EventTurnDone {
				done++
			}
		}
		return done == 3
	})
	a.desk.start()
	eventually(t, "the boss hears of it once it is back", func() bool { return heard(2) })

	a.desk.wait(boss.ID, protocol.TaskIdle)
	a.box.wait(child.ID, protocol.TaskIdle)
	a.box.say(child.ID, "[[slow 8000]]")
	a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+child.ID+`","text":"not that way","steer":true}]]`)
	eventually(t, "it is said into the turn on box", func() bool {
		return slices.ContainsFunc(a.box.events(child.ID), func(e protocol.Event) bool {
			return e.Type == protocol.EventUserMessage && len(e.From) == 1 && e.From[0].Steered && strings.Contains(e.Text, "not that way")
		})
	})
	eventually(t, "the boss is told so", func() bool {
		return slices.ContainsFunc(a.desk.events(boss.ID), func(e protocol.Event) bool {
			return e.Type == protocol.EventAssistantText && strings.Contains(e.Text, "已经插话") && !strings.Contains(e.Text, "旧版")
		})
	})

	if where := holdsAny(a.serverData, words, "真机"); where != "" {
		t.Errorf("rift-server's files hold some of it: %s", where)
	}
	for _, l := range append(a.logs, a.serverLog) {
		if strings.Contains(l.String(), words) {
			t.Error("a log holds what was to be done")
		}
	}
}
