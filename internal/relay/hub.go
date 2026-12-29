// Package relay implements rift-server's opaque WebSocket byte relay and riftd's relay client (decisions 0050, 0052).
package relay

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

const (
	DefaultMaxCallerStreams    = 256
	DefaultMaxTargetStreams    = 512
	DefaultMaxPendingPerTarget = 32
	DefaultPendingWait         = 5 * time.Second
	DefaultDialRatePerSec      = 50.0
	DefaultDialBurst           = 200.0
	DefaultAcceptTimeout       = 5 * time.Second
	DefaultIdleTimeout         = 10 * time.Minute
	DefaultMaxStreamLifetime   = 24 * time.Hour
)

// Caller is the authenticated device behind a relay HTTP request.
type Caller struct {
	DeviceID string
	UserID   string
	Kind     string
}

// HubOptions configures the server-side relay hub.
type HubOptions struct {
	// Authenticate validates the Bearer device credential before upgrading to WebSocket. Only an error that is
	// ErrUnauthorized says that the credential is not valid: a device logs out over it (decision 0253).
	Authenticate func(ctx context.Context, cred string) (Caller, error)
	// AuthorizeDial checks whether caller may open a relay stream to targetDeviceID; returns targetOwnerID and allowed.
	AuthorizeDial func(ctx context.Context, caller Caller, targetDeviceID string) (targetOwnerID string, allowed bool, err error)
	// RecordUsage records bidirectional relayed bytes for callerUserID (optional).
	RecordUsage func(userID string, bytesUp, bytesDown int64)
	Now         func() time.Time

	MaxCallerStreams    int
	MaxTargetStreams    int
	MaxPendingPerTarget int
	// PendingWait is how long a dial waits for a free pending slot before it is refused (decision 0233).
	PendingWait    time.Duration
	DialRatePerSec float64
	DialBurst      float64
	AcceptTimeout  time.Duration
	// PingInterval is how often devices are pinged and streams get a beat; three of them in silence end a connection.
	PingInterval      time.Duration
	IdleTimeout       time.Duration
	MaxStreamLifetime time.Duration
	// ObserveRelayed is an optional test hook called with every relayed byte slice (to verify only ciphertext passes).
	ObserveRelayed func([]byte)
}

type controlConn struct {
	deviceID string
	userID   string
	ws       *websocket.Conn
	cancel   context.CancelFunc
	// left is closed once this is no longer the device's connection.
	left    chan struct{}
	writeMu sync.Mutex
}

func (c *controlConn) send(ctx context.Context, msg protocol.RelayControl) error {
	b, _ := json.Marshal(msg)
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageText, b)
}

type pendingStream struct {
	id             string
	targetDeviceID string
	expiresAt      time.Time
	claimed        bool
	accepted       chan net.Conn
	done           chan struct{}
}

type activeStream struct {
	id             string
	callerDeviceID string
	callerUserID   string
	targetDeviceID string
	targetOwnerID  string
	close          func()
}

type rateBucket struct {
	tokens float64
	last   time.Time
}

// Hub manages control connections and opaque WebSocket byte splices between devices.
type Hub struct {
	opt HubOptions

	mu           sync.Mutex
	controls     map[string]*controlConn // deviceID -> active control conn
	pending      map[string]*pendingStream
	pendingCount map[string]int // targetDeviceID -> count
	streams      map[string]*activeStream
	callerCount  map[string]int
	targetCount  map[string]int
	rates        map[string]*rateBucket
	freed        chan struct{}
	closed       bool
	closing      chan struct{} // closed together with closed being set
}

