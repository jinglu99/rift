package portmap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"rift/internal/protocol"
)

func portOf(t *testing.T, a net.Addr) int {
	t.Helper()
	return a.(*net.TCPAddr).Port
}

// site serves h on one loopback address.
func site(t *testing.T, host string, h http.Handler) int {
	t.Helper()
	ln, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		t.Skipf("no %s here: %v", host, err)
	}
	srv := &http.Server{Handler: h}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return portOf(t, ln.Addr())
}

// serveHost is the other device: h behind an HTTP server, reached with the returned Dial, which sends every port to the
// one real says.
func serveHost(t *testing.T, h *Host, real func(int) int) Dial {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var port int
		_, _ = fmt.Sscanf(r.URL.Path, "/%d", &port)
		st, err := h.Dial(r.Context(), From{Device: "peer"}, real(port))
		if err != nil {
			http.Error(w, err.Error(), Status(err))
			return
		}
		st.Serve(w, r)
	}))
	t.Cleanup(func() { h.CloseAll(); srv.Close() })
	return func(ctx context.Context, _ string, port int) (*websocket.Conn, error) {
		ws, _, err := websocket.Dial(ctx, fmt.Sprintf("%s/%d", srv.URL, port), nil)
		return ws, err
	}
}

func same(p int) int { return p }

func ask(device string, port int) protocol.OpenPortRequest {
	return protocol.OpenPortRequest{DeviceID: device, Port: port}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return portOf(t, ln.Addr())
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func fetch(port int, path string) (string, error) {
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d%s", port, path))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func TestOpensThePageOnTheSamePort(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcdef"), 1<<18) // 4 MiB
	mux := http.NewServeMux()
	mux.HandleFunc("/host", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Host) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(big) })
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(w, r.Body) })
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		for {
			typ, b, err := c.Read(r.Context())
			if err != nil {
				return
			}
			_ = c.Write(r.Context(), typ, append([]byte("re:"), b...))
		}
	})
	for _, host := range loopback {
		t.Run(host, func(t *testing.T) {
			svc := site(t, host, mux)
			want := freePort(t)
			dial := serveHost(t, NewHost(nil), func(int) int { return svc })
			m := NewMapper()
			t.Cleanup(m.CloseAll)
			pm, err := m.Open(t.Context(), dial, ask("box", want))
			if err != nil {
				t.Fatal(err)
			}
			if pm.LocalPort != want || pm.Port != want || pm.DeviceID != "box" || !m.Owns(want) {
				t.Fatalf("map = %+v", pm)
			}
			if got, err := fetch(want, "/host"); err != nil || got != fmt.Sprintf("127.0.0.1:%d", want) {
				t.Fatalf("host = %q %v", got, err)
			}
			if got, err := fetch(want, "/big"); err != nil || got != string(big) {
				t.Fatalf("big = %d bytes %v", len(got), err)
			}
			resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/echo", want), "text/plain", bytes.NewReader(big))
			if err != nil {
				t.Fatal(err)
			}
			back, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || !bytes.Equal(back, big) {
				t.Fatalf("echo = %d bytes %v", len(back), err)
			}
			ws, _, err := websocket.Dial(t.Context(), fmt.Sprintf("ws://127.0.0.1:%d/ws", want), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			_ = ws.Write(t.Context(), websocket.MessageText, []byte("hot"))
			if _, b, err := ws.Read(t.Context()); err != nil || string(b) != "re:hot" {
				t.Fatalf("websocket = %q %v", b, err)
			}
		})
	}
}

func TestTakenPortMovesToAnother(t *testing.T) {
	svc := site(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "remote") }))
	dial := serveHost(t, NewHost(nil), func(int) int { return svc })
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0", "0.0.0.0:0"} {
		t.Run(addr, func(t *testing.T) {
			ln, err := net.Listen("tcp", addr)
			if err != nil {
				t.Skip(err)
			}
			srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "local") })}
			go func() { _ = srv.Serve(ln) }()
			defer srv.Close()
			m := NewMapper()
			defer m.CloseAll()
			taken := portOf(t, ln.Addr())
			pm, err := m.Open(t.Context(), dial, ask("box", taken))
			if err != nil || pm.LocalPort == taken || pm.Port != taken {
				t.Fatalf("map = %+v %v, want another port than %d", pm, err, taken)
			}
			if got, err := fetch(pm.LocalPort, "/"); err != nil || got != "remote" {
				t.Fatalf("got %q %v", got, err)
			}
		})
	}
}

