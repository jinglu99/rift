package relay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

const (
	DefaultBackoffBase = time.Second
	DefaultBackoffMax  = 30 * time.Second

	// dialTimeout bounds opening the control connection, which nothing else does.
	dialTimeout = 15 * time.Second
)

type relayAddr string

func (relayAddr) Network() string  { return "relay" }
func (a relayAddr) String() string { return "relay:" + string(a) }

type addrConn struct {
	net.Conn
	remote relayAddr
}

func (c addrConn) RemoteAddr() net.Addr { return c.remote }

// streamConn gives a relay stream ordinary deadlines: websocket.NetConn closes the stream when a deadline
// interrupts a read, and net/http sets one in the past on every Hijack (terminal WebSockets).
func streamConn(ws *websocket.Conn, remote relayAddr) net.Conn {
	inner := websocket.NetConn(context.Background(), ws, websocket.MessageBinary)
	near, far := net.Pipe()
	go func() {
		_, _ = io.Copy(far, inner)
		_ = far.Close()
	}()
	go func() {
		_, _ = io.Copy(inner, far)
		_ = inner.Close()
	}()
	return addrConn{Conn: near, remote: remote}
}

func wsEndpoint(serverURL, path string) string {
	u := strings.TrimRight(serverURL, "/") + path
	switch {
	case strings.HasPrefix(u, "https://"):
		return "wss://" + strings.TrimPrefix(u, "https://")
	case strings.HasPrefix(u, "http://"):
		return "ws://" + strings.TrimPrefix(u, "http://")
	default:
		return u
	}
}

func dialWS(ctx context.Context, hc *http.Client, serverURL, path, cred string) (*link, error) {
	l := &link{quiet: DefaultQuiet}
	client := http.Client{}
	if hc != nil {
		client = *hc
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	client.Transport = upgrade{base: base, link: l}
	opts := &websocket.DialOptions{
		HTTPClient: &client,
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + cred}, beatHeader: []string{"1"}},
		// Only a control connection is pinged, and by every version of rift-server.
		OnPingReceived: func(context.Context, []byte) bool {
			l.wire.arm(l.quiet)
			return true
		},
	}
	ws, resp, err := websocket.Dial(ctx, wsEndpoint(serverURL, path), opts)
	if err != nil {
		if resp != nil {
			defer resp.Body.Close()
			raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			var pe protocol.ErrorResponse
			_ = json.Unmarshal(raw, &pe)
			if resp.StatusCode == http.StatusUnauthorized {
				return nil, fmt.Errorf("%w: %s", ErrUnauthorized, pe.Error)
			}
			return nil, &StatusError{Status: resp.StatusCode, Message: pe.Error}
		}
		return nil, err
	}
	l.Conn = ws
	if every, err := time.ParseDuration(resp.Header.Get(beatHeader)); err == nil && every >= time.Millisecond {
		l.every = every
		l.wire.arm(quietPings * every)
	}
	return l, nil
}

// dialRetries are the waits after a relay dial is refused because the target has too many pending streams (decision 0233).
var dialRetries = []time.Duration{200 * time.Millisecond, 500 * time.Millisecond, time.Second, 2 * time.Second, 2 * time.Second}

