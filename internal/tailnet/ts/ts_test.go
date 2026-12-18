package ts

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/netmon"
	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/logger"
	"tailscale.com/util/eventbus"

	"rift/internal/tailnet"
)

func startControl(t *testing.T) *testcontrol.Server {
	c := &testcontrol.Server{
		DERPMap:        integration.RunDERPAndSTUN(t, logger.Discard, "127.0.0.1"),
		DNSConfig:      &tailcfg.DNSConfig{Proxied: true},
		MagicDNSDomain: "tail-scale.ts.net",
		Logf:           logger.Discard,
	}
	c.HTTPTestServer = httptest.NewUnstartedServer(c)
	c.HTTPTestServer.Start()
	t.Cleanup(c.HTTPTestServer.Close)
	return c
}

func up(t *testing.T, ctx context.Context, control *testcontrol.Server, dir, key, name string) *Network {
	t.Helper()
	n := New(dir)
	n.ControlURL = control.HTTPTestServer.URL
	if err := n.Up(ctx, key, name); err != nil {
		t.Fatalf("up %s: %v", name, err)
	}
	return n
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func peerOf(t *testing.T, ctx context.Context, n *Network, id string) (tailnet.Peer, bool) {
	ps, err := n.Peers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ps, func(p tailnet.Peer) bool { return p.NodeID == id })
	if i < 0 {
		return tailnet.Peer{}, false
	}
	return ps[i], true
}

// Rift's tsnet member is userspace-only and never routes traffic back into itself, so Tailscale must not bind its
// sockets to the default-route interface (decision 0119): bound that way, control and DERP are unreachable on a host
// whose DNS is answered by a tunnel handing out addresses of its own. This is the hook Tailscale gives its control and
// DERP dialers.
func TestSocketsFollowTheSystemsRouting(t *testing.T) {
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	netMon, err := netmon.New(bus, logger.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = netMon.Close() })
	bound := func() bool {
		d := &net.Dialer{}
		netns.FromDialer(logger.Discard, netMon, d)
		return d.ControlContext != nil
	}

	// As Tailscale ships it the binding is on, so the check can tell the two apart.
	netns.SetEnabled(true)
	if !bound() {
		t.Fatal("with the binding on Tailscale installs no hook here, so this test would prove nothing")
	}

	New(t.TempDir())
	if bound() {
		t.Fatal("creating Rift's node left sockets bound to the default-route interface")
	}
}

// A member's tailnet addresses and, while it is reached directly, the address in use travel with it (decision 0121).
func TestPeerCarriesAddresses(t *testing.T) {
	v4, v6 := netip.MustParseAddr("100.84.231.14"), netip.MustParseAddr("fd7a:115c:a1e0::6f12:a1c4")
	ps := &ipnstate.PeerStatus{ID: "nA", HostName: "astra", Online: true, TailscaleIPs: []netip.Addr{v6, v4}, CurAddr: "192.168.0.6:41641"}
	got := peer(ps)
	if !got.Direct || got.DirectAddr != "192.168.0.6:41641" || !slices.Equal(got.IPs, []netip.Addr{v4, v6}) {
		t.Fatalf("peer = %+v", got)
	}
	// What tsnet handed over stays as it was.
	if ps.TailscaleIPs[0] != v6 {
		t.Fatalf("tsnet's own slice was reordered: %v", ps.TailscaleIPs)
	}
	ps.CurAddr = ""
	if got := peer(ps); got.Direct || got.DirectAddr != "" {
		t.Fatalf("relayed peer = %+v", got)
	}
}

func TestNetwork(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	control := startControl(t)
	dirA := filepath.Join(t.TempDir(), "a")

	never := New(filepath.Join(t.TempDir(), "never"))
	never.ControlURL = control.HTTPTestServer.URL
	if err := never.Up(ctx, "", "never"); !errors.Is(err, tailnet.ErrNotJoined) {
		t.Fatalf("up without state or key = %v, want ErrNotJoined", err)
	}

	a := up(t, ctx, control, dirA, "key-a", "desk")
	b := up(t, ctx, control, filepath.Join(t.TempDir(), "b"), "key-b", "box")
	defer b.Close()
	idA, idB := a.Self().NodeID, b.Self().NodeID
	if idA == "" || idB == "" || idA == idB {
		t.Fatalf("node ids %q %q", idA, idB)
	}
	if !a.Self().Online || a.Self().Name != "desk" {
		t.Fatalf("self = %+v", a.Self())
	}

	eventually(t, "a sees b", func() bool { p, ok := peerOf(t, ctx, a, idB); return ok && p.Name == "box" })

	// Each node knows its own tailnet address and the other one's, IPv4 first (decision 0121).
	if self := a.Self(); len(self.IPs) == 0 || !self.IPs[0].Is4() || self.IPs[0].IsLoopback() {
		t.Fatalf("desk's own addresses = %+v", self.IPs)
	}
	eventually(t, "desk knows box's addresses", func() bool {
		p, ok := peerOf(t, ctx, a, idB)
		return ok && len(p.IPs) >= 2 && p.IPs[0].Is4() && slices.Equal(p.IPs, b.Self().IPs)
	})

	drain(a.Changes())
	for _, n := range control.AllNodes() {
		if string(n.StableID) == idB {
			n.Tags = []string{"tag:rift-device"}
			control.UpdateNode(n)
		}
	}
	select {
	case <-a.Changes():
	case <-time.After(30 * time.Second):
		t.Fatal("no change signal after b was tagged")
	}
	eventually(t, "b's tag", func() bool { p, _ := peerOf(t, ctx, a, idB); return p.HasTag("tag:rift-device") })

	ln, err := b.Listen(7443)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	type accepted struct {
		who tailnet.Peer
		err error
	}
	got := make(chan accepted, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- accepted{err: err}
			return
		}
		defer c.Close()
		who, err := b.WhoIs(ctx, c.RemoteAddr().String())
		_, _ = io.Copy(c, io.LimitReader(c, 5))
		got <- accepted{who, err}
	}()
	c, err := a.Dial(ctx, idB, 7443)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
	c.Close()
	r := <-got
	if r.err != nil || r.who.NodeID != idA || r.who.Name != "desk" {
		t.Fatalf("whois = %+v, %v; want %s", r.who, r.err, idA)
	}

	if _, err := a.Dial(ctx, "nNOSUCHNODE", 7443); err == nil {
		t.Fatal("dial to an unknown node succeeded")
	}
	if _, err := b.WhoIs(ctx, (&net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1}).String()); err == nil {
		t.Fatal("whois of a non-tailnet address succeeded")
	}

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	again := up(t, ctx, control, dirA, "", "desk")
	defer again.Close()
	if again.Self().NodeID != idA {
		t.Fatalf("after restart node id = %s, want %s", again.Self().NodeID, idA)
	}
}

func drain(c <-chan struct{}) {
	for {
		select {
		case <-c:
		default:
			return
		}
	}
}
