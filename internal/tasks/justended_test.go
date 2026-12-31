package tasks

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// halfway is where riftd is gone while it writes down that a turn ended: after the end itself, or after that the task is
// at rest too, but not yet on the task.
var halfway = map[string]string{
	"the end is written down": `BEFORE INSERT ON events WHEN json_extract(NEW.data, '$.type') = 'status' AND json_extract(NEW.data, '$.status') NOT IN ('running', 'waiting')`,
	"so is that it rests":     `BEFORE UPDATE OF status ON tasks WHEN NEW.status NOT IN ('running', 'waiting')`,
}

func eachHalfway(t *testing.T, do func(t *testing.T, at string)) {
	for name, at := range halfway {
		t.Run(name, func(t *testing.T) { do(t, at) })
	}
}

// goneAt has evs come from the agent of id, riftd be gone at that point, and another one start.
func (s *sleeper) goneAt(t *testing.T, at, id string, evs ...protocol.Event) {
	t.Helper()
	s.goesAt(t, at, id, evs...)
	s.m = s.newManager(t)
}

// ages has the conversation of id be from that long ago.
func (s *sleeper) ages(t *testing.T, id string, by time.Duration) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(os.Getenv("HOME"), "riftd.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE events SET data = json_set(data, '$.ts', ?) WHERE task_id = ?`, time.Now().Add(-by).UTC().Format(time.RFC3339Nano), id); err != nil {
		t.Fatal(err)
	}
}

// goesAt is goneAt without another riftd.
func (s *sleeper) goesAt(t *testing.T, at, id string, evs ...protocol.Event) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(os.Getenv("HOME"), "riftd.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TRIGGER gone ` + at + ` BEGIN SELECT RAISE(ABORT, 'gone'); END`); err != nil {
		t.Fatal(err)
	}
	x, err := s.m.get(id)
	if err != nil {
		t.Fatal(err)
	}
	// Nothing goes on after a kill, so nothing may be passed on here either.
	s.m.ready.Store(false)
	x.mu.Lock()
	sess := x.sess.(*taped)
	x.mu.Unlock()
	for _, ev := range evs {
		sess.events <- ev
	}
	eventuallyTrue(t, "all is taken in", func() bool { return len(sess.events) == 0 })
	time.Sleep(5 * time.Millisecond)
	x.mu.Lock()
	// The rest of that turn must not come to pass either.
	x.sess = nil
	x.mu.Unlock()
	_ = sess.Close()
	s.m.Close()
	if _, err := db.Exec(`DROP TRIGGER gone`); err != nil {
		t.Fatal(err)
	}
	if row, err := s.st.Task(context.Background(), id); err != nil || !active(&task{t: row}) {
		t.Fatalf("riftd got too far: %+v %v", row, err)
	}
}

// done fails unless id is at rest after a turn that ended well, which its conversation tells once.
func (s *sleeper) done(t *testing.T, id string) {
	t.Helper()
	s.rests(t, id)
	types := s.types(t, id)
	if slices.Contains(types, "status:interrupted") || types[len(types)-1] != "status:idle" || types[len(types)-2] != "turn_done" {
		t.Fatalf("events %v", types)
	}
}

// rests fails unless a riftd that has just started takes id for done.
func (s *sleeper) rests(t *testing.T, id string) {
	t.Helper()
	if got := s.now(t, id); got.Status != protocol.TaskIdle || got.CutOff != nil || got.LastError != "" {
		t.Fatalf("%+v; events %v", got, s.types(t, id))
	}
}

func (s *sleeper) isCut(t *testing.T, id string) {
	t.Helper()
	if got := s.now(t, id); got.Status != protocol.TaskInterrupted || got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
		t.Fatalf("not cut off: %+v; events %v", got, s.types(t, id))
	}
}

