package claude

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/agent"
)

func TestHasRecord(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	home := t.TempDir()
	keep := func(root, name string) {
		dir := filepath.Join(root, "projects", "-some-where")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	has := func(id string, env ...string) bool {
		t.Helper()
		ok, err := (&Adapter{}).HasRecord(agent.SessionSpec{SessionID: id, BaseEnv: append([]string{"HOME=" + home}, env...)})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if has(id) {
		t.Error("found where Claude Code never ran")
	}
	keep(filepath.Join(home, ".claude"), "another.jsonl")
	if err := os.WriteFile(filepath.Join(home, ".claude", "projects", "a file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if has(id) {
		t.Error("another conversation passes for it")
	}
	keep(filepath.Join(home, ".claude"), id+".jsonl")
	if !has(id) {
		t.Error("not found")
	}
	elsewhere := filepath.Join(home, "else [1]")
	if has(id, "CLAUDE_CONFIG_DIR="+elsewhere) {
		t.Error("looked in another folder than Claude Code would")
	}
	keep(elsewhere, id+".jsonl")
	if !has(id, "CLAUDE_CONFIG_DIR="+elsewhere) {
		t.Error("not found in the folder the user chose")
	}
	broken := filepath.Join(home, "broken")
	if err := os.Mkdir(broken, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "projects"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := (&Adapter{}).HasRecord(agent.SessionSpec{SessionID: id, BaseEnv: []string{"CLAUDE_CONFIG_DIR=" + broken}}); err == nil {
		t.Error("a folder that cannot be read says that there is none")
	}
}

func TestReadRecord(t *testing.T) {
	const id = "11111111-2222-4333-8444-555555555555"
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-some-where")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	shell := `{"type":"mode","mode":"normal","sessionId":"` + id + `"}` + "\n"
	for _, c := range []struct {
		name, file string
		some       bool
		held       []string
	}{
		{"only the id is taken", shell, false, nil},
		{"with messages", shell + `{"type":"file-history-snapshot","messageId":"m0"}
{"parentUuid":"m1","type":"user","message":{"content":"` + strings.Repeat("x", 3<<20) + `"},"uuid":"m2"}
{"type":"queue-operation","content":"said later"}
{"type":"attachment","uuid":"m3","attachment":{"source_uuid":"m4"}}`, true, []string{"m2", "m4"}},
	} {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		held, some, err := (&Adapter{}).ReadRecord(agent.SessionSpec{SessionID: id, BaseEnv: []string{"HOME=" + home}}, "", "m0", "m1", "m2", "m4", "m5")
		if err != nil || some != c.some || !slices.Equal(slices.Sorted(maps.Keys(held)), c.held) {
			t.Errorf("%s: %v %v %v", c.name, held, some, err)
		}
	}
	if held, some, err := (&Adapter{}).ReadRecord(agent.SessionSpec{SessionID: "another", BaseEnv: []string{"HOME=" + home}}, "m2"); err != nil || some || len(held) > 0 {
		t.Errorf("one that is not there: %v %v %v", held, some, err)
	}
}