func NewHub(opt HubOptions) *Hub {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.MaxCallerStreams == 0 {
		opt.MaxCallerStreams = DefaultMaxCallerStreams
	}
	if opt.MaxTargetStreams == 0 {
		opt.MaxTargetStreams = DefaultMaxTargetStreams
	}
	if opt.MaxPendingPerTarget == 0 {
		opt.MaxPendingPerTarget = DefaultMaxPendingPerTarget
	}
	if opt.PendingWait == 0 {
		opt.PendingWait = DefaultPendingWait
	}
	if opt.DialRatePerSec == 0 {
		opt.DialRatePerSec = DefaultDialRatePerSec
	}
	if opt.DialBurst == 0 {
		opt.DialBurst = DefaultDialBurst
	}
	if opt.AcceptTimeout == 0 {
		opt.AcceptTimeout = DefaultAcceptTimeout
	}
	if opt.PingInterval == 0 {
		opt.PingInterval = DefaultPingInterval
	}
	if opt.IdleTimeout == 0 {
		opt.IdleTimeout = DefaultIdleTimeout
	}
	if opt.MaxStreamLifetime == 0 {
		opt.MaxStreamLifetime = DefaultMaxStreamLifetime
	}
	return &Hub{
		opt:          opt,
		controls:     map[string]*controlConn{},
		pending:      map[string]*pendingStream{},
		pendingCount: map[string]int{},
		streams:      map[string]*activeStream{},
		callerCount:  map[string]int{},
		targetCount:  map[string]int{},
		rates:        map[string]*rateBucket{},
		freed:        make(chan struct{}),
		closing:      make(chan struct{}),
	}
}

func bearerToken(r *http.Request) string {
	v, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: msg})
}

func newStreamID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// IsOnline reports whether deviceID currently holds an active control connection.
func (h *Hub) IsOnline(deviceID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.controls[deviceID]
	return ok
}

// accept upgrades a request and agrees on beats with a device that knows them.
func (h *Hub) accept(w http.ResponseWriter, r *http.Request) (*link, error) {
	l := &link{}
	if r.Header.Get(beatHeader) != "" {
		l.every = h.opt.PingInterval
		w.Header().Set(beatHeader, l.every.String())
	}
	ws, err := websocket.Accept(hijack{ResponseWriter: w, link: l}, r, nil)
	if err != nil {
		return nil, err
	}
	l.Conn = ws
	return l, nil
}

// carry makes a device's end of a stream a net.Conn that ends with ctx, or when the device falls silent.
func (h *Hub) carry(ctx context.Context, l *link) net.Conn {
	if l.every > 0 {
		l.wire.arm(quietPings * l.every)
		go l.beat()
	}
	return websocket.NetConn(ctx, l.Conn, websocket.MessageBinary)
}

// caller is the device that asks; it has been answered when ok is false.
func (h *Hub) caller(w http.ResponseWriter, r *http.Request) (c Caller, ok bool) {
	c, err := h.opt.Authenticate(r.Context(), bearerToken(r))
	switch {
	case err == nil:
		return c, true
	case errors.Is(err, ErrUnauthorized):
		writeJSONError(w, http.StatusUnauthorized, "这台设备的登录已失效，请重新登录")
	default:
		log.Printf("relay: look up a credential: %v", err)
		writeJSONError(w, http.StatusServiceUnavailable, "服务端暂时无法完成，请稍后再试")
	}
	return Caller{}, false
}

// ServeListen handles GET /v1/relay/listen for computers and servers.
func (h *Hub) ServeListen(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	if caller.Kind == protocol.KindPhone {
		writeJSONError(w, http.StatusForbidden, "手机不接受中转连接")
		return
	}
	l, err := h.accept(w, r)
	if err != nil {
		return
	}
	ws := l.Conn
	// Every version answers pings here, since it does nothing on this connection but read.
	l.wire.arm(quietPings * h.opt.PingInterval)
	ctx, cancel := context.WithCancel(r.Context())
	cc := &controlConn{deviceID: caller.DeviceID, userID: caller.UserID, ws: ws, cancel: cancel, left: make(chan struct{})}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		cancel()
		_ = ws.Close(websocket.StatusGoingAway, "server closing")
		return
	}
	old := h.controls[caller.DeviceID]
	h.controls[caller.DeviceID] = cc
	h.mu.Unlock()

	if old != nil {
		_ = old.send(context.Background(), protocol.RelayControl{Type: "replaced"})
		old.cancel()
		_ = old.ws.Close(websocket.StatusNormalClosure, "replaced")
	}

	defer func() {
		cancel()
		h.mu.Lock()
		if h.controls[caller.DeviceID] == cc {
			delete(h.controls, caller.DeviceID)
		}
		// Those who wait for a slot of this device look again, too.
		h.freedLocked()
		h.mu.Unlock()
		close(cc.left)
		_ = ws.Close(websocket.StatusNormalClosure, "")
	}()

	// Drain client messages so Ping/Pong control frames are processed by coder/websocket.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				cancel()
				return
			}
		}
	}()

	ticker := time.NewTicker(h.opt.PingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			<-readDone
			if l.wire.silent.Load() {
				log.Printf("relay control of %s closed: silent for too long", caller.DeviceID)
			}
			return
		case <-ticker.C:
			// The answer is waited for only until the next ping: a late one still shows that the device is there.
			pctx, pcancel := context.WithTimeout(ctx, h.opt.PingInterval)
			_ = ws.Ping(pctx)
			pcancel()
		}
	}
}

