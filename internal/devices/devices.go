// Package devices keeps the local directory of reachable Rift devices and forwards requests to them.
package devices

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	// selfName is what rift-server calls this device, while its list has it; /v1/info reports it over --name (decision 0109).
	selfName string
}

func NewDirectory(now func() time.Time) *Directory {
	if now == nil {
		now = time.Now
	}
	return &Directory{now: now, m: map[string]protocol.Device{}}
}

func (d *Directory) stamp() string { return d.now().UTC().Format(time.RFC3339) }

// Meta is what rift-server and peerlink say about a device: its kind, ownership, active connection path and how long
// the latest handshake over it took.
type Meta struct {
	Kind      string
	OwnerID   string
	OwnerName string
	Mine      bool
	Path      protocol.ConnectionPath
	RTTMS     int
	// DirectAddr is the device's address in use, as ip:port; it means something only while Path is direct (decision 0121).
	DirectAddr string
}

// Online records a successful handshake.
func (d *Directory) Online(info protocol.Info, m Meta) {
	d.mu.Lock()
	defer d.mu.Unlock()
	since := d.stamp()
	// A path goes on from when it started, not from the latest handshake that found it.
	if old, ok := d.m[info.DeviceID]; ok && old.Path == m.Path && old.PathSince != "" {
		since = old.PathSince
	}
	if m.Path != protocol.PathDirect {
		m.DirectAddr = ""
	}
	dev := protocol.Device{Info: info, Online: true, LastSeen: d.stamp(), Kind: m.Kind, OwnerID: m.OwnerID, OwnerName: m.OwnerName, Mine: m.Mine,
		Path: m.Path, PathSince: since, RTTMs: m.RTTMS, DirectAddr: m.DirectAddr}
	dev.Error = protocol.OwnProtocols().Mismatch(info.Protocols())
	d.m[info.DeviceID] = dev
}

// Offline keeps what we knew about the device under the name rift-server lists it by now; fallback fills in a device never seen online.
func (d *Directory) Offline(fallback protocol.Info, m Meta, reason string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dev, ok := d.m[fallback.DeviceID]
	if !ok {
		dev.Info = fallback
	}
	if fallback.Name != "" {
		dev.Info.Name = fallback.Name
	}
	dev.Kind, dev.OwnerID, dev.OwnerName, dev.Mine = m.Kind, m.OwnerID, m.OwnerName, m.Mine
	dev.Online = false
	dev.Path, dev.PathSince, dev.RTTMs, dev.DirectAddr = "", "", 0, ""
	dev.Error = reason
	d.m[fallback.DeviceID] = dev
}

// Rename shows a name rift-server has just accepted; the next refresh reads the same name back (decision 0109).
func (d *Directory) Rename(id, name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if dev, ok := d.m[id]; ok && name != "" {
		dev.Info.Name = name
		d.m[id] = dev
	}
}

// SetSelfName records what rift-server calls this device; empty once its list no longer has it.
func (d *Directory) SetSelfName(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.selfName = name
}

