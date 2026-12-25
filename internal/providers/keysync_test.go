package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

// keyNet is three computers of one account whose riftds hand keys to each other in-process: A holds the provider, B and
// C receive its key. A device can be made away, or made to run a riftd from before keys were pushed.
type keyNet struct {
	mu       sync.Mutex
	services map[string]*Service
	// pushes counts, per device, how often it was asked to take a key.
	pushes map[string]int
	down   map[string]bool
	old    map[string]bool
}

func (n *keyNet) router() http.RoundTripper {
	return roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		dev, _, _ := net.SplitHostPort(r.URL.Host)
		body, _ := io.ReadAll(r.Body)
		n.mu.Lock()
		down, old, to := n.down[dev], n.old[dev], n.services[dev]
		n.pushes[dev]++
		n.mu.Unlock()
		if down {
			return nil, errors.New("dial: no route to host")
		}
		if old || to == nil {
			return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("404 page not found\n")),
				Header: http.Header{}, Request: r}, nil
		}
		var push protocol.ProviderKeyPush
		_ = json.Unmarshal(body, &push)
		rec := httptest.NewRecorder()
		if err := to.ReceiveKey(r.Context(), strings.TrimPrefix(r.URL.Path, "/v1/provider-key/"), push); err != nil {
			status := http.StatusBadGateway
			var se *ServiceError
			var ve *ValidationError
			switch {
			case errors.As(err, &se):
				status = se.Status
			case errors.As(err, &ve):
				status = http.StatusBadRequest
			}
			rec.WriteHeader(status)
		} else {
			rec.WriteHeader(http.StatusNoContent)
		}
		return rec.Result(), nil
	})
}

// devices is what self's directory says: itself, two more computers of the account, a phone and a server someone
// shared with this account.
func (n *keyNet) devices(self string) []protocol.Device {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []protocol.Device
	for _, id := range []string{"dev_a", "dev_b", "dev_c"} {
		out = append(out, protocol.Device{Info: protocol.Info{DeviceID: id, Name: id}, Online: id == self || !n.down[id], Local: id == self, Mine: true, Kind: protocol.KindServer})
	}
	return append(out,
		protocol.Device{Info: protocol.Info{DeviceID: "dev_phone"}, Online: true, Mine: true, Kind: protocol.KindPhone},
		protocol.Device{Info: protocol.Info{DeviceID: "dev_theirs"}, Online: true, Kind: protocol.KindServer})
}

func (n *keyNet) pushed() map[string]int {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := map[string]int{}
	for id, c := range n.pushes {
		out[id] = c
	}
	return out
}

func (n *keyNet) set(f func(*keyNet)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f(n)
}

// newKeyNet returns the network, A's service (which has just set the provider up with a key), the server and the provider.
func newKeyNet(t *testing.T) (*keyNet, *Service, *fakeBackend, string) {
	t.Helper()
	return newKeyNetOn(t, &fakeBackend{legacy: true})
}

func newKeyNetOn(t *testing.T, srv *fakeBackend) (*keyNet, *Service, *fakeBackend, string) {
	t.Helper()
	n := &keyNet{services: map[string]*Service{}, pushes: map[string]int{}, down: map[string]bool{}, old: map[string]bool{}}
	mk := func(self string) *Service {
		ks, err := OpenKeySync(filepath.Join(t.TempDir(), "provider-key-sync.json"))
		if err != nil {
			t.Fatal(err)
		}
		return &Service{Secrets: NewSecrets(filepath.Join(t.TempDir(), "provider-secrets.json")), KeySync: ks,
			Account: func() (Backend, string, []string, bool) { return srv, self, []string{"dev_a", "dev_b", "dev_c"}, true },
			Dial:    func() http.RoundTripper { return n.router() },
			Devices: func() []protocol.Device { return n.devices(self) }}
	}
	for _, id := range []string{"dev_a", "dev_b", "dev_c"} {
		n.services[id] = mk(id)
	}
	created, err := n.services["dev_a"].Create(context.Background(), gateway)
	if err != nil {
		t.Fatal(err)
	}
	return n, n.services["dev_a"], srv, created.Provider.ID
}

