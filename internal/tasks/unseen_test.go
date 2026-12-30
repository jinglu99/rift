package tasks

import (
	"context"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func has(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s: no %q in %q", what, w, text)
		}
	}
}

func hasNot(t *testing.T, what, text string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(text, w) {
			t.Errorf("%s: %q in %q", what, w, text)
		}
	}
}

// reads is what a boss reads, whether that is an answer or a no.
func (l *lan) reads(n string, req protocol.AgentHubRequest) string {
	out, err := l.boss(n, req)
	if err != nil {
		if !isUserError(err) {
			l.t.Errorf("%s: %v", req.Action, err)
		}
		return err.Error()
	}
	return out
}

// What is on the board here goes to the device the boss names, and what is on the board there stays on it.
func TestAThingGoesToTheDeviceNamed(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	desk, box := l.devs["desk"], l.devs["box"]
	mine := desk.next(t, desk.app, "整理说明", protocol.TodoChange{Text: ptr("用户写的说明")})
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做这件事", TodoID: mine.ID, Device: "box"})
	if err != nil {
		t.Fatal(err)
	}
	has(t, "where it went", out, "在「box」上")
	if _, err := desk.opt.Store.Todo(context.Background(), mine.ID); err == nil {
		t.Error("it is still on the board here")
	}
	got := l.children("box", "desk")
	if len(got) != 1 {
		t.Fatalf("on box: %+v", got)
	}
	has(t, "what it was told", find(box.events(t, got[0].ID), protocol.EventUserMessage)[0].Text, "用户写的说明")
	list, _ := box.m.Todos(context.Background(), "", 5)
	if len(list.Todos) != 1 || list.Todos[0].Title != "整理说明" || list.Todos[0].TaskID != got[0].ID {
		t.Errorf("the board of box: %+v", list.Todos)
	}

	theirs := box.next(t, box.app, "换个图标", protocol.TodoChange{})
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做这件事", TodoID: theirs.ID, Device: "rack"})
	refused(t, "a third device", err, "在「box」上")
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做这件事", TodoID: theirs.ID, Device: "box"}); err != nil {
		t.Fatal(err)
	}
	if x := box.at(t, theirs.ID); x.State != protocol.TodoDoing {
		t.Errorf("%+v", x)
	}

	// One that cannot go stays as it was.
	mine = desk.next(t, desk.app, "整理目录", protocol.TodoChange{})
	l.set(l.off, "box", true)
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做这件事", TodoID: mine.ID, Device: "box"})
	refused(t, "a device that is off", err, "「box」离线")
	if x := desk.at(t, mine.ID); x.State != protocol.TodoNext {
		t.Errorf("%+v", x)
	}
}

func TestApprovedBeginsOnTheDeviceNamed(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk, box := l.devs["desk"], l.devs["box"]
	x := desk.brings(t, "删掉旧的登录方式")
	req := protocol.AgentHubRequest{Action: protocol.HubStart, Text: fullWords, TodoID: x.ID, Device: "box"}
	has(t, "before the yes", l.reads("desk", req), "还没有派出")
	if len(l.children("box", "desk")) != 0 {
		t.Fatal("begun before the yes")
	}
	desk.say(t, desk.at(t, x.ID), protocol.TodoChange{Approved: ptr(true)})
	eventuallyTrue(t, "the boss knows", func() bool { return len(desk.answers(t)) == 1 })
	a := desk.answers(t)[0]
	if a.Failed || a.Said != protocol.SaidYes || a.DeviceID != "d_box" {
		t.Fatalf("%+v", a)
	}
	got := l.children("box", "desk")
	if len(got) != 1 || got[0].ID != a.TaskID {
		t.Fatalf("on box: %+v", got)
	}
	has(t, "what it was told", find(box.events(t, got[0].ID), protocol.EventUserMessage)[0].Text, fullWords)
}

