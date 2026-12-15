//go:build rifttest

// Package fake is a tailnet made of unix sockets in a shared directory, for tests only (decision 0014).
// Callers announce their own node ID when they dial, so it must never be compiled into a release build.
package fake

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/server/tsapi/tsapitest"
	"rift/internal/tailnet"
)

type node struct {
	NodeID string   `json:"node_id"`
	Name   string   `json:"name"`
	Tags   []string `json:"tags"`
	Online bool     `json:"online"`
}

type Network struct {
	dir, state string

	mu      sync.Mutex
	self    node
	changes chan struct{}
	stop    context.CancelFunc
}

// New uses dir as the shared "tailnet" and state as this device's private tailnet state directory.
func New(dir, state string) *Network {
	return &Network{dir: dir, state: state, changes: make(chan struct{}, 1)}
}

func (n *Network) nodePath(id string) string { return filepath.Join(n.dir, "nodes", id+".json") }

// sockPath stays short: macOS caps unix socket paths at 104 bytes.
func (n *Network) sockPath(id string) string { return filepath.Join(n.dir, id+".sock") }

func (n *Network) Up(ctx context.Context, authKey, hostname string) error {
	if err := os.MkdirAll(filepath.Join(n.dir, "nodes"), 0o700); err != nil {
		return fmt.Errorf("fake tailnet dir: %w", err)
	}
	if err := os.MkdirAll(n.state, 0o700); err != nil {
		return fmt.Errorf("fake tailnet state: %w", err)
	}
	statePath := filepath.Join(n.state, "fake-node.json")
	var self node
	b, err := os.ReadFile(statePath)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &self); err != nil {
			return fmt.Errorf("fake tailnet state: %w", err)
		}
	case errors.Is(err, os.ErrNotExist):
		tags := tsapitest.TagsFromKey(authKey)
		if tags == nil {
			return tailnet.ErrNotJoined
		}
		id := make([]byte, 4)
		_, _ = rand.Read(id)
		self = node{NodeID: "n" + hex.EncodeToString(id), Tags: tags}
	default:
		return fmt.Errorf("fake tailnet state: %w", err)
	}
	self.Name = hostname
	self.Online = true
	if err := writeJSON(statePath, self); err != nil {
		return err
	}
	n.mu.Lock()
	n.self = self
	n.mu.Unlock()
	if err := writeJSON(n.nodePath(self.NodeID), self); err != nil {
		return err
	}
	wctx, cancel := context.WithCancel(context.Background())
	n.stop = cancel
	go n.watch(wctx)
	return nil
}

func writeJSON(path string, v any) error {
	b, _ := json.Marshal(v)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func (n *Network) Self() tailnet.Peer {
	n.mu.Lock()
	defer n.mu.Unlock()
	return toPeer(n.self, true)
}

func toPeer(x node, online bool) tailnet.Peer {
	return tailnet.Peer{NodeID: x.NodeID, Name: x.Name, Tags: x.Tags, Online: online, Direct: true}
}

type listener struct {
	net.Listener
	path string
}

type conn struct {
	net.Conn
	r      *bufio.Reader
	remote addr
}

type addr string

func (addr) Network() string               { return "fake" }
func (a addr) String() string              { return string(a) }
func (c *conn) RemoteAddr() net.Addr       { return c.remote }
func (c *conn) Read(p []byte) (int, error) { return c.r.Read(p) }

func (l *listener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		r := bufio.NewReader(c)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		line, err := r.ReadString('\n')
		_ = c.SetReadDeadline(time.Time{})
		if err != nil {
			c.Close()
			continue
		}
		return &conn{Conn: c, r: r, remote: addr("fake:" + strings.TrimSpace(line))}, nil
	}
}

func (l *listener) Close() error {
	err := l.Listener.Close()
	os.Remove(l.path)
	return err
}

func (n *Network) Listen(port int) (net.Listener, error) {
	path := n.sockPath(n.Self().NodeID)
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("fake tailnet listen: %w", err)
	}
	return &listener{Listener: ln, path: path}, nil
}

func (n *Network) blocked(nodeID string) bool {
	if _, err := os.Stat(filepath.Join(n.dir, "blocked")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(n.dir, "block-"+nodeID)); err == nil {
		return true
	}
	return false
}

func (n *Network) Dial(ctx context.Context, nodeID string, port int) (net.Conn, error) {
	if n.blocked(nodeID) {
		return nil, fmt.Errorf("dial %s: fake tailnet unreachable", nodeID)
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", n.sockPath(nodeID))
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", nodeID, err)
	}
	if _, err := fmt.Fprintln(c, n.Self().NodeID); err != nil {
		c.Close()
		return nil, fmt.Errorf("dial %s: %w", nodeID, err)
	}
	return c, nil
}

func (n *Network) read(id string) (node, error) {
	var x node
	b, err := os.ReadFile(n.nodePath(id))
	if err != nil {
		return x, fmt.Errorf("unknown peer %s: %w", id, err)
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return x, fmt.Errorf("peer %s: %w", id, err)
	}
	return x, nil
}

func (n *Network) WhoIs(ctx context.Context, remoteAddr string) (tailnet.Peer, error) {
	id, ok := strings.CutPrefix(remoteAddr, "fake:")
	if !ok {
		return tailnet.Peer{}, fmt.Errorf("not a tailnet address: %s", remoteAddr)
	}
	x, err := n.read(id)
	if err != nil {
		return tailnet.Peer{}, err
	}
	return toPeer(x, x.Online), nil
}

// alive treats a node as online only while its socket accepts connections, so a killed riftd goes offline.
func (n *Network) alive(id string) bool {
	c, err := net.DialTimeout("unix", n.sockPath(id), 200*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (n *Network) Peers(ctx context.Context) ([]tailnet.Peer, error) {
	entries, err := os.ReadDir(filepath.Join(n.dir, "nodes"))
	if err != nil {
		return nil, fmt.Errorf("fake tailnet peers: %w", err)
	}
	self := n.Self().NodeID
	var out []tailnet.Peer
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || id == self {
			continue
		}
		x, err := n.read(id)
		if err != nil {
			continue
		}
		out = append(out, toPeer(x, x.Online && n.alive(id)))
	}
	slices.SortFunc(out, func(a, b tailnet.Peer) int { return strings.Compare(a.NodeID, b.NodeID) })
	return out, nil
}

func (n *Network) Changes() <-chan struct{} { return n.changes }

func (n *Network) snapshot() string {
	peers, _ := n.Peers(context.Background())
	b, _ := json.Marshal(peers)
	return string(b)
}

func (n *Network) watch(ctx context.Context) {
	last := n.snapshot()
	t := time.NewTicker(200 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if cur := n.snapshot(); cur != last {
			last = cur
			select {
			case n.changes <- struct{}{}:
			default:
			}
		}
	}
}

func (n *Network) Close() error {
	if n.stop != nil {
		n.stop()
	}
	n.mu.Lock()
	self := n.self
	n.mu.Unlock()
	if self.NodeID == "" {
		return nil
	}
	self.Online = false
	return writeJSON(n.nodePath(self.NodeID), self)
}
