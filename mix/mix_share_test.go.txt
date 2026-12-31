//go:build realtime

package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixShare: notes for projects another device has, one done instead of another, and what the user or a task takes to
// another device (decisions 0280, 0281), beside a Rift that knows of none of it, and cut off in the middle.

// try is do for a device that may be down: 0 then.
func (r *riftd) try(method, path string, body any) (int, string) {
	data, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, "http://riftd"+path, bytes.NewReader(data))
	resp, err := r.client.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

// shareSays has the task id say text to its tools and waits for the answer to hold words.
func shareSays(t *testing.T, r *riftd, id, text string, words ...string) {
	t.Helper()
	moveRests(t, r, id)
	n := len(r.events(id))
	r.say(id, text)
	var evs []protocol.Event
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		evs = r.events(id)
		for _, e := range evs[min(n, len(evs)):] {
			if e.Type == protocol.EventAssistantText && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(e.Text, w) }) {
				moveRests(t, r, id)
				return
			}
		}
	}
	for _, e := range evs[min(n, len(evs)):] {
		if e.Text != "" {
			t.Logf("SAID %s %.500q", e.Type, e.Text)
		}
	}
	t.Fatalf("%q was not answered with %q", text, words)
}

// shareKnows waits until the boss is told that junction is on box.
func shareKnows(t *testing.T, r *riftd, boss string) {
	t.Helper()
	within(t, 3*time.Minute, "the boss is told of junction", func() bool {
		time.Sleep(3 * time.Second)
		moveRests(t, r, boss)
		n := len(r.answered(boss, 0))
		r.say(boss, "[[rift list_devices {}]]")
		moveRests(t, r, boss)
		evs := r.events(boss)
		return strings.Contains(lastOf(evs[min(n, len(evs)):], protocol.EventAssistantText).Text, "junction")
	})
}

func shareAdd(t *testing.T, r *riftd, title, dir string, major bool) (x protocol.Todo) {
	t.Helper()
	text, req := "说明-"+title, protocol.TodoChange{Title: &title, Project: &dir}
	req.Text = &text
	if major {
		why := "收不回来"
		req.Major = &why
	}
	if code := r.do("POST", "/v1/todos", req, &x); code/100 != 2 {
		t.Fatalf("add = %d", code)
	}
	return x
}

func TestMixShareOld(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		t.Run(old, func(t *testing.T) {
			t.Parallel()
			a, boss, _ := movePair(t, old)
			desk, box := a.desk, a.box
			box.kept("junction", "https://code.example.com/acme/junction.git", false)
			if code := desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{strings.TrimPrefix(strings.Split(appScope, "#")[0], "repo:"), "code.example.com/acme/junction"}}, nil); code != 200 {
				t.Fatalf("sort the projects = %d", code)
			}
			within(t, 75*time.Second, "the boss looks after junction on box", func() bool { return len(mixWork(box).Matched) == 2 })

			// What only box has can be noted for once box tells of its projects, which no release does yet.
			if old != "dev" {
				shareSays(t, desk, boss.ID, `[[rift add_todo {"title":"换头图","text":"换成秋天的","project":"junction"}]]`, "「box」上的 Rift 是旧版")
			} else {
				shareKnows(t, desk, boss.ID)
				shareSays(t, desk, boss.ID, `[[rift add_todo {"title":"换头图","text":"换成秋天的","project":"junction"}]]`, "已加到")
				x := lineTodo(desk, "", "换头图")
				if x.ID == "" || x.Place == nil || x.Project != "" {
					t.Fatalf("desk has %+v", x)
				}
				if got := lineTodo(box, "/v1/devices/"+a.id[desk], "换头图"); got.ID != x.ID {
					t.Errorf("seen from the older one: %+v", got)
				}
				shareSays(t, desk, boss.ID, `[[rift start_task {"text":"做-换头图","todo_id":"`+x.ID+`"}]]`, "已派出")
				within(t, 60*time.Second, "box does it", func() bool { return lineTodo(box, "", "换头图").TaskID != "" })
				if _, still := moveOn(desk, x.ID); still {
					t.Error("desk has it as well")
				}
			}

			// One instead of the other: what box keeps cannot be ended so, what desk keeps can.
			mine, theirs := shareAdd(t, desk, "登录改版", a.proj[desk], false), shareAdd(t, box, "登录页重做", a.proj[box], false)
			shareSays(t, desk, boss.ID, `[[rift change_todo {"todo_id":"`+theirs.ID+`","replaced_by":"`+mine.ID+`"}]]`, "旧版")
			if got, ok := moveOn(box, theirs.ID); !ok || got.State != protocol.TodoNext || got.ReplaceAsk != nil {
				t.Errorf("box has %v %+v", ok, got)
			}
			shareSays(t, desk, boss.ID, `[[rift change_todo {"todo_id":"`+mine.ID+`","replaced_by":"`+theirs.ID+`"}]]`)
			within(t, 30*time.Second, "the user is asked", func() bool {
				got, _ := moveOn(desk, mine.ID)
				return got.ReplaceAsk != nil && got.ReplaceAsk.Title == "登录页重做"
			})

			// The user picks the older one: it is not handed over, and what is wrong is said.
			major := shareAdd(t, desk, "删旧登录", a.proj[desk], true)
			code, said := desk.try("POST", "/v1/todos/"+major.ID+"/hand", protocol.TodoHand{Version: major.Version, DeviceID: a.id[box]})
			if got, _ := moveOn(desk, major.ID); code != 400 || !strings.Contains(said, "旧版") || got.Moving != nil || got.Approved {
				t.Errorf("hand over = %d %s %+v", code, said, got)
			}
			// The other way there is nothing to ask.
			if code, said := box.try("POST", "/v1/todos/"+theirs.ID+"/hand", protocol.TodoHand{DeviceID: a.id[desk]}); code != 404 && code != 405 {
				t.Errorf("the older one = %d %s", code, said)
			}

			// A task here cannot take what box keeps, nor can that wait in line.
			var worker protocol.Task
			if code := desk.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[desk], Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "看看", ClientMsgID: "w"}, &worker); code/100 != 2 {
				t.Fatalf("worker = %d", code)
			}
			shareSays(t, desk, worker.ID, `[[rift take_todo {"todo_id":"`+theirs.ID+`"}]]`, "旧版")
			one := 1
			desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &one}}, nil)
			shareSays(t, desk, boss.ID, `[[rift start_task {"text":"[[slow 600000]] 占着","project":"proj","device":"desk","title":"占着"}]]`, "已派出")
			shareSays(t, desk, boss.ID, `[[rift start_task {"text":"做-登录页","todo_id":"`+theirs.ID+`"}]]`, "还不能排队")
			if got, ok := moveOn(box, theirs.ID); !ok || got.State != protocol.TodoNext || got.TaskID != "" {
				t.Errorf("box has %v %+v", ok, got)
			}
		})
	}
}

