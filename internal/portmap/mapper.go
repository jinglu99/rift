package portmap

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

const (
	maxMaps     = 16
	defaultIdle = 30 * time.Minute
	openTimeout = 15 * time.Second
)

var loopback = []string{"127.0.0.1", "::1"}

var (
	ErrTooMany = fmt.Errorf("打开的网页太多，最多 %d 个，请先关掉几个", maxMaps)
	ErrClosed  = errors.New("网页已经关掉了，请再打开一次")
)

// Dial opens one stream to port on deviceID.
type Dial func(ctx context.Context, deviceID string, port int) (*websocket.Conn, error)

// DialVia dials through the mutual-TLS transport the device's other requests use.
func DialVia(rt http.RoundTripper) Dial {
	hc := &http.Client{Transport: rt}
	return func(ctx context.Context, deviceID string, port int) (*websocket.Conn, error) {
		url := fmt.Sprintf("https://%s:%d/v1/ports/%d/connect", deviceID, protocol.Port, port)
		ws, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPClient: hc})
		if err == nil {
			return ws, nil
		}
		if resp == nil || resp.StatusCode == http.StatusSwitchingProtocols {
			return nil, unreachable{err}
		}
		var e protocol.ErrorResponse
		if resp.Body != nil {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
			_ = json.Unmarshal(b, &e)
		}
		switch {
		case resp.StatusCode == http.StatusNotFound:
			return nil, errors.New("那台设备上的 Rift 版本太旧，请先更新")
		case e.Error != "":
			return nil, errors.New(e.Error)
		}
		return nil, fmt.Errorf("那台设备拒绝了连接（%d）", resp.StatusCode)
	}
}

// Mapper listens on this device's loopback for ports of other devices; nothing is kept across a restart.
type Mapper struct {
	idle   time.Duration
	timing timing
	// Changed runs after a port was opened or closed, before Open returns; nil means nobody listens.
	Changed func()

	// opening makes one Open at a time, so the same page opened twice gets one port.
	opening sync.Mutex
	mu      sync.Mutex
	maps    map[string]*mapping
	// gen changes with CloseAll, so an Open under way cannot outlive the login it began with.
	gen int
}

type mapping struct {
	m      *Mapper
	info   protocol.PortMap
	dial   Dial
	lns    []net.Listener
	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	active int
	timer  *time.Timer
	// closes is when timer runs out; it only means something while active is 0.
	closes time.Time
}

// unreachable keeps what the network said out of the list, where only the first half helps.
type unreachable struct{ err error }

const cannotReach = "连不上这台设备"

func (e unreachable) Error() string { return cannotReach + "：" + e.err.Error() }
func (e unreachable) Unwrap() error { return e.err }

func inShort(err error) string {
	if errors.As(err, new(unreachable)) {
		return cannotReach
	}
	return err.Error()
}

func NewMapper() *Mapper {
	return &Mapper{idle: defaultIdle, timing: defaultTiming, maps: map[string]*mapping{}}
}

// Open makes a port of another device reachable here, on the same port when that is free; one already open keeps its
// place and only learns which task asked last.
func (m *Mapper) Open(ctx context.Context, dial Dial, req protocol.OpenPortRequest) (protocol.PortMap, error) {
	deviceID, port := req.DeviceID, req.Port
	if port < 1 || port > 65535 {
		return protocol.PortMap{}, ErrPort
	}
	m.opening.Lock()
	defer m.opening.Unlock()
	m.mu.Lock()
	gen := m.gen
	m.mu.Unlock()

	// Tried first even for one already open: the service may have stopped since.
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	ws, err := dial(ctx, deviceID, port)
	if err != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if x := m.find(deviceID, port); x != nil {
			x.tried(err)
		}
		return protocol.PortMap{}, err
	}
	_ = ws.CloseNow()

	pm, fresh, err := m.add(gen, dial, req)
	if fresh {
		m.changed()
	}
	return pm, err
}

func (m *Mapper) changed() {
	if m.Changed != nil {
		m.Changed()
	}
}

// find is the mapping of a port, nil without one; the caller holds m.mu.
func (m *Mapper) find(deviceID string, port int) *mapping {
	for _, x := range m.maps {
		if x.info.DeviceID == deviceID && x.info.Port == port {
			return x
		}
	}
	return nil
}

// add begins listening for a port the device answered for; fresh is false for one already open.
func (m *Mapper) add(gen int, dial Dial, req protocol.OpenPortRequest) (pm protocol.PortMap, fresh bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.gen != gen {
		return pm, false, ErrClosed
	}
	if x := m.find(req.DeviceID, req.Port); x != nil {
		x.again(req)
		return x.view(), false, nil
	}
	if len(m.maps) >= maxMaps {
		return pm, false, ErrTooMany
	}
	lns, local, err := listen(req.Port)
	if err != nil {
		return pm, false, fmt.Errorf("在本机打开端口失败：%w", err)
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	x := &mapping{m: m, dial: dial, lns: lns, info: protocol.PortMap{ID: hex.EncodeToString(id),
		DeviceID: req.DeviceID, Port: req.Port, LocalPort: local, TaskID: req.TaskID, HTTPS: req.HTTPS, Manual: req.Manual}}
	x.ctx, x.cancel = context.WithCancel(context.Background())
	x.timer, x.closes = time.AfterFunc(m.idle, x.expire), time.Now().Add(m.idle)
	m.maps[x.info.ID] = x
	for _, ln := range lns {
		go x.accept(ln)
	}
	return x.view(), true, nil
}

// List is the open ports, in a steady order.
func (m *Mapper) List() []protocol.PortMap {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]protocol.PortMap, 0, len(m.maps))
	for _, x := range m.maps {
		out = append(out, x.view())
	}
	slices.SortFunc(out, func(a, b protocol.PortMap) int {
		if c := strings.Compare(a.DeviceID, b.DeviceID); c != 0 {
			return c
		}
		return a.Port - b.Port
	})
	return out
}

