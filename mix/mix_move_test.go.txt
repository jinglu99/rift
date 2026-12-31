//go:build realtime

package integration

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/relay/relaytest"
)

// TestMixMove: something on the board goes to another device as it is (decision 0278): cut off, stopped, and beside a Rift
// that keeps only its title.

func moveBoss(t *testing.T, a *mixPair) protocol.Task {
	t.Helper()
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
		t.Fatalf("sort the project = %d", code)
	}
	boss := lineBoss(t, a.desk, 6)
	within(t, 75*time.Second, "box knows the boss", func() bool { c := mixWork(a.box); return c.BossTaskID == boss.ID && len(c.Matched) == 1 })
	return boss
}

// moveThing is something major the user added and agreed to.
func moveThing(t *testing.T, a *mixPair, title string) (x protocol.Todo) {
	t.Helper()
	p, text, why, major, yes := a.proj[a.desk], "说明-"+title, "原因-"+title, "收不回来", true
	if code := a.desk.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Project: &p, Text: &text, Why: &why, Major: &major}, &x); code/100 != 2 {
		t.Fatalf("add = %d", code)
	}
	if code := a.desk.do("PATCH", "/v1/todos/"+x.ID, protocol.TodoChange{Version: x.Version, Approved: &yes}, &x); code != 200 {
		t.Fatalf("agree = %d", code)
	}
	return x
}

func moveOn(r *riftd, id string) (x protocol.Todo, ok bool) {
	var list protocol.TodoList
	if r.do("GET", "/v1/todos", nil, &list) != 200 {
		return x, false
	}
	i := slices.IndexFunc(list.Todos, func(x protocol.Todo) bool { return x.ID == id })
	if i < 0 {
		return x, false
	}
	return list.Todos[i], true
}

// moveSettled waits until x is in one place, and looks at it there.
func moveSettled(t *testing.T, a *mixPair, boss string, x protocol.Todo) (away bool) {
	t.Helper()
	for deadline := time.Now().Add(100 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		here, h := moveOn(a.desk, x.ID)
		there, b := moveOn(a.box, x.ID)
		if h != b && (!h || here.Moving == nil) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is not in one place: on desk %v %+v moving %+v; on box %v %+v", x.Title, h, here, here.Moving, b, there)
		}
	}
	time.Sleep(3 * time.Second)
	here, h := moveOn(a.desk, x.ID)
	there, b := moveOn(a.box, x.ID)
	if h == b {
		t.Fatalf("%s: on desk %v, on box %v", x.Title, h, b)
	}
	got := here
	if b {
		got = there
	}
	if got.Text != x.Text || got.Why != x.Why || got.Major != x.Major || !got.Approved || got.AddedBy != nil || got.CreatedAt != x.CreatedAt {
		t.Errorf("%s became %+v", x.Title, got)
	}
	n := len(lineChildren(a.box, boss, "做-"+x.Title)) + len(lineChildren(a.desk, boss, "做-"+x.Title))
	if n > 1 || (got.TaskID != "") != (n == 1) {
		t.Errorf("%s: %d tasks, the board says %q", x.Title, n, got.TaskID)
	}
	t.Logf("NOTE %s: on box %v, %d tasks, state %s", x.Title, b, n, got.State)
	return b
}

func moveGive(a *mixPair, boss string, x protocol.Todo) {
	a.desk.say(boss, `[[rift start_task {"text":"做-`+x.Title+`","todo_id":"`+x.ID+`","device":"box"}]]`)
}

// moveRests waits until the boss may be told something again.
func moveRests(t *testing.T, r *riftd, boss string) {
	t.Helper()
	within(t, 5*time.Minute, "the boss rests", func() bool {
		var x protocol.Task
		r.do("GET", "/v1/tasks/"+boss, nil, &x)
		if x.CutOff != nil && !x.CutOff.Going {
			r.do("POST", "/v1/tasks/"+boss+"/continue", protocol.ContinueTaskRequest{CutOffID: x.CutOff.ID}, nil)
		}
		return x.Status == protocol.TaskIdle && x.CutOff == nil
	})
}

