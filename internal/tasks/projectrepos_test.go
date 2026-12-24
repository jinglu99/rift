package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
	"rift/internal/workdirs"
)

func TestRepoAddress(t *testing.T) {
	for _, c := range []struct{ raw, name string }{
		{"https://github.com/makecindy/rift.git", "rift"},
		{" https://git.example.com:8443/a/b/c/ ", "c"},
		{"git@github.com:makecindy/rift.git", "rift"},
		{"work:rift", "rift"},
		{"ssh://git@github.com:22/makecindy/rift.git", "rift"},
		{"file:///srv/git/rift.git", "rift"},
		{"https://git.example.com/a/新闻.git", "新闻"},
	} {
		got, err := repoAddress(c.raw)
		if err != nil || got.Name != c.name || got.URL != strings.TrimSpace(c.raw) {
			t.Errorf("%q = %+v %v", c.raw, got, err)
		}
	}
	for _, raw := range []string{
		"https://amy:s3cret@github.com/a/b", "https://s3cret@github.com/a/b", "ssh://git:s3cret@github.com/a/b",
		"https://github.com/a/b?token=s3cret", "https://github.com/a/b#s3cret",
		"ext::sh -c s3cret", "ext::s3cret", "--upload-pack=s3cret", "github.com/a/s3cret", "/srv/s3cret", "../s3cret",
		"https://github.com", "https://github.com/", "https://github.com/a/..", "https://github.com/a/.git", "javascript://x/s3cret", "https://github.com/a b",
	} {
		_, err := repoAddress(raw)
		var ue *UserError
		if !errors.As(err, &ue) || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%q = %v, want a refusal that does not repeat it", raw, err)
		}
	}
}

func TestCloneComplaintHidesLogins(t *testing.T) {
	got := cloneComplaint("1\n2\n3\nfatal: unable to access 'https://amy:s3cret@git.example.com/a/': 403\nlast\n", errors.New("exit 128"))
	if strings.Contains(got, "s3cret") || strings.Contains(got, "1\n") || !strings.Contains(got, "https://git.example.com/a/") {
		t.Fatalf("complaint = %q", got)
	}
	if got := cloneComplaint(" ", errors.New("exit 128")); got != "exit 128" {
		t.Fatalf("silent git = %q", got)
	}
}

// groupEnv has a place for new project groups, and git repositories to download named names.
func groupEnv(t *testing.T, names ...string) (*env, []string) {
	t.Helper()
	e, _ := worktreeEnv(t)
	home := realDir(t, filepath.Dir(e.workdir))
	e.m.Close()
	e.opt.GroupRoot = filepath.Join(home, "Rift", "projects")
	e.m = e.newManager(t)
	var urls []string
	for _, n := range names {
		dir := filepath.Join(home, "origins", n)
		gitRepo(t, dir)
		urls = append(urls, "file://"+dir)
	}
	return e, urls
}