// shareHand is what a client does as the user picks box; cut comes in between, or while box is at it.
func shareHand(t *testing.T, a *mixPair, x protocol.Todo, when string, cut func()) {
	t.Helper()
	var held protocol.Todo
	if code := a.desk.do("POST", "/v1/todos/"+x.ID+"/hand", protocol.TodoHand{Version: x.Version, DeviceID: a.id[a.box]}, &held); code != 200 || held.Moving == nil {
		t.Fatalf("hand over = %d", code)
	}
	if when == "between" {
		cut()
	}
	done := make(chan string, 1)
	go func() {
		code, out := a.box.try("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[a.box], Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll,
			Prompt: "做-" + x.Title, ClientMsgID: x.ID, TodoID: x.ID, TodoDeviceID: a.id[a.desk], TodoTaskID: held.Moving.TaskID})
		done <- fmt.Sprintf("%d %.200s", code, out)
	}()
	hit := false
	if when == "arrived" {
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && !hit; time.Sleep(time.Millisecond) {
			_, out := a.box.try("GET", "/v1/todos", nil)
			hit = strings.Contains(out, x.ID)
		}
		cut()
	}
	t.Logf("NOTE cut %s (%v): the client was told %s", when, hit, <-done)
}

// shareSettled waits until x is in one place, whole, and agreed to only where it was begun.
func shareSettled(t *testing.T, a *mixPair, x protocol.Todo) {
	t.Helper()
	var got protocol.Todo
	var there bool
	for deadline := time.Now().Add(150 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		here, h := moveOn(a.desk, x.ID)
		if got, there = moveOn(a.box, x.ID); h != there && here.Moving == nil {
			if h {
				got = here
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s is not in one place: desk %v %+v, box %v", x.Title, h, here.Moving, there)
		}
	}
	if got.Text != x.Text || got.Major != x.Major || got.AddedBy != nil || got.CreatedAt != x.CreatedAt || got.Approved != there {
		t.Errorf("%s became %+v (on box %v)", x.Title, got, there)
	}
	var all []protocol.Task
	a.box.do("GET", "/v1/tasks", nil, &all)
	n := 0
	for _, task := range all {
		if slices.ContainsFunc(a.box.events(task.ID), func(e protocol.Event) bool {
			return e.Type == protocol.EventUserMessage && strings.HasPrefix(e.Text, "做-"+x.Title)
		}) {
			n++
		}
	}
	// Box may have stopped with the thing there and its task not made yet: then it is free, as after a tap here.
	free := got.State == protocol.TodoNext && got.TaskID == ""
	if n > 1 || n == 1 && !there || n == 0 && !free {
		t.Errorf("%s: on box %v with %d tasks: %s of %q", x.Title, there, n, got.State, got.TaskID)
	}
	t.Logf("NOTE %s: in the end on box %v, %d tasks, %s in column %s", x.Title, there, n, got.State, got.Column)
}

func TestMixShareCut(t *testing.T) {
	a, _, boxPath := movePair(t, today)
	cuts := map[string]func(){
		"断网":   func() { boxPath.Break() },
		"对方重启": func() { a.box.kill() },
		"自己重启": func() { a.desk.kill() },
	}
	up := map[string]func(){"断网": func() {}, "对方重启": func() { a.box.start() }, "自己重启": func() { a.desk.start() }}
	shareHand(t, a, shareAdd(t, a.desk, "不断开", a.proj[a.desk], true), "never", nil)
	for _, what := range []string{"断网", "对方重启", "自己重启"} {
		for i, when := range []string{"between", "arrived", "arrived"} {
			x := shareAdd(t, a.desk, fmt.Sprintf("%s第%d次", what, i), a.proj[a.desk], true)
			shareHand(t, a, x, when, cuts[what])
			up[what]()
			again(t, a)
			shareSettled(t, a, x)
		}
	}
}

func TestMixShareTake(t *testing.T) {
	a, boss, _ := movePair(t, today)
	desk, box := a.desk, a.box
	junction := box.kept("junction", "https://code.example.com/acme/junction.git", false)
	if code := desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{strings.TrimPrefix(strings.Split(appScope, "#")[0], "repo:"), "code.example.com/acme/junction"}}, nil); code != 200 {
		t.Fatalf("sort the projects = %d", code)
	}
	within(t, 75*time.Second, "the boss looks after junction on box", func() bool { return len(mixWork(box).Matched) == 2 })
	var worker protocol.Task
	if code := box.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: a.proj[box], Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll, Prompt: "看看", ClientMsgID: "w"}, &worker); code/100 != 2 {
		t.Fatalf("worker = %d", code)
	}
	x := shareAdd(t, desk, "首页换色", a.proj[desk], false)
	t.Logf("NOTE before it is taken: desk %+v box %+v", mixWork(desk).Matched, mixWork(box).Matched)
	shareSays(t, box, worker.ID, `[[rift take_todo {"todo_id":"`+x.ID+`"}]]`, "归你做了")
	within(t, 30*time.Second, "desk lets go of it", func() bool { _, still := moveOn(desk, x.ID); return !still })
	if got, ok := moveOn(box, x.ID); !ok || got.TaskID != worker.ID || got.Text != x.Text || got.AddedBy != nil {
		t.Errorf("box has %v %+v", ok, got)
	}

	one := 1
	desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &one}}, nil)
	shareSays(t, desk, boss.ID, `[[rift start_task {"text":"[[slow 600000]] 占着","project":"proj","device":"desk","title":"占着"}]]`, "已派出")
	y := shareAdd(t, box, "换头图", junction, false)
	shareSays(t, desk, boss.ID, `[[rift start_task {"text":"做-换头图","todo_id":"`+y.ID+`"}]]`, "已排队")
	got, ok := moveOn(desk, y.ID)
	if !ok || got.Queue == nil || got.Place == nil || got.Text != y.Text || got.AddedBy != nil {
		t.Errorf("desk has %v %+v", ok, got)
	}
	// Both come up again before its turn does.
	box.kill()
	desk.kill()
	box.start()
	desk.start()
	again(t, a)
	kids := lineChildren(desk, boss.ID, "[[slow 600000]] 占着")
	if len(kids) != 1 {
		t.Fatalf("%d at work", len(kids))
	}
	time.Sleep(25 * time.Second)
	look := func(when string) {
		got, ok := moveOn(desk, y.ID)
		_, board := desk.try("GET", "/v1/todos", nil)
		_, busy := desk.try("GET", "/v1/tasks/"+kids[0].ID, nil)
		_, lead := desk.try("GET", "/v1/tasks/"+boss.ID, nil)
		t.Logf("NOTE %s: desk has %v %+v; queue %+v; board %.2500s; busy %.1500s; boss %.1200s", when, ok, got, got.Queue, board, busy, lead)
	}
	look("after the restart")
	time.AfterFunc(140*time.Second, func() { look("in the end") })
	within(t, 150*time.Second, "it is done on box", func() bool {
		// What was cut off holds its place until the user has it go on.
		var busy protocol.Task
		desk.do("GET", "/v1/tasks/"+kids[0].ID, nil, &busy)
		if busy.CutOff != nil && !busy.CutOff.Going {
			desk.try("POST", "/v1/tasks/"+busy.ID+"/continue", protocol.ContinueTaskRequest{CutOffID: busy.CutOff.ID})
		}
		if busy.Status == protocol.TaskRunning {
			desk.try("POST", "/v1/tasks/"+busy.ID+"/interrupt", nil)
		}
		got, ok := moveOn(box, y.ID)
		_, still := moveOn(desk, y.ID)
		return ok && !still && got.TaskID != "" && filepath.Base(got.Project) == "junction" && got.AddedBy == nil && got.Text == y.Text
	})
	if n := len(lineChildren(box, boss.ID, "做-换头图")); n != 1 {
		t.Errorf("%d tasks", n)
	}
}
