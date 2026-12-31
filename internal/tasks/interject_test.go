package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func (h *hubEnv) takeBack(t *testing.T, id, text string, steer bool) string {
	t.Helper()
	return h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text, Withdraw: true, Steer: steer})
}

func waitsAre(t *testing.T, h *hubEnv, id string, want ...string) {
	t.Helper()
	got := queuedTexts(t, h.env, id)
	for i := range got {
		got[i] = got[i][strings.LastIndex(got[i], "\n")+1:]
	}
	if !slices.Equal(got, want) {
		t.Fatalf("queued %q, want %q", got, want)
	}
}

func leavesOut(t *testing.T, text string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(text, w) {
			t.Errorf("%q says %q", text, w)
		}
	}
}

func TestTheBossSpeaksIntoTheTurn(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	h.enqueue(t, child.ID, "用户排着的")
	leavesOut(t, h.tellTo(t, child.ID, "旧的"), "插话", "更早发的")
	mentions(t, h.steerTo(t, child.ID, "新的"), "已经插话", "1 条也按先后")
	// The older one must not come after the newer; what the user queued still waits.
	h.staysAt(t, child.ID, protocol.TaskRunning, "旧的", "新的")
	waitsAre(t, h, child.ID, "用户排着的")
	if n := len(find(h.events(t, child.ID), protocol.EventTurnDone)); n != 0 {
		t.Fatalf("%d turns are over", n)
	}
	for _, ev := range h.told(t, child.ID) {
		if len(ev.From) != 1 || ev.From[0].TaskID != h.boss.ID || !ev.From[0].Steered {
			t.Errorf("the conversation does not show who said it, and how: %+v", ev.From)
		}
	}
	mentions(t, h.steerTo(t, child.ID, "再新的"), "已经插话")
	h.staysAt(t, child.ID, protocol.TaskRunning, "旧的", "新的", "再新的")
}

func TestQueueingStaysWhatAMessageDoes(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	mentions(t, h.tellTo(t, child.ID, "一"), "已经排队，它做完这一轮就会看到")
	mentions(t, h.apartTo(t, child.ID, "二"), "已经排队", "更早发的 1 条")
	h.staysAt(t, child.ID, protocol.TaskRunning)
	waitsAre(t, h, child.ID, "一", "二")
	ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	eventuallyTrue(t, "the first is taken up", func() bool { return len(h.got(t, child.ID)) == 1 })
	if ev := h.told(t, child.ID)[0]; ev.From[0].Steered {
		t.Error("it shows as said into the turn")
	}
}

func TestTheBossTakesBackWhatWasNotSeen(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	h.enqueue(t, child.ID, "用户排着的")
	h.tellTo(t, child.ID, "发错的")
	h.apartTo(t, child.ID, "也错的")
	mentions(t, h.takeBack(t, child.ID, "", false), "已撤回", "2 条")
	waitsAre(t, h, child.ID, "用户排着的")
	mentions(t, h.takeBack(t, child.ID, "", false), "没有可撤回的")
	h.staysAt(t, child.ID, protocol.TaskRunning)

	h.tellTo(t, child.ID, "又错的")
	mentions(t, h.takeBack(t, child.ID, "对的", true), "已撤回", "1 条", "已经插话")
	h.staysAt(t, child.ID, protocol.TaskRunning, "对的")
	mentions(t, h.takeBack(t, child.ID, "更对的", true), "没有可撤回的", "已经插话")
	h.staysAt(t, child.ID, protocol.TaskRunning, "对的", "更对的")
	waitsAre(t, h, child.ID, "用户排着的")
}

func TestSpeakingToATaskThatWaitsForTheUser(t *testing.T) {
	h := newHub(t)
	asking := h.begin(t, protocol.PermissionAsk, "[[bash ls]]", lineage{parent: h.boss.ID})
	rid := waitingRequest(t, h.env, asking.ID)
	h.tellTo(t, asking.ID, "旧的")
	h.handedBack(t, h.boss.ID, protocol.AgentHubRequest{TaskID: asking.ID, Text: "新的", Steer: true}, "旧的")
	h.staysAt(t, asking.ID, protocol.TaskWaiting)
	out := h.takeBack(t, asking.ID, "新的", true)
	mentions(t, out, "已撤回", "1 条", "没能立即插话，改成了排队", "等用户处理")
	leavesOut(t, out, "已经插话")
	if _, err := h.m.Respond(context.Background(), asking.ID, rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}); err != nil {
		t.Fatal(err)
	}
	h.waitGot(t, asking.ID, "新的")
}