// What waits for the user's yes on one device is not begun from another, wherever the work would go.
func TestWhatWaitsOnAnotherDeviceIsNotBegun(t *testing.T) {
	const title = "删掉旧的登录方式"
	l := newLan(t, "desk", "box", "rack")
	desk, box := l.devs["desk"], l.devs["box"]
	x := box.next(t, box.app, title, protocol.TodoChange{Major: ptr("收不回来")})
	begun := func() int {
		return len(l.children("desk", "desk")) + len(l.children("box", "desk")) + len(l.children("rack", "desk"))
	}
	start := func(ch protocol.AgentHubRequest) protocol.AgentHubRequest {
		ch.Action, ch.Project = protocol.HubStart, "app"
		if ch.Text == "" {
			ch.Text = "照用户说的做"
		}
		return ch
	}
	for name, req := range map[string]protocol.AgentHubRequest{
		"to that device":       {Title: title, Device: "box"},
		"here":                 {Title: title},
		"to a third":           {Title: title, Device: "rack"},
		"in other words":       {Title: "把旧的登录方式删掉"},
		"without a title":      {Text: title + "\n先备份"},
		"by what it is called": {Title: "清理登录", Text: "做 " + x.ID + " 这件事"},
		"off the board":        {Title: title, OffBoard: true},
	} {
		_, err := l.boss("desk", start(req))
		refused(t, name, err, x.ID)
		refused(t, name, err, "「box」")
		refused(t, name, err, "等用户批准")
	}
	if begun() != 0 {
		t.Fatal("begun all the same")
	}

	// One from before does not look by itself: it is asked for its board.
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	_, err := l.boss("desk", start(protocol.AgentHubRequest{Title: title, Device: "box"}))
	refused(t, "an older Rift", err, x.ID)
	l.set(l.old, "box", false)

	// The device that has it looks as well: who asks may be from before.
	who := protocol.HubCaller{TaskID: desk.boss.ID, Title: "小北", Agent: protocol.AgentClaudeCode, Mode: protocol.PermissionAuto, Role: protocol.RoleBoss, CategoryID: "work"}
	call := protocol.HubCall{ID: "1", Caller: who, Place: &protocol.HubPlace{Repo: "code.example.com/team/app"}, Request: start(protocol.AgentHubRequest{Title: title})}
	_, err = box.m.HubCall(context.Background(), "d_desk", call)
	refused(t, "asked by an older Rift", err, x.ID)
	call.Check = true
	if ans, err := box.m.HubCall(context.Background(), "d_desk", call); err != nil || !strings.Contains(ans.Why, x.ID) {
		t.Errorf("whether it could: %+v %v", ans, err)
	}

	// Its yes is asked for by its number, from here too.
	has(t, "by its number", l.reads("desk", start(protocol.AgentHubRequest{TodoID: x.ID, Text: fullWords})), "等用户批准")
	if begun() != 0 {
		t.Fatal("begun all the same")
	}

	// Other work goes on.
	if _, err := l.boss("desk", start(protocol.AgentHubRequest{Title: "首页换张图", Device: "box"})); err != nil {
		t.Error(err)
	}
	box.say(t, box.at(t, x.ID), protocol.TodoChange{State: ptr(protocol.TodoDropped), Note: ptr("先留着")})
	_, err = l.boss("desk", start(protocol.AgentHubRequest{Title: title}))
	refused(t, "what the user turned down", err, "「box」")
	refused(t, "what the user turned down", err, title)
}

// What another boss brought up is nobody else's business, and does not hold up this one's work.
func TestWhatWaitsForAnotherBossIsNotToldOf(t *testing.T) {
	const title = "删掉旧的登录方式"
	l := newLan(t, "desk", "box")
	box := l.devs["box"]
	x := box.next(t, box.blog, title, protocol.TodoChange{Major: ptr("收不回来")})
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "照用户说的做", Title: title, Project: "app", Device: "box"})
	if err != nil {
		t.Fatal(err)
	}
	hasNot(t, "what it is told", out, x.ID, "blog", "阿满")
	hasNot(t, "a thing of another boss", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "做", Project: "app", TodoID: x.ID}), title, "blog", "阿满")
}

// A device that cannot be asked holds nothing up, but what was not looked at is said.
func TestWhatCouldNotBeCheckedIsSaid(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	l.set(l.off, "box", true)
	l.set(l.mute, "rack", true)
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改首页", Title: "首页更清楚", Project: "app"})
	if err != nil {
		t.Fatal(err)
	}
	has(t, "what was not looked at", out, "「box」离线", "「rack」没有回应", "等用户批准")
	l.set(l.off, "box", false)
	l.set(l.mute, "rack", false)
	if out, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改页脚", Title: "页脚写清年份", Project: "app"}); err != nil {
		t.Fatal(err)
	}
	hasNot(t, "all were asked", out, "没有回应", "离线")
}

