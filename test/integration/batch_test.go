package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newBatchRepo is a landRepo with three branches, one, two and three, each changing a file of its own, and a worktree
// for two.
func newBatchRepo(t *testing.T) *e2eCIRepo {
	t.Helper()
	r := newLandRepo(t)
	for _, b := range []string{"one", "two", "three"} {
		r.git(r.work, "checkout", "-q", "-b", b, "origin/dev")
		r.commitFile(r.work, b+".txt", b+"\n")
	}
	r.git(r.work, "checkout", "-q", "feature")
	r.git(r.work, "worktree", "add", "-q", r.tree(), "two")
	return r
}

func (r *e2eCIRepo) tree() string { return filepath.Join(r.root, "two") }

func (r *e2eCIRepo) batch(branches string, env ...string) (string, error) {
	return r.scriptWith("batch.sh", strings.Fields(branches), append([]string{"STUB_GH_RUN=501"}, env...)...)
}

// left lists what a batch may have left behind.
func (r *e2eCIRepo) left() (out []string) {
	r.t.Helper()
	if n := strings.Count(r.git(r.work, "worktree", "list", "--porcelain"), "worktree "); n != 2 {
		out = append(out, fmt.Sprintf("%d worktrees", n))
	}
	if _, err := os.Stat(filepath.Join(r.work, ".git", "rift-batch.lock")); err == nil {
		out = append(out, "the lock")
	}
	return out
}

// make batch puts branches on dev together, with one CI run for all of them (decision 0205).
func TestBatchPushesAllAtOnce(t *testing.T) {
	r := newBatchRepo(t)
	r.landOnDev("other.txt", "theirs\n")
	before := map[string]string{}
	for _, b := range []string{"feature", "one", "two", "three"} {
		before[b] = r.rev(r.work, b)
	}
	base := r.rev(r.origin, "dev")
	out, err := r.batch("one two three")
	if err != nil {
		t.Fatalf("batch: %v\n%s", err, out)
	}
	for _, f := range []string{"one.txt", "two.txt", "three.txt", "other.txt"} {
		r.git(r.origin, "cat-file", "-e", "dev:"+f)
	}
	r.git(r.origin, "merge-base", "--is-ancestor", base, "dev")
	if n := len(r.pushedCIRefs()); n != 1 {
		t.Errorf("%d CI runs for one batch", n)
	}
	for b, c := range before {
		if got := r.rev(r.work, b); got != c {
			t.Errorf("%s moved from %s to %s", b, c, got)
		}
	}
	if got := strings.TrimSpace(r.git(r.work, "branch", "--show-current")); got != "feature" {
		t.Errorf("the working tree is on %q", got)
	}
	if l := r.left(); len(l) > 0 {
		t.Errorf("left behind: %v", l)
	}
	if out, err := r.batch("one two"); err == nil || !strings.Contains(out, "没有要合的改动") {
		t.Errorf("a second time: %v\n%s", err, out)
	}
}

// What passed is not checked again when only the push went wrong.
func TestBatchThatPassedIsNotCheckedAgain(t *testing.T) {
	r := newBatchRepo(t)
	red := []string{"STUB_GH_RUN=601", "STUB_GH_JOBS=go completed failure 7"}
	if out, err := r.batch("one two", red...); err == nil || !strings.Contains(out, "失败：go") {
		t.Fatalf("pushed onto a failed dev: %v\n%s", err, out)
	}
	if out, err := r.batch("one two"); err != nil {
		t.Fatalf("batch: %v\n%s", err, out)
	}
	if n := len(r.pushedCIRefs()); n != 1 {
		t.Errorf("%d CI runs", n)
	}
}

func TestBatchStops(t *testing.T) {
	tests := []struct {
		name     string
		setup    func(r *e2eCIRepo)
		branches string
		env      []string
		wantIn   []string
		checks   int
	}{
		{name: "none named", wantIn: []string{"BRANCHES="}},
		{name: "no such branch", branches: "one nope", wantIn: []string{"没有这个分支：nope"}},
		{name: "two branches in conflict", branches: "one three clash", setup: func(r *e2eCIRepo) {
			r.git(r.work, "checkout", "-q", "-b", "clash", "origin/dev")
			r.commitFile(r.work, "one.txt", "otherwise\n")
			r.git(r.work, "checkout", "-q", "feature")
		}, wantIn: []string{"「clash」和「one」冲突", "one.txt"}},
		{name: "a conflict with dev", branches: "three one", setup: func(r *e2eCIRepo) {
			r.landOnDev("one.txt", "theirs\n")
		}, wantIn: []string{"「one」和 dev 冲突", "one.txt"}},
		{name: "a file not committed yet", branches: "one two", setup: func(r *e2eCIRepo) {
			r.write(r.tree(), "forgotten.txt", "x\n")
		}, wantIn: []string{"「two」还有没提交的改动"}},
		{name: "CI failed", branches: "one two", env: []string{"STUB_CI_EXIT=1"}, wantIn: []string{"没通过检查", "one two"}, checks: 1},
		{name: "a branch changed during CI", branches: "one two", setup: func(r *e2eCIRepo) {
			writeExec(r.t, filepath.Join(r.scripts, "ci-watch.sh"), "#!/bin/sh\ngit -C \""+r.tree()+"\" commit -q --allow-empty -m later\n")
		}, wantIn: []string{"检查期间「two」又变了"}, checks: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newBatchRepo(t)
			if tt.setup != nil {
				tt.setup(r)
			}
			dev := r.rev(r.origin, "dev")
			out, err := r.batch(tt.branches, tt.env...)
			if err == nil {
				t.Fatalf("batch passed:\n%s", out)
			}
			for _, w := range tt.wantIn {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q:\n%s", w, out)
				}
			}
			if got := r.rev(r.origin, "dev"); got != dev {
				t.Errorf("dev moved to %s", got)
			}
			if n := len(r.pushedCIRefs()); n != tt.checks {
				t.Errorf("%d CI runs, want %d", n, tt.checks)
			}
			if l := r.left(); len(l) > 0 {
				t.Errorf("left behind: %v", l)
			}
		})
	}
}

// Of two batches at once the later one is turned away; one that was killed is not waited for.
func TestOneBatchAtATime(t *testing.T) {
	r := newBatchRepo(t)
	started, goOn := filepath.Join(r.root, "started"), filepath.Join(r.root, "go-on")
	writeExec(t, filepath.Join(r.scripts, "ci-watch.sh"), "#!/bin/sh\ntouch \""+started+"\"\nfor i in $(seq 300); do [ ! -e \""+goOn+"\" ] || exit 0; sleep 0.05; done\nexit 1\n")
	type result struct {
		out string
		err error
	}
	first := make(chan result, 1)
	go func() {
		out, err := r.batch("one two")
		first <- result{out, err}
	}()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the first batch did not get to CI")
		}
	}
	out, err := r.batch("three")
	if err == nil || !strings.Contains(out, "另一批正在合并和检查：one two") {
		t.Errorf("the second: %v\n%s", err, out)
	}
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if f := <-first; f.err != nil {
		t.Fatalf("the first: %v\n%s", f.err, f.out)
	}
	r.write(filepath.Join(r.work, ".git"), "rift-batch.lock", "99999999\n/nowhere\none\n")
	if out, err := r.batch("three"); err != nil {
		t.Errorf("after one that was killed: %v\n%s", err, out)
	}
}