func TestATurnThatJustEndedIsNotCutOff(t *testing.T) {
	eachHalfway(t, func(t *testing.T, at string) {
		s := newSleeper(t)
		task := s.create(t, protocol.PermissionAuto, "做")
		s.goneAt(t, at, task.ID, says, goodEnd)
		s.done(t, task.ID)
		s.send(t, task.ID, "再来")
		if told := s.ad.last().told(); told != "再来" {
			t.Fatalf("told %q", told)
		}
	})
}

func TestAnEndAfterAnApprovalIsNotCutOff(t *testing.T) {
	eachHalfway(t, func(t *testing.T, at string) {
		s := newSleeper(t)
		task := s.create(t, protocol.PermissionAsk, "做")
		s.say(t, task.ID, asksFor)
		s.wait(t, task.ID, protocol.TaskWaiting)
		// It takes its question back and is done.
		s.goneAt(t, at, task.ID, says, goodEnd)
		s.rests(t, task.ID)
	})
}

func TestTheQueueGoesOnAfterATurnThatJustEnded(t *testing.T) {
	eachHalfway(t, func(t *testing.T, at string) {
		s := newSleeper(t)
		task := s.create(t, protocol.PermissionAuto, "做")
		s.enqueue(t, task.ID, "然后写说明")
		s.enqueue(t, task.ID, "再检查")
		s.goneAt(t, at, task.ID, says, goodEnd)
		eventuallyTrue(t, "the next one is sent", func() bool { return len(s.userTexts(t, task.ID)) == 2 })
		s.say(t, task.ID, says, goodEnd)
		eventuallyTrue(t, "and the one after", func() bool { return len(s.userTexts(t, task.ID)) == 3 })
		s.say(t, task.ID, says, goodEnd)
		s.wait(t, task.ID, protocol.TaskIdle)
		if told := s.ad.last().told(); told != "然后写说明\n---\n再检查" {
			t.Fatalf("told %q", told)
		}
		if got := s.userTexts(t, task.ID); !slices.Equal(got, []string{"做", "然后写说明", "再检查"}) {
			t.Fatalf("messages %q", got)
		}
		if types := s.types(t, task.ID); slices.Contains(types, "status:interrupted") {
			t.Fatalf("events %v", types)
		}
	})
}

func TestAQueueTheUserStoppedStaysAfterATurnThatJustEnded(t *testing.T) {
	eachHalfway(t, func(t *testing.T, at string) {
		s := newSleeper(t)
		task := s.create(t, protocol.PermissionAuto, "做")
		s.enqueue(t, task.ID, "先留着")
		if err := s.m.Interrupt(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		s.say(t, task.ID, badEnd)
		s.wait(t, task.ID, protocol.TaskInterrupted)
		s.send(t, task.ID, "先做这个")
		s.goneAt(t, at, task.ID, says, goodEnd)
		s.rests(t, task.ID)
		time.Sleep(50 * time.Millisecond)
		if q, paused := s.lastQueue(t, task.ID); !slices.Equal(q, []string{"先留着"}) || !paused || len(s.userTexts(t, task.ID)) != 2 {
			t.Fatalf("queue %q paused %v, messages %q", q, paused, s.userTexts(t, task.ID))
		}
	})
}

// What was still under way is cut off all the same, however much of it is written down.
func TestWhatHadNotEndedStaysCutOff(t *testing.T) {
	call := protocol.Event{Type: protocol.EventToolCall, Tool: "Read", ToolUseID: "u1"}
	result := protocol.Event{Type: protocol.EventToolResult, ToolUseID: "u1"}
	behind := protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: "u1", AgentTaskID: "a1", Background: true}
	over := protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: "u1", AgentTaskID: "a1", StepStatus: protocol.StepCompleted}
	inner := goodEnd
	inner.ParentToolUseID = "u1"
	for _, c := range []struct {
		name   string
		before []protocol.Event
		into   bool
		evs    []protocol.Event
		cut    bool
	}{
		{name: "it only spoke", evs: []protocol.Event{says}, cut: true},
		{name: "a helper of it ended", evs: []protocol.Event{call, inner}, cut: true},
		{name: "it went on by itself", before: []protocol.Event{says, goodEnd}, evs: []protocol.Event{says}, cut: true},
		{name: "it failed", evs: []protocol.Event{says, badEnd}, cut: true},
		{name: "it failed without saying so in the end", evs: []protocol.Event{says, apiError, goodEnd}, cut: true},
		{name: "it had not seen what was said last", before: []protocol.Event{says}, into: true, evs: []protocol.Event{says, goodEnd}, cut: true},
		{name: "it had seen that", before: []protocol.Event{call}, into: true, evs: []protocol.Event{result, says, goodEnd}},
		{name: "a command of it goes on in the background", evs: []protocol.Event{call, behind, result, says, goodEnd}, cut: true},
		{name: "that command is over", evs: []protocol.Event{call, behind, result, over, says, goodEnd}},
		{name: "it ended without a word", evs: []protocol.Event{goodEnd}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSleeper(t)
			task := s.create(t, protocol.PermissionAuto, "做")
			s.say(t, task.ID, c.before...)
			if c.into {
				s.send(t, task.ID, "顺便改标题")
			}
			s.goneAt(t, halfway["the end is written down"], task.ID, c.evs...)
			if c.cut {
				s.isCut(t, task.ID)
				if got := s.goOn(t, s.now(t, task.ID)); got.Status != protocol.TaskRunning || !strings.Contains(s.ad.last().told(), "重启") {
					t.Fatalf("it does not go on: %+v, told %q", got, s.ad.last().told())
				}
			} else {
				s.rests(t, task.ID)
			}
		})
	}
}

