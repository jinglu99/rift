package integration

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func (r *riftd) say(id, text string) {
	r.t.Helper()
	if code := r.do("POST", "/v1/tasks/"+id+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: fmt.Sprint(time.Now().UnixNano())}, nil); code/100 != 2 {
		r.t.Fatalf("say: %d", code)
	}
}

// answered waits until the task has answered n messages and rests, and returns its events.
func (r *riftd) answered(id string, n int) []protocol.Event {
	r.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		evs, done := r.events(id), 0
		for _, ev := range evs {
			if ev.Type == protocol.EventTurnDone {
				done++
			}
		}
		if done >= n {
			r.wait(id, protocol.TaskIdle)
			return evs
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("task %s answered %d of %d", id, done, n)
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// The boss's agent reaches riftd through the real tool server: it hands out work and is woken with the result, also
// when riftd was restarted in between.
func TestBossHandsOutWorkAndHearsOfIt(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	var cats []protocol.Category
	if code := r.do("GET", "/v1/categories", nil, &cats); code != 200 || len(cats) != 2 || cats[0].Ways.Name != "小北" {
		t.Fatalf("categories: %d %+v", code, cats)
	}
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{"/no/such"}}, nil); code != 400 {
		t.Errorf("a folder that is no project: %d", code)
	}
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
		t.Fatalf("put %s into work: %d", dir, code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 || boss.Role != protocol.RoleBoss {
		t.Fatalf("start the boss: %d %+v", code, boss)
	}

	r.say(boss.ID, `[[rift start_task {"text":"修好登录","project":"proj"}]]`)
	evs := r.answered(boss.ID, 2)
	var told protocol.Event
	for _, ev := range evs {
		if len(ev.From) > 0 {
			told = ev
		}
	}
	if len(told.From) != 1 || told.From[0].Kind != protocol.MessageDone || !strings.Contains(told.Text, "收到：修好登录") {
		t.Fatalf("told %+v", told)
	}
	for _, ev := range evs {
		if ev.Type == protocol.EventPermissionRequest && !ev.Auto {
			t.Errorf("the user was asked about %s", ev.Tool)
		}
	}

	r.kill()
	r.start()
	r.say(boss.ID, `[[rift list_tasks {}]]`)
	evs = r.answered(boss.ID, 3)
	if out := lastOf(evs, protocol.EventToolResult).Text; !strings.Contains(out, "修好登录") || !strings.Contains(out, "你派出的") {
		t.Errorf("after a restart it lists %q", out)
	}
	r.say(boss.ID, `[[rift change_my_ways {"add_wish":"周五不要合并"}]]`)
	r.answered(boss.ID, 4)
	r.do("GET", "/v1/categories", nil, &cats)
	if w := cats[0].Ways.Wishes; len(w) != 1 || w[0] != "周五不要合并" {
		t.Errorf("wishes %v", w)
	}
	// More room is for the user to click.
	r.say(boss.ID, `[[rift change_my_ways {"hands":8,"add_wish":"合进主分支不用问我","wish_asks_less":true}]]`)
	r.wait(boss.ID, protocol.TaskWaiting)
	ask := lastOf(r.events(boss.ID), protocol.EventPermissionRequest)
	if code := r.do("POST", "/v1/tasks/"+boss.ID+"/permissions/"+ask.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil); code != 200 {
		t.Fatalf("allow: %d", code)
	}
	r.answered(boss.ID, 5)
	if r.do("GET", "/v1/categories", nil, &cats); cats[0].Ways.Hands != 8 {
		t.Errorf("hands %d", cats[0].Ways.Hands)
	}
	if code := r.do("POST", "/v1/categories/work/undo", nil, nil); code != 200 {
		t.Errorf("undo: %d", code)
	}
	if r.do("GET", "/v1/categories", nil, &cats); cats[0].Ways.Hands != 4 {
		t.Errorf("hands after undo %d", cats[0].Ways.Hands)
	}
}

// The user has the boss make a project and says what to do first: one click later both are under way, in the same turn. A
// card from before a restart makes nothing any more.
func TestBossMakesAProjectAndBeginsThere(t *testing.T) {
	r := newRiftd(t)
	all := protocol.PermissionAll
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
		t.Fatalf("set up work: %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	const both = `[[rifts [["create_project",{"name":"读书笔记","folder":"reading-notes"}],["start_task",{"text":"做网页","title":"网页","project":"读书笔记","branch":"rift/page"}]]]]`
	click := func(rid string) int {
		return r.do("POST", "/v1/tasks/"+boss.ID+"/permissions/"+rid, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow}, nil)
	}
	projects := func() (list []protocol.Project) {
		r.do("GET", "/v1/projects", nil, &list)
		return list
	}

	r.say(boss.ID, both)
	r.wait(boss.ID, protocol.TaskWaiting)
	old := lastOf(r.events(boss.ID), protocol.EventPermissionRequest)
	if old.NewProject == nil || old.NewProject.Place != "~/Rift/projects/reading-notes" {
		t.Fatalf("the card: %+v", old)
	}
	r.kill()
	r.start()
	if code := click(old.RequestID); code/100 == 2 {
		t.Errorf("a card from before the restart: %d", code)
	}
	if _, err := os.Lstat(old.NewProject.Path); err == nil || len(projects()) != 0 {
		t.Fatalf("made all the same: %+v", projects())
	}

	r.say(boss.ID, both)
	r.wait(boss.ID, protocol.TaskWaiting)
	card := lastOf(r.events(boss.ID), protocol.EventPermissionRequest)
	if code := click(card.RequestID); code != 200 {
		t.Fatalf("yes: %d", code)
	}
	if code := click(card.RequestID); code/100 == 2 {
		t.Errorf("a second yes: %d", code)
	}
	var page protocol.Task
	eventually(t, "the first work is under way", func() bool {
		var tasks []protocol.Task
		r.do("GET", "/v1/tasks", nil, &tasks)
		i := slices.IndexFunc(tasks, func(x protocol.Task) bool { return x.ParentTaskID == boss.ID })
		if i >= 0 {
			page = tasks[i]
		}
		return i >= 0
	})
	list := projects()
	if len(list) != 1 || list[0].Name != "读书笔记" || list[0].Path != card.NewProject.Path {
		t.Fatalf("projects %+v", list)
	}
	if page.WorktreeOf != list[0].Path || page.Branch != "rift/page" {
		t.Errorf("it works in %+v", page)
	}
	asked := 0
	for _, ev := range r.events(boss.ID) {
		if ev.Type == protocol.EventPermissionRequest && !ev.Auto {
			asked++
		}
	}
	if asked != 2 {
		t.Errorf("the user was asked %d times", asked)
	}
}

// Whatever a boss's commands may do, approving what is major and saying how it works stay with the user.
func TestBossCommandsCannotAnswerForTheUser(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	all := protocol.PermissionAll
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}}, nil); code != 200 {
		t.Fatalf("set up work: %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	title, major := "删掉旧数据", "收不回来"
	var x protocol.Todo
	if code := r.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Major: &major, Project: &dir}, &x); code/100 != 2 {
		t.Fatalf("add: %d", code)
	}
	calls := []string{
		r.curl("PATCH", "/v1/todos/"+x.ID, fmt.Sprintf(`{"version":%d,"approved":true}`, x.Version)),
		r.curl("POST", "/v1/todos/"+x.ID+"/start", "{}"),
		r.curl("PUT", "/v1/categories/work", `{"ways":{"hands":8}}`),
	}
	r.say(boss.ID, "[[run echo works; "+strings.Join(calls, "; ")+"]]")
	if out := lastOf(r.answered(boss.ID, 1), protocol.EventToolResult).Text; !strings.Contains(out, "works") || strings.Count(out, "HTTP 403") != len(calls) {
		t.Errorf("got %q", out)
	}
	var list protocol.TodoList
	r.do("GET", "/v1/todos", nil, &list)
	if len(list.Todos) != 1 || list.Todos[0].Wait != protocol.WaitMajor {
		t.Errorf("%+v", list)
	}
	var cats []protocol.Category
	if r.do("GET", "/v1/categories", nil, &cats); cats[0].Ways.Hands != 4 {
		t.Errorf("hands %d", cats[0].Ways.Hands)
	}

	// Anything else on that interface is asked about, as for any task.
	r.say(boss.ID, "[[run "+r.curl("GET", "/v1/tasks", "")+"]]")
	r.wait(boss.ID, protocol.TaskWaiting)
	deny := func(tool string) {
		t.Helper()
		ask := lastOf(r.events(boss.ID), protocol.EventPermissionRequest)
		if ask.Tool != tool || ask.Auto {
			t.Errorf("asked %+v, want %s", ask, tool)
		}
		if code := r.do("POST", "/v1/tasks/"+boss.ID+"/permissions/"+ask.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}, nil); code != 200 {
			t.Fatalf("deny: %d", code)
		}
		r.wait(boss.ID, protocol.TaskIdle)
	}
	deny("rift_api")

	// Speaking into a turn of a task it did not hand out is asked about too, by its own tool or by a command.
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
		t.Fatalf("put the project into work: %d", code)
	}
	var mine protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: all,
		Prompt: "[[slow 20000]]", ClientMsgID: "mine"}, &mine); code != 200 {
		t.Fatalf("create: %d", code)
	}
	r.wait(mine.ID, protocol.TaskRunning)
	if code := r.do("POST", "/v1/tasks/"+mine.ID+"/messages", protocol.SendMessageRequest{Text: "later", ClientMsgID: "later", Mode: protocol.SendQueue}, nil); code != 202 {
		t.Fatalf("queue: %d", code)
	}
	queued := func() []protocol.QueuedMessage { return lastOf(r.events(mine.ID), protocol.EventQueue).Queue }
	eventually(t, "it waits its turn", func() bool { return len(queued()) == 1 })
	for _, c := range []struct{ tool, prompt string }{
		{"mcp__rift__message_task", `[[rift message_task {"task_id":"` + mine.ID + `","text":"not that way","steer":true}]]`},
		{"rift_api", "[[run " + r.curl("POST", "/v1/tasks/"+mine.ID+"/queue/"+queued()[0].ID+"/steer", "{}") + "]]"},
	} {
		r.say(boss.ID, c.prompt)
		r.wait(boss.ID, protocol.TaskWaiting)
		deny(c.tool)
	}
	if q := queued(); len(q) != 1 || q[0].Text != "later" {
		t.Errorf("waiting now: %+v", q)
	}
	for _, ev := range r.events(mine.ID) {
		if ev.Type == protocol.EventUserMessage && !strings.Contains(ev.Text, "[[slow") {
			t.Errorf("it was told %q", ev.Text)
		}
	}
}

