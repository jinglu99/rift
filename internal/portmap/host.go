package portmap

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	maxPerSource = 64
	maxTotal     = 256
	dialTimeout  = 3 * time.Second
)

var (
	ErrPort    = errors.New("端口号不对")
	ErrRefused = errors.New("这个端口是 Rift 自己用的，不能打开")
	ErrNothing = errors.New("这个端口没有服务在运行")
	ErrBusy    = errors.New("同时打开的连接太多，请稍后再试")
)

// Host connects other devices to services on this device's loopback addresses, and to nothing else.
type Host struct {
	// Own says whether riftd itself listens on port: its development port takes every caller for the owner, and a port
	// mapped from another device would send the caller on.
	Own func(port int) bool

	timing timing
	mu     sync.Mutex
	total  int
	from   map[string]int
	live   map[*Stream]struct{}
}

func NewHost(own func(port int) bool) *Host {
	return &Host{Own: own, timing: defaultTiming, from: map[string]int{}, live: map[*Stream]struct{}{}}
}

// Status is the HTTP status an error of Dial is refused with.
func Status(err error) int {
	switch {
	case errors.Is(err, ErrPort):
		return http.StatusBadRequest
	case errors.Is(err, ErrRefused):
		return http.StatusForbidden
	case errors.Is(err, ErrBusy):
		return http.StatusTooManyRequests
	}
	return http.StatusBadGateway
}

// Stream is one place taken and one connection made; Serve or Close must follow.
type Stream struct {
	h      *Host
	tcp    net.Conn
	ctx    context.Context
	cancel context.CancelFunc
	source string
	user   string
	port   int
	once   sync.Once
}

// From is who asks for a port.
type From struct {
	Device string
	// User is someone the device is shared with, whose connections end at Until; "" is the owner, for whom it never ends.
	User  string
	Until time.Time
}

// Dial connects to port, before the caller is told yes, so that it learns why not.
func (h *Host) Dial(ctx context.Context, from From, port int) (*Stream, error) {
	if port < 1 || port > 65535 {
		return nil, ErrPort
	}
	if h.Own != nil && h.Own(port) {
		return nil, ErrRefused
	}
	source := from.Device
	st := &Stream{h: h, source: source, user: from.User, port: port}
	h.mu.Lock()
	if h.total >= maxTotal || h.from[source] >= maxPerSource {
		h.mu.Unlock()
		return nil, ErrBusy
	}
	h.total++
	h.from[source]++
	// Taken before the dial, so CloseAll also ends one still being made.
	if from.User == "" {
		st.ctx, st.cancel = context.WithCancel(context.Background())
	} else {
		st.ctx, st.cancel = context.WithDeadline(context.Background(), from.Until)
	}
	h.live[st] = struct{}{}
	h.mu.Unlock()

	tcp, err := dialLoopback(ctx, port)
	if err != nil {
		st.Close()
		return nil, ErrNothing
	}
	st.tcp = tcp
	return st, nil
}

// dialLoopback tries both loopback addresses: development servers often listen on ::1 only.
func dialLoopback(ctx context.Context, port int) (net.Conn, error) {
	d := net.Dialer{Timeout: dialTimeout}
	var first error
	for _, host := range loopback {
		c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if err == nil {
			return c, nil
		}
		if first == nil {
			first = err
		}
	}
	return nil, first
}

func (s *Stream) Close() {
	s.once.Do(func() {
		s.cancel()
		if s.tcp != nil {
			_ = s.tcp.Close()
		}
		s.h.mu.Lock()
		defer s.h.mu.Unlock()
		s.h.total--
		if s.h.from[s.source]--; s.h.from[s.source] == 0 {
			delete(s.h.from, s.source)
		}
		delete(s.h.live, s)
	})
}

// Serve takes the request over as a WebSocket and carries the connection until it ends.
func (s *Stream) Serve(w http.ResponseWriter, r *http.Request) {
	defer s.Close()
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	pump(s.ctx, ws, s.tcp, s.h.timing)
}

// CloseAll ends every connection: the owner turned this off, or the device logged out.
func (h *Host) CloseAll() {
	h.CloseUnless(func(string, int) bool { return false })
}

// CloseUnless ends the connections keep says no to, given the shared user, "" for the owner, and the port.
func (h *Host) CloseUnless(keep func(user string, port int) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.live {
		if !keep(s.user, s.port) {
			s.cancel()
		}
	}
}
