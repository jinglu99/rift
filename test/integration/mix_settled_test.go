//go:build realtime

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// escaped is s for the JSON of a tool call that stands in a message, which must not hold the words themselves.
func escaped(s string) string {
	out := ""
	for _, r := range s {
		out += fmt.Sprintf(`\u%04x`, r)
	}
	return out
}

func mixTodo(r *riftd, via, title string) (out protocol.Todo) {
	var list protocol.TodoList
	r.do("GET", via+"/v1/todos", nil, &list)
	for _, x := range list.Todos {
		if x.Title == title {
			out = x
		}
	}
	return out
}

// mixSave keeps what an old client gets, for its own code to read afterwards.
func mixSave(t *testing.T, r *riftd, old, name, path string) {
	t.Helper()
	dir := os.Getenv("MIX_OUT")
	if dir == "" {
		return
	}
	var raw json.RawMessage
	if code := r.do("GET", path, nil, &raw); code != 200 {
		t.Fatalf("GET %s = %d", path, code)
	}
	if err := os.WriteFile(filepath.Join(dir, old+"-"+name+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestMixSettled: what the user settled in words beside a device that knows nothing of that.
func TestMixSettled(t *testing.T) {
	const title = "短信服务对比"
	set := func(t *testing.T, bossOn, other string) (a *mixPair, boss protocol.Task, give func(device, text, title string) protocol.Task, call func(tool, input string) string) {
		a = mixTwo(t, serverNow, bossOn, other)
		repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
		if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != 200 {
			t.Fatalf("sort the project = %d", code)
		}
		if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
			t.Fatalf("start the boss = %d", code)
		}
		eventually(t, "box knows the boss", func() bool { return mixWork(a.box).BossTaskID == boss.ID && len(mixWork(a.box).Matched) == 1 })
		call = func(tool, input string) string {
			t.Helper()
			n := len(slices.DeleteFunc(a.desk.events(boss.ID), func(e protocol.Event) bool { return e.Type != protocol.EventToolResult }))
			a.desk.wait(boss.ID, protocol.TaskIdle)
			a.desk.say(boss.ID, "[[rift "+tool+" "+input+"]]")
			var got protocol.Event
			within(t, 30*time.Second, "the boss has called "+tool, func() bool {
				all := slices.DeleteFunc(a.desk.events(boss.ID), func(e protocol.Event) bool { return e.Type != protocol.EventToolResult })
				if len(all) <= n {
					return false
				}
				got = all[len(all)-1]
				return true
			})
			a.desk.wait(boss.ID, protocol.TaskIdle)
			return got.Text
		}
		give = func(device, text, title string) (child protocol.Task) {
			t.Helper()
			on := map[string]*riftd{"desk": a.desk, "box": a.box}[device]
			t.Logf("NOTE start_task: %.300q", call("start_task", `{"text":"`+text+`","project":"proj","device":"`+device+`","title":"`+title+`"}`))
			eventually(t, device+" does "+title, func() bool {
				child.ID = mixTodo(on, "", title).TaskID
				return child.ID != ""
			})
			within(t, 40*time.Second, "the boss hears of "+title, func() bool { return len(mixTold(a.desk, boss.ID, child.ID)) > 0 })
			a.desk.wait(boss.ID, protocol.TaskIdle)
			return child
		}
		return a, boss, give, call
	}
	said := func(id, state, words string) string {
		return `{"todo_id":"` + id + `","state":"` + state + `","said":"` + escaped(words) + `"}`
	}
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8"} {
		t.Run(old+"_looks_on", func(t *testing.T) {
			t.Parallel()
			a, boss, give, call := set(t, today, old)
			via := "/v1/devices/" + a.id[a.desk]
			give("desk", "look-at-this", title)
			give("desk", "plan-that", "插件市场方案")
			a.desk.say(boss.ID, "短信可以了。插件市场先不做")
			a.desk.wait(boss.ID, protocol.TaskIdle)
			x, y := mixTodo(a.desk, "", title), mixTodo(a.desk, "", "插件市场方案")
			if got := call("change_todo", said(x.ID, "done", "短信可以了")); !strings.Contains(got, "已按用户说的") {
				t.Fatalf("it is not taken away: %s", got)
			}
			if got := call("change_todo", said(y.ID, "later", "插件市场先不做")); !strings.Contains(got, "暂时不做") {
				t.Fatalf("it is not put aside: %s", got)
			}
			// The old one shows both where they are, and the conversation goes on past what it does not know.
			gone, aside := mixTodo(a.box, via, title), mixTodo(a.box, via, "插件市场方案")
			if gone.State != protocol.TodoDone || gone.Column != protocol.ColumnDone || aside.State != protocol.TodoLater || !strings.Contains(aside.Note, "先不做") {
				t.Errorf("the old one sees %+v and %+v", gone, aside)
			}
			var evs []protocol.Event
			if code := a.box.do("GET", via+"/v1/tasks/"+boss.ID+"/events", nil, &evs); code != 200 || lastOf(evs, "settled").Seq == 0 || lastOf(evs, protocol.EventAssistantText).Seq < lastOf(evs, "settled").Seq {
				t.Errorf("it reads the conversation = %d with %d events", code, len(evs))
			}
			mixSave(t, a.box, old, "settled", via+"/v1/todos")
			mixSave(t, a.box, old, "events", via+"/v1/tasks/"+boss.ID+"/events")

			// From there the user takes back what was put aside, and what is over by what is still wrong with it.
			if code := a.box.do("PATCH", via+"/v1/todos/"+y.ID, map[string]any{"version": aside.Version, "state": "next", "remind_at": ""}, nil); code != 200 {
				t.Errorf("take back = %d", code)
			}
			if back := mixTodo(a.box, via, "插件市场方案"); back.Column != protocol.ColumnYou || back.Wait != protocol.WaitTest || back.Ready != y.Ready {
				t.Errorf("taken back it is %+v", back)
			}
			if back := mixTodo(a.desk, "", "插件市场方案"); !back.Kept || back.Settled != nil {
				t.Errorf("taken back it is %+v", back)
			}
			if got := call("change_todo", said(y.ID, "later", "插件市场先不做")); !strings.Contains(got, "拿回来过") {
				t.Errorf("taken away again: %s", got)
			}
			if code := a.box.do("PATCH", via+"/v1/todos/"+x.ID, map[string]any{"version": gone.Version, "state": "next", "remind_at": ""}, nil); code != 200 {
				t.Errorf("take back what is over = %d", code)
			}
			if back := mixTodo(a.box, via, title); back.Column != protocol.ColumnYou || back.Wait != protocol.WaitTest {
				t.Errorf("taken back it is %+v", back)
			}
			mixSave(t, a.box, old, "back", via+"/v1/todos")
			if code := a.box.do("POST", via+"/v1/todos/"+x.ID+"/back", protocol.TodoText{Text: "one-more-thing"}, nil); code != 200 {
				t.Errorf("still something wrong = %d", code)
			}
			within(t, 30*time.Second, "its task goes on", func() bool { return a.seen(a.desk, x.TaskID, "one-more-thing") == 1 })
		})
		t.Run(old+"_keeps_it", func(t *testing.T) {
			t.Parallel()
			a, boss, give, call := set(t, today, old)
			give("box", "look-at-this", title)
			a.desk.say(boss.ID, "短信可以了")
			a.desk.wait(boss.ID, protocol.TaskIdle)
			was := mixTodo(a.box, "", title)
			got := call("change_todo", said(was.ID, "done", "短信可以了"))
			if !strings.Contains(got, "旧版") || !strings.Contains(got, "点一下") {
				t.Errorf("the boss is told %q", got)
			}
			if now := mixTodo(a.box, "", title); now.Version != was.Version || now.State != was.State || now.Column != was.Column {
				t.Errorf("%+v became %+v", was, now)
			}
			if e := lastOf(a.desk.events(boss.ID), "settled"); e.Seq != 0 {
				t.Errorf("the conversation says that it was taken away: %+v", e)
			}
			t.Logf("NOTE on %s it is in %q for %q", old, was.Column, was.Wait)
			// A click still ends it.
			if code := a.desk.do("PATCH", "/v1/devices/"+a.id[a.box]+"/v1/todos/"+was.ID, protocol.TodoChange{Version: was.Version, State: ptrTo(protocol.TodoDone)}, nil); code != 200 {
				t.Errorf("the click = %d", code)
			}
			if now := mixTodo(a.box, "", title); now.State != protocol.TodoDone {
				t.Errorf("after the click it is %+v", now)
			}
		})
		t.Run(old+"_has_the_boss", func(t *testing.T) {
			t.Parallel()
			a, boss, give, call := set(t, old, today)
			give("box", "look-at-this", title)
			a.desk.say(boss.ID, "短信可以了")
			a.desk.wait(boss.ID, protocol.TaskIdle)
			was := mixTodo(a.box, "", title)
			got := call("change_todo", `{"todo_id":"`+was.ID+`","state":"done","result":"looked","said":"`+escaped("短信可以了")+`"}`)
			now := mixTodo(a.box, "", title)
			t.Logf("NOTE the boss on %s is told %q", old, got)
			if now.State != protocol.TodoDoing || now.Column != protocol.ColumnYou || now.Settled != nil {
				t.Errorf("it does not wait for the user: %+v", now)
			}
		})
		t.Run(old+"_comes_back", func(t *testing.T) {
			t.Parallel()
			a, boss, give, call := set(t, today, today)
			give("desk", "look-at-this", title)
			a.desk.say(boss.ID, "短信可以了")
			a.desk.wait(boss.ID, protocol.TaskIdle)
			x := mixTodo(a.desk, "", title)
			if got := call("change_todo", said(x.ID, "done", "短信可以了")); !strings.Contains(got, "已按用户说的") {
				t.Fatalf("it is not taken away: %s", got)
			}
			a.desk.kill()
			db := mixVersion(t, a.desk)
			fresh := a.desk.bin
			probe := prepareRiftd(t, mixBuild(t, old), nil)
			probe.start()
			probe.kill()
			if v := mixVersion(t, probe); v != db {
				t.Logf("NOTE %s keeps another database (%d, now %d) and cannot come back", old, v, db)
				return
			}
			a.desk.bin = mixBuild(t, old).bin
			a.desk.start()
			if now := mixTodo(a.desk, "", title); now.State != protocol.TodoDone || now.Column != protocol.ColumnDone {
				t.Errorf("back on %s it is %+v", old, now)
			}
			a.desk.say(boss.ID, "still-there")
			within(t, 30*time.Second, "the boss goes on", func() bool {
				return strings.Contains(lastOf(a.desk.events(boss.ID), protocol.EventAssistantText).Text, "still-there")
			})
			a.desk.wait(boss.ID, protocol.TaskIdle)
			a.desk.kill()
			a.desk.bin = fresh
			a.desk.start()
			if now := mixTodo(a.desk, "", title); now.State != protocol.TodoDone || now.Settled == nil || now.Settled.Words == nil || now.Settled.Words.Text != "短信可以了" {
				t.Errorf("on the new one again it is %+v", now)
			}
		})
	}
}

func ptrTo[T any](v T) *T { return &v }

// mixReads is a boss on desk and a device beside it, where what was read goes after readSoon on a Rift that does so.
type mixReads struct {
	*mixPair
	t    *testing.T
	boss protocol.Task
}

const readSoon = 3 * time.Second

// is has r run version ver from now on, with all it kept.
func (a *mixReads) is(r *riftd, ver string) {
	a.t.Helper()
	if r.cmd != nil {
		r.kill()
	}
	r.bin = mixBin(a.t, ver, "riftd")
	r.extra = slices.DeleteFunc(slices.Clone(r.extra), func(s string) bool { return strings.HasPrefix(s, "--read-wait") })
	if ver == today {
		r.extra = append(r.extra, "--read-wait="+readSoon.String())
	}
	r.start()
}

func (a *mixReads) meet() {
	a.t.Helper()
	within(a.t, 75*time.Second, "they see each other", func() bool { return a.there(a.desk, a.box) && a.there(a.box, a.desk) })
}

func mixReading(t *testing.T, bossOn, other string) *mixReads {
	t.Helper()
	a := &mixReads{mixPair: mixTwo(t, serverNow, bossOn, other), t: t}
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}}, nil); code != http.StatusOK {
		t.Fatalf("sort the project = %d", code)
	}
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &a.boss); code != http.StatusOK {
		t.Fatalf("start the boss = %d", code)
	}
	eventually(t, "box knows the boss", func() bool { return mixWork(a.box).BossTaskID == a.boss.ID && len(mixWork(a.box).Matched) == 1 })
	// Before 0275 a conversation that never began cannot be taken up again.
	a.says("你好")
	a.is(a.desk, bossOn)
	a.is(a.box, other)
	a.meet()
	return a
}

