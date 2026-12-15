package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"rift/internal/devices"
	"rift/internal/protocol"
	"rift/internal/tailnet"
)

// memNet is an in-memory tailnet whose peers are httptest servers.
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

func riftd(t *testing.T, info protocol.Info, status int) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/info" || r.Header.Get("Authorization") != "Rift tok" {
			http.Error(w, "forbidden", 403)
			return
		}
		if status != 200 {
			http.Error(w, "nope", status)
			return
		}
		_ = json.NewEncoder(w).Encode(info)
	}))
	t.Cleanup(s.Close)
	return strings.TrimPrefix(s.URL, "http://")
}

func TestRefresh(t *testing.T) {
	dev := []string{protocol.TagDevice}
	n := &memNet{changes: make(chan struct{}), servers: map[string]string{
		"nB":        riftd(t, protocol.Info{Name: "box", Protocol: protocol.Version, Load: protocol.Load{RunningTasks: 1}}, 200),
		"nDeny":     riftd(t, protocol.Info{}, 403),
		"nUntagged": riftd(t, protocol.Info{Name: "untagged", Protocol: protocol.Version}, 200),
		"nForeign":  riftd(t, protocol.Info{Name: "not mine", Protocol: protocol.Version}, 200),
	}}
	n.peers = []tailnet.Peer{
		{NodeID: "nB", Tags: dev, Online: true},
		{NodeID: "nDeny", Tags: dev, Online: true},
		{NodeID: "nAsleep", Tags: dev, Online: false},
		{NodeID: "nUntagged", Online: true},
		{NodeID: "nForeign", Tags: dev, Online: true},
	}
	srv := &fakeServer{list: []protocol.AccessibleDevice{
		{DeviceID: "d1", NodeID: "nSelf", Name: "me", Mine: true},
		{DeviceID: "d2", NodeID: "nB", Name: "box", Kind: protocol.KindServer, OwnerName: "Bob"},
		{DeviceID: "d3", NodeID: "nDeny", Name: "deny", Mine: true},
		{DeviceID: "d4", NodeID: "nAsleep", Name: "asleep", Mine: true},
		{DeviceID: "d5", NodeID: "nUntagged", Name: "untagged", Mine: true},
		{DeviceID: "d6", NodeID: "nGone", Name: "not in tailnet", Mine: true},
		{DeviceID: "d7", Name: "never came online", Mine: true},
	}}
	dir := devices.NewDirectory(nil)
	d := &Discoverer{Net: n, Server: srv, Dir: dir, Client: &http.Client{Transport: devices.Dialer{
		Dial:  n.Dial,
		Token: func(context.Context) (string, error) { return "tok", nil },
	}.Transport()}}
	ctx := context.Background()
	d.Refresh(ctx)

	got := map[string]protocol.Device{}
	for _, x := range dir.List() {
		got[x.Info.DeviceID] = x
	}
	if len(got) != 5 {
		t.Fatalf("directory = %+v", got)
	}
	if b := got["nB"]; !b.Online || b.Info.Load.RunningTasks != 1 || b.Info.DeviceID != "nB" || b.Kind != protocol.KindServer || b.OwnerName != "Bob" || b.Mine {
		t.Fatalf("nB = %+v", b)
	}
	if x := got["nDeny"]; x.Online || !strings.Contains(x.Error, "403") {
		t.Fatalf("nDeny = %+v", x)
	}
	for _, id := range []string{"nAsleep", "nUntagged", "nGone"} {
		if got[id].Online || !got[id].Mine {
			t.Fatalf("%s online", id)
		}
	}
	if _, ok := got["nForeign"]; ok {
		t.Fatal("device the server did not list was added")
	}
	if _, ok := got["nSelf"]; ok {
		t.Fatal("self listed as a remote device")
	}

	// Server outage keeps the last list; removal from the server drops the device.
	srv.err = errors.New("down")
	d.Refresh(ctx)
	if _, ok := dir.Get("nB"); !ok {
		t.Fatal("server outage emptied the directory")
	}
	srv.err = nil
	srv.list = srv.list[:2]
	srv.list[1].OwnerName = "Bobby"
	d.Refresh(ctx)
	if l := dir.List(); len(l) != 1 || l[0].Info.DeviceID != "nB" {
		t.Fatalf("after unshare = %+v", l)
	}

	n.mu.Lock()
	n.peers[0].Online = false
	n.mu.Unlock()
	d.Refresh(ctx)
	if b, _ := dir.Get("nB"); b.Online || b.Info.Name != "box" || b.OwnerName != "Bobby" {
		t.Fatalf("nB after going offline = %+v", b)
	}
}
