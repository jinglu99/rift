package providers

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// loggedOut is a device with nobody logged in; login hands it the account at srv.
func loggedOut(t *testing.T) (s *Service, kept, srv *fakeBackend, login func()) {
	t.Helper()
	kept, srv = &fakeBackend{}, &fakeBackend{}
	in := false
	s = &Service{Secrets: NewSecrets(filepath.Join(t.TempDir(), "provider-secrets.json")),
		Local: kept, LocalSecrets: NewSecrets(filepath.Join(t.TempDir(), "local-provider-secrets.json")),
		Account: func() (Backend, string, []string, bool) { return srv, "dev_a", []string{"dev_a"}, in }}
	return s, kept, srv, func() { in = true }
}

func mustCreate(t *testing.T, s *Service) protocol.ProviderView {
	t.Helper()
	v, err := s.Create(context.Background(), gateway)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func names(t *testing.T, s *Service) []string {
	t.Helper()
	v, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, p := range v.Providers {
		out = append(out, p.Provider.ID)
	}
	return out
}

func TestLoggedOutProviders(t *testing.T) {
	ctx := context.Background()
	s, kept, srv, login := loggedOut(t)
	v := mustCreate(t, s)
	if v.Provider.HomeDeviceID != LocalDeviceID || !v.Self.Ready || !v.HasKey {
		t.Fatalf("view = %+v", v)
	}
	l, err := s.Launch(ctx, "", v.Provider.ID, nil)
	if err != nil || l.key != "sk-secret" {
		t.Fatalf("launch = %+v %v", l, err)
	}
	if strings.Contains(strings.Join(kept.bodies, ""), "sk-secret") {
		t.Fatal("the key went into the settings file")
	}
	if keys, _ := s.Secrets.All(); len(keys) != 0 {
		t.Fatalf("a key kept while logged out is among the account's: %v", keys)
	}

	// Another device has no business with it, and there is no account to add it to.
	if _, _, err := s.relayKey(ctx, "dev_b", v.Provider.ID); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("relay while logged out = %v", err)
	}
	if err := s.ReceiveKey(ctx, v.Provider.ID, protocol.ProviderKeyPush{APIKey: "sk-x", BaseURL: "https://x"}); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("push while logged out = %v", err)
	}
	if _, err := s.Import(ctx); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("import while logged out = %v", err)
	}

	// After a login the account's list is its own, and tasks already on the provider go on.
	login()
	if got := names(t, s); len(got) != 0 {
		t.Fatalf("the account lists %v", got)
	}
	if l, err := s.Launch(ctx, "", v.Provider.ID, nil); err != nil || l.key != "sk-secret" {
		t.Fatalf("launch after login = %+v %v", l, err)
	}
	if l, err := s.reach(ctx, v.Provider.ID); err != nil || l.key != "sk-secret" {
		t.Fatalf("reach after login = %+v %v", l, err)
	}
	if len(srv.bodies) != 0 {
		t.Fatalf("the server was told without the user asking: %v", srv.bodies)
	}
	// Logging out of the account leaves it here.
	if err := s.Forget(); err != nil {
		t.Fatal(err)
	}
	if k, _, _ := s.LocalSecrets.Get(v.Provider.ID); k.Value != "sk-secret" {
		t.Fatal("logout took the key kept from before the login")
	}
}

// What was read from one login is never shown to the next, not even while its server cannot be reached.
func TestCacheIsOneAccounts(t *testing.T) {
	ctx := context.Background()
	first, second := &fakeBackend{}, &fakeBackend{down: true}
	cur := first
	s := &Service{Secrets: NewSecrets(filepath.Join(t.TempDir(), "s.json")),
		Account: func() (Backend, string, []string, bool) { return cur, "dev_a", nil, true }}
	mustCreate(t, s)
	names(t, s)
	cur = second
	if v, err := s.List(ctx); err == nil {
		t.Fatalf("another account's providers: %+v", v)
	}
}

