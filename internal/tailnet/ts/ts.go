// Package ts is the production tailnet.Network, an embedded tsnet node.
package ts

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/netns"
	"tailscale.com/tsnet"

	"rift/internal/tailnet"
)

// stateFile is where tsnet keeps its node key; its absence means the device never joined.
const stateFile = "tailscaled.state"

type Network struct {
	// ControlURL overrides the Tailscale coordination server; tests point it at testcontrol.
	ControlURL string

	dir     string
	srv     *tsnet.Server
	lc      *local.Client
	changes chan struct{}
	stop    context.CancelFunc

	mu   sync.Mutex
	self tailnet.Peer
}

// New keeps the node's tailnet state in dir (0700).
func New(dir string) *Network {
	// tsnet here is userspace-only and never routes traffic back into itself, which is all Tailscale's binding of
	// sockets to the default-route interface guards against. Bound that way, control and DERP are unreachable on a host
	// whose DNS is answered by a tunnel handing out addresses of its own (decision 0119).
	netns.SetEnabled(false)
	return &Network{dir: dir, changes: make(chan struct{}, 1)}
}

func (n *Network) Up(ctx context.Context, authKey, hostname string) error {
	if authKey == "" {
		if _, err := os.Stat(filepath.Join(n.dir, stateFile)); errors.Is(err, os.ErrNotExist) {
			return tailnet.ErrNotJoined
		}
	}
	if err := os.MkdirAll(n.dir, 0o700); err != nil {
		return fmt.Errorf("tailnet state dir: %w", err)
	}
	// tsnet otherwise uploads its debug logs to Tailscale (decision 0017).
	envknob.SetNoLogsNoSupport()
	n.srv = &tsnet.Server{
		Dir:        n.dir,
		Hostname:   hostname,
		AuthKey:    authKey,
		ControlURL: n.ControlURL,
		Logf:       func(string, ...any) {},
		UserLogf:   log.Printf,
	}
	st, err := n.srv.Up(ctx)
	if err != nil {
		n.srv.Close()
		return fmt.Errorf("tsnet: %w", err)
	}
	if n.lc, err = n.srv.LocalClient(); err != nil {
		n.srv.Close()
		return fmt.Errorf("tsnet: %w", err)
	}
	n.setSelf(st)
	wctx, cancel := context.WithCancel(context.Background())
	n.stop = cancel
	go n.watch(wctx)
	return nil
}

func (n *Network) setSelf(st *ipnstate.Status) {
	if st.Self == nil {
		return
	}
	p := peer(st.Self)
	p.Online = true
	n.mu.Lock()
	n.self = p
	n.mu.Unlock()
}

func peer(ps *ipnstate.PeerStatus) tailnet.Peer {
	p := tailnet.Peer{NodeID: string(ps.ID), Name: ps.HostName, Online: ps.Online, Direct: ps.CurAddr != "", DirectAddr: ps.CurAddr}
	if ps.Tags != nil {
		p.Tags = ps.Tags.AsSlice()
	}
	// The IPv4 address goes first, as it does when dialing. Sorting a copy leaves tsnet's slice as it was.
	p.IPs = slices.SortedStableFunc(slices.Values(ps.TailscaleIPs), func(a, b netip.Addr) int {
		if a.Is4() == b.Is4() {
			return 0
		}
		if a.Is4() {
			return -1
		}
		return 1
	})
	return p
}

// watch turns peer adds, removals and updates on the IPN bus into Changes signals.
func (n *Network) watch(ctx context.Context) {
	for ctx.Err() == nil {
		w, err := n.lc.WatchIPNBus(ctx, ipn.NotifyInitialStatus|ipn.NotifyPeerChanges)
		if err != nil {
			return
		}
		for {
			msg, err := w.Next()
			if err != nil {
				break
			}
			if msg.InitialStatus != nil || msg.SelfChange != nil || len(msg.PeersChanged) > 0 || len(msg.PeersRemoved) > 0 {
				n.signal()
			}
		}
		w.Close()
	}
}

func (n *Network) signal() {
	select {
	case n.changes <- struct{}{}:
	default:
	}
}

func (n *Network) Self() tailnet.Peer {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.self
}

func (n *Network) Listen(port int) (net.Listener, error) {
	return n.srv.Listen("tcp", ":"+strconv.Itoa(port))
}

func (n *Network) Dial(ctx context.Context, nodeID string, port int) (net.Conn, error) {
	st, err := n.lc.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("tailnet status: %w", err)
	}
	for _, ps := range st.Peer {
		if string(ps.ID) != nodeID {
			continue
		}
		for _, ip := range ps.TailscaleIPs {
			if ip.Is4() {
				return n.srv.Dial(ctx, "tcp", netip.AddrPortFrom(ip, uint16(port)).String())
			}
		}
		if len(ps.TailscaleIPs) > 0 {
			return n.srv.Dial(ctx, "tcp", netip.AddrPortFrom(ps.TailscaleIPs[0], uint16(port)).String())
		}
	}
	return nil, fmt.Errorf("tailnet: no peer %s", nodeID)
}

func (n *Network) WhoIs(ctx context.Context, remoteAddr string) (tailnet.Peer, error) {
	who, err := n.lc.WhoIs(ctx, remoteAddr)
	if err != nil {
		return tailnet.Peer{}, fmt.Errorf("whois: %w", err)
	}
	if who.Node == nil {
		return tailnet.Peer{}, errors.New("whois: unknown node")
	}
	p := tailnet.Peer{NodeID: string(who.Node.StableID), Name: who.Node.Hostinfo.Hostname(), Tags: who.Node.Tags}
	if who.Node.Online != nil {
		p.Online = *who.Node.Online
	}
	return p, nil
}

func (n *Network) Peers(ctx context.Context) ([]tailnet.Peer, error) {
	st, err := n.lc.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("tailnet status: %w", err)
	}
	n.setSelf(st)
	out := make([]tailnet.Peer, 0, len(st.Peer))
	for _, ps := range st.Peer {
		out = append(out, peer(ps))
	}
	return out, nil
}

func (n *Network) Changes() <-chan struct{} { return n.changes }

func (n *Network) Close() error {
	if n.stop != nil {
		n.stop()
	}
	if n.srv == nil {
		return nil
	}
	return n.srv.Close()
}
