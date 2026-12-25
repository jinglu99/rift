package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	// waitingForKey is why a device that goes to a provider itself cannot start a task: the account's key is elsewhere
	// until a device that holds it is online at the same time.
	waitingForKey = "还没收到密钥，它和有密钥的设备都在线时会自动同步"
	keyCleared    = "密钥已清除，请在桌面端重新填写"
	pushTimeout   = 10 * time.Second
	keyRetryEvery = time.Minute
)

// current says whether k is the account's key for p right now: counted at the revision the server is at, for the address
// the provider has (decision 0108).
func current(k Key, p protocol.ProviderConfig) bool {
	return k.Value != "" && !p.KeyCleared && k.Revision == p.KeyRevision && k.BaseURL == p.BaseURL
}

func missingKey(p protocol.ProviderConfig) string {
	if p.KeyCleared {
		return keyCleared
	}
	return waitingForKey
}

// KeySync is this device's record of which device confirmed which key revision of a provider: IDs and numbers only.
type KeySync struct {
	path string
	mu   sync.Mutex
	m    map[string]map[string]int64
}

// OpenKeySync reads the record at path; a missing one starts empty. An unreadable one starts empty too: the only cost
// is pushing keys again.
func OpenKeySync(path string) (*KeySync, error) {
	k := &KeySync{path: path, m: map[string]map[string]int64{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read provider key record: %w", err)
	}
	if err := json.Unmarshal(b, &k.m); err != nil {
		log.Printf("providers: the key record could not be read, starting it over: %v", err)
		k.m = map[string]map[string]int64{}
	}
	return k, nil
}

// confirmed is the key revision deviceID was last heard to hold for providerID; false when it never was. Revision 0 is
// what a key saved before revisions were counted sits at, so it cannot stand for "never".
func (k *KeySync) confirmed(providerID, deviceID string) (int64, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	rev, ok := k.m[providerID][deviceID]
	return rev, ok
}

func (k *KeySync) note(providerID, deviceID string, rev int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m[providerID] == nil {
		k.m[providerID] = map[string]int64{}
	}
	k.m[providerID][deviceID] = rev
	k.save()
}

func (k *KeySync) drop(providerID string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.m[providerID]; !ok {
		return
	}
	delete(k.m, providerID)
	k.save()
}

func (k *KeySync) clear() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m = map[string]map[string]int64{}
	if k.path == "" {
		return
	}
	if err := os.Remove(k.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("providers: the key record could not be removed: %v", err)
	}
}

func (k *KeySync) save() {
	if k.path == "" {
		return
	}
	b, err := json.Marshal(k.m)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(k.path), 0o700)
	}
	if err == nil {
		err = os.WriteFile(k.path+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(k.path+".tmp", k.path)
	}
	if err != nil {
		log.Printf("providers: the key record could not be written: %v", err)
	}
}

// try is one push that did not get through.
type try struct {
	rev int64
	at  time.Time
}