// held is the key s keeps for id and the provider as the server has it.
func held(t *testing.T, s *Service, srv *fakeBackend, id string) (Key, protocol.ProviderConfig) {
	t.Helper()
	k, _, err := s.Secrets.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range srv.resp.Providers {
		if p.ID == id {
			return k, p
		}
	}
	t.Fatalf("the server no longer has %s", id)
	return k, protocol.ProviderConfig{}
}

// seen is how s lists id: whether it holds the account's key, whether a task could start here, and why not.
func seen(t *testing.T, s *Service, id string) (bool, bool, string) {
	t.Helper()
	v, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.Providers {
		if p.Provider.ID == id {
			return p.HasKey, p.Self.Ready, p.Self.Reason
		}
	}
	t.Fatalf("%s is not listed", id)
	return false, false, ""
}

// withKey is the provider's form as the server has it, with a new key typed in.
func withKey(srv *fakeBackend, id, key string) protocol.SaveProviderRequest {
	for _, p := range srv.resp.Providers {
		if p.ID == id {
			return protocol.SaveProviderRequest{Kind: p.Kind, Name: p.Name, BaseURL: p.BaseURL, Models: p.Models, APIKey: key, Revision: p.Revision}
		}
	}
	return protocol.SaveProviderRequest{}
}

func withoutKey(srv *fakeBackend, id string, change func(*protocol.SaveProviderRequest)) protocol.SaveProviderRequest {
	req := withKey(srv, id, "")
	req.APIKey = ""
	change(&req)
	return req
}

// A key typed anywhere is the account's one key: the server counts a new revision and nothing else changes about how
// any device reaches the provider. A device whose copy is behind the count must not use it, not even to relay.
func TestSavingAKeyMakesItTheAccountVersion(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNet(t)
	b := n.services["dev_b"]
	if k, p := held(t, a, srv, id); p.KeyRevision != 1 || p.KeyCleared || k != (Key{Value: "sk-secret", Revision: 1, BaseURL: gateway.BaseURL}) {
		t.Fatalf("a new provider with a key: server %+v, A keeps %+v", p, k)
	}

	// B types a key of its own for the same provider: the account moves to revision 2, and B's route is not touched.
	v, err := b.Update(ctx, id, withKey(srv, id, "sk-from-b"))
	if err != nil {
		t.Fatal(err)
	}
	if v.Provider.KeyRevision != 2 || v.Provider.HomeDeviceID != "dev_a" || v.Self.Mode != protocol.RouteVia || v.Self.Explicit {
		t.Fatalf("B after typing a key = %+v / %+v", v.Provider, v.Self)
	}
	if k, _ := held(t, b, srv, id); k != (Key{Value: "sk-from-b", Revision: 2, BaseURL: gateway.BaseURL}) {
		t.Fatalf("key kept on B = %+v", k)
	}
	// A's copy is one revision behind: it serves nothing with it until B's key arrives.
	if k, _ := held(t, a, srv, id); k != (Key{Value: "sk-secret", Revision: 1, BaseURL: gateway.BaseURL}) {
		t.Fatalf("A's copy changed without a push: %+v", k)
	}
	if has, ready, reason := seen(t, a, id); has || ready || reason != waitingForKey {
		t.Fatalf("A with an old key: has=%v ready=%v %q", has, ready, reason)
	}
	l, err := a.Launch(ctx, "", id, nil)
	if err == nil || l.Mode != protocol.RouteDirect {
		t.Fatalf("A launched on an old key: %+v %v", l, err)
	}
	wantStatus(t, err, 409, waitingForKey)
	rec := httptest.NewRecorder()
	a.Relay(rec, relayRequest("/v1/messages", "{}"), "dev_b", id, "/v1/messages")
	if rec.Code != http.StatusConflict {
		t.Fatalf("A relayed with an old key: %d %s", rec.Code, rec.Body)
	}
	if _, err := a.ListModels(ctx, protocol.ProbeProviderRequest{ProviderID: id, Kind: protocol.ProviderAnthropic, BaseURL: gateway.BaseURL}); err == nil {
		t.Fatal("A listed models with an old key")
	}
	for _, body := range srv.bodies {
		if strings.Contains(body, "sk-") {
			t.Fatalf("a key reached the server: %s", body)
		}
	}
}

