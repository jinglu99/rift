package tasks

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

// newWaiting is an env where a wait shows after 50ms and gives way to messages after long.
func newWaiting(t *testing.T, long time.Duration, adapters ...agent.Adapter) *env {
	e := setup(t, adapters...)
	e.m.Close()
	e.opt.WaitShown, e.opt.WaitLong = 50*time.Millisecond, long
	e.m = e.newManager(t)
	return e
}

func (e *env) waitSay(t *testing.T, id, text string, mode protocol.SendMode) {
	t.Helper()
	msgN++
	if _, err := e.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint("w", msgN), Mode: mode}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) waitTask(t *testing.T, id string) protocol.Task {
	t.Helper()
	x, err := e.m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func movedAway(ev protocol.Event) bool {
	return ev.Type == protocol.EventTaskStarted && ev.Background
}

func (e *env) waitMoved(t *testing.T, id string) bool {
	return slices.ContainsFunc(e.events(t, id), movedAway)
}

func (e *env) waitStep(t *testing.T, id string) protocol.Event {
	t.Helper()
	return e.waitEvent(t, id, "task_started", isType(protocol.EventTaskStarted))
}

// waitAnswers are what the agent said, each with what it was told in it.
func (e *env) waitAnswers(t *testing.T, id string) string {
	var out []string
	for _, ev := range find(e.events(t, id), protocol.EventAssistantText) {
		out = append(out, ev.Text)
	}
	return strings.Join(out, "\n---\n")
}

func TestQueuedMessagesGoInWhileTheTaskWaits(t *testing.T) {
	e := newWaiting(t, 300*time.Millisecond)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 4000 cmd=gh run watch 9 --exit-status]]")
	step := e.waitStep(t, x.ID)
	e.waitSay(t, x.ID, "先改标题", protocol.SendQueue)
	e.waitSay(t, x.ID, "再改颜色", protocol.SendQueue)
	if e.waitMoved(t, x.ID) {
		t.Fatal("moved at once")
	}
	bg := e.waitEvent(t, x.ID, "the move", movedAway)
	if bg.ToolUseID != step.ToolUseID {
		t.Fatalf("moved %+v, want %s", bg, step.ToolUseID)
	}
	e.waitEvent(t, x.ID, "both answers", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventAssistantText && strings.HasPrefix(ev.Text, "收到：再改颜色")
	})
	e.queueIs(t, x.ID, false)
	evs := e.events(t, x.ID)
	if slices.ContainsFunc(evs, isType(protocol.EventTaskFinished)) {
		t.Fatal("the command was over before they were seen")
	}
	// The agent hears once that the command goes on, and the conversation shows only what was written.
	if got := e.waitAnswers(t, x.ID); strings.Count(got, goesOnBehind) != 1 || !strings.Contains(got, "收到：再改颜色\n\n"+goesOnBehind) {
		t.Fatalf("answers %q", got)
	}
	var said []string
	for _, ev := range find(evs, protocol.EventUserMessage)[1:] {
		said = append(said, ev.Text)
	}
	if !slices.Equal(said, []string{"先改标题", "再改颜色"}) {
		t.Fatalf("said %q", said)
	}
	e.waitEvent(t, x.ID, "the word of it", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventNotice && strings.Contains(ev.Text, "等检查转到后台接着跑")
	})
	// The command runs to its end, and only once.
	fin := e.waitEvent(t, x.ID, "task_finished", finished(protocol.StepCompleted))
	calls := 0
	for _, ev := range e.events(t, x.ID) {
		if ev.Type == protocol.EventToolCall {
			calls++
		}
	}
	if fin.ToolUseID != step.ToolUseID || calls != 1 {
		t.Fatalf("finished %+v, %d calls", fin, calls)
	}
}

func TestSteeredMessageGetsTheWaitOutOfItsWay(t *testing.T) {
	e := newWaiting(t, 300*time.Millisecond)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 4000 cmd=sleep 600]]")
	e.waitStep(t, x.ID)
	e.waitSay(t, x.ID, "停一下", protocol.SendSteer)
	e.waitEvent(t, x.ID, "the move", movedAway)
	e.waitEvent(t, x.ID, "the answer", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventAssistantText && strings.HasPrefix(ev.Text, "收到：停一下")
	})
}

