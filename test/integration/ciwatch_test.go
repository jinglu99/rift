package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ciWatchRepo is a clone of a local bare repo with a dev branch. scripts/ci-watch.sh runs in the clone with the
// stand-in gh built from test/fake-gh first on PATH, which answers from a file of CI runs the test rewrites.
type ciWatchRepo struct {
	t      *testing.T
	root   string
	origin string
	work   string
	other  string // a second clone, for pushes to dev made while the script runs
	runs   string
	log    string
	out    string
	script string
	env    []string
	shas   []string // every commit made, oldest first
}

// buildFakeGH builds test/fake-gh once for a test; it keeps no state of its own, so every ciWatchRepo of the
// test can put the same binary first on PATH.
func buildFakeGH(t *testing.T) string {
	t.Helper()
	gh := filepath.Join(t.TempDir(), "gh")
	if out, err := exec.Command("go", "build", "-o", gh, "rift/test/fake-gh").CombinedOutput(); err != nil {
		t.Fatalf("build fake-gh: %v\n%s", err, out)
	}
	return gh
}

func newCiWatchRepo(t *testing.T, gh string) *ciWatchRepo {
	t.Helper()
	root := t.TempDir()
	r := &ciWatchRepo{
		t:      t,
		root:   root,
		origin: filepath.Join(root, "origin.git"),
		work:   filepath.Join(root, "work"),
		runs:   filepath.Join(root, "runs.json"),
		log:    filepath.Join(root, "gh.log"),
		out:    filepath.Join(root, "ci-watch.out"),
	}
	script, err := filepath.Abs("../../scripts/ci-watch.sh")
	if err != nil {
		t.Fatal(err)
	}
	r.script = script
	r.env = append(os.Environ(),
		"PATH="+filepath.Dir(gh)+string(os.PathListSeparator)+os.Getenv("PATH"),
		"FAKE_GH_RUNS="+r.runs, "FAKE_GH_LOG="+r.log,
		// Look often and give up after three seconds instead of after five minutes.
		"RIFT_CI_POLL=0.02", "RIFT_CI_WAIT=3",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
	)
	r.setRuns()
	r.git(root, "init", "-q", "--bare", r.origin)
	r.git(root, "init", "-q", "-b", "main", r.work)
	r.git(r.work, "remote", "add", "origin", r.origin)
	return r
}

func (r *ciWatchRepo) git(dir string, args ...string) string {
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

// push puts new commits on dev, one per letter of kinds: "c" changes code, "d" changes only docs and "g" only
// the designs in design/, which GitHub starts no CI for (decisions 0113, 0128); a space ends a push.
func (r *ciWatchRepo) push(kinds string) {
	r.t.Helper()
	r.pushFrom(r.work, kinds)
}

// pushFrom does what push does from another clone, so the pushes reach the running script as someone else's.
func (r *ciWatchRepo) pushFrom(dir, kinds string) {
	r.t.Helper()
	for _, p := range strings.Fields(kinds) {
		for _, kind := range p {
			file := filepath.Join(dir, "code.txt")
			switch kind {
			case 'd':
				file = filepath.Join(dir, "docs", "notes.md")
			case 'g':
				file = filepath.Join(dir, "design", "artboard", "ui", "canvas.json")
			}
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				r.t.Fatal(err)
			}
			f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				r.t.Fatal(err)
			}
			fmt.Fprintln(f, len(r.shas)+1)
			f.Close()
			r.git(dir, "add", "-A")
			r.git(dir, "commit", "-q", "-m", fmt.Sprintf("commit %d (%c)", len(r.shas)+1, kind))
			r.shas = append(r.shas, strings.TrimSpace(r.git(dir, "rev-parse", "HEAD")))
		}
		r.git(dir, "push", "-q", "origin", "HEAD:refs/heads/dev")
	}
}

// someoneElse returns a second clone of dev.
func (r *ciWatchRepo) someoneElse() string {
	if r.other == "" {
		r.other = filepath.Join(r.root, "other")
		r.git(r.root, "clone", "-q", "-b", "dev", r.origin, r.other)
	}
	return r.other
}

// ciRun is one CI run the stand-in knows of; an empty conclusion means it is still running, unless it is being
// cancelled: GitHub has ended its jobs as cancelled and gives the run its conclusion a moment later.
type ciRun struct {
	ID         int64  `json:"id"`
	Commit     string `json:"commit"`
	Branch     string `json:"branch"`
	Conclusion string `json:"conclusion"`
	Cancelling bool   `json:"cancelling,omitempty"`
	MacSkipped bool   `json:"mac_skipped,omitempty"`
}

// runSpec names a run by the commit it ran on, counted from the first commit.
type runSpec struct {
	id         int64
	commit     int
	branch     string
	conclusion string
	cancelling bool
	macSkipped bool
}

// passed is a run that ended well.
func passed(id int64, commit int, branch string) runSpec {
	return runSpec{id: id, commit: commit, branch: branch, conclusion: "success"}
}

