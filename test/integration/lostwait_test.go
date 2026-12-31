package integration

import (
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// A boss leaves something in the background and its turn is over; then riftd is updated, or killed. The next one wakes it
// once, with a process that itself tells of what the last one left behind.
func TestABossIsWokenForWhatWentWithRiftd(t *testing.T) {
	for name, ends := range map[string]func(r *riftd){"stopped": (*riftd).stop, "killed": (*riftd).kill} {
		t.Run(name, func(t *testing.T) {
			r := newRiftd(t)
			var boss protocol.Task
			if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
				t.Fatalf("start the boss: %d", code)
			}
			r.say(boss.ID, "[[longtask agent 600000 bg]]")
			r.answered(boss.ID, 1)
			ends(r)
			r.start()
			evs := r.answered(boss.ID, 2)
			told := func(evs []protocol.Event) (n int) {
				for _, ev := range evs {
					if ev.Type == protocol.EventUserMessage && len(ev.From) == 1 && ev.From[0].Kind == protocol.MessageLost && strings.Contains(ev.Text, "「长时间检查」") {
						n++
					}
				}
				return n
			}
			if n := told(evs); n != 1 {
				t.Fatalf("told %d times", n)
			}
			if got := lastOf(evs, protocol.EventAssistantText).Text; !strings.Contains(got, "「长时间检查」：断了，没有结果") {
				t.Errorf("the agent was told %q", got)
			}
			r.uninterrupted(boss.ID)
			ends(r)
			r.start()
			// Whatever it is told next is all there is.
			r.say(boss.ID, "还在吗")
			evs = r.answered(boss.ID, 3)
			if n := told(evs); n != 1 {
				t.Errorf("told %d times after another start", n)
			}
			if i := slices.IndexFunc(evs, func(ev protocol.Event) bool {
				return ev.Type == protocol.EventAssistantText && strings.Contains(ev.Text, "还在吗") && strings.Contains(ev.Text, "长时间检查")
			}); i >= 0 {
				t.Errorf("told again: %q", evs[i].Text)
			}
		})
	}
}