func realDir(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// downloaded waits until nothing downloads in the project group at dir any more.
func (e *env) downloaded(t *testing.T, dir string) protocol.Project {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		p, err := e.m.project(context.Background(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(p.Repos, func(r protocol.ProjectRepo) bool { return r.State == protocol.RepoCloning }) {
			return p
		}
	}
	t.Fatal("still downloading")
	return protocol.Project{}
}

func states(p protocol.Project) string {
	var out []string
	for _, r := range p.Repos {
		out = append(out, r.Name+"="+string(r.State))
	}
	return strings.Join(out, " ")
}

func TestNewProjectGroupDownloadsItsRepositories(t *testing.T) {
	e, urls := groupEnv(t, "a", "b")
	ctx := context.Background()
	gone := "file://" + filepath.Join(filepath.Dir(e.workdir), "origins", "later")
	p, err := e.m.AddRepos(ctx, protocol.AddReposRequest{Name: "dev", DefaultBranch: "main", URLs: append(urls, "", gone)})
	if err != nil || !p.MultiRepo || p.Path != filepath.Join(e.opt.GroupRoot, "dev") || p.DefaultBranch != "main" || len(p.Repos) != 3 {
		t.Fatalf("group = %+v %v", p, err)
	}
	p = e.downloaded(t, p.Path)
	if states(p) != "a=ready b=ready later=failed" || !strings.HasPrefix(p.Repos[2].Error, "下载失败：") || p.Repos[2].URL != gone {
		t.Fatalf("after downloading = %+v", p.Repos)
	}
	if readFile(t, filepath.Join(p.Path, "a", "kept.txt")) != "原样\n" {
		t.Fatal("a has no files")
	}

	var ue *UserError
	if _, err := e.m.AddRepos(ctx, protocol.AddReposRequest{Path: p.Path, URLs: urls[:1]}); !errors.As(err, &ue) {
		t.Fatalf("adding what is there = %v", err)
	}
	// A failed one stays wanted over a restart, which tries it again.
	gitRepo(t, strings.TrimPrefix(gone, "file://"))
	e.m.Close()
	e.m = e.newManager(t)
	if p = e.downloaded(t, p.Path); states(p) != "a=ready b=ready later=ready" {
		t.Fatalf("after a restart = %+v", p.Repos)
	}
	if left := e.wd.Clones(); len(left) != 0 {
		t.Fatalf("still wanted: %v", left)
	}
	ents, _ := os.ReadDir(p.Path)
	if len(ents) != 3 {
		t.Fatalf("the group holds %v", ents)
	}
}

func TestDownloadedRepositoryIsNeverMissing(t *testing.T) {
	e, _ := groupEnv(t, "a")
	dir := e.workdir
	listed := func() string {
		p := protocol.Project{Path: dir, MultiRepo: true}
		e.m.repoMu.Lock()
		defer e.m.repoMu.Unlock()
		e.m.addGroupRepos(&p, e.m.repoCache[dir])
		return states(p)
	}
	// The folder is being read, and was looked at before b got its name there.
	before := projectRepo{repos: []string{"a"}}
	e.m.repoCache[dir] = &projectRepo{repos: []string{"a"}}
	e.m.repoArrived(dir, "b")
	if got := listed(); got != "a=ready b=ready" {
		t.Errorf("while the folder is read: %s", got)
	}
	e.m.repoCache[dir].take(before)
	if got := listed(); got != "a=ready b=ready" {
		t.Errorf("once it is read: %s", got)
	}
}

func TestRetryAndRemoveAFailedRepository(t *testing.T) {
	e, urls := groupEnv(t, "a")
	ctx := context.Background()
	home := filepath.Join(filepath.Dir(e.workdir), "origins")
	b, c := "file://"+filepath.Join(home, "b"), "file://"+filepath.Join(home, "c")
	p, err := e.m.AddRepos(ctx, protocol.AddReposRequest{Name: "dev", URLs: []string{urls[0], b, c}})
	if err != nil {
		t.Fatal(err)
	}
	if p = e.downloaded(t, p.Path); states(p) != "a=ready b=failed c=failed" {
		t.Fatalf("group = %+v", p.Repos)
	}
	gitRepo(t, filepath.Join(home, "b"))
	if _, err := e.m.AddRepos(ctx, protocol.AddReposRequest{Path: p.Path, URLs: []string{b}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.RemoveRepo(ctx, protocol.RemoveRepoRequest{Path: p.Path, Name: "c"}); err != nil {
		t.Fatal(err)
	}
	if p = e.downloaded(t, p.Path); states(p) != "a=ready b=ready" {
		t.Fatalf("group = %+v", p.Repos)
	}
	var ue *UserError
	if _, err := e.m.RemoveRepo(ctx, protocol.RemoveRepoRequest{Path: p.Path, Name: "a"}); !errors.As(err, &ue) {
		t.Fatalf("removing a downloaded repository = %v", err)
	}
	if _, err := os.Stat(filepath.Join(p.Path, "a")); err != nil {
		t.Fatal("the downloaded repository was deleted")
	}
	// One repository left is still a group when it was made as one.
	if err := os.RemoveAll(filepath.Join(p.Path, "b")); err != nil {
		t.Fatal(err)
	}
	if p, err = e.m.project(ctx, p.Path); err != nil || !p.MultiRepo {
		t.Fatalf("group = %+v %v", p, err)
	}
}

func TestRemovingAProjectGroupStopsItsDownloads(t *testing.T) {
	e, urls := groupEnv(t, "a")
	for range maxClones {
		e.m.cloneSlot <- struct{}{}
	}
	p, err := e.m.AddRepos(context.Background(), protocol.AddReposRequest{Name: "dev", URLs: urls})
	if err != nil || states(p) != "a=cloning" {
		t.Fatalf("group = %+v %v", p, err)
	}
	if opts, err := e.m.WorktreeOptions(context.Background(), Creator{}, p.Path); err != nil || opts.OK || opts.Repos[0].Reason != "正在下载" {
		t.Fatalf("options while downloading = %+v %v", opts, err)
	}
	job := e.m.clones[p.Path]["a"]
	list, err := e.m.RemoveProject(p.Path)
	if err != nil || slices.Contains(list, p.Path) || len(e.m.clones) != 0 || len(e.wd.Clones()) != 0 {
		t.Fatalf("after removing: %v %v %v", list, err, e.m.clones)
	}
	select {
	case <-job.done:
	default:
		t.Fatal("still waiting to download")
	}
	if _, err := os.Stat(p.Path); err != nil {
		t.Fatal("the folder was deleted")
	}
	for range maxClones {
		<-e.m.cloneSlot
	}
}

func TestAddReposRefuses(t *testing.T) {
	e, urls := groupEnv(t, "a")
	other := filepath.Join(filepath.Dir(e.workdir), "elsewhere", "a")
	gitRepo(t, other)
	for name, req := range map[string]protocol.AddReposRequest{
		"no address":        {Name: "g"},
		"no name":           {URLs: urls},
		"a path as name":    {Name: "../g", URLs: urls},
		"a hidden name":     {Name: ".g", URLs: urls},
		"two of one name":   {Name: "g", URLs: []string{urls[0], "file://" + other}},
		"a bad branch":      {Name: "g", URLs: urls, DefaultBranch: "--upload-pack=x"},
		"inside a git repo": {Name: "g", URLs: urls, Parent: e.workdir},
		"a relative folder": {Name: "g", URLs: urls, Parent: "x"},
		"a missing folder":  {Name: "g", URLs: urls, Parent: filepath.Join(e.workdir, "nope")},
		"among worktrees":   {Name: "g", URLs: urls, Parent: mkdir(t, e.opt.WorktreeRoot)},
		"an existing one":   {Name: "origins", URLs: urls, Parent: filepath.Dir(e.workdir)},
		"a plain project":   {Path: e.workdir, URLs: urls},
		"not a project":     {Path: filepath.Dir(e.workdir), URLs: urls},
	} {
		var ue *UserError
		if p, err := e.m.AddRepos(context.Background(), req); !errors.As(err, &ue) {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
	if dirs := e.wd.All(); len(dirs) != 1 {
		t.Fatalf("projects = %v", dirs)
	}
}

func mkdir(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestWhichProjectsAreGroups(t *testing.T) {
	e, _ := groupEnv(t)
	home := realDir(t, filepath.Dir(e.workdir))
	two := mkdir(t, filepath.Join(home, "two"))
	for _, n := range []string{"b", "a", ".hidden"} {
		gitRepo(t, filepath.Join(two, n))
	}
	mkdir(t, filepath.Join(two, "docs"))
	if err := os.Symlink(e.workdir, filepath.Join(two, "linked")); err != nil {
		t.Fatal(err)
	}
	one := mkdir(t, filepath.Join(home, "one"))
	gitRepo(t, filepath.Join(one, "a"))
	// A repository that happens to have others inside is a repository.
	gitRepo(t, filepath.Join(e.workdir, "x"))
	gitRepo(t, filepath.Join(e.workdir, "y"))
	for _, d := range []string{one, two} {
		if _, err := e.wd.Add(d); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[string]string{two: "a=ready b=ready", one: "", e.workdir: ""} {
		p, err := e.m.project(context.Background(), realDir(t, dir))
		if err != nil || p.MultiRepo != (want != "") || states(p) != want {
			t.Errorf("%s = %+v %v", dir, p, err)
		}
	}
}

func TestProjectSettingsKeepWhatTheyDoNotName(t *testing.T) {
	e, _ := groupEnv(t)
	ctx := context.Background()
	branch := " release/1 "
	dir := e.wd.All()[0]
	p, err := e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: dir, DefaultBranch: &branch})
	if err != nil || p.DefaultBranch != "release/1" {
		t.Fatalf("set = %+v %v", p, err)
	}
	if err := e.wd.PutClones(dir, []workdirs.Clone{{Name: "a", URL: "u"}}); err != nil {
		t.Fatal(err)
	}
	if p, err = e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: dir, Name: "n"}); err != nil || p.DefaultBranch != "release/1" || len(e.wd.Clones()) != 1 {
		t.Fatalf("an older client's save = %+v %v", p, err)
	}
	branch = "-x"
	var ue *UserError
	if _, err = e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: dir, DefaultBranch: &branch}); !errors.As(err, &ue) {
		t.Fatalf("a bad branch = %v", err)
	}
	branch = ""
	if p, err = e.m.UpdateProject(ctx, protocol.UpdateProjectRequest{Path: dir, DefaultBranch: &branch}); err != nil || p.DefaultBranch != "" {
		t.Fatalf("clear = %+v %v", p, err)
	}
}
