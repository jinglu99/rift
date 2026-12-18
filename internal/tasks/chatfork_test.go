package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"rift/internal/protocol"
)

func TestForkAChat(t *testing.T) {
	e, _ := chatEnv(t)
	ctx := context.Background()
	src := e.createChat(t, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	opts, err := e.m.ForkOptions(ctx, Creator{}, src.ID)
	if err != nil || opts.WorktreeOK || opts.WorktreeReason != "对话不能新建 worktree" {
		t.Fatalf("options = %+v %v", opts, err)
	}
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	if !f.Chat || f.Workdir != src.Workdir || f.WorktreeOf != "" {
		t.Fatalf("fork = %+v", f)
	}
	if got := e.ask(t, f.ID, "[[history]]"); got != "历史：一" {
		t.Fatalf("fork remembers %q", got)
	}
	var ue *UserError
	if _, err := e.forkInto(t, src.ID, e.turnEnds(t, src.ID)[0], "rift/c", false); !errors.As(err, &ue) {
		t.Fatalf("fork a chat into a worktree = %v", err)
	}
}

func TestArchiveKeepsAChatFolderAForkUses(t *testing.T) {
	e, _ := chatEnv(t)
	ctx := context.Background()
	src := e.createChat(t, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	writeFile(t, filepath.Join(src.Workdir, "out.txt"), "结果\n")

	if _, err := e.m.SetArchived(ctx, src.ID, true, true); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(src.Workdir, "out.txt")) != "结果\n" {
		t.Fatal("archiving the source deleted the folder its fork still uses")
	}
	if got := e.ask(t, f.ID, "继续"); got == "" {
		t.Fatal("the fork stopped working")
	}
	if _, err := e.m.SetArchived(ctx, f.ID, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src.Workdir); !os.IsNotExist(err) {
		t.Fatalf("folder kept after the last chat using it was archived: %v", err)
	}
}

func TestArchiveForkFirstKeepsTheSourceFolder(t *testing.T) {
	e, _ := chatEnv(t)
	ctx := context.Background()
	src := e.createChat(t, "一")
	e.wait(t, src.ID, protocol.TaskIdle)
	f := e.fork(t, src.ID, e.turnEnds(t, src.ID)[0])
	if _, err := e.m.SetArchived(ctx, f.ID, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src.Workdir); err != nil {
		t.Fatalf("archiving the fork deleted the source's folder: %v", err)
	}
}