// SyncKeys carries this device's keys to the account's own computers and servers that are to have them (decision 0200), are
// online and have not confirmed their revision (decision 0108). It runs each time the device saw its devices anew and after a key was saved or arrived.
// Nothing here is trouble for the person on this device: while logged out or cut off from the server there is nothing to
// go by, a device that could not take a key is left alone for a while, and what did not get through is only logged.
func (s *Service) SyncKeys(ctx context.Context) {
	a, err := s.signedIn()
	if err != nil {
		return
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	resp, _, err := s.fetch(ctx, a)
	if err != nil {
		return
	}
	if s.Devices == nil {
		return
	}
	keys, err := a.keys.All()
	if err != nil {
		log.Printf("providers: keys were not carried on, the key file could not be read: %v", err)
		return
	}
	if s.lastTry == nil {
		s.lastTry = map[string]try{}
	}
	every := s.KeyRetryEvery
	if every <= 0 {
		every = keyRetryEvery
	}
	record := s.keySync()
	for _, p := range resp.Providers {
		if !current(keys[p.ID], p) {
			continue
		}
		for _, d := range s.Devices() {
			if d.Info.DeviceID == a.self || d.Info.DeviceID == "" || !d.Online || !d.Mine || d.Kind != protocol.KindComputer && d.Kind != protocol.KindServer {
				continue
			}
			if !getsKey(p, resp.Routes, d.Info.DeviceID) {
				continue
			}
			if rev, ok := record.confirmed(p.ID, d.Info.DeviceID); ok && rev == p.KeyRevision {
				continue
			}
			if last := s.lastTry[p.ID+" "+d.Info.DeviceID]; last.rev == p.KeyRevision && time.Since(last.at) < every {
				continue
			}
			if err := s.pushKey(ctx, d.Info.DeviceID, p, keys[p.ID].Value); err != nil {
				s.lastTry[p.ID+" "+d.Info.DeviceID] = try{rev: p.KeyRevision, at: time.Now()}
				log.Printf("providers: the key of %s did not reach %s: %v", p.ID, d.Info.DeviceID, err)
				continue
			}
			record.note(p.ID, d.Info.DeviceID, p.KeyRevision)
		}
	}
}

// pushKey hands provider p's key to another of the account's devices: the body is the only place the key travels, and
// the request is never sent on anywhere else.
func (s *Service) pushKey(ctx context.Context, deviceID string, p protocol.ProviderConfig, key string) error {
	if s.Dial == nil {
		return errNoDial
	}
	rt := s.Dial()
	if rt == nil {
		return errNoDial
	}
	body, err := json.Marshal(protocol.ProviderKeyPush{APIKey: key, KeyRevision: p.KeyRevision, BaseURL: p.BaseURL})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, pushTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut,
		fmt.Sprintf("https://%s:%d/v1/provider-key/%s", deviceID, protocol.Port, url.PathEscape(p.ID)), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("answered %d", resp.StatusCode)
	}
	return nil
}

// ReceiveKey stores the key another of the account's computers or servers pushed for provider id (decision 0108). How
// this device reaches the provider is not touched, and a key older than the one here changes nothing.
func (s *Service) ReceiveKey(ctx context.Context, id string, push protocol.ProviderKeyPush) error {
	push.APIKey, push.BaseURL = strings.TrimSpace(push.APIKey), strings.TrimSpace(push.BaseURL)
	if push.APIKey == "" || push.BaseURL == "" {
		return &ValidationError{Msg: "缺少密钥或服务地址"}
	}
	a, err := s.signedIn()
	if err != nil {
		return err
	}
	p, _, err := s.find(ctx, a, id)
	if err != nil {
		return err
	}
	if p.Kind != protocol.ProviderAnthropic {
		return &ServiceError{http.StatusConflict, "这个供应商不需要密钥"}
	}
	k, _, err := a.keys.Get(id)
	if err != nil {
		return err
	}
	switch {
	case p.KeyCleared && push.KeyRevision <= p.KeyRevision, k.Value != "" && push.KeyRevision <= k.Revision:
		return nil
	case push.KeyRevision > p.KeyRevision:
		// The server may not have been read since the key was saved; it is read once more before the push is doubted.
		resp, synced, err := s.fetch(ctx, a)
		if err != nil {
			return err
		}
		if !synced {
			return &ServiceError{http.StatusConflict, "暂时读不到服务端的密钥版本，稍后再同步"}
		}
		at := slices.IndexFunc(resp.Providers, func(c protocol.ProviderConfig) bool { return c.ID == id })
		if at < 0 {
			return ErrNotFound
		}
		if p = resp.Providers[at]; p.KeyCleared && push.KeyRevision <= p.KeyRevision {
			return nil
		}
		if push.KeyRevision > p.KeyRevision {
			return &ServiceError{http.StatusConflict, "密钥的版本比服务端记录的新，稍后再同步"}
		}
	}
	if err := validateURL(p.Kind, push.BaseURL); err != nil {
		return err
	}
	return a.keys.Set(id, Key{Value: push.APIKey, Revision: push.KeyRevision, BaseURL: push.BaseURL})
}
