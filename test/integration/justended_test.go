package integration

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// goneHalfway has do bring about the end of task id's turn, kills r once that is written down but not yet that the task is
// at rest, and starts it again.
func (r *riftd) goneHalfway(id string, do func()) {
	r.t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(r.home(), ".rift", "riftd.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string) {
		r.t.Helper()
		if _, err := db.Exec(q); err != nil {
			r.t.Fatal(err)
		}
	}
	ends := func() (n int) {
		for _, ev := range r.events(id) {
			if ev.Type == protocol.EventTurnDone {
				n++
			}
		}
		return n
	}
	before := ends()
	exec(`CREATE TRIGGER gone BEFORE INSERT ON events WHEN NEW.task_id = '` + id + `' AND json_extract(NEW.data, '$.type') = 'status'
		AND json_extract(NEW.data, '$.status') NOT IN ('running', 'waiting') BEGIN SELECT RAISE(ABORT, 'gone'); END`)
	do()
	eventually(r.t, "the turn ends", func() bool { return ends() > before })
	r.kill()
	exec(`DROP TRIGGER gone`)
	var status string
	if err := db.QueryRow(`SELECT status FROM tasks WHERE id = ?`, id).Scan(&status); err != nil || status != string(protocol.TaskRunning) {
		r.t.Fatalf("riftd got too far: %q %v", status, err)
	}
	r.start()
}

// uninterrupted fails when the conversation of id says anywhere that it was cut off.
func (r *riftd) uninterrupted(id string) {
	r.t.Helper()
	for _, ev := range r.events(id) {
		if ev.Type == protocol.EventStatus && ev.Status == protocol.TaskInterrupted || ev.Type == protocol.EventUserMessage && ev.Resumed {
			r.t.Errorf("%s was cut off: %+v", id, ev)
		}
	}
}

// toldBy is every result of child that boss was given.
func (r *riftd) toldBy(boss, child string) (told []protocol.MessageFrom) {
	for _, ev := range r.events(boss) {
		for _, f := range ev.From {
			if ev.Type == protocol.EventUserMessage && f.TaskID == child {
				told = append(told, f)
			}
		}
	}
	return told
}

func TestAKillRightAfterATurnEnded(t *testing.T) {
	r := newRiftd(t)
	r.addProject()
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
		t.Fatalf("set up work: %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	r.say(boss.ID, `[[rift start_task {"text":"[[slow 1500]]","title":"首页加速","project":"proj"}]]`)
	r.answered(boss.ID, 1)
	var all []protocol.Task
	r.do("GET", "/v1/tasks", nil, &all)
	child := all[slices.IndexFunc(all, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })].ID

	r.goneHalfway(child, func() {})
	r.wait(child, protocol.TaskIdle)
	r.uninterrupted(child)
	eventually(t, "the boss hears of it", func() bool { return len(r.toldBy(boss.ID, child)) == 1 })
	r.answered(boss.ID, 2)
	if got := r.toldBy(boss.ID, child)[0]; got.Kind != protocol.MessageDone || got.More || got.Waits {
		t.Errorf("told %+v", got)
	}

	// The boss itself, with something queued behind what it was at.
	r.goneHalfway(boss.ID, func() {
		r.say(boss.ID, "[[slow 1000]]")
		if code := r.do("POST", "/v1/tasks/"+boss.ID+"/messages", protocol.SendMessageRequest{Text: "[[recall]]", ClientMsgID: "queued", Mode: protocol.SendQueue}, nil); code/100 != 2 {
			t.Fatalf("queue: %d", code)
		}
	})
	evs := r.answered(boss.ID, 4)
	if got := lastOf(evs, protocol.EventAssistantText).Text; !strings.Contains(got, "上一条：[[slow 1000]]") {
		t.Errorf("the boss goes on with %q", got)
	}
	r.uninterrupted(boss.ID)
	if n := len(r.toldBy(boss.ID, child)); n != 1 {
		t.Errorf("told %d times", n)
	}
}

