package peerlink

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

const (
	DefaultDirectGrace    = 1500 * time.Millisecond
	DefaultDirectCooldown = 30 * time.Second
	DefaultProbeBase      = 60 * time.Second
	DefaultProbeMax       = 5 * time.Minute
)

// Target describes one reachable remote device and its current transport eligibility.
type Target struct {
	DeviceID      string
	Pubkey        string
	NodeID        string
	TailnetOnline bool
	TailnetDirect bool
	RelayOnline   bool
}

// DialerOptions configures the dual-path TLS 1.3 dialer (decision 0051).
type DialerOptions struct {
	Key            ed25519.PrivateKey
	Pins           *PinStore
	DialTailnet    func(ctx context.Context, nodeID string, port int) (net.Conn, error)
	DialRelay      func(ctx context.Context, deviceID string) (net.Conn, error)
	Now            func() time.Time
	DirectGrace    time.Duration
	DirectCooldown time.Duration
	ProbeBase      time.Duration
	ProbeMax       time.Duration
	// OnSwitchToDirect is called when a device moves from server relay back to tsnet.
	OnSwitchToDirect func(deviceID string)
}

type peerState struct {
	target Target
	path   protocol.ConnectionPath
	// preferRelay is set after tsnet fails; cleared only after 2 consecutive ProbeDirect successes.
	preferRelay    bool
	cooldownUntil  time.Time
	probeSuccesses int
	probeFailures  int
	nextProbeAt    time.Time
}

// Dialer selects between tsnet and server relay per device and wraps every connection in mutual TLS 1.3.
type Dialer struct {
	opt DialerOptions

	mu            sync.Mutex
	peers         map[string]*peerState
	serverTailnet bool
	localTailnet  bool
	tryDirect     bool
	// delegated devices are reachable only because a user delegated them; listed holds what SetTargets last saw.
	delegated map[string]Target
	listed    map[string]bool

	// relayConns tracks live relay read connections per device so switching back to tsnet can drop them (decision 0051).
	connMu     sync.Mutex
	relayConns map[string]map[net.Conn]struct{}
}

func NewDialer(opt DialerOptions) *Dialer {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.DirectGrace == 0 {
		opt.DirectGrace = DefaultDirectGrace
	}
	if opt.DirectCooldown == 0 {
		opt.DirectCooldown = DefaultDirectCooldown
	}
	if opt.ProbeBase == 0 {
		opt.ProbeBase = DefaultProbeBase
	}
	if opt.ProbeMax == 0 {
		opt.ProbeMax = DefaultProbeMax
	}
	return &Dialer{
		opt:        opt,
		peers:      map[string]*peerState{},
		relayConns: map[string]map[net.Conn]struct{}{},
	}
}

// SetTargets updates the known devices and whether tailnet dialing is currently permitted.
func (d *Dialer) SetTargets(targets []Target, serverTailnet, localTailnet, tryDirect bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.serverTailnet = serverTailnet
	d.localTailnet = localTailnet
	d.tryDirect = tryDirect
	keep := map[string]bool{}
	for _, t := range targets {
		keep[t.DeviceID] = true
		ps := d.peers[t.DeviceID]
		if ps == nil {
			ps = &peerState{}
			d.peers[t.DeviceID] = ps
		}
		ps.target = t
		if ps.path == protocol.PathDirect || ps.path == protocol.PathTailnetRelay {
			if t.TailnetDirect {
				ps.path = protocol.PathDirect
			} else {
				ps.path = protocol.PathTailnetRelay
			}
		}
	}
	d.listed = keep
	for id, t := range d.delegated {
		if !keep[id] {
			keep[id] = true
			if d.peers[id] == nil {
				d.peers[id] = &peerState{target: t}
			}
		}
	}
	for id := range d.peers {
		if !keep[id] {
			delete(d.peers, id)
		}
	}
}

// AddDelegated makes a device dialable that this account's device list does not include, because a user delegated it (decision 0072).
func (d *Dialer) AddDelegated(t Target) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.delegated == nil {
		d.delegated = map[string]Target{}
	}
	d.delegated[t.DeviceID] = t
	if d.listed[t.DeviceID] {
		return
	}
	if ps := d.peers[t.DeviceID]; ps != nil {
		ps.target = t
		return
	}
	d.peers[t.DeviceID] = &peerState{target: t}
}

// Path returns the current active connection path for deviceID, or empty if unknown.
func (d *Dialer) Path(deviceID string) protocol.ConnectionPath {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ps := d.peers[deviceID]; ps != nil {
		return ps.path
	}
	return ""
}

