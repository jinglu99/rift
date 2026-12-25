package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func titled(t *testing.T, r *riftd, id, want string) protocol.Task {
	t.Helper()
	var got protocol.Task
	eventually(t, "the title "+want, func() bool {
		r.do("GET", "/v1/tasks/"+id, nil, &got)
		return got.Title == want
	})
	return got
}

func startTask(t *testing.T, r *riftd, kind protocol.AgentKind, prompt string) protocol.Task {
	t.Helper()
	workdir := filepath.Join(r.home(), "proj")
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("POST", "/v1/workdirs", protocol.WorkdirRequest{Path: workdir}, nil); code != 200 {
		t.Fatalf("add workdir: %d", code)
	}
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: workdir, Agent: kind,
		PermissionMode: protocol.PermissionAsk, Prompt: prompt, ClientMsgID: "title1"}, &task); code != 200 {
		t.Fatalf("create: %d", code)
	}
	return task
}

// A task is named after what it is about until its user names it; that name stays, also after riftd restarts.
func TestAutoTitle(t *testing.T) {
	r := prepareRiftd(t, buildRiftd(t, ""), nil)
	r.start()
	say := func(id, text, msg string) {
		t.Helper()
		if code := r.do("POST", "/v1/tasks/"+id+"/messages", protocol.SendMessageRequest{Text: text, ClientMsgID: msg}, nil); code != 200 && code != 202 {
			t.Fatalf("send %q: %d", text, code)
		}
		time.Sleep(50 * time.Millisecond)
		r.wait(id, protocol.TaskIdle)
	}
	task := startTask(t, r, protocol.AgentClaudeCode, "看下 [[title 登录页白屏]]")
	if task.Title != "看下 [[title 登录页白屏]]" {
		t.Fatalf("title at first = %q", task.Title)
	}
	titled(t, r, task.ID, "登录页白屏")
	r.wait(task.ID, protocol.TaskIdle)

	r.kill()
	r.start()
	titled(t, r, task.ID, "登录页白屏")
	say(task.ID, "第二轮", "title2")
	say(task.ID, "换个事 [[title 部署脚本]]", "title3")
	titled(t, r, task.ID, "部署脚本")

	var renamed protocol.Task
	if code := r.do("PUT", "/v1/tasks/"+task.ID+"/title", protocol.SetTitleRequest{Title: "我起的"}, &renamed); code != 200 {
		t.Fatalf("rename: %d", code)
	}
	for i := 4; i <= 13; i++ {
		say(task.ID, "再换 [[title 别的]]", "title-"+strings.Repeat("x", i))
	}
	time.Sleep(300 * time.Millisecond)
	titled(t, r, task.ID, "我起的")
}

func TestAutoTitleOfAgy(t *testing.T) {
	r := prepareRiftd(t, buildRiftd(t, ""), nil)
	agyDir := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", filepath.Join(agyDir, "agy"), "rift/test/fake-agents/fakeagy").CombinedOutput(); err != nil {
		t.Fatalf("build fakeagy: %v\n%s", err, out)
	}
	r.env[0] = "PATH=" + agyDir + ":" + strings.TrimPrefix(r.env[0], "PATH=")
	tok := filepath.Join(r.home(), ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if err := os.MkdirAll(filepath.Dir(tok), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tok, []byte(`{"token":"t"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.start()
	pushed := startTask(t, r, protocol.AgentAntigravity, "[[push 登录页白屏]]")
	titled(t, r, pushed.ID, "登录页白屏")
	r.wait(pushed.ID, protocol.TaskIdle)

	// Nothing pushed: it is asked for after the first turn.
	var asked protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Workdir: pushed.Workdir, Agent: protocol.AgentAntigravity,
		PermissionMode: protocol.PermissionAsk, Prompt: "看下 [[title 部署脚本]]", ClientMsgID: "title2"}, &asked); code != 200 {
		t.Fatalf("create: %d", code)
	}
	titled(t, r, asked.ID, "部署脚本")
}
