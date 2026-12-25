package providers

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"rift/internal/protocol"
)

// fakeBackend keeps what rift-server would, and records every request body so tests can look for leaked keys.
type fakeBackend struct {
	mu   sync.Mutex
	resp protocol.ProvidersResponse
	down bool
	// stale makes every provider write lose to a concurrent one.
	stale  bool
	bodies []string
	// taken is an ID a deleted provider still holds.
	taken string
	// read runs after a list was taken and before it is handed over; writing runs before a provider is stored.
	read, writing func()
	// legacy makes new providers ones from before there was a choice of who can use them.
	legacy bool
}

type statusErr int

func (e statusErr) Error() string   { return "status" }
func (e statusErr) HTTPStatus() int { return int(e) }

func (f *fakeBackend) record(v any) {
	b, _ := json.Marshal(v)
	f.bodies = append(f.bodies, string(b))
}

func (f *fakeBackend) Providers(context.Context) (protocol.ProvidersResponse, error) {
	if f.read != nil {
		defer f.read()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return protocol.ProvidersResponse{}, errors.New("连不上服务端")
	}
	b, _ := json.Marshal(f.resp)
	var out protocol.ProvidersResponse
	_ = json.Unmarshal(b, &out)
	return out, nil
}

func (f *fakeBackend) PutProvider(_ context.Context, p protocol.ProviderConfig) (protocol.ProviderConfig, error) {
	if f.writing != nil {
		f.writing()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(p)
	if f.down {
		return protocol.ProviderConfig{}, errors.New("连不上服务端")
	}
	if f.stale || f.taken != "" && f.taken == p.ID {
		return protocol.ProviderConfig{}, statusErr(409)
	}
	for i, cur := range f.resp.Providers {
		if cur.ID == p.ID {
			if cur.Revision != p.Revision {
				return protocol.ProviderConfig{}, statusErr(409)
			}
			p.Revision++
			f.resp.Providers[i] = p
			return p, nil
		}
	}
	if p.Revision != 0 {
		return protocol.ProviderConfig{}, statusErr(404)
	}
	p.Revision = 1
	if f.legacy {
		p.Sharing = protocol.SharingUnset
	}
	f.resp.Providers = append(f.resp.Providers, p)
	return p, nil
}

func (f *fakeBackend) DeleteProvider(_ context.Context, id string, rev int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resp.Providers = slices.DeleteFunc(f.resp.Providers, func(p protocol.ProviderConfig) bool { return p.ID == id })
	return nil
}

func (f *fakeBackend) PutProviderRoute(_ context.Context, r protocol.ProviderDeviceRoute) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.record(r)
	f.resp.Routes = slices.DeleteFunc(f.resp.Routes, func(x protocol.ProviderDeviceRoute) bool {
		return x.ProviderID == r.ProviderID && x.DeviceID == r.DeviceID
	})
	if r.Mode != "" {
		f.resp.Routes = append(f.resp.Routes, r)
	}
	return nil
}

// twoDevices returns services for devices A and B of one account sharing one server, where B goes via A as with any
// provider from before Sharing.
func twoDevices(t *testing.T) (a, b *Service, srv *fakeBackend) {
	t.Helper()
	srv = &fakeBackend{legacy: true}
	own := []string{"dev_a", "dev_b"}
	mk := func(self string) *Service {
		return &Service{Secrets: NewSecrets(filepath.Join(t.TempDir(), "provider-secrets.json")),
			Account: func() (Backend, string, []string, bool) { return srv, self, own, true }}
	}
	return mk("dev_a"), mk("dev_b"), srv
}

var gateway = protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
	Models: []protocol.ModelInfo{{ID: "claude-sonnet"}}, APIKey: "sk-secret"}

// A sync that read the server's list before a provider was made must not take the new provider's key for a deleted one's.
func TestKeyOfNewProviderOutlivesOlderList(t *testing.T) {
	ctx := context.Background()
	t.Run("made while the list was on its way", func(t *testing.T) {
		a, _, srv := twoDevices(t)
		var created protocol.ProviderView
		srv.read = func() {
			srv.read = nil
			var err error
			if created, err = a.Create(ctx, gateway); err != nil {
				t.Error(err)
			}
		}
		a.SyncKeys(ctx)
		if _, err := a.Launch(ctx, "", created.Provider.ID, nil); err != nil {
			t.Fatalf("launch after the sync: %v", err)
		}
	})
	t.Run("list read with the key already saved", func(t *testing.T) {
		a, _, srv := twoDevices(t)
		read, made, synced := make(chan struct{}), make(chan struct{}), make(chan struct{})
		srv.writing = func() {
			srv.read = func() { close(read); <-made }
			go func() { a.SyncKeys(ctx); close(synced) }()
			<-read
			srv.read = nil
		}
		created, err := a.Create(ctx, gateway)
		if err != nil {
			t.Fatal(err)
		}
		close(made)
		<-synced
		if _, err := a.Launch(ctx, "", created.Provider.ID, nil); err != nil {
			t.Fatalf("launch after the sync: %v", err)
		}
	})
}

