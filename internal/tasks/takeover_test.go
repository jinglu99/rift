package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
	"rift/internal/store"
)

func (b *bossed) own(prompt string) protocol.CreateTaskRequest {
	return protocol.CreateTaskRequest{Workdir: b.app, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: prompt, ClientMsgID: "own_" + randHex(6)}
}

// begins is what a client does when the user picks device to for something from keeps.
func (l *lan) userBegins(from, to string, x protocol.Todo, change ...func(*protocol.CreateTaskRequest)) (protocol.Task, error) {
	ctx := context.Background()
	a, b := l.devs[from], l.devs[to]
	held, err := a.m.HandTodo(ctx, x.ID, protocol.TodoHand{Version: x.Version, DeviceID: "d_" + to})
	if err != nil {
		return protocol.Task{}, err
	}
	req := b.own("照任务板上写的做")
	req.TodoID, req.TodoDeviceID, req.TodoTaskID = x.ID, "d_"+from, held.Moving.TaskID
	for _, c := range change {
		c(&req)
	}
	task, err := b.m.CreateAs(ctx, Creator{}, req)
	if err != nil {
		// What the client asks for then: whether it is free again.
		_, _ = a.m.HandTodo(ctx, x.ID, protocol.TodoHand{})
	}
	return task, err
}

// The user picks another device to begin something: it goes along, and their click is the yes it needed.
func TestTheUserPicksAnotherDevice(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	x := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Text: ptr("先备份再删"), Major: ptr("收不回来")})
	task, err := l.userBegins("desk", "box", x)
	if err != nil {
		t.Fatal(err)
	}
	got, there := l.stored("box", x.ID)
	if !there || got.TaskID != task.ID || got.State != protocol.TodoDoing || !got.Approved || got.Major == "" || got.Text != "先备份再删" || got.AddedBy != nil || got.Project != box.app {
		t.Errorf("box has %v %+v", there, got)
	}
	eventuallyTrue(t, "desk lets go of it", func() bool { _, still := l.stored("desk", x.ID); return !still })
	box.wait(t, task.ID, protocol.TaskIdle)
	if got := box.at(t, x.ID); got.Shows != protocol.ColumnYou {
		t.Errorf("its result is nowhere: %+v", got)
	}
}

// It does not begin there: it is on the board here as before, and what was not agreed to is not.
func TestTheOtherDeviceCannotBeginIt(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	bad := func(r *protocol.CreateTaskRequest) {
		r.Worktree = &protocol.NewWorktree{Branch: "feat/x", Base: "no-such-branch"}
	}
	if _, err := l.userBegins("desk", "box", x, bad); err == nil {
		t.Fatal("it began")
	}
	eventuallyTrue(t, "it is free again", func() bool { got, there := l.stored("desk", x.ID); return there && got.Moving == nil })
	if got := desk.at(t, x.ID); got.Approved || got.State != protocol.TodoNext || got.Wait != protocol.WaitMajor {
		t.Errorf("%+v", got)
	}
	if _, there := l.stored("box", x.ID); there {
		t.Error("box has it")
	}

	x = desk.at(t, x.ID)
	if _, err := desk.m.HandTodo(ctx, x.ID, protocol.TodoHand{Version: x.Version - 1, DeviceID: "d_box"}); !isUserError(err) {
		t.Errorf("what the user did not see: %v", err)
	}
	// The client never went on: that is found out as well.
	if _, err := desk.m.HandTodo(ctx, x.ID, protocol.TodoHand{Version: x.Version, DeviceID: "d_box"}); err != nil {
		t.Fatal(err)
	}
	still(t, "it was taken back before anybody could fetch it", func() bool { got, _ := l.stored("desk", x.ID); return got.Moving != nil })
	if _, err := desk.m.HandTodo(ctx, x.ID, protocol.TodoHand{}); err != nil {
		t.Fatal(err)
	}
	if got := desk.at(t, x.ID); got.Moving != nil || got.Approved {
		t.Errorf("%+v", got)
	}
	// What was put aside is that again.
	aside := desk.next(t, desk.app, "换个皮肤", protocol.TodoChange{State: ptr(protocol.TodoLater)})
	if _, err := l.userBegins("desk", "box", aside, bad); err == nil {
		t.Fatal("it began")
	}
	eventuallyTrue(t, "it is put aside again", func() bool {
		got, _ := l.stored("desk", aside.ID)
		return got.Moving == nil && got.State == protocol.TodoLater
	})
}

