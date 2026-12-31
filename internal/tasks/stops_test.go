package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// busyChild is a task the boss gave work to, in the middle of it.
func (h *hubEnv) busyChild(t *testing.T) protocol.Task {
	t.Helper()
	child := h.begin(t, protocol.PermissionAll, "[[slow 20000]]", lineage{parent: h.boss.ID})
	h.waitStreaming(t, child.ID)
	return child
}

func (h *hubEnv) stop(t *testing.T, id string) {
	t.Helper()
	h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: id})
}

func (h *hubEnv) steerTo(t *testing.T, id, text string) string {
	t.Helper()
	return h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text, Steer: true})
}

func (h *hubEnv) tellTo(t *testing.T, id, text string) string {
	t.Helper()
	return h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text})
}

// got is what a task was given after its first message, each by the last line of it.
func (h *hubEnv) got(t *testing.T, id string) []string {
	t.Helper()
	var out []string
	for i, s := range h.userTexts(t, id) {
		if i == 0 {
			continue
		}
		out = append(out, s[strings.LastIndex(s, "\n")+1:])
	}
	return out
}

func (h *hubEnv) waitGot(t *testing.T, id string, want ...string) {
	t.Helper()
	eventuallyTrue(t, strings.Join(want, ", "), func() bool { return len(h.got(t, id)) >= len(want) })
	h.wait(t, id, protocol.TaskIdle)
	h.staysAt(t, id, protocol.TaskIdle, want...)
	if q := queuedTexts(t, h.env, id); len(q) != 0 {
		t.Fatalf("still queued: %q", q)
	}
}

// staysAt checks that a task does nothing more for a while.
func (h *hubEnv) staysAt(t *testing.T, id string, s protocol.TaskStatus, want ...string) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	if got := h.got(t, id); h.is(t, id) != s || !slices.Equal(got, want) {
		t.Fatalf("%s, given %q; want %s and %q", h.is(t, id), got, s, want)
	}
}

func mentions(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%q does not say %q", text, w)
		}
	}
}

func TestStoppedByTheBossGoesOnWithItsNextMessages(t *testing.T) {
	h := newHub(t)
	child := h.busyChild(t)
	h.stop(t, child.ID)
	h.wait(t, child.ID, protocol.TaskInterrupted)
	h.waitTold(t, h.boss.ID, 1)
	h.staysAt(t, child.ID, protocol.TaskInterrupted)
	mentions(t, h.tellTo(t, child.ID, "改右边"), "已送到，它开始处理了")
	h.waitGot(t, child.ID, "改右边")
	h.waitTold(t, h.boss.ID, 2)
	// That it was once stopped says nothing about later ones.
	h.tellTo(t, child.ID, "再改改")
	h.waitGot(t, child.ID, "改右边", "再改改")
}

func TestMessagesRightAfterTheStopAreTakenUpInOrder(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	h.stop(t, child.ID)
	// The turn is not over yet.
	for _, s := range []string{"一", "二"} {
		mentions(t, h.apartTo(t, child.ID, s), "正在停下", "不用再发")
	}
	h.staysAt(t, child.ID, protocol.TaskRunning)
	turnDone := protocol.Event{Type: protocol.EventTurnDone, IsError: true}
	ad.sess.events <- turnDone
	eventuallyTrue(t, "the first is taken up", func() bool { return len(h.got(t, child.ID)) == 1 })
	h.staysAt(t, child.ID, protocol.TaskRunning, "一")
	turnDone.IsError = false
	ad.sess.events <- turnDone
	eventuallyTrue(t, "the second is taken up", func() bool { return len(h.got(t, child.ID)) == 2 })
	ad.sess.events <- turnDone
	h.waitGot(t, child.ID, "一", "二")
}