func TestStaleKeyIsNotUsedUntilTheNewOneArrives(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNet(t)
	b := n.services["dev_b"]
	if _, err := b.SetRoute(ctx, id, protocol.ProviderDeviceRoute{DeviceID: "dev_b", Mode: protocol.RouteDirect}); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	if has, ready, _ := seen(t, b, id); !has || !ready {
		t.Fatal("B did not become ready on the key it received")
	}

	// A types a new key while B is away: B's copy is one revision behind until the push comes.
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-rotated")); err != nil {
		t.Fatal(err)
	}
	n.set(func(n *keyNet) { n.down["dev_b"] = true })
	a.SyncKeys(ctx)
	if has, ready, reason := seen(t, b, id); has || ready || reason != waitingForKey {
		t.Fatalf("B with a stale key: has=%v ready=%v %q", has, ready, reason)
	}
	if _, err := b.Launch(ctx, "", id, nil); err == nil {
		t.Fatal("B launched on a stale key")
	}
	n.set(func(n *keyNet) { n.down["dev_b"] = false })
	a.SyncKeys(ctx)
	if k, _ := held(t, b, srv, id); k != (Key{Value: "sk-rotated", Revision: 2, BaseURL: gateway.BaseURL}) {
		t.Fatalf("B's key after the push = %+v", k)
	}

	// The address is part of what a key was saved for: moved, the same key is good for nothing until it is typed again.
	if _, err := a.Update(ctx, id, withoutKey(srv, id, func(r *protocol.SaveProviderRequest) { r.BaseURL = "https://elsewhere.example.com" })); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Service{a, b} {
		if has, ready, reason := seen(t, s, id); has || ready || reason != waitingForKey {
			t.Fatalf("after the address moved: has=%v ready=%v %q", has, ready, reason)
		}
	}
	_, cur := held(t, a, srv, id)
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-elsewhere")); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	for _, s := range []*Service{a, b} {
		if k, _ := held(t, s, srv, id); k != (Key{Value: "sk-elsewhere", Revision: cur.KeyRevision + 1, BaseURL: "https://elsewhere.example.com"}) {
			t.Fatalf("key typed again for the new address = %+v", k)
		}
		if has, ready, _ := seen(t, s, id); !has || !ready {
			t.Fatal("a key typed for the new address is not in use")
		}
	}
}

func TestClearingAKeyClearsItEverywhere(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNet(t)
	b := n.services["dev_b"]
	if _, err := b.SetRoute(ctx, id, protocol.ProviderDeviceRoute{DeviceID: "dev_b", Mode: protocol.RouteDirect}); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	v, err := a.Update(ctx, id, withoutKey(srv, id, func(r *protocol.SaveProviderRequest) { r.ClearKey = true }))
	if err != nil {
		t.Fatal(err)
	}
	if v.Provider.KeyRevision != 2 || !v.Provider.KeyCleared {
		t.Fatalf("server after clearing = %+v", v.Provider)
	}
	if k, _, _ := a.Secrets.Get(id); k.Value != "" {
		t.Fatalf("A kept its key: %+v", k)
	}
	// B learns it on its next read; clearing is no reason to change how B reaches the provider.
	if has, ready, reason := seen(t, b, id); has || ready || reason != keyCleared {
		t.Fatalf("B after the clear: has=%v ready=%v %q", has, ready, reason)
	}
	if k, _, _ := b.Secrets.Get(id); k.Value != "" {
		t.Fatalf("B kept its key: %+v", k)
	}
	if st, _ := b.List(ctx); st.Providers[0].Self.Mode != protocol.RouteDirect || !st.Providers[0].Self.Explicit {
		t.Fatalf("clearing the key changed B's route: %+v", st.Providers[0].Self)
	}

	// A key typed again is revision 3, and it travels again, this time from B.
	if _, err := b.Update(ctx, id, withKey(srv, id, "sk-again")); err != nil {
		t.Fatal(err)
	}
	if _, p := held(t, b, srv, id); p.KeyRevision != 3 || p.KeyCleared {
		t.Fatalf("server after typing a key again = %+v", p)
	}
	b.SyncKeys(ctx)
	if k, _ := held(t, a, srv, id); k != (Key{Value: "sk-again", Revision: 3, BaseURL: gateway.BaseURL}) {
		t.Fatalf("A after B typed a key again = %+v", k)
	}
}