// The user begins on another device what waits in line for the boss: it need not see to that any more.
func TestTheBossHearsWhatTheUserBeganElsewhere(t *testing.T) {
	l := movers(t)
	desk := l.devs["desk"]
	desk.hands(t, 1)
	desk.give(t, "首页加速", goesOn)
	id := desk.give(t, "会员年付", "写清楚省了多少")
	if id == "" {
		t.Fatal("it did not wait")
	}
	if _, err := l.userBegins("desk", "box", desk.at(t, id)); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "the boss knows", func() bool { return desk.noticed(t, "已经在「box」上开始，不再排队") == 1 })
	if got, there := l.stored("box", id); !there || got.Queue != nil {
		t.Errorf("box has %v %+v", there, got)
	}
}

// Nobody gets something by saying it was handed to them, and it goes to no device that may not have it or would lose it.
func TestHandingOverKeepsToTheRules(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	x := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	forged := box.own("做")
	forged.TodoID, forged.TodoDeviceID, forged.TodoTaskID = x.ID, "d_desk", "t_0123456789abcdef01234567"
	if _, err := box.m.CreateAs(ctx, Creator{}, forged); err == nil {
		t.Error("taken without being handed over")
	}
	if _, err := box.m.CreateAs(ctx, Creator{UserID: "guest"}, forged); !errors.Is(err, ErrBoardOwnerOnly) {
		t.Errorf("a guest: %v", err)
	}
	if got := desk.at(t, x.ID); got.Moving != nil || got.Approved {
		t.Errorf("%+v", got)
	}
	if n := len(box.workers(t)); n != 0 {
		t.Errorf("%d tasks", n)
	}
	to := func(device string) error {
		_, err := desk.m.HandTodo(ctx, x.ID, protocol.TodoHand{Version: desk.at(t, x.ID).Version, DeviceID: device})
		return err
	}
	refused(t, "nobody", to("d_nowhere"), "不在账号里")
	l.set(l.off, "box", true)
	refused(t, "off", to("d_box"), "离线")
	l.set(l.off, "box", false)
	l.set(l.old, "box", true)
	refused(t, "an older one", to("d_box"), "旧版")
	l.set(l.old, "box", false)
	l.limit("d_desk")
	refused(t, "one that may not have it", to("d_box"), "不能做")
	if got := desk.at(t, x.ID); got.Moving != nil || got.Approved {
		t.Errorf("%+v", got)
	}
}

// A task takes something from the board of another device, when it is for a project here.
func TestATaskTakesWhatAnotherDeviceKeeps(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	box.workdir = box.app
	worker := box.create(t, protocol.PermissionAuto, "看看有什么要做的")
	box.wait(t, worker.ID, protocol.TaskIdle)
	take := func(id string) (string, error) {
		return box.call(worker.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: id})
	}
	major := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Major: ptr("收不回来")})
	_, err := take(major.ID)
	refused(t, "major", err, "要等用户批准")
	if got := desk.at(t, major.ID); got.Moving != nil || got.State != protocol.TodoNext {
		t.Errorf("%+v", got)
	}
	theirs := desk.next(t, desk.blog, "写一篇文章", protocol.TodoChange{})
	_, err = take(theirs.ID)
	refused(t, "another boss's", err, "没有")

	junction := l.project("desk", "junction", junctionRepo, "work")
	apart := desk.next(t, junction, "换头图", protocol.TodoChange{})
	_, err = take(apart.ID)
	refused(t, "for a project that is not here", err, "不在这台设备上，要由那台做")

	x := desk.next(t, desk.app, "首页换个颜色", protocol.TodoChange{Text: ptr("深一点")})
	l.set(l.old, "desk", true)
	l.set(l.hub, "desk", true)
	_, err = take(x.ID)
	refused(t, "an older one", err, "旧版，拿不过来")
	l.set(l.old, "desk", false)
	for _, id := range []string{apart.ID, x.ID} {
		if got, there := l.stored("desk", id); !there || got.Moving != nil {
			t.Errorf("%v %+v", there, got)
		}
	}
	out, err := take(x.ID)
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "归你做了", "深一点")
	got, there := l.stored("box", x.ID)
	if !there || got.TaskID != worker.ID || got.State != protocol.TodoDoing || got.AddedBy != nil || got.Project != box.app {
		t.Errorf("%+v", got)
	}
	eventuallyTrue(t, "desk lets go of it", func() bool { _, still := l.stored("desk", x.ID); return !still })
	if _, err := take(x.ID); err != nil {
		t.Errorf("once more: %v", err)
	}
}