func (r *ciWatchRepo) setRuns(specs ...runSpec) {
	r.t.Helper()
	runs := make([]ciRun, 0, len(specs))
	for _, s := range specs {
		runs = append(runs, ciRun{ID: s.id, Commit: r.shas[s.commit-1], Branch: s.branch, Conclusion: s.conclusion,
			Cancelling: s.cancelling, MacSkipped: s.macSkipped})
	}
	b, err := json.Marshal(runs)
	if err != nil {
		r.t.Fatal(err)
	}
	// Replaced in one step: the script may be reading it.
	if err := os.WriteFile(r.runs+".new", b, 0o644); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Rename(r.runs+".new", r.runs); err != nil {
		r.t.Fatal(err)
	}
}

type watching struct {
	r   *ciWatchRepo
	ctx context.Context
	cmd *exec.Cmd
}

// start runs scripts/ci-watch.sh on dev; it is stopped after half a minute, which no case needs.
func (r *ciWatchRepo) start(env ...string) *watching {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	r.t.Cleanup(cancel)
	out, err := os.Create(r.out)
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "bash", r.script, "dev")
	cmd.Dir = r.work
	cmd.Env = append(append([]string{}, r.env...), env...)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	return &watching{r: r, ctx: ctx, cmd: cmd}
}

// finish waits for the script and returns what it printed.
func (w *watching) finish() (string, error) {
	w.r.t.Helper()
	err := w.cmd.Wait()
	b, _ := os.ReadFile(w.r.out)
	if w.ctx.Err() != nil {
		return string(b), fmt.Errorf("ci-watch did not end in 30 s")
	}
	return string(b), err
}

// awaitCalls waits until the script has made n gh calls containing s.
func (r *ciWatchRepo) awaitCalls(n int, s string) {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		b, _ := os.ReadFile(r.log)
		if strings.Count(string(b), s) >= n {
			return
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("ci-watch made fewer than %d gh calls with %q in 10 s. Calls:\n%s", n, s, b)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func runURL(id int64) string {
	return fmt.Sprintf("CI：https://github.com/example/rift/actions/runs/%d", id)
}

// A push that changes code anywhere gets a CI run on its last commit, docs-only or not; a push that changes
// only docs gets none, and the run of a commit with the same code answers (decisions 0113, 0127).
func TestCiWatchFindsTheRunThatAnswersForTheTip(t *testing.T) {
	tests := []struct {
		name   string
		pushes string
		runs   []runSpec
		wantID int64 // the run the script must report
		reused int   // …saying that it reuses the result of this commit; 0 for none
	}{
		{
			name: "a push that changed code", pushes: "c",
			runs:   []runSpec{passed(101, 1, "dev")},
			wantID: 101,
		},
		{
			name: "a push that changed code and ended in docs", pushes: "cd",
			runs:   []runSpec{passed(102, 2, "dev")},
			wantID: 102,
		},
		{
			name: "a later push of docs only", pushes: "c d",
			runs:   []runSpec{passed(103, 1, "dev")},
			wantID: 103, reused: 1,
		},
		{
			name: "docs pushed on top of docs", pushes: "cd d",
			runs:   []runSpec{passed(104, 2, "dev")},
			wantID: 104, reused: 2,
		},
		{
			name: "a later push of designs only", pushes: "c g",
			runs:   []runSpec{passed(108, 1, "dev")},
			wantID: 108, reused: 1,
		},
		{
			name: "the run of the same code is on another branch", pushes: "cd",
			runs:   []runSpec{passed(105, 1, "feature")},
			wantID: 105, reused: 1,
		},
		{
			name: "the tip's own run comes before an older one", pushes: "cd",
			runs:   []runSpec{passed(106, 1, "feature"), passed(107, 2, "dev")},
			wantID: 107,
		},
	}
	gh := buildFakeGH(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newCiWatchRepo(t, gh)
			r.push(tt.pushes)
			r.setRuns(tt.runs...)
			out, err := r.start().finish()
			if err != nil {
				t.Fatalf("ci-watch: %v\n%s", err, out)
			}
			if !strings.Contains(out, runURL(tt.wantID)) {
				t.Errorf("want run %d to answer for the tip:\n%s", tt.wantID, out)
			}
			if got := strings.Contains(out, "沿用它的 CI 结果"); got != (tt.reused > 0) {
				t.Errorf("reused an earlier result = %v, want %v:\n%s", got, tt.reused > 0, out)
			}
			if tt.reused > 0 && !strings.Contains(out, "代码和 "+r.shas[tt.reused-1][:7]+" 相同") {
				t.Errorf("want %s named as the commit whose result is reused:\n%s", r.shas[tt.reused-1][:7], out)
			}
		})
	}
}