// A device whose save the server refused, or that lost the server on the way, keeps the key it had.
func TestFailedKeyChangeKeepsWhatTheDeviceHad(t *testing.T) {
	ctx := context.Background()
	_, a, srv, id := newKeyNet(t)
	before, _ := held(t, a, srv, id)
	clear := withoutKey(srv, id, func(r *protocol.SaveProviderRequest) { r.ClearKey = true })
	srv.stale = true
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-never")); err == nil {
		t.Fatal("a refused save must fail")
	}
	if k, _ := held(t, a, srv, id); k != before {
		t.Fatalf("A's key after a refused save = %+v, want %+v", k, before)
	}
	if _, err := a.Update(ctx, id, clear); err == nil {
		t.Fatal("a refused clear must fail")
	}
	if k, _ := held(t, a, srv, id); k != before {
		t.Fatalf("A's key after a refused clear = %+v, want %+v", k, before)
	}
	srv.stale, srv.down = false, true
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-never")); err == nil {
		t.Fatal("a save while the server is away must fail")
	}
	if k, _ := held(t, a, srv, id); k != before {
		t.Fatalf("A's key after the server went away = %+v, want %+v", k, before)
	}
}

// racing is a server where another device saves a key between this device's read and its first write.
type racing struct {
	fakeBackend
	lost bool
}

func (r *racing) PutProvider(ctx context.Context, p protocol.ProviderConfig) (protocol.ProviderConfig, error) {
	r.mu.Lock()
	if !r.lost {
		r.lost = true
		r.record(p)
		other := r.resp.Providers[0]
		other.Revision++
		other.KeyRevision++
		r.resp.Providers[0] = other
		r.mu.Unlock()
		return protocol.ProviderConfig{}, statusErr(409)
	}
	r.mu.Unlock()
	return r.fakeBackend.PutProvider(ctx, p)
}

// Two devices type a key at the same time: the server makes the later one write again on top of the first, so the
// revision counts both and the later key is the one every device ends up with.
func TestSimultaneousKeysCountBothAndKeepTheLater(t *testing.T) {
	ctx := context.Background()
	srv := &racing{}
	srv.resp = protocol.ProvidersResponse{Providers: []protocol.ProviderConfig{{ID: "p_1", Kind: protocol.ProviderAnthropic, Name: "网关",
		BaseURL: "https://api.example.com", HomeDeviceID: "dev_a", Revision: 1, Models: []protocol.ModelInfo{{ID: "m1"}}}}}
	mk := func(self string) *Service {
		return &Service{Secrets: NewSecrets(filepath.Join(t.TempDir(), "provider-secrets.json")),
			Account: func() (Backend, string, []string, bool) { return srv, self, []string{"dev_a", "dev_b"}, true }}
	}
	a, b := mk("dev_a"), mk("dev_b")
	a.Devices = func() []protocol.Device {
		return []protocol.Device{{Info: protocol.Info{DeviceID: "dev_b"}, Online: true, Mine: true, Kind: protocol.KindServer}}
	}
	a.Dial = func() http.RoundTripper {
		return roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			var push protocol.ProviderKeyPush
			_ = json.NewDecoder(r.Body).Decode(&push)
			rec := httptest.NewRecorder()
			if err := b.ReceiveKey(r.Context(), "p_1", push); err != nil {
				t.Errorf("B refused the push: %v", err)
			}
			return rec.Result(), nil
		})
	}
	v, err := a.Update(ctx, "p_1", protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: "https://api.example.com",
		Models: []protocol.ModelInfo{{ID: "m1"}}, APIKey: "sk-later", Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v.Provider.KeyRevision != 2 || v.Provider.Revision != 3 {
		t.Fatalf("server after both saved = %+v", v.Provider)
	}
	if k, _, _ := a.Secrets.Get("p_1"); k != (Key{Value: "sk-later", Revision: 2, BaseURL: "https://api.example.com"}) {
		t.Fatalf("A's key after the retry = %+v", k)
	}
	a.SyncKeys(ctx)
	if k, _, _ := b.Secrets.Get("p_1"); k != (Key{Value: "sk-later", Revision: 2, BaseURL: "https://api.example.com"}) {
		t.Fatalf("B's key after A's push = %+v", k)
	}
}

