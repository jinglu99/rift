package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// e2eCIRepo is a throwaway clone whose origin is a local bare repo with a dev branch, set up to run
// scripts/e2e-ci.sh, scripts/land.sh and scripts/batch.sh against a stub gh and a stub ci-watch.sh.
type e2eCIRepo struct {
	t       *testing.T
	root    string
	origin  string
	work    string
	scripts string
	env     []string
}

func newE2ECIRepo(t *testing.T) *e2eCIRepo {
	t.Helper()
	root := t.TempDir()
	r := &e2eCIRepo{
		t:       t,
		root:    root,
		origin:  filepath.Join(root, "origin.git"),
		work:    filepath.Join(root, "work"),
		scripts: filepath.Join(root, "scripts"),
	}
	bin := filepath.Join(root, "bin")
	for _, d := range []string{bin, r.scripts, r.work} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r.env = append(os.Environ(),
		"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	)

	for _, name := range []string{"e2e-ci.sh", "land.sh", "batch.sh", "ci-change.sh"} {
		src, err := os.ReadFile(filepath.Join("../../scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		writeExec(t, filepath.Join(r.scripts, name), string(src))
	}
	writeExec(t, filepath.Join(r.scripts, "ci-watch.sh"), "#!/bin/sh\necho \"watch $1 $2\"\nexit ${STUB_CI_EXIT:-0}\n")
	writeExec(t, filepath.Join(bin, "gh"), stubGH)
	r.env = append(r.env, "STUB_GH_LOG="+filepath.Join(root, "gh.log"), "RIFT_CI_POLL=0.02", "RIFT_CI_PUSH_WAIT=1")

	r.git(root, "init", "-q", "--bare", r.origin)
	// Records every ref pushed to origin, so a run that was stopped can be shown to have pushed nothing.
	writeExec(t, filepath.Join(r.origin, "hooks", "update"), "#!/bin/sh\n[ \"$3\" = 0000000000000000000000000000000000000000 ] || echo \"$1\" >> \"$GIT_DIR/pushed.log\"\n")
	r.git(r.work, "init", "-q", "-b", "feature")
	r.git(r.work, "remote", "add", "origin", r.origin)
	r.commit(r.work, "base")
	r.git(r.work, "push", "-q", "origin", "HEAD:refs/heads/dev")
	r.git(r.work, "fetch", "-q", "origin")
	r.commit(r.work, "feature work")
	return r
}

// stubGH logs its calls; STUB_GH_RUN is the run every list finds and STUB_GH_JOBS the jobs of that run.
const stubGH = `#!/bin/sh
echo "$*" >> "$STUB_GH_LOG"
case "$1 $2" in
"run list") echo "$STUB_GH_RUN" ;;
"run view") echo "$STUB_GH_JOBS" ;;
esac
`

func writeExec(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (r *e2eCIRepo) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = r.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func (r *e2eCIRepo) commit(dir, msg string) {
	r.t.Helper()
	r.git(dir, "commit", "-q", "--allow-empty", "-m", msg)
}

func (r *e2eCIRepo) write(dir, file, body string) {
	r.t.Helper()
	path := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// commitFile commits body as the content of file.
func (r *e2eCIRepo) commitFile(dir, file, body string) {
	r.t.Helper()
	r.write(dir, file, body)
	r.git(dir, "add", "-A")
	r.git(dir, "commit", "-q", "-m", "change "+file)
}

// advanceDev pushes a commit to origin's dev from another clone, as a parallel task would.
func (r *e2eCIRepo) advanceDev(msg string) {
	r.t.Helper()
	other := filepath.Join(r.root, "other")
	r.git(r.root, "clone", "-q", "-b", "dev", r.origin, other)
	r.commit(other, msg)
	r.git(other, "push", "-q", "origin", "HEAD:dev")
}

func (r *e2eCIRepo) run(extraEnv ...string) (string, error) {
	r.t.Helper()
	return r.script("e2e-ci.sh", extraEnv...)
}

func (r *e2eCIRepo) script(name string, extraEnv ...string) (string, error) {
	r.t.Helper()
	return r.scriptWith(name, nil, extraEnv...)
}

func (r *e2eCIRepo) scriptWith(name string, args []string, extraEnv ...string) (string, error) {
	r.t.Helper()
	cmd := exec.Command(filepath.Join(r.scripts, name), args...)
	cmd.Dir = r.work
	cmd.Env = append(append([]string{}, r.env...), extraEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *e2eCIRepo) pushedCIRefs() []string {
	b, err := os.ReadFile(filepath.Join(r.origin, "pushed.log"))
	if err != nil && !os.IsNotExist(err) {
		r.t.Fatal(err)
	}
	var refs []string
	for l := range strings.FieldsSeq(string(b)) {
		if strings.HasPrefix(l, "refs/heads/ci-e2e/") {
			refs = append(refs, l)
		}
	}
	return refs
}

func TestE2ECIScriptChecksDevBase(t *testing.T) {
	tests := []struct {
		name      string
		devMoved  bool
		env       []string
		wantOK    bool
		wantInOut []string
	}{
		{name: "base is latest dev", wantOK: true, wantInOut: []string{"watch ci-e2e/feature-"}},
		{
			name: "dev moved", devMoved: true,
			wantInOut: []string{"dev 上有 1 个新提交", "parallel task landed", "STALE=1"},
		},
		{
			name: "dev moved, stale base allowed", devMoved: true, env: []string{"RIFT_CI_STALE=1"},
			wantOK: true, wantInOut: []string{"watch ci-e2e/feature-"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newE2ECIRepo(t)
			if tt.devMoved {
				r.advanceDev("parallel task landed")
			}
			out, err := r.run(tt.env...)
			if tt.wantOK != (err == nil) {
				t.Fatalf("wantOK=%v, err=%v\n%s", tt.wantOK, err, out)
			}
			for _, s := range tt.wantInOut {
				if !strings.Contains(out, s) {
					t.Errorf("output lacks %q:\n%s", s, out)
				}
			}
			pushed := r.pushedCIRefs()
			if tt.wantOK && len(pushed) != 1 {
				t.Errorf("want one ci-e2e branch pushed, got %v", pushed)
			}
			if !tt.wantOK && len(pushed) != 0 {
				t.Errorf("stopped run pushed %v", pushed)
			}
			if left := r.git(r.work, "ls-remote", "origin", "refs/heads/ci-e2e/*"); left != "" {
				t.Errorf("temporary branch not deleted: %s", left)
			}
		})
	}
}

// GitHub starts a run by itself when the push brings code it has not seen; a second one started by hand would
// only compete with it for machines (decision 0164).
func TestE2ECIScriptStartsARunOnlyWhenThePushStartedNone(t *testing.T) {
	tests := []struct {
		name         string
		uncommitted  bool
		pushRun      string
		wantDispatch bool
	}{
		{name: "everything committed, the push started a run", pushRun: "501"},
		{name: "everything committed, the push started none", wantDispatch: true},
		{name: "the snapshot itself changes code", uncommitted: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newE2ECIRepo(t)
			if tt.uncommitted {
				r.write(r.work, "code.txt", "x\n")
			}
			out, err := r.run("STUB_GH_RUN=" + tt.pushRun)
			if err != nil {
				t.Fatalf("e2e-ci: %v\n%s", err, out)
			}
			log, _ := os.ReadFile(filepath.Join(r.root, "gh.log"))
			if got := strings.Contains(string(log), "workflow run ci.yml"); got != tt.wantDispatch {
				t.Errorf("started a run by hand = %v, want %v. gh calls:\n%s", got, tt.wantDispatch, log)
			}
		})
	}
}