func TestCiWatchGivesUpWhenNoRunAnswers(t *testing.T) {
	tests := []struct {
		name   string
		runs   []runSpec
		wantIn []string
	}{
		{
			name:   "no run at all",
			wantIn: []string{"只改了文档和设计稿", "gh workflow run ci.yml --ref dev"},
		},
		{
			name:   "the run of the same code was cancelled",
			runs:   []runSpec{{id: 111, commit: 1, branch: "dev", conclusion: "cancelled"}},
			wantIn: []string{"被取消过", "gh workflow run ci.yml --ref dev"},
		},
	}
	gh := buildFakeGH(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newCiWatchRepo(t, gh)
			r.push("c d")
			r.setRuns(tt.runs...)
			out, err := r.start("RIFT_CI_WAIT=1").finish()
			if err == nil {
				t.Fatalf("ci-watch passed:\n%s", out)
			}
			want := append([]string{"等了 1 秒还没有等到 dev（" + r.shas[1][:7] + "）的 CI 运行"}, tt.wantIn...)
			for _, s := range want {
				if !strings.Contains(out, s) {
					t.Errorf("output lacks %q:\n%s", s, out)
				}
			}
			// A cancelled run on an earlier commit is no newer push: the branch did not move.
			if strings.Contains(out, "有更新的提交") {
				t.Errorf("took a cancelled run for a newer push:\n%s", out)
			}
		})
	}
}

// A newer push to the branch cancels the run being watched; the script then waits for the newer tip's run. GitHub
// ends the jobs of the cancelled run before the run itself says it was cancelled, and the script must not take that
// moment for a run that ended.
func TestCiWatchFollowsANewerPush(t *testing.T) {
	tests := []struct {
		name       string
		newer      string // what the newer push adds
		cancelling bool   // the old run stays at the moment its jobs ended and it has no conclusion yet
	}{
		{name: "a commit that changed code", newer: "c"},
		{name: "code and then docs", newer: "cd"},
		{name: "jobs cancelled before the run says so", newer: "c", cancelling: true},
	}
	gh := buildFakeGH(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newCiWatchRepo(t, gh)
			r.push("c")
			r.setRuns(runSpec{id: 201, commit: 1, branch: "dev"})
			w := r.start()
			r.awaitCalls(2, "run view 201 --json jobs")
			// The newer push lands; GitHub lists its run a moment later.
			r.pushFrom(r.someoneElse(), tt.newer)
			old := runSpec{id: 201, commit: 1, branch: "dev", conclusion: "cancelled"}
			if tt.cancelling {
				old = runSpec{id: 201, commit: 1, branch: "dev", cancelling: true}
			}
			r.setRuns(old)
			tip := r.shas[len(r.shas)-1]
			r.awaitCalls(2, "--commit "+tip)
			r.setRuns(old, passed(202, len(r.shas), "dev"))
			out, err := w.finish()
			if err != nil {
				t.Fatalf("ci-watch: %v\n%s", err, out)
			}
			for _, s := range []string{"dev 上有更新的提交 " + tip[:7] + "，旧的这轮已被取消，改等它的 CI", runURL(202)} {
				if !strings.Contains(out, s) {
					t.Errorf("output lacks %q:\n%s", s, out)
				}
			}
			if strings.Contains(out, "沿用它的 CI 结果") {
				t.Errorf("the tip's own run should answer:\n%s", out)
			}
		})
	}
}

// make e2e-ci waits for the run of its own snapshot and never for an earlier commit's (RIFT_CI_EXACT).
func TestCiWatchExactWaitsForTheTipItself(t *testing.T) {
	gh := buildFakeGH(t)
	for _, onTip := range []bool{false, true} {
		t.Run(fmt.Sprintf("run on the tip itself: %v", onTip), func(t *testing.T) {
			r := newCiWatchRepo(t, gh)
			r.push("c d")
			commit, id := 1, int64(301)
			if onTip {
				commit, id = 2, 302
			}
			r.setRuns(passed(id, commit, "dev"))
			out, err := r.start("RIFT_CI_EXACT=1", "RIFT_CI_WAIT=1").finish()
			if onTip {
				if err != nil || !strings.Contains(out, runURL(302)) {
					t.Errorf("want the tip's run to answer, err=%v:\n%s", err, out)
				}
			} else if err == nil || !strings.Contains(out, "等了 1 秒还没有等到 dev（"+r.shas[1][:7]+"）的 CI 运行") {
				t.Errorf("want the earlier commit's run refused, err=%v:\n%s", err, out)
			}
		})
	}
}

// Only dev and main run e2e-macos (decision 0164): elsewhere GitHub reports it as skipped, which holds nothing up.
func TestCiWatchPassesWithoutMacOSWhereItIsNotRun(t *testing.T) {
	r := newCiWatchRepo(t, buildFakeGH(t))
	r.push("c")
	r.setRuns(runSpec{id: 401, commit: 1, branch: "dev", conclusion: "success", macSkipped: true})
	out, err := r.start().finish()
	if err != nil {
		t.Fatalf("ci-watch: %v\n%s", err, out)
	}
	if !strings.Contains(out, "开发分支不跑 macOS e2e") || strings.Contains(out, "没分到机器") {
		t.Errorf("want macOS e2e reported as left out, not as short of a machine:\n%s", out)
	}
}
