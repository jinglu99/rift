package tasks

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

// wantFolder compares what became of a folder; reason is the start of the reason given.
func wantFolder(t *testing.T, got *protocol.FolderOutcome, state protocol.FolderState, reason string) {
	t.Helper()
	switch {
	case state == "" && got != nil:
		t.Fatalf("folder %+v, want nothing said about it", got)
	case state == "":
	case got == nil || got.State != state || !strings.HasPrefix(got.Reason, reason) || (reason == "") != (got.Reason == ""):
		t.Fatalf("folder %+v, want %s %q", got, state, reason)
	}
}

func TestDeleteChat(t *testing.T) {
	e, root := chatEnv(t)
	chat := e.createChat(t, "hi")
	e.wait(t, chat.ID, protocol.TaskIdle)
	writeFile(t, filepath.Join(chat.Workdir, "out.txt"), "结果\n")
	wantFolder(t, e.delete(t, chat.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
	if left := entries(t, root); len(left) != 0 || len(e.keptDirs(t)) != 0 {
		t.Fatalf("left behind %v, kept in mind %v", left, e.keptDirs(t))
	}

	// An archived chat has no folder any more, so there is nothing to say about one.
	old := e.createChat(t, "hi")
	e.wait(t, old.ID, protocol.TaskIdle)
	e.archiveChat(t, old.ID)
	wantFolder(t, e.delete(t, old.ID, DeleteOptions{}).ChatFolder, "", "")
	if kept := e.keptDirs(t); len(kept) != 0 {
		t.Fatalf("kept in mind %v", kept)
	}
}

// A chat's forks share its folder: whichever of them goes last takes it along, in any order, also after a restart.
func TestDeleteChatsThatShareAFolder(t *testing.T) {
	const shared = "还有 1 个对话在用这个文件夹"
	for name, steps := range map[string]func(t *testing.T, e *env, src, fork protocol.Task){
		"delete the first, then the fork": func(t *testing.T, e *env, src, fork protocol.Task) {
			wantFolder(t, e.delete(t, src.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, shared)
			if got := e.ask(t, fork.ID, "继续"); got == "" {
				t.Fatal("the fork stopped working")
			}
			e.restart(t)
			wantFolder(t, e.delete(t, fork.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
		},
		"delete the first, archive the fork": func(t *testing.T, e *env, src, fork protocol.Task) {
			wantFolder(t, e.delete(t, src.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, shared)
			e.restart(t)
			e.archiveChat(t, fork.ID)
		},
		"archive the first, delete it, delete the fork": func(t *testing.T, e *env, src, fork protocol.Task) {
			e.archiveChat(t, src.ID)
			wantFolder(t, e.delete(t, src.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, shared)
			wantFolder(t, e.delete(t, fork.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
		},
		"archive the first, delete the fork": func(t *testing.T, e *env, src, fork protocol.Task) {
			e.archiveChat(t, src.ID)
			wantFolder(t, e.delete(t, fork.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
		},
		"delete the fork, then the first": func(t *testing.T, e *env, src, fork protocol.Task) {
			wantFolder(t, e.delete(t, fork.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, shared)
			wantFolder(t, e.delete(t, src.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := chatEnv(t)
			src := e.createChat(t, "一")
			e.wait(t, src.ID, protocol.TaskIdle)
			writeFile(t, filepath.Join(src.Workdir, "out.txt"), "结果\n")
			steps(t, e, src, e.fork(t, src.ID, e.turnEnds(t, src.ID)[0]))
			if exists(t, src.Workdir) {
				t.Fatal("the folder outlived the last chat using it")
			}
			if kept := e.keptDirs(t); len(kept) != 0 {
				t.Fatalf("a deleted folder is still kept in mind: %v", kept)
			}
		})
	}
}

// Only the folder riftd made goes, never what the user has since put in its place or made of it.
func TestDeleteChatKeepsWhatIsNotItsFolder(t *testing.T) {
	setUp := func(t *testing.T) (*env, protocol.Task) {
		e, _ := chatEnv(t)
		chat := e.createChat(t, "hi")
		e.wait(t, chat.ID, protocol.TaskIdle)
		writeFile(t, filepath.Join(chat.Workdir, "out.txt"), "结果\n")
		return e, chat
	}
	t.Run("a link in its place", func(t *testing.T) {
		e, chat := setUp(t)
		other := t.TempDir()
		writeFile(t, filepath.Join(other, "keep.txt"), "keep")
		if err := os.RemoveAll(chat.Workdir); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, chat.Workdir); err != nil {
			t.Fatal(err)
		}
		wantFolder(t, e.delete(t, chat.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
		if exists(t, chat.Workdir) || !exists(t, filepath.Join(other, "keep.txt")) {
			t.Fatal("want only the link gone")
		}
	})
	for name, sub := range map[string]string{"made a project": "", "holds a project": "app"} {
		t.Run(name, func(t *testing.T) {
			e, chat := setUp(t)
			project := filepath.Join(chat.Workdir, sub)
			if err := os.MkdirAll(project, 0o700); err != nil {
				t.Fatal(err)
			}
			if _, err := e.wd.Add(project); err != nil {
				t.Fatal(err)
			}
			wantFolder(t, e.delete(t, chat.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, "这个文件夹在你的项目列表里")
			if !exists(t, filepath.Join(chat.Workdir, "out.txt")) || !slices.Equal(e.keptDirs(t), []string{chat.Workdir}) {
				t.Fatalf("project files lost, or not kept in mind: %v", e.keptDirs(t))
			}
		})
	}
	// Another task works in the folder, which was a project for a while (decision 0129): its files must stay.
	for name, start := range map[string]func(t *testing.T, e *env, chat protocol.Task) protocol.Task{
		"a task works in it": func(t *testing.T, e *env, chat protocol.Task) protocol.Task {
			return e.taskIn(t, chat.Workdir, nil)
		},
		"a task works in a folder inside it": func(t *testing.T, e *env, chat protocol.Task) protocol.Task {
			sub := filepath.Join(chat.Workdir, "app")
			if err := os.Mkdir(sub, 0o700); err != nil {
				t.Fatal(err)
			}
			return e.taskIn(t, sub, nil)
		},
		"a worktree was made from it": func(t *testing.T, e *env, chat protocol.Task) protocol.Task {
			gitRepo(t, chat.Workdir)
			return e.taskIn(t, chat.Workdir, &protocol.NewWorktree{Branch: "rift/x"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			for _, archive := range []bool{false, true} {
				e, chat := setUp(t)
				e.m.Close()
				e.opt.WorktreeRoot = filepath.Join(filepath.Dir(e.workdir), "worktrees")
				e.m = e.newManager(t)
				task := start(t, e, chat)
				if archive {
					e.archiveChat(t, chat.ID)
				} else {
					wantFolder(t, e.delete(t, chat.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, "还有 1 个任务在用这个文件夹")
				}
				if !exists(t, filepath.Join(chat.Workdir, "out.txt")) {
					t.Fatalf("archive %v: the task lost its files", archive)
				}
				if e.ask(t, task.ID, "继续") == "" {
					t.Fatal("the task stopped working")
				}
			}
		})
	}
	t.Run("only an archived task worked in it", func(t *testing.T) {
		e, chat := setUp(t)
		task := e.taskIn(t, chat.Workdir, nil)
		if _, err := e.m.SetArchived(context.Background(), task.ID, true, false); err != nil {
			t.Fatal(err)
		}
		wantFolder(t, e.delete(t, chat.ID, DeleteOptions{}).ChatFolder, protocol.FolderDeleted, "")
	})
	t.Run("cannot be deleted", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root may delete anything")
		}
		e, chat := setUp(t)
		root := filepath.Dir(chat.Workdir)
		if err := os.Chmod(chat.Workdir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(chat.Workdir, 0o700) })
		got := e.delete(t, chat.ID, DeleteOptions{}).ChatFolder
		if got == nil || got.State != protocol.FolderFailed || !strings.Contains(got.Reason, chat.Workdir) || !strings.Contains(got.Reason, "permission denied") {
			t.Fatalf("folder %+v, want where it is and why", got)
		}
		if len(entries(t, root)) != 1 || !slices.Equal(e.keptDirs(t), []string{chat.Workdir}) {
			t.Fatalf("kept in mind %v", e.keptDirs(t))
		}
	})
	// The disk with the chats on it is not connected: the folder will be back, so it is kept in mind.
	t.Run("disk not there", func(t *testing.T) {
		e, chat := setUp(t)
		root := filepath.Dir(chat.Workdir)
		if err := os.Rename(root, root+".away"); err != nil {
			t.Fatal(err)
		}
		wantFolder(t, e.delete(t, chat.ID, DeleteOptions{}).ChatFolder, protocol.FolderKept, "找不到这个文件夹，它所在的磁盘可能没接上")
		if !slices.Equal(e.keptDirs(t), []string{chat.Workdir}) {
			t.Fatalf("kept in mind %v", e.keptDirs(t))
		}
	})
}

// taskIn runs a task in dir, or in a worktree of it, while dir is a project; afterwards dir is none any more.
func (e *env) taskIn(t *testing.T, dir string, wt *protocol.NewWorktree) protocol.Task {
	t.Helper()
	if _, err := e.wd.Add(dir); err != nil {
		t.Fatal(err)
	}
	msgN++
	task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: dir, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: fmt.Sprint("in", msgN), Worktree: wt})
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if _, err := e.wd.Remove(dir); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestDeleteWorktreeTask(t *testing.T) {
	asked, careful := DeleteOptions{Worktree: true}, DeleteOptions{Worktree: true, KeepDirty: true}
	for _, c := range []struct {
		name    string
		before  func(t *testing.T, e *env, task protocol.Task)
		opt     DeleteOptions
		state   protocol.FolderState
		reason  string
		stays   bool
		branch  bool
		project bool // the project folder itself is gone, so git cannot be asked afterwards
	}{
		{name: "not asked", stays: true, branch: true},
		{name: "asked", opt: careful, state: protocol.FolderDeleted},
		{name: "changes are kept", opt: careful, before: func(t *testing.T, _ *env, task protocol.Task) {
			writeFile(t, filepath.Join(task.Workdir, "new.txt"), "没提交\n")
		}, state: protocol.FolderKept, reason: "里面有没提交的改动", stays: true, branch: true},
		{name: "changes go too", opt: asked, before: func(t *testing.T, _ *env, task protocol.Task) {
			writeFile(t, filepath.Join(task.Workdir, "new.txt"), "没提交\n")
		}, state: protocol.FolderDeleted},
		{name: "unmerged branch", opt: careful, before: func(t *testing.T, _ *env, task protocol.Task) {
			if _, err := git(context.Background(), task.Workdir, nil, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x", "--allow-empty"); err != nil {
				t.Fatal(err)
			}
		}, state: protocol.FolderDeleted, branch: true},
		{name: "a fork works in it", opt: asked, before: func(t *testing.T, e *env, task protocol.Task) {
			e.fork(t, task.ID, e.turnEnds(t, task.ID)[0])
		}, state: protocol.FolderKept, reason: "还有 1 个任务在用这个 worktree", stays: true, branch: true},
		{name: "locked by the user", opt: asked, before: func(t *testing.T, e *env, task protocol.Task) {
			if _, err := git(context.Background(), e.workdir, nil, "worktree", "lock", "--", task.Workdir); err != nil {
				t.Fatal(err)
			}
		}, state: protocol.FolderFailed, reason: "git worktree 失败：", stays: true, branch: true},
		{name: "folder already gone", opt: careful, before: func(t *testing.T, _ *env, task protocol.Task) {
			if err := os.RemoveAll(task.Workdir); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a link to the project in its place", opt: asked, before: func(t *testing.T, e *env, task protocol.Task) {
			if err := os.RemoveAll(task.Workdir); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(e.workdir, task.Workdir); err != nil {
				t.Fatal(err)
			}
		}, state: protocol.FolderKept, reason: "worktree 目录被换成了别的东西", stays: true, branch: true},
		{name: "project gone", opt: careful, before: func(t *testing.T, e *env, _ protocol.Task) {
			if err := os.RemoveAll(e.workdir); err != nil {
				t.Fatal(err)
			}
		}, state: protocol.FolderFailed, reason: "git worktree 失败：", stays: true, project: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _ := worktreeEnv(t)
			task := e.worktreeTask(t, "rift/x")
			if c.before != nil {
				c.before(t, e, task)
			}
			wantFolder(t, e.delete(t, task.ID, c.opt).Worktree, c.state, c.reason)
			if exists(t, task.Workdir) != c.stays {
				t.Errorf("folder still there: %v", !c.stays)
			}
			if kept := e.keptDirs(t); slices.Contains(kept, task.Workdir) != c.stays {
				t.Errorf("kept in mind: %v", kept)
			}
			if c.project {
				return
			}
			if hasBranch(t, e.workdir, "rift/x") != c.branch {
				t.Errorf("branch still there: %v", !c.branch)
			}
			if !exists(t, filepath.Join(e.workdir, "kept.txt")) {
				t.Error("the project lost files")
			}
		})
	}
}

// Worktrees on a disk that is not connected look deleted to git, which must not take them off the project's list: their
// files come back with the disk, and without the entry they are no working copy any more.
func TestDeletingAWorktreeLeavesThoseOnAMissingDisk(t *testing.T) {
	ctx := context.Background()
	unplug := func(t *testing.T, disk string) (plug func()) {
		t.Helper()
		if err := os.Rename(disk, disk+".away"); err != nil {
			t.Fatal(err)
		}
		return func() {
			t.Helper()
			if err := os.Rename(disk+".away", disk); err != nil {
				t.Fatal(err)
			}
		}
	}
	works := func(t *testing.T, dir string) {
		t.Helper()
		if _, err := git(ctx, dir, nil, "status", "--porcelain"); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
	}
	for name, del := range map[string]func(t *testing.T, e *env, id string){
		"delete": func(t *testing.T, e *env, id string) {
			wantFolder(t, e.delete(t, id, DeleteOptions{Worktree: true, KeepDirty: true}).Worktree, protocol.FolderDeleted, "")
		},
		"archive": func(t *testing.T, e *env, id string) {
			if _, err := e.m.ArchiveWithWorktree(ctx, id); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name+" one while another is away", func(t *testing.T) {
			e, _ := worktreeEnv(t)
			task := e.worktreeTask(t, "rift/x")
			disk := filepath.Join(filepath.Dir(e.workdir), "disk")
			other := filepath.Join(disk, "other")
			if _, err := git(ctx, e.workdir, nil, "worktree", "add", "-q", "-b", "other", other); err != nil {
				t.Fatal(err)
			}
			plug := unplug(t, disk)
			del(t, e, task.ID)
			if exists(t, task.Workdir) || registered(t, e.workdir, task.Workdir) || hasBranch(t, e.workdir, "rift/x") {
				t.Error("its own worktree is still there")
			}
			plug()
			works(t, other)
		})
	}
	t.Run("the one to delete is away", func(t *testing.T) {
		e, root := worktreeEnv(t)
		task := e.worktreeTask(t, "rift/x")
		plug := unplug(t, root)
		st, err := e.m.WorktreeStatus(ctx, task.ID)
		if err != nil || !strings.HasPrefix(st.Blocker, "找不到这个文件夹，它所在的磁盘可能没接上") {
			t.Errorf("status %+v %v", st, err)
		}
		var ce *ConflictError
		if _, err := e.m.ArchiveWithWorktree(ctx, task.ID); !errors.As(err, &ce) {
			t.Errorf("archive = %v", err)
		}
		wantFolder(t, e.delete(t, task.ID, DeleteOptions{Worktree: true}).Worktree, protocol.FolderKept, "找不到这个文件夹，它所在的磁盘可能没接上")
		plug()
		works(t, task.Workdir)
		if !slices.Equal(e.keptDirs(t), []string{task.Workdir}) {
			t.Errorf("kept in mind %v", e.keptDirs(t))
		}
	})
	t.Run("cannot be looked at", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("root may look at anything")
		}
		e, _ := worktreeEnv(t)
		task := e.worktreeTask(t, "rift/x")
		above := filepath.Dir(task.Workdir)
		if err := os.Chmod(above, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(above, 0o700) })
		got := e.delete(t, task.ID, DeleteOptions{Worktree: true}).Worktree
		if err := os.Chmod(above, 0o700); err != nil {
			t.Fatal(err)
		}
		wantFolder(t, got, protocol.FolderKept, "读不了这个文件夹：")
		works(t, task.Workdir)
	})
}

// A task may have been made inside another one's worktree, which was a project for a while.
func TestAWorktreeWithATaskInsideStays(t *testing.T) {
	e, _ := worktreeEnv(t)
	task := e.worktreeTask(t, "rift/x")
	sub := filepath.Join(task.Workdir, "app")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	e.taskIn(t, sub, nil)
	wantFolder(t, e.delete(t, task.ID, DeleteOptions{Worktree: true}).Worktree, protocol.FolderKept, "还有 1 个任务在用这个 worktree")
	if !exists(t, sub) {
		t.Fatal("the other task lost its folder")
	}
}

// A worktree one deleted task left behind goes when the last task in it is archived with it, and is then forgotten.
func TestArchiveTakesAWorktreeADeletedTaskLeft(t *testing.T) {
	e, _ := worktreeEnv(t)
	task := e.worktreeTask(t, "rift/x")
	same := e.fork(t, task.ID, e.turnEnds(t, task.ID)[0])
	e.delete(t, task.ID, DeleteOptions{})
	if _, err := e.m.ArchiveWithWorktree(context.Background(), same.ID); err != nil {
		t.Fatal(err)
	}
	if exists(t, task.Workdir) || len(e.keptDirs(t)) != 0 {
		t.Fatalf("worktree there: %v, kept in mind: %v", exists(t, task.Workdir), e.keptDirs(t))
	}
}

// What a deleted task left on disk stays the owner's, also after a restart and once new chats and worktrees go elsewhere.
func TestSharedUserCannotReachWhatDeletedTasksLeft(t *testing.T) {
	e, share, _ := sharedEnv(t)
	gitRepo(t, e.workdir)
	home := filepath.Dir(e.workdir)
	e.m.Close()
	e.opt.ChatRoot, e.opt.WorktreeRoot = filepath.Join(home, "chats"), filepath.Join(home, "worktrees")
	e.m = e.newManager(t)
	for _, dir := range []string{"chats", "worktrees"} {
		if err := os.Mkdir(filepath.Join(share, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(e.wd.SetChatRoot(filepath.Join(share, "chats")), e.wd.SetWorktreeRoot(filepath.Join(share, "worktrees"))); err != nil {
		t.Fatal(err)
	}
	chat, tree := e.createChat(t, "hi"), e.worktreeTask(t, "rift/x")
	e.wait(t, chat.ID, protocol.TaskIdle)
	if err := errors.Join(e.wd.SetChatRoot(""), e.wd.SetWorktreeRoot("")); err != nil {
		t.Fatal(err)
	}
	// Being a project keeps the chat's folder from going.
	if _, err := e.wd.Add(chat.Workdir); err != nil {
		t.Fatal(err)
	}
	e.delete(t, chat.ID, DeleteOptions{})
	e.delete(t, tree.ID, DeleteOptions{})
	check := func(when string) {
		t.Helper()
		if !e.m.allowed("u_amy", filepath.Join(share, "notes.md"), "") {
			t.Errorf("%s: the share itself is closed", when)
		}
		for _, dir := range []string{chat.Workdir, tree.Workdir} {
			if !exists(t, dir) || e.m.allowed("u_amy", filepath.Join(dir, "secret.md"), "") {
				t.Errorf("%s: %s is gone or open to the shared user", when, dir)
			}
		}
	}
	check("right away")
	e.restart(t)
	check("after a restart")
}

// Deleting a fork's source must not lose that the project's init script still has to run in the fork's own worktree.
func TestForkOfADeletedTaskRunsTheInitScript(t *testing.T) {
	e, _ := worktreeEnv(t)
	src := e.worktreeTask(t, "rift/src")
	e.withScript(t, `pwd > ran`)
	at := e.turnEnds(t, src.ID)[0]
	own, err := e.forkInto(t, src.ID, at, "rift/own", false)
	if err != nil {
		t.Fatal(err)
	}
	same := e.fork(t, src.ID, at)
	e.delete(t, src.ID, DeleteOptions{})
	e.restart(t)
	if got := e.ask(t, own.ID, "[[history]]"); got != "历史：一" {
		t.Errorf("the fork remembers %q", got)
	}
	if !exists(t, filepath.Join(own.Workdir, "ran")) {
		t.Error("the script did not run in the fork's own worktree")
	}
	e.ask(t, same.ID, "继续")
	if exists(t, filepath.Join(same.Workdir, "ran")) {
		t.Error("the script ran for a fork that stayed in its source's folder")
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

// A file still coming in when its task is deleted finds no task, and leaves nothing behind.
func TestUploadToATaskThatIsDeletedMeanwhile(t *testing.T) {
	for name, before := range map[string]string{"before the first byte": "", "after the file was begun": strings.Repeat("x", 2000)} {
		t.Run(name, func(t *testing.T) {
			e := setup(t)
			id := e.create(t, protocol.PermissionAsk, "hi").ID
			e.wait(t, id, protocol.TaskIdle)
			deleteNow := readerFunc(func([]byte) (int, error) {
				e.delete(t, id, DeleteOptions{})
				return 0, io.EOF
			})
			src := io.MultiReader(strings.NewReader(before), deleteNow, strings.NewReader("the rest"))
			if _, err := e.m.UploadTaskAttachment(context.Background(), id, Creator{}, "a.txt", "text/plain", src); !errors.Is(err, ErrNotFound) {
				t.Errorf("upload = %v", err)
			}
			if left := entries(t, filepath.Join(e.opt.DataDir, "attachments")); slices.Contains(left, id) {
				t.Errorf("folder left behind with %v", entries(t, filepath.Join(e.opt.DataDir, "attachments", id)))
			}
		})
	}
}

// Interrupting the tasks of a user whose share ended goes through all tasks while an agent's image is being stored, and
// that must not leave both waiting for each other when the image cannot be stored.
func TestAnImageThatCannotBeStoredBlocksNothing(t *testing.T) {
	e := setup(t)
	id := e.create(t, protocol.PermissionAsk, "hi").ID
	e.wait(t, id, protocol.TaskIdle)
	writeFile(t, filepath.Join(e.opt.DataDir, "attachments"), "no folder")
	tk, err := e.m.lock(id) // as the pump holds it while it handles an event
	if err != nil {
		t.Fatal(err)
	}
	interrupted := make(chan struct{})
	go func() {
		e.m.InterruptOthers(context.Background(), func(string) bool { return true })
		close(interrupted)
	}()
	for deadline := time.Now().Add(5 * time.Second); e.m.mu.TryLock(); {
		e.m.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatal("InterruptOthers never came to the task")
		}
		time.Sleep(time.Millisecond)
	}
	saved := make(chan int)
	go func() {
		saved <- len(e.m.saveResultImages(context.Background(), tk, []protocol.InlineImage{{Data: pngHead}}))
	}()
	select {
	case n := <-saved:
		if n != 0 {
			t.Errorf("%d images stored", n)
		}
	case <-time.After(3 * time.Second):
		t.Error("storing an image waits for a lock whose holder waits for the task")
		go func() { <-saved }()
	}
	tk.mu.Unlock()
	<-interrupted
}

// git runs the hook while the fork's worktree is being made, which is when the source is deleted here.
func TestForkOfATaskThatIsDeletedMeanwhile(t *testing.T) {
	e, root := worktreeEnv(t)
	ctx := context.Background()
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	at := e.turnEnds(t, src.ID)[0]
	started, goOn := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "go")
	hook := "#!/bin/sh\ntouch '" + started + "'\nwhile [ ! -e '" + goOn + "' ]; do sleep 0.02; done\n"
	if err := os.WriteFile(filepath.Join(e.workdir, ".git", "hooks", "post-checkout"), []byte(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.m.Fork(ctx, Creator{}, src.ID, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: "f_race", Worktree: &protocol.ForkWorktree{Branch: "rift/f"}})
		done <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); !exists(t, started); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the worktree was never begun")
		}
	}
	e.delete(t, src.ID, DeleteOptions{})
	writeFile(t, goOn, "")
	if err := <-done; !errors.Is(err, ErrNotFound) {
		t.Fatalf("fork = %v", err)
	}
	if list, err := e.m.Tasks(ctx); err != nil || len(list) != 0 {
		t.Errorf("tasks %+v %v", list, err)
	}
	if hasBranch(t, e.workdir, "rift/f") || exists(t, worktreeDir(root, e.workdir, "rift/f")) {
		t.Error("the fork's worktree stayed")
	}
}

// Sharing a folder and deleting it exclude each other: otherwise a fork could start in a folder its source is just taking
// along, because it was not there yet when the source counted who else works in it.
func TestOneAtATimeInASharedFolder(t *testing.T) {
	e, _ := worktreeEnv(t)
	e.m.Close()
	e.opt.ChatRoot = filepath.Join(filepath.Dir(e.workdir), "chats")
	e.m = e.newManager(t)
	ctx := context.Background()
	chat := func(t *testing.T) protocol.Task {
		c := e.createChat(t, "hi")
		e.wait(t, c.ID, protocol.TaskIdle)
		return c
	}
	for name, begin := range map[string]func(t *testing.T) func() error{
		"fork a chat": func(t *testing.T) func() error {
			c := chat(t)
			at := e.turnEnds(t, c.ID)[0]
			return func() error {
				_, err := e.m.Fork(ctx, Creator{}, c.ID, protocol.ForkTaskRequest{AtSeq: at, ClientMsgID: "f_one"})
				return err
			}
		},
		"delete a chat": func(t *testing.T) func() error {
			c := chat(t)
			return func() error { _, err := e.m.Delete(ctx, c.ID, DeleteOptions{}); return err }
		},
		"archive a chat": func(t *testing.T) func() error {
			c := chat(t)
			return func() error { _, err := e.m.SetArchived(ctx, c.ID, true, true); return err }
		},
		"delete a worktree task": func(t *testing.T) func() error {
			w := e.worktreeTask(t, "rift/delete")
			return func() error { _, err := e.m.Delete(ctx, w.ID, DeleteOptions{Worktree: true}); return err }
		},
		"archive with the worktree": func(t *testing.T) func() error {
			w := e.worktreeTask(t, "rift/archive")
			return func() error { _, err := e.m.ArchiveWithWorktree(ctx, w.ID); return err }
		},
	} {
		t.Run(name, func(t *testing.T) {
			run := begin(t)
			done := make(chan error, 1)
			e.m.dirMu.Lock()
			go func() { done <- run() }()
			select {
			case err := <-done:
				t.Errorf("did not wait: %v", err)
				e.m.dirMu.Unlock()
				return
			case <-time.After(150 * time.Millisecond):
			}
			e.m.dirMu.Unlock()
			if err := <-done; err != nil {
				t.Error(err)
			}
		})
	}
}

// recordingAdapter is an agy that remembers which of its records it was told to delete.
type recordingAdapter struct {
	stubAdapter
	deleted []string
	err     error
}

func (*recordingAdapter) Kind() protocol.AgentKind { return protocol.AgentAntigravity }
func (a *recordingAdapter) DeleteRecord(_ context.Context, home, id string) error {
	a.deleted = append(a.deleted, home+" "+id)
	return a.err
}

// agy's record of a conversation goes with the task, but only from a home riftd made for agy.
func TestDeleteDropsTheAgentsOwnRecord(t *testing.T) {
	ad := &recordingAdapter{err: errors.New("agy changed its files")}
	e := setup(t, ad)
	agents := filepath.Join(e.opt.DataDir, "agents")
	for home, want := range map[string]bool{
		filepath.Join(agents, "agy"):                                true,
		filepath.Join(agents, "agy-users", "0123456789abcdef"):      true,
		filepath.Join(agents, "agy-users"):                          false,
		filepath.Join(agents, "agy-users", "0123456789abcdef", "x"): false,
		filepath.Join(agents, "agy-users", ".."):                    false,
		filepath.Join(filepath.Dir(e.workdir), ".gemini"):           false,
		"": false,
	} {
		msgN++
		task, err := e.m.Create(context.Background(), protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentAntigravity,
			PermissionMode: protocol.PermissionAsk, Prompt: "hi", ClientMsgID: "agy" + home})
		if err != nil {
			t.Fatal(err)
		}
		tk, _ := e.m.get(task.ID)
		tk.mu.Lock()
		tk.t.AgentHome, tk.t.Status = home, protocol.TaskIdle
		tk.mu.Unlock()
		ad.deleted = nil
		e.delete(t, task.ID, DeleteOptions{})
		if got := len(ad.deleted) == 1 && ad.deleted[0] == home+" "+task.AgentSessionID; got != want || len(ad.deleted) > 1 {
			t.Errorf("home %q: told to delete %v", home, ad.deleted)
		}
	}
}
