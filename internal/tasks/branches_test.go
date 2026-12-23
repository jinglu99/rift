package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func found(t *testing.T, e *env, dir, q string) string {
	t.Helper()
	got, err := e.m.WorktreeBranches(context.Background(), dir, q, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range got.Branches {
		s := b.Name
		if len(b.Repos) > 0 {
			s += "@" + strings.Join(b.Repos, "+")
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestWorktreeBranchesInAProjectGroup(t *testing.T) {
	e, dir := devGroup(t)
	gitIn(t, filepath.Join(dir, "a"), "branch", "feature/城市筛选")
	gitIn(t, filepath.Join(dir, "c"), "branch", "feature/City-Filter")
	for q, want := range map[string]string{
		"":              "main@a+b+c origin/main@a+b origin/dev@b",
		"origin":        "origin/main@a+b origin/dev@b",
		"城市":            "feature/城市筛选@a",
		"filter  CITY ": "feature/City-Filter@c",
		"nothing":       "",
		"head":          "",
	} {
		if got := found(t, e, dir, q); q == "" && !strings.HasPrefix(got, "main@a+b+c origin/main@a+b ") || q != "" && got != want {
			t.Errorf("%q finds %q, want %q", q, got, want)
		}
	}
	// What is found can be started from.
	task := e.groupTask(t, protocol.NewWorktree{Branch: "rift/x", Repos: []protocol.NewWorktreeRepo{{Name: "a", Base: "feature/城市筛选"}}})
	if task.WorktreeRepos[0].Base != "feature/城市筛选" {
		t.Fatalf("task = %+v", task)
	}
	// A repository git cannot read does not hide the others.
	if err := os.WriteFile(filepath.Join(dir, "b", ".git", "HEAD"), []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := found(t, e, dir, "城市"); got != "feature/城市筛选@a" {
		t.Fatalf("with a broken repository: %q", got)
	}
}

func TestWorktreeBranchesOfOneRepository(t *testing.T) {
	e, _ := worktreeEnv(t)
	ctx := context.Background()
	branchy(t, e.workdir)
	// More than one page, the latest worked on first: a repository can have thousands.
	for i := range maxFound + 5 {
		gitIn(t, e.workdir, "update-ref", fmt.Sprintf("refs/remotes/origin/old-%03d", i), "main")
	}
	if _, err := git(ctx, e.workdir, []string{"GIT_COMMITTER_DATE=2099-01-01T00:00:00Z"}, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"commit", "-q", "--allow-empty", "-m", "later"); err != nil {
		t.Fatal(err)
	}
	got, err := e.m.WorktreeBranches(ctx, e.workdir, "", "")
	if err != nil || !got.More || len(got.Branches) != maxFound || got.Branches[0].Name != "main" || got.Branches[0].Repos != nil {
		t.Fatalf("all = %+v %v", got, err)
	}
	if got := found(t, e, e.workdir, "old-064"); got != "origin/old-064" {
		t.Fatalf("one past the first page: %q", got)
	}
	var ue *UserError
	if _, err := e.m.WorktreeBranches(ctx, filepath.Dir(e.workdir), "", ""); !errors.As(err, &ue) {
		t.Fatalf("outside the allowlist = %v", err)
	}
	plain := mkdir(t, filepath.Join(filepath.Dir(e.workdir), "plain"))
	if _, err := e.wd.Add(plain); err != nil {
		t.Fatal(err)
	}
	if got, err := e.m.WorktreeBranches(ctx, plain, "", ""); err == nil {
		t.Fatalf("a folder without git = %+v", got)
	}
}

func TestWorktreeBranchesSort(t *testing.T) {
	e, dir := devGroup(t)
	ctx := context.Background()
	at := func(repo, branch, date string) {
		t.Helper()
		p := filepath.Join(dir, repo)
		tree := gitIn(t, p, "rev-parse", "HEAD^{tree}")
		id, err := git(ctx, p, []string{"GIT_COMMITTER_DATE=" + date}, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit-tree", "-m", "x", tree)
		if err != nil {
			t.Fatal(err)
		}
		gitIn(t, p, "update-ref", "refs/heads/s/"+branch, id)
	}
	at("a", "both", "2001-01-01T00:00:00Z")
	at("b", "both", "2002-01-01T00:00:00Z")
	at("a", "Alpha", "2003-01-01T00:00:00Z")
	at("c", "zeta", "2004-01-01T00:00:00Z")
	for sort, want := range map[protocol.BranchSort]string{
		"":                    "s/both s/zeta s/Alpha",
		protocol.BranchShared: "s/both s/zeta s/Alpha",
		protocol.BranchRecent: "s/zeta s/Alpha s/both",
		protocol.BranchName:   "s/Alpha s/both s/zeta",
	} {
		got, err := e.m.WorktreeBranches(ctx, dir, "s/", sort)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, b := range got.Branches {
			names = append(names, b.Name)
		}
		if strings.Join(names, " ") != want {
			t.Errorf("sorted by %q: %v, want %s", sort, names, want)
		}
	}
	var ue *UserError
	if _, err := e.m.WorktreeBranches(ctx, dir, "", "size"); !errors.As(err, &ue) {
		t.Fatalf("an unknown order = %v", err)
	}
}
