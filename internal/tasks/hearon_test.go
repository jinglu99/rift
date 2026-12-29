package tasks

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// listening is a boss, or whoever role says, that gave work to a task, with an agent that says what the test has it say.
type listening struct {
	*sleeper
	h     *hubEnv
	child string
}

func newListening(t *testing.T, role protocol.TaskRole) *listening {
	t.Helper()
	s := newSleeper(t)
	s.m.Close()
	s.opt.AgentTools = &AgentTools{Command: "/bin/true", Socket: "/nowhere"}
	s.opt.ReportDelay = 20 * time.Millisecond
	s.m = s.newManager(t)
	l := &listening{sleeper: s, h: &hubEnv{env: s.env}}
	l.h.boss = l.h.begin(t, protocol.PermissionAuto, "安排事情", lineage{role: role})
	l.ends(t, l.h.boss.ID, goodEnd)
	l.wait(t, l.h.boss.ID, protocol.TaskIdle)
	child := l.h.begin(t, protocol.PermissionAll, "干活", lineage{parent: l.h.boss.ID})
	l.child = child.ID
	l.does(t, "第一次的结果")
	l.h.waitTold(t, l.h.boss.ID, 1)
	l.ends(t, l.h.boss.ID, goodEnd)
	l.wait(t, l.h.boss.ID, protocol.TaskIdle)
	return l
}

func (l *listening) session(t *testing.T, id string) *taped {
	t.Helper()
	x, err := l.m.lock(id)
	if err != nil {
		t.Fatal(err)
	}
	defer x.mu.Unlock()
	s, ok := x.sess.(*taped)
	if !ok {
		t.Fatalf("%s has no agent", id)
	}
	return s
}

func (l *listening) ends(t *testing.T, id string, evs ...protocol.Event) {
	t.Helper()
	s := l.session(t, id)
	for _, ev := range evs {
		s.events <- ev
	}
}

// does has the child come to a result.
func (l *listening) does(t *testing.T, text string) {
	t.Helper()
	l.ends(t, l.child, protocol.Event{Type: protocol.EventAssistantText, Text: text}, goodEnd)
	l.wait(t, l.child, protocol.TaskIdle)
}

// again gives the child more to do, whose result is text.
func (l *listening) again(t *testing.T, text string) {
	t.Helper()
	if err := l.st.SetOwed(context.Background(), l.child); err != nil {
		t.Fatal(err)
	}
	l.send(t, l.child, "再做一件")
	l.does(t, text)
	eventuallyTrue(t, "it has told of it", func() bool {
		owes, err := l.st.Owes(context.Background(), l.child)
		return err == nil && !owes
	})
}

func (l *listening) toldTimes(t *testing.T, n int) {
	t.Helper()
	time.Sleep(200 * time.Millisecond)
	if got := len(l.h.told(t, l.h.boss.ID)); got != n {
		t.Fatalf("told %d times, want %d", got, n)
	}
}

func TestABossHearsOnAfterARestart(t *testing.T) {
	l := newListening(t, protocol.RoleBoss)
	boss := l.h.boss.ID
	l.send(t, boss, "看看进度")
	if _, err := l.m.Send(context.Background(), boss, protocol.SendMessageRequest{Text: "再问一句", ClientMsgID: "q1", Mode: protocol.SendQueue}); err != nil {
		t.Fatal(err)
	}
	l.restart(t)
	if got := l.now(t, boss); got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
		t.Fatalf("%+v", got)
	}
	l.toldTimes(t, 1)
	l.again(t, "第二次的结果")
	l.wait(t, boss, protocol.TaskRunning)
	// What waited only because of the restart comes first, as ever.
	s := l.session(t, boss)
	mentions(t, s.told(), "再问一句", "重启")
	s.events <- goodEnd
	got := l.h.waitTold(t, boss, 2)[1]
	mentions(t, got.Text, "第二次的结果")
	l.ends(t, boss, goodEnd)
	l.wait(t, boss, protocol.TaskIdle)
	if q := queuedTexts(t, l.env, boss); len(q) != 0 {
		t.Errorf("still queued: %q", q)
	}

	// With nothing else in between the result says itself that the turn before was cut off.
	l.send(t, boss, "还有什么")
	l.restart(t)
	l.again(t, "第三次的结果")
	l.h.waitTold(t, boss, 3)
	mentions(t, l.session(t, boss).told(), "第三次的结果", "重启", "接着做完", "重新请用户批准")
}

