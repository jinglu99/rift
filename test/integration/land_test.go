package integration

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const numbered = "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\n"

// newLandRepo is an e2eCIRepo whose dev has code.txt and whose branch changes the end of it.
func newLandRepo(t *testing.T) *e2eCIRepo {
	t.Helper()
	r := newE2ECIRepo(t)
	r.git(r.work, "reset", "-q", "--hard", "origin/dev")
	r.commitFile(r.work, "code.txt", numbered)
	r.git(r.work, "push", "-q", "origin", "HEAD:refs/heads/dev")
	r.git(r.work, "fetch", "-q", "origin")
	r.commitFile(r.work, "code.txt", numbered+"mine\n")
	return r
}

// landOnDev pushes a change to dev from another clone.
func (r *e2eCIRepo) landOnDev(file, body string) {
	r.t.Helper()
	other := filepath.Join(r.t.TempDir(), "other")
	r.git(r.root, "clone", "-q", "-b", "dev", r.origin, other)
	r.commitFile(other, file, body)
	r.git(other, "push", "-q", "origin", "HEAD:dev")
}

func (r *e2eCIRepo) rev(dir, name string) string {
	r.t.Helper()
	return strings.TrimSpace(r.git(dir, "rev-parse", name))
}

func (r *e2eCIRepo) passCI() {
	r.t.Helper()
	if out, err := r.run("STUB_GH_RUN=501"); err != nil {
		r.t.Fatalf("e2e-ci: %v\n%s", err, out)
	}
}

// make land pushes a branch whose change passed make e2e-ci, rebasing it when dev has moved (decision 0164).
func TestLandPushesToDev(t *testing.T) {
	tests := []struct {
		name  string
		setup func(r *e2eCIRepo)
		env   []string
	}{
		{name: "dev did not move", setup: func(r *e2eCIRepo) { r.passCI() }},
		{name: "dev moved in another file", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.landOnDev("other.txt", "theirs\n")
		}},
		{name: "dev moved in the same file", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.landOnDev("code.txt", "theirs\n"+numbered)
		}},
		{name: "already rebased by hand", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.landOnDev("code.txt", "theirs\n"+numbered)
			r.git(r.work, "fetch", "-q", "origin")
			r.git(r.work, "rebase", "-q", "origin/dev")
		}},
		{name: "committed after CI passed", setup: func(r *e2eCIRepo) {
			r.write(r.work, "new.txt", "new\n")
			r.passCI()
			r.git(r.work, "add", "-A")
			r.git(r.work, "commit", "-q", "-m", "new file")
		}},
		{name: "only docs changed since CI passed", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.commitFile(r.work, "docs/notes.md", "x\n")
		}},
		{name: "only comments changed since CI passed", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "a.go", "package a\n\n// one\nvar a = 1\n")
			r.commitFile(r.work, "b.ts", "  // one\nexport const b = 1;\n")
			r.passCI()
			r.commitFile(r.work, "a.go", "package a\n\n// two,\n//\n// in three lines\n\nvar a = 1\n")
			r.commitFile(r.work, "b.ts", "export const b = 1;\n")
		}},
		{name: "only comments changed at all", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "a.go", "package a\n\n// one\nvar a = 1\n")
			r.git(r.work, "push", "-q", "origin", "HEAD:refs/heads/dev")
			r.commitFile(r.work, "a.go", "package a\n\n// two\nvar a = 1\n")
		}},
		{name: "a conflict in docs resolved by hand", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "docs/index.md", "mine\n")
			r.passCI()
			r.landOnDev("docs/index.md", "theirs\n")
			if out, err := r.script("land.sh"); err == nil || !strings.Contains(out, "docs/index.md") {
				r.t.Fatalf("want land to stop at the conflict, err=%v:\n%s", err, out)
			}
			r.git(r.work, "reset", "-q", "--soft", "origin/dev")
			r.commitFile(r.work, "docs/index.md", "theirs\nmine\n")
		}},
		{name: "docs only needs no CI", setup: func(r *e2eCIRepo) {
			r.git(r.work, "reset", "-q", "--hard", "origin/dev")
			r.commitFile(r.work, "docs/notes.txt", "x\n")
			r.commitFile(r.work, "README.md", "x\n")
		}},
		{
			name: "macOS e2e on dev got no machine", setup: func(r *e2eCIRepo) { r.passCI() },
			env: []string{"STUB_GH_RUN=601", "STUB_GH_JOBS=go completed success 7\ne2e-macos completed cancelled 0"},
		},
		{
			name: "dev is still running", setup: func(r *e2eCIRepo) { r.passCI() },
			env: []string{"STUB_GH_RUN=601", "STUB_GH_JOBS=go in_progress - 3\ne2e-macos queued - 0"},
		},
		{
			name: "the fix for a failed dev", setup: func(r *e2eCIRepo) { r.passCI() },
			env: []string{"RIFT_LAND_FIX=1", "STUB_GH_RUN=601", "STUB_GH_JOBS=go completed failure 7"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newLandRepo(t)
			tt.setup(r)
			before := r.rev(r.origin, "dev")
			out, err := r.script("land.sh", tt.env...)
			if err != nil {
				t.Fatalf("land: %v\n%s", err, out)
			}
			after := r.rev(r.origin, "dev")
			if after == before || after != r.rev(r.work, "HEAD") {
				t.Errorf("dev is at %s, want the branch's commit %s:\n%s", after, r.rev(r.work, "HEAD"), out)
			}
			r.git(r.origin, "merge-base", "--is-ancestor", before, after)
		})
	}
}