// An agent that does not listen to the stop is killed, which ends the turn in another place.
func TestGoesOnThoughItsProcessHadToBeKilled(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	first := ad.sess
	h.stop(t, child.ID)
	h.tellTo(t, child.ID, "一")
	eventuallyTrue(t, "a new process takes it up", func() bool { return len(h.got(t, child.ID)) == 1 })
	h.staysAt(t, child.ID, protocol.TaskRunning, "一")
	ct, err := h.m.lock(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer ct.mu.Unlock()
	if ct.sess == first {
		t.Fatal("the old process is still there")
	}
}

// scriptedHub is a boss and a task it gave work to that say and do only what the test has them.
func scriptedHub(t *testing.T, ad *scriptedAdapter) (*hubEnv, protocol.Task) {
	t.Helper()
	e := setup(t, ad)
	e.m.Close()
	e.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	e.opt.ReportDelay = 20 * time.Millisecond
	e.m = e.newManager(t)
	h := &hubEnv{env: e}
	h.boss = h.begin(t, protocol.PermissionAuto, "安排事情", lineage{role: protocol.RoleBoss})
	ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	child := h.begin(t, protocol.PermissionAll, "干活", lineage{parent: h.boss.ID})
	return h, child
}

// inBackground stops the child of a scriptedHub while a command of its runs in the background; end has that be over,
// upon which its agent goes on by itself as Claude Code does.
func inBackground(t *testing.T, h *hubEnv, ad *scriptedAdapter, id string, stop func()) (end func()) {
	t.Helper()
	s := ad.sess
	s.events <- protocol.Event{Type: protocol.EventToolCall, Tool: "Bash", ToolUseID: "u"}
	s.events <- protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "u", AgentTaskID: "b", Background: true}
	h.waitEvent(t, id, "a command in the background", isType(protocol.EventTaskStarted))
	stop()
	s.events <- protocol.Event{Type: protocol.EventTurnDone, IsError: true}
	h.wait(t, id, protocol.TaskInterrupted)
	return func() {
		s.events <- protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "u", AgentTaskID: "b", StepStatus: protocol.StepCompleted}
		s.events <- protocol.Event{Type: protocol.EventAssistantText, Text: "命令跑完了"}
		s.events <- protocol.Event{Type: protocol.EventTurnDone}
	}
}

func TestDoesNotWaitForWhatRunsInTheBackground(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	inBackground(t, h, ad, child.ID, func() { h.stop(t, child.ID) })
	h.tellTo(t, child.ID, "先出图")
	h.staysAt(t, child.ID, protocol.TaskRunning, "先出图")
	ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	h.waitGot(t, child.ID, "先出图")
}

func TestStoppedByTheUserWaitsForTheUser(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	child := h.busyChild(t)
	if err := h.m.Interrupt(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	h.wait(t, child.ID, protocol.TaskInterrupted)
	mentions(t, h.tellTo(t, child.ID, "一"), "没有开始", "用户停下的", "先问用户", "“继续”")
	mentions(t, h.apartTo(t, child.ID, "二"), "用户停下的", "2 条")
	mentions(t, h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubRead, TaskID: child.ID}), "用户停下的", "2 条消息排着")
	h.staysAt(t, child.ID, protocol.TaskInterrupted)
	// So it does after a restart.
	h.restart(t)
	h.send(t, h.boss.ID, "你好")
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	mentions(t, h.apartTo(t, child.ID, "三"), "用户停下的", "3 条")
	h.staysAt(t, child.ID, protocol.TaskInterrupted)
	if _, paused := h.lastQueue(t, child.ID); !paused {
		t.Fatal("the user is not shown that the queue is held")
	}
	if err := h.m.ResumeQueue(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	h.waitGot(t, child.ID, "一", "二", "三")
	// The user had it go on: from here it is as ever.
	h.tellTo(t, child.ID, "四")
	h.waitGot(t, child.ID, "一", "二", "三", "四")
}

// Whoever comes first, the boss cannot make the user's stop its own.
func TestTheUsersStopOutweighsTheBosss(t *testing.T) {
	for _, first := range []string{"user", "boss"} {
		ad := &scriptedAdapter{}
		h, child := scriptedHub(t, ad)
		byUser := func() {
			if err := h.m.Interrupt(context.Background(), child.ID); err != nil {
				t.Fatal(err)
			}
		}
		if first == "user" {
			byUser()
			h.stop(t, child.ID)
			mentions(t, h.tellTo(t, child.ID, "一"), "用户停下的")
		} else {
			h.stop(t, child.ID)
			h.tellTo(t, child.ID, "一")
			byUser()
		}
		ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone, IsError: true}
		x := h.wait(t, child.ID, protocol.TaskInterrupted)
		h.staysAt(t, child.ID, protocol.TaskInterrupted)
		if x.LastError != "" {
			t.Errorf("%s first: it says %q", first, x.LastError)
		}
	}
}

