package integration

import (
	"strings"
	"testing"

	"rift/internal/protocol"
)

// The board over the real API and tool server: an agent adds something, the user has a task do it, asks about it, and
// says that it is done.
func TestBoardFromAnAgentToDone(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	var first protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, ClientMsgID: "b0",
		Prompt: `[[rift add_todo {"title":"登录页看不清","text":"文字太浅","major":"会改所有页面的颜色"}]]`}, &first); code/100 != 2 {
		t.Fatalf("create: %d", code)
	}
	r.wait(first.ID, protocol.TaskIdle)
	board := func() protocol.TodoList {
		t.Helper()
		var list protocol.TodoList
		if code := r.do("GET", "/v1/todos", nil, &list); code != 200 {
			t.Fatalf("board: %d", code)
		}
		return list
	}
	list := board()
	if len(list.Todos) != 1 || list.Todos[0].AddedBy == nil || list.Todos[0].AddedBy.TaskID != first.ID || list.Todos[0].Wait != protocol.WaitMajor {
		t.Fatalf("%+v", list)
	}
	x := list.Todos[0]
	path := "/v1/todos/" + x.ID
	yes := true
	if code := r.do("PATCH", path, protocol.TodoChange{Version: x.Version + 5, Approved: &yes}, nil); code != 400 {
		t.Errorf("from an old look at it: %d", code)
	}
	if code := r.do("PATCH", path, protocol.TodoChange{Version: x.Version, Approved: &yes}, &x); code != 200 || x.Column != protocol.ColumnNext {
		t.Fatalf("approve: %d %+v", code, x)
	}
	if code := r.do("PATCH", "/v1/todos/todo_nope", protocol.TodoChange{}, nil); code != 404 {
		t.Errorf("no such thing: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAuto, Prompt: "做", ClientMsgID: "b1", TodoID: x.ID}, &task); code/100 != 2 {
		t.Fatalf("have a task do it: %d", code)
	}
	if code := r.do("POST", path+"/start", nil, nil); code != 400 {
		t.Errorf("begun while another does it: %d", code)
	}
	if code := r.do("POST", "/v1/todos/todo_nope/start", nil, nil); code != 404 {
		t.Errorf("begin what is not there: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	eventually(t, "it waits for the user to look", func() bool { l := board().Todos; return l[0].Wait == protocol.WaitTest && l[0].TaskID == task.ID })
	if code := r.do("POST", path+"/talk", protocol.TodoText{Text: "改了什么"}, nil); code != 200 {
		t.Fatalf("ask: %d", code)
	}
	eventually(t, "there is an answer", func() bool {
		var talk []protocol.TodoTalk
		r.do("GET", path+"/talk", nil, &talk)
		return len(talk) == 1 && strings.Contains(talk[0].Answer, "改了什么") && !talk[0].Failed
	})
	done := protocol.TodoDone
	if code := r.do("PATCH", path, protocol.TodoChange{State: &done}, &x); code != 200 || x.Column != protocol.ColumnDone {
		t.Fatalf("done: %d %+v", code, x)
	}
	r.kill()
	r.start()
	if l := board().Todos; len(l) != 1 || l[0].Column != protocol.ColumnDone {
		t.Errorf("after a restart: %+v", l)
	}
	// What was dropped only goes to clients that ask for it: one from before would take it for done.
	var other protocol.Todo
	dropped, why := protocol.TodoDropped, "用不上"
	if code := r.do("POST", "/v1/todos", protocol.TodoChange{Title: &why}, &other); code != 201 {
		t.Fatalf("add: %d", code)
	}
	if code := r.do("PATCH", "/v1/todos/"+other.ID, protocol.TodoChange{State: &dropped, Note: &why}, &other); code != 200 || other.Shows != protocol.ColumnDone {
		t.Fatalf("drop: %d %+v", code, other)
	}
	var all protocol.TodoList
	if code := r.do("GET", "/v1/todos?q=&ended=1", nil, &all); code != 200 || len(all.Todos) != 2 || len(board().Todos) != 1 {
		t.Errorf("what is over: %d %+v", code, all)
	}
}

// A boss brings something major up and says how it is to be done; the user agrees after a restart, and it begins with
// just that.
func TestBossAsksAndTheUserAgrees(t *testing.T) {
	r := newRiftd(t)
	r.addProject()
	var projects []protocol.Project
	r.do("GET", "/v1/projects", nil, &projects)
	if code := r.do("PUT", "/v1/categories/work", protocol.CategoryChange{Projects: &[]string{projects[0].Path}}, nil); code != 200 {
		t.Fatalf("put it into work: %d", code)
	}
	var boss protocol.Task
	if code := r.do("POST", "/v1/categories/work/boss", protocol.StartBossRequest{}, &boss); code != 200 {
		t.Fatalf("start the boss: %d", code)
	}
	r.say(boss.ID, `[[rift add_todo {"title":"删掉旧数据","text":"老用户看不到以前的记录","major":"收不回来","project":"proj"}]]`)
	r.answered(boss.ID, 1)
	board := func() (x protocol.Todo) {
		t.Helper()
		var list protocol.TodoList
		if code := r.do("GET", "/v1/todos", nil, &list); code != 200 || len(list.Todos) != 1 {
			t.Fatalf("board: %d %+v", code, list)
		}
		return list.Todos[0]
	}
	x := board()
	if x.Ask == nil || x.Ask.TaskID != boss.ID {
		t.Fatalf("%+v", x)
	}
	r.say(boss.ID, `[[rift start_task {"text":"先备份再删","todo_id":"`+x.ID+`"}]]`)
	if out := lastOf(r.answered(boss.ID, 2), protocol.EventToolResult); out.IsError || !strings.Contains(out.Text, "还没有派出") {
		t.Fatalf("%+v", out)
	}
	r.kill()
	r.start()
	x = board()
	if x.Ask == nil || x.Ask.Start == nil || x.Wait != protocol.WaitMajor {
		t.Fatalf("after a restart: %+v", x)
	}
	yes := true
	change := protocol.TodoChange{Version: x.Version, Approved: &yes}
	if code := r.do("PATCH", "/v1/todos/"+x.ID, change, nil); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	if code := r.do("PATCH", "/v1/todos/"+x.ID, change, nil); code != 400 {
		t.Errorf("approved twice: %d", code)
	}
	eventually(t, "it begins", func() bool { return board().TaskID != "" })
	first := r.events(board().TaskID)[0]
	if !strings.Contains(first.Text, "先备份再删") {
		t.Errorf("told %q", first.Text)
	}
	eventually(t, "the conversation says so", func() bool {
		n := lastOf(r.events(boss.ID), protocol.EventNotice)
		return len(n.From) == 1 && n.From[0].Answer != nil && n.From[0].Answer.TaskID == board().TaskID
	})
}