func TestOpenTwiceIsOneAndCloseFreesThePort(t *testing.T) {
	svc := site(t, "127.0.0.1", http.NotFoundHandler())
	dial := serveHost(t, NewHost(nil), func(int) int { return svc })
	m := NewMapper()
	defer m.CloseAll()
	port := freePort(t)
	var wg sync.WaitGroup
	ids := make([]string, 4)
	for i := range ids {
		wg.Go(func() {
			pm, err := m.Open(t.Context(), dial, ask("box", port))
			if err != nil {
				t.Error(err)
			}
			ids[i] = pm.ID
		})
	}
	wg.Wait()
	if list := m.List(); len(list) != 1 || ids[0] != list[0].ID || ids[1] != ids[0] || ids[3] != ids[0] {
		t.Fatalf("ids %v, list %+v", ids, list)
	}
	m.Close(ids[0])
	m.Close("unknown")
	if len(m.List()) != 0 || m.Owns(port) || answers(port) {
		t.Fatal("the port is still open after Close")
	}
}

func TestOpenSaysWhyNot(t *testing.T) {
	dial := serveHost(t, NewHost(func(p int) bool { return p == 17443 }), same)
	m := NewMapper()
	defer m.CloseAll()
	if _, err := m.Open(t.Context(), dial, ask("box", freePort(t))); err == nil {
		t.Fatal("opened a port with nothing behind it")
	}
	for _, p := range []int{0, -1, 65536} {
		if _, err := m.Open(t.Context(), dial, ask("box", p)); !errors.Is(err, ErrPort) {
			t.Fatalf("port %d: %v", p, err)
		}
	}
	if len(m.List()) != 0 {
		t.Fatal("a failed open left a port behind")
	}
	h := NewHost(func(p int) bool { return p == 17443 })
	for port, want := range map[int]error{17443: ErrRefused, 0: ErrPort, 70000: ErrPort, freePort(t): ErrNothing} {
		if _, err := h.Dial(t.Context(), From{Device: "peer"}, port); !errors.Is(err, want) {
			t.Fatalf("port %d: %v, want %v", port, err, want)
		}
	}
	if h.total != 0 || len(h.from) != 0 {
		t.Fatalf("refused calls kept places: %d %v", h.total, h.from)
	}
}