// says has the user write to the boss, which answers.
func (a *mixReads) says(text string) string {
	a.t.Helper()
	a.desk.wait(a.boss.ID, protocol.TaskIdle)
	n := len(a.replies(a.desk, a.boss.ID))
	a.desk.say(a.boss.ID, text)
	within(a.t, 40*time.Second, "the boss answers", func() bool { return len(a.replies(a.desk, a.boss.ID)) > n })
	a.desk.wait(a.boss.ID, protocol.TaskIdle)
	return lastOf(a.desk.events(a.boss.ID), protocol.EventAssistantText).Text
}

func (a *mixReads) replies(r *riftd, task string) (out []int64) {
	for _, e := range r.events(task) {
		if e.Type == protocol.EventAssistantText {
			out = append(out, e.Seq)
		}
	}
	return out
}

// give has the boss have on do something that only comes to a result, and tell of it. 0.1.6 leaves that among what is
// being done.
func (a *mixReads) give(on *riftd, title string) protocol.Todo {
	a.t.Helper()
	device := map[*riftd]string{a.desk: "desk", a.box: "box"}[on]
	a.says(`[[rift start_task {"text":"look-at-this","project":"proj","device":"` + device + `","title":"` + title + `"}]]`)
	var x protocol.Todo
	within(a.t, 60*time.Second, title+" is there to be looked at", func() bool {
		x = mixTodo(on, "", title)
		return x.TaskID != "" && (x.Column == protocol.ColumnYou && x.Wait == protocol.WaitTest || on.bin == mixBin(a.t, "v0.1.6", "riftd")) && len(mixTold(a.desk, a.boss.ID, x.TaskID)) > 0
	})
	a.desk.wait(a.boss.ID, protocol.TaskIdle)
	return x
}

