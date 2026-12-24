// Package portmap opens web pages served on one device from another (decision 0167): Host connects a caller to a
// loopback port here, Mapper listens on a loopback port here for one on another device.
package portmap

import (
	"context"
	"io"
	"net"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	chunk = 32 << 10
	// eof is the text message for "nothing more from this side", so a response the service ends by closing still arrives whole.
	eof = "eof"
)

// timing is how long a stream may do nothing; tests shorten it.
type timing struct {
	// ping keeps a quiet stream, such as hot reload, below the relay's 10 minutes without a byte (decision 0050).
	ping time.Duration
	// halfClosed bounds a stream one side has finished with and the other never does.
	halfClosed time.Duration
}

var defaultTiming = timing{ping: 25 * time.Second, halfClosed: 2 * time.Minute}

// pump carries one TCP connection over ws until both directions end, either breaks or ctx ends; it closes both.
func pump(ctx context.Context, ws *websocket.Conn, tcp net.Conn, t timing) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ws.SetReadLimit(1 << 20)
	stop := context.AfterFunc(ctx, func() {
		_ = tcp.Close()
		_ = ws.CloseNow()
	})
	defer stop()

	// Armed once a direction has ended, and pushed back by every byte of the other.
	quiet := time.AfterFunc(t.halfClosed, cancel)
	quiet.Stop()
	defer quiet.Stop()
	var mu sync.Mutex
	half := false
	ended := func() {
		mu.Lock()
		defer mu.Unlock()
		half = true
		quiet.Reset(t.halfClosed)
	}
	alive := func() {
		mu.Lock()
		defer mu.Unlock()
		if half {
			quiet.Reset(t.halfClosed)
		}
	}

	go func() {
		tick := time.NewTicker(t.ping)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				// A missed pong is no reason to end: a page reading slowly holds up everything behind its bytes.
				pctx, done := context.WithTimeout(ctx, t.ping)
				_ = ws.Ping(pctx)
				done()
			}
		}
	}()

	var wg sync.WaitGroup
	wg.Go(func() {
		buf := make([]byte, chunk)
		for {
			n, err := tcp.Read(buf)
			if n > 0 {
				alive()
				if ws.Write(ctx, websocket.MessageBinary, buf[:n]) != nil {
					cancel()
					return
				}
			}
			if err == io.EOF {
				if ws.Write(ctx, websocket.MessageText, []byte(eof)) != nil {
					cancel()
				}
				ended()
				return
			}
			if err != nil {
				cancel()
				return
			}
		}
	})
	wg.Go(func() {
		for {
			typ, b, err := ws.Read(ctx)
			if err != nil {
				cancel()
				return
			}
			alive()
			if typ == websocket.MessageText {
				if c, ok := tcp.(interface{ CloseWrite() error }); ok {
					_ = c.CloseWrite()
				}
				ended()
				return
			}
			if _, err := tcp.Write(b); err != nil {
				cancel()
				return
			}
		}
	})
	wg.Wait()
	// Both sides have had everything; the handshake lets the last bytes out before the connection goes.
	if ctx.Err() == nil {
		_ = ws.Close(websocket.StatusNormalClosure, "")
	}
	_ = tcp.Close()
	_ = ws.CloseNow()
}
