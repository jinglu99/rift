package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

func TestWorktreeRootMoves(t *testing.T) {
	e, root := worktreeEnv(t)
	if got := e.m.WorktreeRoot(); got != (protocol.WorktreeRoot{Path: root, Default: true}) {
		t.Fatalf("default root = %+v", got)
	}
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	old, err := e.forkInto(t, src.ID, e.turnEnds(t, src.ID)[0], "rift/old", false)
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(filepath.Dir(e.workdir), "elsewhere")
	if err := os.Mkdir(moved, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.m.SetWorktreeRoot(moved); err != nil {
		t.Fatal(err)
	}
	if got := e.m.WorktreeRoot(); got != (protocol.WorktreeRoot{Path: moved}) {
		t.Fatalf("moved root = %+v", got)
	}
	fresh, err := e.forkInto(t, src.ID, e.turnEnds(t, src.ID)[0], "rift/new", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fresh.Workdir, moved+string(filepath.Separator)) {
		t.Fatalf("new worktree at %q, want under %q", fresh.Workdir, moved)
	}
	if !strings.HasPrefix(old.Workdir, root+string(filepath.Separator)) {
		t.Fatalf("old worktree moved to %q", old.Workdir)
	}
	if _, err := os.Stat(old.Workdir); err != nil {
		t.Fatalf("old worktree gone: %v", err)
	}
}

func TestWorktreeRootNotInChats(t *testing.T) {
	e, _ := worktreeEnv(t)
	chats := filepath.Join(filepath.Dir(e.workdir), "chats")
	inChats := filepath.Join(chats, "wt")
	if err := os.MkdirAll(inChats, 0o700); err != nil {
		t.Fatal(err)
	}
	e.m.Close()
	e.opt.ChatRoot = chats
	e.m = e.newManager(t)
	var we *workdirs.WorktreeRootError
	if err := e.m.SetWorktreeRoot(inChats); !errors.As(err, &we) {
		t.Fatalf("root in the chat folder = %v", err)
	}
	if err := e.m.SetWorktreeRoot(e.workdir); !errors.As(err, &we) {
		t.Fatalf("root in a project = %v", err)
	}
	if !e.m.WorktreeRoot().Default {
		t.Fatalf("refused root kept: %+v", e.m.WorktreeRoot())
	}
}

func TestSharedUserMissesMovedWorktrees(t *testing.T) {
	e, share, _ := sharedEnv(t)
	gitRepo(t, e.workdir)
	e.m.Close()
	e.opt.WorktreeRoot = filepath.Join(filepath.Dir(e.workdir), "Rift", "worktrees")
	e.m = e.newManager(t)
	inShare := filepath.Join(share, "wt")
	if err := os.Mkdir(inShare, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.m.SetWorktreeRoot(inShare); err != nil {
		t.Fatal(err)
	}
	src := e.create(t, protocol.PermissionAsk, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	wt, err := e.forkInto(t, src.ID, e.turnEnds(t, src.ID)[0], "rift/s", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.m.SetWorktreeRoot(""); err != nil {
		t.Fatal(err)
	}
	for restart := range 2 {
		if restart == 1 {
			e.m.Close()
			e.m = e.newManager(t)
		}
		if e.m.allowed("u_amy", filepath.Join(wt.Workdir, "README"), "") {
			t.Fatalf("restart %d: a shared user reaches a worktree made before the root moved", restart)
		}
		if !e.m.allowed("u_amy", share, "") {
			t.Fatalf("restart %d: the share itself is gone", restart)
		}
	}
}