func TestServiceCreateRoutesOtherDevicesViaHome(t *testing.T) {
	ctx := context.Background()
	a, b, srv := twoDevices(t)
	created, err := a.Create(ctx, gateway)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Provider.ID
	if !strings.HasPrefix(id, "p_") || created.Provider.HomeDeviceID != "dev_a" || !created.HasKey || !created.Self.Ready {
		t.Fatalf("created = %+v", created)
	}
	for _, body := range srv.bodies {
		if strings.Contains(body, "sk-secret") {
			t.Fatalf("the key reached the server: %s", body)
		}
	}

	la, err := a.Launch(ctx, "", id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if la.Mode != protocol.RouteDirect || la.key != "sk-secret" || len(la.Env) != 0 {
		t.Fatalf("A launch = %+v", la)
	}
	lb, err := b.Launch(ctx, "", id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lb.Mode != protocol.RouteVia || lb.ViaDeviceID != "dev_a" || lb.Env != nil {
		t.Fatalf("B launch = %+v", lb)
	}
	view, err := b.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Providers) != 1 || view.Providers[0].HasKey || view.Providers[0].Self.Mode != protocol.RouteVia || len(view.Providers[0].Devices) != 2 {
		t.Fatalf("B view = %+v", view)
	}
}

// An edit is written at the revision its form read; one that another device got in front of is refused.
func TestServiceEditAtAnOldRevisionLoses(t *testing.T) {
	ctx := context.Background()
	a, b, _ := twoDevices(t)
	created, err := a.Create(ctx, gateway)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Provider.ID
	edit := gateway
	edit.APIKey, edit.Name, edit.Revision = "", "新名字", created.Provider.Revision
	if _, err := b.Update(ctx, id, edit); err != nil {
		t.Fatal(err)
	}
	// The form A read is one revision behind now, and a later form sees B's name.
	edit.Name = "A 的名字"
	if _, err := a.Update(ctx, id, edit); err == nil {
		t.Fatal("stale revision must fail")
	}
	if v, err := a.List(ctx); err != nil || v.Providers[0].Provider.Name != "新名字" {
		t.Fatalf("A's refused edit changed the name: %+v %v", v, err)
	}
}

func TestServiceRefusals(t *testing.T) {
	ctx := context.Background()
	a, _, srv := twoDevices(t)
	noKey := gateway
	noKey.APIKey = ""
	if _, err := a.Create(ctx, noKey); err == nil {
		t.Fatal("an API provider needs its key where it is set up")
	}
	bad := gateway
	bad.BaseURL = "https://u:sk-secret@api.example.com"
	if _, err := a.Create(ctx, bad); err == nil {
		t.Fatal("key in the URL accepted")
	}
	if len(srv.bodies) != 0 {
		t.Fatalf("refused configs reached the server: %v", srv.bodies)
	}
	if has, _ := a.Secrets.All(); len(has) != 0 {
		t.Fatalf("refused configs left keys behind: %v", has)
	}

	created, _ := a.Create(ctx, gateway)
	if _, err := a.SetRoute(ctx, created.Provider.ID, protocol.ProviderDeviceRoute{DeviceID: "dev_a", Mode: protocol.RouteOff}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Launch(ctx, "", created.Provider.ID, nil); !errors.Is(err, ErrOff) {
		t.Fatalf("off launch err = %v", err)
	}
	if _, err := a.Launch(ctx, "", "p_missing", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing launch err = %v", err)
	}
	out := &Service{Secrets: a.Secrets, Account: func() (Backend, string, []string, bool) { return nil, "", nil, false }}
	if _, err := out.List(ctx); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("logged out err = %v", err)
	}
}

func TestServiceOutageUsesLastCopy(t *testing.T) {
	ctx := context.Background()
	a, _, srv := twoDevices(t)
	created, _ := a.Create(ctx, gateway)
	if v, err := a.List(ctx); err != nil || !v.Synced {
		t.Fatalf("list = %+v %v", v, err)
	}
	srv.down = true
	v, err := a.List(ctx)
	if err != nil || v.Synced || len(v.Providers) != 1 {
		t.Fatalf("offline list = %+v %v", v, err)
	}
	if _, err := a.Launch(ctx, "", created.Provider.ID, nil); err != nil {
		t.Fatalf("offline launch: %v", err)
	}
	if err := a.Forget(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.List(ctx); err == nil {
		t.Fatal("after Forget there is no copy to fall back on")
	}
	if has, _ := a.Secrets.All(); len(has) != 0 {
		t.Fatal("Forget kept keys")
	}
}

// Deleting a provider anywhere removes its key from every device at that device's next sync.
func TestServiceDropsKeysOfDeletedProviders(t *testing.T) {
	a, b, _ := twoDevices(t)
	ctx := context.Background()
	v, err := a.Create(ctx, gateway)
	if err != nil {
		t.Fatal(err)
	}
	keep, err := a.Create(ctx, gateway)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Delete(ctx, v.Provider.ID, v.Provider.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := a.List(ctx); err != nil {
		t.Fatal(err)
	}
	has, err := a.Secrets.All()
	if err != nil {
		t.Fatal(err)
	}
	if _, left := has[v.Provider.ID]; left || has[keep.Provider.ID].Value == "" {
		t.Fatalf("keys left on A = %v", has)
	}
}

// orphaned seeds a provider whose home left the account, as after a computer is removed or joins again under a new ID.
func orphaned(t *testing.T, srv *fakeBackend, keyOn *Service) {
	t.Helper()
	srv.resp = protocol.ProvidersResponse{
		Providers: []protocol.ProviderConfig{{ID: "p_1", Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
			Models: []protocol.ModelInfo{{ID: "claude-sonnet"}}, HomeDeviceID: "dev_old", Revision: 3}},
		Routes: []protocol.ProviderDeviceRoute{{ProviderID: "p_1", DeviceID: "dev_a", Mode: protocol.RouteDirect}},
	}
	if keyOn != nil {
		if err := keyOn.Secrets.Set("p_1", Key{Value: "sk-a", BaseURL: "https://api.example.com"}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServiceAdoptsProviderWhoseHomeLeft(t *testing.T) {
	ctx := context.Background()
	a, b, srv := twoDevices(t)
	orphaned(t, srv, a)
	before, err := b.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.Providers[0].Self.Ready {
		t.Fatalf("B borrowing from a removed device must not be ready: %+v", before.Providers[0].Self)
	}

	v, err := a.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p := v.Providers[0]; p.Provider.HomeDeviceID != "dev_a" || p.Self.Mode != protocol.RouteDirect || p.Self.Explicit || !p.Self.Ready {
		t.Fatalf("A after adopting = %+v", p)
	}
	after, err := b.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st := after.Providers[0].Self; st.Mode != protocol.RouteVia || st.ViaDeviceID != "dev_a" || !st.Ready {
		t.Fatalf("B after A adopted = %+v", st)
	}
	l, err := b.Launch(ctx, "", "p_1", nil)
	if err != nil || l.ViaDeviceID != "dev_a" {
		t.Fatalf("B launch = %+v %v", l, err)
	}
	for _, body := range srv.bodies {
		if strings.Contains(body, "sk-") {
			t.Fatalf("a key reached the server: %s", body)
		}
	}
}

func TestServiceAdoptsOnlyWithKeyAndGoneHome(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		own  []string
		home string
		key  bool
	}{
		{"no key here", []string{"dev_a", "dev_b"}, "dev_old", false},
		{"home still in the account", []string{"dev_a", "dev_b", "dev_old"}, "dev_old", true},
		{"devices not read yet", nil, "dev_old", true},
		{"already home", []string{"dev_a"}, "dev_a", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := &fakeBackend{}
			a := &Service{Secrets: NewSecrets(filepath.Join(t.TempDir(), "provider-secrets.json")),
				Account: func() (Backend, string, []string, bool) { return srv, "dev_a", tc.own, true }}
			key := a
			if !tc.key {
				key = nil
			}
			orphaned(t, srv, key)
			srv.resp.Providers[0].HomeDeviceID = tc.home
			if _, err := a.List(ctx); err != nil {
				t.Fatal(err)
			}
			if len(srv.bodies) != 0 || srv.resp.Providers[0].HomeDeviceID != tc.home {
				t.Fatalf("wrote %v, home now %s", srv.bodies, srv.resp.Providers[0].HomeDeviceID)
			}
		})
	}
}

func TestServiceAdoptionLosingTheRaceKeepsListing(t *testing.T) {
	ctx := context.Background()
	a, _, srv := twoDevices(t)
	orphaned(t, srv, a)
	srv.stale = true
	v, err := a.List(ctx)
	if err != nil {
		t.Fatalf("a lost adoption race must not fail the list: %v", err)
	}
	if v.Providers[0].Provider.HomeDeviceID != "dev_old" || !v.Providers[0].Self.Ready {
		t.Fatalf("view after lost race = %+v", v.Providers[0])
	}
}