func (h *Hub) allowDialRateLocked(deviceID string) bool {
	now := h.opt.Now()
	b := h.rates[deviceID]
	if b == nil {
		b = &rateBucket{tokens: h.opt.DialBurst, last: now}
		h.rates[deviceID] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * h.opt.DialRatePerSec
		if b.tokens > h.opt.DialBurst {
			b.tokens = h.opt.DialBurst
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens -= 1
	return true
}

// ServeDial handles GET /v1/relay/dial?device=<id>, notifying the target and splicing both WebSockets.
func (h *Hub) ServeDial(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	st, serr := h.open(r.Context(), caller, r.URL.Query().Get("device"))
	if serr != nil {
		if r.Context().Err() == nil {
			writeJSONError(w, serr.Status, serr.Message)
		}
		return
	}

	// Target accepted; upgrade caller and splice.
	callerLink, err := h.accept(w, r)
	if err != nil {
		_ = st.target.Close()
		close(st.ps.done)
		return
	}
	sctx, scancel := context.WithTimeout(context.Background(), h.opt.MaxStreamLifetime)
	callerConn := h.carry(sctx, callerLink)

	var closeOnce sync.Once
	closeBoth := func() {
		closeOnce.Do(func() {
			scancel()
			_ = callerConn.Close()
			_ = st.target.Close()
		})
	}
	if !h.register(st, caller, closeBoth) {
		closeBoth()
		close(st.ps.done)
		return
	}
	defer func() {
		closeBoth()
		close(st.ps.done)
		h.unregister(st.ps.id, caller.DeviceID, st.ps.targetDeviceID)
	}()

	up, down := h.splice(sctx, callerConn, st.target, closeBoth)
	if h.opt.RecordUsage != nil && (up > 0 || down > 0) {
		h.opt.RecordUsage(caller.UserID, up, down)
	}
	log.Printf("relay stream %s -> %s closed (%d up, %d down)", caller.DeviceID, st.ps.targetDeviceID, up, down)
}

// DialInternal opens a stream to targetID for a caller inside rift-server itself (the web gateway, decision 0077); the same checks and limits as ServeDial apply.
func (h *Hub) DialInternal(ctx context.Context, caller Caller, targetID string) (net.Conn, error) {
	st, serr := h.open(ctx, caller, targetID)
	if serr != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, serr
	}
	lctx, lcancel := context.WithTimeout(context.Background(), h.opt.MaxStreamLifetime)
	c := &internalConn{Conn: st.target}
	c.close = func() {
		c.once.Do(func() {
			lcancel()
			_ = st.target.Close()
			close(st.ps.done)
			h.unregister(st.ps.id, caller.DeviceID, targetID)
			up, down := c.up.Load(), c.down.Load()
			if h.opt.RecordUsage != nil && (up > 0 || down > 0) {
				h.opt.RecordUsage(caller.UserID, up, down)
			}
		})
	}
	if !h.register(st, caller, func() { _ = c.Close() }) {
		c.close()
		return nil, &StatusError{Status: http.StatusServiceUnavailable, Message: "中转服务正在关闭"}
	}
	go func() {
		<-lctx.Done()
		_ = c.Close()
	}()
	return c, nil
}

type internalConn struct {
	net.Conn
	up, down atomic.Int64
	once     sync.Once
	close    func()
}

func (c *internalConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.down.Add(int64(n))
	return n, err
}

func (c *internalConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.up.Add(int64(n))
	return n, err
}

func (c *internalConn) Close() error {
	c.close()
	return nil
}

// opened is a stream the target has accepted but nobody has spliced yet.
type opened struct {
	ps          *pendingStream
	target      net.Conn
	targetOwner string
}

// open runs the dial checks, notifies the target and waits for its accept.
func (h *Hub) open(ctx context.Context, caller Caller, targetID string) (*opened, *StatusError) {
	forbidden := &StatusError{Status: http.StatusForbidden, Message: "没有权限访问这台设备"}
	if targetID == "" {
		return nil, forbidden
	}
	targetOwner, allowed, err := h.opt.AuthorizeDial(ctx, caller, targetID)
	if err != nil || !allowed {
		return nil, forbidden
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, &StatusError{Status: http.StatusServiceUnavailable, Message: "中转服务正在关闭"}
	}
	if !h.allowDialRateLocked(caller.DeviceID) {
		h.mu.Unlock()
		return nil, &StatusError{Status: http.StatusTooManyRequests, Message: "中转连接太频繁，请稍后再试"}
	}
	h.mu.Unlock()

	// When every pending slot for the target is taken, wait a little for one to free up before refusing (decision 0233).
	deadline := h.opt.Now().Add(h.opt.PendingWait)
	var ctrl *controlConn
	var ps *pendingStream
	for {
		h.mu.Lock()
		if h.closed {
			h.mu.Unlock()
			return nil, &StatusError{Status: http.StatusServiceUnavailable, Message: "中转服务正在关闭"}
		}
		ctrl = h.controls[targetID]
		if ctrl == nil {
			h.mu.Unlock()
			return nil, &StatusError{Status: http.StatusNotFound, Message: "这台设备现在不在线"}
		}
		if h.callerCount[caller.DeviceID] >= h.opt.MaxCallerStreams || h.targetCount[targetID] >= h.opt.MaxTargetStreams {
			h.mu.Unlock()
			return nil, &StatusError{Status: http.StatusTooManyRequests, Message: "中转连接数已达上限，请稍后再试"}
		}
		if h.pendingCount[targetID] < h.opt.MaxPendingPerTarget {
			sid := newStreamID()
			ps = &pendingStream{
				id:             sid,
				targetDeviceID: targetID,
				expiresAt:      h.opt.Now().Add(h.opt.AcceptTimeout),
				accepted:       make(chan net.Conn, 1),
				done:           make(chan struct{}),
			}
			h.pending[sid] = ps
			h.pendingCount[targetID]++
			h.mu.Unlock()
			break
		}
		freed := h.freed
		h.mu.Unlock()
		wait := deadline.Sub(h.opt.Now())
		if wait <= 0 {
			log.Printf("relay dial %s -> %s refused: %d pending", caller.DeviceID, targetID, h.opt.MaxPendingPerTarget)
			return nil, &StatusError{Status: http.StatusTooManyRequests, Message: "中转连接数已达上限，请稍后再试"}
		}
		timer := time.NewTimer(wait)
		select {
		case <-freed:
			timer.Stop()
		case <-timer.C:
			log.Printf("relay dial %s -> %s refused: %d pending", caller.DeviceID, targetID, h.opt.MaxPendingPerTarget)
			return nil, &StatusError{Status: http.StatusTooManyRequests, Message: "中转连接数已达上限，请稍后再试"}
		case <-ctx.Done():
			timer.Stop()
			return nil, &StatusError{Status: http.StatusGatewayTimeout, Message: "这台设备没有响应"}
		}
	}
	sid := ps.id

	// The target may accept at this very moment, so done tells it that nobody is there to take the stream.
	giveUp := func(status int, msg string) (*opened, *StatusError) {
		h.mu.Lock()
		if _, ok := h.pending[sid]; ok {
			delete(h.pending, sid)
			h.pendingCount[targetID]--
			h.freedLocked()
		}
		h.mu.Unlock()
		close(ps.done)
		return nil, &StatusError{Status: status, Message: msg}
	}

	if err := ctrl.send(ctx, protocol.RelayControl{Type: "incoming", Stream: sid}); err != nil {
		return giveUp(http.StatusNotFound, "这台设备现在不在线")
	}

	timer := time.NewTimer(h.opt.AcceptTimeout)
	defer timer.Stop()
	left := ctrl.left
	for {
		select {
		case conn := <-ps.accepted:
			// With both ready select picks either; a caller that is gone would never close what it gets.
			if ctx.Err() == nil {
				return &opened{ps: ps, target: conn, targetOwner: targetOwner}, nil
			}
		case <-left:
			if h.mayStillAccept(ps) {
				left = nil
				continue
			}
			return giveUp(http.StatusNotFound, "这台设备现在不在线")
		case <-h.closing:
			return giveUp(http.StatusServiceUnavailable, "中转服务正在关闭")
		case <-timer.C:
		case <-ctx.Done():
		}
		return giveUp(http.StatusGatewayTimeout, "这台设备没有响应")
	}
}

// mayStillAccept is whether the device of ps, whose connection has ended, has another one or is about to take the stream.
func (h *Hub) mayStillAccept(ps *pendingStream) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return ps.claimed || h.controls[ps.targetDeviceID] != nil
}

