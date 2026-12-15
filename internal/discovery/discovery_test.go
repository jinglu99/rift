package discovery

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"rift/internal/devices"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/tailnet"
)

// memNet is an in-memory tailnet whose peers are mutual-TLS-1.3 servers.
type memNet struct {
	mu      sync.Mutex
	peers   []tailnet.Peer
	servers map[string]string
	changes chan struct{}
}

func (m *memNet) Up(context.Context, string, string) error { return nil }
func (m *memNet) Self() tailnet.Peer                       { return tailnet.Peer{NodeID: "nSelf"} }
func (m *memNet) Listen(int) (net.Listener, error)         { return nil, errors.New("unused") }
func (m *memNet) WhoIs(context.Context, string) (tailnet.Peer, error) {
	return tailnet.Peer{}, errors.New("unused")
}
func (m *memNet) Changes() <-chan struct{} { return m.changes }
func (m *memNet) Close() error             { return nil }
func (m *memNet) Peers(context.Context) ([]tailnet.Peer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]tailnet.Peer(nil), m.peers...), nil
}
func (m *memNet) Dial(ctx context.Context, id string, _ int) (net.Conn, error) {
	m.mu.Lock()
	addr, ok := m.servers[id]
	m.mu.Unlock()
	if !ok {
		return nil, errors.New("no route")
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

type fakeServer struct {
	list []protocol.AccessibleDevice
	err  error
}

func (f *fakeServer) AccessibleDevices(context.Context) ([]protocol.AccessibleDevice, error) {
	return f.list, f.err
}

type fakePeer struct {
	addr string
	pub  string
}

func riftd(t *testing.T, info protocol.Info, status int) fakePeer {
	t.Helper()
	key, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/info" || r.Header.Get("Authorization") != "Rift tok" {
			http.Error(w, "forbidden", 403)
			return
		}
		if status != 200 {
			http.Error(w, "nope", status)
			return
		}
		_ = json.NewEncoder(w).Encode(info)
	})}
	go func() { _ = srv.Serve(peerlink.NewTLSListener(rawLn, peerlink.ServerTLS(key, nil))) }()
	t.Cleanup(func() { _ = srv.Close() })
	return fakePeer{addr: rawLn.Addr().String(), pub: peerlink.EncodePubkey(key.Public().(ed25519.PublicKey))}
}

func TestRefresh(t *testing.T) {
	dev := []string{protocol.TagDevice}
	pB := riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version, Load: protocol.Load{RunningTasks: 1}}, 200)
	pDeny := riftd(t, protocol.Info{}, 403)
	pUntagged := riftd(t, protocol.Info{Name: "untagged", Protocol: protocol.Version}, 200)
	pForeign := riftd(t, protocol.Info{Name: "not mine", Protocol: protocol.Version}, 200)
	pRelay := riftd(t, protocol.Info{Name: "relay-only", Protocol: protocol.Version}, 200)

	n := &memNet{changes: make(chan struct{}), servers: map[string]string{
		"nB":        pB.addr,
		"nDeny":     pDeny.addr,
		"nUntagged": pUntagged.addr,
		"nForeign":  pForeign.addr,
	}}
	n.peers = []tailnet.Peer{
		{NodeID: "nB", Tags: dev, Online: true, Direct: true},
		{NodeID: "nDeny", Tags: dev, Online: true, Direct: true},
		{NodeID: "nAsleep", Tags: dev, Online: false},
		{NodeID: "nUntagged", Online: true},
		{NodeID: "nForeign", Tags: dev, Online: true},
	}
	srv := &fakeServer{list: []protocol.AccessibleDevice{
		{DeviceID: "d1", NodeID: "nSelf", Name: "me", Mine: true, Pubkey: pB.pub},
		{DeviceID: "d2", NodeID: "nB", Name: "box", Kind: protocol.KindServer, OwnerName: "Bob", Pubkey: pB.pub, Protocol: protocol.Version},
		{DeviceID: "d3", NodeID: "nDeny", Name: "deny", Mine: true, Pubkey: pDeny.pub, Protocol: protocol.Version},
		{DeviceID: "d4", NodeID: "nAsleep", Name: "asleep", Mine: true, Pubkey: pB.pub},
		{DeviceID: "d5", NodeID: "nUntagged", Name: "untagged", Mine: true, Pubkey: pUntagged.pub},
		{DeviceID: "d6", NodeID: "nGone", Name: "not in tailnet", Mine: true, Pubkey: pB.pub},
		{DeviceID: "d7", Name: "relay box", Mine: true, Pubkey: pRelay.pub, RelayOnline: true, Protocol: protocol.Version},
	}}
	cliKey, _ := peerlink.GenerateKey()
	pins, err := peerlink.OpenPins(filepath.Join(t.TempDir(), "peers.json"))
	if err != nil {
		t.Fatal(err)
	}
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key:         cliKey,
		Pins:        pins,
		DialTailnet: n.Dial,
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			if deviceID == "d7" {
				return (&net.Dialer{}).DialContext(ctx, "tcp", pRelay.addr)
			}
			return nil, errors.New("offline on relay")
		},
	})
	rt := dialer.Transport(func(context.Context) (string, error) { return "tok", nil })
	dir := devices.NewDirectory(nil)
	d := &Discoverer{
		SelfDeviceID:       "d1",
		Net:                func() tailnet.Network { return n },
		ServerCapabilities: func() (bool, bool) { return true, true },
		Server:             srv,
		Dialer:             dialer,
		Dir:                dir,
		Client:             &http.Client{Transport: rt},
	}
	ctx := context.Background()
	d.Refresh(ctx)

	got := map[string]protocol.Device{}
	for _, x := range dir.List() {
		got[x.Info.DeviceID] = x
	}
	if len(got) != 6 {
		t.Fatalf("directory = %+v", got)
	}
	if b := got["d2"]; !b.Online || b.Path != protocol.PathDirect || b.Info.Load.RunningTasks != 1 || b.Info.DeviceID != "d2" || b.Kind != protocol.KindServer || b.OwnerName != "Bob" || b.Mine {
		t.Fatalf("d2 = %+v", b)
	}
	if r := got["d7"]; !r.Online || r.Path != protocol.PathServerRelay || r.Info.Name != "relay-only" {
		t.Fatalf("d7 = %+v", r)
	}
	if x := got["d3"]; x.Online || !strings.Contains(x.Error, "403") {
		t.Fatalf("d3 = %+v", x)
	}
	for _, id := range []string{"d4", "d5", "d6"} {
		if got[id].Online || !got[id].Mine {
			t.Fatalf("%s online: %+v", id, got[id])
		}
	}
	if _, ok := got["d1"]; ok {
		t.Fatal("self listed as a remote device")
	}

	// Server outage keeps the last list; removal from the server drops the device.
	srv.err = errors.New("down")
	d.Refresh(ctx)
	if _, ok := dir.Get("d2"); !ok {
		t.Fatal("server outage emptied the directory")
	}
	srv.err = nil
	srv.list = srv.list[:2]
	srv.list[1].OwnerName = "Bobby"
	d.Refresh(ctx)
	if l := dir.List(); len(l) != 1 || l[0].Info.DeviceID != "d2" {
		t.Fatalf("after unshare = %+v", l)
	}

	n.mu.Lock()
	n.peers[0].Online = false
	n.mu.Unlock()
	d.Refresh(ctx)
	if b, _ := dir.Get("d2"); b.Online || b.Path != "" || b.Info.Name != "box" || b.OwnerName != "Bobby" {
		t.Fatalf("d2 after going offline = %+v", b)
	}
}

