// Package relaytest puts a network path between a device and rift-server that tests can break without closing it.
package relaytest

import (
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Path passes TCP connections on to one address.
type Path struct {
	// URL is where devices find what the path leads to.
	URL string

	ln net.Listener
	to string
	// rate is how many bytes a second a connection takes in each direction, 0 for as many as there are.
	rate atomic.Int64

	mu    sync.Mutex
	conns []*pair
}

type pair struct {
	near, far net.Conn
	broken    atomic.Bool
}

func New(t testing.TB, to string) *Path {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &Path{URL: "http://" + ln.Addr().String(), ln: ln, to: to}
	go p.serve()
	t.Cleanup(func() {
		_ = ln.Close()
		p.mu.Lock()
		defer p.mu.Unlock()
		for _, c := range p.conns {
			c.close()
		}
	})
	return p
}

func (p *Path) serve() {
	for {
		near, err := p.ln.Accept()
		if err != nil {
			return
		}
		far, err := net.Dial("tcp", p.to)
		if err != nil {
			_ = near.Close()
			continue
		}
		c := &pair{near: near, far: far}
		p.mu.Lock()
		p.conns = append(p.conns, c)
		p.mu.Unlock()
		go p.pass(c, far, near)
		go p.pass(c, near, far)
	}
}

func (c *pair) close() {
	_ = c.near.Close()
	_ = c.far.Close()
}

func (p *Path) pass(c *pair, dst, src net.Conn) {
	buf := make([]byte, 4<<10)
	for {
		n, err := src.Read(buf)
		if c.broken.Load() {
			if err != nil {
				return
			}
			// Neither end learns that its bytes go nowhere, nor that the other one hangs up.
			continue
		}
		if rate := p.rate.Load(); rate > 0 {
			time.Sleep(time.Duration(int64(n) * int64(time.Second) / rate))
		}
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				err = werr
			}
		}
		if err != nil {
			if !c.broken.Load() {
				c.close()
			}
			return
		}
	}
}

// Break leaves every connection there is open at both ends while nothing gets through any more; new ones work. It says
// how many it broke.
func (p *Path) Break() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		c.broken.Store(true)
	}
	return len(p.conns)
}

// Slow limits every connection to rate bytes a second in each direction.
func (p *Path) Slow(rate int64) { p.rate.Store(rate) }
