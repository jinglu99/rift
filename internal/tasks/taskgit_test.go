package tasks

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

func TestGitTellsTheBranchTheFolderIsOnNow(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()
	want := func(id string, w protocol.TaskGit) {
		t.Helper()
		if got, err := e.m.Git(ctx, id); err != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("git = %+v %v, want %+v", got, err, w)
		}
	}
	switchTo := func(dir string, args ...string) {
		t.Helper()
		if _, err := git(ctx, dir, nil, append([]string{"switch", "-q"}, args...)...); err != nil {
			t.Fatal(err)
		}
	}

	task := e.create(t, protocol.PermissionAsk, "一")
	want(task.ID, protocol.TaskGit{Branch: "main"})
	switchTo(e.workdir, "-c", "feature/x")
	want(task.ID, protocol.TaskGit{Branch: "feature/x"})
	switchTo(e.workdir, "--detach")
	head, err := git(ctx, e.workdir, nil, "rev-parse", "--short", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	want(task.ID, protocol.TaskGit{Commit: head})

	tree, err := e.createIn(Creator{}, &protocol.NewWorktree{Branch: "rift/abc"}, false)
	if err != nil {
		t.Fatal(err)
	}
	want(tree.ID, protocol.TaskGit{Branch: "rift/abc", Worktree: true})
	switchTo(tree.Workdir, "-c", "renamed")
	want(tree.ID, protocol.TaskGit{Branch: "renamed", Worktree: true})
}

func TestGitOfAProjectFolderInsideARepository(t *testing.T) {
	e := setup(t)
	gitRepo(t, filepath.Dir(e.workdir))
	task := e.create(t, protocol.PermissionAsk, "一")
	if got, err := e.m.Git(context.Background(), task.ID); err != nil || !reflect.DeepEqual(got, protocol.TaskGit{Branch: "main"}) {
		t.Fatalf("git in a subfolder = %+v %v", got, err)
	}
}

func TestGitOutsideARepositoryAndOutsideProjects(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	task := e.create(t, protocol.PermissionAsk, "一")
	if got, err := e.m.Git(ctx, task.ID); err != nil || !reflect.DeepEqual(got, protocol.TaskGit{}) {
		t.Fatalf("git without a repository = %+v %v", got, err)
	}
	if _, err := e.m.Git(ctx, "t_none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task = %v", err)
	}
	gitRepo(t, e.workdir)
	if _, err := e.wd.Remove(e.workdir); err != nil {
		t.Fatal(err)
	}
	if got, err := e.m.Git(ctx, task.ID); !errors.Is(err, workdirs.ErrNotProject) || got.Branch != "" {
		t.Fatalf("git of a removed project = %+v %v", got, err)
	}
}