// SelfName is this device's name on rift-server, or empty when it is not logged in or not listed there.
func (d *Directory) SelfName() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.selfName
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
	case path == "/v1/info", path == "/v1/events", path == "/v1/commands", path == "/v1/folders":
		return method == http.MethodGet
	case path == "/v1/workdirs":
		// Adding and removing a project; the peer lets only its owner through (decisions 0105, 0111).
		return method == http.MethodGet || method == http.MethodPost || method == http.MethodDelete
	case path == "/v1/project-repos":
		// Making a project group there and downloading into it; the peer lets only its owner through (decision 0138).
		return method == http.MethodPost || method == http.MethodDelete
	case path == "/v1/worktree-options", path == "/v1/worktree-branches":
		// What the new-task page offers for a project there (decision 0122).
		return method == http.MethodGet
	case path == "/v1/chat-root", path == "/v1/worktree-root", path == "/v1/device-settings":
		// Looking after that device from here; the peer lets only its owner through (decision 0111).
		return method == http.MethodGet || method == http.MethodPut
	case path == "/v1/providers":
		// Adding one there too; the peer takes that from its account's own computers and servers only (decision 0199).
		return method == http.MethodGet || method == http.MethodPost
	case path == "/v1/capabilities":
		// What that device has; the peer lets only its owner through (decision 0208).
		return method == http.MethodGet
	case path == "/v1/project-rules":
		// The rules of its project groups; the peer lets only its owner through (decision 0283).
		return method == http.MethodGet || method == http.MethodPut
	case path == "/v1/project-marks":
		// What the user set for projects on all devices; the peer lets only its owner through (decision 0272).
		return method == http.MethodGet || method == http.MethodPut
	case path == "/v1/categories":
		// Whose bosses there are there; the peer lets only its owner through (decision 0204).
		return method == http.MethodGet || method == http.MethodPost
	case strings.HasPrefix(path, "/v1/categories/"):
		id, what, _ := strings.Cut(strings.TrimPrefix(path, "/v1/categories/"), "/")
		if what == "" {
			return id != "" && method == http.MethodPut
		}
		if what == "cleanup" {
			// What its tasks are done with, to clean up (decision 0222).
			return id != "" && (method == http.MethodGet || method == http.MethodPost)
		}
		if part := strings.Split(what, "/"); len(part) == 3 && part[0] == "cleanup" && part[2] == "restore" {
			return id != "" && part[1] != "" && method == http.MethodPost
		}
		return id != "" && method == http.MethodPost && (what == "undo" || what == "boss" || what == "chats" || what == "queue")
	case path == "/v1/todos":
		// The board there; the peer lets only its owner through (decision 0206).
		return method == http.MethodGet || method == http.MethodPost
	case strings.HasPrefix(path, "/v1/todos/"):
		id, what, _ := strings.Cut(strings.TrimPrefix(path, "/v1/todos/"), "/")
		switch what {
		case "":
			return id != "" && (method == http.MethodPatch || method == http.MethodDelete)
		case "talk":
			return id != "" && (method == http.MethodGet || method == http.MethodPost)
		}
		return id != "" && (what == "back" || what == "start" || what == "queue" || what == "hand") && method == http.MethodPost
	case path == "/v1/works":
		// What belongs together there; the peer lets only its owner through (decision 0296).
		return method == http.MethodGet
	case strings.HasPrefix(path, "/v1/works/"):
		id, what, _ := strings.Cut(strings.TrimPrefix(path, "/v1/works/"), "/")
		if what == "" {
			return id != "" && (method == http.MethodGet || method == http.MethodPatch)
		}
		return id != "" && method == http.MethodPost && (what == "end" || what == "archive")
	case path == "/v1/env-vars":
		// Only the read: values are typed in on the device that keeps them (decision 0180).
		return method == http.MethodGet
	case path == "/v1/memory-scopes", path == "/v1/memory-plan":
		// Only the read: which devices share memories is settled on one of them.
		return method == http.MethodGet
	case path == "/v1/memories", path == "/v1/legacy-memories":
		return method == http.MethodGet || method == http.MethodPost
	case strings.HasPrefix(path, "/v1/memories/"):
		// One memory: deleting it, its old versions, and going back to one.
		switch id, what, _ := strings.Cut(strings.TrimPrefix(path, "/v1/memories/"), "/"); {
		case id == "":
			return false
		case what == "":
			return method == http.MethodDelete
		case what == "versions":
			return method == http.MethodGet
		default:
			return method == http.MethodPost && (what == "restore" || what == "keep" || what == "undo")
		}
	case path == "/v1/proxy-test":
		// Trying the proxy of an agent's account there; the peer lets only its owner through (decision 0202).
		return method == http.MethodPost
	case path == "/v1/providers/test", path == "/v1/providers/models":
		// A probe with the key kept there, or one typed in here (decisions 0110, 0199).
		return method == http.MethodPost
	case strings.HasPrefix(path, "/v1/providers/"):
		// A saved provider's settings, deleting it, and how one device reaches it (decision 0110).
		id, route := strings.CutSuffix(strings.TrimPrefix(path, "/v1/providers/"), "/route")
		if strings.Contains(id, "/") {
			return false
		}
		return route && method == http.MethodPut || !route && (method == http.MethodPut || method == http.MethodDelete)
	case path == "/v1/attachments":
		return method == http.MethodPost
	case path == "/v1/extensions", path == "/v1/extensions/scan":
		return method == http.MethodGet
	case path == "/v1/extensions/import", path == "/v1/extensions/import-from-device":
		return method == http.MethodPost
	case path == "/v1/read-dirs":
		return method == http.MethodGet || method == http.MethodDelete
	case path == "/v1/device-settings":
		return method == http.MethodGet || method == http.MethodPut
	case strings.HasPrefix(path, "/v1/extensions/") && !strings.Contains(strings.TrimPrefix(path, "/v1/extensions/"), "/"):
		// Never .../export: a copy carries MCP secrets and goes device to device only.
		return method == http.MethodPatch || method == http.MethodDelete
	case path == "/v1/port-grants":
		// Which pages are open to whom; the peer lets only its owner change it, and shows others their own (decision 0169).
		return method == http.MethodGet || method == http.MethodPut
	case strings.HasPrefix(path, "/v1/port-grants/"):
		return method == http.MethodDelete
	case path == "/v1/update":
		// Keeping that device up to date from here; the peer lets only its owner through.
		return method == http.MethodGet
	case path == "/v1/update/check", path == "/v1/update/install":
		return method == http.MethodPost
	case path == "/v1/projects":
		return method == http.MethodGet || method == http.MethodPut
	case path == "/v1/agent-env":
		return method == http.MethodGet || method == http.MethodPut
	case path == "/v1/agent-env/test":
		return method == http.MethodPost
	case path == "/v1/tasks":
		return method == http.MethodGet || method == http.MethodPost
	case strings.HasPrefix(path, "/v1/agents/") && strings.HasSuffix(path, "/install"):
		// The peer lets only its owner through (decision 0099).
		return method == http.MethodGet || method == http.MethodPost
	case strings.HasPrefix(path, "/v1/agents/") && strings.HasSuffix(path, "/login"):
		return method == http.MethodGet
	case strings.HasPrefix(path, "/v1/tasks/"):
		// DELETE withdraws a queued message (decision 0037) or deletes a task (decision 0129).
		return method == http.MethodGet || method == http.MethodPost || method == http.MethodPut || method == http.MethodDelete
	}
	return false
}

