package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"rift/internal/protocol"
)

func (e *env) worktreeTask(t *testing.T, branch string) protocol.Task {
	t.Helper()
	task, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: branch}, false)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	return task
}

func hasBranch(t *testing.T, dir, branch string) bool {
	t.Helper()
	_, err := git(context.Background(), dir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

func registered(t *testing.T, project, dir string) bool {
	t.Helper()
	ok, err := worktreeRegistered(context.Background(), project, dir)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestArchiveDeletesAMergedWorktree(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()
	task := e.worktreeTask(t, "rift/m")
	st, err := e.m.WorktreeStatus(ctx, task.ID)
	if err != nil || !reflect.DeepEqual(st, protocol.WorktreeStatus{Exists: true, Branch: "rift/m", BranchMerged: true}) {
		t.Fatalf("status = %+v %v", st, err)
	}
	got, err := e.m.ArchiveWithWorktree(ctx, task.ID)
	if err != nil || !got.Archived {
		t.Fatalf("archive = %+v %v", got, err)
	}
	if _, err := os.Stat(task.Workdir); !os.IsNotExist(err) || registered(t, e.workdir, task.Workdir) || hasBranch(t, e.workdir, "rift/m") {
		t.Fatalf("worktree left behind: stat %v", err)
	}
	if _, err := e.m.TerminalDir(ctx, task.ID); !errors.Is(err, ErrProjectGone) {
		t.Fatalf("terminal after delete = %v", err)
	}
}

func TestArchiveKeepsAnUnmergedBranch(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()
	task := e.worktreeTask(t, "rift/u")
	writeFile(t, filepath.Join(task.Workdir, "work.txt"), "做了一半\n")
	if _, err := git(ctx, task.Workdir, nil, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qam", "x", "--allow-empty"); err != nil {
		t.Fatal(err)
	}
	st, err := e.m.WorktreeStatus(ctx, task.ID)
	if err != nil || !st.Exists || !st.HasChanges || st.BranchMerged || st.Blocker != "" {
		t.Fatalf("status = %+v %v", st, err)
	}
	if _, err := e.m.ArchiveWithWorktree(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(task.Workdir); !os.IsNotExist(err) || !hasBranch(t, e.workdir, "rift/u") {
		t.Fatalf("want the folder gone and the branch kept: stat %v", err)
	}
}

func TestArchiveRefusesASharedWorktree(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()
	task := e.worktreeTask(t, "rift/s")
	same := e.fork(t, task.ID, e.turnEnds(t, task.ID)[0])
	st, err := e.m.WorktreeStatus(ctx, task.ID)
	if err != nil || st.Blocker == "" || st.BranchMerged {
		t.Fatalf("status = %+v %v", st, err)
	}
	var ce *ConflictError
	if _, err := e.m.ArchiveWithWorktree(ctx, task.ID); !errors.As(err, &ce) {
		t.Fatalf("archive a shared worktree = %v", err)
	}
	if got, _ := e.m.Task(ctx, task.ID); got.Archived || !registered(t, e.workdir, task.Workdir) {
		t.Fatal("a refused delete archived the task or removed the worktree")
	}
	if _, err := e.m.SetArchived(ctx, same.ID, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.ArchiveWithWorktree(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	if registered(t, e.workdir, task.Workdir) || hasBranch(t, e.workdir, "rift/s") {
		t.Fatal("worktree kept once nobody else used it")
	}
}

func TestArchiveWithWorktreeEdges(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()

	gone := e.worktreeTask(t, "rift/g")
	if err := os.RemoveAll(gone.Workdir); err != nil {
		t.Fatal(err)
	}
	if got, err := e.m.ArchiveWithWorktree(ctx, gone.ID); err != nil || !got.Archived || registered(t, e.workdir, gone.Workdir) {
		t.Fatalf("archive after the folder was deleted = %+v %v", got, err)
	}

	swapped := e.worktreeTask(t, "rift/l")
	if err := os.RemoveAll(swapped.Workdir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(e.workdir, swapped.Workdir); err != nil {
		t.Fatal(err)
	}
	var ce *ConflictError
	if _, err := e.m.ArchiveWithWorktree(ctx, swapped.ID); !errors.As(err, &ce) {
		t.Fatalf("archive a worktree swapped for a link = %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.workdir, "kept.txt")); err != nil {
		t.Fatalf("the project lost files: %v", err)
	}

	plain := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, plain.ID, protocol.TaskIdle)
	if got, err := e.m.ArchiveWithWorktree(ctx, plain.ID); err != nil || !got.Archived {
		t.Fatalf("archive a task outside worktrees = %+v %v", got, err)
	}
	if _, err := os.Stat(e.workdir); err != nil {
		t.Fatalf("project gone: %v", err)
	}
	var ue *UserError
	if _, err := e.m.WorktreeStatus(ctx, plain.ID); !errors.As(err, &ue) {
		t.Fatalf("status of a task outside worktrees = %v", err)
	}
}

func TestArchiveWorkdirTakesItsWorktreeTasks(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()
	done := e.worktreeTask(t, "rift/done")
	busy, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/busy"}, false)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, busy.ID, protocol.TaskIdle)
	e.send(t, busy.ID, "[[slow]]")
	e.wait(t, busy.ID, protocol.TaskRunning)
	ids, err := e.m.ArchiveWorkdir(ctx, e.workdir)
	if err != nil || len(ids) != 1 || ids[0] != done.ID {
		t.Fatalf("archived %v %v, want only %s", ids, err, done.ID)
	}
	if _, err := os.Stat(done.Workdir); err != nil {
		t.Fatalf("archiving a whole project deleted a worktree: %v", err)
	}
}