// How a turn ended otherwise is kept as well once it is written down.
func TestAFailureThatWasJustWrittenDownIsKept(t *testing.T) {
	s := newSleeper(t)
	task := s.create(t, protocol.PermissionAuto, "做")
	s.enqueue(t, task.ID, "然后写说明")
	s.goneAt(t, halfway["so is that it rests"], task.ID, says, protocol.Event{Type: protocol.EventError, Text: "额度用完了"}, badEnd)
	if got := s.now(t, task.ID); got.Status != protocol.TaskError || got.LastError != "额度用完了" || got.CutOff != nil {
		t.Fatalf("%+v", got)
	}
	if q, paused := s.lastQueue(t, task.ID); len(q) != 1 || !paused {
		t.Fatalf("queue %q paused %v", q, paused)
	}
}

// What went wrong is not always in the conversation: the status that was to follow says it.
func TestAFailureNobodyToldOfIsNoEnd(t *testing.T) {
	for _, c := range []struct {
		name  string
		evs   []protocol.Event
		slept bool
	}{
		{name: "the network went in its sleep", slept: true, evs: []protocol.Event{noAnswer, apiError, goodEnd}},
		{name: "the share was taken back", evs: []protocol.Event{says, {Type: protocol.EventError, Status: protocol.TaskInterrupted, Text: "分享已停止"}, goodEnd}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSleeper(t)
			task := s.create(t, protocol.PermissionAuto, "做")
			s.enqueue(t, task.ID, "然后写说明")
			if c.slept {
				s.sleep(8 * time.Hour)
				s.bed.awake(3 * time.Minute)
			}
			s.goneAt(t, halfway["the end is written down"], task.ID, c.evs...)
			if n := len(find(s.events(t, task.ID), protocol.EventError)); n != 0 {
				t.Fatalf("%d errors are told of", n)
			}
			s.isCut(t, task.ID)
			time.Sleep(50 * time.Millisecond)
			if q, paused := s.lastQueue(t, task.ID); len(q) != 1 || !paused || len(s.userTexts(t, task.ID)) != 1 {
				t.Fatalf("queue %q paused %v", q, paused)
			}
		})
	}
}

