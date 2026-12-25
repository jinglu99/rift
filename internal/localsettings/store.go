// Package localsettings stands in for the rift-server account while this device is used without logging in: its model
// providers and model settings, never a key (decision 0187).
package localsettings

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
	"rift/internal/providers"
	"rift/internal/serverclient"
)

var (
	errNoProvider = &serverclient.StatusError{Status: http.StatusNotFound, Message: "找不到这个模型供应商"}
	errProvider   = &serverclient.StatusError{Status: http.StatusConflict, Message: "这个模型供应商刚在另一个窗口改过，请刷新后再改"}
	errPrefs      = &serverclient.StatusError{Status: http.StatusConflict, Message: "这个 Agent 的模型设置刚在别处改过，请刷新后再改"}
	errRoute      = &serverclient.StatusError{Status: http.StatusBadRequest, Message: "没有登录时只能选本机直连或不使用"}
)

type file struct {
	Providers []protocol.ProviderConfig      `json:"providers"`
	Routes    []protocol.ProviderDeviceRoute `json:"routes"`
	Prefs     []protocol.AgentPrefs          `json:"prefs"`
}

// Store keeps them in a 0600 JSON file, with the rules rift-server has for an account's.
type Store struct {
	path string
	mu   sync.Mutex
}

func NewStore(path string) *Store { return &Store{path: path} }

func (s *Store) load() (file, error) {
	var f file
	err := serverclient.LoadJSON(s.path, &f)
	if errors.Is(err, os.ErrNotExist) {
		return file{}, nil
	}
	if err != nil {
		return file{}, &serverclient.StatusError{Status: http.StatusInternalServerError,
			Message: "读不了这台电脑上保存的设置，请检查 " + filepath.Base(s.path)}
	}
	return f, nil
}

// change saves what do makes of the file, unless it fails.
func (s *Store) change(do func(*file) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return err
	}
	if err := do(&f); err != nil {
		return err
	}
	return serverclient.SaveJSON(s.path, f)
}

func (s *Store) read() (file, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func stamp() string { return time.Now().UTC().Format(time.RFC3339) }

func (f *file) provider(id string) int {
	return slices.IndexFunc(f.Providers, func(p protocol.ProviderConfig) bool { return p.ID == id })
}

func (s *Store) Providers(context.Context) (protocol.ProvidersResponse, error) {
	f, err := s.read()
	if err != nil {
		return protocol.ProvidersResponse{}, err
	}
	slices.SortStableFunc(f.Providers, func(a, b protocol.ProviderConfig) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return protocol.ProvidersResponse{Providers: f.Providers, Routes: f.Routes}, nil
}

// PutProvider creates (revision 0) or updates (the revision last read) one provider.
func (s *Store) PutProvider(_ context.Context, p protocol.ProviderConfig) (protocol.ProviderConfig, error) {
	p.Name, p.BaseURL = strings.TrimSpace(p.Name), strings.TrimSpace(p.BaseURL)
	if err := providers.Validate(p); err != nil {
		return protocol.ProviderConfig{}, err
	}
	err := s.change(func(f *file) error {
		at := f.provider(p.ID)
		switch {
		case at < 0 && p.Revision != 0:
			return errNoProvider
		case at >= 0 && f.Providers[at].Revision != p.Revision:
			return errProvider
		}
		p.Revision, p.UpdatedAt = p.Revision+1, stamp()
		if at < 0 {
			f.Providers = append(f.Providers, p)
		} else {
			f.Providers[at] = p
		}
		return nil
	})
	if err != nil {
		return protocol.ProviderConfig{}, err
	}
	return p, nil
}

// DeleteProvider removes a provider at the revision last read, with how it is reached.
func (s *Store) DeleteProvider(_ context.Context, id string, revision int64) error {
	return s.change(func(f *file) error {
		at := f.provider(id)
		if at < 0 {
			return errNoProvider
		}
		if f.Providers[at].Revision != revision {
			return errProvider
		}
		f.Providers = slices.Delete(f.Providers, at, at+1)
		f.Routes = slices.DeleteFunc(f.Routes, func(r protocol.ProviderDeviceRoute) bool { return r.ProviderID == id })
		return nil
	})
}

// PutProviderRoute sets how this device reaches a provider; there is no other device to go through.
func (s *Store) PutProviderRoute(_ context.Context, r protocol.ProviderDeviceRoute) error {
	if r.DeviceID != providers.LocalDeviceID || r.Mode != "" && r.Mode != protocol.RouteDirect && r.Mode != protocol.RouteOff {
		return errRoute
	}
	return s.change(func(f *file) error {
		if f.provider(r.ProviderID) < 0 {
			return errNoProvider
		}
		f.Routes = slices.DeleteFunc(f.Routes, func(o protocol.ProviderDeviceRoute) bool { return o.ProviderID == r.ProviderID })
		if r.Mode != "" {
			r.ViaDeviceID, r.UpdatedAt = "", stamp()
			f.Routes = append(f.Routes, r)
		}
		return nil
	})
}

func (s *Store) AgentPrefs(context.Context) (protocol.AgentPrefsResponse, error) {
	f, err := s.read()
	if err != nil {
		return protocol.AgentPrefsResponse{}, err
	}
	return protocol.AgentPrefsResponse{Prefs: append([]protocol.AgentPrefs{}, f.Prefs...)}, nil
}

// PutAgentPrefs saves one agent's settings at the revision last read, 0 for the first save.
func (s *Store) PutAgentPrefs(_ context.Context, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error) {
	p, err := providers.CheckAgentPrefs(agent, req)
	if err != nil {
		return protocol.AgentPrefs{}, err
	}
	err = s.change(func(f *file) error {
		if p.DefaultProviderID != "" && f.provider(p.DefaultProviderID) < 0 {
			return errNoProvider
		}
		at := slices.IndexFunc(f.Prefs, func(o protocol.AgentPrefs) bool { return o.Agent == agent })
		if at < 0 && p.Revision != 0 || at >= 0 && f.Prefs[at].Revision != p.Revision {
			return errPrefs
		}
		p.Revision, p.UpdatedAt = p.Revision+1, stamp()
		if at < 0 {
			f.Prefs = append(f.Prefs, p)
		} else {
			f.Prefs[at] = p
		}
		return nil
	})
	if err != nil {
		return protocol.AgentPrefs{}, err
	}
	return p, nil
}

// rename points the model settings at providers that went into the account under another ID.
func (s *Store) rename(ids map[string]string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.change(func(f *file) error {
		for i := range f.Prefs {
			p := &f.Prefs[i]
			if to, ok := ids[p.DefaultProviderID]; ok {
				p.DefaultProviderID = to
			}
			for j := range p.HiddenModels {
				if to, ok := ids[p.HiddenModels[j].ProviderID]; ok {
					p.HiddenModels[j].ProviderID = to
				}
			}
		}
		return nil
	})
}

func (s *Store) dropPrefs(agent protocol.AgentKind) error {
	return s.change(func(f *file) error {
		f.Prefs = slices.DeleteFunc(f.Prefs, func(p protocol.AgentPrefs) bool { return p.Agent == agent })
		return nil
	})
}
