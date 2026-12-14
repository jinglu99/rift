package workdirs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func setup(t *testing.T) (root string, l *List) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"proj/sub", "outside"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "outside", "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "proj", "escape")); err != nil {
		t.Fatal(err)
	}
	l, err = Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(filepath.Join(root, "proj")); err != nil {
		t.Fatal(err)
	}
	return root, l
}

func TestAllowed(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	for _, tc := range []struct {
		name string
		path string
		want bool
	}{
		{"the dir itself", proj, true},
		{"existing subdir", filepath.Join(proj, "sub"), true},
		{"new file inside", filepath.Join(proj, "sub", "new.go"), true},
		{"new nested dirs inside", filepath.Join(proj, "a", "b", "c.txt"), true},
		{"relative to base", "sub/x.go", true},
		{"outside", filepath.Join(root, "outside", "secret"), false},
		{"dotdot escape", filepath.Join(proj, "..", "outside", "secret"), false},
		{"relative dotdot escape", "../outside/secret", false},
		{"symlink escape", filepath.Join(proj, "escape", "secret"), false},
		{"symlink then dotdot", proj + "/escape/../outside/secret", false},
		{"symlink then dotdot back inside", proj + "/escape/../proj/sub", true},
		{"dotdot in missing part", filepath.Join(proj, "missing") + "/../../outside/x", false},
		{"sibling with same prefix", proj + "x/file", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := l.Allowed(tc.path, proj); got != tc.want {
				t.Fatalf("Allowed(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestAddRemovePersist(t *testing.T) {
	root, l := setup(t)
	proj := filepath.Join(root, "proj")
	for _, bad := range []string{"relative/dir", filepath.Join(root, "nope"), filepath.Join(root, "outside", "secret")} {
		if _, err := l.Add(bad); err == nil {
			t.Errorf("Add(%q) succeeded, want error", bad)
		}
	}
	if _, err := l.Add(proj); err != nil {
		t.Fatalf("re-adding is idempotent: %v", err)
	}
	l2, err := Open(filepath.Join(root, "cfg", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got := l2.All(); !slices.Equal(got, []string{proj}) {
		t.Fatalf("persisted %v", got)
	}
	info, err := os.Stat(filepath.Join(root, "cfg", "config.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config perm %v %v", info.Mode(), err)
	}
	if got, err := l2.Remove(proj); err != nil || len(got) != 0 {
		t.Fatalf("Remove = %v %v", got, err)
	}
	if l2.Allowed(filepath.Join(proj, "sub"), proj) {
		t.Fatal("removed dir still allowed")
	}
}

func TestOpenCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(p); err == nil {
		t.Fatal("corrupt config accepted")
	}
}

// Clients index the list directly, so an empty allowlist must encode as [] rather than null.
func TestEmptyEncodesAsArray(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "proj")
	if err := os.Mkdir(proj, 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := Open(filepath.Join(root, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string, got []string) {
		t.Helper()
		if b, _ := json.Marshal(got); string(b) != "[]" {
			t.Fatalf("%s encodes as %s, want []", what, b)
		}
	}
	check("fresh All", l.All())
	if _, err := l.Add(proj); err != nil {
		t.Fatal(err)
	}
	got, err := l.Remove(proj)
	if err != nil {
		t.Fatal(err)
	}
	check("Remove of last dir", got)
	check("All after removing last dir", l.All())
}
