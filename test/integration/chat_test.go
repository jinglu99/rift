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
	root := filepath.Join(r.home(), "Rift", "chats")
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

	// A client that does not know chats archives without asking; the folder must survive that.
	var old protocol.ErrorResponse
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/archive", nil, &old); code != 409 || old.Error != "归档对话会删除它的文件夹，请先把 Rift 更新到最新版本" {
		t.Fatalf("archive without confirming: %d %+v", code, old)
	}
	if _, err := os.Stat(filepath.Join(task.Workdir, "out.txt")); err != nil {
		t.Fatalf("folder after refused archive: %v", err)
	}

	var archived protocol.Task
	if code := r.do("POST", "/v1/tasks/"+task.ID+"/archive", protocol.ArchiveTaskRequest{DeleteChatFolder: true}, &archived); code != 200 || !archived.Archived {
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

func TestChatRootSetting(t *testing.T) {
	r := newRiftd(t)
	var root protocol.ChatRoot
	if code := r.do("GET", "/v1/chat-root", nil, &root); code != 200 || !root.Default || root.Path != filepath.Join(r.home(), "Rift", "chats") {
		t.Fatalf("default chat root: %d %+v", code, root)
	}
	moved := filepath.Join(r.home(), "work", "chats")
	if err := os.MkdirAll(moved, 0o700); err != nil {
		t.Fatal(err)
	}
	if code := r.do("PUT", "/v1/chat-root", protocol.SetChatRootRequest{Path: moved}, &root); code != 200 || root.Path != moved || root.Default {
		t.Fatalf("set chat root: %d %+v", code, root)
	}

	// Kept across a restart, and used for the next chat.
	r.kill()
	r.start()
	var task protocol.Task
	if code := r.do("POST", "/v1/tasks", protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "c1"}, &task); code != 200 {
		t.Fatalf("create chat: %d %+v", code, task)
	}
	if filepath.Dir(task.Workdir) != moved {
		t.Fatalf("chat folder %q is not under %q", task.Workdir, moved)
	}
	var e protocol.ErrorResponse
	if code := r.do("PUT", "/v1/chat-root", protocol.SetChatRootRequest{Path: "relative"}, &e); code != 400 || e.Error == "" {
		t.Fatalf("relative chat root: %d %+v", code, e)
	}
}
