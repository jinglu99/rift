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

func TestChatFolderNamesThatAreTaken(t *testing.T) {
	e, root := chatEnv(t)
	base := e.m.now().Format("2006-01-02") + "-abcdef01"
	// Two chats started today whose task IDs begin with the same characters.
	first, err := e.m.makeChatDir("t_abcdef0111111111")
	if err != nil || first != filepath.Join(root, base) {
		t.Fatalf("first folder %q %v", first, err)
	}
	second, err := e.m.makeChatDir("t_abcdef0122222222")
	if err != nil || second != filepath.Join(root, base+"-2") {
		t.Fatalf("second folder %q %v", second, err)
	}
	// A name that stays taken is given up rather than tried forever.
	for n := 3; n <= 100; n++ {
		if err := os.Mkdir(filepath.Join(root, fmt.Sprintf("%s-%d", base, n)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var fe *ChatFolderError
	if _, err := e.m.makeChatDir("t_abcdef0133333333"); !errors.As(err, &fe) {
		t.Fatalf("every name taken: %v", err)
	}
	if got := entries(t, root); len(got) != 100 {
		t.Fatalf("%d folders, want 100", len(got))
	}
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

func TestChatFolderPolicy(t *testing.T) {
	cases := []struct {
		name string
		chat bool
		mode protocol.PermissionMode
		path func(e *env, chatDir string) string
		want protocol.Decision
	}{
		{"chat reads its own folder in auto", true, protocol.PermissionAuto, func(_ *env, d string) string { return d + "/a.go" }, protocol.DecisionAllow},
		{"chat reads outside the allowlist by its mode", true, protocol.PermissionAll, func(*env, string) string { return "/etc/hosts" }, protocol.DecisionAllow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := chatEnv(t)
			other := e.createChat(t, "hi")
			e.wait(t, other.ID, protocol.TaskIdle)
			var task protocol.Task
			if tc.chat {
				req := chatReq("x")
				req.PermissionMode = tc.mode
				var err error
				if task, err = e.m.Create(context.Background(), req); err != nil {
					t.Fatal(err)
				}
				e.wait(t, task.ID, protocol.TaskIdle)
				e.send(t, task.ID, "[[read "+tc.path(e, task.Workdir)+"]]")
			} else {
				task = e.create(t, tc.mode, "[[read "+tc.path(e, other.Workdir)+"]]")
			}
			e.wait(t, task.ID, protocol.TaskIdle)
			res := find(e.events(t, task.ID), protocol.EventPermissionResolved)
			if len(res) != 1 || res[0].Decision != tc.want || res[0].Reason != protocol.ResolvedByPolicy {
				t.Fatalf("resolved %+v", res)
			}
		})
	}
}

// The owner's chat has no allowlist: writes anywhere go by the permission mode alone (decision 0115).
func TestChatWritesOutsideTheAllowlist(t *testing.T) {
	e, _ := chatEnv(t)
	chat := e.createChat(t, "hi")
	e.wait(t, chat.ID, protocol.TaskIdle)
	project := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, project.ID, protocol.TaskIdle)
	outside := filepath.Join(t.TempDir(), "notes.md")
	for _, c := range []struct {
		id   string
		want bool
	}{{chat.ID, true}, {project.ID, false}} {
		tk, err := e.m.get(c.id)
		if err != nil {
			t.Fatal(err)
		}
		tk.mu.Lock()
		got := e.m.toolAllows(tk, "Write", outside)
		tk.mu.Unlock()
		if got != c.want {
			t.Errorf("task %s writing %s: allowed = %v, want %v", c.id, outside, got, c.want)
		}
	}
	// An agent borrowed from another device keeps the old fence: someone else's agent asks for these paths.
	tk, err := e.m.get(chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	tk.mu.Lock()
	tk.t.AgentDeviceID = "d_lender"
	got := e.m.toolAllows(tk, "Write", outside)
	tk.mu.Unlock()
	if got {
		t.Error("a chat on a borrowed agent writes outside its folder")
	}
}

func TestChatFolderIsItsProject(t *testing.T) {
	e, _ := chatEnv(t)
	ctx := context.Background()
	// The owner made the whole home folder a project with a script: a chat still belongs to none.
	home := filepath.Dir(e.workdir)
	if _, err := e.wd.Add(home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", "/bin/sh")
	if _, err := e.wd.UpdateProject(home, "", "echo ran >> "+filepath.Join(home, "ran")); err != nil {
		t.Fatal(err)
	}
	task := e.createChat(t, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := find(e.events(t, task.ID), protocol.EventInitScriptStart); len(got) != 0 {
		t.Fatalf("chat ran an init script: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(home, "ran")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("init script ran: %v", err)
	}
	projects, err := e.m.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if p.LastUsedAt != "" {
			t.Fatalf("chat counted as using project %+v", p)
		}
	}

	if err := os.WriteFile(filepath.Join(task.Workdir, "out.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := e.m.ListFiles(ctx, task.ID, "")
	if err != nil || len(list.Entries) != 1 || list.Entries[0].Name != "out.txt" {
		t.Fatalf("files = %+v %v", list, err)
	}
	if dir, err := e.m.TerminalDir(ctx, task.ID); err != nil || dir != task.Workdir {
		t.Fatalf("terminal dir = %q %v", dir, err)
	}
	if err := os.RemoveAll(task.Workdir); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.ListFiles(ctx, task.ID, ""); !errors.Is(err, ErrChatFolderGone) {
		t.Fatalf("files of a deleted folder: %v", err)
	}
	if _, err := e.m.TerminalDir(ctx, task.ID); !errors.Is(err, ErrChatFolderGone) {
		t.Fatalf("terminal of a deleted folder: %v", err)
	}
}

func TestChatFolderRecreated(t *testing.T) {
	e, _ := chatEnv(t)
	task := e.createChat(t, "记住这句")
	e.wait(t, task.ID, protocol.TaskIdle)
	if err := os.RemoveAll(task.Workdir); err != nil {
		t.Fatal(err)
	}
	// A restarted riftd has no process for the chat, so the next message starts one with --resume.
	e.m.Close()
	e.m = e.newManager(t)
	e.send(t, task.ID, "[[pwd]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.wantCwd(t, task.ID, task.Workdir)
	e.send(t, task.ID, "[[recall]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := e.lastReply(t, task.ID); got != "上一条：[[pwd]]" {
		t.Fatalf("not resumed: %q", got)
	}
}

func (e *env) archiveChat(t *testing.T, id string) protocol.Task {
	t.Helper()
	task, err := e.m.SetArchived(context.Background(), id, true, true)
	if err != nil || !task.Archived {
		t.Fatalf("archive: %+v %v", task, err)
	}
	return task
}

func TestArchiveChatNeedsConfirming(t *testing.T) {
	e, _ := chatEnv(t)
	task := e.createChat(t, "[[pwd]]")
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.m.SetArchived(context.Background(), task.ID, true, false); !errors.Is(err, ErrChatArchiveOld) {
		t.Fatalf("archive without confirming: %v", err)
	}
	if _, err := os.Stat(task.Workdir); err != nil {
		t.Fatalf("folder after refused archive: %v", err)
	}
	if got, _ := e.m.Task(context.Background(), task.ID); got.Archived {
		t.Fatal("chat archived without confirming")
	}
}

func TestArchiveChatDeletesFolder(t *testing.T) {
	e, root := chatEnv(t)
	task := e.createChat(t, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	if err := os.WriteFile(filepath.Join(task.Workdir, "out.txt"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(task.Workdir, "link")); err != nil {
		t.Fatal(err)
	}
	e.archiveChat(t, task.ID)
	if got := entries(t, root); len(got) != 0 {
		t.Fatalf("chat folder left behind: %v", got)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("a link inside the folder took its target along: %v", err)
	}
	// The process kept alive for IdleTimeout is gone too.
	it, _ := e.m.get(task.ID)
	deadline := time.Now().Add(5 * time.Second)
	for {
		it.mu.Lock()
		gone := it.sess == nil
		it.mu.Unlock()
		if gone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("agent process still running after archive")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got, _ := e.m.Task(context.Background(), task.ID); got.Status != protocol.TaskIdle || !got.Archived {
		t.Fatalf("after archive: %+v", got)
	}
}

func TestArchiveChatBusyKeepsFolder(t *testing.T) {
	e, _ := chatEnv(t)
	task := e.createChat(t, "[[bash ls]]")
	e.wait(t, task.ID, protocol.TaskWaiting)
	if _, err := e.m.SetArchived(context.Background(), task.ID, true, true); !errors.Is(err, ErrArchiveWaiting) {
		t.Fatalf("archive waiting chat: %v", err)
	}
	if _, err := os.Stat(task.Workdir); err != nil {
		t.Fatalf("folder of a busy chat: %v", err)
	}
}

func TestArchiveChatOnlyDeletesItsOwnFolder(t *testing.T) {
	e, root := chatEnv(t)
	task := e.createChat(t, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	nested := filepath.Join(task.Workdir, "sub")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{e.workdir, root, nested, filepath.Join(root, "..", "对话", filepath.Base(task.Workdir), "sub")} {
		keep := filepath.Join(dir, "keep.txt")
		if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
		e.m.removeChatDir(task.ID, dir)
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("removeChatDir(%s) deleted it: %v", dir, err)
		}
	}

	// The folder swapped for a link: archiving removes the link, not what it points to.
	other := t.TempDir()
	keep := filepath.Join(other, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(task.Workdir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, task.Workdir); err != nil {
		t.Fatal(err)
	}
	e.archiveChat(t, task.ID)
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("followed the link: %v", err)
	}
	if _, err := os.Lstat(task.Workdir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("link left behind: %v", err)
	}
}

func TestArchivedChatIsReadOnly(t *testing.T) {
	e, _ := chatEnv(t)
	ctx := context.Background()
	task := e.createChat(t, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	e.archiveChat(t, task.ID)

	for _, mode := range []protocol.SendMode{"", protocol.SendSteer, protocol.SendQueue} {
		msgN++
		if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "再来", ClientMsgID: fmt.Sprint("m", msgN), Mode: mode}); !errors.Is(err, ErrChatArchived) {
			t.Fatalf("send %q: %v", mode, err)
		}
	}
	if _, err := e.m.SetArchived(ctx, task.ID, false, false); !errors.Is(err, ErrChatArchived) {
		t.Fatalf("unarchive: %v", err)
	}
	if err := e.m.ResumeQueue(ctx, task.ID); !errors.Is(err, ErrChatArchived) {
		t.Fatalf("resume queue: %v", err)
	}
	if err := e.m.SteerQueued(ctx, task.ID, "q_x"); !errors.Is(err, ErrChatArchived) {
		t.Fatalf("steer queued: %v", err)
	}
	if err := e.m.RetryInitScript(ctx, task.ID); !errors.Is(err, ErrChatArchived) {
		t.Fatalf("retry init: %v", err)
	}
	if _, err := os.Stat(task.Workdir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder came back: %v", err)
	}
	// Still read-only after a restart.
	e.m.Close()
	e.m = e.newManager(t)
	msgN++
	if _, err := e.m.Send(ctx, task.ID, protocol.SendMessageRequest{Text: "再来", ClientMsgID: fmt.Sprint("m", msgN)}); !errors.Is(err, ErrChatArchived) {
		t.Fatalf("send after restart: %v", err)
	}

	proj := e.create(t, protocol.PermissionAsk, "hi")
	e.wait(t, proj.ID, protocol.TaskIdle)
	if _, err := e.m.SetArchived(ctx, proj.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if got, err := e.m.SetArchived(ctx, proj.ID, false, false); err != nil || got.Archived {
		t.Fatalf("project task unarchive: %+v %v", got, err)
	}
}

func TestArchiveWorkdirSkipsChats(t *testing.T) {
	e, _ := chatEnv(t)
	task := e.createChat(t, "hi")
	e.wait(t, task.ID, protocol.TaskIdle)
	ids, err := e.m.ArchiveWorkdir(context.Background(), task.Workdir)
	if err != nil || len(ids) != 0 {
		t.Fatalf("batch archive took a chat: %v %v", ids, err)
	}
	if _, err := os.Stat(task.Workdir); err != nil {
		t.Fatal(err)
	}
}

// A chat folder set in the settings takes over for new chats; chats made before stay and still archive cleanly.
func TestChatRootFromSettings(t *testing.T) {
	e, root := chatEnv(t)
	before := e.createChat(t, "hi")
	e.wait(t, before.ID, protocol.TaskIdle)
	if filepath.Dir(before.Workdir) != root {
		t.Fatalf("default chat folder %s, want under %s", before.Workdir, root)
	}

	moved := filepath.Join(t.TempDir(), "my chats")
	if err := os.Mkdir(moved, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.opt.Workdirs.SetChatRoot(moved); err != nil {
		t.Fatal(err)
	}
	after := e.createChat(t, "[[pwd]]")
	e.wait(t, after.ID, protocol.TaskIdle)
	if filepath.Dir(after.Workdir) != moved {
		t.Fatalf("chat folder %s, want under %s", after.Workdir, moved)
	}
	e.wantCwd(t, after.ID, after.Workdir)

	for _, task := range []protocol.Task{before, after} {
		e.archiveChat(t, task.ID)
		if _, err := os.Stat(task.Workdir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("archived chat folder %s left behind: %v", task.Workdir, err)
		}
	}

	if err := e.opt.Workdirs.SetChatRoot(""); err != nil {
		t.Fatal(err)
	}
	back := e.createChat(t, "hi")
	if filepath.Dir(back.Workdir) != root {
		t.Fatalf("chat folder after reset %s, want under %s", back.Workdir, root)
	}
}

// Archiving deletes only a folder named for that very task, wherever it is.
func TestRemoveChatDirChecksTheName(t *testing.T) {
	e, _ := chatEnv(t)
	base := t.TempDir()
	id := "t_abcdef0111111111"
	cases := []struct {
		name    string
		deleted bool
	}{
		{"2026-12-16-abcdef01", true},
		{"2026-12-16-abcdef01-3", true},
		{"2026-12-16-abcdef02", false},
		{"2026-12-16-abcdef01-x", false},
		{"abcdef01", false},
		{"2026-12-16-abcdef01.bak", false},
	}
	for _, c := range cases {
		dir := filepath.Join(base, c.name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		e.m.removeChatDir(id, dir)
		_, err := os.Stat(dir)
		if gone := errors.Is(err, os.ErrNotExist); gone != c.deleted {
			t.Errorf("%s: deleted = %v, want %v", c.name, gone, c.deleted)
		}
	}
	// A path that only names the folder through "..": cleaned, it is the parent, which is kept.
	if err := os.Mkdir(filepath.Join(base, "2026-12-16-abcdef01"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.m.removeChatDir(id, filepath.Join(base, "2026-12-16-abcdef01", ".."))
	if _, err := os.Stat(base); err != nil {
		t.Fatalf("parent deleted: %v", err)
	}
}

// A chat folder inside a directory shared with someone stays the owner's: their tasks cannot read it,
// also after the chat root moves on or riftd restarts.
func TestSharedUserCannotReachChatFolders(t *testing.T) {
	e, share, _ := sharedEnv(t)
	e.m.Close()
	e.opt.ChatRoot = filepath.Join(filepath.Dir(e.workdir), "Rift", "chats")
	e.m = e.newManager(t)
	inShare := filepath.Join(share, "chats")
	if err := os.Mkdir(inShare, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.opt.Workdirs.SetChatRoot(inShare); err != nil {
		t.Fatal(err)
	}
	chat := e.createChat(t, "hi")
	e.wait(t, chat.ID, protocol.TaskIdle)
	secret := filepath.Join(chat.Workdir, "secret.md")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(share, "notes.md"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	try := func(when, path string, want protocol.Decision) {
		t.Helper()
		task, err := e.createAs(amy, share, protocol.PermissionAuto, "[[read "+path+"]]")
		if err != nil {
			t.Fatal(err)
		}
		e.wait(t, task.ID, protocol.TaskIdle)
		if res := find(e.events(t, task.ID), protocol.EventPermissionResolved); len(res) != 1 || res[0].Decision != want {
			t.Fatalf("%s: reading %s = %+v, want %s", when, path, res, want)
		}
	}
	try("chat root in the share", secret, protocol.DecisionDeny)
	try("chat root in the share", filepath.Join(inShare, "new.md"), protocol.DecisionDeny)
	try("chat root in the share", filepath.Join(share, "notes.md"), protocol.DecisionAllow)

	if err := e.opt.Workdirs.SetChatRoot(""); err != nil {
		t.Fatal(err)
	}
	try("chat root moved away", secret, protocol.DecisionDeny)
	e.m.Close()
	e.m = e.newManager(t)
	try("after a restart", secret, protocol.DecisionDeny)
}

// A new chat has no folder yet: its slash menu is read in the chat root, which is created if need be.
// A chat that has started reads its menu in its own folder, which is not a project (decision 0115).
func TestChatCommandsInItsFolder(t *testing.T) {
	e, _ := chatEnv(t)
	ctx := context.Background()
	chat := e.createChat(t, "hi")
	e.wait(t, chat.ID, protocol.TaskIdle)
	if got, err := e.m.Commands(ctx, protocol.AgentClaudeCode, chat.Workdir); err != nil || len(got) == 0 {
		t.Fatalf("%+v %v", got, err)
	}
	var ue *UserError
	if _, err := e.m.CommandsAs(ctx, Creator{UserID: "u_amy"}, protocol.AgentClaudeCode, chat.Workdir); !errors.As(err, &ue) {
		t.Fatalf("shared user reading a chat folder's menu: %v", err)
	}
}

func TestChatCommandsWithoutAFolder(t *testing.T) {
	e, root := chatEnv(t)
	ctx := context.Background()
	got, err := e.m.Commands(ctx, protocol.AgentClaudeCode, "")
	if err != nil || len(got) == 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
		t.Fatalf("chat root %v", err)
	}
	var ue *UserError
	if _, err := e.m.CommandsAs(ctx, Creator{UserID: "u_amy"}, protocol.AgentClaudeCode, ""); !errors.As(err, &ue) {
		t.Fatalf("shared user's chat menu: %v", err)
	}

	e.m.Close()
	e.opt.ChatRoot = ""
	e.m = e.newManager(t)
	if _, err := e.m.Commands(ctx, protocol.AgentClaudeCode, ""); !errors.As(err, &ue) {
		t.Fatalf("no chats on this device: %v", err)
	}
}