func (a *mixReads) decides(x protocol.Todo) string {
	a.t.Helper()
	return a.says(`[[rift change_todo {"todo_id":"` + x.ID + `","decide":""}]]`)
}

// looked is what an app from before says of a conversation that is open and read to its end, through another device
// when via is not empty.
func (a *mixReads) looked(r *riftd, via, task string) {
	a.t.Helper()
	var now protocol.Task
	if code := r.do("GET", via+"/v1/tasks/"+task, nil, &now); code != http.StatusOK {
		a.t.Fatalf("read the task = %d", code)
	}
	at := time.Now().UTC().Format(time.RFC3339Nano)
	if code := r.do("PUT", via+"/v1/tasks/"+task+"/seen", map[string]string{"seen_at": now.UpdatedAt, "opened_at": at, "read_to": now.UpdatedAt}, nil); code != http.StatusOK {
		a.t.Fatalf("looked = %d", code)
	}
}

// shown is what one of today says besides, once every reply was on screen as a whole.
func (a *mixReads) shown(r *riftd, via string, on *riftd, task string) int {
	a.t.Helper()
	return r.do("PUT", via+"/v1/tasks/"+task+"/seen", protocol.SetSeenRequest{Shown: a.replies(on, task)}, nil)
}

// stays wants x to wait for the user all the same after three times as long as it would take to go.
func (a *mixReads) stays(on *riftd, x protocol.Todo, why string) protocol.Todo {
	a.t.Helper()
	time.Sleep(3 * readSoon)
	now := mixTodo(on, "", x.Title)
	if now.State != protocol.TodoDoing || x.Column == protocol.ColumnYou && now.Column != protocol.ColumnYou || now.Settled != nil {
		a.t.Errorf("%s: %+v", why, now)
	}
	return now
}