// The device that keeps something looks for itself whether it may go, whatever the other one says.
func TestWhatIsKeptIsNotGivenToAnybody(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk := l.devs["desk"]
	from := func(category string, role protocol.TaskRole) kin {
		return kin{owner: true, role: role, category: category, device: "d_box"}
	}
	x := desk.next(t, desk.app, "首页换个颜色", protocol.TodoChange{})
	take := protocol.TodoHandover{Ask: protocol.HandoverTake, TodoID: x.ID, TaskID: "t_0123456789abcdef01234567"}
	_, err := desk.m.handover(ctx, from("personal", ""), "", take)
	refused(t, "another boss's", err, "没有")
	at := desk.create(t, protocol.PermissionAuto, goesOn)
	if _, err := desk.opt.Store.ChangeTodo(ctx, x.ID, 0, func(t *protocol.Todo) error { t.LastTaskID = at.ID; return nil }); err != nil {
		t.Fatal(err)
	}
	_, err = desk.m.handover(ctx, from("work", ""), "", take)
	refused(t, "one that is at it again", err, "又在做了")
	if got, _ := l.stored("desk", x.ID); got.Moving != nil {
		t.Errorf("%+v", got)
	}

	// On its way by a boss, only that boss's device may fetch it.
	y := desk.weighty(t)
	task := l.onItsWay(y)
	_, err = desk.m.handover(ctx, from("personal", protocol.RoleBoss), "", protocol.TodoHandover{Ask: protocol.HandoverGive, TodoID: y.ID, TaskID: task})
	refused(t, "for another boss", err, "不是交给这台设备的")
}

