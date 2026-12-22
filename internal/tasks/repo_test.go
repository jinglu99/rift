package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestNormalizeRemote(t *testing.T) {
	for _, c := range []struct{ raw, want string }{
		{"https://github.com/makecindy/rift.git", "github.com/makecindy/rift"},
		{"https://GitHub.com/MakeCindy/Rift.GIT", "github.com/makecindy/rift"},
		{"https://jinglu:ghp_secret@github.com/makecindy/rift", "github.com/makecindy/rift"},
		{"https://ghp_secret@github.com/makecindy/rift.git/", "github.com/makecindy/rift"},
		{"https://github.com/makecindy/rift.git?token=ghp_secret", "github.com/makecindy/rift"},
		{"https://github.com/makecindy/rift#ghp_secret", "github.com/makecindy/rift"},
		{"http://git.example.com:8080/a/b/c.git", "git.example.com/a/b/c"},
		{"ssh://git@github.com:22/makecindy/rift.git", "github.com/makecindy/rift"},
		{"ssh://git@github.com/makecindy/rift", "github.com/makecindy/rift"},
		{"git://github.com/makecindy/rift.git", "github.com/makecindy/rift"},
		{"git@github.com:makecindy/rift.git", "github.com/makecindy/rift"},
		{"git@github.com:/makecindy/rift.git", "github.com/makecindy/rift"},
		{"github.com:makecindy/rift", "github.com/makecindy/rift"},
		{"work:rift.git", "work/rift"},

		// Folders on this device say nothing about other devices.
		{"/srv/git/rift.git", ""},
		{"../rift", ""},
		{"./odd:name", ""},
		{"rift.git", ""},
		{"file:///srv/git/rift.git", ""},
		{"FILE://host/srv/git/rift.git", ""},
		// Remote helpers.
		{"ext::ssh -i key host %S rift", ""},
		{"codecommit::us-east-1://rift/x", ""},
		{"", ""},
		{"https://github.com", ""},
		{"https://github.com/", ""},
		{"https:///makecindy/rift", ""},
		{"git@github.com:", ""},
		{":makecindy/rift", ""},
		// A password with an unescaped separator cannot be told from the address, so nothing of it is passed on.
		{"https://jinglu:sec/ret@github.com/makecindy/rift", ""},
		{"https://jinglu:12/ret@github.com/makecindy/rift", ""},
		{"https://jinglu:12/ret#x@github.com/makecindy/rift", ""},
		{"https://jinglu:sec?ret/x@github.com/makecindy/rift", ""},
		{"https://github.com?token=ghp_secret/makecindy/rift", ""},
		{"https://github.com#ghp_secret/makecindy/rift", ""},
		{"jinglu:secret@github.com:makecindy/rift", ""},
		{"https://jinglu:sec@r#et@github.com/makecindy/rift", "github.com/makecindy/rift"},
		{"https://[::1]:3000/makecindy/rift", ""},
	} {
		if got := normalizeRemote(c.raw); got != c.want {
			t.Errorf("%q = %q, want %q", c.raw, got, c.want)
		}
	}
}