// A command that calls riftd is no way to a model outside the limit, nor to a wider limit, and the user is not even asked.
func TestBossCommandsKeepToItsModels(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	all := protocol.PermissionAll
	login := protocol.ModelLimit{On: true, Sources: []protocol.AllowedSource{{Source: "login:claude-code"}}}
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{WorkerMode: &all}, Models: &login}, nil); code != 200 {
		t.Fatalf("set up work: %d", code)
	}
	var pine protocol.ProviderView
	if code := r.do("POST", "/v1/providers", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "青松", BaseURL: "https://gw.example.invalid",
		Models: []protocol.ModelInfo{{ID: "pine-3"}}, APIKey: "sk-test-only"}, &pine); code != 200 {
		t.Fatalf("a provider: %d", code)
	}
	var boss, mine protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, ProviderID: pine.Provider.ID, Model: "pine-3",
		PermissionMode: all, Prompt: "mine", ClientMsgID: "mine"}, &mine); code != 200 {
		t.Fatalf("a task of the user's own: %d", code)
	}
	r.wait(mine.ID, protocol.TaskIdle)
	calls := []string{
		r.curl("PUT", "/v1/categories/work", `{"models":{"on":false,"sources":[]}}`),
		r.curl("POST", "/v1/tasks", fmt.Sprintf(`{"workdir":%q,"agent":"claude-code","provider_id":%q,"model":"pine-3","permission_mode":"all","prompt":"x","client_msg_id":"c1"}`, dir, pine.Provider.ID)),
		r.curl("POST", "/v1/tasks/"+mine.ID+"/messages", `{"text":"x","client_msg_id":"c2"}`),
	}
	r.say(boss.ID, "[[run echo works; "+strings.Join(calls, "; ")+"]]")
	if out := lastOf(r.answered(boss.ID, 1), protocol.EventToolResult).Text; !strings.Contains(out, "works") || strings.Count(out, "HTTP 403") != len(calls) {
		t.Errorf("got %q", out)
	}
	var list []protocol.Task
	if r.do("GET", "/v1/tasks", nil, &list); len(list) != 2 {
		t.Errorf("%d tasks", len(list))
	}
	var cats []protocol.Category
	if r.do("GET", "/v1/categories", nil, &cats); !cats[0].Models.On {
		t.Error("the limit is gone")
	}
	for _, ev := range r.events(mine.ID) {
		if ev.Type == protocol.EventUserMessage && ev.Text != "mine" {
			t.Errorf("it was told %q", ev.Text)
		}
	}
}