// Dial opens one opaque relay stream to targetDeviceID via rift-server (decision 0050).
func Dial(ctx context.Context, hc *http.Client, serverURL, cred, targetDeviceID string) (net.Conn, error) {
	path := "/v1/relay/dial?device=" + url.QueryEscape(targetDeviceID)
	for attempt := 0; ; attempt++ {
		ws, err := dialWS(ctx, hc, serverURL, path, cred)
		if err == nil {
			// Stream lifetime outlives the dial context; the caller closes the returned net.Conn when done.
			return ws.stream(relayAddr(targetDeviceID)), nil
		}
		var se *StatusError
		if !errors.As(err, &se) || se.Status != http.StatusTooManyRequests || attempt >= len(dialRetries) {
			return nil, err
		}
		timer := time.NewTimer(dialRetries[attempt])
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// ListenerOptions configures the riftd-side relay control connection and inbound stream listener.
type ListenerOptions struct {
	ServerURL   string
	Credential  string
	HTTP        *http.Client
	BackoffBase time.Duration
	BackoffMax  time.Duration
	// Quiet is how long a rift-server that does not say how often it pings may be silent.
	Quiet          time.Duration
	OnOnline       func(bool)
	OnTrustChanged func()
	// OnUnauthorized is asked, once rift-server refused the credential, whether it really is no longer valid: only then
	// does the listener end instead of trying again (decision 0253). Without it that is taken for granted.
	OnUnauthorized func() bool
	OnReplaced     func()
}

// Listener maintains GET /v1/relay/listen and implements net.Listener for accepted relay streams.
type Listener struct {
	opt ListenerOptions

	ctx    context.Context
	cancel context.CancelFunc
	ch     chan net.Conn
	wake   chan struct{}
	done   chan struct{}
	once   sync.Once
	online atomic.Bool
}

// Listen starts the relay control loop in the background and returns a net.Listener for incoming streams.
func Listen(ctx context.Context, opt ListenerOptions) *Listener {
	if opt.BackoffBase == 0 {
		opt.BackoffBase = DefaultBackoffBase
	}
	if opt.BackoffMax == 0 {
		opt.BackoffMax = DefaultBackoffMax
	}
	if opt.Quiet == 0 {
		opt.Quiet = DefaultQuiet
	}
	lctx, cancel := context.WithCancel(ctx)
	l := &Listener{
		opt:    opt,
		ctx:    lctx,
		cancel: cancel,
		ch:     make(chan net.Conn, 32),
		wake:   make(chan struct{}, 1),
		done:   make(chan struct{}),
	}
	go l.run()
	return l
}

// Online reports whether the control connection to rift-server is currently up.
func (l *Listener) Online() bool { return l.online.Load() }

// ReconnectNow interrupts any reconnect backoff immediately (e.g. after system wake).
func (l *Listener) ReconnectNow() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

func (l *Listener) setOnline(v bool) {
	if l.online.Swap(v) != v && l.opt.OnOnline != nil {
		l.opt.OnOnline(v)
	}
}

func (l *Listener) run() {
	defer close(l.done)
	defer l.setOnline(false)

	backoff := l.opt.BackoffBase
	for l.ctx.Err() == nil {
		dctx, cancel := context.WithTimeout(l.ctx, dialTimeout)
		ws, err := dialWS(dctx, l.opt.HTTP, l.opt.ServerURL, "/v1/relay/listen", l.opt.Credential)
		cancel()
		if err != nil {
			if errors.Is(err, ErrUnauthorized) && (l.opt.OnUnauthorized == nil || l.opt.OnUnauthorized()) {
				return
			}
			if !l.sleep(backoff) {
				return
			}
			backoff = min(backoff*2, l.opt.BackoffMax)
			continue
		}

		ws.quiet = l.opt.Quiet
		began := time.Now()
		l.setOnline(true)
		replaced := l.serveControl(ws.Conn)
		if ws.wire.silent.Load() {
			log.Print("和服务端的连接没有动静，已断开，准备重连")
		}
		_ = ws.Close(websocket.StatusNormalClosure, "")
		l.setOnline(false)
		if replaced {
			if l.opt.OnReplaced != nil {
				l.opt.OnReplaced()
			}
			return
		}
		// One that does not last is no reason to start over at once, again and again.
		if time.Since(began) >= l.opt.BackoffMax {
			backoff = l.opt.BackoffBase
		}
		if !l.sleep(backoff) {
			return
		}
		backoff = min(backoff*2, l.opt.BackoffMax)
	}
}

func (l *Listener) sleep(d time.Duration) bool {
	// ±20% jitter so devices do not stampede after a server restart (decision 0050).
	jitter := 0.8 + rand.Float64()*0.4
	t := time.NewTimer(time.Duration(float64(d) * jitter))
	defer t.Stop()
	select {
	case <-l.ctx.Done():
		return false
	case <-l.wake:
		return l.ctx.Err() == nil
	case <-t.C:
		return true
	}
}

func (l *Listener) serveControl(ws *websocket.Conn) (replaced bool) {
	for {
		typ, data, err := ws.Read(l.ctx)
		if err != nil {
			return false
		}
		if typ != websocket.MessageText {
			continue
		}
		var msg protocol.RelayControl
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "incoming":
			if msg.Stream != "" {
				go l.acceptStream(msg.Stream)
			}
		case "trust_changed":
			if l.opt.OnTrustChanged != nil {
				go l.opt.OnTrustChanged()
			}
		case "replaced":
			return true
		}
	}
}

func (l *Listener) acceptStream(streamID string) {
	actx, cancel := context.WithTimeout(l.ctx, 5*time.Second)
	defer cancel()
	ws, err := dialWS(actx, l.opt.HTTP, l.opt.ServerURL, "/v1/relay/accept?stream="+url.QueryEscape(streamID), l.opt.Credential)
	if err != nil {
		return
	}
	c := ws.stream(relayAddr(streamID))
	select {
	case l.ch <- c:
	case <-l.ctx.Done():
		_ = c.Close()
	}
}

func (l *Listener) Accept() (net.Conn, error) {
	select {
	case c := <-l.ch:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}

func (l *Listener) Close() error {
	l.once.Do(func() {
		l.cancel()
		<-l.done
		for {
			select {
			case c := <-l.ch:
				_ = c.Close()
			default:
				return
			}
		}
	})
	return nil
}

func (l *Listener) Addr() net.Addr { return relayAddr("listen") }