// A device that is there but does not answer is not one that has nothing.
func TestWhoDidNotAnswerIsNamed(t *testing.T) {
	l := newLan(t, "desk", "box", "rack")
	box := l.devs["box"]
	there := box.in(t, box.app, "看一遍")
	read := protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: there.ID}
	l.set(l.mute, "box", true)
	l.set(l.off, "rack", true)
	has(t, "not found", l.reads("desk", read), "「box」没有回应", "「rack」离线", "不等于没有")
	has(t, "the board", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubTodoChange, TodoID: "todo_x", Todo: &protocol.TodoChange{Note: ptr("x")}}), "「box」没有回应")
	has(t, "the list", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubList}), "没有回应", "「rack」离线")

	// All said that they have no such thing.
	l.set(l.mute, "box", false)
	l.set(l.off, "rack", false)
	hasNot(t, "it is nowhere", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: "t_nowhere"}), "没有回应", "离线", "不等于没有")

	// The device it is on is known, and why it cannot be asked.
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查", Title: "查清楚", Project: "app", Device: "box"}); err != nil {
		t.Fatal(err)
	}
	read.TaskID = l.children("box", "desk")[0].ID
	l.set(l.old, "box", true)
	has(t, "an older Rift", l.reads("desk", read), "「box」", "需要更新 Rift")
	l.set(l.old, "box", false)
	l.set(l.off, "box", true)
	has(t, "off", l.reads("desk", read), "「box」", "离线")
	l.set(l.off, "box", false)
	l.limit("d_desk", "d_rack")
	has(t, "not for this boss", l.reads("desk", read), "「box」", "不能做「小北」的事")
	l.limit()
	l.set(l.gone, "box", true)
	has(t, "gone", l.reads("desk", read), "「box」", "不在账号里")
}

// noPeers are there and say no to everything, as one that has not heard of the boss yet does.
type noPeers struct{ peerOf }

const notAgreed = "两台设备的总管设置还没有核对好，稍后再试"

func (p noPeers) Call(context.Context, string, protocol.HubCall) (protocol.HubAnswer, error) {
	return protocol.HubAnswer{}, &UserError{notAgreed}
}

func TestANoIsNotTakenForNothingThere(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.devs["desk"].opt.Peers = noPeers{peerOf{l, "desk"}}
	l.restart("desk")
	has(t, "a task", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: "t_there"}), "「box」"+notAgreed)
	has(t, "what was not looked at", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "改首页", Title: "首页更清楚", Project: "app"}), "「box」"+notAgreed)
}

// Before rift-server was reached, that there are no other devices is not known.
func TestOtherDevicesNotHeardOfYet(t *testing.T) {
	const unknown = "还没连上服务端"
	l := newLan(t, "desk", "box")
	l.set(l.unlisted, "desk", true)
	for name, req := range map[string]protocol.AgentHubRequest{
		"tasks":                 {Action: protocol.HubList},
		"the board":             {Action: protocol.HubTodos},
		"devices":               {Action: protocol.HubDevices},
		"a task there":          {Action: protocol.HubRead, TaskID: "t_there"},
		"a thing there":         {Action: protocol.HubTodoChange, TodoID: "todo_x", Todo: &protocol.TodoChange{Note: ptr("x")}},
		"work there":            {Action: protocol.HubStart, Text: "查", Project: "app", Device: "box"},
		"work for a thing":      {Action: protocol.HubStart, Text: "查", TodoID: "todo_x"},
		"a project there":       {Action: protocol.HubStart, Text: "查", Project: "junction"},
		"what this one has not": {Action: protocol.HubStart, Text: "查", Project: "app", Needs: []string{"mcp:docs"}},
		"work here":             {Action: protocol.HubStart, Text: "改首页", Title: "首页更清楚", Project: "app"},
		"cleaning":              {Action: protocol.HubClean},
		"adding for elsewhere":  {Action: protocol.HubTodoAdd, Todo: &protocol.TodoChange{Title: ptr("换图"), Project: ptr("junction")}},
	} {
		has(t, name, l.reads("desk", req), unknown)
	}
	if len(l.children("desk", "desk")) != 1 {
		t.Error("what can be done here is not")
	}
	has(t, "what it is told at its start", l.guide("desk", l.devs["desk"].boss.ID), unknown)
	l.set(l.unlisted, "desk", false)
	hasNot(t, "once it has", l.reads("desk", protocol.AgentHubRequest{Action: protocol.HubList}), unknown)
	hasNot(t, "once it has", l.guide("desk", l.devs["desk"].boss.ID), unknown)
	// On its own for good, it has nothing to say of others.
	alone := newHub(t)
	hasNot(t, "without an account", alone.must(t, alone.boss.ID, protocol.AgentHubRequest{Action: protocol.HubList}), unknown)
}

func TestATurnIsOneDevicesOnly(t *testing.T) {
	h := newHub(t)
	a := h.working(t)
	has(t, "the turn", h.claim(t, a.ID), "这台设备", "别的设备")
}