// Keys go to the account's online computers and servers that have not confirmed their revision, and to nobody else.
func TestKeysSyncToOnlineComputersOnly(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNet(t)
	b, c := n.services["dev_b"], n.services["dev_c"]
	n.set(func(n *keyNet) { n.down["dev_c"] = true })
	a.SyncKeys(ctx)
	if k, p := held(t, b, srv, id); k != (Key{Value: "sk-secret", Revision: p.KeyRevision, BaseURL: gateway.BaseURL}) {
		t.Fatalf("B's key after the push = %+v", k)
	}
	if k, _, _ := c.Secrets.Get(id); k.Value != "" {
		t.Fatalf("an away device was pushed a key: %+v", k)
	}
	if p := n.pushed(); p["dev_b"] != 1 || len(p) != 1 {
		t.Fatalf("pushes = %v, want exactly one to B: no phone, no shared server, not to A itself", p)
	}
	// Receiving changes nothing about how B reaches the provider.
	v, err := b.List(ctx)
	if err != nil || v.Providers[0].Self.Mode != protocol.RouteVia || v.Providers[0].Self.Explicit || v.Providers[0].Self.ViaDeviceID != "dev_a" || !v.Providers[0].Self.Ready {
		t.Fatalf("B's route after the push = %+v %v", v.Providers[0].Self, err)
	}
	// What is confirmed is not pushed again.
	a.SyncKeys(ctx)
	if p := n.pushed(); p["dev_b"] != 1 {
		t.Fatalf("pushed again for free: %v", p)
	}

	// C comes back: the next round reaches it.
	n.set(func(n *keyNet) { n.down["dev_c"] = false })
	a.SyncKeys(ctx)
	if k, _, _ := c.Secrets.Get(id); k.Value != "sk-secret" {
		t.Fatalf("C after coming back = %+v", k)
	}

	// A new key is a new revision: everyone gets it again.
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-rotated")); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	for _, s := range []*Service{b, c} {
		if k, _ := held(t, s, srv, id); k != (Key{Value: "sk-rotated", Revision: 2, BaseURL: gateway.BaseURL}) {
			t.Fatalf("key after the rotation = %+v", k)
		}
	}
	if p := n.pushed(); p["dev_b"] != 2 || p["dev_c"] != 2 || len(p) != 2 {
		t.Fatalf("pushes after the rotation = %v", p)
	}
}

