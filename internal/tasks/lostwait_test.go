package tasks

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/store"
)

// lostKind and lostWords are how the word of what was lost looks in the conversation, and to the agent.
const (
	lostKind  = protocol.MessageKind("lost")
	lostWords = "不会再通知你"
	secret    = "TOKEN=abc123"
)

// inVain is a boss, in the conversation id, whose turns the test plays.
type inVain struct {
	*staged
	id string
}

func newInVain(t *testing.T, beside bool) *inVain {
	t.Helper()
	v := &inVain{staged: newStaged(t)}
	if v.id = v.staged.boss.ID; beside {
		chat, err := v.m.StartBossChat(context.Background(), "work")
		if err != nil {
			t.Fatal(err)
		}
		v.id = chat.ID
	}
	return v
}

func behind(id, what string) []protocol.Event {
	in := map[string]any{"command": secret + " gh run watch 1", "run_in_background": true}
	if what != "" {
		in["description"] = what
	}
	return []protocol.Event{{Type: protocol.EventToolCall, ToolUseID: id, Tool: "Bash", Input: in},
		{Type: protocol.EventTaskStarted, ToolUseID: id, AgentTaskID: "a" + id, Background: true},
		{Type: protocol.EventToolResult, ToolUseID: id, Text: "running"}}
}

func endOf(id string, how protocol.StepStatus) protocol.Event {
	return protocol.Event{Type: protocol.EventTaskFinished, ToolUseID: id, AgentTaskID: "a" + id, StepStatus: how, Text: "gh run watch"}
}

// waits has the boss, asked for text, leave what is named in the background and end its turn.
func (v *inVain) waits(t *testing.T, text string, what ...string) *cue {
	t.Helper()
	v.send(t, v.id, text)
	c := v.turn(t, text)
	v.leaves(t, c, what...)
	return c
}

func (v *inVain) leaves(t *testing.T, c *cue, what ...string) {
	t.Helper()
	n := v.turns(t, v.id)
	for i, w := range what {
		c.emits(behind(fmt.Sprintf("bg%d_%d", c.n, i), w)...)
	}
	c.says("在跑检查").ends()
	v.word(t, v.id, n)
	v.wait(t, v.id, protocol.TaskIdle)
}

// killed ends riftd at once, with nothing written down, and starts it again.
func (v *inVain) killed(t *testing.T) {
	t.Helper()
	v.m.ready.Store(false)
	v.lockTask(t, v.id, func(x *task) {
		if s := x.sess; s != nil {
			x.sess = nil
			_ = s.Close()
		}
	})
	v.restart(t)
}

// ends are the ways in which what a boss waits for is lost.
var ends = map[string]func(t *testing.T, v *inVain, c *cue){
	"riftd is restarted": func(t *testing.T, v *inVain, _ *cue) { v.restart(t) },
	"riftd is killed":    func(t *testing.T, v *inVain, _ *cue) { v.killed(t) },
	"its agent is gone":  func(_ *testing.T, _ *inVain, c *cue) { _ = c.sess.Close() },
	"its agent is told to go": func(_ *testing.T, _ *inVain, c *cue) {
		c.emits(endOf(fmt.Sprintf("bg%d_0", c.n), protocol.StepStopped))
		_ = c.sess.Close()
	},
}

func (v *inVain) lostNotes(t *testing.T) (out []protocol.Event) {
	t.Helper()
	for _, ev := range find(v.events(t, v.id), protocol.EventUserMessage) {
		if len(ev.From) == 1 && ev.From[0].Kind == lostKind {
			out = append(out, ev)
		}
	}
	return out
}

// quiet fails when the boss is woken although nobody asked it anything.
func (v *inVain) quiet(t *testing.T) {
	t.Helper()
	time.Sleep(150 * time.Millisecond)
	v.stage.mu.Lock()
	defer v.stage.mu.Unlock()
	for _, c := range v.open {
		t.Errorf("woken with %q", c.told)
	}
}

