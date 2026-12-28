package integration

import (
	"os"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

// A riftd that is gone at once, as when the computer loses power, comes back with what it was at waiting to go on.
func TestTasksGoOnAfterRiftdWasGone(t *testing.T) {
	r := newRiftd(t)
	dir := filepath.Join(r.home(), "proj")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: dir}, nil); code != 200 {
		t.Fatalf("add project = %d", code)
	}
	create := func(prompt, id string) protocol.Task {
		var task protocol.Task
		if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode, Prompt: prompt, PermissionMode: protocol.PermissionAuto, ClientMsgID: id}, &task); code != 200 {
			t.Fatalf("create = %d", code)
		}
		return task
	}
	done := create("记住 42", "c1")
	r.wait(done.ID, protocol.TaskIdle)
	waits := create("[[bash make deploy]]", "c2")
	r.wait(waits.ID, protocol.TaskWaiting)
	// The fake agent keeps a conversation once a turn is over.
	ran := create("记住 43", "c3")
	r.wait(ran.ID, protocol.TaskIdle)
	if code := r.do("POST", "/v1/tasks/"+ran.ID+"/messages", protocol.SendMessageRequest{Text: "[[slow 60000]]", ClientMsgID: "m1"}, nil); code != 202 {
		t.Fatalf("send = %d", code)
	}
	r.wait(ran.ID, protocol.TaskRunning)

	r.kill()
	r.start()

	got := r.wait(ran.ID, protocol.TaskInterrupted)
	if got.CutOff == nil || got.CutOff.Cause != protocol.CutRestart {
		t.Fatalf("it ran: %+v", got)
	}
	if got := r.wait(waits.ID, protocol.TaskInterrupted); got.CutOff != nil || got.LastError == "" {
		t.Fatalf("it waited for the user: %+v", got)
	}
	if got := r.wait(done.ID, protocol.TaskIdle); got.CutOff != nil {
		t.Fatalf("it was done: %+v", got)
	}

	var task protocol.Task
	path := "/v1/tasks/" + ran.ID + "/continue"
	req := protocol.ContinueTaskRequest{CutOffID: got.CutOff.ID}
	if code := r.do("POST", path+"/later", req, &task); code != 200 || task.CutOff == nil || !task.CutOff.Later {
		t.Fatalf("later: %d %+v", code, task)
	}
	if code := r.do("POST", path, protocol.ContinueTaskRequest{}, nil); code != 400 {
		t.Fatalf("without saying which: %d", code)
	}
	for range 2 {
		if code := r.do("POST", path, req, &task); code != 200 {
			t.Fatalf("go on: %d", code)
		}
	}
	if got := r.wait(ran.ID, protocol.TaskIdle); got.CutOff != nil || got.PermissionMode != protocol.PermissionAuto {
		t.Fatalf("after going on: %+v", got)
	}
	n := 0
	for _, ev := range r.events(ran.ID) {
		if ev.Resumed {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("went on %d times", n)
	}
}