func TestRefreshRelayOnlyWithoutTailnet(t *testing.T) {
	p := riftd(t, protocol.Info{Name: "srv-relay", Protocol: protocol.Version}, 200)
	cliKey, _ := peerlink.GenerateKey()
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key: cliKey,
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", p.addr)
		},
	})
	dir := devices.NewDirectory(nil)
	d := &Discoverer{
		SelfDeviceID:       "d_self",
		Net:                func() tailnet.Network { return nil },
		ServerCapabilities: func() (bool, bool) { return false, false },
		Server: &fakeServer{list: []protocol.AccessibleDevice{
			{DeviceID: "d_srv", Name: "srv-relay", Mine: true, Pubkey: p.pub, RelayOnline: true, Protocol: protocol.Version},
		}},
		Dialer: dialer,
		Dir:    dir,
		Client: &http.Client{Transport: dialer.Transport(func(context.Context) (string, error) { return "tok", nil })},
	}
	d.Refresh(context.Background())
	dev, ok := dir.Get("d_srv")
	if !ok || !dev.Online || dev.Path != protocol.PathServerRelay {
		t.Fatalf("relay-only device = %+v ok=%v", dev, ok)
	}
}

func TestRefreshVersionMismatchAndIdentityChanged(t *testing.T) {
	p1 := riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version}, 200)
	p2 := riftd(t, protocol.Info{Name: "impostor", Protocol: protocol.Version}, 200)
	cliKey, _ := peerlink.GenerateKey()
	pins, err := peerlink.OpenPins(filepath.Join(t.TempDir(), "peers.json"))
	if err != nil {
		t.Fatal(err)
	}
	dialCount := 0
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key:  cliKey,
		Pins: pins,
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			dialCount++
			return (&net.Dialer{}).DialContext(ctx, "tcp", p1.addr)
		},
	})
	srv := &fakeServer{list: []protocol.AccessibleDevice{
		{DeviceID: "d_old", Name: "old", Mine: true, Pubkey: p1.pub, RelayOnline: true, Protocol: protocol.Version + 1},
		{DeviceID: "d_box", Name: "box", Mine: true, Pubkey: p1.pub, RelayOnline: true, Protocol: protocol.Version},
	}}
	dir := devices.NewDirectory(nil)
	d := &Discoverer{
		SelfDeviceID:       "d_self",
		ServerCapabilities: func() (bool, bool) { return false, false },
		Server:             srv,
		Dialer:             dialer,
		Dir:                dir,
		Client:             &http.Client{Transport: dialer.Transport(func(context.Context) (string, error) { return "tok", nil })},
	}
	ctx := context.Background()
	d.Refresh(ctx)
	if old, _ := dir.Get("d_old"); old.Online || !strings.Contains(old.Error, "版本不兼容") {
		t.Fatalf("incompatible peer = %+v", old)
	}
	if dialCount != 1 {
		t.Fatalf("incompatible peer was dialed: dialCount=%d", dialCount)
	}
	if box, _ := dir.Get("d_box"); !box.Online {
		t.Fatalf("box should be online: %+v", box)
	}

	// Simulate server returning a different pubkey for d_box (compromised server / MITM).
	srv.list[1].Pubkey = p2.pub
	d.Refresh(ctx)
	if box, _ := dir.Get("d_box"); box.Online || box.Error != peerlink.ErrIdentityChanged.Error() {
		t.Fatalf("identity changed peer = %+v", box)
	}
}
