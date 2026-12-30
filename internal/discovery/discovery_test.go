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
	"sync/atomic"
	"testing"
	"time"

	"rift/internal/devices"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/tailnet"
)

// memNet is an in-memory tailnet whose peers are mutual-TLS-1.3 servers.
type memNet struct {
	mu    sync.Mutex
	peers []tailnet.Peer
	// fail makes Peers report an error, as a tailnet that cannot be read right now.
	fail    bool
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
	if m.fail {
		return nil, errors.New("tailnet is down")
	}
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
		{NodeID: "nB", Tags: dev, Online: true, Direct: true, DirectAddr: "203.0.113.7:41641"},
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
	// The address in use is recorded for the device reached directly (decision 0121), not for the one the server relays.
	if b := got["d2"]; !b.Online || b.Path != protocol.PathDirect || b.DirectAddr != "203.0.113.7:41641" || b.Info.Load.RunningTasks != 1 || b.Info.DeviceID != "d2" || b.Kind != protocol.KindServer || b.OwnerName != "Bob" || b.Mine {
		t.Fatalf("d2 = %+v", b)
	}
	if r := got["d7"]; !r.Online || r.Path != protocol.PathServerRelay || r.DirectAddr != "" || r.Info.Name != "relay box" {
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
	if b, _ := dir.Get("d2"); b.Online || b.Path != "" || b.DirectAddr != "" || b.Info.Name != "box" || b.OwnerName != "Bobby" {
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

// Devices are not updated all at once: one behind or ahead works as long as there is a protocol both speak (decision 0256).
func TestRefreshAcrossVersions(t *testing.T) {
	const v = protocol.Version
	for _, c := range []struct {
		name           string
		oldest, latest int
		online         bool
		why            string
		dials          bool
	}{
		{"a release that names one protocol, ours", v, 0, true, "", true},
		{"newer, still speaks ours", v, v + 1, true, "", true},
		{"newer, spoke older ones too", v - 1, v + 1, true, "", true},
		{"too old for us", v - 1, 0, false, "那台设备上的 Rift 太旧", true},
		{"we are too old for it", v + 1, v + 2, false, "这边的 Rift 太旧", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := riftd(t, protocol.Info{Name: "box", Protocol: c.oldest, ProtocolLatest: c.latest}, 200)
			key, _ := peerlink.GenerateKey()
			dialed := false
			dialer := peerlink.NewDialer(peerlink.DialerOptions{Key: key, DialRelay: func(ctx context.Context, _ string) (net.Conn, error) {
				dialed = true
				return (&net.Dialer{}).DialContext(ctx, "tcp", p.addr)
			}})
			dir := devices.NewDirectory(nil)
			d := &Discoverer{
				SelfDeviceID:       "d_self",
				ServerCapabilities: func() (bool, bool) { return false, false },
				Server:             &fakeServer{list: []protocol.AccessibleDevice{{DeviceID: "d_box", Name: "box", Mine: true, Pubkey: p.pub, RelayOnline: true, Protocol: c.oldest}}},
				Dialer:             dialer,
				Dir:                dir,
				Client:             &http.Client{Transport: dialer.Transport(func(context.Context) (string, error) { return "tok", nil })},
			}
			d.Refresh(context.Background())
			box, _ := dir.Get("d_box")
			if box.Online != c.online || (box.Error == "") != (c.why == "") || !strings.Contains(box.Error, c.why) || dialed != c.dials {
				t.Fatalf("online=%v error=%q dialed=%v, want %+v", box.Online, box.Error, dialed, c)
			}
		})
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

// garbagePeer is a mutual-TLS peer whose /v1/info answer is not JSON.
func garbagePeer(t *testing.T) fakePeer {
	return peer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not json")) })
}

// peer is a mutual-TLS peer that answers with h.
func peer(t *testing.T, h http.HandlerFunc) fakePeer {
	t.Helper()
	key, err := peerlink.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	rawLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go func() { _ = srv.Serve(peerlink.NewTLSListener(rawLn, peerlink.ServerTLS(key, nil))) }()
	t.Cleanup(func() { _ = srv.Close() })
	return fakePeer{addr: rawLn.Addr().String(), pub: peerlink.EncodePubkey(key.Public().(ed25519.PublicKey))}
}

// listServer is a device list that the test may change while Run is refreshing.
type listServer struct {
	mu   sync.Mutex
	list []protocol.AccessibleDevice
}

func (s *listServer) AccessibleDevices(context.Context) ([]protocol.AccessibleDevice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list, nil
}

func (s *listServer) set(list ...protocol.AccessibleDevice) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = list
}

// newDiscoverer reaches the peers of n over tailnet and every relay device at relay.
func newDiscoverer(n *memNet, srv Server, relay string, dir *devices.Directory, heartbeat time.Duration) *Discoverer {
	cliKey, _ := peerlink.GenerateKey()
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key:         cliKey,
		DialTailnet: n.Dial,
		DialRelay: func(ctx context.Context, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", relay)
		},
	})
	return &Discoverer{
		Net:                func() tailnet.Network { return n },
		ServerCapabilities: func() (bool, bool) { return true, true },
		Server:             srv,
		Dialer:             dialer,
		Dir:                dir,
		Heartbeat:          heartbeat,
		Client:             &http.Client{Transport: dialer.Transport(func(context.Context) (string, error) { return "tok", nil })},
	}
}

// run refreshes at once, on every tailnet change and on each heartbeat until the test ends.
func run(t *testing.T, d *Discoverer) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); d.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Run keeps the directory current: at once, on every tailnet change and on each heartbeat until ctx ends.
func TestRunKeepsTheDirectoryCurrent(t *testing.T) {
	dev := []string{protocol.TagDevice}
	pB := riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version}, 200)
	pRelay := riftd(t, protocol.Info{Name: "relay", Protocol: protocol.Version}, 200)
	pBad := garbagePeer(t)
	n := &memNet{changes: make(chan struct{}, 1), servers: map[string]string{"nB": pB.addr, "nBad": pBad.addr}}
	n.peers = []tailnet.Peer{{NodeID: "nB", Tags: dev, Online: true}, {NodeID: "nBad", Tags: dev, Online: true}}
	srv := &listServer{list: []protocol.AccessibleDevice{
		{DeviceID: "d2", NodeID: "nB", Name: "box", Mine: true, Pubkey: pB.pub, Protocol: protocol.Version},
		{DeviceID: "d8", NodeID: "nBad", Name: "bad", Mine: true, Pubkey: pBad.pub, Protocol: protocol.Version},
		{DeviceID: "d9", Name: "relay", Mine: true, Pubkey: pRelay.pub, RelayOnline: true, Protocol: protocol.Version},
	}}
	// A long heartbeat, so that what Run picks up below comes from the tailnet change and not from the ticker.
	dir := devices.NewDirectory(nil)
	d := newDiscoverer(n, srv, pRelay.addr, dir, time.Hour)
	// Connectivity may also change outside the tailnet, such as the relay connection coming up.
	changes := make(chan struct{}, 1)
	d.Changes = changes
	run(t, d)

	// The first refresh happens at once, whichever path each device is reached over.
	waitFor(t, "the first refresh", func() bool { b, _ := dir.Get("d2"); return b.Online })
	waitFor(t, "the relay device", func() bool { r, _ := dir.Get("d9"); return r.Online })
	if r, _ := dir.Get("d9"); r.Path != protocol.PathServerRelay {
		t.Fatalf("relay device = %+v", r)
	}
	// A peer that answers with something else is listed as offline and says why.
	waitFor(t, "the peer with a broken answer", func() bool {
		x, _ := dir.Get("d8")
		return !x.Online && strings.Contains(x.Error, "对方返回的信息无法解析")
	})

	// A tailnet that cannot be read leaves the device list and the server relay alone.
	n.mu.Lock()
	n.fail = true
	n.mu.Unlock()
	d.Refresh(context.Background())
	if l := dir.List(); len(l) != 3 {
		t.Fatalf("directory after the tailnet could not be read = %+v", l)
	}
	if r, _ := dir.Get("d9"); !r.Online || r.Path != protocol.PathServerRelay {
		t.Fatalf("relay device while the tailnet cannot be read = %+v", r)
	}
	n.mu.Lock()
	n.fail = false
	n.mu.Unlock()
	d.Refresh(context.Background())
	if b, _ := dir.Get("d2"); !b.Online {
		t.Fatalf("device once the tailnet can be read again = %+v", b)
	}

	// A change on the tailnet is picked up without waiting for the heartbeat.
	srv.set(srv.list[:1]...)
	n.changes <- struct{}{}
	waitFor(t, "the refresh after a tailnet change", func() bool { return len(dir.List()) == 1 })

	// A change signalled outside the tailnet is picked up the same way.
	srv.set(srv.list[:3]...)
	changes <- struct{}{}
	waitFor(t, "the refresh after a connectivity change", func() bool { return len(dir.List()) == 3 })
}