// Owns says whether port here is one of the mapped ones.
func (m *Mapper) Owns(port int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.maps {
		if x.info.LocalPort == port {
			return true
		}
	}
	return false
}

// Close ends one mapping and its connections; an unknown id is already closed.
func (m *Mapper) Close(id string) {
	m.mu.Lock()
	x := m.maps[id]
	delete(m.maps, id)
	m.mu.Unlock()
	if x != nil {
		x.stop()
		m.changed()
	}
}

// CloseAll ends every mapping, as on logout.
func (m *Mapper) CloseAll() {
	m.mu.Lock()
	all := m.maps
	m.maps = map[string]*mapping{}
	m.gen++
	m.mu.Unlock()
	for _, x := range all {
		x.stop()
	}
	if len(all) > 0 {
		m.changed()
	}
}

func (x *mapping) stop() {
	x.cancel()
	x.timer.Stop()
	for _, ln := range x.lns {
		_ = ln.Close()
	}
}

// again is for a port asked for once more, having answered just now.
func (x *mapping) again(req protocol.OpenPortRequest) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.info.Error = ""
	// A port asked for by its number says nothing of what is there.
	if !req.Manual {
		x.info.HTTPS = req.HTTPS
		if req.TaskID != "" {
			x.info.TaskID = req.TaskID
		}
	}
	if x.active == 0 {
		x.wait()
	}
}

// wait begins the time without a connection anew; the caller holds x.mu.
func (x *mapping) wait() {
	x.timer.Reset(x.m.idle)
	x.closes = time.Now().Add(x.m.idle)
}

// tried keeps how the latest connection went.
func (x *mapping) tried(err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.info.Error = ""
	if err != nil {
		x.info.Error = inShort(err)
	}
}

func (x *mapping) view() protocol.PortMap {
	x.mu.Lock()
	defer x.mu.Unlock()
	pm := x.info
	if pm.Connected = x.active; x.active == 0 {
		pm.ClosesAt = x.closes.UTC().Format(time.RFC3339)
	}
	return pm
}

func (x *mapping) expire() {
	x.mu.Lock()
	busy := x.active > 0
	x.mu.Unlock()
	if !busy {
		x.m.Close(x.info.ID)
	}
}

func (x *mapping) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			if x.ctx.Err() != nil {
				return
			}
			// Out of file descriptors, for one: wait instead of spinning.
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go x.carry(c)
	}
}

func (x *mapping) carry(c net.Conn) {
	defer c.Close()
	x.mu.Lock()
	x.active++
	x.timer.Stop()
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		defer x.mu.Unlock()
		if x.active--; x.active == 0 && x.ctx.Err() == nil {
			x.wait()
		}
	}()
	ctx, cancel := context.WithTimeout(x.ctx, openTimeout)
	ws, err := x.dial(ctx, x.info.DeviceID, x.info.Port)
	cancel()
	x.tried(err)
	if err != nil {
		return
	}
	pump(x.ctx, ws, c, x.m.timing)
}

// listen takes port on both loopback addresses, or a random one when anything here already answers on it.
func listen(port int) ([]net.Listener, int, error) {
	if !answers(port) {
		if lns, err := both(port); err == nil {
			return lns, port, nil
		}
	}
	var last error
	for range 10 {
		ln, err := net.Listen("tcp", net.JoinHostPort(loopback[0], "0"))
		if err != nil {
			return nil, 0, err
		}
		p := ln.Addr().(*net.TCPAddr).Port
		six, err := net.Listen("tcp", net.JoinHostPort(loopback[1], strconv.Itoa(p)))
		if err == nil {
			return []net.Listener{ln, six}, p, nil
		}
		if !errors.Is(err, syscall.EADDRINUSE) {
			return []net.Listener{ln}, p, nil // no IPv6 here
		}
		last = err
		_ = ln.Close()
	}
	return nil, 0, last
}

func both(port int) ([]net.Listener, error) {
	four, err := net.Listen("tcp", net.JoinHostPort(loopback[0], strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	six, err := net.Listen("tcp", net.JoinHostPort(loopback[1], strconv.Itoa(port)))
	if err == nil {
		return []net.Listener{four, six}, nil
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		_ = four.Close()
		return nil, err
	}
	return []net.Listener{four}, nil // no IPv6 here
}

// answers is asked before listening: macOS lets 127.0.0.1:3000 be taken while another program has 0.0.0.0:3000, which
// would take that program's visitors away from it.
func answers(port int) bool {
	for _, host := range loopback {
		c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 300*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return true
		}
	}
	return false
}