// Not while it stops, not once it has, and not when its agent goes on by itself about a command in the background.
func TestSpeakingDoesNotUndoTheUsersStop(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	held := func(text string) {
		t.Helper()
		out := h.must(t, h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: text, Steer: true, Apart: true})
		mentions(t, out, "没有开始", "用户停下的", "先问用户")
		leavesOut(t, out, "已经插话")
	}
	end := inBackground(t, h, ad, child.ID, func() {
		if err := h.m.Interrupt(context.Background(), child.ID); err != nil {
			t.Fatal(err)
		}
		held("一")
	})
	held("二")
	h.staysAt(t, child.ID, protocol.TaskInterrupted)
	ad.sess.events <- protocol.Event{Type: protocol.EventAssistantText, Text: "还在说"}
	h.wait(t, child.ID, protocol.TaskRunning)
	held("三")
	h.staysAt(t, child.ID, protocol.TaskRunning)
	end()
	h.wait(t, child.ID, protocol.TaskIdle)
	h.staysAt(t, child.ID, protocol.TaskIdle)
	waitsAre(t, h, child.ID, "一", "二", "三")
}

func TestSpeakingToATaskThatIsNotAtWork(t *testing.T) {
	h := newHub(t)
	failed := h.begin(t, protocol.PermissionAll, "[[crash]]", lineage{parent: h.boss.ID})
	h.wait(t, failed.ID, protocol.TaskError)
	out := h.steerTo(t, failed.ID, "一")
	mentions(t, out, "没有开始", "出错了")
	leavesOut(t, out, "已经插话")
	h.staysAt(t, failed.ID, protocol.TaskError)

	done := h.begin(t, protocol.PermissionAll, "hi", lineage{parent: h.boss.ID})
	h.wait(t, done.ID, protocol.TaskIdle)
	out = h.steerTo(t, done.ID, "一")
	mentions(t, out, "已送到，它开始处理了")
	leavesOut(t, out, "已经插话")
	h.waitGot(t, done.ID, "一")
}

func TestSpeakingToATaskTheBossIsStopping(t *testing.T) {
	for _, back := range []bool{false, true} {
		ad := &scriptedAdapter{}
		h, child := scriptedHub(t, ad)
		h.stop(t, child.ID)
		mentions(t, h.steerTo(t, child.ID, "改右边"), "没能立即插话", "正在停下")
		if back {
			// Then there is nothing left to go on with.
			mentions(t, h.takeBack(t, child.ID, "", false), "已撤回")
		} else {
			h.staysAt(t, child.ID, protocol.TaskRunning)
		}
		ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone, IsError: true}
		if back {
			h.wait(t, child.ID, protocol.TaskInterrupted)
			h.staysAt(t, child.ID, protocol.TaskInterrupted)
			mentions(t, h.tellTo(t, child.ID, "改左边"), "已送到")
			h.staysAt(t, child.ID, protocol.TaskRunning, "改左边")
			continue
		}
		eventuallyTrue(t, "it goes on", func() bool { return len(h.got(t, child.ID)) == 1 })
		h.staysAt(t, child.ID, protocol.TaskRunning, "改右边")
	}
}

func TestSpeakingToATaskStillBeingPrepared(t *testing.T) {
	h := newHub(t)
	h.withScript(t, "echo run >> runs; sleep 2")
	child := h.begin(t, protocol.PermissionAll, "最初的", lineage{parent: h.boss.ID})
	eventuallyTrue(t, "the script runs", func() bool { return h.runs(t) == 1 })
	out := h.steerTo(t, child.ID, "新的")
	mentions(t, out, "没能立即插话")
	leavesOut(t, out, "已经插话")
	h.waitGot(t, child.ID, "新的")
	if first := h.userTexts(t, child.ID)[0]; first != "最初的" {
		t.Fatalf("it began with %q", first)
	}
}

func TestWhatDoesNotGetIntoTheTurnIsKept(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	ad.sess.send = func() error { return errors.New("broken pipe") }
	_, err := h.call(h.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "新的", Steer: true})
	refused(t, "it did not take it", err, "没能插进去")
	waitsAre(t, h, child.ID, "新的")
	if _, paused := h.lastQueue(t, child.ID); !paused {
		t.Error("the user is not shown that it waits")
	}
}

