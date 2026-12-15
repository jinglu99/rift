package peerlink

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
)

// Source distinguishes whether an inbound peer connection arrived over tsnet or the server relay.
type Source int

const (
	SourceUnknown Source = iota
	SourceTailnet
	SourceRelay
)

// RelayAddr is the net.Addr attached to connections arriving from rift-server's relay.
type RelayAddr string

func (RelayAddr) Network() string  { return "relay" }
func (a RelayAddr) String() string { return "relay:" + string(a) }

// IsRelayAddr reports whether addr came from the server relay.
func IsRelayAddr(addr net.Addr) bool {
	if addr == nil {
		return false
	}
	return addr.Network() == "relay"
}

type sourceKey struct{}

// ConnContext tags each accepted HTTP connection with its transport source for auth.Remote.
func ConnContext(ctx context.Context, c net.Conn) context.Context {
	src := SourceTailnet
	if IsRelayAddr(c.RemoteAddr()) {
		src = SourceRelay
	}
	return context.WithValue(ctx, sourceKey{}, src)
}

// WithSource attaches a transport source directly to ctx (for tests).
func WithSource(ctx context.Context, src Source) context.Context {
	return context.WithValue(ctx, sourceKey{}, src)
}

// SourceFromContext reports how the request's underlying connection arrived.
func SourceFromContext(ctx context.Context) Source {
	if src, ok := ctx.Value(sourceKey{}).(Source); ok {
		return src
	}
	return SourceUnknown
}

// MultiListener merges multiple listeners (e.g. tsnet and relay) into one net.Listener for a single http.Server.
type MultiListener struct {
	ch     chan net.Conn
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	closed bool
	lns    []net.Listener
}

// NewMultiListener creates a listener that accepts connections from any added child listener.
func NewMultiListener() *MultiListener {
	return &MultiListener{ch: make(chan net.Conn, 32), done: make(chan struct{})}
}

// Add starts forwarding accepted connections from ln until either ln or m is closed.
func (m *MultiListener) Add(ln net.Listener) {
	if ln == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = ln.Close()
		return
	}
	m.lns = append(m.lns, ln)
	m.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case m.ch <- c:
			case <-m.done:
				_ = c.Close()
				return
			}
		}
	}()
}

func (m *MultiListener) Accept() (net.Conn, error) {
	select {
	case c := <-m.ch:
		return c, nil
	case <-m.done:
		return nil, net.ErrClosed
	}
}

func (m *MultiListener) Close() error {
	m.once.Do(func() {
		m.mu.Lock()
		m.closed = true
		lns := m.lns
		m.lns = nil
		m.mu.Unlock()
		close(m.done)
		for _, ln := range lns {
			_ = ln.Close()
		}
	})
	return nil
}

type multiAddr struct{}

func (multiAddr) Network() string { return "peerlink" }
func (multiAddr) String() string  { return "peerlink" }

func (m *MultiListener) Addr() net.Addr { return multiAddr{} }

// httpTLSConn embeds *tls.Conn so net/http runs HandshakeContext and populates r.TLS,
// while falling through to HTTP/1.1 instead of dropping our custom ALPN "rift/1".
type httpTLSConn struct {
	*tls.Conn
}

type tlsListener struct {
	net.Listener
	cfg *tls.Config
}

// NewTLSListener wraps base with mutual TLS 1.3 so net/http serves HTTP/1.1 over ALPN "rift/1".
func NewTLSListener(base net.Listener, cfg *tls.Config) net.Listener {
	return &tlsListener{Listener: base, cfg: cfg}
}

func (l *tlsListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return httpTLSConn{tls.Server(c, l.cfg)}, nil
}
