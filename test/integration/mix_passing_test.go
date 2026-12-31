//go:build realtime

package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// mixWords is how each turn of a conversation reached the user, and how the task is in the list.
func mixWords(r *riftd, id string) (words []protocol.TurnWord, now protocol.Task) {
	for _, e := range r.events(id) {
		if e.Type == protocol.EventTurnDone && e.ParentToolUseID == "" {
			words = append(words, e.Word)
		}
	}
	var all []protocol.Task
	r.do("GET", "/v1/tasks", nil, &all)
	for _, x := range all {
		if x.ID == id {
			now = x
		}
	}
	return words, now
}

// merges has the boss of r give away what is no thing of its own for the user, and returns how it told them of that.
func merges(t *testing.T, r *riftd, boss, what string) (protocol.TurnWord, protocol.Task) {
	t.Helper()
	before, _ := mixWords(r, boss)
	r.say(boss, `[[rift start_task {"text":"`+what+`","project":"proj","off_board":true}]]`)
	within(t, 60*time.Second, "the boss is told of "+what, func() bool { w, _ := mixWords(r, boss); return len(w) == len(before)+2 })
	r.wait(boss, protocol.TaskIdle)
	w, now := mixWords(r, boss)
	return w[len(w)-1], now
}

// TestMixPassing: what asks nothing of the user (decision 0289), beside earlier ones and over an update and back.
func TestMixPassing(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9"} {
		t.Run(old, func(t *testing.T) {
			t.Run("work_on_it", func(t *testing.T) {
				t.Parallel()
				a := mixBossedOn(t, serverNow, today, old)
				a.child(t, "付款页改版")
				words, now := mixWords(a.desk, a.boss.ID)
				// It does not say whose turn it is: all of it shows.
				if w := words[len(words)-1]; w == protocol.WordProgress || now.Hushed || now.Unread == 0 {
					t.Errorf("a result from %s reaches the user as %q, hushed %v unread %d", old, w, now.Hushed, now.Unread)
				}
				if w, now := merges(t, a.desk, a.boss.ID, "合并甲"); w != protocol.WordProgress || !now.Hushed || !now.Passing {
					t.Errorf("one from here reaches them as %q, hushed %v", w, now.Hushed)
				}
				// The device from before reads the whole conversation.
				var there []protocol.Event
				if code := a.box.do("GET", "/v1/devices/"+a.id[a.desk]+"/v1/tasks/"+a.boss.ID+"/events", nil, &there); code != 200 || len(there) != len(a.desk.events(a.boss.ID)) {
					t.Errorf("%s reads it = %d, %d of %d events", old, code, len(there), len(a.desk.events(a.boss.ID)))
				}
			})
			t.Run("boss_on_it", func(t *testing.T) {
				t.Parallel()
				a := mixBossedOn(t, serverNow, old, today)
				a.child(t, "付款页改版")
				w, now := merges(t, a.desk, a.boss.ID, "合并甲")
				if w != "" || now.Hushed || now.Passing {
					t.Errorf("a boss of %s has %q, hushed %v", old, w, now.Hushed)
				}
				if text := lastOf(a.desk.events(a.boss.ID), protocol.EventAssistantText).Text; !strings.Contains(text, "合并甲") {
					t.Errorf("it says %q", text)
				}
			})
			t.Run("both_of_today", func(t *testing.T) {
				t.Parallel()
				if old != "v0.1.9" {
					t.Skip("once is enough")
				}
				a := mixBossedOn(t, serverNow, today, today)
				a.child(t, "付款页改版")
				words, _ := mixWords(a.desk, a.boss.ID)
				// Nothing it did changed code: the user is to look at it, and the other device says so.
				if w := words[len(words)-1]; w != protocol.WordRead {
					t.Errorf("an answer from the other device reaches the user as %q", w)
				}
			})
			t.Run("updated", func(t *testing.T) {
				t.Parallel()
				a := mixBossedOn(t, serverNow, old, old)
				if w, _ := merges(t, a.desk, a.boss.ID, "合并甲"); w != "" {
					t.Fatalf("%s says %q", old, w)
				}
				was, before := mixWords(a.desk, a.boss.ID)
				a.desk.kill()
				a.desk.bin = mixBin(t, today, "riftd")
				a.desk.start()
				a.desk.wait(a.boss.ID, protocol.TaskIdle)
				if w, now := mixWords(a.desk, a.boss.ID); len(w) != len(was) || now.Hushed || now.Unread != before.Unread {
					t.Errorf("after the update %v, hushed %v unread %d, before %d", w, now.Hushed, now.Unread, before.Unread)
				}
				w, now := merges(t, a.desk, a.boss.ID, "合并乙")
				if w != protocol.WordProgress || !now.Hushed {
					t.Errorf("after the update it reaches the user as %q", w)
				}
				if out := os.Getenv("MIX_OUT"); out != "" {
					b, _ := json.Marshal(map[string]any{"events": a.desk.events(a.boss.ID), "task": now})
					if err := os.WriteFile(filepath.Join(out, old+"-passing.json"), b, 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if old == "v0.1.6" {
					// What today's wrote it does not open (decision 0235).
					return
				}
				n := len(a.desk.events(a.boss.ID))
				a.desk.kill()
				a.desk.bin = mixBin(t, old, "riftd")
				a.desk.start()
				a.desk.wait(a.boss.ID, protocol.TaskIdle)
				if got := len(a.desk.events(a.boss.ID)); got < n {
					t.Errorf("back on %s %d of %d events are there", old, got, n)
				}
				if w, now := merges(t, a.desk, a.boss.ID, "合并丙"); w != "" || now.Hushed {
					t.Errorf("back on %s it has %q", old, w)
				}
			})
		})
	}
}
