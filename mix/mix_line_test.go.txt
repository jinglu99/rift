//go:build realtime

package integration

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// TestMixLine: what waits for room (decision 0270) beside, and before and after, a Rift that knows of no such thing.

func lineBoss(t *testing.T, r *riftd, hands int) protocol.Task {
	t.Helper()
	all := protocol.PermissionAll
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all, Hands: &hands}}, nil); code != 200 {
		t.Fatalf("ways = %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	return boss
}

// lineChildren are those whose task begins with words: what the user said goes along after it, and may name the others.
func lineChildren(r *riftd, boss, words string) (out []protocol.Task) {
	var all []protocol.Task
	r.do("GET", "/v1/tasks", nil, &all)
	for _, x := range all {
		if x.ParentTaskID != boss {
			continue
		}
		if evs := r.events(x.ID); slices.ContainsFunc(evs, func(e protocol.Event) bool {
			return e.Type == protocol.EventUserMessage && strings.HasPrefix(e.Text, words)
		}) {
			out = append(out, x)
		}
	}
	return out
}

func lineTodo(r *riftd, via, title string) (x protocol.Todo) {
	var list protocol.TodoList
	r.do("GET", via+"/v1/todos", nil, &list)
	if i := slices.IndexFunc(list.Todos, func(x protocol.Todo) bool { return x.Title == title }); i >= 0 {
		x = list.Todos[i]
	}
	return x
}

func TestMixLine(t *testing.T) {
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8", "dev"} {
		pair := func(t *testing.T, desk, box string) (*mixPair, protocol.Task, func(title, text string) string) {
			a := mixTwo(t, serverNow, desk, box)
			repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
			if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
				t.Fatalf("sort the project = %d", code)
			}
			boss := lineBoss(t, a.desk, 1)
			within(t, 75*time.Second, "box knows the boss", func() bool { c := mixWork(a.box); return c.BossTaskID == boss.ID && len(c.Matched) == 1 })
			return a, boss, func(title, text string) string {
				t.Helper()
				// What it says to a report must not be taken for the answer.
				a.desk.wait(boss.ID, protocol.TaskIdle)
				a.desk.say(boss.ID, `[[rift start_task {"text":"`+text+`","project":"proj","device":"box","title":"`+title+`"}]]`)
				var out string
				within(t, 60*time.Second, "the boss is answered for "+title, func() bool {
					evs := a.desk.events(boss.ID)
					i := slices.IndexFunc(evs, func(e protocol.Event) bool {
						return e.Type == protocol.EventUserMessage && strings.Contains(e.Text, title)
					})
					if i < 0 {
						return false
					}
					for _, e := range evs[i:] {
						if e.Type == protocol.EventAssistantText {
							out = e.Text
							return true
						}
					}
					return false
				})
				return out
			}
		}

		t.Run(old+"_works_for_new_boss", func(t *testing.T) {
			t.Parallel()
			a, boss, give := pair(t, today, old)
			if out := give("甲", "[[slow 600000]] first"); !strings.Contains(out, "已派出") {
				t.Fatalf("the first: %s", out)
			}
			for _, x := range [][2]string{{"乙", "[[slow 600000]] second"}, {"丙", "third"}} {
				if out := give(x[0], x[1]); !strings.Contains(out, "已排队") {
					t.Fatalf("%s: %s", x[0], out)
				}
			}
			// The older device shows them among what is next, and its user begins one.
			desk := "/v1/devices/" + a.id[a.desk]
			second := lineTodo(a.box, desk, "乙")
			if second.Column != protocol.ColumnNext || second.State != protocol.TodoNext || !strings.Contains(second.Text, "在排队") {
				t.Fatalf("seen from the older one: %+v", second)
			}
			if code := a.box.do("POST", desk+"/v1/todos/"+second.ID+"/start", map[string]int64{"version": second.Version}, nil); code != 200 {
				t.Fatalf("begun from the older one = %d", code)
			}
			within(t, 60*time.Second, "it runs on the older one", func() bool { return len(lineChildren(a.box, boss.ID, "[[slow 600000]] second")) == 1 })
			if n := len(lineChildren(a.box, boss.ID, "third")); n != 0 {
				t.Fatalf("the third began without room")
			}
			for _, words := range []string{"[[slow 600000]] first", "[[slow 600000]] second"} {
				x := lineChildren(a.box, boss.ID, words)[0]
				if code := a.box.do("POST", "/v1/tasks/"+x.ID+"/interrupt", nil, nil); code/100 != 2 {
					t.Fatalf("stop %s = %d", words, code)
				}
			}
			within(t, 90*time.Second, "the third begins by itself", func() bool { return len(lineChildren(a.box, boss.ID, "third")) == 1 })
			// The switch survives talking to one that does not know it, and that one still takes the other settings.
			if code := a.desk.do("POST", "/v1/categories/work/queue", protocol.SetQueueRequest{}, nil); code != 200 {
				t.Fatalf("stop the line = %d", code)
			}
			three := 3
			if code := a.box.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{Hands: &three}}, nil); code != 200 {
				t.Fatalf("change it on the older one = %d", code)
			}
			within(t, 75*time.Second, "both agree on the rest", func() bool { return mixWork(a.desk).Ways.Hands == 3 })
			if !mixWork(a.desk).QueueOff {
				t.Error("the older one switched the line on again")
			}
			time.Sleep(2 * time.Second)
			for _, words := range []string{"[[slow 600000]] first", "[[slow 600000]] second", "third"} {
				if n := len(lineChildren(a.box, boss.ID, words)); n != 1 {
					t.Errorf("%s: %d tasks", words, n)
				}
			}
		})

		t.Run(old+"_boss_gives_to_new", func(t *testing.T) {
			t.Parallel()
			a, boss, give := pair(t, old, today)
			if out := give("甲", "[[slow 600000]] first"); !strings.Contains(out, "已派出") {
				t.Fatalf("the first: %s", out)
			}
			if out := give("乙", "second"); !strings.Contains(out, "最多同时") {
				t.Fatalf("an older boss is refused as before: %s", out)
			}
			x := lineChildren(a.box, boss.ID, "[[slow 600000]] first")[0]
			if code := a.box.do("POST", "/v1/tasks/"+x.ID+"/interrupt", nil, nil); code/100 != 2 {
				t.Fatalf("stop it = %d", code)
			}
			within(t, 60*time.Second, "the boss hears of it", func() bool { return len(mixTold(a.desk, boss.ID, x.ID)) == 1 })
			if out := give("丙", "third"); !strings.Contains(out, "已派出") {
				t.Fatalf("once there is room: %s", out)
			}
			within(t, 60*time.Second, "its result is told", func() bool {
				kids := lineChildren(a.box, boss.ID, "third")
				return len(kids) == 1 && len(mixTold(a.desk, boss.ID, kids[0].ID)) == 1
			})
		})

		t.Run(old+"_and_back", func(t *testing.T) {
			t.Parallel()
			r := prepareRiftd(t, mixBuild(t, today), nil)
			log := &lockedBuffer{}
			r.stderr = log
			t.Cleanup(func() {
				if t.Failed() {
					t.Log(log.String())
				}
			})
			r.start()
			r.addProject()
			var projects []protocol.Project
			r.do("GET", "/v1/projects", nil, &projects)
			if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
				t.Fatalf("sort the project = %d", code)
			}
			boss := lineBoss(t, r, 1)
			r.say(boss.ID, `[[rifts [["start_task",{"text":"[[slow 600000]] first","title":"甲甲","project":"proj"}],["start_task",{"text":"second","title":"乙乙","project":"proj"}],["start_task",{"text":"third","title":"丙丙","project":"proj"}]]]]`)
			if out := lastOf(r.answered(boss.ID, 1), protocol.EventAssistantText).Text; strings.Count(out, "已排队") != 2 {
				t.Fatal(out)
			}
			var first protocol.Task
			eventually(t, "the first runs", func() bool {
				kids := lineChildren(r, boss.ID, "[[slow 600000]] first")
				if len(kids) == 1 {
					first = kids[0]
				}
				return first.Status == protocol.TaskRunning
			})
			r.kill()
			at := mixVersion(t, r)
			opens := old != "v0.1.6"
			if opens {
				r.bin = mixBuild(t, old).bin
				r.start()
				for _, title := range []string{"乙乙", "丙丙"} {
					if x := lineTodo(r, "", title); x.State != protocol.TodoNext || x.Column != protocol.ColumnNext {
						t.Fatalf("on the older one: %+v", x)
					}
				}
				x := lineTodo(r, "", "乙乙")
				if code := r.do("POST", "/v1/todos/"+x.ID+"/start", map[string]int64{"version": x.Version}, nil); code != 200 {
					t.Fatalf("begin it there = %d", code)
				}
				eventually(t, "it is done there", func() bool { return lineTodo(r, "", "乙乙").Result != "" })
				time.Sleep(3 * time.Second)
				if x := lineTodo(r, "", "丙丙"); x.TaskID != "" {
					t.Fatalf("the older one began it by itself: %+v", x)
				}
				r.kill()
			} else {
				// The database has changed since 0.1.6: it refuses, and must leave everything as it is.
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, mixBuild(t, old).bin, "up", "--socket", r.socket)
				cmd.Env = r.env
				out, err := cmd.CombinedOutput()
				if err == nil || ctx.Err() != nil {
					t.Fatalf("it did not refuse: %v %s", err, out)
				}
				t.Logf("NOTE it says %s", out)
			}
			if v := mixVersion(t, r); v != at {
				t.Errorf("schema %d became %d", at, v)
			}
			r.bin = mixBuild(t, today).bin
			r.start()
			// What nobody touched is still in line; the first was cut off, and the user leaves it at that.
			var was protocol.Task
			r.do("GET", "/v1/tasks/"+first.ID, nil, &was)
			if x := lineTodo(r, "", "丙丙"); x.Queue == nil && x.TaskID == "" {
				t.Fatalf("what was written is gone: %+v", x)
			}
			if was.CutOff != nil {
				r.do("POST", "/v1/tasks/"+first.ID+"/continue/later", protocol.ContinueTaskRequest{CutOffID: was.CutOff.ID}, nil)
			}
			within(t, 60*time.Second, "it begins by itself again", func() bool { return len(lineChildren(r, boss.ID, "third")) == 1 })
			want := 1
			if opens {
				want = 0
			}
			if n := len(lineChildren(r, boss.ID, "second")); n != want {
				t.Errorf("the second was begun here %d times, want %d", n, want)
			}
			if x := lineTodo(r, "", "乙乙"); x.TaskID == "" || x.Queue != nil {
				t.Errorf("the second: %+v", x)
			}
		})
	}
}