func TestABossIsWokenOnceForWhatItWaitsForInVain(t *testing.T) {
	for name, end := range ends {
		for _, beside := range []bool{false, true} {
			t.Run(fmt.Sprint(name, ", beside: ", beside), func(t *testing.T) {
				v := newInVain(t, beside)
				c := v.waits(t, "合并前先跑检查", "等检查跑完")
				n := v.turns(t, v.id)
				end(t, v, c)
				woken := v.turn(t, lostWords)
				mentions(t, woken.told, "「等检查跑完」", "断了，没有结果", "没有替你重新运行", "先用只查看的办法核对")
				leavesOut(t, woken.told, secret, "gh run watch")
				notes := v.lostNotes(t)
				if len(notes) != 1 {
					t.Fatalf("%d notes", len(notes))
				}
				mentions(t, notes[0].Text, "来自 Rift，不是用户说的", "「等检查跑完」")
				leavesOut(t, notes[0].Text, secret, "gh run watch")
				woken.says("检查其实过了，接着合并").ends()
				if got := v.word(t, v.id, n); got != "" {
					t.Errorf("what it makes of that reaches the user as %q", got)
				}
				v.wait(t, v.id, protocol.TaskIdle)
				v.restart(t)
				v.quiet(t)
				v.killed(t)
				v.quiet(t)
				if n := len(v.lostNotes(t)); n != 1 {
					t.Errorf("told %d times", n)
				}
			})
		}
	}
}

// Whatever stops riftd again before the boss got to hear of it, it is told all the same.
func TestALossIsKeptUntilTheBossIsTold(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, v *inVain){"restarted": func(t *testing.T, v *inVain) { v.restart(t) }, "killed": func(t *testing.T, v *inVain) { v.killed(t) }} {
		t.Run(name, func(t *testing.T) {
			v := newInVain(t, false)
			net := atomic.Bool{}
			v.opt.Online, v.opt.OnlineWait = net.Load, 100*time.Millisecond
			v.waits(t, "合并前先跑检查", "等检查跑完")
			for range 3 {
				end(t, v)
				v.quiet(t)
			}
			// Without a network it would only break down.
			net.Store(true)
			v.turn(t, lostWords).says("好").ends()
			v.wait(t, v.id, protocol.TaskIdle)
			if n := len(v.lostNotes(t)); n != 1 {
				t.Errorf("told %d times", n)
			}
		})
	}
}

func TestAllThatIsLostIsNamedAtOnce(t *testing.T) {
	v := newInVain(t, false)
	v.waits(t, "先跑检查和打包", "等检查跑完", "", "打安装包")
	v.killed(t)
	mentions(t, v.turn(t, lostWords).told, "「等检查跑完」", "一条没写说明的命令", "「打安装包」")
	if n := len(v.lostNotes(t)); n != 1 {
		t.Errorf("told %d times", n)
	}
}

func TestWhatWasDoneButNotHeardOfCountsAsDone(t *testing.T) {
	for how, words := range map[protocol.StepStatus]string{protocol.StepCompleted: "已经跑完，没有出错", protocol.StepFailed: "失败了"} {
		for name, end := range map[string]func(t *testing.T, v *inVain, c *cue){"riftd is restarted": ends["riftd is restarted"], "riftd is killed": ends["riftd is killed"], "its agent is gone": ends["its agent is gone"]} {
			t.Run(fmt.Sprint(how, " as ", name), func(t *testing.T) {
				v := newInVain(t, false)
				c := v.waits(t, "合并前先跑检查", "等检查跑完")
				c.emits(endOf(fmt.Sprintf("bg%d_0", c.n), how))
				v.waitEvent(t, v.id, "the end of the command", isType(protocol.EventTaskFinished))
				end(t, v, c)
				told := v.turn(t, lostWords).told
				mentions(t, told, "「等检查跑完」", words)
				leavesOut(t, told, "断了，没有结果")
				mentions(t, v.lostNotes(t)[0].Text, "在后台跑完了", "「等检查跑完」")
			})
		}
	}
}

