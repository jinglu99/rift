package portmap

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/coder/websocket"
)

// NetConn makes a dialed stream a connection for a program that speaks HTTP over it itself.
func NetConn(ws *websocket.Conn) net.Conn {
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	return &conn{ws: ws, ctx: ctx, cancel: cancel}
}

type conn struct {
	ws     *websocket.Conn
	ctx    context.Context
	cancel context.CancelFunc
	rest   []byte
	eof    bool
}

func (c *conn) Read(b []byte) (int, error) {
	for len(c.rest) == 0 {
		if c.eof {
			return 0, io.EOF
		}
		typ, msg, err := c.ws.Read(c.ctx)
		if err != nil {
			return 0, err
		}
		if typ == websocket.MessageText {
			c.eof = true
			continue
		}
		c.rest = msg
	}
	n := copy(b, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *conn) Write(b []byte) (int, error) {
	for n := 0; n < len(b); {
		end := min(n+chunk, len(b))
		if err := c.ws.Write(c.ctx, websocket.MessageBinary, b[n:end]); err != nil {
			return n, err
		}
		n = end
	}
	return len(b), nil
}

func (c *conn) Close() error {
	c.cancel()
	return c.ws.CloseNow()
}

type addr struct{}

func (addr) Network() string { return "rift" }
func (addr) String() string  { return "port" }

func (c *conn) LocalAddr() net.Addr  { return addr{} }
func (c *conn) RemoteAddr() net.Addr { return addr{} }

// Deadlines are not needed: whoever uses it ends a request by closing.
func (c *conn) SetDeadline(time.Time) error      { return nil }
func (c *conn) SetReadDeadline(time.Time) error  { return nil }
func (c *conn) SetWriteDeadline(time.Time) error { return nil }
