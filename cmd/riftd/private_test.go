package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestKeepPrivate(t *testing.T) {
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "elsewhere.log")
	files := map[string]os.FileMode{
		"riftd.db": 0o600, "riftd.db-wal": 0o600, "riftd.db.bak-1224": 0o600, "memory.db": 0o600, "riftd.log": 0o600,
		// One with a key that is open is for riftd to refuse, not to hide that it was.
		"provider-secrets.json": 0o644, "notes.txt": 0o644,
	}
	for name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(outside, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "riftd.log.old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	keepPrivate(dir)
	files["."] = 0o700
	for name, want := range files {
		if fi, err := os.Stat(filepath.Join(dir, name)); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, want %v (%v)", name, fi.Mode().Perm(), want, err)
		}
	}
	if fi, _ := os.Stat(outside); fi.Mode().Perm() != 0o644 {
		t.Errorf("a file elsewhere is now %v", fi.Mode().Perm())
	}
	// Nothing there, or nothing to be done about it, is no reason to stop.
	keepPrivate(filepath.Join(dir, "gone"))
}