func movePair(t *testing.T, box string) (*mixPair, protocol.Task, *relaytest.Path) {
	t.Helper()
	a, _, path := mixOn(t, serverNow, today, box, "--trust-refresh=200ms")
	return a, moveBoss(t, a), path
}

// moveWhen does what once x stands as when says; false when it was over before that.
func moveWhen(a *mixPair, x protocol.Todo, when string, do func()) (hit bool, saw string) {
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		here, h := moveOn(a.desk, x.ID)
		_, b := moveOn(a.box, x.ID)
		at := map[bool]string{true: "leaving", false: "here"}[here.Moving != nil]
		if !h {
			at = "gone"
		}
		if when == "leaving" && here.Moving != nil || when == "arrived" && b {
			do()
			return true, fmt.Sprintf("desk %s, box has it %v", at, b)
		}
		if !h {
			return false, "over"
		}
	}
	return false, "never left"
}

func moveSaid(a *mixPair, boss string) string {
	evs := a.desk.events(boss)
	return fmt.Sprintf("%.300q", lastOf(evs, protocol.EventAssistantText).Text)
}

// moveTells waits for the boss to say all of words after what it was told last, and shows what it said when it does not.
func moveTells(t *testing.T, r *riftd, boss string, words ...string) {
	t.Helper()
	var evs []protocol.Event
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		evs = r.events(boss)
		for _, e := range evs {
			if e.Type == protocol.EventAssistantText && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(e.Text, w) }) {
				return
			}
		}
	}
	for _, e := range evs {
		if e.Text != "" {
			t.Logf("SAID %s %.400q", e.Type, e.Text)
		}
	}
	t.Fatalf("the boss never said %q", words)
}

