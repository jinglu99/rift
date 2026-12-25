package localsettings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"rift/internal/protocol"
	"rift/internal/providers"
	"rift/internal/serverclient"
)

var ctx = context.Background()

func gateway() protocol.ProviderConfig {
	return protocol.ProviderConfig{ID: "p_1", Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
		Models: []protocol.ModelInfo{{ID: "m1"}}, HomeDeviceID: providers.LocalDeviceID, KeyRevision: 1}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(filepath.Join(t.TempDir(), "local-settings.json"))
}

func add(t *testing.T, s *Store) protocol.ProviderConfig {
	t.Helper()
	p, err := s.PutProvider(ctx, gateway())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProviders(t *testing.T) {
	s := newStore(t)
	p := add(t, s)
	if p.Revision != 1 {
		t.Fatalf("created at revision %d", p.Revision)
	}
	if fi, err := os.Stat(s.path); err != nil || runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("file = %v %v", fi, err)
	}
	p.Name, p.KeyHeader = "新网关", protocol.KeyHeaderAPIKey
	if p, _ = s.PutProvider(ctx, p); p.Revision != 2 {
		t.Fatalf("updated to revision %d", p.Revision)
	}
	if err := s.PutProviderRoute(ctx, protocol.ProviderDeviceRoute{ProviderID: p.ID, DeviceID: providers.LocalDeviceID, Mode: protocol.RouteOff}); err != nil {
		t.Fatal(err)
	}
	// Another riftd run reads the same.
	got, err := NewStore(s.path).Providers(ctx)
	if err != nil || len(got.Providers) != 1 || got.Providers[0].Name != "新网关" || got.Providers[0].KeyHeader != protocol.KeyHeaderAPIKey || len(got.Routes) != 1 {
		t.Fatalf("read back %+v %v", got, err)
	}
	if err := s.DeleteProvider(ctx, p.ID, p.Revision); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Providers(ctx); len(got.Providers)+len(got.Routes) != 0 {
		t.Fatalf("left after deleting: %+v", got)
	}
}

func TestRefusals(t *testing.T) {
	s := newStore(t)
	add(t, s)
	stale, gone, bad := gateway(), gateway(), gateway()
	stale.Revision = 9
	gone.ID, gone.Revision = "p_gone", 1
	bad.ID, bad.BaseURL = "p_bad", "http://api.example.com"
	put := func(p protocol.ProviderConfig) error { _, err := s.PutProvider(ctx, p); return err }
	prefs := func(agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) error {
		_, err := s.PutAgentPrefs(ctx, agent, req)
		return err
	}
	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"made twice":              {put(gateway()), 409},
		"stale update":            {put(stale), 409},
		"update of a missing one": {put(gone), 404},
		"not valid":               {put(bad), 0},
		"stale delete":            {s.DeleteProvider(ctx, "p_1", 9), 409},
		"delete a missing one":    {s.DeleteProvider(ctx, "p_gone", 1), 404},
		"through another device": {s.PutProviderRoute(ctx, protocol.ProviderDeviceRoute{ProviderID: "p_1", DeviceID: providers.LocalDeviceID,
			Mode: protocol.RouteVia, ViaDeviceID: "dev_b"}), 400},
		"prefs of no agent":         {prefs("codex", protocol.SaveAgentPrefsRequest{}), 0},
		"default on a missing one":  {prefs(protocol.AgentClaudeCode, protocol.SaveAgentPrefsRequest{DefaultProviderID: "p_gone"}), 404},
		"prefs never saved, stale":  {prefs(protocol.AgentClaudeCode, protocol.SaveAgentPrefsRequest{Revision: 3}), 409},
		"effort agy does not offer": {prefs(protocol.AgentAntigravity, protocol.SaveAgentPrefsRequest{DefaultEffort: "high"}), 0},
	} {
		if tc.err == nil || status(tc.err) != tc.want {
			t.Errorf("%s: %v (status %d), want %d", name, tc.err, status(tc.err), tc.want)
		}
	}
	if err := os.WriteFile(s.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := put(gateway()); status(err) != 500 {
		t.Fatalf("a damaged file is not written over: %v", err)
	}
}

// fakePrefs is an account's settings; refuse is the answer to the next writes.
type fakePrefs struct {
	prefs  []protocol.AgentPrefs
	saved  []protocol.SaveAgentPrefsRequest
	refuse []error
	down   bool
}