// What was queued long ago does not go out by itself: the user may have thought better of it. It shows as held.
func TestAnOldQueueWaitsForTheUser(t *testing.T) {
	for name, goes := range map[string]func(t *testing.T, s *sleeper, id string){
		"the end was written down": func(t *testing.T, s *sleeper, id string) {
			s.goesAt(t, halfway["the end is written down"], id, says, goodEnd)
		},
		"only the next was to be sent": func(t *testing.T, s *sleeper, id string) {
			s.m.closing.Store(true)
			s.say(t, id, says, goodEnd)
			s.m.Close()
		},
	} {
		for _, c := range []struct {
			ago  time.Duration
			sent bool
		}{{nextFor - time.Minute, true}, {nextFor + time.Minute, false}, {72 * time.Hour, false}} {
			t.Run(name+" "+c.ago.String()+" ago", func(t *testing.T) {
				s := newSleeper(t)
				task := s.create(t, protocol.PermissionAuto, "做")
				s.enqueue(t, task.ID, "然后写说明")
				goes(t, s, task.ID)
				s.ages(t, task.ID, c.ago)
				s.m = s.newManager(t)
				if c.sent {
					eventuallyTrue(t, "it is sent", func() bool { return len(s.userTexts(t, task.ID)) == 2 })
					return
				}
				// Twice: once shown as held it stays so.
				for range 2 {
					time.Sleep(50 * time.Millisecond)
					s.rests(t, task.ID)
					if q, paused := s.lastQueue(t, task.ID); !slices.Equal(q, []string{"然后写说明"}) || !paused || len(s.userTexts(t, task.ID)) != 1 {
						t.Fatalf("queue %q paused %v, messages %q", q, paused, s.userTexts(t, task.ID))
					}
					s.m.Close()
					s.m = s.newManager(t)
				}
				if err := s.m.ResumeQueue(context.Background(), task.ID); err != nil {
					t.Fatal(err)
				}
				if got := s.userTexts(t, task.ID); !slices.Equal(got, []string{"做", "然后写说明"}) {
					t.Fatalf("messages %q", got)
				}
			})
		}
	}
}

// A boss hears of its work all the same (decision 0252), with what was queued before that first; not when the user holds
// its queue.
func TestABossWithAnOldQueueHearsOn(t *testing.T) {
	for _, held := range []bool{false, true} {
		t.Run(map[bool]string{false: "held by the restart", true: "held by the user"}[held], func(t *testing.T) {
			l := newListening(t, protocol.RoleBoss)
			boss := l.h.boss.ID
			l.send(t, boss, "看看进度")
			l.enqueue(t, boss, "再问一句")
			if held {
				if err := l.m.Interrupt(context.Background(), boss); err != nil {
					t.Fatal(err)
				}
				l.ends(t, boss, badEnd)
				l.wait(t, boss, protocol.TaskInterrupted)
				l.send(t, boss, "先说这个")
			}
			l.goesAt(t, halfway["the end is written down"], boss, says, goodEnd)
			l.ages(t, boss, 72*time.Hour)
			l.m = l.newManager(t)
			before := len(l.userTexts(t, boss))
			l.toldTimes(t, 1)
			l.again(t, "第二次的结果")
			if held {
				l.toldTimes(t, 1)
				return
			}
			eventuallyTrue(t, "what was queued goes first", func() bool { return len(l.userTexts(t, boss)) == before+1 })
			if got := l.userTexts(t, boss); got[before] != "再问一句" {
				t.Fatalf("messages %q", got)
			}
			l.ends(t, boss, goodEnd)
			mentions(t, l.h.waitTold(t, boss, 2)[1].Text, "第二次的结果")
		})
	}
}