// A command that ends in the background must not bring the message in by the back door.
func TestStoppedByTheUserStaysSoWhenTheAgentGoesOnByItself(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	end := inBackground(t, h, ad, child.ID, func() {
		if err := h.m.Interrupt(context.Background(), child.ID); err != nil {
			t.Fatal(err)
		}
	})
	h.tellTo(t, child.ID, "一")
	end()
	h.wait(t, child.ID, protocol.TaskIdle)
	h.staysAt(t, child.ID, protocol.TaskIdle)
	mentions(t, h.apartTo(t, child.ID, "二"), "用户停下的")
	h.staysAt(t, child.ID, protocol.TaskIdle)
}

func TestStoppedByTheBossGoesOnAfterARestart(t *testing.T) {
	for _, when := range []string{"the message comes later", "it was on its way"} {
		t.Run(when, func(t *testing.T) {
			h := newHub(t)
			child := h.busyChild(t)
			if when == "it was on its way" {
				ct, err := h.m.lock(child.ID)
				if err != nil {
					t.Fatal(err)
				}
				// riftd goes down before the turn has ended.
				h.m.closing.Store(true)
				ct.mu.Unlock()
				h.stop(t, child.ID)
				mentions(t, h.tellTo(t, child.ID, "一"), "正在停下")
				h.restart(t)
			} else {
				h.stop(t, child.ID)
				h.wait(t, child.ID, protocol.TaskInterrupted)
				h.restart(t)
				h.send(t, h.boss.ID, "你好")
				h.wait(t, h.boss.ID, protocol.TaskIdle)
				h.staysAt(t, child.ID, protocol.TaskInterrupted)
				h.tellTo(t, child.ID, "一")
			}
			h.waitGot(t, child.ID, "一")
			h.restart(t)
			h.staysAt(t, child.ID, protocol.TaskIdle, "一")
		})
	}
}