// Two devices reach for the same thing at once: one has it.
func TestTwoTakeItAtOnce(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	box.workdir, desk.workdir = box.app, desk.app
	there, here := box.create(t, protocol.PermissionAuto, "看看"), desk.create(t, protocol.PermissionAuto, "看看")
	box.wait(t, there.ID, protocol.TaskIdle)
	desk.wait(t, here.ID, protocol.TaskIdle)
	x := desk.next(t, desk.app, "首页换个颜色", protocol.TodoChange{})
	var wg sync.WaitGroup
	var a, b error
	wg.Go(func() {
		_, a = box.call(there.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
	})
	wg.Go(func() {
		_, b = desk.call(here.ID, protocol.AgentHubRequest{Action: protocol.HubTodoTake, TodoID: x.ID})
	})
	wg.Wait()
	if (a == nil) == (b == nil) {
		t.Fatalf("there: %v, here: %v", a, b)
	}
	eventuallyTrue(t, "it is in one place", func() bool {
		_, d := l.stored("desk", x.ID)
		_, o := l.stored("box", x.ID)
		return d != o && o == (a == nil)
	})
}

// What another device keeps waits in line as well: it comes to where the boss is, whole, and begins when there is room.
func TestWhatAnotherDeviceKeepsWaitsInLine(t *testing.T) {
	ctx := context.Background()
	l := one(t, "desk", "box")
	junction := l.project("box", "junction", junctionRepo, "work")
	desk, box := l.devs["desk"], l.devs["box"]
	desk.opt.AskGrace, desk.opt.LineRetry, desk.opt.LineEvery = time.Nanosecond, 50*time.Millisecond, 50*time.Millisecond
	l.restart("desk")
	desk.m.Seen(ctx)
	desk.hands(t, 1)
	desk.give(t, "首页加速", goesOn)
	x := box.next(t, junction, "首页换头图", protocol.TodoChange{Text: ptr("换成秋天的")})
	// The user took it back once: that only they end it goes along.
	if _, err := box.opt.Store.ChangeTodo(ctx, x.ID, 0, func(t *protocol.Todo) error { t.Kept = true; return nil }); err != nil {
		t.Fatal(err)
	}
	give := protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: x.ID, Text: "换掉头图"}
	out, err := l.boss("desk", give)
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "已排队", x.ID)
	got, here := l.stored("desk", x.ID)
	if !here || !lined(got) || !got.Kept || got.Text != "换成秋天的" || got.AddedBy != nil || got.Place == nil || got.Place.Name != "junction" {
		t.Errorf("desk has %v %+v", here, got)
	}
	eventuallyTrue(t, "box lets go of it", func() bool { _, still := l.stored("box", x.ID); return !still })
	desk.stop(t, "首页加速")
	t.Cleanup(func() {
		if t.Failed() {
			got, here := l.stored("desk", x.ID)
			t.Logf("desk has %v %+v queue %+v; at work %+v", here, got, got.Queue, desk.atHand(t))
		}
	})
	eventuallyTrue(t, "it is done on box", func() bool {
		got, there := l.stored("box", x.ID)
		return there && got.TaskID != "" && got.Project == junction && got.AddedBy == nil
	})
	if n := len(l.children("box", "desk")); n != 1 {
		t.Errorf("%d tasks", n)
	}

	// What the user took out of the line is not put in one again unasked.
	desk.give(t, "再加速", goesOn)
	z := box.next(t, junction, "页脚换字体", protocol.TodoChange{})
	if _, err := box.opt.Store.ChangeTodo(ctx, z.ID, 0, func(t *protocol.Todo) error { t.Queue = &protocol.TodoQueue{Off: true}; return nil }); err != nil {
		t.Fatal(err)
	}
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: z.ID, Text: "换掉"})
	refused(t, "taken out by the user", err, "用户取消了")
	if got := box.at(t, z.ID); got.Moving != nil {
		t.Errorf("%+v", got)
	}

	// An older one keeps its own, as before.
	y := box.next(t, junction, "页脚加电话", protocol.TodoChange{})
	l.set(l.old, "box", true)
	l.set(l.hub, "box", true)
	_, err = l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, TodoID: y.ID, Text: "加上"})
	if err == nil || !strings.Contains(err.Error(), "还不能排队") {
		t.Errorf("an older one: %v", err)
	}
	if _, err := box.opt.Store.Todo(ctx, y.ID); errors.Is(err, store.ErrNoTodo) {
		t.Error("it is gone from there")
	}
}

// halting is an agent that begins nothing while armed: it says so on begun and waits for what hold has.
type halting struct {
	agent.Adapter
	armed *atomic.Bool
	begun chan struct{}
	hold  chan error
}

func halt(a agent.Adapter) halting {
	return halting{a, new(atomic.Bool), make(chan struct{}, 4), make(chan error)}
}

func (h halting) Start(ctx context.Context, spec agent.SessionSpec) (agent.Session, error) {
	if h.armed.Load() {
		h.begun <- struct{}{}
		if err := <-h.hold; err != nil {
			return nil, err
		}
	}
	return h.Adapter.Start(ctx, spec)
}