func TestMessageAfterALongWaitGoesInAtOnce(t *testing.T) {
	e := newWaiting(t, 100*time.Millisecond)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 4000 cmd=make ci-watch]]")
	e.waitStep(t, x.ID)
	// With nobody saying anything the command stays where it is.
	time.Sleep(400 * time.Millisecond)
	if e.waitMoved(t, x.ID) || e.waitTask(t, x.ID).Status != protocol.TaskRunning {
		t.Fatal("moved for nobody")
	}
	e.waitSay(t, x.ID, "先改标题", protocol.SendQueue)
	e.waitEvent(t, x.ID, "the move", movedAway)
}

func TestWhatDoesNotGiveWay(t *testing.T) {
	for name, prompt := range map[string]string{
		"pushes first":   "[[longtask bash 1200 cmd=git push && gh run watch 9]]",
		"publishes":      "[[longtask bash 1200 cmd=gh run watch 9; gh release create v1]]",
		"installs":       "[[longtask bash 1200 cmd=npm install]]",
		"changes a file": "[[longtask bash 1200 cmd=sleep 60 && sed -i s/a/b/ x.go]]",
		"tests":          "[[longtask bash 1200 cmd=go test ./...]]",
		"unknown":        "[[longtask bash 1200 cmd=./migrate up]]",
		"sub-agent":      "[[longtask agent 1200]]",
	} {
		t.Run(name, func(t *testing.T) {
			e := newWaiting(t, 50*time.Millisecond)
			x := e.create(t, protocol.PermissionAll, prompt)
			e.waitStep(t, x.ID)
			e.waitSay(t, x.ID, "先改标题", protocol.SendQueue)
			time.Sleep(500 * time.Millisecond)
			e.queueIs(t, x.ID, false, "先改标题")
			if w := e.waitTask(t, x.ID).Waits; w != nil && w.LetsIn != "" {
				t.Fatalf("says it lets in: %+v", w)
			}
			// It goes out once the turn is over, as ever.
			e.waitEvent(t, x.ID, "the answer", func(ev protocol.Event) bool {
				return ev.Type == protocol.EventAssistantText && ev.Text == "收到：先改标题"
			})
			if e.waitMoved(t, x.ID) {
				t.Fatal("moved")
			}
		})
	}
}

func TestRefusedMoveIsNotTriedAgain(t *testing.T) {
	e := newWaiting(t, 200*time.Millisecond)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 2500 nocontrol cmd=gh run watch 9]]")
	e.waitStep(t, x.ID)
	e.waitSay(t, x.ID, "先改标题", protocol.SendQueue)
	eventuallyTrue(t, "it no longer says that it lets anything in", func() bool {
		w := e.waitTask(t, x.ID).Waits
		return w != nil && w.LetsIn == ""
	})
	e.waitSay(t, x.ID, "再改颜色", protocol.SendQueue)
	time.Sleep(300 * time.Millisecond)
	e.queueIs(t, x.ID, false, "再改颜色")
	e.waitEvent(t, x.ID, "the answer", func(ev protocol.Event) bool {
		return ev.Type == protocol.EventAssistantText && ev.Text == "收到：再改颜色"
	})
	if e.waitMoved(t, x.ID) || slices.ContainsFunc(e.events(t, x.ID), isType(protocol.EventNotice)) {
		t.Fatalf("events %v", e.types(t, x.ID))
	}
}

func TestStoppedTurnDoesNotGiveWay(t *testing.T) {
	e := newWaiting(t, 400*time.Millisecond)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 4000 cmd=gh run watch 9]]")
	e.waitStep(t, x.ID)
	e.waitSay(t, x.ID, "先改标题", protocol.SendQueue)
	if err := e.m.Interrupt(context.Background(), x.ID); err != nil {
		t.Fatal(err)
	}
	e.wait(t, x.ID, protocol.TaskInterrupted)
	time.Sleep(600 * time.Millisecond)
	e.queueIs(t, x.ID, true, "先改标题")
	if e.waitMoved(t, x.ID) || e.waitTask(t, x.ID).Waits != nil {
		t.Fatal("a stopped task waits")
	}
}

func TestAskingTheUserIsNotWaitingForACommand(t *testing.T) {
	e := newWaiting(t, 50*time.Millisecond)
	x := e.create(t, protocol.PermissionAsk, "[[bash gh run watch 9 && true]]")
	waitingRequest(t, e, x.ID)
	e.waitSay(t, x.ID, "先改标题", protocol.SendQueue)
	time.Sleep(300 * time.Millisecond)
	e.queueIs(t, x.ID, false, "先改标题")
	if e.waitTask(t, x.ID).Waits != nil {
		t.Fatal("waits for a command that has not begun")
	}
}

