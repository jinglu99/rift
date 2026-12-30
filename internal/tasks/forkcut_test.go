package tasks

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// copies are conversations whose agent is to begin with a copy of another one, none of them spoken in yet: what makes
// each, and what its agent then knows.
var copies = map[string]struct {
	make func(*testing.T, *bossed) string
	know string
}{
	"a fork": {func(t *testing.T, b *bossed) string {
		src := b.threeTurns(t)
		return b.fork(t, src.ID, b.turnEnds(t, src.ID)[1]).ID
	}, "一 | 二"},
	"a rewound task": {func(t *testing.T, b *bossed) string {
		src := b.threeTurns(t)
		b.rewind(t, src.ID, b.messages(t, src.ID)[2], true, false)
		return src.ID
	}, "一 | 二"},
	"a task rewound to its first message": {func(t *testing.T, b *bossed) string {
		src := b.threeTurns(t)
		b.rewind(t, src.ID, b.messages(t, src.ID)[0], true, false)
		return src.ID
	}, ""},
	"a talk beside a boss": {func(t *testing.T, b *bossed) string {
		chat, err := b.m.StartBossChat(context.Background(), "work")
		if err != nil {
			t.Fatal(err)
		}
		return chat.ID
	}, "你好"},
}

func eachCopy(t *testing.T, do func(t *testing.T, b *bossed, id, know string)) {
	for _, who := range slices.Sorted(maps.Keys(copies)) {
		t.Run(who, func(t *testing.T) {
			b := newBossed(t)
			do(t, b, copies[who].make(t, b), copies[who].know)
		})
	}
}

// transcript is the file Claude Code keeps the conversation of task id in, whether it is there or not.
func (e *env) transcript(t *testing.T, id string) string {
	t.Helper()
	task, err := e.st.Task(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Dir(e.workdir)
	if found, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", task.AgentSessionID+".jsonl")); len(found) > 0 {
		return found[0]
	}
	return filepath.Join(home, ".claude", "projects", "-new", task.AgentSessionID+".jsonl")
}

