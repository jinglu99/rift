package tasks

import (
	"context"
	"strings"
	"testing"
	"time"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func (s *sleeper) says(t *testing.T, id, text string, mode protocol.SendMode) string {
	t.Helper()
	got, err := s.m.Send(context.Background(), id, protocol.SendMessageRequest{Text: text, ClientMsgID: "s_" + text, Mode: mode})
	if err != nil {
		t.Fatal(err)
	}
	if got.Queued == nil {
		return ""
	}
	return got.Queued.ID
}

func (s *sleeper) interrupts(t *testing.T, id string) {
	t.Helper()
	if err := s.m.Interrupt(context.Background(), id); err != nil {
		t.Fatal(err)
	}
}

// What the user says while the turn they stopped comes to its end is what they want done instead.
func TestAMessageWhileTheTurnIsBeingStopped(t *testing.T) {
	for _, mode := range []protocol.SendMode{protocol.SendSteer, protocol.SendQueue, ""} {
		for name, listens := range map[string]bool{"the agent listens": true, "the agent has to be ended": false} {
			t.Run(name+" "+string(mode), func(t *testing.T) {
				s := newSleeper(t)
				id := s.create(t, protocol.PermissionAll, "做 A").ID
				s.says(t, id, "以后再做", protocol.SendQueue)
				first := s.ad.last()
				s.interrupts(t, id)
				s.says(t, id, "改做 B", mode)
				if n := first.count(); n != 1 {
					t.Fatalf("the turn that ends was told %d things", n)
				}
				if listens {
					first.events <- badEnd
				}
				eventuallyTrue(t, "it is at the new message", func() bool {
					return s.is(t, id) == protocol.TaskRunning && strings.HasSuffix(s.ad.last().told(), "改做 B")
				})
				if (s.ad.last() == first) != listens {
					t.Error("it went to the wrong process")
				}
				// What was queued before the stop still waits for the user.
				s.queueIs(t, id, true, "以后再做")
				s.say(t, id, goodEnd)
				s.wait(t, id, protocol.TaskIdle)
				s.queueIs(t, id, true, "以后再做")
				x, err := s.m.lock(id)
				if err != nil {
					t.Fatal(err)
				}
				defer x.mu.Unlock()
				if x.stop != nil {
					t.Error("it still counts as stopped by the user")
				}
			})
		}
	}
}

func TestWhatWasQueuedIsSaidWhileTheTurnIsBeingStopped(t *testing.T) {
	s := newSleeper(t)
	ctx := context.Background()
	id := s.create(t, protocol.PermissionAll, "做 A").ID
	q := s.says(t, id, "改做 B", protocol.SendQueue)
	first := s.ad.last()
	s.interrupts(t, id)
	if err := s.m.SteerQueued(ctx, id, q); err != nil {
		t.Fatal(err)
	}
	withdrawn := s.says(t, id, "不要了", protocol.SendSteer)
	if err := s.m.WithdrawQueued(ctx, id, withdrawn); err != nil {
		t.Fatal(err)
	}
	first.events <- badEnd
	eventuallyTrue(t, "it is at it", func() bool { return first.count() == 2 })
	time.Sleep(50 * time.Millisecond)
	if n := first.count(); n != 2 || s.is(t, id) != protocol.TaskRunning {
		t.Errorf("told %d things, %s", n, s.is(t, id))
	}
}

func TestStoppedOnceMoreNothingBegins(t *testing.T) {
	s := newSleeper(t)
	id := s.create(t, protocol.PermissionAll, "做 A").ID
	s.interrupts(t, id)
	s.says(t, id, "改做 B", protocol.SendSteer)
	s.interrupts(t, id)
	s.ad.last().events <- badEnd
	s.wait(t, id, protocol.TaskInterrupted)
	time.Sleep(100 * time.Millisecond)
	if n := s.ad.last().count(); n != 1 || s.is(t, id) != protocol.TaskInterrupted {
		t.Errorf("told %d things, %s", n, s.is(t, id))
	}
	s.queueIs(t, id, true, "改做 B")
}

// The wait for something to come of one message must not end the turn of the next.
func TestTheWaitForOneTurnDoesNotEndTheNext(t *testing.T) {
	ad := &scriptedAdapter{}
	e := setup(t, ad)
	e.opt.HushTimeout = 400 * time.Millisecond
	e.m.Close()
	e.m = e.newManager(t)
	id := e.create(t, protocol.PermissionAll, "一").ID
	for _, ev := range []protocol.Event{{Type: protocol.EventTaskFinished, AgentTaskID: "at_1", StepStatus: protocol.StepStopped}, goodEnd, says, goodEnd} {
		ad.sess.events <- ev
	}
	e.wait(t, id, protocol.TaskIdle)
	e.send(t, id, "二")
	time.Sleep(700 * time.Millisecond)
	if got := e.is(t, id); got != protocol.TaskRunning {
		t.Errorf("%s before anything came of the second message", got)
	}
}

// lateStart starts its second process only once it is let, and takes a moment to end the first.
type lateStart struct {
	stubAdapter
	n          int
	begun, let chan struct{}
}

type dawdling struct{ stubSession }

func (s *dawdling) Close() error { time.Sleep(500 * time.Millisecond); return s.stubSession.Close() }

func (a *lateStart) Start(context.Context, agent.SessionSpec) (agent.Session, error) {
	a.n++
	if a.n == 1 {
		return &dawdling{stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}}, nil
	}
	close(a.begun)
	<-a.let
	return &stubSession{events: make(chan protocol.Event, 8), done: make(chan struct{})}, nil
}

func TestEndsWhileATaskIsBeingMade(t *testing.T) {
	ad := &lateStart{begun: make(chan struct{}), let: make(chan struct{})}
	e := setup(t, ad)
	e.create(t, protocol.PermissionAll, "一")
	go func() {
		_, _ = e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "二", ClientMsgID: "late"})
	}()
	<-ad.begun
	closed := make(chan struct{})
	go func() { defer close(closed); e.m.Close() }()
	time.Sleep(100 * time.Millisecond)
	close(ad.let)
	within(t, "riftd ends", func() { <-closed })
}

func TestAScriptThatBeginsAsRiftdEndsDoesNotHoldItUp(t *testing.T) {
	e := setup(t)
	e.withScript(t, "sleep 30")
	e.m.closing.Store(true)
	id := e.create(t, protocol.PermissionAll, "干活").ID
	if got := e.wait(t, id, protocol.TaskInterrupted); got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
		t.Errorf("%+v", got)
	}
}