func TestOnlyABossSpeaksIntoATurn(t *testing.T) {
	ad := &scriptedAdapter{}
	h, child := scriptedHub(t, ad)
	other := h.begin(t, protocol.PermissionAll, "另一件", lineage{parent: h.boss.ID})
	write := protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child.ID, Text: "我在改登录", Steer: true}
	mentions(t, h.must(t, other.ID, write), "只有总管能立即插话", "已经排队")
	h.staysAt(t, child.ID, protocol.TaskRunning)
	write.Withdraw, write.Text = true, "改成这样"
	mentions(t, h.must(t, other.ID, write), "已撤回", "只有总管能立即插话")
	h.staysAt(t, child.ID, protocol.TaskRunning)
	waitsAre(t, h, child.ID, "改成这样")
	// Nor does the boss take back what another wrote.
	mentions(t, h.takeBack(t, child.ID, "", false), "没有可撤回的")
	waitsAre(t, h, child.ID, "改成这样")
}

func TestSpeakingIntoAnothersTaskNeedsItsOwnYes(t *testing.T) {
	ad := &scriptedAdapter{}
	h, _ := scriptedHub(t, ad)
	mine := h.create(t, protocol.PermissionAll, "用户自己开的")
	steer := protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: mine.ID, Text: "停一下", Steer: true}
	allow := func(input map[string]any) {
		bt, _ := h.m.get(h.boss.ID)
		bt.mu.Lock()
		defer bt.mu.Unlock()
		input["task_id"] = mine.ID
		h.m.approveHub(bt, "mcp__rift__message_task", input)
	}
	_, err := h.call(h.boss.ID, steer)
	refused(t, "unasked", err, "批准")
	allow(map[string]any{"text": "注意"})
	_, err = h.call(h.boss.ID, steer)
	refused(t, "with a yes to a message that waits its turn", err, "批准")
	h.staysAt(t, mine.ID, protocol.TaskRunning)
	allow(map[string]any{"text": "停一下", "steer": true})
	mentions(t, h.must(t, h.boss.ID, steer), "已经插话")
	h.staysAt(t, mine.ID, protocol.TaskRunning, "停一下")
	_, err = h.call(h.boss.ID, steer)
	refused(t, "a second time", err, "批准")
}

// deafPeers are devices with a riftd that knows neither how to steer nor how to take back.
type deafPeers struct{ peerOf }

func (p deafPeers) Call(ctx context.Context, device string, c protocol.HubCall) (protocol.HubAnswer, error) {
	c.Request.Steer, c.Request.Withdraw, c.Caller.Merges = false, false, false
	return p.peerOf.Call(ctx, device, c)
}

func TestSpeakingToATaskOnAnotherDevice(t *testing.T) {
	for _, old := range []bool{false, true} {
		l := newLan(t, "desk", "box")
		l.has("box", docs)
		if old {
			l.set(l.old, "box", true)
			l.set(l.hub, "box", true)
			l.devs["desk"].opt.Peers = deafPeers{peerOf{l, "desk"}}
			l.restart("desk")
		}
		if _, err := l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[slow 20000]]", Project: "app", Needs: []string{"mcp:docs"}}); err != nil {
			t.Fatal(err)
		}
		box, id := l.devs["box"], l.children("box", "desk")[0].ID
		box.waitStreaming(t, id)
		say := func(text string, steer, withdraw bool) (string, error) {
			return l.boss("desk", protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: id, Text: text, Steer: steer, Withdraw: withdraw})
		}
		must := func(text string, steer, withdraw bool) string {
			t.Helper()
			out, err := say(text, steer, withdraw)
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		must("错的", false, false)
		if old {
			_, err := say("", false, true)
			refused(t, "an older Rift", err, "没有撤回：「box」上的 Rift 是旧版")
			mentions(t, must("对的", true, true), "已经排队", "不能立即插话", "没有撤回")
			waitsAre(t, box.hubEnv, id, "错的", "对的")
			continue
		}
		mentions(t, must("", false, true), "已撤回", "1 条")
		must("又错的", false, false)
		out := must("对的", true, true)
		mentions(t, out, "已撤回", "已经插话")
		leavesOut(t, out, "旧版")
		if got := box.got(t, id); !slices.Equal(got, []string{"对的"}) {
			t.Errorf("given %q", got)
		}
		waitsAre(t, box.hubEnv, id)
		if ev := box.told(t, id)[1]; !ev.From[0].Steered || ev.From[0].DeviceID != "d_desk" {
			t.Errorf("from %+v", ev.From)
		}
	}
}
