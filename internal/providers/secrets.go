package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// Secrets is this device's provider keys in a 0600 JSON file, never in SQLite, logs or the server.
type Secrets struct {
	path string
	mu   sync.Mutex
}

type secretsFile struct {
	Keys map[string]string `json:"keys"`
}

func NewSecrets(path string) *Secrets { return &Secrets{path: path} }

var errLoose = errors.New("密钥文件的权限过宽（应为仅自己可读写），请检查 provider-secrets.json")

func (s *Secrets) load() (map[string]string, error) {
	fi, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat provider secrets: %w", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		return nil, errLoose
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("read provider secrets: %w", err)
	}
	var f secretsFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, errors.New("密钥文件已损坏，请重新填写供应商密钥")
	}
	if f.Keys == nil {
		f.Keys = map[string]string{}
	}
	return f.Keys, nil
}

func (s *Secrets) save(keys map[string]string) error {
	if len(keys) == 0 {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove provider secrets: %w", err)
		}
		return nil
	}
	b, err := json.Marshal(secretsFile{Keys: keys})
	if err != nil {
		return fmt.Errorf("encode provider secrets: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("provider secrets dir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write provider secrets: %w", err)
	}
	// WriteFile keeps the mode of a leftover tmp file.
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("chmod provider secrets: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace provider secrets: %w", err)
	}
	return nil
}

// Get returns the key for providerID; ok is false when this device has none.
func (s *Secrets) Get(providerID string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return "", false, err
	}
	k, ok := keys[providerID]
	return k, ok, nil
}

// Has lists which of the given providers have a key here.
func (s *Secrets) Has() (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(keys))
	for id := range keys {
		out[id] = true
	}
	return out, nil
}

func (s *Secrets) Set(providerID, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return err
	}
	keys[providerID] = key
	return s.save(keys)
}

func (s *Secrets) Delete(providerID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := keys[providerID]; !ok {
		return nil
	}
	delete(keys, providerID)
	return s.save(keys)
}

// Clear drops every key, e.g. on logout or when another account signs in.
func (s *Secrets) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save(nil)
}
