package tasks

import (
	"context"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func walked(t *testing.T, dir, mode string) (files []string, fresh []string) {
	var roots []string
	if mode == "matching" {
		_, f, r, err := statusOf(context.Background(), dir, true)
		if err != nil {
			t.Fatal(err)
		}
		fresh, roots = f, r
	} else {
		_, f, _, err := statusOf(context.Background(), dir, false)
		if err != nil {
			t.Fatal(err)
		}
		fresh = f
		out, err := look(context.Background(), dir, "status", "--porcelain=v2", "-z", "--untracked-files=normal", "--ignored=traditional")
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(out, "\x00") {
			if rel, ok := strings.CutPrefix(line, "! "); ok {
				roots = append(roots, rel)
			}
		}
	}
	for _, rel := range roots {
		_ = filepath.WalkDir(filepath.Join(dir, rel), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			at, _ := filepath.Rel(dir, p)
			if d.IsDir() {
				if d.Name() == ".git" {
					files = append(files, at+"/")
					return filepath.SkipDir
				}
				return nil
			}
			files = append(files, at)
			return nil
		})
	}
	slices.Sort(files)
	return slices.Compact(files), fresh
}

func TestZZFuzz(t *testing.T) {
	if os.Getenv("ZZ_FUZZ") == "" {
		t.Skip()
	}
	var seed int64
	fmt.Sscan(os.Getenv("ZZ_FUZZ"), &seed)
	r := rand.New(rand.NewSource(seed))
	names := []string{"a", "b", "c", "build", "tmp", "x.log", "y.txt", "z.env"}
	pats := []string{"a", "b/", "/c", "build/", "tmp/*", "!tmp/a", "*.log", "!x.log", "a/b", "**/c", "*", "!*/", "!y.txt", "build/*", "!build/b", "/a/*", "z.env", "c/**", "!c/a/"}
	diff, total, some := 0, 0, 0
	for n := range 3000 {
		dir := t.TempDir()
		run := func(at string, args ...string) {
			c := exec.Command("git", args...)
			c.Dir = at
			c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@b", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@b")
			_ = c.Run()
		}
		run(dir, "init", "-q")
		var made []string
		for range 4 + r.Intn(25) {
			p := dir
			for range r.Intn(4) {
				p = filepath.Join(p, names[r.Intn(len(names))])
			}
			if os.MkdirAll(p, 0o755) != nil {
				continue
			}
			f := filepath.Join(p, names[r.Intn(len(names))])
			switch r.Intn(12) {
			case 0:
				_ = os.Mkdir(f, 0o755)
			case 1:
				_ = os.Symlink(p, f)
			case 2:
				if os.Mkdir(f, 0o755) == nil {
					run(f, "init", "-q")
					if r.Intn(2) == 0 {
						_ = os.WriteFile(filepath.Join(f, "in"), []byte("x"), 0o644)
						run(f, "add", "-A", "-f")
						run(f, "commit", "-qm", "x")
					}
				}
			default:
				if os.WriteFile(f, []byte("x"), 0o644) == nil {
					made = append(made, f)
				}
			}
		}
		ig := func(at string) {
			var l []string
			for range 1 + r.Intn(4) {
				l = append(l, pats[r.Intn(len(pats))])
			}
			_ = os.WriteFile(filepath.Join(at, ".gitignore"), []byte(strings.Join(l, "\n")+"\n"), 0o644)
		}
		ig(dir)
		if r.Intn(2) == 0 && len(made) > 0 {
			ig(filepath.Dir(made[r.Intn(len(made))]))
		}
		for _, f := range made {
			if r.Intn(4) == 0 {
				run(dir, "add", "-f", "--", f)
			}
		}
		if r.Intn(3) == 0 {
			run(dir, "add", "-A")
		}
		run(dir, "commit", "-qm", "x")
		a, fa := walked(t, dir, "traditional")
		b, fb := walked(t, dir, "matching")
		total++
		if len(a) > 0 {
			some++
		}
		if !slices.Equal(a, b) || !slices.Equal(fa, fb) {
			diff++
			if diff <= 6 {
				var miss, more []string
				for _, x := range a {
					if !slices.Contains(b, x) {
						miss = append(miss, x)
					}
				}
				for _, x := range b {
					if !slices.Contains(a, x) {
						more = append(more, x)
					}
				}
				g, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
				fmt.Printf("#%d missing %v more %v\n  fresh %q / %q\n  ignore %q\n", n, miss, more, fa, fb, g)
			}
		}
	}
	if diff > 0 {
		t.Fail()
	}
	fmt.Printf("seed %d: %d trees, %d with ignored files, %d differ\n", seed, total, some, diff)
}
