//go:build realtime

package integration

import (
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

const mixTidy = "帮我清理一下任务板"

func clearing(words string, ids ...string) string {
	return `[[rift settle_todos {"todo_ids":["` + strings.Join(ids, `","`) + `"],"state":"done","said":"` + escaped(words) + `"}]]`
}

// asksOver has the boss ask on the board of r whether x may end because of by.
func asksOver(t *testing.T, a *mixPair, r *riftd, boss string, x, by protocol.Todo) {
	t.Helper()
	shareSays(t, a.desk, boss, `[[rift change_todo {"todo_id":"`+x.ID+`","replaced_by":"`+by.ID+`"}]]`)
	within(t, 30*time.Second, "the user is asked", func() bool { got, _ := moveOn(r, x.ID); return got.ReplaceAsk != nil })
}

// TestMixClearing: the user has the board cleared, beside a device or an app that knows nothing of that (decision 0287).
func TestMixClearing(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "v0.1.9"} {
		t.Run(old+"_keeps_it", func(t *testing.T) {
			t.Parallel()
			a, _, _ := mixOn(t, serverNow, today, old, "--trust-refresh=200ms")
			boss := moveBoss(t, a)
			if old == "v0.1.6" {
				return // Nothing there is done instead of another thing.
			}
			x, by := shareAdd(t, a.box, "发布前检查", a.proj[a.box], false), shareAdd(t, a.box, "发布新版本", a.proj[a.box], false)
			mine, its := shareAdd(t, a.desk, "图片压缩更小", a.proj[a.desk], false), shareAdd(t, a.desk, "图片全部重做", a.proj[a.desk], false)
			asksOver(t, a, a.box, boss.ID, x, by)
			asksOver(t, a, a.desk, boss.ID, mine, its)
			a.desk.say(boss.ID, mixTidy)
			moveRests(t, a.desk, boss.ID)
			was, _ := moveOn(a.box, x.ID)
			// What is here goes all the same.
			shareSays(t, a.desk, boss.ID, clearing(mixTidy, x.ID, mine.ID), "收走 1 件", "图片压缩更小", "旧版")
			if now, _ := moveOn(a.box, x.ID); now.State != was.State || now.Version != was.Version || now.ReplaceAsk == nil {
				t.Errorf("%+v became %+v", was, now)
			}
			// A click still does it.
			if code := a.desk.do("PATCH", "/v1/devices/"+a.id[a.box]+"/v1/todos/"+x.ID, map[string]any{"version": was.Version, "state": "dropped", "replaced_by": by.ID}, nil); code != 200 {
				t.Errorf("the click = %d", code)
			}
		})
		t.Run(old+"_has_the_boss", func(t *testing.T) {
			t.Parallel()
			a, _, _ := mixOn(t, serverNow, old, today, "--trust-refresh=200ms")
			boss := moveBoss(t, a)
			if old == "v0.1.6" {
				return // As above.
			}
			x, by := shareAdd(t, a.box, "发布前检查", a.proj[a.box], false), shareAdd(t, a.box, "发布新版本", a.proj[a.box], false)
			asksOver(t, a, a.box, boss.ID, x, by)
			a.desk.say(boss.ID, mixTidy)
			moveRests(t, a.desk, boss.ID)
			for _, call := range []string{clearing(mixTidy, x.ID), `[[rift change_todo {"todo_id":"` + x.ID + `","state":"done","said":"` + escaped(mixTidy) + `"}]]`} {
				a.desk.say(boss.ID, call)
				moveRests(t, a.desk, boss.ID)
			}
			if now, _ := moveOn(a.box, x.ID); now.State != protocol.TodoNext || now.ReplaceAsk == nil || now.Settled != nil {
				t.Errorf("it does not wait for the user: %+v", now)
			}
		})
		t.Run(old+"_looks_on", func(t *testing.T) {
			t.Parallel()
			a, _, _ := mixOn(t, serverNow, today, old, "--trust-refresh=200ms")
			boss := moveBoss(t, a)
			via := "/v1/devices/" + a.id[a.desk]
			x, by := shareAdd(t, a.desk, "发布前检查", a.proj[a.desk], false), shareAdd(t, a.desk, "发布新版本", a.proj[a.desk], false)
			asksOver(t, a, a.desk, boss.ID, x, by)
			a.desk.say(boss.ID, mixTidy)
			moveRests(t, a.desk, boss.ID)
			shareSays(t, a.desk, boss.ID, clearing(mixTidy, x.ID), "收走 1 件")
			var dropped []protocol.Todo
			var list protocol.TodoList
			if code := a.box.do("GET", via+"/v1/todos?state=dropped", nil, &list); code == 200 {
				dropped = list.Todos
			}
			found := false
			for _, y := range dropped {
				found = found || y.ID == x.ID && y.State == protocol.TodoDropped && y.ReplacedBy != nil
			}
			if !found {
				t.Logf("NOTE the old one lists %d that were dropped", len(dropped))
			}
			var evs []protocol.Event
			if code := a.box.do("GET", via+"/v1/tasks/"+boss.ID+"/events", nil, &evs); code != 200 || lastOf(evs, "settled").Seq == 0 {
				t.Errorf("it reads the conversation = %d", code)
			}
			if code := a.box.do("PATCH", via+"/v1/todos/"+x.ID, map[string]any{"state": "next", "remind_at": ""}, nil); code != 200 {
				t.Errorf("take back = %d", code)
			}
			if now, _ := moveOn(a.desk, x.ID); now.State != protocol.TodoNext || !now.Kept || now.Settled != nil || now.ReplacedBy != nil {
				t.Errorf("taken back it is %+v", now)
			}
		})
		t.Run(old+"_comes_back", func(t *testing.T) {
			t.Parallel()
			a, _, _ := mixOn(t, serverNow, today, today, "--trust-refresh=200ms")
			boss := moveBoss(t, a)
			x, by := shareAdd(t, a.desk, "发布前检查", a.proj[a.desk], false), shareAdd(t, a.desk, "发布新版本", a.proj[a.desk], false)
			asksOver(t, a, a.desk, boss.ID, x, by)
			a.desk.say(boss.ID, mixTidy)
			moveRests(t, a.desk, boss.ID)
			shareSays(t, a.desk, boss.ID, clearing(mixTidy, x.ID), "收走 1 件")
			if old == "v0.1.6" {
				return // It cannot open what today's kept.
			}
			fresh, extra := a.desk.bin, a.desk.extra
			a.desk.kill()
			a.desk.bin = mixBin(t, old, "riftd")
			a.desk.start()
			if got := mixTodo(a.desk, "", "发布前检查"); got.State == protocol.TodoNext || got.State == protocol.TodoLater {
				t.Errorf("back on %s it is %+v", old, got)
			}
			a.desk.kill()
			a.desk.bin, a.desk.extra = fresh, extra
			a.desk.start()
			if code := a.desk.do("PATCH", "/v1/todos/"+x.ID, map[string]any{"state": "next", "remind_at": ""}, nil); code != 200 {
				t.Errorf("take back = %d", code)
			}
			if now, _ := moveOn(a.desk, x.ID); now.State != protocol.TodoNext || !now.Kept {
				t.Errorf("taken back it is %+v", now)
			}
		})
	}
}
