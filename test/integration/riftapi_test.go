package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// runs starts a task in the mode that asks about nothing, whose agent runs cmd in a shell.
func (r *riftd) runs(dir, cmd string) protocol.Task {
	r.t.Helper()
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAll,
		Prompt: "[[run " + cmd + "]]", ClientMsgID: fmt.Sprint(time.Now().UnixNano())}, &task); code != 200 {
		r.t.Fatalf("create: %d", code)
	}
	return task
}

// addProject makes a folder riftd may work in.
func (r *riftd) addProject() string {
	r.t.Helper()
	dir := filepath.Join(r.home(), "proj")
	if err := os.Mkdir(dir, 0o700); err != nil {
		r.t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		r.t.Fatalf("add project: %d", code)
	}
	return dir
}

func (r *riftd) curl(method, path, body string) string {
	return fmt.Sprintf(`curl -s -w ' HTTP %%{http_code}' --unix-socket %s -X %s -d '%s' http://riftd%s`, r.socket, method, body, path)
}

// An agent's command reaches the same socket as the desktop app. It must not count as the user until the user says so.
func TestAgentNeedsLeaveToCallRiftd(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()

	victim := r.runs(dir, "true")
	r.wait(victim.ID, protocol.TaskIdle)
	rename := func(to string) string { return r.curl("PUT", "/v1/tasks/"+victim.ID+"/title", `{"title":"`+to+`"}`) }
	title := func() string {
		var got protocol.Task
		r.do("GET", "/v1/tasks/"+victim.ID, nil, &got)
		return got.Title
	}

	task := r.runs(dir, rename("改过了"))
	r.wait(task.ID, protocol.TaskWaiting)
	if title() == "改过了" {
		t.Fatal("renamed before the user answered")
	}
	ask := lastOf(r.events(task.ID), protocol.EventPermissionRequest)
	if ask.Tool != "rift_api" || ask.Auto || ask.Input["what"] != "修改任务" {
		t.Fatalf("asked %+v", ask)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+ask.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionDeny}, nil); code != 200 {
		t.Fatalf("deny: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if out := lastOf(r.events(task.ID), protocol.EventToolResult).Text; !strings.Contains(out, "HTTP 403") || title() == "改过了" {
		t.Fatalf("denied, but %q and the title is %q", out, title())
	}

	task = r.runs(dir, rename("改过了")+"; "+rename("又改了"))
	r.wait(task.ID, protocol.TaskWaiting)
	ask = lastOf(r.events(task.ID), protocol.EventPermissionRequest)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+ask.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysRiftAPI: true}, nil); code != 200 {
		t.Fatalf("allow: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if title() != "又改了" {
		t.Fatalf("allowed for the task, but the title is %q: %q", title(), lastOf(r.events(task.ID), protocol.EventToolResult).Text)
	}
}

// Approving is what the leave is about, so no leave covers it.
func TestAgentCannotApproveForTheUser(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	var waiting protocol.Task
	r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "[[bash ls]]", ClientMsgID: "w"}, &waiting)
	r.wait(waiting.ID, protocol.TaskWaiting)
	ask := lastOf(r.events(waiting.ID), protocol.EventPermissionRequest)

	task := r.runs(dir, r.curl("POST", "/v1/tasks/"+waiting.ID+"/permissions/"+ask.RequestID, `{"decision":"allow"}`))
	r.wait(task.ID, protocol.TaskIdle)
	if out := lastOf(r.events(task.ID), protocol.EventToolResult).Text; !strings.Contains(out, "HTTP 403") {
		t.Fatalf("got %q", out)
	}
	r.wait(waiting.ID, protocol.TaskWaiting)
}

// Nor may it say yes to something major on the board, whatever its commands are let do.
func TestAgentCannotAgreeToWhatIsMajor(t *testing.T) {
	r := newRiftd(t)
	dir := r.addProject()
	title, major := "删掉旧数据", "收不回来"
	var x protocol.Todo
	if code := r.do("POST", "/v1/todos", protocol.TodoChange{Title: &title, Major: &major, Project: &dir}, &x); code/100 != 2 {
		t.Fatalf("add: %d", code)
	}
	path := "/v1/todos/" + x.ID
	begin := fmt.Sprintf(`{"workdir":"%s","agent":"claude-code","permission_mode":"auto","prompt":"x","client_msg_id":"sly","Todo_ID":"%s"}`, dir, x.ID)
	calls := []string{
		r.curl("PATCH", path, fmt.Sprintf(`{"version":%d,"approved":true}`, x.Version)), r.curl("PATCH", path, `{"major":""}`),
		r.curl("POST", path+"/start", "{}"), r.curl("POST", "/v1/tasks", begin),
	}
	// Its commands may call riftd from now on.
	task := r.runs(dir, r.curl("GET", "/v1/todos", "")+"; "+strings.Join(calls, "; "))
	r.wait(task.ID, protocol.TaskWaiting)
	ask := lastOf(r.events(task.ID), protocol.EventPermissionRequest)
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/permissions/"+ask.RequestID, protocol.PermissionDecisionRequest{Decision: protocol.DecisionAllow, AlwaysRiftAPI: true}, nil); code != 200 {
		t.Fatalf("allow: %d", code)
	}
	r.wait(task.ID, protocol.TaskIdle)
	if out := lastOf(r.events(task.ID), protocol.EventToolResult).Text; strings.Count(out, "HTTP 403") != len(calls) {
		t.Errorf("got %q", out)
	}
	var list protocol.TodoList
	r.do("GET", "/v1/todos", nil, &list)
	if len(list.Todos) != 1 || list.Todos[0].Wait != protocol.WaitMajor || list.Todos[0].TaskID != "" {
		t.Errorf("%+v", list)
	}
}
