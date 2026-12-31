package tasks

import (
	"context"
	"testing"
	"time"

	"rift/internal/protocol"
)

// rests waits until a boss has nothing at work any more, looking as riftd does once it saw the other devices anew.
func (b *bossed) rests(t *testing.T) {
	t.Helper()
	eventuallyTrue(t, "its place is free", func() bool {
		b.m.Seen(context.Background())
		return len(b.atHand(t).Busy) == 0
	})
}

// Whoever has work on another device go on need not be the boss that gave it. Then nobody is told what came of it, and its
// place is to be free all the same.
func TestWorkElsewhereThatAnotherHadGoOnGivesUpItsPlace(t *testing.T) {
	l := newLan(t, "desk", "box")
	desk, box := l.devs["desk"], l.devs["box"]
	job := l.far(t, "写份建议")
	desk.workdir = desk.app
	other := desk.create(t, protocol.PermissionAll, "别的事")
	desk.wait(t, other.ID, protocol.TaskIdle)
	desk.hands(t, 1)
	desk.must(t, other.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: job.ID, Text: "再补一段"})
	eventuallyTrue(t, "it goes on", func() bool { return len(box.got(t, job.ID)) == 1 })
	box.wait(t, job.ID, protocol.TaskIdle)
	hearsNothing(t, desk.hubEnv, desk.boss.ID, "再补一段")
	desk.rests(t)
	if id := desk.give(t, "下一件", "接着做这个"); id != "" {
		t.Errorf("%s waits for room there is", id)
	}
}

// farJob is work box did for the boss of desk, of which desk has heard.
type farJob struct {
	*lan
	desk, box *bossed
	job       protocol.Task
}

func newFarJob(t *testing.T) *farJob {
	t.Helper()
	l := newLan(t, "desk", "box")
	return &farJob{l, l.devs["desk"], l.devs["box"], l.far(t, "写份建议")}
}

// left has desk take it for work still, as when nobody told it of the end.
func (e *farJob) left(t *testing.T) {
	t.Helper()
	if err := e.desk.m.busyAway(context.Background(), e.job.ID); err != nil {
		t.Fatal(err)
	}
}

// place looks once and says whether the work has a place still, by what is stored: one that is off has none either way.
func (e *farJob) place(t *testing.T) bool {
	t.Helper()
	if err := e.desk.m.lookWhatRests(context.Background()); err != nil {
		t.Fatal(err)
	}
	a, ok, err := e.desk.opt.Store.AwayTask(context.Background(), e.job.ID)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	return a.Busy
}

// However it came to rest there, and whatever got lost of that, its place is free.
func TestWhateverEndedElsewhereGivesUpItsPlace(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(*testing.T, *farJob) error{
		"done":    func(t *testing.T, e *farJob) error { return nil },
		"stopped": func(t *testing.T, e *farJob) error { return e.box.m.Interrupt(ctx, e.job.ID) },
		"broken": func(t *testing.T, e *farJob) error {
			if err := e.box.m.Interrupt(ctx, e.job.ID); err != nil {
				return err
			}
			e.box.wait(t, e.job.ID, protocol.TaskInterrupted)
			e.box.send(t, e.job.ID, "[[broken 不行了]]")
			e.box.wait(t, e.job.ID, protocol.TaskError)
			return nil
		},
		"archived": func(t *testing.T, e *farJob) error {
			_, err := e.box.m.SetArchived(ctx, e.job.ID, true, false)
			return err
		},
		"deleted": func(t *testing.T, e *farJob) error {
			_, err := e.box.m.Delete(ctx, e.job.ID, DeleteOptions{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newFarJob(t)
			e.left(t)
			if name == "stopped" || name == "broken" {
				e.box.send(t, e.job.ID, goesOn)
				e.box.waitStreaming(t, e.job.ID)
				if !e.place(t) {
					t.Fatal("it is at work and has no place")
				}
			}
			if err := end(t, e); err != nil {
				t.Fatal(err)
			}
			eventuallyTrue(t, "its place is free", func() bool { return !e.place(t) })
		})
	}
}

func TestWhatWaitsForTheUserElsewhereKeepsItsPlace(t *testing.T) {
	e := newFarJob(t)
	e.box.m.Close()
	e.box.opt.AskGrace = time.Nanosecond
	e.restart("box")
	// Where its agent has the conversation from.
	t.Setenv("HOME", e.desk.opt.DataDir)
	e.left(t)
	e.box.send(t, e.job.ID, "[[bash rm -rf x]]")
	e.box.wait(t, e.job.ID, protocol.TaskWaiting)
	if !e.place(t) {
		t.Error("it has none")
	}
}

// What was left over from before is put right as riftd starts, without anybody doing anything.
func TestPlacesLeftOverAreFreedAtTheStart(t *testing.T) {
	e := newFarJob(t)
	e.left(t)
	e.restart("desk")
	eventuallyTrue(t, "its place is free", func() bool { return len(e.desk.atHand(t).Busy) == 0 })
}

// Only an answer frees a place.
func TestSilenceFreesNoPlace(t *testing.T) {
	e := newFarJob(t)
	e.left(t)
	for _, how := range []struct {
		what map[string]bool
		n    string
	}{{e.off, "box"}, {e.mute, "box"}, {e.gone, "box"}, {e.unlisted, "desk"}} {
		e.set(how.what, how.n, true)
		if !e.place(t) {
			t.Fatal("a device that said nothing freed its place")
		}
		e.set(how.what, how.n, false)
	}
	if e.place(t) {
		t.Error("it is back and at nothing")
	}
}

// While word of the end is on its way the place stays: with that riftd also sees whether the next ones would fare no
// better. It does not wait for good.
func TestAPlaceWaitsForWordOnItsWay(t *testing.T) {
	e := newFarJob(t)
	e.set(e.deaf, "desk", true)
	e.desk.must(t, e.desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: e.job.ID, Text: "再补一段"})
	eventuallyTrue(t, "it goes on", func() bool { return len(e.box.got(t, e.job.ID)) == 1 })
	e.box.wait(t, e.job.ID, protocol.TaskIdle)
	eventuallyTrue(t, "the result waits", func() bool {
		out, err := e.box.opt.Store.Out(context.Background(), time.Hour)
		return err == nil && len(out) == 1
	})
	if !e.place(t) {
		t.Fatal("free before the word is here")
	}
	e.box.m.Close()
	e.box.opt.AskGrace = time.Nanosecond
	e.restart("box")
	eventuallyTrue(t, "its place is free", func() bool { return !e.place(t) })
	e.set(e.deaf, "desk", false)
	t.Setenv("HOME", e.desk.opt.DataDir)
	e.box.m.Seen(context.Background())
	hears(t, e.desk.hubEnv, e.desk.boss.ID, "再补一段")
}

