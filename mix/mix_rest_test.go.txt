//go:build realtime

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixRest: what another task had go on elsewhere gives up its place (decision 0284), beside and after earlier ones.

// quick is today's Rift that takes the word of an older one after 20 seconds instead of an hour.
const quick = "quick"

// restHands is how much is at work by the count of the device of the boss; -1 when that has none.
func restHands(r *riftd) int {
	var list protocol.TodoList
	r.do("GET", "/v1/todos", nil, &list)
	for _, h := range list.Hands {
		if h.CategoryID == "work" {
			return len(h.Busy)
		}
	}
	return -1
}

// another is a task on desk that no boss gave, which has x go on with text. With a slow turn x is at something else first:
// the fake agent takes no command out of a message with words of Rift before it.
func (a *mixBossed) another(t *testing.T, x protocol.Task, text, slow string) {
	t.Helper()
	if slow != "" {
		a.box.say(x.ID, slow)
		a.box.wait(x.ID, protocol.TaskRunning)
	}
	var other protocol.Task
	if code := a.desk.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[a.desk], Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll,
		Prompt: "hi", ClientMsgID: fmt.Sprint(time.Now().UnixNano())}, &other); code/100 != 2 {
		t.Fatalf("create = %d", code)
	}
	a.desk.wait(other.ID, protocol.TaskIdle)
	a.desk.say(other.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"`+text+`"}]]`)
	within(t, 60*time.Second, "it goes on or is to", func() bool {
		return slow != "" && restHands(a.desk) == 1 || slices.ContainsFunc(a.box.events(x.ID), func(e protocol.Event) bool {
			return e.Type == protocol.EventUserMessage && strings.Contains(e.Text, text)
		})
	})
	a.desk.wait(other.ID, protocol.TaskIdle)
}

func staysAt(t *testing.T, r *riftd, n int, d time.Duration, what string) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if got := restHands(r); got != n {
			t.Fatalf("%s: %d at work, want %d", what, got, n)
		}
	}
}

func TestMixRest(t *testing.T) {
	// What the release leaves behind is put right once both are updated, whichever goes first.
	for _, first := range []string{"desk", "box"} {
		t.Run("left_over_"+first+"_first", func(t *testing.T) {
			t.Parallel()
			a := mixBossedOn(t, serverNow, "v0.1.9", "v0.1.9")
			x := a.child(t, "付款页改版")
			a.another(t, x, "second-word", "")
			a.box.wait(x.ID, protocol.TaskIdle)
			staysAt(t, a.desk, 1, 30*time.Second, "the release leaves it")
			order := []*riftd{a.desk, a.box}
			if first == "box" {
				slices.Reverse(order)
			}
			for i, r := range order {
				r.kill()
				r.bin = mixBin(t, today, "riftd")
				r.start()
				within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
				if i == 0 {
					staysAt(t, a.desk, 1, 25*time.Second, "one of them is updated")
				}
			}
			within(t, 60*time.Second, "its place is free", func() bool { return restHands(a.desk) == 0 })
		})
	}
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9"} {
		t.Run("works_on_"+old, func(t *testing.T) {
			t.Parallel()
			a := mixBossedOn(t, serverNow, quick, old)
			x := a.child(t, "付款页改版")
			within(t, 30*time.Second, "nothing is at work", func() bool { return restHands(a.desk) == 0 })
			a.another(t, x, "second-word", "[[slow 50000]]")
			staysAt(t, a.desk, 1, 38*time.Second, "it is at work")
			within(t, 90*time.Second, "its place is free", func() bool { return restHands(a.desk) == 0 })
			if n := len(mixTold(a.desk, a.boss.ID, x.ID)); n != 1 {
				t.Errorf("the boss was told %d times", n)
			}
		})
		t.Run("boss_on_"+old, func(t *testing.T) {
			t.Parallel()
			a := mixBossedOn(t, serverNow, old, today)
			x := a.child(t, "付款页改版")
			a.another(t, x, "second-word", "")
			a.box.wait(x.ID, protocol.TaskIdle)
			a.desk.say(a.boss.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"third-word"}]]`)
			within(t, 60*time.Second, "the boss hears of what it asked", func() bool { return len(mixTold(a.desk, a.boss.ID, x.ID)) == 2 })
		})
	}
	t.Run("both_"+today, func(t *testing.T) {
		t.Parallel()
		a := mixBossedOn(t, today, today, today)
		x := a.child(t, "付款页改版")
		one := 1
		if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &one}}, nil); code != 200 {
			t.Fatalf("ways = %d", code)
		}
		a.another(t, x, "second-word", "[[slow 40000]]")
		a.desk.say(a.boss.ID, `[[rift start_task {"text":"next-one","project":"proj","device":"box","title":"下一件"}]]`)
		within(t, 30*time.Second, "it waits", func() bool { return lineTodo(a.desk, "", "下一件").Queue != nil })
		staysAt(t, a.desk, 1, 20*time.Second, "it is at work")
		if n := len(lineChildren(a.box, a.boss.ID, "next-one")); n != 0 {
			t.Fatal("begun without room")
		}
		within(t, 90*time.Second, "the next begins by itself", func() bool { return len(lineChildren(a.box, a.boss.ID, "next-one")) == 1 })
	})
}