// register records an accepted stream so the kick functions can close it; false when the hub is shutting down.
func (h *Hub) register(st *opened, caller Caller, closeFn func()) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.streams[st.ps.id] = &activeStream{
		id:             st.ps.id,
		callerDeviceID: caller.DeviceID,
		callerUserID:   caller.UserID,
		targetDeviceID: st.ps.targetDeviceID,
		targetOwnerID:  st.targetOwner,
		close:          closeFn,
	}
	h.callerCount[caller.DeviceID]++
	h.targetCount[st.ps.targetDeviceID]++
	return true
}

// freedLocked wakes callers waiting for a pending slot; caller holds h.mu.
func (h *Hub) freedLocked() {
	close(h.freed)
	h.freed = make(chan struct{})
}

func (h *Hub) unregister(sid, callerDeviceID, targetID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.streams[sid]; !ok {
		return
	}
	delete(h.streams, sid)
	h.callerCount[callerDeviceID]--
	if h.callerCount[callerDeviceID] <= 0 {
		delete(h.callerCount, callerDeviceID)
	}
	h.targetCount[targetID]--
	if h.targetCount[targetID] <= 0 {
		delete(h.targetCount, targetID)
	}
}

// ServeAccept handles GET /v1/relay/accept?stream=<id> from the target riftd.
func (h *Hub) ServeAccept(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	sid := r.URL.Query().Get("stream")
	if sid == "" {
		writeJSONError(w, http.StatusNotFound, "中转流不存在或已过期")
		return
	}

	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		writeJSONError(w, http.StatusServiceUnavailable, "中转服务正在关闭")
		return
	}
	ps := h.pending[sid]
	if ps == nil || ps.claimed || ps.targetDeviceID != caller.DeviceID || h.opt.Now().After(ps.expiresAt) {
		h.mu.Unlock()
		writeJSONError(w, http.StatusNotFound, "中转流不存在或已过期")
		return
	}
	ps.claimed = true
	delete(h.pending, sid)
	h.pendingCount[caller.DeviceID]--
	h.freedLocked()
	h.mu.Unlock()

	l, err := h.accept(w, r)
	if err != nil {
		return
	}
	tctx, tcancel := context.WithTimeout(context.Background(), h.opt.MaxStreamLifetime)
	conn := h.carry(tctx, l)
	select {
	case ps.accepted <- conn:
		<-ps.done
	default:
	}
	tcancel()
	_ = conn.Close()
}

