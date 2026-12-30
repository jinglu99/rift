package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"rift/internal/agenttools"
	"rift/internal/memory"
	"rift/internal/protocol"
)

func memoryEnv(t *testing.T) *env {
	t.Helper()
	e := setup(t)
	st, err := memory.Open(context.Background(), filepath.Join(e.opt.DataDir, "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e.opt.AgentTools = &AgentTools{Command: "/opt/rift/riftd", Socket: "/s/riftd.sock"}
	e.opt.Memory = &memory.Service{Store: st, Home: os.Getenv("HOME"), Self: func() string { return "d_a" }, Known: func() (map[string]string, error) { return nil, nil }}
	e.opt.Shared = func(uid string) ([]string, bool) { return []string{e.workdir}, uid == "u_alice" }
	e.opt.ChatRoot = filepath.Join(e.opt.DataDir, "chats")
	e.opt.WorktreeRoot = filepath.Join(e.opt.DataDir, "trees")
	e.m.Close()
	e.m = e.newManager(t)
	return e
}

func (e *env) startIn(t *testing.T, req protocol.CreateTaskRequest) string {
	t.Helper()
	msgN++
	req.Agent, req.PermissionMode, req.ClientMsgID = protocol.AgentClaudeCode, protocol.PermissionAsk, fmt.Sprint("mem", msgN)
	if req.Prompt == "" {
		req.Prompt = "你好"
	}
	task, err := e.m.Create(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	return task.ID
}

func (e *env) memory(t *testing.T, id string, req protocol.AgentMemoryRequest) (string, error) {
	t.Helper()
	return e.m.AgentMemory(context.Background(), tokenOf(t, e, id), req)
}

func (e *env) remember(t *testing.T, id, title string) {
	t.Helper()
	if _, err := e.memory(t, id, protocol.AgentMemoryRequest{Action: protocol.MemorySave, Scope: "project", Title: title, Body: title + "的正文"}); err != nil {
		t.Fatal(err)
	}
}

func (e *env) recalls(t *testing.T, id, title string) bool {
	t.Helper()
	text, err := e.memory(t, id, protocol.AgentMemoryRequest{Action: protocol.MemorySearch, Query: title})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(text, "] "+title)
}

func (e *env) project(t *testing.T, name, remote string) string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(e.workdir), name)
	gitRepo(t, dir)
	if remote != "" {
		setRemote(t, dir, remote)
	}
	if _, err := e.wd.Add(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func setRemote(t *testing.T, dir, remote string) {
	t.Helper()
	if _, err := git(context.Background(), dir, nil, "remote", "add", "origin", remote); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryBelongsToTheRepository(t *testing.T) {
	e := memoryEnv(t)
	first := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.project(t, "one", "https://user:pw@example.com/a/x.git")})
	clone := e.project(t, "two", "git@example.com:a/x.git")
	second := e.startIn(t, protocol.CreateTaskRequest{Workdir: clone})
	other := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.project(t, "three", "https://example.com/a/y.git")})
	plain := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir})
	tree := e.startIn(t, protocol.CreateTaskRequest{Workdir: clone, Worktree: &protocol.NewWorktree{Branch: "side", Base: "main"}})
	chat := e.startIn(t, protocol.CreateTaskRequest{Chat: true})

	names := map[string]string{first: "first", second: "clone", tree: "worktree", other: "other repository", plain: "plain folder", chat: "chat"}
	e.remember(t, first, "同一个仓库")
	e.remember(t, tree, "在工作树里记的")
	for id, want := range map[string]bool{first: true, second: true, tree: true, other: false, plain: false, chat: false} {
		for _, title := range []string{"同一个仓库", "在工作树里记的"} {
			if got := e.recalls(t, id, title); got != want {
				t.Errorf("%s sees %q: %v, want %v", names[id], title, got, want)
			}
		}
	}
}

func TestWorktreeRemembersWithItsProject(t *testing.T) {
	e := memoryEnv(t)
	dir := e.project(t, "no-address", "")
	tree := e.startIn(t, protocol.CreateTaskRequest{Workdir: dir, Worktree: &protocol.NewWorktree{Branch: "side", Base: "main"}})
	e.remember(t, tree, "在工作树里记的")
	if !e.recalls(t, e.startIn(t, protocol.CreateTaskRequest{Workdir: dir}), "在工作树里记的") {
		t.Error("what a worktree's task remembered stayed with the worktree")
	}
}