// ClearPath clears the cached path when a device goes offline.
func (d *Dialer) ClearPath(deviceID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ps := d.peers[deviceID]; ps != nil {
		ps.path = ""
	}
}

// ResetCooldowns clears relay-preference and cooldown timers across all peers so direct dialing is tried immediately.
func (d *Dialer) ResetCooldowns() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, ps := range d.peers {
		ps.preferRelay = false
		ps.cooldownUntil = time.Time{}
		ps.probeSuccesses = 0
		ps.probeFailures = 0
		ps.nextProbeAt = time.Time{}
	}
}

// CheckPin validates and pins the target device's public key before any connection attempt.
func (d *Dialer) CheckPin(deviceID, pubkey string) (ed25519.PublicKey, error) {
	if d.opt.Pins != nil {
		if err := d.opt.Pins.CheckOrPin(deviceID, pubkey); err != nil {
			return nil, err
		}
	}
	return DecodePubkey(pubkey)
}

// PeerKey is the public key deviceID is known by here, pinned the first time it is asked for.
func (d *Dialer) PeerKey(deviceID string) (ed25519.PublicKey, error) {
	d.mu.Lock()
	ps := d.peers[deviceID]
	if ps == nil {
		d.mu.Unlock()
		return nil, fmt.Errorf("未知设备 %s", deviceID)
	}
	pubkey := ps.target.Pubkey
	d.mu.Unlock()
	return d.CheckPin(deviceID, pubkey)
}

func (d *Dialer) canTryTailnetLocked(ps *peerState) bool {
	return d.serverTailnet && d.localTailnet && d.tryDirect && d.opt.DialTailnet != nil &&
		ps.target.NodeID != "" && ps.target.TailnetOnline
}

func (d *Dialer) canTryRelayLocked(ps *peerState) bool {
	return d.opt.DialRelay != nil && ps.target.RelayOnline
}

func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// DialTLSContext establishes a mutual TLS 1.3 connection to deviceID using the path selection rules (decision 0051).
func (d *Dialer) DialTLSContext(ctx context.Context, _, addr string) (net.Conn, error) {
	return d.dialDevice(ctx, hostOf(addr), false)
}