func TestABossThatWaitsForNothingIsLeftAlone(t *testing.T) {
	ctx := context.Background()
	for name, do := range map[string]func(t *testing.T, v *inVain){
		"nothing in the background": func(t *testing.T, v *inVain) { v.waits(t, "说一句") },
		"it heard of the end": func(t *testing.T, v *inVain) {
			c := v.waits(t, "合并前先跑检查", "等检查跑完")
			n := v.turns(t, v.id)
			c.emits(endOf(fmt.Sprintf("bg%d_0", c.n), protocol.StepCompleted))
			c.says("检查过了").ends()
			v.word(t, v.id, n)
			v.wait(t, v.id, protocol.TaskIdle)
		},
		"it heard of the end and had nothing to say": func(t *testing.T, v *inVain) {
			c := v.waits(t, "合并前先跑检查", "等检查跑完")
			n := v.turns(t, v.id)
			c.emits(endOf(fmt.Sprintf("bg%d_0", c.n), protocol.StepCompleted))
			c.ends()
			v.word(t, v.id, n)
		},
		"it heard of the end in the middle of a turn": func(t *testing.T, v *inVain) {
			v.waits(t, "合并前先跑检查", "等检查跑完")
			v.send(t, v.id, "再看看别的")
			c := v.turn(t, "再看看别的")
			n := v.turns(t, v.id)
			c.emits(endOf(fmt.Sprintf("bg%d_0", c.n-1), protocol.StepCompleted))
			c.says("别的也好，检查也过了").ends()
			v.word(t, v.id, n)
			v.wait(t, v.id, protocol.TaskIdle)
		},
		"another is the boss now": func(t *testing.T, v *inVain) {
			v.waits(t, "合并前先跑检查", "等检查跑完")
			if err := v.cats.SetBoss("work", "t_new"); err != nil {
				t.Fatal(err)
			}
		},
		"what its sub-agent left": func(t *testing.T, v *inVain) {
			v.send(t, v.id, "看看代码")
			c := v.turn(t, "看看代码")
			evs := behind("sub", "找文件")
			evs[0].ParentToolUseID, evs[2].ParentToolUseID = "agent", "agent"
			c.emits(evs...)
			n := v.turns(t, v.id)
			c.says("看完了").ends()
			v.word(t, v.id, n)
			v.wait(t, v.id, protocol.TaskIdle)
		},
		"the user stopped it": func(t *testing.T, v *inVain) {
			v.waits(t, "合并前先跑检查", "等检查跑完")
			v.send(t, v.id, "再看看别的")
			v.turn(t, "再看看别的")
			if err := v.m.Interrupt(ctx, v.id); err != nil {
				t.Fatal(err)
			}
			v.wait(t, v.id, protocol.TaskInterrupted)
		},
		"it is in the archive": func(t *testing.T, v *inVain) {
			v.waits(t, "合并前先跑检查", "等检查跑完")
			if _, err := v.m.SetArchived(ctx, v.id, true, true); err != nil {
				t.Fatal(err)
			}
		},
		"the user does without it": func(t *testing.T, v *inVain) {
			v.waits(t, "合并前先跑检查", "等检查跑完")
			v.set(t, "work", protocol.CategoryChange{Off: ptr(true)})
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := newInVain(t, name == "it is in the archive")
			do(t, v)
			v.restart(t)
			v.quiet(t)
			v.killed(t)
			v.quiet(t)
		})
	}
}

// Those that go or are put away are told nothing, even before riftd got to that.
func TestWhoHearsOfALoss(t *testing.T) {
	b := newBossed(t)
	hears := func(change func(*task)) (is bool) {
		b.lockBoss(t, func(x *task) {
			was := x.t
			change(x)
			is = b.m.hearsOfLost(x)
			x.t, x.stop = was, nil
		})
		return is
	}
	as := func(*task) {}
	if !hears(as) {
		t.Error("the boss there is does not")
	}
	if hears(func(x *task) { x.t.Archived = true }) {
		t.Error("one in the archive does")
	}
	if hears(func(x *task) { x.stop = &store.Stop{} }) {
		t.Error("one the user stopped does")
	}
	if err := b.cats.SetBoss("work", "t_new"); err != nil {
		t.Fatal(err)
	}
	if hears(as) {
		t.Error("one whose place another took does")
	}
}

