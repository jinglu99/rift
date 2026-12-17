package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"rift/internal/protocol"
)

const (
	maxRelaySwitches = 200
	maxSwitchIDLen   = 64
)

// Settings is this device's own switches, kept in device-settings.json (decision 0111): whether it forwards model
// requests for the account's other devices, per provider, and whether they may open terminals here. Both are on until
// the owner turns them off, so only what is off is written down.
type Settings struct {
	path string
	mu   sync.Mutex
	cur  protocol.DeviceSettings
}

// OpenSettings reads the switches at path; a missing file means nothing was ever turned off.
func OpenSettings(path string) (*Settings, error) {
	s := &Settings{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read device settings: %w", err)
	}
	if err := json.Unmarshal(b, &s.cur); err != nil {
		return nil, errors.New("device-settings.json 读不出来，请删除这个文件后重新启动 Rift")
	}
	return s, nil
}

// Get is what is turned off here; a provider missing from RelayProviders and a nil RemoteTerminal mean allowed.
func (s *Settings) Get() (protocol.DeviceSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur, nil
}

// Set replaces the switches, keeping only what is off.
func (s *Settings) Set(d protocol.DeviceSettings) error {
	if len(d.RelayProviders) > maxRelaySwitches {
		return &ValidationError{Msg: fmt.Sprintf("要关闭转发的供应商太多，最多 %d 个", maxRelaySwitches)}
	}
	kept := protocol.DeviceSettings{RelayProviders: map[string]bool{}}
	for id, on := range d.RelayProviders {
		if len(id) > maxSwitchIDLen {
			return &ValidationError{Msg: "供应商 ID 太长"}
		}
		if !on {
			kept.RelayProviders[id] = false
		}
	}
	if d.RemoteTerminal != nil && !*d.RemoteTerminal {
		kept.RemoteTerminal = d.RemoteTerminal
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return fmt.Errorf("encode device settings: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("device settings dir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write device settings: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace device settings: %w", err)
	}
	s.cur = kept
	return nil
}

// RelayAllowed says whether this device forwards model requests of provider id for the other devices.
func (s *Settings) RelayAllowed(providerID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	on, listed := s.cur.RelayProviders[providerID]
	return !listed || on
}

// RemoteTerminal says whether the account's other devices and the web may open terminals here; the owner on this
// device always can.
func (s *Settings) RemoteTerminal() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur.RemoteTerminal == nil || *s.cur.RemoteTerminal
}