// A device that could not take the key is left alone for a while and tried again later; none of this is trouble for
// the person using the device that pushes.
func TestSyncRetriesLaterWithoutComplaining(t *testing.T) {
	ctx := context.Background()
	n, a, _, id := newKeyNet(t)
	b := n.services["dev_b"]
	// B runs a riftd from before keys were pushed: it answers 404.
	n.set(func(n *keyNet) { n.old["dev_b"] = true })
	a.SyncKeys(ctx)
	if k, _, _ := b.Secrets.Get(id); k.Value != "" {
		t.Fatalf("an old riftd stored a key: %+v", k)
	}
	a.SyncKeys(ctx)
	if p := n.pushed(); p["dev_b"] != 1 {
		t.Fatalf("pushed again at once: %v", p)
	}
	n.set(func(n *keyNet) { n.old["dev_b"] = false })
	a.KeyRetryEvery = time.Nanosecond
	a.SyncKeys(ctx)
	if k, _, _ := b.Secrets.Get(id); k.Value != "sk-secret" {
		t.Fatalf("B after its riftd was updated = %+v", k)
	}
}

// A device pushes only what it holds: one without the key pushes nothing, and a local model is never pushed, as its
// address is the home device's own loopback.
func TestSyncOnlyPushesWhatThisDeviceHas(t *testing.T) {
	ctx := context.Background()
	n, a, _, _ := newKeyNet(t)
	b := n.services["dev_b"]
	b.SyncKeys(ctx)
	if p := n.pushed(); len(p) != 0 {
		t.Fatalf("a device without the key pushed something: %v", p)
	}
	if _, err := a.Create(ctx, protocol.SaveProviderRequest{Kind: protocol.ProviderLocal, Name: "本地", BaseURL: "http://127.0.0.1:11434",
		Models: []protocol.ModelInfo{{ID: "local-1"}}}); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	if p := n.pushed(); p["dev_b"] != 1 || p["dev_c"] != 1 || len(p) != 2 {
		t.Fatalf("pushes = %v, want one each for the API provider only", p)
	}
}

// A device that received a key carries it on: with A away, B is the one that brings C up to date.
func TestReceiverPushesTheKeyOn(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNet(t)
	b := n.services["dev_b"]
	n.set(func(n *keyNet) { n.down["dev_c"] = true })
	a.SyncKeys(ctx)
	if k, _ := held(t, b, srv, id); k.Value != "sk-secret" {
		t.Fatalf("B's key = %+v", k)
	}
	n.set(func(n *keyNet) { n.down["dev_a"], n.down["dev_c"] = true, false })
	b.SyncKeys(ctx)
	if k, _, _ := n.services["dev_c"].Secrets.Get(id); k != (Key{Value: "sk-secret", Revision: 1, BaseURL: gateway.BaseURL}) {
		t.Fatalf("C's key = %+v", k)
	}
}

func TestReceiveKeyRefusals(t *testing.T) {
	ctx := context.Background()
	n, _, _, id := newKeyNet(t)
	b := n.services["dev_b"]
	cases := []struct {
		name   string
		id     string
		push   protocol.ProviderKeyPush
		status int
		msg    string
	}{
		{"unknown provider", "p_none", protocol.ProviderKeyPush{APIKey: "sk-x", KeyRevision: 1, BaseURL: gateway.BaseURL}, 404, "找不到"},
		{"no key", id, protocol.ProviderKeyPush{KeyRevision: 1, BaseURL: gateway.BaseURL}, 400, "缺少密钥"},
		{"no address", id, protocol.ProviderKeyPush{APIKey: "sk-x", KeyRevision: 1}, 400, "缺少密钥"},
		{"an address with a password in it", id, protocol.ProviderKeyPush{APIKey: "sk-x", KeyRevision: 1, BaseURL: "https://u:p@api.example.com"}, 400, "服务地址"},
		{"ahead of what the server counts", id, protocol.ProviderKeyPush{APIKey: "sk-x", KeyRevision: 9, BaseURL: gateway.BaseURL}, 409, "版本"},
	}
	for _, tc := range cases {
		err := b.ReceiveKey(ctx, tc.id, tc.push)
		t.Run(tc.name, func(t *testing.T) { wantStatus(t, err, tc.status, tc.msg) })
		if k, _, _ := b.Secrets.Get(id); k.Value != "" {
			t.Fatalf("%s left a key: %+v", tc.name, k)
		}
	}
	local, err := b.Create(ctx, protocol.SaveProviderRequest{Kind: protocol.ProviderLocal, Name: "本地", BaseURL: "http://127.0.0.1:11434",
		Models: []protocol.ModelInfo{{ID: "local-1"}}})
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, b.ReceiveKey(ctx, local.Provider.ID, protocol.ProviderKeyPush{APIKey: "sk-x", BaseURL: "http://127.0.0.1:11434"}), 409, "不需要密钥")
}

