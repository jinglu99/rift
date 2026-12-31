//go:build realtime

package integration

import (
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixLost: a boss left something in the background when riftd was updated from an earlier one (decision 0292). It is woken
// for that once, and not again by later starts, whichever riftd that is; an earlier one can go on with the conversation.
func TestMixLost(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9"} {
		for how, ends := range map[string]func(*riftd){"stopped": (*riftd).stop, "killed": (*riftd).kill} {
			t.Run(old+"_"+how, func(t *testing.T) {
				t.Parallel()
				r := prepareRiftd(t, mixBuild(t, old), nil)
				r.start()
				var boss protocol.Task
				if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
					t.Fatalf("start the boss: %d", code)
				}
				told := func() (n int) {
					for _, ev := range r.events(boss.ID) {
						if ev.Type == protocol.EventUserMessage && strings.Contains(ev.Text, "在后台等的断了") {
							n++
						}
					}
					return n
				}
				turn := func(ver string, end func(*riftd)) {
					end(r)
					r.bin = mixBin(t, ver, "riftd")
					r.start()
				}
				// Earlier on something went with it already, and the talk went on.
				r.say(boss.ID, "[[longtask agent 600000 bg]]")
				r.answered(boss.ID, 1)
				turn(old, ends)
				time.Sleep(2 * time.Second)
				if n := told(); n != 0 {
					t.Fatalf("%s tells of it", old)
				}
				r.say(boss.ID, "[[longtask agent 600000 bg]]")
				r.answered(boss.ID, 2)
				turn(today, ends)
				within(t, 30*time.Second, "it is told", func() bool { return told() > 0 })
				r.answered(boss.ID, 3)
				if got := lastOf(r.events(boss.ID), protocol.EventAssistantText).Text; strings.Count(got, "断了，没有结果") < 1 {
					t.Errorf("the agent was told %q", got)
				}
				quiet := func(when string) {
					t.Helper()
					time.Sleep(4 * time.Second)
					if n := told(); n != 1 {
						t.Errorf("%s: told %d times", when, n)
					}
					r.wait(boss.ID, protocol.TaskIdle)
					r.uninterrupted(boss.ID)
				}
				turn(today, ends)
				quiet("started again")
				if old == "v0.1.6" {
					return // its data does not go back
				}
				turn(old, ends)
				quiet("back to " + old)
				n := strings.Count(strings.Join(r.replies(boss.ID), "\n"), "and on")
				r.say(boss.ID, "and on")
				within(t, 30*time.Second, "it goes on", func() bool { return strings.Count(strings.Join(r.replies(boss.ID), "\n"), "and on") > n })
				r.wait(boss.ID, protocol.TaskIdle)
				turn(today, ends)
				quiet("updated again")
			})
		}
	}
}

func (r *riftd) replies(id string) (out []string) {
	for _, ev := range r.events(id) {
		if ev.Type == protocol.EventAssistantText {
			out = append(out, ev.Text)
		}
	}
	return out
}
