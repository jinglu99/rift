//go:build realtime

package integration

import (
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixWaits: a task waits for a command for longer than two minutes, and both its boss and the user write to it
// meanwhile from the other device, with either of them the earlier version (decision 0282). Nothing said is lost or said
// twice; on one of today it goes in while the command runs, on an earlier one after it, as ever.
func TestMixWaits(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		for _, c := range [][2]string{{today, old}, {old, today}} {
			t.Run(old+"_boss_on_"+c[0], func(t *testing.T) {
				t.Parallel()
				a := mixTwo(t, serverNow, c[0], c[1])
				repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
				if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
					t.Fatalf("sort the project = %d", code)
				}
				boss := lineBoss(t, a.desk, 3)
				mixKnows(t, a, boss.ID, protocol.PermissionAll)
				a.desk.say(boss.ID, `[[rift start_task {"text":"[[longtask bash 135000 cmd=gh run watch 9 --exit-status]]","project":"proj","device":"box","title":"等检查"}]]`)
				var x protocol.Task
				within(t, 60*time.Second, "box waits", func() bool {
					var all []protocol.Task
					a.box.do("GET", "/v1/tasks", nil, &all)
					i := slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
					if i >= 0 {
						x = all[i]
					}
					return i >= 0 && slices.ContainsFunc(a.box.events(x.ID), func(e protocol.Event) bool { return e.Type == protocol.EventTaskStarted })
				})
				began := time.Now()
				a.desk.wait(boss.ID, protocol.TaskIdle)
				a.desk.say(boss.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"boss-adds-this"}]]`)
				via := "/v1/devices/" + a.id[a.box] + "/v1/tasks/" + x.ID
				if code := a.desk.do("POST", via+"/messages", protocol.SendMessageRequest{Text: "user-adds-this", ClientMsgID: "w-" + old + c[0]}, nil); code/100 != 2 {
					t.Fatalf("write from the other device = %d", code)
				}
				on := func(words string) (at []int) {
					for i, e := range a.box.events(x.ID) {
						if e.Type == protocol.EventUserMessage && strings.Contains(e.Text, words) {
							at = append(at, i)
						}
					}
					return at
				}
				if c[1] == today {
					within(t, 80*time.Second, "it says that it waits", func() bool {
						var y protocol.Task
						a.box.do("GET", "/v1/tasks/"+x.ID, nil, &y)
						return y.Waits != nil && y.Waits.Kind == protocol.WaitChecks && y.Waits.LetsIn != ""
					})
				}
				// The other device reads it all the same, whether it knows of that or not.
				var seen protocol.Task
				if code := a.desk.do("GET", via, nil, &seen); code != 200 || seen.Status != protocol.TaskRunning {
					t.Errorf("seen from the other device = %d %s", code, seen.Status)
				}
				if c[1] != today && seen.Waits != nil {
					t.Errorf("an earlier one waits for %+v", seen.Waits)
				}
				within(t, 200*time.Second, "both were told", func() bool { return len(on("boss-adds-this")) > 0 && len(on("user-adds-this")) > 0 })
				took := time.Since(began)
				over := slices.IndexFunc(a.box.events(x.ID), func(e protocol.Event) bool { return e.Type == protocol.EventTaskFinished })
				t.Logf("NOTE told after %s, command over at event %d, told at %v %v", took.Round(time.Second), over, on("boss-adds-this"), on("user-adds-this"))
				if c[1] == today && (over >= 0 || took < 100*time.Second) {
					t.Errorf("told after %s, with the command over at %d", took, over)
				}
				if c[1] != today && over < 0 {
					t.Error("an earlier one lets it in before the command is over")
				}
				a.box.wait(x.ID, protocol.TaskIdle)
				// The stand-in begins to count anew once it is in the background.
				within(t, 170*time.Second, "the command is over", func() bool {
					return slices.ContainsFunc(a.box.events(x.ID), func(e protocol.Event) bool { return e.Type == protocol.EventTaskFinished })
				})
				within(t, 60*time.Second, "the boss hears of it", func() bool { return len(mixTold(a.desk, boss.ID, x.ID)) > 0 })
				time.Sleep(3 * time.Second)
				calls := 0
				for _, e := range a.box.events(x.ID) {
					if e.Type == protocol.EventToolCall {
						calls++
					}
				}
				if n, m := len(on("boss-adds-this")), len(on("user-adds-this")); n != 1 || m != 1 || calls != 1 {
					t.Errorf("told %d and %d times, the command ran %d times", n, m, calls)
				}
			})
		}
	}
}
