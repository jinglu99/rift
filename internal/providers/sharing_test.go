package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"rift/internal/protocol"
)

func TestResolveSharing(t *testing.T) {
	// dev_c and even the home have a route left from when devices were set one by one.
	routes := []protocol.ProviderDeviceRoute{
		{ProviderID: "p_1", DeviceID: "dev_a", Mode: protocol.RouteOff},
		{ProviderID: "p_1", DeviceID: "dev_c", Mode: protocol.RouteVia, ViaDeviceID: "dev_b"},
	}
	for _, tc := range []struct {
		sharing protocol.Sharing
		// How the home, a device without a route and dev_c reach it: mode, then the device in between.
		home, other, routed string
	}{
		{protocol.SharingPrivate, "direct ", "off ", "off "},
		{protocol.SharingShared, "direct ", "direct ", "direct "},
		{protocol.SharingRelay, "direct ", "via dev_a", "via dev_a"},
		{protocol.SharingCustom, "off ", "off ", "via dev_b"},
		{protocol.SharingUnset, "off ", "via dev_a", "via dev_b"},
	} {
		p := valid()
		p.Sharing = tc.sharing
		for device, want := range map[string]string{"dev_a": tc.home, "dev_b": tc.other, "dev_c": tc.routed} {
			st := Resolve(p, routes, device)
			if got := string(st.Mode) + " " + st.ViaDeviceID; got != want || st.DeviceID != device {
				t.Errorf("%q on %s = %q, want %q", tc.sharing, device, got, want)
			}
		}
		if st := Resolve(p, nil, "dev_a"); st.Mode != protocol.RouteDirect || st.Explicit {
			t.Errorf("%q: the home without a route = %+v", tc.sharing, st)
		}
	}
}

func TestSharingIsChecked(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*protocol.ProviderConfig)
		want string
	}{
		{"unknown", func(p *protocol.ProviderConfig) { p.Sharing = "friends" }, "不认识"},
		{"shared on loopback", func(p *protocol.ProviderConfig) {
			p.Sharing, p.BaseURL = protocol.SharingShared, "http://127.0.0.1:8080"
		}, "不能选「共享」"},
		{"a shared local model", func(p *protocol.ProviderConfig) {
			p.Sharing, p.Kind, p.BaseURL = protocol.SharingShared, protocol.ProviderLocal, "http://localhost:11434"
		}, "不能选「共享」"},
		{"shared elsewhere", func(p *protocol.ProviderConfig) { p.Sharing = protocol.SharingShared }, ""},
		{"relayed from loopback", func(p *protocol.ProviderConfig) {
			p.Sharing, p.BaseURL = protocol.SharingRelay, "http://127.0.0.1:8080"
		}, ""},
	} {
		p := valid()
		tc.edit(&p)
		if err := Validate(p); tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s = %v, want %q", tc.name, err, tc.want)
		}
	}
}

// share has s choose who can use provider id, as a form that changes nothing else does.
func share(t *testing.T, s *Service, srv *fakeBackend, id string, to protocol.Sharing) (protocol.ProviderView, error) {
	t.Helper()
	return s.Update(context.Background(), id, withoutKey(srv, id, func(r *protocol.SaveProviderRequest) { r.Sharing = to }))
}

func holders(t *testing.T, n *keyNet, id string) string {
	t.Helper()
	var out []string
	for name, s := range n.services {
		if k, _, err := s.Secrets.Get(id); err != nil {
			t.Fatal(err)
		} else if k.Value != "" {
			out = append(out, name+"="+k.Value)
		}
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// A new provider is its home's alone. Another device can open it up and close it again; the key follows only to the
// devices that use it themselves, and one that got there stays, unused.
func TestKeysFollowWhoCanUseTheProvider(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNetOn(t, &fakeBackend{})
	b, c := n.services["dev_b"], n.services["dev_c"]
	a.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-secret" {
		t.Fatalf("a new provider's key is on %s", got)
	}
	if _, ready, reason := seen(t, b, id); ready || reason != errPrivate.Msg {
		t.Fatalf("B with A's private provider: ready=%v %q", ready, reason)
	}
	_, err := b.Launch(ctx, "", id, nil)
	wantStatus(t, err, 409, errPrivate.Msg)

	v, err := share(t, b, srv, id, protocol.SharingRelay)
	if err != nil || v.Self.Mode != protocol.RouteVia || v.Self.ViaDeviceID != "dev_a" || !v.Self.Ready {
		t.Fatalf("B after opening it up = %+v %v", v.Self, err)
	}
	a.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-secret" {
		t.Fatalf("a relayed provider's key is on %s", got)
	}

	if _, err := share(t, b, srv, id, protocol.SharingShared); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-secret dev_b=sk-secret dev_c=sk-secret" {
		t.Fatalf("a shared provider's key is on %s", got)
	}
	if has, ready, reason := seen(t, c, id); !has || !ready {
		t.Fatalf("C with the shared provider: has=%v ready=%v %q", has, ready, reason)
	}

	if _, err := share(t, b, srv, id, protocol.SharingPrivate); err != nil {
		t.Fatal(err)
	}
	if has, ready, _ := seen(t, c, id); !has || ready {
		t.Fatalf("C once it is private again: has=%v ready=%v", has, ready)
	}
	// The next key stays home.
	if _, err := a.Update(ctx, id, withKey(srv, id, "sk-next")); err != nil {
		t.Fatal(err)
	}
	a.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-next dev_b=sk-secret dev_c=sk-secret" {
		t.Fatalf("after a new key for the private provider: %s", got)
	}
	// An edit that does not mention it leaves it be.
	if _, p := held(t, a, srv, id); p.Sharing != protocol.SharingPrivate {
		t.Fatalf("a new key changed who can use it: %q", p.Sharing)
	}
}