// meanwhile does something after a device answered and before the answer is here.
type meanwhile struct {
	Peers
	do func()
}

func (p *meanwhile) Call(ctx context.Context, device string, c protocol.HubCall) (protocol.HubAnswer, error) {
	ans, err := p.Peers.Call(ctx, device, c)
	if do := p.do; do != nil && len(c.AtWork) > 0 {
		p.do = nil
		do()
	}
	return ans, err
}

func TestAnAnswerFromBeforeItWentOnFreesNothing(t *testing.T) {
	e := newFarJob(t)
	p := &meanwhile{Peers: e.desk.opt.Peers}
	e.desk.m.Close()
	e.desk.opt.Peers, e.desk.opt.LineEvery = p, time.Hour
	e.restart("desk")
	e.left(t)
	p.do = func() {
		e.desk.must(t, e.desk.boss.ID, protocol.AgentHubRequest{Action: protocol.HubMessage, TaskID: e.job.ID, Text: goesOn})
	}
	if !e.place(t) {
		t.Error("it went on and has no place")
	}
	if p.do != nil {
		t.Error("nobody asked")
	}
}

// An older Rift is asked for what an agent reads of a task, and has to say the same for a while.
func TestAnOlderDeviceGivesUpAPlaceAfterAWhile(t *testing.T) {
	e := newFarJob(t)
	e.desk.m.Close()
	e.desk.opt.AwayRest = 600 * time.Millisecond
	e.set(e.old, "box", true)
	e.set(e.hub, "box", true)
	e.restart("desk")
	e.left(t)
	e.box.send(t, e.job.ID, goesOn)
	e.box.waitStreaming(t, e.job.ID)
	for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !e.place(t) {
			t.Fatal("it is at work and has no place")
		}
	}
	if err := e.box.m.Interrupt(context.Background(), e.job.ID); err != nil {
		t.Fatal(err)
	}
	e.box.wait(t, e.job.ID, protocol.TaskInterrupted)
	since := time.Now()
	eventuallyTrue(t, "its place is free", func() bool { return !e.place(t) })
	if took := time.Since(since); took < e.desk.opt.AwayRest {
		t.Errorf("free after %v", took)
	}
	e.left(t)
	if _, err := e.box.m.Delete(context.Background(), e.job.ID, DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	eventuallyTrue(t, "that of one that is deleted is free", func() bool { return !e.place(t) })
}

func TestWhatAnOlderDeviceSays(t *testing.T) {
	for text, want := range map[string]bool{
		"「首页」正在做，刚刚\n":                                      false,
		"「首页」等用户处理，刚刚\n":                                    false,
		"「首页」这一轮做完了，3 分钟前\n":                                true,
		"「改「首页」」这一轮做完了，3 分钟前\n":                             true,
		"「这一轮做完了」正在做，刚刚\n":                                  false,
		"「首页」出错了，刚刚\n原因：额度用完\n":                             true,
		"「首页」停下了，刚刚\n":                                      true,
		"「首页」被打断了，等用户决定要不要继续，不要另派一份，刚刚\n":                   true,
		"「首页」这一轮做完了，刚刚\n还有 2 条消息排着没处理\n项目：/app\n":           false,
		"「首页」停下了，刚刚\n这是用户停下的，要接着做先问用户\n还有 1 条消息排着没处理，暂停着\n": true,
		"别的话": false,
		"":    false,
	} {
		if got := saysOver(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
