package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
	"rift/internal/protocol"
)

func (e *env) createIn(by Creator, wt *protocol.NewWorktree, chat bool) (protocol.Task, error) {
	msgN++
	req := protocol.CreateTaskRequest{Workdir: e.workdir, Agent: protocol.AgentClaudeCode, PermissionMode: protocol.PermissionAsk,
		Prompt: "一", ClientMsgID: fmt.Sprint("n", msgN), Worktree: wt}
	if chat {
		req.Workdir, req.Chat = "", true
	}
	return e.m.CreateAs(context.Background(), by, req)
}

// worktrees lists what is under root's project folders.
func worktrees(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	projects, _ := os.ReadDir(root)
	for _, p := range projects {
		subs, _ := os.ReadDir(filepath.Join(root, p.Name()))
		for _, s := range subs {
			out = append(out, s.Name())
		}
	}
	return out
}

func TestWorktreeOptions(t *testing.T) {
	e, root := worktreeEnv(t)
	ctx := context.Background()
	branchy(t, e.workdir)
	writeFile(t, filepath.Join(e.workdir, "draft.txt"), "草稿\n")
	opts, err := e.m.WorktreeOptions(ctx, Creator{}, e.workdir)
	if err != nil || !opts.OK || opts.Current != "main" || !opts.HasChanges || opts.Root != root ||
		strings.Join(opts.Branches, " ") != "feature main origin/dev" || !strings.HasPrefix(opts.DefaultBranch, "rift/") {
		t.Fatalf("options = %+v %v", opts, err)
	}
	if opts, err := e.m.WorktreeOptions(ctx, Creator{UserID: "u_amy"}, e.workdir); err == nil && opts.OK {
		t.Fatalf("a shared user may make worktrees: %+v", opts)
	}
	var ue *UserError
	if _, err := e.m.WorktreeOptions(ctx, Creator{}, filepath.Dir(e.workdir)); !errors.As(err, &ue) {
		t.Fatalf("options outside the allowlist = %v", err)
	}
	plain := filepath.Join(filepath.Dir(e.workdir), "plain")
	if err := os.Mkdir(plain, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := e.wd.Add(plain); err != nil {
		t.Fatal(err)
	}
	if opts, err := e.m.WorktreeOptions(ctx, Creator{}, plain); err != nil || opts.OK || opts.Reason != "任务目录不是 git 仓库" {
		t.Fatalf("options in a folder without git = %+v %v", opts, err)
	}
}

func TestCreateInNewWorktree(t *testing.T) {
	e, root := worktreeEnv(t)
	branchy(t, e.workdir)
	writeFile(t, filepath.Join(e.workdir, "draft.txt"), "草稿\n")
	task, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/f", Base: "feature"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if task.Workdir != worktreeDir(root, e.workdir, "rift/f") || task.WorktreeOf != e.workdir || task.Branch != "rift/f" {
		t.Fatalf("task = %+v", task)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if readFile(t, filepath.Join(task.Workdir, "feature.txt")) != "新功能\n" || readFile(t, filepath.Join(task.Workdir, "draft.txt")) != "<missing>" {
		t.Fatal("the worktree is not the feature branch without the project's changes")
	}
	if got, err := e.m.TerminalDir(context.Background(), task.ID); err != nil || got != task.Workdir {
		t.Fatalf("terminal opens in %q %v", got, err)
	}

	carried, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/c", Base: "main", CarryChanges: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(carried.Workdir, "draft.txt")) != "草稿\n" {
		t.Fatal("changes not carried")
	}
	head, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/h"}, false)
	if err != nil || readFile(t, filepath.Join(head.Workdir, "feature.txt")) != "<missing>" {
		t.Fatalf("worktree from HEAD = %+v %v", head, err)
	}
}

