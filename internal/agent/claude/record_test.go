package claude

import (
	"os"
	"path/filepath"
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