// Between tailnet changes the heartbeat picks up what changed on the server.
func TestRunRefreshesOnEachHeartbeat(t *testing.T) {
	dev := []string{protocol.TagDevice}
	pB := riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version}, 200)
	n := &memNet{changes: make(chan struct{}, 1), servers: map[string]string{"nB": pB.addr}}
	n.peers = []tailnet.Peer{{NodeID: "nB", Tags: dev, Online: true}}
	srv := &listServer{list: []protocol.AccessibleDevice{{DeviceID: "d2", NodeID: "nB", Name: "box", Mine: true, Pubkey: pB.pub, Protocol: protocol.Version}}}
	dir := devices.NewDirectory(nil)
	run(t, newDiscoverer(n, srv, "", dir, 10*time.Millisecond))

	waitFor(t, "the first refresh", func() bool { _, ok := dir.Get("d2"); return ok })
	// Nothing is signalled on the tailnet: only the heartbeat can pick this up.
	srv.set()
	waitFor(t, "the heartbeat refresh", func() bool { return len(dir.List()) == 0 })
}

// A device that logged in again is refused until the others have read that it is back; it asks again well before the next
// heartbeat, with nothing signalled.
func TestRunSoonAsksADeviceAgainThatRefused(t *testing.T) {
	var asked atomic.Int32
	p := peer(t, func(w http.ResponseWriter, _ *http.Request) {
		if asked.Add(1) == 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(protocol.Info{Name: "desk", Protocol: protocol.Version})
	})
	srv := &listServer{list: []protocol.AccessibleDevice{{DeviceID: "d1", Name: "desk", Mine: true, Pubkey: p.pub, RelayOnline: true, Protocol: protocol.Version}}}
	dir := devices.NewDirectory(nil)
	run(t, newDiscoverer(&memNet{}, srv, p.addr, dir, time.Hour))

	waitFor(t, "the refusal", func() bool { x, _ := dir.Get("d1"); return strings.Contains(x.Error, "对方拒绝了请求（403）") })
	waitFor(t, "the device that no longer refuses", func() bool { x, _ := dir.Get("d1"); return x.Online })
}