func TestReceiveKeyKeepsTheNewest(t *testing.T) {
	ctx := context.Background()
	n, _, srv, id := newKeyNet(t)
	b := n.services["dev_b"]
	good := protocol.ProviderKeyPush{APIKey: "sk-secret", KeyRevision: 1, BaseURL: gateway.BaseURL}
	// A push from before an account's key was ever counted is still newer than nothing.
	if err := b.ReceiveKey(ctx, id, protocol.ProviderKeyPush{APIKey: "sk-ancient", BaseURL: gateway.BaseURL}); err != nil {
		t.Fatal(err)
	}
	if err := b.ReceiveKey(ctx, id, good); err != nil {
		t.Fatal(err)
	}
	// A push from before the key changed arrives late.
	if err := b.ReceiveKey(ctx, id, protocol.ProviderKeyPush{APIKey: "sk-ancient", BaseURL: gateway.BaseURL}); err != nil {
		t.Fatal(err)
	}
	if k, _ := held(t, b, srv, id); k != (Key{Value: "sk-secret", Revision: 1, BaseURL: gateway.BaseURL}) {
		t.Fatalf("B's key = %+v", k)
	}
	if err := b.ReceiveKey(ctx, id, good); err != nil {
		t.Fatalf("the same push twice: %v", err)
	}
	// A key the account cleared is gone for good: B's copy goes at its next read and a late push does not bring it back.
	a := n.services["dev_a"]
	if _, err := a.Update(ctx, id, withoutKey(srv, id, func(r *protocol.SaveProviderRequest) { r.ClearKey = true })); err != nil {
		t.Fatal(err)
	}
	if err := b.ReceiveKey(ctx, id, good); err != nil {
		t.Fatalf("a push of a cleared key = %v", err)
	}
	if k, _, _ := b.Secrets.Get(id); k.Value != "" {
		t.Fatalf("a cleared key came back: %+v", k)
	}
}