// reposOf reads the project list and returns repo and folder by the name of the project's folder.
func (e *env) reposOf(t *testing.T) map[string]string {
	t.Helper()
	list, err := e.m.Projects(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range list {
		got[filepath.Base(p.Path)] = strings.TrimSuffix(p.Repo+" "+p.RepoDir, " ")
	}
	return got
}

func wantRepos(t *testing.T, when string, got, want map[string]string) {
	t.Helper()
	for name := range want {
		if got[name] != want[name] {
			t.Errorf("%s: %s is in %q, want %q", when, name, got[name], want[name])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%s: %d projects, want %d", when, len(got), len(want))
	}
}

func TestProjectsNameTheirRepository(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	root := filepath.Dir(e.workdir)
	add := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := e.wd.Add(dir); err != nil {
			t.Fatal(err)
		}
	}
	remote := func(dir, url string) {
		t.Helper()
		if _, err := git(ctx, dir, nil, "config", "remote.origin.url", url); err != nil {
			t.Fatal(err)
		}
	}
	mono, broken, bare := filepath.Join(root, "mono"), filepath.Join(root, "broken"), filepath.Join(root, "no-remote")
	for _, dir := range []string{mono, broken, bare} {
		gitRepo(t, dir)
		add(dir)
	}
	add(filepath.Join(mono, "apps", "web"))
	if _, err := git(ctx, mono, nil, "worktree", "add", "-q", "-b", "side", filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	add(filepath.Join(root, "linked"))
	remote(mono, "https://jinglu:ghp_secret@GitHub.com:443/MakeCindy/Mono.git")
	remote(broken, "https://jinglu:ghp_secret/x@github.com/makecindy/broken")
	want := map[string]string{"proj": "", "mono": "github.com/makecindy/mono", "web": "github.com/makecindy/mono apps/web",
		"linked": "github.com/makecindy/mono", "broken": "", "no-remote": ""}
	wantRepos(t, "first", e.reposOf(t), want)

	// Neither the answer nor the log holds what was in the address besides where the repository is.
	list, err := e.m.Projects(ctx)
	b, _ := json.Marshal(list)
	if err != nil || strings.Contains(string(b), "secret") || strings.Contains(logged.String(), "secret") {
		t.Errorf("the token got out (%v):\n%s\n%s", err, b, logged.String())
	}

	// Answers are kept for a while, so opening several windows does not run git for every project each time.
	remote(mono, "git@github.com:makecindy/moved.git")
	wantRepos(t, "right after a change", e.reposOf(t), want)
	now := time.Now()
	e.m.now = func() time.Time { return now.Add(repoTTL + time.Second) }
	want["mono"], want["linked"], want["web"] = "github.com/makecindy/moved", "github.com/makecindy/moved", "github.com/makecindy/moved apps/web"
	wantRepos(t, "later", e.reposOf(t), want)
	if _, err := git(ctx, mono, nil, "config", "--unset", "remote.origin.url"); err != nil {
		t.Fatal(err)
	}
	e.m.now = func() time.Time { return now.Add(2*repoTTL + 2*time.Second) }
	want["mono"], want["linked"], want["web"] = "", "", ""
	wantRepos(t, "without a remote", e.reposOf(t), want)
}

// A git that hangs must not hold up the project list, nor split a group that was already known.
func TestProjectsDoNotWaitForGit(t *testing.T) {
	e := setup(t)
	remote := func(url string) {
		t.Helper()
		if _, err := git(context.Background(), e.workdir, nil, "config", "remote.origin.url", url); err != nil {
			t.Fatal(err)
		}
	}
	gitRepo(t, e.workdir)
	remote("git@github.com:makecindy/rift.git")
	known := map[string]string{"proj": "github.com/makecindy/rift"}
	wantRepos(t, "while git answers", e.reposOf(t), known)

	slow, path := t.TempDir(), os.Getenv("PATH")
	if err := os.WriteFile(filepath.Join(slow, "git"), []byte("#!/bin/sh\nexec sleep 30\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", slow+string(os.PathListSeparator)+path)
	e.m.repoTimeout = 300 * time.Millisecond
	start := time.Now()
	e.m.now = func() time.Time { return start.Add(repoTTL + time.Second) }
	wantRepos(t, "while git hangs", e.reposOf(t), known)
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("the list took %s", d)
	}

	// It is not asked again right away, or every list would wait for it.
	t.Setenv("PATH", path)
	e.m.repoTimeout = repoTimeout
	remote("git@github.com:makecindy/moved.git")
	wantRepos(t, "right after git hung", e.reposOf(t), known)
	e.m.now = func() time.Time { return start.Add(2*repoTTL + 2*time.Second) }
	wantRepos(t, "later", e.reposOf(t), map[string]string{"proj": "github.com/makecindy/moved"})
}

// A git that cannot even be ended, as on a network disk that is gone, holds up one list only, and is not started again.
func TestProjectsDoNotWaitForAGitThatCannotBeEnded(t *testing.T) {
	e := setup(t)
	gitRepo(t, e.workdir)
	bin, runs := t.TempDir(), filepath.Join(t.TempDir(), "runs")
	fake := filepath.Join(bin, "git")
	// The child keeps the pipe open after the script was killed, so waiting for all of its output takes until it ends.
	script := "#!/bin/sh\n[ \"$1\" = first ] && exit\necho x >> " + runs + "\nsleep 6\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	// A virus scanner may hold up the first run of a new program for longer than the lists below wait.
	if err := exec.Command(fake, "first").Run(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	e.m.repoTimeout = time.Second
	list := func(when string, max time.Duration) {
		t.Helper()
		start := time.Now()
		wantRepos(t, when, e.reposOf(t), map[string]string{"proj": ""})
		if d := time.Since(start); d > max {
			t.Errorf("%s: the list took %s", when, d)
		}
	}
	list("first", 3*time.Second)
	now := time.Now()
	e.m.now = func() time.Time { return now.Add(repoTTL + time.Second) }
	list("while the first is still at it", 500*time.Millisecond)
	if b, err := os.ReadFile(runs); err != nil || strings.Count(string(b), "x") != 1 {
		t.Errorf("git ran %d times (%v), want once", strings.Count(string(b), "x"), err)
	}
}

// On a Mac without the developer tools every git call opens a dialog offering to install them, so a folder outside any
// repository must not cause one.
func TestProjectsOutsideARepositoryDoNotRunGit(t *testing.T) {
	e := setup(t)
	bin, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\ntouch "+ran+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	wantRepos(t, "outside a repository", e.reposOf(t), map[string]string{"proj": ""})
	if exists(t, ran) {
		t.Error("git ran")
	}
	if err := os.Mkdir(filepath.Join(e.workdir, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	e.m.now = func() time.Time { return now.Add(repoTTL + time.Second) }
	e.reposOf(t)
	if !exists(t, ran) {
		t.Error("git did not run in a repository")
	}
}

func TestUpdateProjectGroup(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	with := protocol.ProjectGroup{Mode: protocol.GroupWith, DeviceID: "d_B", Path: "/srv/rift"}
	p, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: e.workdir, Group: &with})
	if err != nil || p.Group != with {
		t.Fatalf("%+v %v", p, err)
	}
	var ue *UserError
	if _, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: e.workdir, Group: &protocol.ProjectGroup{Mode: "same"}}); !errors.As(err, &ue) {
		t.Errorf("an unknown way to group: %v", err)
	}
}