// A device whose connection to rift-server broke cannot be reached until it notices and connects again; it is asked for
// well before the next heartbeat then, also when rift-server had it down as offline in between (decision 0244).
func TestRunSoonFindsALostDeviceAgain(t *testing.T) {
	var broken atomic.Bool
	p := peer(t, func(w http.ResponseWriter, _ *http.Request) {
		if broken.Load() {
			panic(http.ErrAbortHandler)
		}
		_ = json.NewEncoder(w).Encode(protocol.Info{Name: "box", Protocol: protocol.Version})
	})
	there := protocol.AccessibleDevice{DeviceID: "d1", Name: "box", Mine: true, Pubkey: p.pub, RelayOnline: true, Protocol: protocol.Version}
	away := there
	away.RelayOnline = false
	online := func(dir *devices.Directory) func() bool {
		return func() bool { x, _ := dir.Get("d1"); return x.Online }
	}
	for _, tc := range []struct {
		name string
		lose func(srv *listServer)
		find func(srv *listServer)
	}{
		{"cannot be reached", func(*listServer) { broken.Store(true) }, func(*listServer) { broken.Store(false) }},
		{"offline at rift-server", func(srv *listServer) { srv.set(away) }, func(srv *listServer) { srv.set(there) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := &listServer{list: []protocol.AccessibleDevice{there}}
			dir := devices.NewDirectory(nil)
			d := newDiscoverer(&memNet{}, srv, p.addr, dir, time.Hour)
			changes := make(chan struct{})
			d.Changes = changes
			run(t, d)
			waitFor(t, "the device", online(dir))
			tc.lose(srv)
			changes <- struct{}{}
			waitFor(t, "the loss", func() bool { return !online(dir)() })
			tc.find(srv)
			waitFor(t, "the device again", online(dir))
		})
	}
}

