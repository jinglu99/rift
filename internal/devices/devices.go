// Package devices keeps the local directory of reachable Rift devices and forwards requests to them.
package devices

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"slices"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

type Directory struct {
	now func() time.Time

	mu sync.Mutex
	m  map[string]protocol.Device
}

func NewDirectory(now func() time.Time) *Directory {
	if now == nil {
		now = time.Now
	}
	return &Directory{now: now, m: map[string]protocol.Device{}}
}

func (d *Directory) stamp() string { return d.now().UTC().Format(time.RFC3339) }

// Meta is what rift-server says about a device: its kind and whose it is.
type Meta struct {
	Kind      string
	OwnerName string
	Mine      bool
}

// Online records a successful handshake.
func (d *Directory) Online(info protocol.Info, m Meta) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dev := protocol.Device{Info: info, Online: true, LastSeen: d.stamp(), Kind: m.Kind, OwnerName: m.OwnerName, Mine: m.Mine}
	if info.Protocol != protocol.Version {
		dev.Error = "这台设备的 riftd 版本不兼容，请把两边都升级到最新版本"
	}
	d.m[info.DeviceID] = dev
}

// Offline keeps what we knew about the device; fallback fills in a device never seen online.
func (d *Directory) Offline(fallback protocol.Info, m Meta, reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dev, ok := d.m[fallback.DeviceID]
	if !ok {
		dev.Info = fallback
	}
	dev.Kind, dev.OwnerName, dev.Mine = m.Kind, m.OwnerName, m.Mine
	dev.Online = false
	dev.Error = reason
	d.m[fallback.DeviceID] = dev
}

// Retain drops devices that are no longer ours to use.
func (d *Directory) Retain(ids map[string]bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for id := range d.m {
		if !ids[id] {
			delete(d.m, id)
		}
	}
}

func (d *Directory) Get(id string) (protocol.Device, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dev, ok := d.m[id]
	return dev, ok
}

func (d *Directory) List() []protocol.Device {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]protocol.Device, 0, len(d.m))
	for _, dev := range d.m {
		out = append(out, dev)
	}
	slices.SortFunc(out, func(a, b protocol.Device) int {
		return strings.Compare(a.Info.Name+a.Info.DeviceID, b.Info.Name+b.Info.DeviceID)
	})
	return out
}

// Dialer reaches riftd on another device over the tailnet, carrying this device's identity token.
type Dialer struct {
	Dial  func(ctx context.Context, nodeID string, port int) (net.Conn, error)
	Token func(ctx context.Context) (string, error)
}

// tokenTransport sets the identity token on every outgoing request; the token never leaves the tailnet.
// Writes never reuse a pooled connection: after the peer riftd restarts a pooled connection is dead,
// and unlike reads, net/http will not resend a POST that failed on it.
type tokenTransport struct {
	reads, writes http.RoundTripper
	token         func(ctx context.Context) (string, error)
}

func (t tokenTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	tok, err := t.token(r.Context())
	if err != nil {
		return nil, err
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Rift "+tok)
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return t.reads.RoundTrip(r)
	}
	return t.writes.RoundTrip(r)
}

// CloseIdleConnections drops pooled connections, which may be dead after the phone app was suspended.
func (t tokenTransport) CloseIdleConnections() {
	for _, rt := range []http.RoundTripper{t.reads, t.writes} {
		if c, ok := rt.(interface{ CloseIdleConnections() }); ok {
			c.CloseIdleConnections()
		}
	}
}

// Transport dials http://<node id>/ over the tailnet.
func (d Dialer) Transport() http.RoundTripper {
	dial := func(ctx context.Context, _, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("bad device address %q: %w", addr, err)
		}
		return d.Dial(ctx, host, protocol.Port)
	}
	reads := &http.Transport{DialContext: dial, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: 30 * time.Second}
	// Large attachment uploads over tailnet/relay may take longer than 30s before the peer finishes writing to disk.
	writes := &http.Transport{DialContext: dial, DisableKeepAlives: true, ResponseHeaderTimeout: 2 * time.Minute}
	return tokenTransport{reads: reads, writes: writes, token: d.Token}
}

// forwardable lists the remote routes the desktop may reach through this riftd; anything else is 404.
func forwardable(method, path string) bool {
	switch {
	case path == "/v1/info", path == "/v1/events", path == "/v1/workdirs", path == "/v1/commands":
		return method == http.MethodGet
	case path == "/v1/attachments":
		return method == http.MethodPost
	case path == "/v1/projects":
		return method == http.MethodGet || method == http.MethodPut
	case path == "/v1/tasks":
		return method == http.MethodGet || method == http.MethodPost
	case strings.HasPrefix(path, "/v1/tasks/"):
		return method == http.MethodGet || method == http.MethodPost || method == http.MethodPut
	}
	return false
}

// Proxy serves /v1/devices/{id}/{rest...} by forwarding to that device's riftd.
func Proxy(dir *Directory, rt http.RoundTripper) http.Handler {
	rp := &httputil.ReverseProxy{
		Transport:     rt,
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = pr.In.PathValue("id") + fmt.Sprintf(":%d", protocol.Port)
			pr.Out.URL.Path = "/" + pr.In.PathValue("rest")
			pr.Out.URL.RawPath = ""
			pr.Out.Host = pr.Out.URL.Host
			pr.Out.Header.Del("Authorization")
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			writeError(w, http.StatusBadGateway, "连不上这台设备："+err.Error())
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if !forwardable(r.Method, "/"+r.PathValue("rest")) {
			writeError(w, http.StatusNotFound, "不支持转发这个请求")
			return
		}
		dev, ok := dir.Get(id)
		switch {
		case !ok:
			writeError(w, http.StatusNotFound, "没有这台设备")
		case !dev.Online:
			writeError(w, http.StatusBadGateway, "这台设备现在离线")
		case dev.Error != "":
			writeError(w, http.StatusBadGateway, dev.Error)
		default:
			rp.ServeHTTP(w, r)
		}
	})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: msg})
}
