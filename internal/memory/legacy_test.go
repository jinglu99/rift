package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func claudeMemory(t *testing.T, home, project string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(home, ".claude", "projects", project, "memory")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLegacyDirNames(t *testing.T) {
	home := t.TempDir()
	long := "/" + strings.Repeat("长a", 150)
	claudeMemory(t, home, "-Users-me-my-proj-v2-0", map[string]string{"a.md": "正文"})
	claudeMemory(t, home, strings.Repeat("-", 2)+strings.Repeat("a-", 99)+"-1x2y3z", map[string]string{"b.md": "正文"})
	s := newService(t)
	s.Home = home
	for path, want := range map[string]string{"/Users/me/my_proj.v2 0": "a.md", long: "b.md", "/Users/me/other": ""} {
		found, err := s.Legacy(context.Background(), []string{path}, projA)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if len(found.Memories) > 0 {
			got = found.Memories[0].File
		}
		if got != want {
			t.Errorf("%.40s: found %q, want %q", path, got, want)
		}
	}
}

func TestLegacyMemories(t *testing.T) {
	home := t.TempDir()
	files := map[string]string{
		"MEMORY.md":    "- [先看开发线](lines.md) — 主目录可能落后\n",
		"lines.md":     "---\nname: project-lines\ndescription: 本地 main 会落后\nmetadata:\n  type: project\n---\n\n真正的线是 origin/dev\n",
		"me.md":        "---\nname: likes-short\ndescription: \"喜欢简短: 先说结论\"\ntype: user\n---\n\n先说结论",
		"bare.md":      "# 没有文件头\n\n只有正文",
		"broken.md":    "---\nname: 开头没有收尾\n正文也在里面",
		"secret.md":    "---\nname: 测试库\n---\n\n密码：" + "Qw3rty-2026",
		"long.md":      "---\nname: 太长\n---\n\n" + strings.Repeat("字", maxBody+1),
		"empty.md":     "",
		"notes.txt":    "不是记忆",
		"longdesc.md":  "---\nname: " + strings.Repeat("名", 90) + "\ndescription: " + strings.Repeat("述", 200) + "\n---\n短正文",
		".hidden.md":   "x",
		"outside.txt~": "x",
	}
	dir := claudeMemory(t, home, "-proj", files)
	outside := filepath.Join(home, "outside.md")
	if err := os.WriteFile(outside, []byte("别处的文件"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}
	s := newService(t)
	s.Home = home
	ctx := context.Background()
	if pending, err := s.LegacyPending(ctx, []string{"/proj"}); err != nil || !pending {
		t.Fatalf("pending %v, %v", pending, err)
	}
	found, err := s.Legacy(ctx, []string{"/proj"}, projA)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]protocol.LegacyMemory{}
	for _, m := range found.Memories {
		got[m.File] = m
	}
	if len(got) != 7 {
		t.Errorf("found %d: %+v", len(got), found.Memories)
	}
	for file, want := range map[string]protocol.LegacyMemory{
		"lines.md": {File: "lines.md", Title: "先看开发线", Summary: "本地 main 会落后", Scope: protocol.MemoryScopeProject},
		"me.md":    {File: "me.md", Title: "likes-short", Summary: "喜欢简短: 先说结论", Scope: protocol.MemoryScopeUser},
		"bare.md":  {File: "bare.md", Title: "没有文件头", Scope: protocol.MemoryScopeProject},
	} {
		if got[file] != want {
			t.Errorf("%s: %+v, want %+v", file, got[file], want)
		}
	}
	for file, bad := range map[string]bool{"secret.md": true, "long.md": true, "broken.md": false, "longdesc.md": false} {
		if (got[file].Problem != "") != bad || strings.Contains(got[file].Problem, "Qw3rty") {
			t.Errorf("%s: problem %q", file, got[file].Problem)
		}
	}

	resp, err := s.ImportLegacy(ctx, []string{"/proj"}, projA, []string{"lines.md", "me.md", "secret.md", "longdesc.md", "../../../../outside.md", "link.md"})
	if err != nil || resp.Imported != 3 || len(resp.Refused) != 1 || resp.Refused[0].File != "secret.md" {
		t.Fatalf("import: %+v, %v", resp, err)
	}
	proj, _ := s.Store.List(ctx, projA, false)
	user, _ := s.Store.List(ctx, UserScope, false)
	if len(proj) != 2 || len(user) != 1 || user[0].Body != "先说结论" {
		t.Errorf("project %+v, user %+v", proj, user)
	}
	if pending, _ := s.LegacyPending(ctx, []string{"/proj"}); pending {
		t.Error("still asked for after the import")
	}
	if again, _ := s.Legacy(ctx, []string{"/proj"}, projA); !again.Done || len(again.Memories) != 7 {
		t.Errorf("after the import: %+v", again)
	}
	// Twice makes no copies; one deleted since is wanted back.
	if err := s.Store.Put(ctx, Stamp(protocol.Memory{ID: user[0].ID, Scope: UserScope, Deleted: true, Clock: user[0].Clock}, "d_a"), &user[0], false); err != nil {
		t.Fatal(err)
	}
	if resp, err = s.ImportLegacy(ctx, []string{"/proj"}, projA, []string{"lines.md", "me.md"}); err != nil || resp.Imported != 1 {
		t.Errorf("again: %+v, %v", resp, err)
	}
	proj, _ = s.Store.List(ctx, projA, false)
	if user, _ = s.Store.List(ctx, UserScope, false); len(proj) != 2 || len(user) != 1 {
		t.Errorf("again: project %+v, user %+v", proj, user)
	}
	for name, text := range files {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != text {
			t.Errorf("%s changed: %v", name, err)
		}
	}
}

func TestLegacySkippedOrAbsent(t *testing.T) {
	home := t.TempDir()
	claudeMemory(t, home, "-only-index", map[string]string{"MEMORY.md": "- 空的"})
	claudeMemory(t, home, "-skipped", map[string]string{"a.md": "正文"})
	s := newService(t)
	s.Home = home
	ctx := context.Background()
	for _, path := range []string{"/only-index", "/nothing"} {
		if pending, err := s.LegacyPending(ctx, []string{path}); err != nil || pending {
			t.Errorf("%s: pending %v, %v", path, pending, err)
		}
	}
	if resp, err := s.ImportLegacy(ctx, []string{"/skipped"}, projA, nil); err != nil || resp.Imported != 0 {
		t.Errorf("skipping: %+v, %v", resp, err)
	}
	if pending, _ := s.LegacyPending(ctx, []string{"/skipped"}); pending {
		t.Error("still asked for after skipping")
	}
	if err := s.Forget(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.LegacyPending(ctx, []string{"/skipped"}); !pending {
		t.Error("the next account is not asked")
	}
}

// Two projects of one repository both have what Claude Code filed under the repository: each decides for itself.
func TestProjectsOfOneRepositoryDecideApart(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	claudeMemory(t, home, "-mono", map[string]string{"a.md": "---\nname: 旧的\n---\n正文"})
	s := newService(t)
	s.Home = home
	one, two := []string{"/mono/a", "/mono"}, []string{"/mono/b", "/mono"}
	if _, err := s.ImportLegacy(ctx, one, projA, []string{"a.md"}); err != nil {
		t.Fatal(err)
	}
	if pending, _ := s.LegacyPending(ctx, one); pending {
		t.Error("the first is asked again")
	}
	if pending, _ := s.LegacyPending(ctx, two); !pending {
		t.Error("the second lost its old memories without being asked")
	}
	if l, _ := s.Legacy(ctx, two, projB); l.Done {
		t.Error("the settings do not offer them")
	}
}