func TestCreateInNewWorktreeRunsTheInitScript(t *testing.T) {
	e, _ := worktreeEnv(t)
	e.withScript(t, `pwd > ran`)
	task, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/s"}, false)
	if err != nil {
		t.Fatal(err)
	}
	e.wait(t, task.ID, protocol.TaskIdle)
	if got := strings.TrimSpace(readFile(t, filepath.Join(task.Workdir, "ran"))); realPath(t, got) != realPath(t, task.Workdir) {
		t.Fatalf("script ran in %q", got)
	}
	if readFile(t, filepath.Join(e.workdir, "ran")) != "<missing>" {
		t.Fatal("script ran in the project")
	}
}

func TestCreateInNewWorktreeRefusals(t *testing.T) {
	e, root := worktreeEnv(t)
	branchy(t, e.workdir)
	writeFile(t, filepath.Join(e.workdir, "draft.txt"), "草稿\n")
	for _, tc := range []struct {
		name string
		by   Creator
		wt   protocol.NewWorktree
		chat bool
		want string
	}{
		{"chat", Creator{}, protocol.NewWorktree{Branch: "rift/a"}, true, "对话不能新建 worktree"},
		{"existing branch", Creator{}, protocol.NewWorktree{Branch: "feature"}, false, "已存在"},
		{"bad branch", Creator{}, protocol.NewWorktree{Branch: "-b"}, false, "分支名只能用"},
		{"missing base", Creator{}, protocol.NewWorktree{Branch: "rift/a", Base: "nope"}, false, "找不到分支"},
		{"option base", Creator{}, protocol.NewWorktree{Branch: "rift/a", Base: "--detach"}, false, "找不到分支"},
		{"carry onto another branch", Creator{}, protocol.NewWorktree{Branch: "rift/a", Base: "feature", CarryChanges: true}, false, "只有基于当前分支"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.createIn(tc.by, &tc.wt, tc.chat)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	if got := worktrees(t, root); len(got) != 0 {
		t.Fatalf("refusals left worktrees: %v", got)
	}
	if list, _ := e.st.Tasks(context.Background()); len(list) != 0 {
		t.Fatalf("refusals made tasks: %d", len(list))
	}
}

func TestCreateInNewWorktreeRollsBack(t *testing.T) {
	e, root := worktreeEnv(t)
	e.m.Close()
	e.opt.Adapters = []agent.Adapter{unfinishedAdapter{}}
	e.m = e.newManager(t)
	if _, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/x"}, false); err == nil {
		t.Fatal("created with an agent that cannot start")
	}
	if got := worktrees(t, root); len(got) != 0 {
		t.Fatalf("failed create left worktrees: %v", got)
	}
	branches, _ := git(context.Background(), e.workdir, nil, "branch", "--list", "rift/x")
	worktreeList, _ := git(context.Background(), e.workdir, nil, "worktree", "list", "--porcelain")
	if branches != "" || slices.Contains(strings.Fields(worktreeList), worktreeDir(root, e.workdir, "rift/x")) {
		t.Fatalf("failed create left branch %q or worktree %q", branches, worktreeList)
	}
}

func TestSharedUserCannotCreateInNewWorktree(t *testing.T) {
	e, share, _ := sharedEnv(t)
	gitRepo(t, share)
	root := filepath.Join(filepath.Dir(e.workdir), "Rift", "worktrees")
	e.m.Close()
	e.opt.WorktreeRoot = root
	e.m = e.newManager(t)
	amy := Creator{UserID: "u_amy", Name: "Amy"}
	ctx := context.Background()
	if opts, err := e.m.WorktreeOptions(ctx, amy, share); err != nil || opts.OK || opts.Reason != ErrWorktreeOwnerOnly.Error() {
		t.Fatalf("options = %+v %v", opts, err)
	}
	_, err := e.m.CreateAs(ctx, amy, protocol.CreateTaskRequest{Workdir: share, Agent: protocol.AgentClaudeCode,
		PermissionMode: protocol.PermissionAsk, Prompt: "一", ClientMsgID: "amy-wt", Worktree: &protocol.NewWorktree{Branch: "rift/amy"}})
	if !errors.Is(err, ErrWorktreeOwnerOnly) {
		t.Fatalf("create = %v", err)
	}
	if got := worktrees(t, root); len(got) != 0 {
		t.Fatalf("a shared user made worktrees: %v", got)
	}
}
