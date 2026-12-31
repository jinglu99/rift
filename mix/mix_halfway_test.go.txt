//go:build realtime

package integration

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

var halfwayOld = []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9"}

// halfwayWork has the boss give box something more to do and waits until box has it.
func halfwayWork(t *testing.T, a *mixBossed, x protocol.Task) {
	t.Helper()
	a.desk.say(a.boss.ID, `[[rift message_task {"task_id":"`+x.ID+`","text":"more-of-it"}]]`)
	within(t, 60*time.Second, "box has it", func() bool { return holding(a.box.events(x.ID), "more-of-it") == 1 })
}

// TestMixHalfway: riftd is killed right after a turn ended (decision 0288), beside earlier ones and by an update from one.
func TestMixHalfway(t *testing.T) {
	once := func(t *testing.T, a *mixBossed, x protocol.Task, n int) {
		t.Helper()
		within(t, 75*time.Second, "the boss hears of it", func() bool { return len(mixTold(a.desk, a.boss.ID, x.ID)) == n })
		a.desk.wait(a.boss.ID, protocol.TaskIdle)
		time.Sleep(5 * time.Second)
		if got := mixTold(a.desk, a.boss.ID, x.ID); len(got) != n || got[n-1].From[0].Kind != protocol.MessageDone {
			t.Errorf("told %+v", got)
		}
	}
	child := func(t *testing.T, desk, before, after string) {
		t.Parallel()
		a := mixBossedOn(t, serverNow, desk, before)
		x := a.child(t, "付款页改版")
		a.box.goneHalfway(x.ID, func() {
			a.box.bin = mixBin(t, after, "riftd")
			halfwayWork(t, a, x)
		})
		a.box.wait(x.ID, protocol.TaskIdle)
		a.box.uninterrupted(x.ID)
		once(t, a, x, 2)
	}
	boss := func(t *testing.T, box, before, after string) {
		t.Parallel()
		a := mixBossedOn(t, serverNow, before, box)
		x := a.child(t, "付款页改版")
		a.desk.goneHalfway(a.boss.ID, func() {
			a.desk.bin = mixBin(t, after, "riftd")
			a.desk.say(a.boss.ID, "[[slow 2000]]")
			if code := a.desk.do("POST", "/v1/tasks/"+a.boss.ID+"/messages", protocol.SendMessageRequest{Text: "[[recall]]", ClientMsgID: "queued", Mode: protocol.SendQueue}, nil); code/100 != 2 {
				t.Fatalf("queue: %d", code)
			}
		})
		within(t, 30*time.Second, "what was queued is answered", func() bool {
			return strings.Contains(lastOf(a.desk.events(a.boss.ID), protocol.EventAssistantText).Text, "上一条：[[slow 2000]]")
		})
		a.desk.wait(a.boss.ID, protocol.TaskIdle)
		a.desk.uninterrupted(a.boss.ID)
		// It hears of work as ever.
		within(t, 75*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
		halfwayWork(t, a, x)
		once(t, a, x, 2)
	}
	for _, old := range halfwayOld {
		t.Run("child_updated_from_"+old, func(t *testing.T) { child(t, old, old, today) })
		t.Run("child_on_today_boss_on_"+old, func(t *testing.T) { child(t, old, today, today) })
		t.Run("boss_updated_from_"+old, func(t *testing.T) { boss(t, old, old, today) })
		t.Run("boss_on_today_child_on_"+old, func(t *testing.T) { boss(t, old, today, today) })
	}
	// And back: an earlier one goes on with what today's wrote down.
	for _, old := range halfwayOld[1:] {
		t.Run("back_to_"+old, func(t *testing.T) {
			t.Parallel()
			a := mixBossedOn(t, serverNow, today, today)
			x := a.child(t, "付款页改版")
			a.box.goneHalfway(x.ID, func() { a.box.say(x.ID, "once more") })
			a.box.wait(x.ID, protocol.TaskIdle)
			a.box.kill()
			a.box.bin = mixBin(t, old, "riftd")
			a.box.start()
			a.box.wait(x.ID, protocol.TaskIdle)
			a.box.uninterrupted(x.ID)
			a.box.say(x.ID, "and on")
			within(t, 30*time.Second, "it answers", func() bool { return holding(a.box.events(x.ID), "and on") == 1 })
			a.box.wait(x.ID, protocol.TaskIdle)
		})
	}
}

// TestMixOldQueue: an earlier riftd was gone between a turn and what was queued behind it. After an update that goes out by
// itself when it was a moment ago; from days ago it is shown as held, and goes once the user says so.
func TestMixOldQueue(t *testing.T) {
	for _, old := range halfwayOld {
		for _, days := range []int{0, 3} {
			t.Run(old+map[int]string{0: "_just_now", 3: "_days_ago"}[days], func(t *testing.T) {
				t.Parallel()
				r := prepareRiftd(t, mixBuild(t, old), nil)
				r.start()
				r.addProject()
				task := startTaskIn(t, r, filepath.Join(r.home(), "proj"), "[[slow 2000]]")
				if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "old-word", ClientMsgID: "q", Mode: protocol.SendQueue}, nil); code/100 != 2 {
					t.Fatalf("queue: %d", code)
				}
				db, err := sql.Open("sqlite", "file:"+filepath.Join(r.home(), ".rift", "riftd.db")+"?_pragma=busy_timeout(5000)")
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				exec := func(q string, args ...any) {
					t.Helper()
					if _, err := db.Exec(q, args...); err != nil {
						t.Fatal(err)
					}
				}
				// It gets as far as that the task is at rest.
				exec(`CREATE TRIGGER gone BEFORE INSERT ON events WHEN json_extract(NEW.data, '$.type') IN ('user_message', 'queue') BEGIN SELECT RAISE(ABORT, 'gone'); END`)
				r.wait(task.ID, protocol.TaskIdle)
				r.kill()
				exec(`DROP TRIGGER gone`)
				if days > 0 {
					exec(`UPDATE events SET data = json_set(data, '$.ts', ?)`, time.Now().AddDate(0, 0, -days).UTC().Format(time.RFC3339Nano))
					// The earlier one leaves it alone at its own next start.
					r.start()
					time.Sleep(2 * time.Second)
					if n := holding(r.events(task.ID), "old-word"); n != 0 {
						t.Fatalf("%s sends it", old)
					}
					r.kill()
				}
				r.bin = mixBin(t, today, "riftd")
				r.start()
				if days > 0 {
					time.Sleep(4 * time.Second)
					evs := r.events(task.ID)
					qs := slices.DeleteFunc(slices.Clone(evs), func(e protocol.Event) bool { return e.Type != protocol.EventQueue })
					if last := qs[len(qs)-1]; holding(evs, "old-word") != 0 || !last.QueuePaused || len(last.Queue) != 1 {
						t.Fatalf("sent %d times, %+v", holding(evs, "old-word"), last)
					}
					r.uninterrupted(task.ID)
					if code := r.do("POST", "/v1/tasks/"+task.ID+"/queue/resume", nil, nil); code/100 != 2 {
						t.Fatalf("resume: %d", code)
					}
				}
				within(t, 30*time.Second, "it is sent", func() bool { return holding(r.events(task.ID), "old-word") == 1 })
				r.wait(task.ID, protocol.TaskIdle)
				time.Sleep(time.Second)
				if n := holding(r.events(task.ID), "old-word"); n != 1 {
					t.Errorf("sent %d times", n)
				}
				r.uninterrupted(task.ID)
			})
		}
	}
}