// Another task's push can land between the fetch and the push: the push is refused, and land rebases again.
func TestLandRetriesWhenDevMovesDuringThePush(t *testing.T) {
	r := newLandRepo(t)
	r.passCI()
	// The first push finds dev moved, as if someone had pushed a moment before.
	r.landOnDev("other.txt", "theirs\n")
	theirs := r.rev(r.origin, "dev")
	r.git(r.origin, "update-ref", "refs/heads/dev", theirs+"^")
	r.git(r.origin, "update-ref", "refs/keep/theirs", theirs)
	writeExec(t, filepath.Join(r.work, ".git", "hooks", "pre-push"),
		"#!/bin/sh\n[ -e \"$0.done\" ] && exit 0\ntouch \"$0.done\"\ngit --git-dir=\""+r.origin+"\" update-ref refs/heads/dev "+theirs+"\n")
	out, err := r.script("land.sh")
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if after := r.rev(r.origin, "dev"); after != r.rev(r.work, "HEAD") {
		t.Errorf("dev is at %s, want the branch's commit:\n%s", after, out)
	}
	r.git(r.origin, "merge-base", "--is-ancestor", theirs, "dev")
}

func TestLandStops(t *testing.T) {
	tests := []struct {
		name   string
		setup  func(r *e2eCIRepo)
		env    []string
		wantIn string
	}{
		{name: "CI never ran", setup: func(*e2eCIRepo) {}, wantIn: "make e2e-ci"},
		{name: "CI failed", setup: func(r *e2eCIRepo) {
			if out, err := r.run("STUB_GH_RUN=501", "STUB_CI_EXIT=1"); err == nil {
				r.t.Fatalf("e2e-ci passed:\n%s", out)
			}
		}, wantIn: "make e2e-ci"},
		{name: "changed since CI passed", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.commitFile(r.work, "code.txt", numbered+"mine, again\n")
		}, wantIn: "make e2e-ci"},
		{name: "code beside a comment changed since CI passed", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "a.go", "package a\n\n// one\nvar a = 1\n")
			r.passCI()
			r.commitFile(r.work, "a.go", "package a\n\n// two\nvar a = 2\n")
		}, wantIn: "make e2e-ci"},
		{name: "a comment behind code changed since CI passed", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "a.go", "package a\n\nvar a = 1 // one\n")
			r.passCI()
			r.commitFile(r.work, "a.go", "package a\n\nvar a = 1 // two\n")
		}, wantIn: "make e2e-ci"},
		{name: "a build tag changed since CI passed", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "a.go", "//go:build linux\n\npackage a\n")
			r.passCI()
			r.commitFile(r.work, "a.go", "//go:build darwin\n\npackage a\n")
		}, wantIn: "make e2e-ci"},
		{name: "a directive for a checker went away since CI passed", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "b.ts", "// @ts-expect-error -- no types\nimport 'x';\n")
			r.passCI()
			r.commitFile(r.work, "b.ts", "import 'x';\n")
		}, wantIn: "make e2e-ci"},
		{name: "what looks like a comment changed in another kind of file", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "notes.txt", "// one\n")
			r.passCI()
			r.commitFile(r.work, "notes.txt", "// two\n")
		}, wantIn: "make e2e-ci"},
		{name: "a binary file changed since CI passed", setup: func(r *e2eCIRepo) {
			r.commitFile(r.work, "icon.png", "\x00\x01")
			r.passCI()
			r.commitFile(r.work, "icon.png", "\x00\x02")
		}, wantIn: "make e2e-ci"},
		{name: "uncommitted changes", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.write(r.work, "code.txt", "draft\n")
		}, wantIn: "没提交的改动"},
		{name: "nothing to land", setup: func(r *e2eCIRepo) {
			r.git(r.work, "reset", "-q", "--hard", "origin/dev")
		}, wantIn: "没有要推"},
		{name: "conflict", setup: func(r *e2eCIRepo) {
			r.passCI()
			r.landOnDev("code.txt", numbered+"theirs\n")
		}, wantIn: "code.txt"},
		{
			name: "dev failed", setup: func(r *e2eCIRepo) { r.passCI() },
			env:    []string{"STUB_GH_RUN=601", "STUB_GH_JOBS=go completed failure 7\nmobile completed success 8"},
			wantIn: "失败：go",
		},
		{
			name: "macOS e2e ran on dev and failed", setup: func(r *e2eCIRepo) { r.passCI() },
			env:    []string{"STUB_GH_RUN=601", "STUB_GH_JOBS=go completed success 7\ne2e-macos completed failure 11"},
			wantIn: "失败：e2e-macos",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newLandRepo(t)
			tt.setup(r)
			dev, head := r.rev(r.origin, "dev"), r.rev(r.work, "HEAD")
			status := r.git(r.work, "status", "--porcelain")
			out, err := r.script("land.sh", tt.env...)
			if err == nil {
				t.Fatalf("land passed:\n%s", out)
			}
			if !strings.Contains(out, tt.wantIn) {
				t.Errorf("output lacks %q:\n%s", tt.wantIn, out)
			}
			if got := r.rev(r.origin, "dev"); got != dev {
				t.Errorf("dev moved to %s:\n%s", got, out)
			}
			// The branch is left as it was, not in the middle of a rebase.
			if got := r.rev(r.work, "HEAD"); got != head {
				t.Errorf("HEAD moved to %s:\n%s", got, out)
			}
			if got := r.git(r.work, "status", "--porcelain"); got != status {
				t.Errorf("working tree changed to:\n%s", got)
			}
			if _, err := os.Stat(filepath.Join(r.work, ".git", "rebase-merge")); err == nil {
				t.Errorf("a rebase was left unfinished:\n%s", out)
			}
		})
	}
}
