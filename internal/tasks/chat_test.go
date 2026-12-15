package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// chatEnv is setup with ChatRoot at ~/Rift/对话 inside the test home.
func chatEnv(t *testing.T) (*env, string) {
	t.Helper()
	e := setup(t)
	root := filepath.Join(filepath.Dir(e.workdir), "Rift", "对话")
	e.m.Close()
	e.opt.ChatRoot = root
	e.m = e.newManager(t)
	return e, root
}

func chatReq(prompt string) protocol.CreateTaskRequest {
	msgN++
	return protocol.CreateTaskRequest{Chat: true, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: prompt, ClientMsgID: fmt.Sprint("chat", msgN)}
}

func (e *env) createChat(t *testing.T, prompt string) protocol.Task {
	t.Helper()
	task, err := e.m.Create(context.Background(), chatReq(prompt))
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func (e *env) lastReply(t *testing.T, id string) string {
	t.Helper()
	text := ""
	for _, ev := range e.events(t, id) {
		if ev.Type == protocol.EventAssistantText {
			text = ev.Text
		}
	}
	return text
}

// wantCwd checks that the last [[pwd]] reply names dir.
func (e *env) wantCwd(t *testing.T, id, dir string) {
	t.Helper()
	got := strings.TrimPrefix(e.lastReply(t, id), "cwd: ")
	if realPath(t, got) != realPath(t, dir) {
		t.Fatalf("agent ran in %q, want %q", got, dir)
	}
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range list {
		names = append(names, d.Name())
	}
	return names
}

func TestCreateChat(t *testing.T) {
	e, root := chatEnv(t)
	task := e.createChat(t, "[[pwd]]")
	e.wait(t, task.ID, protocol.TaskIdle)

	if !task.Chat {
		t.Fatalf("task not marked as chat: %+v", task)
	}
	want := time.Now().Format("2006-01-02") + "-" + task.ID[2:10]
	if task.Workdir != filepath.Join(root, want) {
		t.Fatalf("workdir = %q, want %q", task.Workdir, filepath.Join(root, want))
	}
	fi, err := os.Stat(task.Workdir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("chat folder: %v %v", fi, err)
	}
	e.wantCwd(t, task.ID, task.Workdir)
	if stored, _ := e.newManager(t).Task(context.Background(), task.ID); !stored.Chat || stored.Workdir != task.Workdir {
		t.Fatalf("after restart: %+v", stored)
	}
}

func TestCreateChatRejected(t *testing.T) {
	e, root := chatEnv(t)
	ctx := context.Background()

	withDir := chatReq("hi")
	withDir.Workdir = e.workdir
	var ue *UserError
	if _, err := e.m.Create(ctx, withDir); !errors.As(err, &ue) || !strings.Contains(ue.Msg, "对话不需要选择项目") {
		t.Fatalf("chat with workdir: %v", err)
	}
	if _, err := e.m.CreateAs(ctx, Creator{UserID: "u_amy", Name: "Amy"}, chatReq("hi")); !errors.Is(err, ErrChatOwnerOnly) {
		t.Fatalf("shared user: %v", err)
	}
	if got := entries(t, root); len(got) != 0 {
		t.Fatalf("rejected chats left folders: %v", got)
	}
	if list, _ := e.m.Tasks(ctx); len(list) != 0 {
		t.Fatalf("rejected chats left tasks: %+v", list)
	}

	e.m.Close()
	e.opt.ChatRoot = ""
	e.m = e.newManager(t)
	if _, err := e.m.Create(ctx, chatReq("hi")); !errors.As(err, &ue) {
		t.Fatalf("no chat root: %v", err)
	}
}

func TestCreateChatFolderFails(t *testing.T) {
	e, root := chatEnv(t)
	ctx := context.Background()
	// A file where ~/Rift should be makes the folder impossible to create.
	rift := filepath.Dir(root)
	if err := os.WriteFile(rift, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := chatReq("hi")
	var fe *ChatFolderError
	if _, err := e.m.Create(ctx, req); !errors.As(err, &fe) || !strings.HasPrefix(err.Error(), "没能创建对话文件夹：") {
		t.Fatalf("blocked folder: %v", err)
	}
	if list, _ := e.m.Tasks(ctx); len(list) != 0 {
		t.Fatalf("failed chat left a task: %+v", list)
	}
	// The same request goes through once the obstacle is gone: its client_msg_id was released.
	if err := os.Remove(rift); err != nil {
		t.Fatal(err)
	}
	task, err := e.m.Create(ctx, req)
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
}

func TestCreateChatDuplicate(t *testing.T) {
	e, root := chatEnv(t)
	req := chatReq("hi")
	task, err := e.m.Create(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.m.Create(context.Background(), req); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate: %v", err)
	}
	if got := entries(t, root); len(got) != 1 {
		t.Fatalf("folders = %v, want one", got)
	}
}