// What the user or a boss stopped stays stopped, however the agent ends that turn.
func TestAStopThatWasJustThroughIsNoEnd(t *testing.T) {
	for name, by := range map[string]store.Stop{"the user": {}, "a boss": {ByTask: "t_boss", Title: "小北"}} {
		for how, end := range map[string]protocol.Event{"an error": badEnd, "no error": goodEnd} {
			t.Run(name+", with "+how, func(t *testing.T) {
				eachHalfway(t, func(t *testing.T, at string) {
					s := newSleeper(t)
					task := s.create(t, protocol.PermissionAuto, "做")
					s.enqueue(t, task.ID, "先留着")
					if err := s.m.Interrupt(context.Background(), task.ID); err != nil {
						t.Fatal(err)
					}
					if by.ByTask != "" {
						if err := s.st.SetStop(context.Background(), task.ID, by); err != nil {
							t.Fatal(err)
						}
					}
					s.goneAt(t, at, task.ID, says, end)
					if got := s.now(t, task.ID); got.Status != protocol.TaskInterrupted || got.CutOff != nil || got.LastError != stopWord(by) {
						t.Fatalf("%+v", got)
					}
					time.Sleep(50 * time.Millisecond)
					if q, paused := s.lastQueue(t, task.ID); len(q) != 1 || !paused || len(s.userTexts(t, task.ID)) != 1 {
						t.Fatalf("queue %q paused %v", q, paused)
					}
				})
			})
		}
	}
}

// The next turn is cut off although the one before it ended.
func TestTheTurnAfterOneThatEndedIsCutOff(t *testing.T) {
	s := newSleeper(t)
	task := s.create(t, protocol.PermissionAuto, "做")
	s.enqueue(t, task.ID, "然后写说明")
	s.enqueue(t, task.ID, "再检查")
	s.say(t, task.ID, says, goodEnd)
	eventuallyTrue(t, "the next one is sent", func() bool { return len(s.userTexts(t, task.ID)) == 2 })
	s.goneAt(t, halfway["the end is written down"], task.ID, says)
	s.isCut(t, task.ID)
	time.Sleep(50 * time.Millisecond)
	if q, paused := s.lastQueue(t, task.ID); !slices.Equal(q, []string{"再检查"}) || !paused || len(s.userTexts(t, task.ID)) != 2 {
		t.Fatalf("queue %q paused %v", q, paused)
	}
}

// While riftd stops, a turn may still end; what was queued behind it is not said to an agent that is going.
func TestTheQueueWaitsForTheNextRiftd(t *testing.T) {
	s := newSleeper(t)
	task := s.create(t, protocol.PermissionAuto, "做")
	s.enqueue(t, task.ID, "然后写说明")
	s.m.closing.Store(true)
	s.say(t, task.ID, says, goodEnd)
	if got := s.userTexts(t, task.ID); len(got) != 1 {
		t.Fatalf("messages %q", got)
	}
	s.m.Close()
	s.m = s.newManager(t)
	eventuallyTrue(t, "it is sent", func() bool { return len(s.userTexts(t, task.ID)) == 2 })
	// It is in the conversation a moment before the agent has it.
	eventuallyTrue(t, "the agent is told", func() bool { return s.ad.last().told() != "" })
	if told := s.ad.last().told(); told != "然后写说明" {
		t.Fatalf("told %q", told)
	}
	if types := s.types(t, task.ID); slices.Contains(types, "status:interrupted") {
		t.Fatalf("events %v", types)
	}
}

func TestAResultIsPassedOnOnceAfterATurnThatJustEnded(t *testing.T) {
	eachHalfway(t, func(t *testing.T, at string) {
		l := newListening(t, protocol.RoleBoss)
		boss := l.h.boss.ID
		if err := l.st.SetOwed(context.Background(), l.child); err != nil {
			t.Fatal(err)
		}
		l.send(t, l.child, "再做一件")
		l.goneAt(t, at, l.child, protocol.Event{Type: protocol.EventAssistantText, Text: "第二次的结果"}, goodEnd)
		l.done(t, l.child)
		got := l.h.waitTold(t, boss, 2)[1]
		mentions(t, got.Text, "第二次的结果", "这一轮做完了")
		if got.From[0].Kind != protocol.MessageDone || got.From[0].More {
			t.Fatalf("%+v", got.From)
		}
		l.ends(t, boss, goodEnd)
		l.wait(t, boss, protocol.TaskIdle)
		l.restart(t)
		l.toldTimes(t, 2)
		if notes := find(l.events(t, boss), protocol.EventNotice); len(notes) != 0 {
			t.Fatalf("the boss is told more: %+v", notes)
		}
	})
}

