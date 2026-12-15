package server

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"rift/internal/devices"
	"rift/internal/discovery"
	"rift/internal/peerlink"
	"rift/internal/protocol"
	"rift/internal/relay"
	"rift/internal/token"
)

const (
	gatewayTokenTTL  = 10 * time.Minute
	gatewayIdle      = 30 * time.Minute
	gatewayHeartbeat = 20 * time.Second
	// gatewayFirstWait bounds how long a fresh user's first request waits for the first discovery round.
	gatewayFirstWait = 10 * time.Second
)

// gateway reaches devices for browser users: per active user it keeps the same directory, discovery and
// mutual-TLS dialer a phone node has, with relay dials made inside this process (decisions 0076, 0077).
type gateway struct {
	s   *Server
	key ed25519.PrivateKey

	mu    sync.Mutex
	users map[string]*gatewayUser
}

type gatewayUser struct {
	dir     *devices.Directory
	rt      http.RoundTripper
	disc    *discovery.Discoverer
	cancel  context.CancelFunc
	lastUse time.Time
	// ready closes after the first discovery round, so a fresh session's device list is not empty.
	ready chan struct{}

	tokMu  sync.Mutex
	tok    string
	tokExp time.Time
}

func newGateway(s *Server) (*gateway, error) {
	key, err := peerlink.GenerateKey()
	if err != nil {
		return nil, fmt.Errorf("generate gateway key: %w", err)
	}
	return &gateway{s: s, key: key, users: map[string]*gatewayUser{}}, nil
}

// user returns the gateway state for c's user, starting it on first use.
func (g *gateway) user(c caller) *gatewayUser {
	g.mu.Lock()
	defer g.mu.Unlock()
	if u := g.users[c.userID]; u != nil {
		u.lastUse = g.s.now()
		return u
	}
	ctx, cancel := context.WithCancel(context.Background())
	u := &gatewayUser{dir: devices.NewDirectory(g.s.now), cancel: cancel, lastUse: g.s.now(), ready: make(chan struct{})}
	rc := relay.Caller{DeviceID: GatewayDeviceID, UserID: c.userID, Kind: kindWeb}
	dialer := peerlink.NewDialer(peerlink.DialerOptions{
		Key: g.key,
		DialRelay: func(ctx context.Context, deviceID string) (net.Conn, error) {
			if g.s.relay == nil {
				return nil, errors.New("服务端未开启中转")
			}
			return g.s.relay.DialInternal(ctx, rc, deviceID)
		},
		Now: g.s.now,
	})
	userID := c.userID
	u.rt = dialer.Transport(func(context.Context) (string, error) { return u.token(g, userID), nil })
	u.disc = &discovery.Discoverer{
		SelfDeviceID:       GatewayDeviceID,
		ServerCapabilities: func() (bool, bool) { return false, false },
		Server:             gatewayDevices{g.s, c},
		Dialer:             dialer,
		Dir:                u.dir,
		Client:             &http.Client{Transport: u.rt, Timeout: 30 * time.Second},
		Heartbeat:          gatewayHeartbeat,
	}
	g.users[c.userID] = u
	go func() {
		u.disc.Refresh(ctx)
		close(u.ready)
		u.disc.Run(ctx)
	}()
	return u
}

// waitReady waits for the first discovery round, at most gatewayFirstWait.
func (u *gatewayUser) waitReady(ctx context.Context) {
	t := time.NewTimer(gatewayFirstWait)
	defer t.Stop()
	select {
	case <-u.ready:
	case <-t.C:
	case <-ctx.Done():
	}
}

// token signs a short identity token for userID bound to the gateway key; only this process ever holds it.
func (u *gatewayUser) token(g *gateway, userID string) string {
	u.tokMu.Lock()
	defer u.tokMu.Unlock()
	now := g.s.now()
	if u.tok != "" && now.Before(u.tokExp.Add(-time.Minute)) {
		return u.tok
	}
	u.tokExp = now.Add(gatewayTokenTTL)
	u.tok = token.Sign(g.s.priv, token.Claims{
		User:     userID,
		Device:   GatewayDeviceID,
		Key:      token.KeyHash(g.key.Public().(ed25519.PublicKey)),
		IssuedAt: now.Unix(),
		Expires:  u.tokExp.Unix(),
	})
	return u.tok
}

// release stops a user's gateway state and drops its pooled connections.
func (g *gateway) release(userID string) {
	g.mu.Lock()
	u := g.users[userID]
	delete(g.users, userID)
	g.mu.Unlock()
	if u != nil {
		u.stop()
	}
}

func (u *gatewayUser) stop() {
	u.cancel()
	if c, ok := u.rt.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// reap releases users without a request for gatewayIdle.
func (g *gateway) reap() {
	cutoff := g.s.now().Add(-gatewayIdle)
	g.mu.Lock()
	var idle []*gatewayUser
	for id, u := range g.users {
		if u.lastUse.Before(cutoff) {
			idle = append(idle, u)
			delete(g.users, id)
		}
	}
	g.mu.Unlock()
	for _, u := range idle {
		u.stop()
	}
}

func (g *gateway) run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			g.reap()
		}
	}
}

func (g *gateway) close() {
	g.mu.Lock()
	users := g.users
	g.users = map[string]*gatewayUser{}
	g.mu.Unlock()
	for _, u := range users {
		u.stop()
	}
}

// gatewayDevices lists what the browser's user may use, straight from the database.
type gatewayDevices struct {
	s *Server
	c caller
}

func (d gatewayDevices) AccessibleDevices(ctx context.Context) ([]protocol.AccessibleDevice, error) {
	return d.s.accessibleDevices(ctx, d.c)
}