// A command the user stopped is not lost: they know.
func TestWhatTheUserStoppedIsNotLost(t *testing.T) {
	b := newBossed(t)
	b.send(t, b.boss.ID, "[[longtask bash 60000 bg]]")
	started := b.waitEvent(t, b.boss.ID, "the command", func(ev protocol.Event) bool { return ev.Type == protocol.EventTaskStarted && ev.Background })
	b.wait(t, b.boss.ID, protocol.TaskIdle)
	if err := b.m.StopStep(context.Background(), b.boss.ID, started.ToolUseID); err != nil {
		t.Fatal(err)
	}
	b.waitEvent(t, b.boss.ID, "its end", isType(protocol.EventTaskFinished))
	b.restart(t)
	time.Sleep(200 * time.Millisecond)
	for _, ev := range find(b.events(t, b.boss.ID), protocol.EventUserMessage) {
		if len(ev.From) > 0 {
			t.Errorf("woken: %+v", ev)
		}
	}
}

// What the boss is told first brings it along, so it is not woken for that alone.
func TestALossComesWithWhatIsSaidFirst(t *testing.T) {
	v := newInVain(t, false)
	v.m.opt.ReportDelay = time.Hour
	c := v.waits(t, "合并前先跑检查", "等检查跑完")
	_ = c.sess.Close()
	eventuallyTrue(t, "its process is gone", func() bool {
		var gone bool
		v.lockTask(t, v.id, func(x *task) { gone = x.sess == nil })
		return gone
	})
	v.send(t, v.id, "怎么样了")
	now := v.turn(t, "怎么样了")
	mentions(t, now.told, lostWords, "「等检查跑完」")
	now.says("断了，重新跑").ends()
	v.wait(t, v.id, protocol.TaskIdle)
	v.restart(t)
	v.quiet(t)
	if n := len(v.lostNotes(t)); n != 0 {
		t.Errorf("told %d times by itself", n)
	}
}

// What it makes of a loss is for the user to see, also when it hears of that along with a result that is not.
func TestALossThatComesWithAResultShows(t *testing.T) {
	for _, lost := range []bool{false, true} {
		v := newInVain(t, false)
		v.m.opt.ReportDelay = time.Hour
		v.gives(t, v.id, "修好白屏", true)
		v.gives(t, v.id, "首页提速", true)
		first, second := v.turn(t, "修好白屏"), v.turn(t, "首页提速")
		v.changes(first).says("修好了").ends()
		// Begun for a result, so that nobody else waits for it.
		c := v.turn(t, "修好了")
		v.leaves(t, c, "等检查跑完")
		if lost {
			_ = c.sess.Close()
			v.waitEvent(t, v.id, "the end of the command", isType(protocol.EventTaskFinished))
		}
		n := v.turns(t, v.id)
		v.changes(second).says("快了一半").ends()
		now := v.turn(t, "快了一半")
		if got := strings.Contains(now.told, lostWords); got != lost {
			t.Fatalf("lost %v, told %q", lost, now.told)
		}
		now.says("首页也合好了").ends()
		want := protocol.WordProgress
		if lost {
			want = ""
		}
		if got := v.word(t, v.id, n); got != want {
			t.Errorf("lost %v: it reaches the user as %q, want %q", lost, got, want)
		}
	}
}