// cutShort has the user begin x on box, which stops before the task is made and has not begun anew yet.
func (l *lan) cutShort(x protocol.Todo) (task string) {
	l.t.Helper()
	box := l.devs["box"]
	real := box.opt.Adapters
	h := halt(real[0])
	box.opt.Adapters, box.opt.LineEvery = []agent.Adapter{h}, 50*time.Millisecond
	l.restart("box")
	h.armed.Store(true)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		_, _ = l.userBegins("desk", "box", x)
	}()
	<-h.begun
	got, _ := l.stored("box", x.ID)
	// What still hangs there ends with the test.
	l.t.Cleanup(func() { h.hold <- errors.New("stopped"); <-gone })
	box.opt.Adapters = real
	return got.TaskID
}

// box is stopped while it makes the task the user began something with: once back it goes on by itself, once.
func TestWhatTheUserBeganGoesOnAfterARestart(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	x := desk.next(t, desk.app, "删掉旧的登录方式", protocol.TodoChange{Text: ptr("先备份再删"), Major: ptr("收不回来")})
	task := l.cutShort(x)
	l.restart("box")
	eventuallyTrue(t, "it is done there", func() bool {
		got, err := box.m.Task(context.Background(), task)
		return err == nil && got.Status == protocol.TaskIdle
	})
	got, there := l.stored("box", x.ID)
	if !there || got.TaskID != task || got.State != protocol.TodoDoing || !got.Approved || got.Project != box.app {
		t.Errorf("box has %v %+v", there, got)
	}
	eventuallyTrue(t, "desk lets go of it", func() bool { _, still := l.stored("desk", x.ID); return !still })
	l.restart("box")
	n := 0
	for _, ev := range box.events(t, task) {
		if ev.Type == protocol.EventUserMessage {
			n++
		}
	}
	all, err := box.m.Tasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || len(slices.DeleteFunc(all, func(x protocol.Task) bool { return x.Role.Bossy() })) != 1 {
		t.Errorf("%d messages, tasks %+v", n, all)
	}
}

// The agent does not begin on box: nothing of it stays there, so that it can be begun again.
func TestWhatTheAgentDoesNotBeginComesBack(t *testing.T) {
	l := movers(t)
	desk, box := l.devs["desk"], l.devs["box"]
	h := halt(box.opt.Adapters[0])
	box.opt.Adapters = []agent.Adapter{h}
	l.restart("box")
	h.armed.Store(true)
	x := desk.next(t, desk.app, "换个首页", protocol.TodoChange{})
	go func() { h.hold <- errors.New("no agent") }()
	if _, err := l.userBegins("desk", "box", x); err == nil {
		t.Fatal("it began")
	}
	h.armed.Store(false)
	eventuallyTrue(t, "it is free again", func() bool { got, there := l.stored("desk", x.ID); return there && got.Moving == nil })
	if got, there := l.stored("box", x.ID); there {
		t.Errorf("box has %+v", got)
	}
}

// The other device never took it, and the client that would have asked is gone: the thing says so.
func TestWhatNeverArrivedSaysSo(t *testing.T) {
	ctx := context.Background()
	l := movers(t)
	desk := l.devs["desk"]
	x := desk.next(t, desk.app, "换个首页", protocol.TodoChange{Note: ptr("月底前")})
	if _, err := desk.m.HandTodo(ctx, x.ID, protocol.TodoHand{Version: x.Version, DeviceID: "d_box"}); err != nil {
		t.Fatal(err)
	}
	if _, err := desk.opt.Store.ChangeMoving(ctx, x.ID, 0, func(t *protocol.Todo) error {
		mv := *t.Moving
		mv.At = time.Now().Add(-2 * handedFor).UTC().Format(time.RFC3339Nano)
		t.Moving = &mv
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "it is free again", func() bool { got, _ := l.stored("desk", x.ID); return got.Moving == nil && got.Note != "月底前" })
	got := desk.at(t, x.ID)
	mentions(t, got.Note, "没有开始", "「box」", "再点一次", "月底前")
	// Once it begins that is over.
	if _, err := desk.m.StartTodo(ctx, x.ID, got.Version); err != nil {
		t.Fatal(err)
	}
	if got := desk.at(t, x.ID); got.Note != "月底前" {
		t.Errorf("%q", got.Note)
	}
}