func TestTaskSaysWhatItWaitsFor(t *testing.T) {
	for cmd, want := range map[string]protocol.TaskWait{
		"gh run watch 9":            {Kind: protocol.WaitChecks, LetsIn: "x"},
		"git push && make ci-watch": {Kind: protocol.WaitChecks},
		"go test ./...":             {Kind: protocol.WaitTests},
		"make dist":                 {Kind: protocol.WaitBuild},
		"./migrate up":              {Kind: protocol.WaitCommand},
	} {
		t.Run(cmd, func(t *testing.T) {
			e := newWaiting(t, time.Hour)
			before := time.Now()
			x := e.create(t, protocol.PermissionAll, "[[longtask bash 1000 cmd="+cmd+"]]")
			e.waitStep(t, x.ID)
			eventuallyTrue(t, "it says that it waits", func() bool { return e.waitTask(t, x.ID).Waits != nil })
			got := *e.waitTask(t, x.ID).Waits
			since, err := time.Parse(time.RFC3339Nano, got.Since)
			if err != nil || since.Before(before) || since.After(time.Now()) {
				t.Fatalf("since %q: %v", got.Since, err)
			}
			if got.Kind != want.Kind || got.Background || (got.LetsIn != "") != (want.LetsIn != "") {
				t.Fatalf("waits %+v, want %+v", got, want)
			}
			list, err := e.m.Tasks(context.Background())
			if err != nil || len(list) != 1 || list[0].Waits == nil || *list[0].Waits != got {
				t.Fatalf("list %+v: %v", list, err)
			}
			e.wait(t, x.ID, protocol.TaskIdle)
			if w := e.waitTask(t, x.ID).Waits; w != nil {
				t.Fatalf("still waits when done: %+v", w)
			}
		})
	}
}

func TestWaitForACommandInTheBackgroundSaysWhatThatIs(t *testing.T) {
	e := newWaiting(t, time.Hour)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 3000 bg cmd=make e2e-ci > /tmp/ci.log 2>&1]]")
	first := e.waitStep(t, x.ID)
	e.wait(t, x.ID, protocol.TaskIdle)
	e.waitSay(t, x.ID, "[[longtask bash 1500 cmd=until grep -q exit= /tmp/ci.log; do sleep 5; done]]", "")
	eventuallyTrue(t, "it waits in the foreground", func() bool { w := e.waitTask(t, x.ID).Waits; return w != nil && !w.Background })
	w := e.waitTask(t, x.ID).Waits
	since, err := time.Parse(time.RFC3339Nano, w.Since)
	began, _ := time.Parse(time.RFC3339Nano, first.TS)
	if err != nil || w.Kind != protocol.WaitChecks || w.LetsIn == "" || since.Sub(began).Abs() > 300*time.Millisecond {
		t.Fatalf("waits %+v, the checks began %s: %v", w, first.TS, err)
	}
}

func TestShortWaitIsNotTold(t *testing.T) {
	e := newWaiting(t, time.Hour)
	e.m.Close()
	e.opt.WaitShown = time.Hour
	e.m = e.newManager(t)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 500 cmd=gh run watch 9]]")
	e.waitStep(t, x.ID)
	still(t, "told too soon", func() bool { return e.waitTask(t, x.ID).Waits == nil })
}

func TestWaitInTheBackgroundAfterTheTurn(t *testing.T) {
	e := newWaiting(t, time.Hour)
	x := e.create(t, protocol.PermissionAll, "[[longtask bash 1500 bg cmd=gh run watch 9]]")
	e.wait(t, x.ID, protocol.TaskIdle)
	eventuallyTrue(t, "it says that it waits", func() bool { w := e.waitTask(t, x.ID).Waits; return w != nil && w.Background && w.LetsIn == "" })
	e.waitEvent(t, x.ID, "task_finished", finished(protocol.StepCompleted))
	eventuallyTrue(t, "it no longer waits", func() bool { return e.waitTask(t, x.ID).Waits == nil })

	// One nobody knows may be a server, which is not waited for.
	x = e.create(t, protocol.PermissionAll, "[[longtask bash 1500 bg cmd=./serve]]")
	e.wait(t, x.ID, protocol.TaskIdle)
	still(t, "waits for a server", func() bool { got := e.waitTask(t, x.ID); return got.Waits == nil && got.BackgroundRunning == 1 })
}