// A result that comes at the same time and the loss are each told once, however they meet.
func TestALossAndAResultAreEachToldOnce(t *testing.T) {
	v := newInVain(t, false)
	v.gives(t, v.id, "修好白屏", true)
	work := v.turn(t, "修好白屏")
	v.waits(t, "合并前先跑检查", "等检查跑完")
	v.m.ready.Store(false)
	work.says("白屏修好了").ends()
	time.Sleep(50 * time.Millisecond)
	v.killed(t)
	losses, results := 0, 0
	eventuallyTrue(t, "it knows both", func() bool {
		v.stage.mu.Lock()
		open := slices.Clone(v.open)
		v.open = nil
		v.stage.mu.Unlock()
		for _, c := range open {
			losses += strings.Count(c.told, lostWords)
			results += strings.Count(c.told, "白屏修好了")
			c.says("好").ends()
		}
		return losses > 0 && results > 0
	})
	v.wait(t, v.id, protocol.TaskIdle)
	v.quiet(t)
	if losses != 1 || results != 1 {
		t.Errorf("told of the loss %d times, of the result %d times", losses, results)
	}
}

// Woken too often it is not woken again, and that is put before the user instead of nothing at all.
func TestABossPastItsLimitShowsWhatItLost(t *testing.T) {
	v := newInVain(t, false)
	c := v.waits(t, "合并前先跑检查", "等检查跑完")
	v.lockTask(t, v.id, func(x *task) { x.wakes = maxWakes })
	_ = c.sess.Close()
	got := v.wait(t, v.id, protocol.TaskInterrupted)
	if got.CutOff == nil || got.CutOff.Later || got.CutOff.Going {
		t.Fatalf("the user is not asked: %+v", got.CutOff)
	}
	said := func() (n int) {
		for _, ev := range find(v.events(t, v.id), protocol.EventNotice) {
			if strings.Contains(ev.Text, "「等检查跑完」") && strings.Contains(ev.Text, "先停下来") {
				n++
			}
		}
		return n
	}
	v.quiet(t)
	v.restart(t)
	v.quiet(t)
	if n := said(); n != 1 {
		t.Fatalf("said %d times", n)
	}
	now, err := v.m.Task(context.Background(), v.id)
	if err != nil || now.CutOff == nil {
		t.Fatalf("%+v %v", now, err)
	}
	if _, err := v.m.Continue(context.Background(), v.id, now.CutOff.ID); err != nil {
		t.Fatal(err)
	}
	mentions(t, v.turn(t, lostWords).told, "「等检查跑完」")
}

// hears has what the boss left in the background come to its end, and the boss say something about that.
func (v *inVain) hears(t *testing.T, c *cue) {
	t.Helper()
	n := v.turns(t, v.id)
	c.emits(endOf(fmt.Sprintf("bg%d_0", c.n), protocol.StepCompleted))
	c.says("检查过了").ends()
	v.word(t, v.id, n)
	v.wait(t, v.id, protocol.TaskIdle)
}

// looks has the boss run something in the foreground, which Claude Code tells of like what is left in the background.
func looks(c *cue) {
	id := fmt.Sprint("fg", c.n)
	c.emits(protocol.Event{Type: protocol.EventToolCall, ToolUseID: id, Tool: "Bash", Input: map[string]any{"command": "git status"}},
		protocol.Event{Type: protocol.EventTaskStarted, ToolUseID: id, AgentTaskID: "a" + id},
		endOf(id, protocol.StepCompleted), protocol.Event{Type: protocol.EventToolResult, ToolUseID: id, Text: "ok"})
}

// held fails unless the boss stopped for the user, who is told why once.
func (v *inVain) held(t *testing.T, words ...string) protocol.Task {
	t.Helper()
	got := v.wait(t, v.id, protocol.TaskInterrupted)
	if got.CutOff == nil || got.CutOff.Later || got.CutOff.Going {
		t.Fatalf("the user is not asked: %+v", got.CutOff)
	}
	v.quiet(t)
	n := 0
	for _, ev := range find(v.events(t, v.id), protocol.EventNotice) {
		if strings.Contains(ev.Text, "先停下来") {
			mentions(t, ev.Text, words...)
			n++
		}
	}
	if n != 1 {
		t.Errorf("said %d times", n)
	}
	return got
}