// Up to 0.1.6 nothing was noted of who stopped a task, and what waited was not shown as held.
func TestWhatWaitedBeforeTheUpdateIsNotDoneBySurprise(t *testing.T) {
	h := newHub(t)
	ctx := context.Background()
	child := h.busyChild(t)
	h.stop(t, child.ID)
	h.wait(t, child.ID, protocol.TaskInterrupted)
	h.waitTold(t, h.boss.ID, 1)
	if err := h.st.ClearStop(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	from := protocol.MessageFrom{TaskID: h.boss.ID, Title: "总管", Kind: protocol.MessageNote}
	q, err := h.st.EnqueueFrom(ctx, child.ID, "q_old", "以前的", []protocol.MessageFrom{from})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.AppendEvent(ctx, protocol.Event{TaskID: child.ID, Type: protocol.EventQueue, Queue: []protocol.QueuedMessage{q}}); err != nil {
		t.Fatal(err)
	}
	h.restart(t)
	h.queueIs(t, child.ID, true, "以前的")
	h.send(t, h.boss.ID, "你好")
	h.wait(t, h.boss.ID, protocol.TaskIdle)
	mentions(t, h.apartTo(t, child.ID, "新的"), "没有开始", "由任务「", "先问用户", "2 条")
	h.staysAt(t, child.ID, protocol.TaskInterrupted)
	if err := h.m.ResumeQueue(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	h.waitGot(t, child.ID, "以前的", "新的")
}

func TestSaysWhatElseKeepsATaskFromGoingOn(t *testing.T) {
	h := newHub(t)
	failed := h.begin(t, protocol.PermissionAll, "[[crash]]", lineage{parent: h.boss.ID})
	h.wait(t, failed.ID, protocol.TaskError)
	mentions(t, h.tellTo(t, failed.ID, "一"), "没有开始", "出错了", "先问用户")
	h.staysAt(t, failed.ID, protocol.TaskError)

	asking := h.begin(t, protocol.PermissionAsk, "[[bash ls]]", lineage{parent: h.boss.ID})
	h.wait(t, asking.ID, protocol.TaskWaiting)
	mentions(t, h.tellTo(t, asking.ID, "一"), "已经排队", "等用户处理")

	busy := h.busyChild(t)
	if out := h.tellTo(t, busy.ID, "一"); !strings.Contains(out, "做完这一轮") || out == oldQueued {
		t.Errorf("while it works: %q", out)
	}
}

func TestStoppedBeforeItEverBeganDoesItsFirstWorkFirst(t *testing.T) {
	h := newHub(t)
	h.withScript(t, "echo run >> runs; [ $(wc -l < runs) -gt 1 ] || sleep 20")
	child := h.begin(t, protocol.PermissionAll, "最初的", lineage{parent: h.boss.ID})
	eventuallyTrue(t, "the script runs", func() bool { return h.runs(t) == 1 })
	h.stop(t, child.ID)
	if x := h.wait(t, child.ID, protocol.TaskInterrupted); !strings.Contains(x.LastError, "由任务「") {
		t.Errorf("it says %q", x.LastError)
	}
	mentions(t, h.tellTo(t, child.ID, "新的"), "先做最初的要求")
	h.waitGot(t, child.ID, "新的")
	if h.userTexts(t, child.ID)[0] != "最初的" || h.runs(t) != 2 {
		t.Fatalf("given %q after %d runs", h.userTexts(t, child.ID), h.runs(t))
	}
}

func TestStoppedFromAnotherDevice(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	ctx := context.Background()
	desk, box := l.devs["desk"], l.devs["box"]
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	id := l.children("box", "desk")[0].ID
	box.wait(t, id, protocol.TaskIdle)
	away := func() bool {
		a, ok, err := desk.opt.Store.AwayTask(ctx, id)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return a.Busy
	}
	eventuallyTrue(t, "desk hears of it", func() bool { return !away() })
	send := func(text string) string {
		t.Helper()
		out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	busy := func() {
		t.Helper()
		box.send(t, id, "[[slow 20000]]")
		box.wait(t, id, protocol.TaskRunning)
	}

	busy()
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStop, TaskID: id}); err != nil {
		t.Fatal(err)
	}
	box.wait(t, id, protocol.TaskInterrupted)
	mentions(t, send("一"), "已送到，它开始处理了")
	box.waitGot(t, id, "[[slow 20000]]", "一")
	eventuallyTrue(t, "desk hears of that, too", func() bool { return !away() })

	busy()
	if err := box.m.Interrupt(ctx, id); err != nil {
		t.Fatal(err)
	}
	box.wait(t, id, protocol.TaskInterrupted)
	mentions(t, send("二"), "用户停下的", "先问用户")
	box.staysAt(t, id, protocol.TaskInterrupted, "[[slow 20000]]", "一", "[[slow 20000]]")
	if away() {
		t.Error("what waits for the user counts as being at work")
	}
}

// oldPeers are devices with a riftd that says the same whatever keeps a message waiting.
type oldPeers struct{ peerOf }

func (p oldPeers) Call(ctx context.Context, device string, c protocol.HubCall) (protocol.HubAnswer, error) {
	ans, err := p.peerOf.Call(ctx, device, c)
	if c.Request.Action == protocol.HubMessage {
		ans = protocol.HubAnswer{Text: oldQueued}
	}
	return ans, err
}

func TestAnOlderDeviceIsNotTakenAtItsWord(t *testing.T) {
	l := newLan(t, "desk", "box")
	l.has("box", docs)
	l.devs["desk"].opt.Peers = oldPeers{peerOf{l, "desk"}}
	l.restart("desk")
	if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "查文档", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
		t.Fatal(err)
	}
	id := l.children("box", "desk")[0].ID
	out, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: "一"})
	if err != nil {
		t.Fatal(err)
	}
	mentions(t, out, "「box」上的 Rift 是旧版", "read_task")
}