// away takes everything the agents remember away, and puts it back when called.
func (e *env) away(t *testing.T) func() {
	t.Helper()
	home := filepath.Dir(e.workdir)
	dirs := []string{filepath.Join(home, ".fakeclaude"), filepath.Join(home, ".claude", "projects")}
	for _, d := range dirs {
		if err := os.Rename(d, d+".away"); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		for _, d := range dirs {
			if err := os.RemoveAll(d); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(d+".away", d); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// remembers checks that the agent of id knows what it was to begin with, whatever came later.
func (e *env) remembers(t *testing.T, id, know string) {
	t.Helper()
	if got := e.ask(t, id, "[[history]]"); !strings.HasPrefix(got, "历史："+know) {
		t.Errorf("it knows %q, want it to begin with %q", got, know)
	}
}

// inOrder checks that got has every one of want, one after the other, each once.
func inOrder(t *testing.T, got string, want ...string) {
	t.Helper()
	at := -1
	for _, w := range want {
		i := strings.Index(got, w)
		if i <= at || strings.Count(got, w) != 1 {
			t.Errorf("it was told %q, want %q in it once, in order", got, want)
			return
		}
		at = i
	}
}

// The first turn was cut off by a restart: its message is in the conversation already, with all that came before.
func TestACopyGoesOnAfterItsFirstTurnWasCutOff(t *testing.T) {
	eachCopy(t, func(t *testing.T, b *bossed, id, know string) {
		b.send(t, id, "没答完的 [[slow 8000]]")
		eventuallyTrue(t, "the message is written down", func() bool {
			_, err := os.Stat(b.transcript(t, id))
			return err == nil
		})
		b.restart(t)
		cut := b.wait(t, id, protocol.TaskInterrupted)
		if cut.CutOff == nil {
			t.Fatalf("not cut off: %+v", cut)
		}
		if _, err := b.m.Continue(context.Background(), id, cut.CutOff.ID); err != nil {
			t.Fatal(err)
		}
		b.wait(t, id, protocol.TaskIdle)
		if told := b.ask(t, id, "[[recall]]"); !strings.Contains(told, "继续") || strings.Contains(told, "没答完的") {
			t.Errorf("it is told %q", told)
		}
		b.remembers(t, id, know)
		if now := b.wait(t, id, protocol.TaskIdle); now.AgentSessionID != cut.AgentSessionID {
			t.Error("it left its conversation for another one")
		}
		b.restart(t)
		b.remembers(t, id, know)
	})
}

// What riftd up to 0.1.8 left of such a conversation: messages it could not hand over, and the first one in it.
func TestACopyThatBrokeIsToldWhatItMissed(t *testing.T) {
	eachCopy(t, func(t *testing.T, b *bossed, id, know string) {
		b.send(t, id, "没答完的 [[slow 8000]]")
		eventuallyTrue(t, "the message is written down", func() bool {
			_, err := os.Stat(b.transcript(t, id))
			return err == nil
		})
		b.m.Close()
		b.brokeOnce(t, id, "在吗")
		b.m = b.newManager(t)
		b.ask(t, id, "现在呢")
		told := b.ask(t, id, "[[recall]]")
		inOrder(t, told, "还没有收到过", "在吗", "下面是这次的消息", "现在呢")
		if strings.Contains(told, "没答完的") {
			t.Errorf("it is told again what it knows: %q", told)
		}
		b.remembers(t, id, know)
	})
}

// The agent was ended before it had written the copy down: it is made again, and nothing the user said is missing.
func TestACopyIsMadeAgain(t *testing.T) {
	for what, left := range map[string]string{
		"nothing was there yet":       "",
		"only its id was taken":       `{"type":"mode","mode":"normal"}` + "\n",
		"part of the copy is missing": `{"type":"user","uuid":"99999999-2222-4333-8444-555555555555"}` + "\n",
	} {
		t.Run(what, func(t *testing.T) {
			eachCopy(t, func(t *testing.T, b *bossed, id, know string) {
				if know == "" && strings.Contains(left, "uuid") {
					t.Skip("it copies nothing")
				}
				b.m.Close()
				b.brokeOnce(t, id, "记住这句")
				if left != "" {
					p := b.transcript(t, id)
					if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(left), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				b.m = b.newManager(t)
				b.ask(t, id, "现在呢")
				inOrder(t, b.ask(t, id, "[[recall]]"), "还没有收到过", "记住这句", "下面是这次的消息", "现在呢")
				b.remembers(t, id, know)
				b.restart(t)
				b.remembers(t, id, know)
			})
		})
	}
}

// Without what it was to begin from it says so each time and begins nothing else; once that is back, it goes on from
// there and is told what it missed.
func TestACopyWaitsForWhatItBeginsFrom(t *testing.T) {
	eachCopy(t, func(t *testing.T, b *bossed, id, know string) {
		if know == "" {
			t.Skip("it needs nothing to begin from")
		}
		b.m.Close()
		back := b.away(t)
		b.m = b.newManager(t)
		for _, text := range []string{"第一次", "第二次"} {
			b.send(t, id, text)
			got := b.wait(t, id, protocol.TaskError)
			if !strings.Contains(got.LastError, "找不到这段对话之前的记录") {
				t.Errorf("it says %q", got.LastError)
			}
			b.waitReaped(t, id)
		}
		var said []string
		for _, ev := range find(b.events(t, id), protocol.EventError) {
			said = append(said, ev.Text)
		}
		if len(said) != 2 || strings.Contains(strings.Join(said, ""), "意外退出") {
			t.Errorf("the conversation shows %q", said)
		}
		if _, err := os.Stat(b.transcript(t, id)); err == nil {
			t.Error("another conversation began")
		}
		b.m.Close()
		back()
		b.m = b.newManager(t)
		b.ask(t, id, "第三次")
		inOrder(t, b.ask(t, id, "[[recall]]"), "还没有收到过", "第一次", "第二次", "下面是这次的消息", "第三次")
		b.remembers(t, id, know)
	})
}

// Riftd up to 0.1.8 forgot what a conversation was to begin from when that was not there at its first message.
func TestWhereACopyBeginsIsFoundAgain(t *testing.T) {
	eachCopy(t, func(t *testing.T, b *bossed, id, know string) {
		if know == "" {
			t.Skip("it needs nothing to begin from")
		}
		b.m.Close()
		b.brokeOnce(t, id, "找不到时说的")
		if err := b.st.ClearPendingFork(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		b.m = b.newManager(t)
		if strings.Contains(t.Name(), "rewound") {
			// Nothing tells which conversation it was.
			b.send(t, id, "现在呢")
			if got := b.wait(t, id, protocol.TaskError); !strings.Contains(got.LastError, "找不到这段对话之前的记录") {
				t.Errorf("it says %q", got.LastError)
			}
			return
		}
		b.ask(t, id, "现在呢")
		inOrder(t, b.ask(t, id, "[[recall]]"), "还没有收到过", "找不到时说的", "下面是这次的消息", "现在呢")
		b.remembers(t, id, know)
	})
}

// A process that ended by itself is no different from one a restart ended.
func TestACopyGoesOnAfterItsAgentWasKilled(t *testing.T) {
	b := newBossed(t)
	c := copies["a fork"]
	id := c.make(t, b)
	b.send(t, id, "[[crash]]")
	b.wait(t, id, protocol.TaskError)
	b.waitReaped(t, id)
	b.remembers(t, id, c.know)
}

// Nothing is copied a second time from a conversation that has moved on: a fork whose own is gone after it answered
// fails.
func TestACopyThatAnsweredAndIsGoneFails(t *testing.T) {
	b := newBossed(t)
	id := copies["a fork"].make(t, b)
	b.ask(t, id, "答过的")
	b.m.Close()
	b.forget(t, id)
	b.m = b.newManager(t)
	b.send(t, id, "还在吗")
	if got := b.wait(t, id, protocol.TaskError); !strings.Contains(got.LastError, "找不到这段对话之前的记录") {
		t.Errorf("it says %q", got.LastError)
	}
}