// How often it went on by itself is known over restarts as well.
func TestTheLimitHoldsOverRestarts(t *testing.T) {
	v := newInVain(t, false)
	v.waits(t, "合并前先跑检查", "等检查跑完")
	for range maxWakes {
		v.killed(t)
		c := v.turn(t, lostWords)
		v.leaves(t, c, "等检查跑完")
		v.hears(t, c)
		n := v.turns(t, v.id)
		c.emits(behind("again"+fmt.Sprint(c.n), "再等一次")...)
		c.says("再等一次").ends()
		v.word(t, v.id, n)
		v.wait(t, v.id, protocol.TaskIdle)
	}
	v.killed(t)
	v.held(t, "「再等一次」", fmt.Sprint("连续自动处理了 ", maxWakes, " 次"))
}

// A command that takes riftd or its agent down each time does not have the boss begin that again and again.
func TestABossThatLosesTheSameTooOftenIsHeld(t *testing.T) {
	for _, name := range []string{"riftd is killed", "riftd is restarted", "its agent is gone"} {
		t.Run(name, func(t *testing.T) {
			v := newInVain(t, false)
			c := v.waits(t, "合并前先跑检查", "等检查跑完")
			for i := range maxVain {
				ends[name](t, v, c)
				c = v.turn(t, lostWords)
				if again := strings.Contains(c.told, fmt.Sprintf("连着第 %d 次断开", i+1)); again != (i > 0) {
					t.Errorf("the time it lost it for the %dth time it is told %q", i+1, c.told)
				}
				looks(c)
				v.leaves(t, c, "等检查跑完")
			}
			ends[name](t, v, c)
			v.held(t, "「等检查跑完」", fmt.Sprintf("连着断了 %d 次", maxVain+1), "点“继续”")
			v.restart(t)
			got := v.held(t)
			if _, err := v.m.Continue(context.Background(), v.id, got.CutOff.ID); err != nil {
				t.Fatal(err)
			}
			// From here it counts anew.
			c = v.turn(t, lostWords)
			v.leaves(t, c, "等检查跑完")
			ends[name](t, v, c)
			v.turn(t, lostWords)
		})
	}
}

func TestWhatHasTheLossesCountAnew(t *testing.T) {
	for name, do := range map[string]func(t *testing.T, v *inVain, c *cue) *cue{
		"it waited with success": func(t *testing.T, v *inVain, c *cue) *cue {
			v.hears(t, c)
			n := v.turns(t, v.id)
			c.n += 1000
			c.emits(behind(fmt.Sprintf("bg%d_0", c.n), "等检查跑完")...)
			c.says("再跑一遍").ends()
			v.word(t, v.id, n)
			v.wait(t, v.id, protocol.TaskIdle)
			return c
		},
		"the user said something": func(t *testing.T, v *inVain, _ *cue) *cue { return v.waits(t, "再跑一遍", "等检查跑完") },
	} {
		t.Run(name, func(t *testing.T) {
			v := newInVain(t, false)
			c := v.waits(t, "合并前先跑检查", "等检查跑完")
			lose := func() {
				v.killed(t)
				c = v.turn(t, lostWords)
				v.leaves(t, c, "等检查跑完")
			}
			for range maxVain {
				lose()
			}
			do(t, v, c)
			for range maxVain {
				lose()
			}
			v.killed(t)
			v.held(t)
		})
	}
}