// A boss that was just done, in its main conversation or one beside it, hears of what came meanwhile as if nothing had been.
func TestABossThatWasJustDoneHearsOn(t *testing.T) {
	for _, role := range []protocol.TaskRole{protocol.RoleBoss, protocol.RoleBossChat} {
		t.Run(string(role), func(t *testing.T) {
			eachHalfway(t, func(t *testing.T, at string) {
				l := newListening(t, role)
				boss := l.h.boss.ID
				l.send(t, boss, "看看进度")
				l.again(t, "第二次的结果")
				before := l.now(t, boss).Unread
				l.goneAt(t, at, boss, protocol.Event{Type: protocol.EventAssistantText, Text: "都在做"}, goodEnd)
				got := l.h.waitTold(t, boss, 2)[1]
				mentions(t, got.Text, "第二次的结果")
				if told := l.session(t, boss).told(); strings.Contains(told, "打断") || strings.Contains(told, "重启") {
					t.Fatalf("told %q", told)
				}
				if x := l.now(t, boss); x.CutOff != nil || x.Unread != before+1 {
					t.Fatalf("unread %d after %d: %+v", x.Unread, before, x)
				}
				l.ends(t, boss, goodEnd)
				l.wait(t, boss, protocol.TaskIdle)
				l.toldTimes(t, 2)
			})
		})
	}
}

func TestHowATurnEnded(t *testing.T) {
	ev := func(typ protocol.EventType) protocol.Event { return protocol.Event{Type: typ} }
	is := func(s protocol.TaskStatus) protocol.Event {
		return protocol.Event{Type: protocol.EventStatus, Status: s}
	}
	said, rests, runs, result := ev(protocol.EventUserMessage), is(protocol.TaskIdle), is(protocol.TaskRunning), ev(protocol.EventToolResult)
	cut := is(protocol.TaskInterrupted)
	cut.Cut = true
	for _, c := range []struct {
		name string
		evs  []protocol.Event
		kind protocol.AgentKind
		want protocol.TaskStatus
	}{
		{name: "nothing said yet"},
		{name: "a second message", evs: []protocol.Event{said, goodEnd, rests, said, says, goodEnd}, want: protocol.TaskIdle},
		{name: "a second message not answered", evs: []protocol.Event{said, goodEnd, rests, said}},
		{name: "after the script of a project", evs: []protocol.Event{ev(protocol.EventInitScriptStart), runs, ev(protocol.EventInitScriptDone), said, says, goodEnd}, want: protocol.TaskIdle},
		{name: "after one that was cut off", evs: []protocol.Event{said, cut, said, says, goodEnd}, want: protocol.TaskIdle},
		{name: "cut off", evs: []protocol.Event{said, cut}},
		{name: "a copy that did nothing", evs: []protocol.Event{said, goodEnd, ev(protocol.EventForked)}},
		{name: "the first turn of a copy", evs: []protocol.Event{said, says, ev(protocol.EventForked), said, says, goodEnd}, want: protocol.TaskIdle},
		{name: "gone back", evs: []protocol.Event{said, goodEnd, rests, ev(protocol.EventRewound)}},
		{name: "went on by itself and is done", evs: []protocol.Event{said, goodEnd, rests, runs, says, goodEnd}, want: protocol.TaskIdle},
		{name: "said into a turn after a step", evs: []protocol.Event{said, result, said, says, goodEnd, rests}},
		{name: "Antigravity shows it nothing in a turn", kind: protocol.AgentAntigravity, evs: []protocol.Event{said, said, result, says, goodEnd}},
		{name: "Antigravity then takes it up", kind: protocol.AgentAntigravity, evs: []protocol.Event{said, said, says, goodEnd, rests, runs, says, goodEnd}, want: protocol.TaskIdle},
	} {
		end, ok := howItEnded(c.evs, protocol.AgentKind(orElse(string(c.kind), string(protocol.AgentClaudeCode))), false)
		if ok != (c.want != "") || ok && end.status != c.want {
			t.Errorf("%s: %+v %v, want %q", c.name, end, ok, c.want)
		}
	}
}