// A device that stays away is not asked for more often than the others once it has been gone for a heartbeat, and one
// that was never there is no reason to ask more often at all.
func TestADeviceGoneForLongIsLeftToTheHeartbeat(t *testing.T) {
	d := &Discoverer{Dir: devices.NewDirectory(nil)}
	d.lose("d1", true)
	if d.lostWithin(time.Hour) {
		t.Fatal("a device that was never online counts as lost")
	}
	d.lose("d1", false)
	if !d.lostWithin(time.Hour) {
		t.Fatal("a device that could not be reached does not count as lost")
	}
	time.Sleep(20 * time.Millisecond)
	d.lose("d1", false)
	if d.lostWithin(10 * time.Millisecond) {
		t.Fatal("failing again made the loss new")
	}
	d.found("d1")
	if d.lostWithin(time.Hour) {
		t.Fatal("a device that is back still counts as lost")
	}
}

// Each refresh tells the services that depend on which devices are online, such as the key sync (decision 0108), once
// the directory says the new thing.
func TestRunTellsOfEachRefresh(t *testing.T) {
	dev := []string{protocol.TagDevice}
	pB := riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version}, 200)
	n := &memNet{servers: map[string]string{"nB": pB.addr}}
	n.peers = []tailnet.Peer{{NodeID: "nB", Tags: dev, Online: true}}
	srv := &listServer{list: []protocol.AccessibleDevice{{DeviceID: "d2", NodeID: "nB", Name: "box", Mine: true, Pubkey: pB.pub, Protocol: protocol.Version}}}
	dir := devices.NewDirectory(nil)
	d := newDiscoverer(n, srv, "", dir, 10*time.Millisecond)
	told := make(chan struct{}, 8)
	d.Refreshed = func(context.Context) {
		select {
		case told <- struct{}{}:
		default:
		}
	}
	run(t, d)

	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Fatal("not told after the first refresh")
	}
	if b, ok := dir.Get("d2"); !ok || !b.Online {
		t.Fatalf("told before the directory was refreshed: %+v %v", b, ok)
	}
	// Each heartbeat that follows tells again; nothing is signalled on the tailnet.
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Fatal("not told after a heartbeat")
	}
}

// Until the device list was read once nobody is told of the empty directory: work on other devices would pass for lost.
// After that an outage changes nothing (decision 0253).
func TestRunTellsOfNothingBeforeTheListWasRead(t *testing.T) {
	var down atomic.Bool
	down.Store(true)
	var asked, told atomic.Int32
	srv := serverFunc(func() ([]protocol.AccessibleDevice, error) {
		asked.Add(1)
		if down.Load() {
			return nil, errors.New("rift-server is away")
		}
		return []protocol.AccessibleDevice{}, nil
	})
	d := newDiscoverer(&memNet{}, srv, "", devices.NewDirectory(nil), 10*time.Millisecond)
	d.Refreshed = func(context.Context) { told.Add(1) }
	run(t, d)
	waitFor(t, "a few refreshes", func() bool { return asked.Load() >= 5 })
	if n := told.Load(); n != 0 {
		t.Fatalf("told %d times of a list nobody has read", n)
	}
	if d.Listed() {
		t.Error("an empty directory passes for all the devices there are")
	}
	down.Store(false)
	waitFor(t, "being told once the list was read, also of an empty one", func() bool { return told.Load() > 0 })
	down.Store(true)
	time.Sleep(30 * time.Millisecond)
	n := told.Load()
	waitFor(t, "being told during an outage", func() bool { return told.Load() > n })
	if !d.Listed() {
		t.Error("what was read is forgotten in an outage")
	}
}

type serverFunc func() ([]protocol.AccessibleDevice, error)

func (f serverFunc) AccessibleDevices(context.Context) ([]protocol.AccessibleDevice, error) {
	return f()
}

// Each handshake's round trip is what the owner sees as the latency of the way this device reaches the other.
func TestRefreshMeasuresTheRoundTrip(t *testing.T) {
	dev := []string{protocol.TagDevice}
	pB := riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version}, 200)
	n := &memNet{servers: map[string]string{"nB": pB.addr}}
	n.peers = []tailnet.Peer{{NodeID: "nB", Tags: dev, Online: true}}
	srv := &listServer{list: []protocol.AccessibleDevice{{DeviceID: "d2", NodeID: "nB", Name: "box", Mine: true, Pubkey: pB.pub, Protocol: protocol.Version}}}
	dir := devices.NewDirectory(nil)
	d := newDiscoverer(n, srv, "", dir, time.Hour)
	d.Refresh(context.Background())
	if b, ok := dir.Get("d2"); !ok || !b.Online || b.RTTMs < 1 || b.PathSince == "" {
		t.Fatalf("after a refresh = %+v %v", b, ok)
	}
}