// Nor does a result wake it then: it would hear of the loss along with that. The result waits for the user as well.
func TestAResultDoesNotWakeABossThatIsHeld(t *testing.T) {
	v := newInVain(t, false)
	v.gives(t, v.id, "修好白屏", true)
	work := v.turn(t, "修好白屏")
	c := v.waits(t, "合并前先跑检查", "等检查跑完")
	for range maxVain {
		_ = c.sess.Close()
		c = v.turn(t, lostWords)
		v.leaves(t, c, "等检查跑完")
	}
	v.m.opt.ReportDelay = time.Hour
	_ = c.sess.Close()
	eventuallyTrue(t, "it is known", func() (known bool) {
		v.lockTask(t, v.id, func(x *task) { known = x.inVain() })
		return known
	})
	seen, stop := v.m.Subscribe(1000)
	defer stop()
	work.says("白屏修好了").ends()
	v.held(t, "「等检查跑完」")
	// Not for a moment either: a riftd that is gone just then would leave it like that for good.
	for more := true; more; {
		select {
		case n := <-seen:
			if n.Task != nil && n.Task.ID == v.id && n.Task.CutOff != nil && n.Task.CutOff.Later {
				t.Errorf("the user was not to be reminded: %+v", n.Task.CutOff)
			}
		default:
			more = false
		}
	}
	v.send(t, v.id, "接着做")
	c = v.turn(t, "接着做")
	mentions(t, c.told, lostWords)
	c.says("好").ends()
	v.turn(t, "白屏修好了")
}

// Gone right after its turn was over, before the task said so, it is woken for it as well and not taken for cut off.
func TestABossThatWasJustDoneIsWokenForWhatItLost(t *testing.T) {
	for _, role := range []protocol.TaskRole{protocol.RoleBoss, protocol.RoleBossChat} {
		t.Run(string(role), func(t *testing.T) {
			eachHalfway(t, func(t *testing.T, at string) {
				l := newListening(t, role)
				boss := l.h.boss.ID
				l.send(t, boss, "合并前先跑检查")
				l.goneAt(t, at, boss, append(behind("bg", "等检查跑完"), says, goodEnd)...)
				eventuallyTrue(t, "it is woken", func() bool { return strings.Contains(l.ad.last().told(), lostWords) })
				told := l.ad.last().told()
				mentions(t, told, "「等检查跑完」")
				leavesOut(t, told, "没有做完就被打断")
				if types := l.types(t, boss); slices.Contains(types, "status:interrupted") {
					t.Errorf("events %v", types)
				}
			})
		})
	}
}

// What a riftd before this one left behind is told of when it is from the time that was last up, and not when it is old.
func TestWhatAnOlderRiftdLeftBehind(t *testing.T) {
	for name, c := range map[string]struct {
		graceful bool
		old, all time.Duration
		want     bool
	}{
		"it has just stopped":                   {graceful: true, want: true},
		"it was killed":                         {want: true},
		"it stopped before a long weekend":      {graceful: true, all: 90 * time.Hour, want: true},
		"it was killed before a long weekend":   {all: 90 * time.Hour, want: true},
		"one before it stopped, days ago":       {graceful: true, old: 90 * time.Hour},
		"one before it was killed, days ago":    {old: 90 * time.Hour},
		"days before a long weekend, by itself": {graceful: true, old: 90 * time.Hour, all: 90 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			v := newInVain(t, false)
			v.waits(t, "合并前先跑检查", "等检查跑完")
			if c.graceful {
				v.m.Close()
			} else {
				v.m.ready.Store(false)
				v.lockTask(t, v.id, func(x *task) { s := x.sess; x.sess = nil; _ = s.Close() })
				v.m.Close()
			}
			db, err := sql.Open("sqlite", filepath.Join(os.Getenv("HOME"), "riftd.db")+"?_pragma=busy_timeout(5000)")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339Nano) }
			// An older one does not mark what it ends.
			if _, err := db.Exec(`UPDATE events SET data = json_set(json_remove(data, '$.cut'), '$.ts', ?) WHERE task_id = ?`, ago(c.old+c.all), v.id); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE tasks SET updated_at = ?`, ago(c.all)); err != nil {
				t.Fatal(err)
			}
			// There is no chance to tell it before the next one starts.
			net := atomic.Bool{}
			v.opt.Online, v.opt.OnlineWait = net.Load, 100*time.Millisecond
			v.m = v.newManager(t)
			v.quiet(t)
			v.restart(t)
			net.Store(true)
			if c.want {
				v.turn(t, lostWords)
			}
			v.quiet(t)
		})
	}
}
