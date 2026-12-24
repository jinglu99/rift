package memory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

func openStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "memory.db")
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func put(t *testing.T, s *Store, m protocol.Memory, prev *protocol.Memory, conflict bool) {
	t.Helper()
	if err := s.Put(context.Background(), m, prev, conflict); err != nil {
		t.Fatal(err)
	}
}

func TestStore(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t)
	for _, f := range []string{path, path + "-wal"} {
		if fi, err := os.Stat(f); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v, %v; want 0600", filepath.Base(f), fi, err)
		}
	}
	if _, err := s.Get(ctx, "m"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get of nothing: %v", err)
	}
	m := Stamp(protocol.Memory{ID: "m", Scope: "repo:x", Title: "标题", Summary: "摘要", Body: "正文", UpdatedAt: "2026-12-24T01:00:00.000Z", TaskID: "t", TaskTitle: "任务"}, "a")
	put(t, s, m, nil, false)
	put(t, s, Stamp(protocol.Memory{ID: "u", Scope: "user", Title: "偏好"}, "a"), nil, false)
	got, err := s.Get(ctx, "m")
	if err != nil || fmt.Sprint(got) != fmt.Sprint(m) {
		t.Fatalf("got %+v, %v; want %+v", got, err, m)
	}

	gone := Stamp(protocol.Memory{ID: "m", Scope: "repo:x", Deleted: true}, "a")
	gone.Clock, gone.N = clock{"a": 2}, 2
	put(t, s, gone, &m, false)
	if live, _ := s.List(ctx, "repo:x", false); len(live) != 0 {
		t.Errorf("a deleted memory is still listed: %+v", live)
	}
	if marks, _ := s.List(ctx, "repo:x", true); len(marks) != 1 || marks[0].Clock["a"] != 2 {
		t.Errorf("deleted: %+v, want the marker", marks)
	}
	if old, _ := s.Versions(ctx, "m"); len(old) != 1 || old[0].Memory.Body != "正文" || old[0].Conflict {
		t.Errorf("versions: %+v, want the deleted text", old)
	}

	if err := s.Wipe(ctx, "repo:x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "m"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after Wipe: %v", err)
	}
	if old, _ := s.Versions(ctx, "m"); len(old) != 0 {
		t.Errorf("Wipe left old versions: %+v", old)
	}
	if user, _ := s.List(ctx, "user", false); len(user) != 1 {
		t.Errorf("Wipe took another scope: %+v", user)
	}
	if err := s.DeleteAll(ctx); err != nil {
		t.Fatal(err)
	}
	if user, _ := s.List(ctx, "user", false); len(user) != 0 {
		t.Errorf("after DeleteAll: %+v", user)
	}
}

func TestOldVersionsAreCleanedUp(t *testing.T) {
	ctx := context.Background()
	s, _ := openStore(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	m := edit(protocol.Memory{ID: "m", Scope: "user"}, "a", "v0")
	put(t, s, m, nil, false)
	other := edit(protocol.Memory{ID: "m", Scope: "user"}, "b", "同时改的")
	kept, lost := Merge(m, other)
	if lost == nil {
		t.Fatal("no conflict")
	}
	put(t, s, kept, lost, true)
	if got, _ := s.Get(ctx, "m"); !got.Conflict {
		t.Error("the memory does not say it has a conflict")
	}
	m = kept
	for i := range 15 {
		now = now.Add(time.Minute)
		next := edit(m, "a", fmt.Sprintf("v%d", i+1))
		put(t, s, next, &m, false)
		m = next
	}
	old, err := s.Versions(ctx, "m")
	if err != nil {
		t.Fatal(err)
	}
	plain, conflicts := 0, 0
	for _, v := range old {
		if v.Conflict {
			conflicts++
		} else {
			plain++
		}
	}
	if plain != 10 || conflicts != 1 {
		t.Errorf("%d old versions and %d conflicts, want 10 and 1", plain, conflicts)
	}
	if old[0].Memory.Body != "v14" {
		t.Errorf("newest old version is %q, want v14", old[0].Memory.Body)
	}

	now = now.Add(31 * 24 * time.Hour)
	put(t, s, edit(protocol.Memory{ID: "n", Scope: "user"}, "a", "别的"), nil, false)
	if old, _ := s.Versions(ctx, "m"); len(old) != 1 || !old[0].Conflict {
		t.Errorf("after 31 days: %+v, want only the conflict", old)
	}
}

func TestWhatIsDroppedLeavesTheDisk(t *testing.T) {
	ctx := context.Background()
	for name, drop := range map[string]func(*Store, *time.Time, string) error{
		"wiped":     func(s *Store, _ *time.Time, _ string) error { return s.Wipe(ctx, "user") },
		"all of it": func(s *Store, _ *time.Time, _ string) error { return s.DeleteAll(ctx) },
		"deleted a month ago": func(s *Store, now *time.Time, _ string) error {
			*now = now.Add(keepFor + time.Hour)
			return s.Put(ctx, edit(protocol.Memory{ID: "n", Scope: "user"}, "a", "别的"), nil, false)
		},
		"deleted a month before riftd starts": func(s *Store, now *time.Time, path string) error {
			if err := s.Close(); err != nil {
				return err
			}
			old := time.Now().Add(-keepFor - time.Hour).UTC().Format(timeFormat)
			db, err := sql.Open("sqlite", path)
			if err != nil {
				return err
			}
			if _, err := db.Exec("UPDATE memory_versions SET saved_at = ?", old); err != nil {
				return err
			}
			if err := db.Close(); err != nil {
				return err
			}
			again, err := Open(ctx, path)
			if err == nil {
				t.Cleanup(func() { again.Close() })
			}
			return err
		},
	} {
		s, path := openStore(t)
		now := time.Now()
		s.now = func() time.Time { return now }
		m := edit(protocol.Memory{ID: "m", Scope: "user"}, "a", "text-to-forget")
		put(t, s, m, nil, false)
		put(t, s, edit(m, "a", ""), &m, false)
		if err := drop(s, &now, path); err != nil {
			t.Fatal(name, err)
		}
		files, _ := filepath.Glob(path + "*")
		for _, f := range files {
			if b, _ := os.ReadFile(f); strings.Contains(string(b), "text-to-forget") {
				t.Errorf("%s: %s still has it", name, filepath.Base(f))
			}
		}
	}
}

func TestLimits(t *testing.T) {
	ok := protocol.Memory{Title: strings.Repeat("题", 60), Summary: strings.Repeat("要", 150), Body: strings.Repeat("文", 8000)}
	if err := Validate(ok); err != nil {
		t.Errorf("at the limits: %v", err)
	}
	for name, change := range map[string]func(*protocol.Memory){
		"no title":     func(m *protocol.Memory) { m.Title = " \n" },
		"long title":   func(m *protocol.Memory) { m.Title += "题" },
		"long summary": func(m *protocol.Memory) { m.Summary += "要" },
		"long body":    func(m *protocol.Memory) { m.Body += "文" },
	} {
		m := ok
		change(&m)
		if err := Validate(m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