func (a *mixReads) goes(on *riftd, x protocol.Todo, why string) protocol.Todo {
	a.t.Helper()
	var now protocol.Todo
	within(a.t, 30*time.Second, why, func() bool {
		now = mixTodo(on, "", x.Title)
		return now.State == protocol.TodoDone
	})
	if now.Settled == nil || now.Settled.By != protocol.SettledBySeen {
		a.t.Errorf("%s: gone as %+v", why, now.Settled)
	}
	return now
}

func (a *mixReads) turn(r *riftd, via string, x protocol.Todo, ch map[string]any) int {
	a.t.Helper()
	ch["version"] = x.Version
	return r.do("PATCH", via+"/v1/todos/"+x.ID, ch, nil)
}

func back() map[string]any { return map[string]any{"state": "next", "remind_at": ""} }

// TestMixRead: what goes by itself once it was read, beside devices and apps that know nothing of that.
func TestMixRead(t *testing.T) {
	const title = "短信服务对比"
	for _, old := range []string{"v0.1.6", "v0.1.7", "v0.1.8"} {
		// The user reads it in an old app: nobody knows what was on its screen.
		t.Run(old+"_looks_on", func(t *testing.T) {
			t.Parallel()
			a := mixReading(t, today, old)
			via := "/v1/devices/" + a.id[a.desk]
			x := a.give(a.desk, title)
			if got := a.decides(x); !strings.Contains(got, "自动收走") {
				t.Errorf("the boss is told %s", got)
			}
			a.looked(a.box, via, a.boss.ID)
			a.looked(a.box, via, x.TaskID)
			if now := a.stays(a.desk, x, "read in an old app"); now.Read != protocol.ReadGoes {
				t.Errorf("clients are told %q", now.Read)
			}
			if there := mixTodo(a.box, via, title); there.Column != protocol.ColumnYou || there.Wait != protocol.WaitTest || there.Ready == "" {
				t.Errorf("the old one shows %+v", there)
			}
			// Then in one of today, on this very device.
			if code := a.shown(a.desk, "", a.desk, a.boss.ID); code != http.StatusOK {
				t.Fatalf("shown = %d", code)
			}
			a.goes(a.desk, x, "read in an app of today")
			gone := mixTodo(a.box, via, title)
			if gone.State != protocol.TodoDone || gone.Column != protocol.ColumnDone {
				t.Errorf("the old one shows %+v", gone)
			}
			if code := a.turn(a.box, via, gone, back()); code != http.StatusOK {
				t.Errorf("take back in the old one = %d", code)
			}
			if now := a.stays(a.desk, x, "taken back in the old one"); !now.Kept || now.Ready != x.Ready {
				t.Errorf("taken back it is %+v", now)
			}
		})
		// The old one keeps the thing.
		t.Run(old+"_keeps_it", func(t *testing.T) {
			t.Parallel()
			a := mixReading(t, today, old)
			x := a.give(a.box, title)
			t.Logf("NOTE decide for a thing on %s: %q", old, a.decides(x))
			if code := a.shown(a.desk, "", a.desk, a.boss.ID); code != http.StatusOK {
				t.Fatalf("shown = %d", code)
			}
			t.Logf("NOTE shown told to %s = %d", old, a.shown(a.desk, "/v1/devices/"+a.id[a.box], a.box, x.TaskID))
			a.stays(a.box, x, "kept by an old one")
			if code := a.turn(a.desk, "/v1/devices/"+a.id[a.box], mixTodo(a.box, "", title), map[string]any{"state": "done"}); code != http.StatusOK {
				t.Errorf("the click = %d", code)
			}
		})
		// The boss lives on the old one, first from the start, then because that went back.
		t.Run(old+"_has_the_boss", func(t *testing.T) {
			t.Parallel()
			a := mixReading(t, old, today)
			x := a.give(a.box, title)
			t.Logf("NOTE decide by a boss on %s: %q", old, a.decides(x))
			a.shown(a.box, "", a.box, x.TaskID)
			if now := a.stays(a.box, x, "its boss cannot say what there is to decide"); now.Decide != nil && now.Read != protocol.ReadGoes {
				t.Errorf("%+v", now)
			}
			a.is(a.desk, today)
			a.meet()
			// What it was told on the way there may be over by then.
			if now := mixTodo(a.box, "", title); now.State == protocol.TodoDoing && now.Decide == nil {
				a.decides(now)
				a.shown(a.box, "", a.box, x.TaskID)
				a.shown(a.desk, "", a.desk, a.boss.ID)
			}
			a.goes(a.box, x, "both are of today")
			if old == "v0.1.6" {
				return // It cannot open what today's kept.
			}

			y := a.give(a.box, "图片格式对比")
			a.is(a.desk, today)
			a.meet()
			a.decides(y)
			a.is(a.desk, old)
			a.meet()
			a.shown(a.box, "", a.box, y.TaskID)
			if now := a.stays(a.box, y, "nobody can tell whether they wrote to the boss"); now.Decide == nil {
				t.Errorf("%+v", now)
			}
		})
		// From the old one to today, back, and forward again.
		t.Run(old+"_comes_and_goes", func(t *testing.T) {
			t.Parallel()
			a := mixReading(t, old, old)
			x, y := a.give(a.desk, title), a.give(a.desk, "图片格式对比")
			a.says("知道了")
			for _, id := range []string{a.boss.ID, x.TaskID, y.TaskID} {
				a.looked(a.desk, "", id)
			}
			from := mixVersion(t, a.desk)
			a.is(a.desk, today)
			a.is(a.box, today)
			a.meet()
			if old == "v0.1.6" {
				for _, o := range []protocol.Todo{x, y} {
					now := a.stays(a.desk, o, "read long before the first start of today's")
					t.Logf("NOTE from %s it is in %q for %q, read %q", old, now.Column, now.Wait, now.Read)
				}
				z := a.give(a.desk, "查清首页为什么慢")
				a.decides(z)
				a.shown(a.desk, "", a.desk, a.boss.ID)
				a.goes(a.desk, z, "new and read")
				return // It cannot open what today's kept.
			}
			for _, o := range []protocol.Todo{x, y} {
				if now := a.stays(a.desk, o, "read long before the first start of today's"); now.Read != protocol.ReadLong {
					t.Errorf("%s is offered as %q", o.Title, now.Read)
				}
			}
			if code := a.turn(a.desk, "", mixTodo(a.desk, "", title), map[string]any{"state": "done", "read": true}); code != http.StatusOK {
				t.Errorf("swept away = %d", code)
			}
			if code := a.turn(a.desk, "", mixTodo(a.desk, "", "图片格式对比"), map[string]any{"state": "done", "read": true}); code != http.StatusOK {
				t.Errorf("swept away = %d", code)
			}
			if code := a.turn(a.desk, "", mixTodo(a.desk, "", "图片格式对比"), back()); code != http.StatusOK {
				t.Errorf("taken back = %d", code)
			}
			z := a.give(a.desk, "查清首页为什么慢")
			w := a.give(a.desk, "旧浏览器还有多少")
			a.decides(z)
			a.decides(w)
			a.shown(a.desk, "", a.desk, a.boss.ID)
			a.goes(a.desk, z, "new and read")
			a.goes(a.desk, w, "new and read")

			a.is(a.desk, old)
			a.is(a.box, old)
			a.meet()
			if to := mixVersion(t, a.desk); to != from {
				t.Fatalf("schema %d -> %d", from, to)
			}
			for _, o := range []protocol.Todo{x, z, w} {
				if now := mixTodo(a.desk, "", o.Title); now.State != protocol.TodoDone || now.Column != protocol.ColumnDone {
					t.Errorf("back on %s %s is %+v", old, o.Title, now)
				}
			}
			if now := mixTodo(a.desk, "", "图片格式对比"); now.Column != protocol.ColumnYou {
				t.Errorf("back on %s what was taken back is %+v", old, now)
			}
			// There they take one back, which that one keeps no note of.
			if code := a.turn(a.desk, "", mixTodo(a.desk, "", w.Title), back()); code != http.StatusOK {
				t.Errorf("taken back on %s = %d", old, code)
			}
			a.says("还在吗")

			a.is(a.desk, today)
			a.is(a.box, today)
			a.meet()
			if now := mixTodo(a.desk, "", title); now.Settled == nil || now.Settled.By != protocol.SettledBySwept {
				t.Errorf("swept away it is %+v", now)
			}
			if now := mixTodo(a.desk, "", z.Title); now.Settled == nil || now.Settled.By != protocol.SettledBySeen || now.Settled.Ready == "" {
				t.Errorf("gone by itself it is %+v", now)
			}
			a.shown(a.desk, "", a.desk, a.boss.ID)
			if now := a.stays(a.desk, y, "taken back before"); !now.Kept {
				t.Errorf("that they took it back is forgotten: %+v", now)
			}
			now := a.stays(a.desk, w, "taken back on the old one")
			t.Logf("NOTE taken back on %s and here again: kept %v, read %q, ready %q", old, now.Kept, now.Read, now.Ready)
			if code := a.turn(a.desk, "", mixTodo(a.desk, "", z.Title), back()); code != http.StatusOK {
				t.Errorf("take back what had gone = %d", code)
			}
			if now := mixTodo(a.desk, "", z.Title); now.Column != protocol.ColumnYou || !now.Kept || now.Ready == "" {
				t.Errorf("taken back it is %+v", now)
			}
		})
	}
}
