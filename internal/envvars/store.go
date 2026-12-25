package envvars

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"rift/internal/protocol"
)

// Record is a variable as a device holding its value keeps it. Devices, not the server's list, says where it may go.
type Record struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Note  string              `json:"note"`
	Kind  protocol.EnvVarKind `json:"kind,omitempty"`
	Value string              `json:"value"`
	// Devices is empty for a plain variable, which goes to every computer and server of the account.
	Devices  []protocol.EnvVarDevice `json:"devices"`
	Revision int64                   `json:"revision"`
	WriteID  string                  `json:"write_id"`
	// Leaving is set once this device was taken off by its own user: the value goes when another device confirms having it.
	Leaving bool `json:"leaving,omitempty"`
	// Unconfirmed is set while Devices is what came with the value from another device: the user has not seen it here, so
	// no value an agent saves may follow it.
	Unconfirmed bool `json:"unconfirmed,omitempty"`
	// Pending is set until the server is known to have taken this write; Prev is what was here before, nil for a new one.
	Pending bool    `json:"pending,omitempty"`
	Prev    *Record `json:"prev,omitempty"`
}

// Store is this device's variables in a 0600 JSON file, never in SQLite, logs or the server.
type Store struct {
	path string
	mu   sync.Mutex
}

func NewStore(path string) *Store { return &Store{path: path} }

var (
	errLoose   = errors.New("环境变量文件的权限过宽（应为仅自己可读写），请检查 env-vars.json")
	errCorrupt = errors.New("环境变量文件已损坏，请删除 env-vars.json 后重新填写")
)

type storeFile struct {
	Vars map[string]Record `json:"vars"`
}

func (s *Store) load() (map[string]Record, error) {
	fi, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Record{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat env vars: %w", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		return nil, errLoose
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("read env vars: %w", err)
	}
	var f storeFile
	if json.Unmarshal(b, &f) != nil || f.Vars == nil {
		return nil, errCorrupt
	}
	return f.Vars, nil
}

func (s *Store) save(vars map[string]Record) error {
	b, err := json.Marshal(storeFile{Vars: vars})
	if err != nil {
		return fmt.Errorf("encode env vars: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("env vars dir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write env vars: %w", err)
	}
	// WriteFile keeps the mode of a leftover tmp file.
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod env vars: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace env vars: %w", err)
	}
	return nil
}

func (s *Store) All() (map[string]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Store) Put(r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	vars, err := s.load()
	if err != nil {
		return err
	}
	vars[r.ID] = r
	return s.save(vars)
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	vars, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := vars[id]; !ok {
		return nil
	}
	delete(vars, id)
	return s.save(vars)
}

// Clear removes the file, a damaged one too.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove env vars: %w", err)
	}
	return nil
}