// What waits in line for the place of a piece of work begins once that has ended, and only once.
func TestTheLineMovesAfterAKillRightAfterATurnEnded(t *testing.T) {
	r := newRiftd(t)
	r.addProject()
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	one := 1
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}, Ways: &protocol.WaysChange{Hands: &one}}, nil); code != 200 {
		t.Fatalf("set up work: %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	children := func() (out []protocol.Task) {
		var all []protocol.Task
		r.do("GET", "/v1/tasks", nil, &all)
		return slices.DeleteFunc(all, func(x protocol.Task) bool { return x.ParentTaskID != boss.ID })
	}
	r.say(boss.ID, `[[rifts [["start_task",{"text":"[[slow 3000]]","title":"首页加速","project":"proj"}],["start_task",{"text":"写会员页","title":"会员年付","project":"proj"}]]]]`)
	r.answered(boss.ID, 1)
	first := children()
	if len(first) != 1 {
		t.Fatalf("%d begun with room for one", len(first))
	}
	r.goneHalfway(first[0].ID, func() {})
	r.uninterrupted(first[0].ID)
	eventually(t, "the next one begins and is done", func() bool {
		now := children()
		return len(now) == 2 && !slices.ContainsFunc(now, func(x protocol.Task) bool { return x.Status != protocol.TaskIdle })
	})
	eventually(t, "the boss hears of both", func() bool {
		return !slices.ContainsFunc(children(), func(x protocol.Task) bool { return len(r.toldBy(boss.ID, x.ID)) != 1 })
	})
	r.wait(boss.ID, protocol.TaskIdle)
	var list protocol.TodoList
	if r.do("GET", "/v1/todos", nil, &list); len(list.Hands) != 1 || len(list.Hands[0].Busy) != 0 || list.Hands[0].Waiting != 0 || len(children()) != 2 {
		t.Errorf("%+v, %d begun", list.Hands, len(children()))
	}
}

// The same for work on another device: the boss hears of it once, and its place is free again.
func TestAKillRightAfterWorkElsewhereEnded(t *testing.T) {
	a := newEnvAccount(t)
	a.project(a.desk)
	a.project(a.box)
	repo, _, _ := strings.Cut(strings.TrimPrefix(appScope, "repo:"), "#")
	all := protocol.PermissionAll
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Repos: &[]string{repo}, Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
		t.Fatalf("set up work = %d", code)
	}
	if code := a.box.do("PUT", "/v1/device-settings", protocol.DeviceSettings{Tools: &[]protocol.OwnTool{{Name: "真机", Note: "安卓手机"}}}, nil); code != 200 {
		t.Fatalf("say what box has = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	eventually(t, "box knows the boss", func() bool {
		var cs []protocol.Category
		a.box.do("GET", "/v1/categories", nil, &cs)
		return slices.ContainsFunc(cs, func(c protocol.Category) bool {
			return c.BossTaskID == boss.ID && c.Ways.WorkerMode == all && len(c.Matched) == 1
		})
	})
	a.desk.say(boss.ID, `[[rift start_task {"text":"[[slow 3000]]","project":"proj","needs":["other:真机"],"title":"在真机上看一遍"}]]`)
	var child string
	eventually(t, "box does the work", func() bool {
		var list []protocol.Task
		a.box.do("GET", "/v1/tasks", nil, &list)
		i := slices.IndexFunc(list, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
		if i >= 0 {
			child = list[i].ID
		}
		return i >= 0
	})
	a.box.goneHalfway(child, func() {})
	a.box.wait(child, protocol.TaskIdle)
	a.box.uninterrupted(child)
	eventually(t, "the boss hears of it", func() bool { return len(a.desk.toldBy(boss.ID, child)) == 1 })
	a.desk.answered(boss.ID, 2)
	var list protocol.TodoList
	if a.desk.do("GET", "/v1/todos", nil, &list); len(list.Hands) != 1 || len(list.Hands[0].Busy) != 0 {
		t.Errorf("still at work: %+v", list.Hands)
	}
	a.box.kill()
	a.box.start()
	a.box.uninterrupted(child)
	if got := a.desk.toldBy(boss.ID, child); len(got) != 1 || got[0].Kind != protocol.MessageDone {
		t.Errorf("told %+v", got)
	}
}
