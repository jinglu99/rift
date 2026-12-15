package peerlink

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
)

// ErrIdentityChanged means a known device ID presented a different public key than previously pinned (decision 0048).
var ErrIdentityChanged = errors.New("这台设备的身份变了，已停止连接")

// PinStore remembers device_id -> base64url pubkey on disk (peers.json, no secrets) to prevent server key substitution.
type PinStore struct {
	path string
	mu   sync.Mutex
	pins map[string]string
}

// OpenPins loads pins from path; a missing file starts empty.
func OpenPins(path string) (*PinStore, error) {
	ps := &PinStore{path: path, pins: map[string]string{}}
	if path == "" {
		return ps, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ps, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read peers pins: %w", err)
	}
	if err := json.Unmarshal(b, &ps.pins); err != nil {
		return nil, fmt.Errorf("parse peers pins: %w", err)
	}
	if ps.pins == nil {
		ps.pins = map[string]string{}
	}
	return ps, nil
}

// CheckOrPin pins pubkey on first sight for deviceID, and rejects any later change with ErrIdentityChanged.
func (p *PinStore) CheckOrPin(deviceID, pubkey string) error {
	if deviceID == "" || pubkey == "" {
		return errors.New("缺少设备标识或公钥")
	}
	if _, err := DecodePubkey(pubkey); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if pinned, ok := p.pins[deviceID]; ok {
		if pinned != pubkey {
			return ErrIdentityChanged
		}
		return nil
	}
	p.pins[deviceID] = pubkey
	return p.saveLocked()
}

// Get returns the pinned pubkey for deviceID, if any.
func (p *PinStore) Get(deviceID string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	v, ok := p.pins[deviceID]
	return v, ok
}

// Clear wipes all pinned keys and removes the backing file.
func (p *PinStore) Clear() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pins = map[string]string{}
	if p.path == "" {
		return nil
	}
	if err := os.Remove(p.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (p *PinStore) saveLocked() error {
	if p.path == "" {
		return nil
	}
	b, _ := json.MarshalIndent(p.pins, "", "  ")
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write peers pins: %w", err)
	}
	return os.Rename(tmp, p.path)
}
