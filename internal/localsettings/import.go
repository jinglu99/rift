package localsettings

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"

	"rift/internal/protocol"
	"rift/internal/providers"
)

// AccountPrefs is where an account keeps its model settings (serverclient.Client in production).
type AccountPrefs interface {
	AgentPrefs(ctx context.Context) (protocol.AgentPrefsResponse, error)
	PutAgentPrefs(ctx context.Context, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error)
}

// Service adds what the Store keeps to the account logged in, when the user asks for it.
type Service struct {
	*Store
	// ImportProviders moves the providers with their keys, and says which got another ID (providers.Service.Import).
	ImportProviders func(ctx context.Context) (renamed map[string]string, err error)
	// Account is the current login; ok is false while logged out.
	Account func() (a AccountPrefs, ok bool)

	importing sync.Mutex
}

// Kept is what has not been added to an account.
func (s *Service) Kept(context.Context) (protocol.LocalSettings, error) {
	f, err := s.read()
	if err != nil {
		return protocol.LocalSettings{}, err
	}
	out := protocol.LocalSettings{Providers: []string{}, Agents: []protocol.AgentKind{}}
	for _, p := range f.Providers {
		out.Providers = append(out.Providers, p.Name)
	}
	for _, p := range f.Prefs {
		out.Agents = append(out.Agents, p.Agent)
	}
	return out, nil
}

// Import adds everything kept here to the account; what did not get through stays for another try.
func (s *Service) Import(ctx context.Context) (protocol.LocalSettings, error) {
	s.importing.Lock()
	defer s.importing.Unlock()
	a, ok := s.Account()
	if !ok {
		return protocol.LocalSettings{}, providers.ErrNotLoggedIn
	}
	renamed, err := s.ImportProviders(ctx)
	// Also after a failure: the ones that did get there are known by their new ID only now.
	if err := errors.Join(err, s.rename(renamed)); err != nil {
		return protocol.LocalSettings{}, err
	}
	if err := s.importPrefs(ctx, a); err != nil {
		return protocol.LocalSettings{}, err
	}
	return s.Kept(ctx)
}

// importPrefs adds the settings of the agents the account has none for; where it has, the account's stay.
func (s *Service) importPrefs(ctx context.Context, a AccountPrefs) error {
	f, err := s.read()
	if err != nil || len(f.Prefs) == 0 {
		return err
	}
	theirs, err := a.AgentPrefs(ctx)
	if err != nil {
		return err
	}
	for _, p := range f.Prefs {
		has := slices.ContainsFunc(theirs.Prefs, func(o protocol.AgentPrefs) bool { return o.Agent == p.Agent })
		if !has {
			if err := put(ctx, a, p); err != nil {
				return err
			}
		}
		if err := s.dropPrefs(p.Agent); err != nil {
			return err
		}
	}
	return nil
}

func put(ctx context.Context, a AccountPrefs, p protocol.AgentPrefs) error {
	req := protocol.SaveAgentPrefsRequest{DefaultProviderID: p.DefaultProviderID, DefaultModel: p.DefaultModel,
		DefaultEffort: p.DefaultEffort, HiddenModels: p.HiddenModels}
	_, err := a.PutAgentPrefs(ctx, p.Agent, req)
	if status(err) == http.StatusNotFound && req.DefaultProviderID != "" {
		// Its provider was deleted while it was the default, which leaves the setting pointing nowhere.
		req.DefaultProviderID, req.DefaultModel = "", ""
		_, err = a.PutAgentPrefs(ctx, p.Agent, req)
	}
	// Saved from another device since they were read: the account's stay here too.
	if status(err) == http.StatusConflict {
		return nil
	}
	return err
}

func status(err error) int {
	var st interface{ HTTPStatus() int }
	if errors.As(err, &st) {
		return st.HTTPStatus()
	}
	return 0
}
