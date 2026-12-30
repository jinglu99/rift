package claude

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"rift/internal/agent"
)

// HasRecord looks in every folder Claude Code keeps conversations in: it names them after working directories in a way
// of its own. It writes the file once it has taken the first message, not when it starts.
func (a *Adapter) HasRecord(spec agent.SessionSpec) (bool, error) {
	env := spec.BaseEnv
	if env == nil {
		env = os.Environ()
	}
	root := filepath.Join(filepath.Dir(userSettingsFile(env)), "projects")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for the conversation: %w", err)
	}
	for _, d := range dirs {
		_, err := os.Stat(filepath.Join(root, d.Name(), spec.SessionID+".jsonl"))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, fs.ErrNotExist) && d.IsDir() {
			return false, fmt.Errorf("look for the conversation: %w", err)
		}
	}
	return false, nil
}