func TestLimits(t *testing.T) {
	svc := site(t, "127.0.0.1", http.NotFoundHandler())
	h := NewHost(nil)
	var held []*Stream
	for range maxPerSource {
		st, err := h.Dial(t.Context(), From{Device: "a"}, svc)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, st)
	}
	if _, err := h.Dial(t.Context(), From{Device: "a"}, svc); !errors.Is(err, ErrBusy) {
		t.Fatalf("one too many: %v", err)
	}
	other, err := h.Dial(t.Context(), From{Device: "b"}, svc)
	if err != nil {
		t.Fatalf("another device was held up: %v", err)
	}
	other.Close()
	held[0].Close()
	held[0].Close() // twice gives one place back
	st, err := h.Dial(t.Context(), From{Device: "a"}, svc)
	if err != nil {
		t.Fatalf("the freed place is not usable: %v", err)
	}
	if _, err := h.Dial(t.Context(), From{Device: "a"}, svc); !errors.Is(err, ErrBusy) {
		t.Fatalf("closing twice gave two places back: %v", err)
	}
	st.Close()
	for _, s := range held {
		s.Close()
	}

	m := NewMapper()
	defer m.CloseAll()
	dial := serveHost(t, NewHost(nil), func(int) int { return svc })
	for i := range maxMaps {
		if _, err := m.Open(t.Context(), dial, ask(fmt.Sprint("d", i), svc)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Open(t.Context(), dial, ask("last", svc)); !errors.Is(err, ErrTooMany) {
		t.Fatalf("map %d: %v", maxMaps+1, err)
	}
}

func TestIdlePortClosesAndABusyOneStays(t *testing.T) {
	svc := site(t, "127.0.0.1", http.NotFoundHandler())
	dial := serveHost(t, NewHost(nil), func(int) int { return svc })
	m := NewMapper()
	m.idle = 200 * time.Millisecond
	defer m.CloseAll()
	open := make(chan int, 8)
	m.Changed = func() { open <- len(m.List()) }
	port := freePort(t)
	pm, err := m.Open(t.Context(), dial, ask("box", port))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Open(t.Context(), dial, ask("box", port)); err != nil {
		t.Fatal(err)
	}
	// Known by the time Open returned, and only once: the phone has to keep running before its browser takes over.
	if len(open) != 1 || <-open != 1 {
		t.Fatal("Open did not tell of the new port, or told of an old one")
	}
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", pm.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * m.idle)
	if !m.Owns(pm.LocalPort) {
		t.Fatal("closed while a connection was open")
	}
	c.Close()
	eventually(t, "the idle port closes", func() bool { return !m.Owns(pm.LocalPort) })
	if n := <-open; n != 0 {
		t.Fatalf("told of %d ports after the last one closed", n)
	}
}

// The list says whether a port is in use, when it closes and why the latest connection failed.
func TestListSaysHowEachPortIsDoing(t *testing.T) {
	entered, leave := make(chan struct{}), make(chan struct{})
	svc := site(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		entered <- struct{}{}
		<-leave
	}))
	down := errors.New("这个端口没有服务在运行")
	var mu sync.Mutex
	var fail error
	set := func(err error) { mu.Lock(); defer mu.Unlock(); fail = err }
	real := serveHost(t, NewHost(nil), func(int) int { return svc })
	dial := func(ctx context.Context, d string, p int) (*websocket.Conn, error) {
		mu.Lock()
		err := fail
		mu.Unlock()
		if err != nil {
			return nil, err
		}
		return real(ctx, d, p)
	}
	m := NewMapper()
	defer m.CloseAll()
	req := protocol.OpenPortRequest{DeviceID: "box", Port: freePort(t), TaskID: "t1", HTTPS: true}
	pm, err := m.Open(t.Context(), dial, req)
	if err != nil || pm.TaskID != "t1" || !pm.HTTPS {
		t.Fatalf("map = %+v %v", pm, err)
	}
	now := func() protocol.PortMap {
		list := m.List()
		if len(list) != 1 {
			t.Fatalf("list = %+v", list)
		}
		return list[0]
	}
	left := func(p protocol.PortMap) time.Duration {
		at, err := time.Parse(time.RFC3339, p.ClosesAt)
		if err != nil {
			t.Fatalf("closes_at = %q", p.ClosesAt)
		}
		return time.Until(at)
	}
	if d := left(now()); d < defaultIdle-time.Minute || d > defaultIdle {
		t.Fatalf("closes in %v", d)
	}

	done := make(chan struct{})
	go func() { defer close(done); _, _ = fetch(pm.LocalPort, "/") }()
	<-entered
	if p := now(); p.Connected != 1 || p.ClosesAt != "" {
		t.Fatalf("while a page is open = %+v", p)
	}
	close(leave)
	<-done
	eventually(t, "nobody is connected", func() bool { return now().Connected == 0 })
	if d := left(now()); d < defaultIdle-time.Minute {
		t.Fatalf("closes in %v after the page was left", d)
	}

	// The service stopped: a visit says so in the list, and so does asking for the port again.
	for _, visit := range []func(){
		func() { _, _ = fetch(pm.LocalPort, "/") },
		func() {
			if _, err := m.Open(t.Context(), dial, req); !errors.Is(err, down) {
				t.Fatalf("open = %v", err)
			}
		},
	} {
		set(down)
		visit()
		eventually(t, "the list says why", func() bool { return now().Error == down.Error() })
		// Back again, asked for by another task; one that names none does not take the name away.
		set(nil)
		for _, task := range []string{"t2", ""} {
			req.TaskID = task
			if _, err := m.Open(t.Context(), dial, req); err != nil {
				t.Fatal(err)
			}
		}
		if p := now(); p.Error != "" || p.TaskID != "t2" || p.ID != pm.ID {
			t.Fatalf("after it came back = %+v", p)
		}
	}
	// What the network says is not for the list.
	set(unreachable{errors.New("dial tcp 100.64.0.1: refused")})
	_, _ = m.Open(t.Context(), dial, req)
	if p := now(); p.Error != cannotReach {
		t.Fatalf("error = %q", p.Error)
	}
}

// A port asked for by its number is often no page: a program that stays connected and says nothing keeps it open, and
// asking for one already open changes nothing of what it is.
func TestPortAskedForByItsNumber(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); _, _ = io.Copy(c, c) }()
		}
	}()
	db := portOf(t, ln.Addr())
	dial := serveHost(t, NewHost(nil), func(int) int { return db })
	m := NewMapper()
	m.idle = 200 * time.Millisecond
	defer m.CloseAll()
	req := protocol.OpenPortRequest{DeviceID: "box", Port: freePort(t), Manual: true}
	pm, err := m.Open(t.Context(), dial, req)
	if err != nil || !pm.Manual || pm.TaskID != "" {
		t.Fatalf("map = %+v %v", pm, err)
	}
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", pm.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	said := func(text string) {
		t.Helper()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		b := make([]byte, len(text))
		if _, err := c.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadFull(c, b); err != nil || string(b) != text {
			t.Fatalf("answer = %q %v", b, err)
		}
	}
	said("select 1")
	time.Sleep(5 * m.idle)
	if list := m.List(); len(list) != 1 || list[0].Connected != 1 || list[0].ClosesAt != "" {
		t.Fatalf("while a quiet program is connected = %+v", list)
	}
	said("select 2")

	// A task's page there gives it a name, which asking by number does not take away again.
	page := protocol.OpenPortRequest{DeviceID: "box", Port: req.Port, TaskID: "t1", HTTPS: true}
	for _, r := range []protocol.OpenPortRequest{page, req} {
		if got, err := m.Open(t.Context(), dial, r); err != nil || got.ID != pm.ID || got.TaskID != "t1" || !got.HTTPS || !got.Manual {
			t.Fatalf("asked for again = %+v %v", got, err)
		}
	}
	c.Close()
	eventually(t, "it closes once the program has left", func() bool { return !m.Owns(pm.LocalPort) })
}