func TestSubfolderRemembersWithItsProject(t *testing.T) {
	e := memoryEnv(t)
	sub := filepath.Join(e.workdir, "pkg")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	e.remember(t, e.startIn(t, protocol.CreateTaskRequest{Workdir: sub}), "在子文件夹里记的")
	if !e.recalls(t, e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir}), "在子文件夹里记的") {
		t.Error("a task in a subfolder keeps its memories from the project")
	}
}

func TestFolderGainsARepo(t *testing.T) {
	e := memoryEnv(t)
	dir := e.project(t, "young", "")
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: dir})
	e.remember(t, id, "早先记的")
	setRemote(t, dir, "https://example.com/a/young.git")
	if !e.recalls(t, id, "早先记的") {
		t.Error("the project lost what it remembered when it got an address")
	}
	clone := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.project(t, "young2", "https://example.com/a/young.git")})
	if e.recalls(t, clone, "早先记的") {
		t.Error("what the folder remembered goes to other devices with the repository, and nobody asked the user")
	}
	if err := e.m.JoinMemoryScope(context.Background(), memory.FolderScope(dir)); err != nil {
		t.Fatal(err)
	}
	if !e.recalls(t, clone, "早先记的") || !e.recalls(t, id, "早先记的") {
		t.Error("what the folder remembered did not become the repository's")
	}
}

