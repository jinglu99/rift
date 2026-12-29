package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (e *env) is(t *testing.T, id string) protocol.TaskStatus {
	t.Helper()
	x, err := e.m.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return x.Status
}

// A process that ended with a command in the background left word of that to the next one, which ends a turn over it
// before it takes up the message.
func TestIsAtWorkThoughAnEarlierCommandWasLeftBehind(t *testing.T) {
	e := setup(t)
	task := e.create(t, protocol.PermissionAll, "[[longtask bash 60000 bg]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.m.Close()
	e.m = e.newManager(t)
	e.send(t, task.ID, "[[slow 700]]")
	for range 10 {
		if got := e.is(t, task.ID); got != protocol.TaskRunning {
			t.Fatalf("%s while it is at work", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	evs, _ := e.opt.Store.Events(context.Background(), task.ID, 0, 0)
	ends := 0
	for _, ev := range evs {
		if ev.Type == protocol.EventTurnDone {
			ends++
		}
	}
	if ends != 2 {
		t.Errorf("%d turns ended, want 2", ends)
	}
}

func TestEndsWhenNothingComesOfTheMessage(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	e.opt.HushTimeout = 200 * time.Millisecond
	e.m.Close()
	e.m = e.newManager(t)
	task := e.create(t, protocol.PermissionAll, "hi")
	ad.sess.events <- protocol.Event{Type: protocol.EventTaskFinished, AgentTaskID: "at_1", StepStatus: protocol.StepStopped}
	ad.sess.events <- protocol.Event{Type: protocol.EventTurnDone}
	time.Sleep(50 * time.Millisecond)
	if got := e.is(t, task.ID); got != protocol.TaskRunning {
		t.Errorf("%s at once", got)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestIsAtWorkAgainWhenTheAgentGoesOnByItself(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	task := e.create(t, protocol.PermissionAll, "hi")
	say := func(evs ...protocol.Event) {
		for _, ev := range evs {
			ad.sess.events <- ev
		}
	}
	say(protocol.Event{Type: protocol.EventAssistantText, Text: "等它跑完"}, protocol.Event{Type: protocol.EventTurnDone})
	e.wait(t, task.ID, protocol.TaskIdle)
	// What a sub-agent in the background does is not the main thread's.
	say(protocol.Event{Type: protocol.EventToolCall, Tool: "Bash", ToolUseID: "toolu_sub", ParentToolUseID: "toolu_agent"})
	time.Sleep(50 * time.Millisecond)
	if got := e.is(t, task.ID); got != protocol.TaskIdle {
		t.Errorf("%s for a sub-agent", got)
	}
	say(protocol.Event{Type: protocol.EventToolCall, Tool: "Bash", ToolUseID: "toolu_1"})
	e.wait(t, task.ID, protocol.TaskRunning)
	say(protocol.Event{Type: protocol.EventAssistantText, Text: "跑完了"}, protocol.Event{Type: protocol.EventTurnDone})
	e.wait(t, task.ID, protocol.TaskIdle)
}

// The one that gave the work away hears what came of it, not that it was done when it had just gone on.
func TestTheBossHearsOfWhatCameInTheEnd(t *testing.T) {
	b := newBossed(t)
	b.workdir = b.app
	out, err := b.call(b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubStart, Text: "[[longtask bash 60000 bg]]", Project: "app"})
	if err != nil {
		t.Fatal(err)
	}
	child, _, _ := strings.Cut(strings.TrimPrefix(out, "已派出："), "「")
	b.wait(t, child, protocol.TaskIdle)
	// Word that it still runs in the background comes a moment later; counted before that, it would pass for what the
	// restart brings.
	n := len(b.waitTold(t, b.boss.ID, 1))
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	b.m.Close()
	b.m = b.newManager(t)
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	before := len(b.waitTold(t, b.boss.ID, n+1))
	b.must(t, b.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: child, Text: "再看一眼"})
	told := b.waitTold(t, b.boss.ID, before+1)
	last := told[len(told)-1]
	if last.From[0].Kind != protocol.MessageDone || !strings.Contains(last.Text, "收到：") || strings.Contains(last.Text, "没有写结论") {
		t.Errorf("told %s: %s", last.From[0].Kind, last.Text)
	}
}