// Whoever turns this off or logs out ends what is already open, on either side.
func TestCloseAllEndsLiveConnections(t *testing.T) {
	entered := make(chan struct{}, 2)
	svc := site(t, "127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		entered <- struct{}{}
		<-r.Context().Done()
	}))
	for _, side := range []string{"host", "mapper"} {
		t.Run(side, func(t *testing.T) {
			h := NewHost(nil)
			dial := serveHost(t, h, func(int) int { return svc })
			m := NewMapper()
			defer m.CloseAll()
			pm, err := m.Open(t.Context(), dial, ask("box", freePort(t)))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { _, err := fetch(pm.LocalPort, "/"); done <- err }()
			<-entered
			if side == "host" {
				h.CloseAll()
			} else {
				m.CloseAll()
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("the response ended as if it were whole")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the connection lived on")
			}
			eventually(t, "its place is free again", func() bool {
				h.mu.Lock()
				defer h.mu.Unlock()
				return h.total == 0
			})
		})
	}
}

// A login that ends while a page is being opened must not leave its port behind.
func TestCloseAllDuringOpen(t *testing.T) {
	svc := site(t, "127.0.0.1", http.NotFoundHandler())
	real := serveHost(t, NewHost(nil), func(int) int { return svc })
	m := NewMapper()
	_, err := m.Open(t.Context(), func(ctx context.Context, d string, p int) (*websocket.Conn, error) {
		m.CloseAll()
		return real(ctx, d, p)
	}, ask("box", svc))
	if !errors.Is(err, ErrClosed) || len(m.List()) != 0 {
		t.Fatalf("err %v, list %v", err, m.List())
	}
}

// The caller may finish sending first and still gets the whole answer; one that never finishes is let go.
func TestHalfClosed(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				b, _ := io.ReadAll(c) // answers only after the caller is done
				if len(b) > 0 {
					_, _ = c.Write([]byte("got " + strings.ToUpper(string(b))))
				}
				c.(*net.TCPConn).CloseWrite()
			}()
		}
	}()
	h := NewHost(nil)
	h.timing.halfClosed = 300 * time.Millisecond
	dial := serveHost(t, h, func(int) int { return portOf(t, ln.Addr()) })
	m := NewMapper()
	m.timing.halfClosed = 300 * time.Millisecond
	defer m.CloseAll()
	pm, err := m.Open(t.Context(), dial, ask("box", freePort(t)))
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", pm.LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte("hi"))
	_ = c.(*net.TCPConn).CloseWrite()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if b, err := io.ReadAll(c); err != nil || string(b) != "got HI" {
		t.Fatalf("answer = %q %v", b, err)
	}
	eventually(t, "the finished stream is gone", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.total == 0
	})
}

func TestQuietStreamIsPinged(t *testing.T) {
	svc := site(t, "127.0.0.1", http.NotFoundHandler())
	h := NewHost(nil)
	h.timing.ping = 20 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st, err := h.Dial(r.Context(), From{Device: "peer"}, svc)
		if err != nil {
			t.Error(err)
			return
		}
		st.Serve(w, r)
	}))
	defer func() { h.CloseAll(); srv.Close() }()
	pinged := make(chan struct{}, 100)
	ws, _, err := websocket.Dial(t.Context(), srv.URL, &websocket.DialOptions{OnPingReceived: func(context.Context, []byte) bool {
		pinged <- struct{}{}
		return true
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	go func() { _, _, _ = ws.Read(t.Context()) }()
	for range 3 {
		select {
		case <-pinged:
		case <-time.After(5 * time.Second):
			t.Fatal("no ping on a quiet stream")
		}
	}
}

type answer struct {
	code int
	body string
}

func (a answer) RoundTrip(r *http.Request) (*http.Response, error) {
	if a.code == 0 {
		return nil, errors.New("no route")
	}
	return &http.Response{StatusCode: a.code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(a.body)), Request: r}, nil
}

func TestDialViaExplains(t *testing.T) {
	for _, c := range []struct {
		a    answer
		want string
	}{
		{answer{}, "连不上这台设备"},
		{answer{404, "404 page not found"}, "版本太旧"},
		{answer{403, `{"error":"这台设备不允许"}`}, "这台设备不允许"},
		{answer{403, "forbidden"}, "403"},
	} {
		_, err := DialVia(c.a)(t.Context(), "box", 3000)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.a, err, c.want)
		}
	}
}