func TestMemoryIsForTheOwnersOwnTasks(t *testing.T) {
	e := memoryEnv(t)
	ask := protocol.AgentMemoryRequest{Action: protocol.MemorySearch}
	for _, token := range []string{"", "nonsense"} {
		if _, err := e.m.AgentMemory(context.Background(), token, ask); !errors.Is(err, ErrAgentToken) {
			t.Errorf("token %q: %v", token, err)
		}
	}
	task, err := e.m.CreateAs(context.Background(), Creator{UserID: "u_alice", Name: "Alice"}, protocol.CreateTaskRequest{Workdir: e.workdir,
		Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk, Prompt: "你好", ClientMsgID: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.memory(t, task.ID, ask); !errors.Is(err, ErrAgentToken) {
		t.Errorf("a guest's task: %v", err)
	}
	if args := toolArgs(t, e, task.ID); !strings.Contains(args, "--only "+agenttools.ToolName) || strings.Contains(args, "--memory") {
		t.Errorf("a guest's agent is started with %s", args)
	}
	if args := toolArgs(t, e, e.create(t, protocol.PermissionAsk, "你好").ID); !strings.Contains(args, "--memory") {
		t.Errorf("the owner's agent is started with %s", args)
	}
}

func toolArgs(t *testing.T, e *env, id string) string {
	t.Helper()
	tokenOf(t, e, id)
	var cfg struct {
		MCPServers map[string]struct{ Args []string } `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(e.opt.DataDir, "agent-tools", id+".json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	return strings.Join(cfg.MCPServers[agenttools.ServerName].Args, " ")
}

// told is what the agent process started last was given to read about memories; "" when nothing.
func told(t *testing.T) string {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(os.Getenv("HOME"), ".fakeclaude", "argv.log"))), "\n")
	_, after, ok := strings.Cut(lines[len(lines)-1], "--append-system-prompt-file ")
	if !ok {
		return ""
	}
	path, _, _ := strings.Cut(after, " ")
	return readFile(t, path)
}

func TestAgentsStartKnowingWhatThereIs(t *testing.T) {
	e := memoryEnv(t)
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir})
	if s := told(t); !strings.Contains(s, "# Rift 记忆") || strings.Contains(s, "头一条") {
		t.Fatalf("told %q", s)
	}
	e.remember(t, id, "头一条")
	e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir})
	if s := told(t); !strings.Contains(s, "头一条") {
		t.Errorf("a new task is told %q", s)
	}
	// riftd ends, and starts again: the task goes on with what there is then.
	briefs := func() int {
		left, _ := filepath.Glob(filepath.Join(e.opt.DataDir, "agent-tools", "*.md"))
		return len(left)
	}
	e.remember(t, id, "第二条")
	e.m.Close()
	if n := briefs(); n != 0 {
		t.Errorf("%d files with titles are left behind", n)
	}
	writeFile(t, filepath.Join(e.opt.DataDir, "agent-tools", id+".memory-1.md"), "riftd 被杀掉时留下的")
	e.m = e.newManager(t)
	if n := briefs(); n != 0 {
		t.Errorf("%d files with titles survive a restart", n)
	}
	e.send(t, id, "继续")
	e.wait(t, id, protocol.TaskIdle)
	if s := told(t); !strings.Contains(s, "第二条") {
		t.Errorf("a resumed task is told %q", s)
	}
}

func TestMemorySwitchedOff(t *testing.T) {
	e := memoryEnv(t)
	e.opt.MemoryOn = func() bool { return false }
	e.m.Close()
	e.m = e.newManager(t)
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir})
	if s := told(t); s != "" || strings.Contains(toolArgs(t, e, id), "--memory") {
		t.Errorf("told %q, tools %s", s, toolArgs(t, e, id))
	}
	if _, err := e.memory(t, id, protocol.AgentMemoryRequest{Action: protocol.MemorySearch}); !errors.Is(err, ErrAgentToken) {
		t.Errorf("its agent still remembers: %v", err)
	}
}

func TestClaudesOwnMemoriesComeFirst(t *testing.T) {
	e := memoryEnv(t)
	home := os.Getenv("HOME")
	ctx := context.Background()
	repo := e.project(t, "old", "https://example.com/a/old.git")
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wd.Add(sub); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(repo)
	own := filepath.Join(home, ".claude", "projects", regexp.MustCompile("[^a-zA-Z0-9]").ReplaceAllString(real, "-"), "memory")
	if err := os.MkdirAll(own, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(own, "a.md"), "---\nname: 以前记的\n---\n\n以前的正文")

	notices := func(id string) int { return len(find(e.events(t, id), protocol.EventLegacyMemory)) }
	first := e.startIn(t, protocol.CreateTaskRequest{Workdir: repo})
	if s := told(t); s != "" || notices(first) != 1 {
		t.Errorf("told %q, %d notices; want Claude's own memory and one notice", s, notices(first))
	}
	for _, req := range []protocol.CreateTaskRequest{{Workdir: sub}, {Workdir: repo, Worktree: &protocol.NewWorktree{Branch: "side", Base: "main"}}} {
		if id := e.startIn(t, req); told(t) != "" || notices(id) != 1 {
			t.Errorf("%+v does not go on with Claude's own memory", req)
		}
	}
	for _, req := range []protocol.CreateTaskRequest{{Workdir: e.workdir}, {Chat: true}} {
		if id := e.startIn(t, req); told(t) == "" || notices(id) != 0 {
			t.Errorf("%+v is held up by another project's", req)
		}
	}

	list, err := e.m.LegacyMemories(ctx)
	if err != nil || len(list) != 2 || list[0].Done || list[0].Memories[0].Title != "以前记的" || list[0].Name == "" {
		t.Fatalf("legacy %+v, %v", list, err)
	}
	if _, err := e.m.ImportMemories(ctx, protocol.ImportMemoriesRequest{Path: "/etc", Files: []string{"a.md"}}); err == nil {
		t.Error("imported for a folder that is no project")
	}
	if resp, err := e.m.ImportMemories(ctx, protocol.ImportMemoriesRequest{Path: repo, Files: []string{"a.md"}}); err != nil || resp.Imported != 1 {
		t.Fatalf("import %+v, %v", resp, err)
	}
	e.m.Close()
	e.m = e.newManager(t)
	e.send(t, first, "继续")
	e.wait(t, first, protocol.TaskIdle)
	if s := told(t); !strings.Contains(s, "以前记的") || notices(first) != 1 {
		t.Errorf("after the import told %q, %d notices", s, notices(first))
	}
}

func TestConversationKeepsNoMemoryText(t *testing.T) {
	e := memoryEnv(t)
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir,
		Prompt: `[[rift save_memory {"scope":"project","title":"标题甲","summary":"摘要甲","body":"正文甲"}]]`})
	calls := find(e.events(t, id), protocol.EventToolCall)
	if len(calls) != 1 || calls[0].Input["scope"] != "project" {
		t.Fatalf("calls %+v", calls)
	}
	if len(find(e.events(t, id), protocol.EventPermissionResolved)) != len(find(e.events(t, id), protocol.EventPermissionRequest)) {
		t.Error("remembering waits for an approval")
	}
	e.remember(t, id, "标题乙")
	noted := find(e.events(t, id), protocol.EventMemory)
	if len(noted) != 1 || noted[0].Memory.Title != "标题乙" || noted[0].Memory.Change != protocol.MemoryCreated || noted[0].Memory.ID == "" {
		t.Errorf("noted %+v", noted)
	}
	all, _ := json.Marshal(e.events(t, id)[1:]) // the first is the message that told the fake agent what to write
	for _, text := range []string{"标题甲", "摘要甲", "正文甲", "标题乙的正文"} {
		if strings.Contains(string(all), text) {
			t.Errorf("the events hold %q", text)
		}
	}
}

func TestMemoryResultsAreNotKept(t *testing.T) {
	for in, want := range map[string]string{
		"标题：甲\n正文": memoryElsewhere,
		"":         memoryElsewhere,
	} {
		if got := shownResult(in, false); got != want {
			t.Errorf("%q kept as %q", in, got)
		}
	}
	if got := shownResult("没有保存：已经改过\n标题：甲\n正文", true); got != "没有保存：已经改过" {
		t.Errorf("a refusal is kept as %q", got)
	}
}

func TestUndoIsNotedInItsConversation(t *testing.T) {
	e := memoryEnv(t)
	ctx := context.Background()
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir})
	e.remember(t, id, "记错了")
	made := find(e.events(t, id), protocol.EventMemory)[0].Memory
	req := protocol.MemoryVersionRequest{Version: made.Version, TaskID: id}
	if err := e.m.UndoMemory(ctx, made.ID, req); err != nil {
		t.Fatal(err)
	}
	if e.recalls(t, id, "记错了") {
		t.Error("it is still remembered")
	}
	noted := find(e.events(t, id), protocol.EventMemory)
	if len(noted) != 2 || noted[1].Memory.Change != protocol.MemoryUndone || noted[1].Memory.ID != made.ID || noted[1].Memory.Version != made.Version {
		t.Errorf("noted %+v", noted)
	}
	if err := e.m.UndoMemory(ctx, made.ID, req); err == nil || len(find(e.events(t, id), protocol.EventMemory)) != 2 {
		t.Errorf("twice: %v", err)
	}
	// A conversation that is gone does not keep the change from being taken back.
	e.remember(t, id, "又记错了")
	made = find(e.events(t, id), protocol.EventMemory)[2].Memory
	if err := e.m.UndoMemory(ctx, made.ID, protocol.MemoryVersionRequest{Version: made.Version, TaskID: "t_gone"}); err != nil {
		t.Error(err)
	}
}

// unreadable cannot say what there is.
type unreadable struct{ Memory }

func (unreadable) Brief(context.Context, memory.Reach, string) (string, error) {
	return "", errors.New("disk")
}

func TestStartingWithoutMemoriesIsSaid(t *testing.T) {
	e := memoryEnv(t)
	e.opt.Memory = unreadable{e.opt.Memory}
	e.m.Close()
	e.m = e.newManager(t)
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: e.workdir})
	if said := find(e.events(t, id), protocol.EventNotice); len(said) != 1 || !strings.Contains(said[0].Text, "没有加载记忆") {
		t.Errorf("notices %+v", said)
	}
}

// waiting is a repository whose memories other devices share, so a folder's own wait for the user.
type waiting struct{ Memory }

func (waiting) Adopt(context.Context, string, string) error { return nil }

func TestFolderMemoriesAreOfferedToTheProject(t *testing.T) {
	e := memoryEnv(t)
	ctx := context.Background()
	dir := e.project(t, "young", "")
	id := e.startIn(t, protocol.CreateTaskRequest{Workdir: dir})
	e.remember(t, id, "早先记的")
	setRemote(t, dir, "https://example.com/a/young.git")
	e.opt.Memory = waiting{e.opt.Memory}
	e.m.Close()
	e.m = e.newManager(t)
	list, err := e.m.MemoryScopes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var folder protocol.MemoryScopeView
	for _, v := range list {
		if v.JoinScope != "" {
			folder = v
		}
	}
	if folder.Name != "young" || folder.Count != 1 || folder.JoinScope != "repo:example.com/a/young#" {
		t.Fatalf("offered %+v in %+v", folder, list)
	}
	if err := e.m.JoinMemoryScope(ctx, "dir:/etc"); err == nil {
		t.Error("joined a folder that is no project")
	}
	if err := e.m.JoinMemoryScope(ctx, folder.Scope); err != nil {
		t.Fatal(err)
	}
	e.send(t, id, "继续")
	e.wait(t, id, protocol.TaskIdle)
	if !e.recalls(t, id, "早先记的") {
		t.Error("the project does not have it afterwards")
	}
}