func again(t *testing.T, a *mixPair) {
	t.Helper()
	within(t, 90*time.Second, "they see each other again", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
}

func TestMixMoveCut(t *testing.T) {
	a, boss, path := movePair(t, today)
	went, hits := 0, 0
	for i, when := range []string{"leaving", "arrived", "leaving", "arrived", "leaving", "arrived", "leaving", "arrived"} {
		x := moveThing(t, a, fmt.Sprintf("断开第%d次", i))
		moveGive(a, boss.ID, x)
		hit, saw := moveWhen(a, x, when, func() { path.Break() })
		if hit {
			hits++
		}
		away := moveSettled(t, a, boss.ID, x)
		if away {
			went++
		}
		moveRests(t, a.desk, boss.ID)
		t.Logf("NOTE cut when %s: hit %v (%s); in the end on box %v; the boss last said %s", when, hit, saw, away, moveSaid(a, boss.ID))
		again(t, a)
	}
	t.Logf("NOTE %d of 8 were cut on the way, %d of 8 went", hits, went)
	if hits < 2 {
		t.Error("hardly any was cut on its way: this shows nothing")
	}
}

func TestMixMoveBoxStops(t *testing.T) {
	a, boss, _ := movePair(t, today)
	hits := 0
	for i, when := range []string{"leaving", "arrived", "leaving", "arrived", "leaving", "arrived"} {
		x := moveThing(t, a, fmt.Sprintf("对方重启第%d次", i))
		moveGive(a, boss.ID, x)
		hit, saw := moveWhen(a, x, when, a.box.kill)
		if !hit {
			a.box.kill()
		} else {
			hits++
		}
		touched := false
		time.Sleep(time.Second)
		if got, ok := moveOn(a.desk, x.ID); ok && got.Moving != nil {
			touched = true
			// Nobody touches it meanwhile.
			for _, c := range []struct {
				method, path string
				body         any
			}{{"DELETE", "", nil}, {"POST", "/start", protocol.TodoStart{}}, {"PATCH", "", protocol.TodoChange{Note: &x.Title}}} {
				if code := a.desk.do(c.method, "/v1/todos/"+x.ID+c.path, c.body, nil); code != 400 {
					t.Errorf("%s %s while it is on its way = %d", c.method, c.path, code)
				}
			}
		}
		a.box.start()
		again(t, a)
		away := moveSettled(t, a, boss.ID, x)
		moveRests(t, a.desk, boss.ID)
		t.Logf("NOTE box stopped when %s: hit %v (%s); refused changes meanwhile %v; in the end on box %v", when, hit, saw, touched, away)
	}
	if hits < 2 {
		t.Error("hardly any was cut on its way: this shows nothing")
	}
}

func TestMixMoveDeskStops(t *testing.T) {
	a, boss, _ := movePair(t, today)
	for i, when := range []string{"leaving", "arrived", "leaving", "arrived"} {
		x := moveThing(t, a, fmt.Sprintf("自己重启第%d次", i))
		moveGive(a, boss.ID, x)
		hit, saw := moveWhen(a, x, when, a.desk.kill)
		if !hit {
			a.desk.kill()
		}
		a.desk.start()
		again(t, a)
		moveSettled(t, a, boss.ID, x)
		moveRests(t, a.desk, boss.ID)
		// Whatever the boss does once it goes on, it is done once.
		away := moveSettled(t, a, boss.ID, x)
		t.Logf("NOTE desk stopped when %s: hit %v (%s); in the end on box %v", when, hit, saw, away)
	}
}

func TestMixMoveOld(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old+"_takes", func(t *testing.T) {
			t.Parallel()
			a, boss, _ := movePair(t, old)
			x := moveThing(t, a, "用户加的")
			moveGive(a, boss.ID, x)
			moveTells(t, a.desk, boss.ID, "「box」上的 Rift 是旧版")
			moveRests(t, a.desk, boss.ID)
			if moveSettled(t, a, boss.ID, x) {
				t.Error("it went")
			}
			a.desk.say(boss.ID, `[[rift add_todo {"title":"总管加的","text":"写细一点","project":"proj"}]]`)
			within(t, 60*time.Second, "it is on the board", func() bool { return lineTodo(a.desk, "", "总管加的").ID != "" })
			moveRests(t, a.desk, boss.ID)
			y := lineTodo(a.desk, "", "总管加的")
			moveGive(a, boss.ID, y)
			moveTells(t, a.desk, boss.ID, "已派出", "只带过去了标题")
			within(t, 60*time.Second, "box has it", func() bool { return lineTodo(a.box, "", "总管加的").TaskID != "" })
			if _, still := moveOn(a.desk, y.ID); still {
				t.Error("desk has it as well")
			}
		})
		t.Run(old+"_gives", func(t *testing.T) {
			t.Parallel()
			a, _, _ := mixOn(t, serverNow, old, today, "--trust-refresh=200ms")
			boss := moveBoss(t, a)
			// Up to 0.1.8 a device that is named is told of an id it does not know: it has to be found.
			if code := a.box.do("PUT", "/v1/device-settings", protocol.DeviceSettings{Tools: &[]protocol.OwnTool{{Name: "扫描仪"}}}, nil); code != 200 {
				t.Fatalf("give box a tool = %d", code)
			}
			x := moveThing(t, a, "旧版派来的")
			a.desk.say(boss.ID, `[[rift start_task {"text":"做-旧版","todo_id":"`+x.ID+`","needs":["other:扫描仪"]}]]`)
			moveRests(t, a.desk, boss.ID)
			t.Logf("NOTE %s says %s", old, moveSaid(a, boss.ID))
			within(t, 60*time.Second, "box has it", func() bool { return lineTodo(a.box, "", "旧版派来的").TaskID != "" })
			// The board of today seen from the older one, and the other way.
			for r, o := range map[*riftd]*riftd{a.desk: a.box, a.box: a.desk} {
				var list protocol.TodoList
				if code := r.do("GET", "/v1/devices/"+a.id[o]+"/v1/todos", nil, &list); code != 200 {
					t.Errorf("read the other's board = %d", code)
				}
			}
		})
	}
}