func TestCustomKeysGoToDirectDevicesOnly(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNetOn(t, &fakeBackend{})
	if _, err := share(t, a, srv, id, protocol.SharingCustom); err != nil {
		t.Fatal(err)
	}
	for dev, r := range map[string]protocol.ProviderDeviceRoute{"dev_b": {Mode: protocol.RouteVia, ViaDeviceID: "dev_a"}, "dev_c": {Mode: protocol.RouteDirect}} {
		r.DeviceID = dev
		if _, err := a.SetRoute(ctx, id, r); err != nil {
			t.Fatal(err)
		}
	}
	a.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-secret dev_c=sk-secret" {
		t.Fatalf("the key is on %s", got)
	}
}

// A key typed on a device that does not use the provider itself waits there for the home, and goes nowhere else.
func TestKeyTypedElsewhereWaitsForTheHome(t *testing.T) {
	ctx := context.Background()
	n, a, srv, id := newKeyNetOn(t, &fakeBackend{})
	b := n.services["dev_b"]
	n.set(func(n *keyNet) { n.down["dev_a"] = true })
	if _, err := b.Update(ctx, id, withKey(srv, id, "sk-from-b")); err != nil {
		t.Fatal(err)
	}
	b.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-secret dev_b=sk-from-b" {
		t.Fatalf("with the home away: %s", got)
	}
	n.set(func(n *keyNet) { n.down["dev_a"] = false })
	b.SyncKeys(ctx)
	if got := holders(t, n, id); got != "dev_a=sk-from-b dev_b=sk-from-b" {
		t.Fatalf("with the home back: %s", got)
	}
	if has, ready, _ := seen(t, a, id); !has || !ready {
		t.Fatal("the home cannot use the key it was sent")
	}
}

// A riftd from before Sharing asks its home to forward whatever the account chose; the home knows better.
func TestRelayRefusesDevicesLeftOut(t *testing.T) {
	ctx := context.Background()
	up := newFakeProvider(t)
	up.letGo()
	a, _, srv := twoDevices(t)
	srv.legacy = false
	form := gateway
	form.BaseURL = up.srv.URL
	v, err := a.Create(ctx, form)
	if err != nil {
		t.Fatal(err)
	}
	id := v.Provider.ID
	ask := func() (int, string) {
		rec := httptest.NewRecorder()
		a.Relay(rec, relayRequest("/v1/messages", relayBody), "dev_b", id, "/v1/messages")
		return rec.Code, rec.Body.String()
	}
	if code, body := ask(); code != http.StatusForbidden || !strings.Contains(body, "没有开放给") {
		t.Fatalf("B through A's private provider = %d %s", code, body)
	}
	if got, _ := up.requests(); len(got) != 0 {
		t.Fatal("the refused request reached the provider")
	}
	if _, err := share(t, a, srv, id, protocol.SharingRelay); err != nil {
		t.Fatal(err)
	}
	if code, body := ask(); code != http.StatusOK {
		t.Fatalf("B once A forwards = %d %s", code, body)
	}
}

// A home from before Sharing would hand the key to everyone, so nobody can promise otherwise for it.
func TestSharingNeedsAHomeThatFollowsIt(t *testing.T) {
	n, a, srv, id := newKeyNet(t)
	b := n.services["dev_b"]
	home := protocol.Info{DeviceID: "dev_a", Name: "gpu-box", RiftdVersion: "0.1.5"}
	b.Devices = func() []protocol.Device {
		return []protocol.Device{{Info: home, Mine: true, Kind: protocol.KindServer}}
	}
	_, err := share(t, b, srv, id, protocol.SharingPrivate)
	wantStatus(t, err, 409, "gpu-box 上的 Rift 版本太旧")
	if _, p := held(t, a, srv, id); p.Sharing != protocol.SharingUnset || p.Revision != 1 {
		t.Fatalf("the refused choice was stored: %+v", p)
	}
	// Everything else about it can still be edited, and it stays a provider from before.
	if v, err := share(t, b, srv, id, ""); err != nil || v.Provider.Sharing != protocol.SharingUnset {
		t.Fatalf("an edit that leaves it be = %+v %v", v.Provider, err)
	}
	home.ProviderSharing = true
	if v, err := share(t, b, srv, id, protocol.SharingPrivate); err != nil || v.Provider.Sharing != protocol.SharingPrivate {
		t.Fatalf("after the home was updated = %+v %v", v.Provider, err)
	}
}

// Without an account there is nobody to share with, and no field an older settings file does not know.
func TestSharingMeansNothingWhileLoggedOut(t *testing.T) {
	s, kept, _, _ := loggedOut(t)
	form := gateway
	form.Sharing = protocol.SharingRelay
	v, err := s.Create(context.Background(), form)
	if err != nil {
		t.Fatal(err)
	}
	form.Revision = v.Provider.Revision
	if _, err := s.Update(context.Background(), v.Provider.ID, form); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(kept.resp); strings.Contains(string(b), "sharing") {
		t.Fatalf("kept = %s", b)
	}
}