func (h *Hub) splice(ctx context.Context, a, b net.Conn, closeBoth func()) (up, down int64) {
	var lastAct atomic.Int64
	lastAct.Store(h.opt.Now().UnixNano())

	stopIdle := make(chan struct{})
	if h.opt.IdleTimeout > 0 {
		go func() {
			checkEvery := h.opt.IdleTimeout / 4
			if checkEvery < 10*time.Millisecond {
				checkEvery = 10 * time.Millisecond
			}
			if checkEvery > 15*time.Second {
				checkEvery = 15 * time.Second
			}
			t := time.NewTicker(checkEvery)
			defer t.Stop()
			for {
				select {
				case <-stopIdle:
					return
				case <-ctx.Done():
					closeBoth()
					return
				case <-t.C:
					last := time.Unix(0, lastAct.Load())
					if h.opt.Now().Sub(last) >= h.opt.IdleTimeout {
						closeBoth()
						return
					}
				}
			}
		}()
	}

	copyDir := func(dst, src net.Conn, counter *int64) {
		buf := make([]byte, 32*1024)
		for {
			n, rerr := src.Read(buf)
			if n > 0 {
				lastAct.Store(h.opt.Now().UnixNano())
				if h.opt.ObserveRelayed != nil {
					cp := make([]byte, n)
					copy(cp, buf[:n])
					h.opt.ObserveRelayed(cp)
				}
				wn, werr := dst.Write(buf[:n])
				atomic.AddInt64(counter, int64(wn))
				if werr != nil {
					closeBoth()
					return
				}
			}
			if rerr != nil {
				closeBoth()
				return
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); copyDir(b, a, &up) }()
	go func() { defer wg.Done(); copyDir(a, b, &down) }()
	wg.Wait()
	close(stopIdle)
	return atomic.LoadInt64(&up), atomic.LoadInt64(&down)
}

// NotifyTrustChanged tells the listed online devices (or all online devices if empty) to refresh their trust snapshot.
func (h *Hub) NotifyTrustChanged(deviceIDs ...string) {
	h.mu.Lock()
	var targets []*controlConn
	if len(deviceIDs) == 0 {
		for _, c := range h.controls {
			targets = append(targets, c)
		}
	} else {
		for _, id := range deviceIDs {
			if c := h.controls[id]; c != nil {
				targets = append(targets, c)
			}
		}
	}
	h.mu.Unlock()
	for _, c := range targets {
		go func(cc *controlConn) {
			_ = cc.send(context.Background(), protocol.RelayControl{Type: "trust_changed"})
		}(c)
	}
}

// KickDevice immediately closes deviceID's control connection and any active streams involving it (decision 0052).
func (h *Hub) KickDevice(deviceID string) {
	h.mu.Lock()
	ctrl := h.controls[deviceID]
	delete(h.controls, deviceID)
	var toClose []func()
	for _, s := range h.streams {
		if s.callerDeviceID == deviceID || s.targetDeviceID == deviceID {
			toClose = append(toClose, s.close)
		}
	}
	h.mu.Unlock()
	if ctrl != nil {
		ctrl.cancel()
		_ = ctrl.ws.Close(websocket.StatusPolicyViolation, "device removed")
	}
	for _, fn := range toClose {
		fn()
	}
}

// KickUser immediately closes all control connections and active streams belonging to userID.
func (h *Hub) KickUser(userID string) {
	h.mu.Lock()
	var ctrls []*controlConn
	for id, c := range h.controls {
		if c.userID == userID {
			ctrls = append(ctrls, c)
			delete(h.controls, id)
		}
	}
	var toClose []func()
	for _, s := range h.streams {
		if s.callerUserID == userID || s.targetOwnerID == userID {
			toClose = append(toClose, s.close)
		}
	}
	h.mu.Unlock()
	for _, c := range ctrls {
		c.cancel()
		_ = c.ws.Close(websocket.StatusPolicyViolation, "user disabled")
	}
	for _, fn := range toClose {
		fn()
	}
}

// KickShare immediately closes active streams from guestUserID to targetDeviceID when a share is revoked.
func (h *Hub) KickShare(targetDeviceID, guestUserID string) {
	h.mu.Lock()
	var toClose []func()
	for _, s := range h.streams {
		if s.targetDeviceID == targetDeviceID && s.callerUserID == guestUserID {
			toClose = append(toClose, s.close)
		}
	}
	h.mu.Unlock()
	for _, fn := range toClose {
		fn()
	}
}

// Close shuts down all control connections and active streams cleanly.
func (h *Hub) Close() {
	h.mu.Lock()
	if !h.closed {
		h.closed = true
		close(h.closing)
		h.freedLocked()
	}
	ctrls := make([]*controlConn, 0, len(h.controls))
	for _, c := range h.controls {
		ctrls = append(ctrls, c)
	}
	h.controls = map[string]*controlConn{}
	toClose := make([]func(), 0, len(h.streams))
	for _, s := range h.streams {
		toClose = append(toClose, s.close)
	}
	h.mu.Unlock()
	for _, c := range ctrls {
		c.cancel()
		_ = c.ws.Close(websocket.StatusGoingAway, "shutdown")
	}
	for _, fn := range toClose {
		fn()
	}
}

// StatusError carries a non-101 HTTP status returned by the relay endpoint before upgrade.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return http.StatusText(e.Status)
}

// ErrUnauthorized is that a device credential is not valid.
var ErrUnauthorized = errors.New("relay unauthorized")