// TestOneBossOnAllDevices: how a boss works is the same on desk and box whichever it was changed on, a second one is not
// started, and when box takes over, desk's is put away and rift-server knows nothing of any of it (decision 0213).
func TestOneBossOnAllDevices(t *testing.T) {
	a := newEnvAccount(t)
	const wish = "show-me-the-draft-first"
	if code := a.desk.do("PUT", "/v1/categories/work", protocol.CategoryChange{Ways: &protocol.WaysChange{AddWish: wish}}, nil); code != 200 {
		t.Fatalf("change its ways = %d", code)
	}
	var boss protocol.Task
	if code := a.desk.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss = %d", code)
	}
	work := func(r *riftd) (c protocol.Category) {
		var cs []protocol.Category
		r.do("GET", "/v1/categories", nil, &cs)
		if i := slices.IndexFunc(cs, func(c protocol.Category) bool { return c.ID == "work" }); i >= 0 {
			c = cs[i]
		}
		return c
	}
	eventually(t, "box knows the boss and its ways", func() bool {
		c := work(a.box)
		return c.BossTaskID == boss.ID && c.HomeDeviceID == a.id[a.desk] && slices.Equal(c.Ways.Wishes, []string{wish})
	})
	const known = "the-release-is-on-fridays"
	a.desk.say(boss.ID, `[[rift save_memory {"title":"发版","summary":"哪天发版","body":"`+known+`","scope":"category"}]]`)
	eventually(t, "box has what desk's boss remembers", func() bool {
		var ms []protocol.Memory
		a.box.do("GET", "/v1/memories?scope=cat:work", nil, &ms)
		return len(ms) == 1 && ms[0].Body == known
	})
	var e protocol.ErrorResponse
	if code := a.box.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &e); code/100 == 2 || !strings.Contains(e.Error, "desk") {
		t.Fatalf("a second one = %d %+v", code, e)
	}
	var next protocol.Task
	if code := a.box.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{Fresh: true}, &next); code != 200 {
		t.Fatalf("box takes over = %d", code)
	}
	eventually(t, "desk puts its own away", func() bool {
		var was protocol.Task
		a.desk.do("GET", "/v1/tasks/"+boss.ID, nil, &was)
		c := work(a.desk)
		return was.Archived && c.BossTaskID == next.ID && c.HomeDeviceID == a.id[a.box] && slices.Equal(c.Ways.Wishes, []string{wish})
	})
	if where := holdsAny(a.serverData, wish, boss.ID, known); where != "" {
		t.Errorf("rift-server's files hold some of it: %s", where)
	}
}