func (f *fakePrefs) AgentPrefs(context.Context) (protocol.AgentPrefsResponse, error) {
	if f.down {
		return protocol.AgentPrefsResponse{}, serverclient.ErrUnreachable
	}
	return protocol.AgentPrefsResponse{Prefs: f.prefs}, nil
}

func (f *fakePrefs) PutAgentPrefs(_ context.Context, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error) {
	if len(f.refuse) > 0 {
		err := f.refuse[0]
		f.refuse = f.refuse[1:]
		return protocol.AgentPrefs{}, err
	}
	f.saved = append(f.saved, req)
	return protocol.AgentPrefs{Agent: agent}, nil
}

func TestImport(t *testing.T) {
	setup := func(t *testing.T) (*Service, *fakePrefs) {
		t.Helper()
		s := newStore(t)
		add(t, s)
		if _, err := s.PutAgentPrefs(ctx, protocol.AgentClaudeCode, protocol.SaveAgentPrefsRequest{DefaultProviderID: "p_1", DefaultModel: "m1",
			HiddenModels: []protocol.ModelRef{{ProviderID: "p_1", Model: "m2"}}}); err != nil {
			t.Fatal(err)
		}
		acct := &fakePrefs{}
		return &Service{Store: s, Account: func() (AccountPrefs, bool) { return acct, true },
			ImportProviders: func(ctx context.Context) (map[string]string, error) {
				return map[string]string{"p_1": "p_2"}, s.DeleteProvider(ctx, "p_1", 1)
			}}, acct
	}

	t.Run("prefs follow a renamed provider", func(t *testing.T) {
		s, acct := setup(t)
		if k, err := s.Kept(ctx); err != nil || len(k.Providers) != 1 || k.Providers[0] != "网关" || len(k.Agents) != 1 {
			t.Fatalf("kept = %+v %v", k, err)
		}
		left, err := s.Import(ctx)
		if err != nil || len(left.Providers)+len(left.Agents) != 0 {
			t.Fatalf("left %+v %v", left, err)
		}
		if got := acct.saved; len(got) != 1 || got[0].DefaultProviderID != "p_2" || got[0].HiddenModels[0].ProviderID != "p_2" || got[0].Revision != 0 {
			t.Fatalf("saved %+v", got)
		}
	})
	t.Run("the account's own settings stay", func(t *testing.T) {
		s, acct := setup(t)
		acct.prefs = []protocol.AgentPrefs{{Agent: protocol.AgentClaudeCode, DefaultModel: "opus"}}
		if left, err := s.Import(ctx); err != nil || len(left.Agents) != 0 || len(acct.saved) != 0 {
			t.Fatalf("left %+v, saved %+v, %v", left, acct.saved, err)
		}
	})
	t.Run("a default whose provider is gone", func(t *testing.T) {
		s, acct := setup(t)
		acct.refuse = []error{&serverclient.StatusError{Status: 404, Message: "找不到这个模型供应商"}}
		if _, err := s.Import(ctx); err != nil || len(acct.saved) != 1 || acct.saved[0].DefaultProviderID != "" || acct.saved[0].DefaultModel != "" {
			t.Fatalf("saved %+v, %v", acct.saved, err)
		}
	})
	t.Run("broken off, then tried again", func(t *testing.T) {
		s, acct := setup(t)
		acct.down = true
		if _, err := s.Import(ctx); err == nil {
			t.Fatal("no error with the server away")
		}
		if k, _ := s.Kept(ctx); len(k.Agents) != 1 {
			t.Fatalf("kept after failing: %+v", k)
		}
		acct.down = false
		s.ImportProviders = func(context.Context) (map[string]string, error) { return nil, nil }
		if _, err := s.Import(ctx); err != nil || len(acct.saved) != 1 || acct.saved[0].DefaultProviderID != "p_2" {
			t.Fatalf("saved %+v, %v", acct.saved, err)
		}
	})
	t.Run("logged out", func(t *testing.T) {
		s, acct := setup(t)
		s.Account = func() (AccountPrefs, bool) { return nil, false }
		if _, err := s.Import(ctx); !errors.Is(err, providers.ErrNotLoggedIn) || len(acct.saved) != 0 {
			t.Fatalf("import = %v", err)
		}
	})
}
