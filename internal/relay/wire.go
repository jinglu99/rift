package relay

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	// DefaultPingInterval is how often each end of a connection lets the other one hear from it.
	DefaultPingInterval = 15 * time.Second
	// DefaultQuiet is how long rift-server may be silent on a control connection when it does not say how often it pings;
	// older versions do so every 25 seconds.
	DefaultQuiet = 45 * time.Second

	// quietPings is how many intervals of silence mean that the other end is gone.
	quietPings = 3
	// quietSteps is how finely silence is measured: a dead connection ends between 8/9 and 9/9 of the time allowed.
	quietSteps = 9

	// beatHeader tells the other end of a new connection that this one knows beats (decision 0244). rift-server answers
	// with how often both ends send them; without an answer neither end sends or expects any.
	beatHeader = "Rift-Beat"
)

// wire is what a relay WebSocket runs on. Once armed it is closed when nothing arrives for too long.
type wire struct {
	rwc io.ReadWriteCloser

	// waiting is whether a Read waits for bytes. Only that time counts as silence: an end that does not read because
	// what it reads for is slow cannot hear the other one.
	waiting atomic.Bool
	heard   atomic.Bool
	silent  atomic.Bool

	armed  sync.Once
	closed sync.Once
	done   chan struct{}
}

func newWire(rwc io.ReadWriteCloser) *wire {
	return &wire{rwc: rwc, done: make(chan struct{})}
}

func (w *wire) Read(p []byte) (int, error) {
	w.waiting.Store(true)
	n, err := w.rwc.Read(p)
	w.waiting.Store(false)
	if n > 0 {
		w.heard.Store(true)
	}
	return n, err
}

func (w *wire) Write(p []byte) (int, error) { return w.rwc.Write(p) }

func (w *wire) Close() error {
	var err error
	w.closed.Do(func() {
		close(w.done)
		err = w.rwc.Close()
	})
	return err
}

func (w *wire) arm(quiet time.Duration) {
	w.armed.Do(func() { go w.watch(quiet) })
}

// watch counts steps instead of asking the clock: a computer or phone that stood still for a while first gets to read
// what has arrived in the meantime.
func (w *wire) watch(quiet time.Duration) {
	t := time.NewTicker(quiet / quietSteps)
	defer t.Stop()
	left := quietSteps - 1
	for {
		select {
		case <-w.done:
			return
		case <-t.C:
		}
		if w.heard.Swap(false) || !w.waiting.Load() {
			left = quietSteps - 1
			continue
		}
		if left--; left == 0 {
			w.silent.Store(true)
			_ = w.Close()
			return
		}
	}
}

// link is a relay WebSocket together with what it runs on.
type link struct {
	*websocket.Conn
	wire *wire
	// every is how often both ends send beats, 0 when the other end does not know them.
	every time.Duration
	// quiet is how long the other end may be silent once it has pinged, when it does not know beats.
	quiet time.Duration
}

// stream makes the link carry an opaque stream of bytes.
func (l *link) stream(remote relayAddr) net.Conn {
	if l.every > 0 {
		go l.beat()
	}
	return streamConn(l.Conn, remote)
}

// beat lets the other end hear from this one until the connection ends. An empty message is passed over by
// websocket.NetConn, and unlike a ping it asks for no answer: an end that cannot write one within 5 seconds, because it
// is sending something large, would break the connection over it.
func (l *link) beat() {
	t := time.NewTicker(l.every)
	defer t.Stop()
	for {
		select {
		case <-l.wire.done:
			return
		case <-t.C:
		}
		if l.Write(context.Background(), websocket.MessageBinary, nil) != nil {
			return
		}
	}
}

// upgrade puts a wire under the connection an upgrade request gets.
type upgrade struct {
	base http.RoundTripper
	link *link
}

func (u upgrade) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := u.base.RoundTrip(r)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		return resp, err
	}
	if rwc, ok := resp.Body.(io.ReadWriteCloser); ok {
		u.link.wire = newWire(rwc)
		resp.Body = u.link.wire
	}
	return resp, nil
}

// hijack does for rift-server what upgrade does for a device.
type hijack struct {
	http.ResponseWriter
	link *link
}

func (h hijack) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, rw, err := http.NewResponseController(h.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	h.link.wire = newWire(c)
	return wireConn{Conn: c, wire: h.link.wire}, rw, nil
}

type wireConn struct {
	net.Conn
	wire *wire
}

func (c wireConn) Read(p []byte) (int, error) { return c.wire.Read(p) }
func (c wireConn) Close() error               { return c.wire.Close() }