func TestImport(t *testing.T) {
	ctx := context.Background()
	left := func(kept *fakeBackend) int { return len(kept.resp.Providers) }
	keyHere := func(t *testing.T, s *Service, id string) string {
		t.Helper()
		k, _, err := s.Secrets.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		return k.Value
	}

	t.Run("moves provider, key and off switch", func(t *testing.T) {
		s, kept, srv, login := loggedOut(t)
		id := mustCreate(t, s).Provider.ID
		if _, err := s.SetRoute(ctx, id, protocol.ProviderDeviceRoute{DeviceID: LocalDeviceID, Mode: protocol.RouteOff}); err != nil {
			t.Fatal(err)
		}
		login()
		renamed, err := s.Import(ctx)
		if err != nil || len(renamed) != 0 {
			t.Fatalf("import = %v %v", renamed, err)
		}
		if got := names(t, s); !slices.Equal(got, []string{id}) || srv.resp.Providers[0].HomeDeviceID != "dev_a" ||
			srv.resp.Providers[0].Sharing != protocol.SharingCustom {
			t.Fatalf("account has %+v", srv.resp.Providers)
		}
		if keyHere(t, s, id) != "sk-secret" || left(kept) != 0 {
			t.Fatal("the key did not come along, or the provider is still kept here")
		}
		if r := srv.resp.Routes; len(r) != 1 || r[0].DeviceID != "dev_a" || r[0].Mode != protocol.RouteOff {
			t.Fatalf("routes = %+v", r)
		}
		if strings.Contains(strings.Join(srv.bodies, ""), "sk-secret") {
			t.Fatal("the key went to the server")
		}
	})

	t.Run("server away, then back", func(t *testing.T) {
		s, kept, srv, login := loggedOut(t)
		id := mustCreate(t, s).Provider.ID
		login()
		srv.down = true
		if _, err := s.Import(ctx); err == nil || left(kept) != 1 || keyHere(t, s, id) != "" {
			t.Fatalf("err %v, kept %d", err, left(kept))
		}
		srv.down = false
		if _, err := s.Import(ctx); err != nil || left(kept) != 0 || keyHere(t, s, id) != "sk-secret" || srv.resp.Providers[0].Sharing != protocol.SharingPrivate {
			t.Fatalf("again: err %v, kept %d", err, left(kept))
		}
	})

	t.Run("already there from an import that was not answered", func(t *testing.T) {
		s, kept, srv, login := loggedOut(t)
		p := mustCreate(t, s).Provider
		login()
		p.HomeDeviceID = "dev_a"
		srv.resp.Providers = []protocol.ProviderConfig{p}
		if _, err := s.Import(ctx); err != nil || left(kept) != 0 || keyHere(t, s, p.ID) != "sk-secret" || len(srv.resp.Providers) != 1 {
			t.Fatalf("err %v, kept %d, account %+v", err, left(kept), srv.resp.Providers)
		}
	})

	t.Run("the account's key moved on since", func(t *testing.T) {
		s, _, srv, login := loggedOut(t)
		p := mustCreate(t, s).Provider
		login()
		p.HomeDeviceID, p.KeyRevision = "dev_a", 5
		srv.resp.Providers = []protocol.ProviderConfig{p}
		if err := s.Secrets.Set(p.ID, Key{Value: "sk-newer", Revision: 5, BaseURL: p.BaseURL}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Import(ctx); err != nil || keyHere(t, s, p.ID) != "sk-newer" {
			t.Fatalf("err %v, key %q", err, keyHere(t, s, p.ID))
		}
	})

	t.Run("its ID belongs to a deleted provider", func(t *testing.T) {
		s, kept, srv, login := loggedOut(t)
		id := mustCreate(t, s).Provider.ID
		login()
		srv.taken = id
		renamed, err := s.Import(ctx)
		if err != nil || left(kept) != 0 {
			t.Fatalf("err %v, kept %d", err, left(kept))
		}
		to := renamed[id]
		if got := names(t, s); to == "" || !slices.Equal(got, []string{to}) || keyHere(t, s, to) != "sk-secret" || keyHere(t, s, id) != "" {
			t.Fatalf("renamed %v, account %v", renamed, got)
		}
	})
}
