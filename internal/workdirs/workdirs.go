// Package workdirs keeps the directory allowlist and decides whether a path falls inside it.
package workdirs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type config struct {
	Workdirs []string `json:"workdirs"`
}

// List is the allowlist persisted in riftd's config file.
type List struct {
	path string
	mu   sync.RWMutex
	dirs []string
}

func Open(path string) (*List, error) {
	l := &List{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var c config
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	l.dirs = c.Workdirs
	return l, nil
}

func (l *List) All() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.snapshot()
}

func (l *List) Add(dir string) ([]string, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("工作目录必须是绝对路径：%s", dir)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, fmt.Errorf("目录不存在：%s", dir)
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("不是目录：%s", dir)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Contains(l.dirs, real) {
		l.dirs = append(l.dirs, real)
		slices.Sort(l.dirs)
		if err := l.save(); err != nil {
			return nil, err
		}
	}
	return l.snapshot(), nil
}

func (l *List) Remove(dir string) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		real = filepath.Clean(dir)
	}
	l.dirs = slices.DeleteFunc(l.dirs, func(d string) bool { return d == real || d == filepath.Clean(dir) })
	if err := l.save(); err != nil {
		return nil, err
	}
	return l.snapshot(), nil
}

// snapshot never returns nil: clients index the list, and nil would encode as null.
func (l *List) snapshot() []string {
	return append([]string{}, l.dirs...)
}

func (l *List) save() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	b, err := json.MarshalIndent(config{Workdirs: l.dirs}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp, l.path); err != nil {
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// Allowed reports whether p (relative paths are taken from base) resolves inside an allowlisted directory.
func (l *List) Allowed(p, base string) bool {
	if p == "" {
		return false
	}
	if !filepath.IsAbs(p) {
		p = base + string(filepath.Separator) + p
	}
	real, ok := resolve(p)
	if !ok {
		return false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	for _, d := range l.dirs {
		if real == d || strings.HasPrefix(real, d+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// resolve follows symlinks through the longest existing prefix. Lexical cleaning before that would be
// unsafe ("allowed/link/../x" is not "allowed/x"), so ".." is only accepted where the OS resolves it.
func resolve(p string) (string, bool) {
	parts := strings.Split(p, string(filepath.Separator))
	for i := len(parts); i > 0; i-- {
		prefix := strings.Join(parts[:i], string(filepath.Separator))
		if prefix == "" {
			prefix = string(filepath.Separator)
		}
		real, err := filepath.EvalSymlinks(prefix)
		if err != nil {
			continue
		}
		rest := parts[i:]
		if slices.Contains(rest, "..") {
			return "", false
		}
		return filepath.Join(append([]string{real}, rest...)...), true
	}
	return "", false
}