func TestABossHearsOnAfterItWaitedForTheUserInARestart(t *testing.T) {
	l := newListening(t, protocol.RoleBoss)
	boss := l.h.boss.ID
	l.send(t, boss, "看看进度")
	ask := asksFor
	ask.Tool, ask.Input = "WebFetch", map[string]any{"url": "https://example.com"}
	l.ends(t, boss, ask)
	l.wait(t, boss, protocol.TaskWaiting)
	x := l.now(t, boss)
	l.m.Close()
	// As if the computer had gone at once.
	if _, err := l.st.UpdateTask(context.Background(), x); err != nil {
		t.Fatal(err)
	}
	l.m = l.newManager(t)
	if got := l.now(t, boss); got.LastError != askGone {
		t.Fatalf("%+v", got)
	}
	l.again(t, "第二次的结果")
	l.h.waitTold(t, boss, 2)
	mentions(t, l.session(t, boss).told(), "第二次的结果", "已经失效", "重新问用户", "不要当成已经同意")
	for _, ev := range find(l.events(t, boss), protocol.EventPermissionResolved) {
		if ev.Decision != protocol.DecisionDeny {
			t.Errorf("the request counts as %s", ev.Decision)
		}
	}
}

func TestABossHearsOnAfterAFailureButNotForEver(t *testing.T) {
	l := newListening(t, protocol.RoleBoss)
	boss := l.h.boss.ID
	overloaded := protocol.Event{Type: protocol.EventTurnDone, IsError: true, Text: "API Error: 529 overloaded"}
	l.send(t, boss, "看看进度")
	l.ends(t, boss, overloaded)
	l.wait(t, boss, protocol.TaskError)
	// Without anything new it does not try again.
	l.toldTimes(t, 1)
	for i := range maxRetries {
		l.again(t, "新的结果")
		l.h.waitTold(t, boss, 2+i)
		mentions(t, l.session(t, boss).told(), "上一轮出错了", "529 overloaded", "新的结果")
		l.ends(t, boss, overloaded)
		l.wait(t, boss, protocol.TaskError)
	}
	l.again(t, "攒着的结果")
	l.again(t, "又一个攒着的")
	l.toldTimes(t, 1+maxRetries)
	notes := find(l.events(t, boss), protocol.EventNotice)
	if len(notes) != 1 {
		t.Fatalf("%d notices: %+v", len(notes), notes)
	}
	mentions(t, notes[0].Text, "先停下来", "模型服务没有正常回应", "你说句话")
	leavesOut(t, notes[0].Text, "API", "529")
	l.send(t, boss, "再试试")
	l.ends(t, boss, goodEnd)
	mentions(t, l.h.waitTold(t, boss, 2+maxRetries)[1+maxRetries].Text, "攒着的结果", "又一个攒着的")
	// It went well: from here it may fail anew.
	l.ends(t, boss, overloaded)
	l.wait(t, boss, protocol.TaskError)
	l.again(t, "最后的结果")
	l.h.waitTold(t, boss, 3+maxRetries)
}

// One that has gone on by itself too often leaves its queue as the user sees it: held, until they have it go on.
func TestABossThatWentOnTooOftenKeepsItsQueueHeld(t *testing.T) {
	l := newListening(t, protocol.RoleBoss)
	boss := l.h.boss.ID
	l.send(t, boss, "看看进度")
	if _, err := l.m.Send(context.Background(), boss, protocol.SendMessageRequest{Text: "再问一句", ClientMsgID: "q1", Mode: protocol.SendQueue}); err != nil {
		t.Fatal(err)
	}
	l.ends(t, boss, badEnd)
	l.wait(t, boss, protocol.TaskError)
	x, err := l.m.lock(boss)
	if err != nil {
		t.Fatal(err)
	}
	x.wakes = maxWakes
	x.mu.Unlock()
	l.again(t, "第二次的结果")
	eventuallyTrue(t, "it says that it stops", func() bool { return len(find(l.events(t, boss), protocol.EventNotice)) == 1 })
	l.toldTimes(t, 1)
	if err := l.m.ResumeQueue(context.Background(), boss); err != nil {
		t.Fatal(err)
	}
	l.wait(t, boss, protocol.TaskRunning)
	mentions(t, l.session(t, boss).told(), "再问一句")
}