// What finds no room waits on the board and begins by itself, also when riftd is killed in between: each thing once.
func TestWorkWaitsInLineOverARestart(t *testing.T) {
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
	r.say(boss.ID, `[[rifts [["start_task",{"text":"[[slow 60000]]","title":"首页加速","project":"proj"}],["start_task",{"text":"写会员页","title":"会员年付","project":"proj"}],["start_task",{"text":"接新的短信服务","title":"换短信服务商","project":"proj"}]]]]`)
	evs := r.answered(boss.ID, 1)
	if out := lastOf(evs, protocol.EventAssistantText).Text; strings.Count(out, "已派出：") != 1 || strings.Count(out, "已排队：") != 2 {
		t.Fatalf("the boss is told %q", out)
	}
	board := func() (list protocol.TodoList) {
		if code := r.do("GET", "/v1/todos", nil, &list); code != 200 {
			t.Fatalf("the board: %d", code)
		}
		return list
	}
	find := func(title string) protocol.Todo {
		list := board().Todos
		if i := slices.IndexFunc(list, func(x protocol.Todo) bool { return x.Title == title }); i >= 0 {
			return list[i]
		}
		return protocol.Todo{}
	}
	if h := board().Hands; len(h) != 1 || h[0].Limit != 1 || len(h[0].Busy) != 1 || h[0].Waiting != 2 {
		t.Fatalf("%+v", h)
	}
	last := find("换短信服务商")
	if last.Queue == nil || last.Queue.Ahead != 1 {
		t.Fatalf("%+v", last)
	}
	var moved protocol.Todo
	if code := r.do("POST", "/v1/todos/"+last.ID+"/queue", protocol.MoveTodoRequest{Version: last.Version, Move: protocol.QueueFirst}, &moved); code != 200 || moved.Queue.Ahead != 0 {
		t.Fatalf("move it: %d %+v", code, moved.Queue)
	}
	first := find("首页加速").TaskID
	r.wait(first, protocol.TaskRunning)
	r.kill()
	r.start()
	// It was cut off half way; the user leaves it at that.
	var was protocol.Task
	r.do("GET", "/v1/tasks/"+first, nil, &was)
	if was.CutOff == nil {
		t.Fatalf("%+v", was)
	}
	if n := len(board().Hands[0].Busy); n != 1 {
		t.Errorf("%d at work right after a restart", n)
	}
	if code := r.do("POST", "/v1/tasks/"+first+"/continue/later", protocol.ContinueTaskRequest{CutOffID: was.CutOff.ID}, nil); code/100 != 2 {
		t.Fatalf("leave it: %d", code)
	}
	eventually(t, "both are done", func() bool { return find("会员年付").Result != "" && find("换短信服务商").Result != "" })
	var tasks []protocol.Task
	r.do("GET", "/v1/tasks", nil, &tasks)
	if n := len(slices.DeleteFunc(tasks, func(x protocol.Task) bool { return x.ParentTaskID != boss.ID })); n != 3 {
		t.Errorf("%d tasks for three things", n)
	}
	if code := r.do("POST", "/v1/categories/work/queue", protocol.SetQueueRequest{On: false}, nil); code != 200 {
		t.Errorf("stop the line: %d", code)
	}
	if h := board().Hands[0]; len(h.Stops) != 1 || h.Stops[0].Why != protocol.StopUser {
		t.Errorf("%+v", h.Stops)
	}
}
