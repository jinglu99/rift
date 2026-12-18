// Package tailnet is riftd's view of the tailnet: join, listen, dial peers, and identify callers.
package tailnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
)

// ErrNotJoined means the device has no tailnet state yet and needs a join command.
var ErrNotJoined = errors.New("这台设备还没有加入 tailnet，请用加入命令启动 riftd")

type Peer struct {
	NodeID string
	Name   string
	Tags   []string
	Online bool
	// Direct is true when tsnet reports a direct peer-to-peer address (CurAddr != "") rather than DERP.
	Direct bool
	// IPs are the peer's tailnet addresses, IPv4 first; nil while it has none.
	IPs []netip.Addr
	// DirectAddr is the peer's address in use while Direct, as ip:port; empty otherwise (decision 0120).
	DirectAddr string
}

// HasTag reports whether the peer carries any of the tags.
func (p Peer) HasTag(tags ...string) bool {
	for _, t := range tags {
		if slices.Contains(p.Tags, t) {
			return true
		}
	}
	return false
}

// Network is implemented by tsnet in production and by a fake in rifttest builds (decision 0014).
type Network interface {
	// Up joins with authKey if there is no saved state, then comes online as hostname.
	Up(ctx context.Context, authKey, hostname string) error
	Self() Peer
	Listen(port int) (net.Listener, error)
	Dial(ctx context.Context, nodeID string, port int) (net.Conn, error)
	// WhoIs identifies the peer behind a connection's remote address.
	WhoIs(ctx context.Context, remoteAddr string) (Peer, error)
	Peers(ctx context.Context) ([]Peer, error)
	// Changes signals (coalesced) whenever the member list may have changed.
	Changes() <-chan struct{}
	Close() error
}
