package claude

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"rift/internal/agent"
)

// HasRecord looks in every folder Claude Code keeps conversations in: it names them after working directories in a way
// of its own. It writes the file once it has taken the first message, not when it starts.
func (a *Adapter) HasRecord(spec agent.SessionSpec) (bool, error) {
	p, err := recordFile(spec)
	return p != "", err
}

// ReadRecord looks for the ids Claude Code gives messages, or riftd gave those of the user. What waits to be said into a
// turn is written down without one, and gets it as source_uuid once it was said.
func (a *Adapter) ReadRecord(spec agent.SessionSpec, ids ...string) (map[string]bool, bool, error) {
	p, err := recordFile(spec)
	if err != nil || p == "" {
		return nil, false, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, false, fmt.Errorf("read the conversation: %w", err)
	}
	defer f.Close()
	held, some := map[string]bool{}, false
	for r := bufio.NewReaderSize(f, 1<<20); ; {
		line, err := r.ReadBytes('\n')
		if bytes.Contains(line, []byte(`"uuid":"`)) {
			some = true
			for _, id := range ids {
				if bytes.Contains(line, []byte(`"uuid":"`+id+`"`)) || bytes.Contains(line, []byte(`"source_uuid":"`+id+`"`)) {
					held[id] = true
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return held, some, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("read the conversation: %w", err)
		}
	}
}

// recordFile is where conversation spec.SessionID is; empty when it is nowhere.
func recordFile(spec agent.SessionSpec) (string, error) {
	env := spec.BaseEnv
	if env == nil {
		env = os.Environ()
	}
	root := filepath.Join(filepath.Dir(userSettingsFile(env)), "projects")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("look for the conversation: %w", err)
	}
	for _, d := range dirs {
		p := filepath.Join(root, d.Name(), spec.SessionID+".jsonl")
		_, err := os.Stat(p)
		if err == nil {
			return p, nil
		}
		if !errors.Is(err, fs.ErrNotExist) && d.IsDir() {
			return "", fmt.Errorf("look for the conversation: %w", err)
		}
	}
	return "", nil
}