// A key file from before keys carried revisions still reads: such a key counts as revision 0 and takes the address in
// use, the one it must have been saved for (decision 0108).
func TestLegacyKeysCountAsCurrent(t *testing.T) {
	ctx := context.Background()
	a, _, srv := twoDevices(t)
	srv.resp = protocol.ProvidersResponse{Providers: []protocol.ProviderConfig{{ID: "p_old", Kind: protocol.ProviderAnthropic, Name: "旧",
		BaseURL: gateway.BaseURL, HomeDeviceID: "dev_a", Revision: 3, Models: []protocol.ModelInfo{{ID: "m1"}}}}}
	if err := os.WriteFile(a.Secrets.path, []byte(`{"keys":{"p_old":"sk-legacy"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := a.Launch(ctx, "", "p_old", nil)
	if err != nil || l.Mode != protocol.RouteDirect || l.key != "sk-legacy" {
		t.Fatalf("launch with a legacy key = %+v %v", l, err)
	}
	if k, _, _ := NewSecrets(a.Secrets.path).Get("p_old"); k != (Key{Value: "sk-legacy", BaseURL: gateway.BaseURL}) {
		t.Fatalf("the legacy key was not bound to its address: %+v", k)
	}
}

// A legacy key is carried on like any other. Revision 0 is also what a device that never confirmed reads as, so it
// must not pass for confirmed; confirmed at 0 is still not "never" once the record was read back, and a key typed in
// later is revision 1 and goes round again.
func TestLegacyKeysSyncToo(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNet(t)
	b, c := n.services["dev_b"], n.services["dev_c"]
	// The upgrade leaves A's key file and the server's count as they were.
	for i, p := range srv.resp.Providers {
		if p.ID == id {
			p.KeyRevision = 0
			srv.resp.Providers[i] = p
		}
	}
	if err := os.WriteFile(a.Secrets.path, []byte(`{"keys":{"`+id+`":"sk-secret"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := Key{Value: "sk-secret", BaseURL: gateway.BaseURL}

	a.SyncKeys(ctx)
	for _, s := range []*Service{b, c} {
		if k, _ := held(t, s, srv, id); k != legacy {
			t.Fatalf("a legacy key after the push = %+v", k)
		}
	}
	if p := n.pushed(); p["dev_b"] != 1 || p["dev_c"] != 1 || len(p) != 2 {
		t.Fatalf("pushes = %v, want one each", p)
	}
	if k, _ := held(t, a, srv, id); k != legacy {
		t.Fatalf("A's own key = %+v", k)
	}

	// Confirmed at 0 is not "never", also once the record was read back.
	a.SyncKeys(ctx)
	again, err := OpenKeySync(a.KeySync.path)
	if err != nil {
		t.Fatal(err)
	}
	a.KeySync = again
	a.SyncKeys(ctx)
	if p := n.pushed(); p["dev_b"] != 1 || p["dev_c"] != 1 {
		t.Fatalf("pushed again for free: %v", p)
	}

	// A key typed in later is revision 1: everyone gets it again.
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-rotated")); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	for _, s := range []*Service{b, c} {
		if k, _ := held(t, s, srv, id); k != (Key{Value: "sk-rotated", Revision: 1, BaseURL: gateway.BaseURL}) {
			t.Fatalf("the key after it was typed in again = %+v", k)
		}
	}
	if p := n.pushed(); p["dev_b"] != 2 || p["dev_c"] != 2 {
		t.Fatalf("pushes after the new key = %v", p)
	}
}

func TestKeySyncRecordOutlivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provider-key-sync.json")
	ks, err := OpenKeySync(path)
	if err != nil {
		t.Fatal(err)
	}
	ks.note("p_1", "dev_b", 2)
	ks.note("p_1", "dev_c", 2)
	ks.note("p_2", "dev_b", 5)
	ks.note("p_3", "dev_b", 0)
	again, err := OpenKeySync(path)
	if err != nil {
		t.Fatal(err)
	}
	if rev, ok := again.confirmed("p_1", "dev_b"); !ok || rev != 2 {
		t.Fatalf("p_1 on dev_b after reload = %d %v", rev, ok)
	}
	if rev, ok := again.confirmed("p_1", "dev_c"); !ok || rev != 2 {
		t.Fatalf("p_1 on dev_c after reload = %d %v", rev, ok)
	}
	if rev, ok := again.confirmed("p_2", "dev_b"); !ok || rev != 5 {
		t.Fatalf("p_2 on dev_b after reload = %d %v", rev, ok)
	}
	// Confirmed at 0 is a word on record; never confirmed is no word at all.
	if rev, ok := again.confirmed("p_3", "dev_b"); !ok || rev != 0 {
		t.Fatalf("a revision counted as 0 after reload = %d %v", rev, ok)
	}
	if rev, ok := again.confirmed("p_1", "dev_a"); ok {
		t.Fatalf("a device that never confirmed reads as confirmed at %d", rev)
	}
	again.drop("p_1")
	if _, ok := again.confirmed("p_1", "dev_b"); ok {
		t.Fatal("drop took the wrong provider")
	}
	if rev, ok := again.confirmed("p_2", "dev_b"); !ok || rev != 5 {
		t.Fatalf("p_2 on dev_b after the drop = %d %v", rev, ok)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("record file mode: %v %v", fi, err)
	}
	// The file holds IDs and numbers only.
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), `"p_2":{"dev_b":5}`) {
		t.Fatalf("record file = %s %v", b, err)
	}
}
