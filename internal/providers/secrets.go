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

// Key is a provider's key as this device keeps it: the key, the revision the account counts it at, and the address it
// was saved for (decision 0108).
type Key struct {
	Value    string
	Revision int64
	BaseURL  string
}

// keyFile is Key on disk; an entry from before keys were counted is a bare string there instead.
type keyFile struct {
	Key      string `json:"key"`
	Revision int64  `json:"revision"`
	BaseURL  string `json:"base_url,omitempty"`
}

func NewSecrets(path string) *Secrets { return &Secrets{path: path} }

var (
	errLoose   = errors.New("密钥文件的权限过宽（应为仅自己可读写）")
	errCorrupt = errors.New("密钥文件已损坏，请重新填写供应商密钥")
)

func parseKey(raw json.RawMessage) (Key, error) {
	var f keyFile
	if json.Unmarshal(raw, &f) == nil {
		return Key{Value: f.Key, Revision: f.Revision, BaseURL: f.BaseURL}, nil
	}
	var old string
	if json.Unmarshal(raw, &old) == nil {
		return Key{Value: old}, nil
	}
	return Key{}, errCorrupt
}

func (s *Secrets) load() (map[string]Key, error) {
	fi, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Key{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("stat provider secrets: %w", err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		return nil, fmt.Errorf("%w，请检查 %s", errLoose, filepath.Base(s.path))
	}
	b, err := os.ReadFile(s.path)
	if err != nil {
		return nil, fmt.Errorf("read provider secrets: %w", err)
	}
	var f struct {
		Keys map[string]json.RawMessage `json:"keys"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, errCorrupt
	}
	keys := make(map[string]Key, len(f.Keys))
	for id, raw := range f.Keys {
		k, err := parseKey(raw)
		if err != nil {
			return nil, err
		}
		keys[id] = k
	}
	return keys, nil
}

func (s *Secrets) save(keys map[string]Key) error {
	if len(keys) == 0 {
		if err := os.Remove(s.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove provider secrets: %w", err)
		}
		return nil
	}
	out := struct {
		Keys map[string]keyFile `json:"keys"`
	}{Keys: make(map[string]keyFile, len(keys))}
	for id, k := range keys {
		out.Keys[id] = keyFile{Key: k.Value, Revision: k.Revision, BaseURL: k.BaseURL}
	}
	b, err := json.Marshal(out)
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
func (s *Secrets) Get(providerID string) (Key, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return Key{}, false, err
	}
	k, ok := keys[providerID]
	return k, ok, nil
}

// All lists every key this device keeps.
func (s *Secrets) All() (map[string]Key, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func (s *Secrets) Set(providerID string, k Key) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return err
	}
	keys[providerID] = k
	return s.save(keys)
}

// Bind records the address a key from before addresses were recorded is in use for; an address already recorded stays.
func (s *Secrets) Bind(providerID, baseURL string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.load()
	if err != nil {
		return err
	}
	k, ok := keys[providerID]
	if !ok || k.BaseURL != "" {
		return nil
	}
	k.BaseURL = baseURL
	keys[providerID] = k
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