// Delegate records on rift-server that execDeviceID may run agents on agentDeviceID for this device's user.
type Delegate func(ctx context.Context, execDeviceID, agentDeviceID string) error

// maxCreateBody bounds how much of a forwarded task creation the proxy reads to find its agent device.
const maxCreateBody = 1 << 20

// Proxy serves /v1/devices/{id}/{rest...} by forwarding to that device's riftd over rt (mutual TLS 1.3).
// A new task on someone else's device whose agent runs elsewhere first gets this user's delegation (decision 0072).
func Proxy(dir *Directory, rt http.RoundTripper, delegate Delegate) http.Handler {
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
			if !dev.Mine && r.Method == http.MethodPost && r.PathValue("rest") == "v1/tasks" && !delegateCreate(w, r, id, delegate) {
				return
			}
			rp.ServeHTTP(w, r)
		}
	})
}

// delegateCreate reads the creation request, records the delegation it needs and puts the body back; false means it replied.
func delegateCreate(w http.ResponseWriter, r *http.Request, execID string, delegate Delegate) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxCreateBody+1))
	if err != nil || len(body) > maxCreateBody {
		writeError(w, http.StatusBadRequest, "请求太大或读取失败")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var req protocol.CreateTaskRequest
	if json.Unmarshal(body, &req) != nil {
		return true
	}
	agentID := strings.TrimSpace(req.AgentDeviceID)
	if agentID == "" || agentID == execID {
		return true
	}
	if delegate == nil {
		writeError(w, http.StatusForbidden, "这台设备不能授权别人的设备使用你的 Agent")
		return false
	}
	if err := delegate(r.Context(), execID, agentID); err != nil {
		writeError(w, http.StatusForbidden, "没能授权这台设备使用你选的 Agent 设备："+err.Error())
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: msg})
}
