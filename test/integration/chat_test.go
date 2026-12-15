package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestChatTaskLifecycle(t *testing.T) {
	r := newRiftd(t)
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "[[pwd]]", ClientMsgID: "c1"}, &task); code != 200 || !task.Chat {
		t.Fatalf("create chat: %d %+v", code, task)
	}
	root := filepath.Join(r.home(), "Rift", "对话")
	if filepath.Dir(task.Workdir) != root {
		t.Fatalf("chat folder %q is not under %q", task.Workdir, root)
	}
	r.wait(task.ID, protocol.TaskIdle)
	cwd := strings.TrimPrefix(lastOf(r.events(task.ID), protocol.EventAssistantText).Text, "cwd: ")
	if real, _ := filepath.EvalSymlinks(task.Workdir); cwd != task.Workdir && cwd != real {
		t.Fatalf("agent ran in %q, want %q", cwd, task.Workdir)
	}
	if err := os.WriteFile(filepath.Join(task.Workdir, "out.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	var list protocol.DirListing
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/files", nil, &list); code != 200 || len(list.Entries) != 1 {
		t.Fatalf("files: %d %+v", code, list)
	}

	var archived protocol.Task
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/archive", nil, &archived); code != 200 || !archived.Archived {
		t.Fatalf("archive: %d %+v", code, archived)
	}
	if _, err := os.Stat(task.Workdir); !os.IsNotExist(err) {
		t.Fatalf("chat folder after archive: %v", err)
	}
	var e protocol.ErrorResponse
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/messages", protocol.SendMessageRequest{Text: "再来", ClientMsgID: "m1"}, &e); code != 409 || e.Error != "对话已归档，只能查看" {
		t.Fatalf("send to archived chat: %d %+v", code, e)
	}
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/unarchive", nil, nil); code != 409 {
		t.Fatalf("unarchive chat: %d", code)
	}
	if code := r.do("GET", "/v1/tasks/"+task.ID+"/files", nil, &e); code != 404 || e.Error != "对话文件夹已删除" {
		t.Fatalf("files of archived chat: %d %+v", code, e)
	}

	// Survives a restart as an archived, read-only chat.
	r.kill()
	r.start()
	var again protocol.Task
	if code := r.do("GET", "/v1/tasks/"+task.ID, nil, &again); code != 200 || !again.Chat || !again.Archived {
		t.Fatalf("after restart: %d %+v", code, again)
	}
}