func (d *Dialer) dialDevice(ctx context.Context, deviceID string, trackRelay bool) (net.Conn, error) {
	d.mu.Lock()
	ps := d.peers[deviceID]
	if ps == nil {
		d.mu.Unlock()
		return nil, fmt.Errorf("未知设备 %s", deviceID)
	}
	target := ps.target
	canTS := d.canTryTailnetLocked(ps)
	canRelay := d.canTryRelayLocked(ps)
	now := d.opt.Now()
	preferRelay := ps.preferRelay || now.Before(ps.cooldownUntil)
	d.mu.Unlock()

	expectedPub, err := d.CheckPin(deviceID, target.Pubkey)
	if err != nil {
		return nil, err
	}

	if !canTS && !canRelay {
		return nil, errors.New("这台设备现在离线")
	}

	// Relay-only path (either tsnet unavailable or currently cooling down / pinned to relay).
	if !canTS || (preferRelay && canRelay) {
		c, err := d.dialRelayTLS(ctx, deviceID, expectedPub)
		if err != nil {
			// If relay failed while tsnet is still available and not in cooldown, try tsnet as fallback.
			if canTS && !now.Before(ps.cooldownUntil) {
				tc, terr := d.dialTailnetTLS(ctx, target.NodeID, expectedPub)
				if terr == nil {
					d.recordTailnetSuccess(deviceID, target.TailnetDirect)
					return tc, nil
				}
			}
			return nil, err
		}
		d.recordRelaySuccess(deviceID)
		return d.maybeTrackRelay(deviceID, c, trackRelay), nil
	}

	// Direct-only path (no relay available).
	if !canRelay {
		c, err := d.dialTailnetTLS(ctx, target.NodeID, expectedPub)
		if err != nil {
			d.recordTailnetFailure(deviceID)
			return nil, err
		}
		d.recordTailnetSuccess(deviceID, target.TailnetDirect)
		return c, nil
	}

	// Both paths available: try tsnet first for DirectGrace, then race relay in parallel (decision 0051).
	type result struct {
		conn  net.Conn
		relay bool
		err   error
	}
	tsCtx, tsCancel := context.WithCancel(ctx)
	relayCtx, relayCancel := context.WithCancel(ctx)
	defer tsCancel()
	defer relayCancel()

	tsCh := make(chan result, 1)
	go func() {
		c, err := d.dialTailnetTLS(tsCtx, target.NodeID, expectedPub)
		tsCh <- result{conn: c, relay: false, err: err}
	}()

	timer := time.NewTimer(d.opt.DirectGrace)
	defer timer.Stop()

	var relayCh chan result
	startRelay := func() {
		if relayCh != nil {
			return
		}
		relayCh = make(chan result, 1)
		go func() {
			c, err := d.dialRelayTLS(relayCtx, deviceID, expectedPub)
			relayCh <- result{conn: c, relay: true, err: err}
		}()
	}

	var tsErr, relayErr error
	tsDone := false
	relayDone := false

	for {
		select {
		case res := <-tsCh:
			tsDone = true
			if res.err == nil {
				relayCancel()
				if relayCh != nil {
					go func() {
						if r := <-relayCh; r.conn != nil {
							_ = r.conn.Close()
						}
					}()
				}
				d.recordTailnetSuccess(deviceID, target.TailnetDirect)
				return res.conn, nil
			}
			tsErr = res.err
			d.recordTailnetFailure(deviceID)
			startRelay()
			if relayDone {
				return nil, combineErrors(tsErr, relayErr)
			}
		case <-timer.C:
			startRelay()
		case res := <-relayCh:
			relayDone = true
			if res.err == nil {
				tsCancel()
				if !tsDone {
					go func() {
						if r := <-tsCh; r.conn != nil {
							_ = r.conn.Close()
						}
					}()
				}
				d.recordTailnetFailure(deviceID)
				d.recordRelaySuccess(deviceID)
				return d.maybeTrackRelay(deviceID, res.conn, trackRelay), nil
			}
			relayErr = res.err
			if tsDone {
				return nil, combineErrors(tsErr, relayErr)
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func combineErrors(tsErr, relayErr error) error {
	if relayErr != nil {
		return relayErr
	}
	return tsErr
}

func (d *Dialer) dialTailnetTLS(ctx context.Context, nodeID string, expectedPub ed25519.PublicKey) (net.Conn, error) {
	raw, err := d.opt.DialTailnet(ctx, nodeID, protocol.Port)
	if err != nil {
		return nil, err
	}
	return d.handshake(ctx, raw, expectedPub)
}

func (d *Dialer) dialRelayTLS(ctx context.Context, deviceID string, expectedPub ed25519.PublicKey) (net.Conn, error) {
	raw, err := d.opt.DialRelay(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return d.handshake(ctx, raw, expectedPub)
}

func (d *Dialer) handshake(ctx context.Context, raw net.Conn, expectedPub ed25519.PublicKey) (net.Conn, error) {
	tc := tls.Client(raw, ClientTLS(d.opt.Key, expectedPub, d.opt.Now))
	if err := tc.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return tc, nil
}

func (d *Dialer) recordTailnetSuccess(deviceID string, direct bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ps := d.peers[deviceID]
	if ps == nil {
		return
	}
	ps.preferRelay = false
	ps.cooldownUntil = time.Time{}
	ps.probeSuccesses = 0
	ps.probeFailures = 0
	ps.nextProbeAt = time.Time{}
	if direct {
		ps.path = protocol.PathDirect
	} else {
		ps.path = protocol.PathTailnetRelay
	}
}

func (d *Dialer) recordTailnetFailure(deviceID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ps := d.peers[deviceID]
	if ps == nil {
		return
	}
	now := d.opt.Now()
	ps.preferRelay = true
	ps.cooldownUntil = now.Add(d.opt.DirectCooldown)
	ps.probeSuccesses = 0
	if ps.nextProbeAt.Before(ps.cooldownUntil) {
		ps.nextProbeAt = ps.cooldownUntil
	}
}

func (d *Dialer) recordRelaySuccess(deviceID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ps := d.peers[deviceID]
	if ps == nil {
		return
	}
	ps.path = protocol.PathServerRelay
}

// ProbeDirect attempts a background tsnet TLS handshake for a device currently using relay.
// Two consecutive successes switch back to tsnet and drop idle/SSE relay connections (decision 0051).
func (d *Dialer) ProbeDirect(ctx context.Context, deviceID string) bool {
	d.mu.Lock()
	ps := d.peers[deviceID]
	// Relay may have been the only way when it was dialed, without a failure to prefer it for.
	if ps == nil || !ps.preferRelay && ps.path != protocol.PathServerRelay || !d.canTryTailnetLocked(ps) {
		d.mu.Unlock()
		return false
	}
	now := d.opt.Now()
	if now.Before(ps.cooldownUntil) || now.Before(ps.nextProbeAt) {
		d.mu.Unlock()
		return false
	}
	target := ps.target
	d.mu.Unlock()

	expectedPub, err := d.CheckPin(deviceID, target.Pubkey)
	if err != nil {
		return false
	}
	c, err := d.dialTailnetTLS(ctx, target.NodeID, expectedPub)
	if err != nil {
		d.mu.Lock()
		if ps := d.peers[deviceID]; ps != nil {
			ps.probeSuccesses = 0
			ps.probeFailures++
			backoff := d.opt.ProbeBase << min(ps.probeFailures-1, 4)
			if backoff > d.opt.ProbeMax {
				backoff = d.opt.ProbeMax
			}
			ps.nextProbeAt = d.opt.Now().Add(backoff)
		}
		d.mu.Unlock()
		return false
	}
	_ = c.Close()

	switched := false
	d.mu.Lock()
	if ps := d.peers[deviceID]; ps != nil {
		ps.probeFailures = 0
		ps.probeSuccesses++
		if ps.probeSuccesses >= 2 {
			ps.preferRelay = false
			ps.cooldownUntil = time.Time{}
			ps.probeSuccesses = 0
			ps.nextProbeAt = time.Time{}
			if ps.target.TailnetDirect {
				ps.path = protocol.PathDirect
			} else {
				ps.path = protocol.PathTailnetRelay
			}
			switched = true
		}
	}
	d.mu.Unlock()

	if switched {
		d.closeRelayConns(deviceID)
		if d.opt.OnSwitchToDirect != nil {
			d.opt.OnSwitchToDirect(deviceID)
		}
	}
	return switched
}

type trackedConn struct {
	net.Conn
	onClose func()
	once    sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(c.onClose)
	return c.Conn.Close()
}

func (d *Dialer) maybeTrackRelay(deviceID string, c net.Conn, track bool) net.Conn {
	if !track {
		return c
	}
	d.connMu.Lock()
	m := d.relayConns[deviceID]
	if m == nil {
		m = map[net.Conn]struct{}{}
		d.relayConns[deviceID] = m
	}
	tc := &trackedConn{Conn: c}
	tc.onClose = func() {
		d.connMu.Lock()
		delete(d.relayConns[deviceID], tc)
		d.connMu.Unlock()
	}
	m[tc] = struct{}{}
	d.connMu.Unlock()
	return tc
}

func (d *Dialer) closeRelayConns(deviceID string) {
	d.connMu.Lock()
	m := d.relayConns[deviceID]
	delete(d.relayConns, deviceID)
	d.connMu.Unlock()
	for c := range m {
		_ = c.Close()
	}
}

// CloseAllRelayConns closes tracked relay connections across all devices (e.g. when direct mode toggles).
func (d *Dialer) CloseAllRelayConns() {
	d.connMu.Lock()
	all := d.relayConns
	d.relayConns = map[string]map[net.Conn]struct{}{}
	d.connMu.Unlock()
	for _, m := range all {
		for c := range m {
			_ = c.Close()
		}
	}
}

type tokenTransport struct {
	reads, writes *http.Transport
	token         func(ctx context.Context) (string, error)
}

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, err := t.token(r.Context())
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.URL.Scheme = "https"
	r.Header.Set("Authorization", "Rift "+tok)
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return t.reads.RoundTrip(r)
	}
	return t.writes.RoundTrip(r)
}

func (t tokenTransport) CloseIdleConnections() {
	t.reads.CloseIdleConnections()
	t.writes.CloseIdleConnections()
}

// Transport builds an http.RoundTripper that dials peers over TLS 1.3 and attaches the identity token after handshake.
func (d *Dialer) Transport(tok func(ctx context.Context) (string, error)) http.RoundTripper {
	reads := &http.Transport{
		DialTLSContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.dialDevice(ctx, hostOf(addr), true)
		},
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}
	writes := &http.Transport{
		DialTLSContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.dialDevice(ctx, hostOf(addr), false)
		},
		DisableKeepAlives: true,
		// Large attachment uploads over tailnet/relay may take longer than 30s before the peer finishes writing to disk.
		ResponseHeaderTimeout: 2 * time.Minute,
	}
	return tokenTransport{reads: reads, writes: writes, token: tok}
}

// StreamTransport is for requests whose answer can take minutes to begin and then streams for as long as it lasts,
// such as a relayed model request: nothing times out while the first byte is awaited, and the connection is kept.
func (d *Dialer) StreamTransport(tok func(ctx context.Context) (string, error)) http.RoundTripper {
	tr := &http.Transport{
		DialTLSContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			return d.dialDevice(ctx, hostOf(addr), false)
		},
		IdleConnTimeout: 90 * time.Second,
	}
	return tokenTransport{reads: tr, writes: tr, token: tok}
}

// VersionError reports whether an error indicates an ALPN / protocol version mismatch.
func IsALPNError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "no application protocol") || strings.Contains(msg, "ALPN")
}