func TestABossWaitsForTheNetworkBeforeItHearsOn(t *testing.T) {
	for _, role := range []protocol.TaskRole{protocol.RoleBoss, protocol.RoleBossChat} {
		l := newListening(t, role)
		boss := l.h.boss.ID
		l.send(t, boss, "看看进度")
		l.restart(t)
		l.net.Store(false)
		l.again(t, "第二次的结果")
		time.Sleep(l.opt.OnlineWait)
		l.toldTimes(t, 1)
		l.net.Store(true)
		l.h.waitTold(t, boss, 2)
	}
}

func TestABossThatWasReplacedDoesNotHearOn(t *testing.T) {
	b := newBossed(t)
	may := func() (ok bool) {
		b.lockBoss(t, func(x *task) {
			x.t.Status = protocol.TaskError
			var err error
			if ok, err = b.m.mayHearOn(context.Background(), x); err != nil {
				t.Fatal(err)
			}
			x.t.Status = protocol.TaskIdle
		})
		return ok
	}
	if !may() {
		t.Error("the boss there is does not")
	}
	if err := b.cats.SetBoss("work", "t_new"); err != nil {
		t.Fatal(err)
	}
	if may() {
		t.Error("the one before does")
	}
}

func TestWhoDoesNotHearOn(t *testing.T) {
	fails := func(t *testing.T, l *listening) {
		l.ends(t, l.h.boss.ID, badEnd)
		l.wait(t, l.h.boss.ID, protocol.TaskError)
	}
	stops := func(t *testing.T, l *listening) {
		if err := l.m.Interrupt(context.Background(), l.h.boss.ID); err != nil {
			t.Fatal(err)
		}
		l.ends(t, l.h.boss.ID, badEnd)
		l.wait(t, l.h.boss.ID, protocol.TaskInterrupted)
	}
	for _, c := range []struct {
		name string
		role protocol.TaskRole
		end  func(t *testing.T, l *listening)
	}{
		{"a task that is no boss, after a restart", "", func(t *testing.T, l *listening) { l.restart(t) }},
		{"a task that is no boss, after a failure", "", fails},
		{"a boss the user stopped", protocol.RoleBoss, stops},
		{"a boss the user stopped, after a restart", protocol.RoleBoss, func(t *testing.T, l *listening) { stops(t, l); l.restart(t) }},
		{"a boss whose queue the user holds", protocol.RoleBoss, func(t *testing.T, l *listening) {
			if _, err := l.m.Send(context.Background(), l.h.boss.ID, protocol.SendMessageRequest{Text: "先放着", ClientMsgID: "held", Mode: protocol.SendQueue}); err != nil {
				t.Fatal(err)
			}
			stops(t, l)
			l.send(t, l.h.boss.ID, "说别的")
			fails(t, l)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newListening(t, c.role)
			l.send(t, l.h.boss.ID, "看看进度")
			c.end(t, l)
			l.again(t, "第二次的结果")
			l.toldTimes(t, 1)
			if strings.HasSuffix(c.name, "holds") {
				if q := queuedTexts(t, l.env, l.h.boss.ID); len(q) != 1 || q[0] != "先放着" {
					t.Errorf("queued: %q", q)
				}
			}
		})
	}
}

// A boss that was stopped and told something else at once hears of its work again.
func TestABossHearsAgainAfterItWasToldSomethingElse(t *testing.T) {
	l := newListening(t, protocol.RoleBoss)
	boss := l.h.boss.ID
	l.send(t, boss, "做 A")
	l.interrupts(t, boss)
	l.says(t, boss, "改做 B", protocol.SendSteer)
	l.ends(t, boss, badEnd)
	eventuallyTrue(t, "it is at the new message", func() bool {
		return slices.ContainsFunc(find(l.events(t, boss), protocol.EventUserMessage), func(ev protocol.Event) bool { return ev.Text == "改做 B" })
	})
	l.ends(t, boss, says, goodEnd)
	l.wait(t, boss, protocol.TaskIdle)
	l.again(t, "第二次的结果")
	l.h.waitTold(t, boss, 2)
}
