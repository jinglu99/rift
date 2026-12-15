// Package devices keeps the local directory of reachable Rift devices and forwards requests to them.
package devices

import (
	"encoding/json"
	"fmt"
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

// Meta is what rift-server and peerlink say about a device: its kind, ownership and active connection path.
type Meta struct {
	Kind      string
	OwnerName string
	Mine      bool
	Path      protocol.ConnectionPath
}

// Online records a successful handshake.
func (d *Directory) Online(info protocol.Info, m Meta) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dev := protocol.Device{Info: info, Online: true, LastSeen: d.stamp(), Kind: m.Kind, OwnerName: m.OwnerName, Mine: m.Mine, Path: m.Path}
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
	dev.Path = ""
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

// Proxy serves /v1/devices/{id}/{rest...} by forwarding to that device's riftd over rt (mutual TLS 1.3).
func Proxy(dir *Directory, rt http.RoundTripper) http.Handler {
	rp := &httputil.ReverseProxy{
		Transport:     rt,
		FlushInterval: -1,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "https"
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
