package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

var (
	errNoEntry = &ServiceError{http.StatusInternalServerError, "这台设备没有打开模型供应商的本机入口"}
	// errNoDial is what the entry's client answers while no session gives it a way to other devices.
	errNoDial = errors.New("没有登录")
)

// Entry is the loopback listener this device's Claude Code sends model requests to for a provider it reaches through
// another device (decision 0107). A task's token stands in for the key, and every request resolves the route again.
type Entry struct {
	svc    *Service
	ln     net.Listener
	srv    *http.Server
	url    string
	client *http.Client

	mu     sync.Mutex
	tokens map[string]relayToken
}

// relayToken is what one token is good for: the model requests of one task, to one provider.
type relayToken struct {
	taskID, providerID string
}

// OpenEntry starts the loopback entry on a random port; it stays up whatever the login state.
func (s *Service) OpenEntry() (*Entry, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen on loopback for the provider entry: %w", err)
	}
	e := &Entry{svc: s, ln: ln, url: "http://" + ln.Addr().String(), tokens: map[string]relayToken{}}
	e.client = &http.Client{Transport: e}
	e.srv = &http.Server{Handler: e, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := e.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("模型供应商的本机入口已停止：%v", err)
		}
	}()
	s.mu.Lock()
	s.entry = e
	s.mu.Unlock()
	return e, nil
}

// URL is where a task's Claude Code sends its model requests.
func (e *Entry) URL() string { return e.url }

func (e *Entry) Close() error {
	e.mu.Lock()
	e.tokens = map[string]relayToken{}
	e.mu.Unlock()
	return e.srv.Close()
}

// forTask issues a task its token and the environment that points Claude Code at the entry.
func (e *Entry) forTask(taskID, providerID string) ([]string, func()) {
	tok := randHex(32)
	e.mu.Lock()
	e.tokens[tok] = relayToken{taskID: taskID, providerID: providerID}
	e.mu.Unlock()
	return []string{"ANTHROPIC_BASE_URL=" + e.url, "ANTHROPIC_API_KEY=" + tok}, func() {
		e.mu.Lock()
		delete(e.tokens, tok)
		e.mu.Unlock()
	}
}

// RoundTrip reaches the forwarding device with whatever the current session provides.
func (e *Entry) RoundTrip(r *http.Request) (*http.Response, error) {
	if e.svc.Dial == nil {
		return nil, errNoDial
	}
	rt := e.svc.Dial()
	if rt == nil {
		return nil, errNoDial
	}
	return rt.RoundTrip(r)
}

// bearer is the key Claude Code sent, in either header it uses.
func bearer(r *http.Request) string {
	if k := r.Header.Get("x-api-key"); k != "" {
		return k
	}
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func (e *Entry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !relayPath(r.URL.Path) {
		anthropicReply(w, http.StatusNotFound, "not_found_error", "没有这个接口")
		return
	}
	e.mu.Lock()
	t, ok := e.tokens[bearer(r)]
	e.mu.Unlock()
	if !ok {
		anthropicReply(w, http.StatusUnauthorized, "authentication_error", "令牌无效，请重新发送这条消息")
		return
	}
	l, err := e.svc.Launch(r.Context(), "", t.providerID)
	stop := ""
	switch {
	case err == nil && l.Mode == protocol.RouteVia:
		stop = e.forward(w, r, l, t)
	case l.Mode == protocol.RouteDirect:
		// Next message starts the process again, on the route there is now, once it has what it needs.
		stop = "这台设备已改为本机直连，请重新发送"
		anthropicReply(w, http.StatusConflict, "invalid_request_error", stop)
	case err != nil:
		// The provider is gone, switched off or out of reach for good: the process cannot be answered any more, so it ends.
		// rift-server or the key file being out of reach says nothing about the route, so there the process stays.
		var se *ServiceError
		if errors.As(err, &se) {
			stop = se.Msg
			anthropicReply(w, se.Status, "invalid_request_error", stop)
		} else {
			log.Printf("providers: relay route of %s refused: %v", t.providerID, err)
			anthropicReply(w, http.StatusBadGateway, "api_error", "暂时连不上服务端，请稍后再试")
		}
	}
	if stop != "" && e.svc.EndTask != nil {
		e.svc.EndTask(t.taskID, stop)
	}
}

// forward sends the request to the forwarding device's relay and streams the answer back; it returns why the task's
// process has to end, or "" when the task can go on.
func (e *Entry) forward(w http.ResponseWriter, r *http.Request, l Launch, t relayToken) string {
	target := fmt.Sprintf("https://%s:%d/v1/provider-relay/%s%s", l.ViaDeviceID, protocol.Port, url.PathEscape(t.providerID), r.URL.Path)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, http.MaxBytesReader(w, r.Body, maxRelayBody))
	if err != nil {
		anthropicReply(w, http.StatusBadGateway, "api_error", "这台设备没法把这个请求转出去")
		return ""
	}
	req.ContentLength = r.ContentLength
	for k, v := range r.Header {
		if relayRequestHeader(k) {
			req.Header[k] = v
		}
	}
	resp, err := e.client.Do(req)
	if err != nil {
		var tooBig *http.MaxBytesError
		switch {
		case errors.As(err, &tooBig):
			anthropicReply(w, http.StatusRequestEntityTooLarge, "request_too_large", "请求太大，最多 32 MB")
		case errors.Is(err, errNoDial):
			anthropicReply(w, http.StatusServiceUnavailable, "invalid_request_error", ErrNotLoggedIn.Error())
			return ErrNotLoggedIn.Error()
		default:
			log.Printf("providers: relay to %s failed: %v", l.ViaDeviceID, err)
			anthropicReply(w, statusOverloaded, "overloaded_error",
				fmt.Sprintf("转发设备 %s 不在线；可以在设置里把这台改成本机直连", e.name(l.ViaDeviceID)))
		}
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		e.peerTrouble(w, resp, e.name(l.ViaDeviceID))
		return ""
	}
	for k, v := range resp.Header {
		if relayResponseHeader(k) {
			w.Header()[k] = v
		}
	}
	w.WriteHeader(resp.StatusCode)
	stream(w, resp.Body)
	return ""
}

// statusOverloaded is Anthropic's own status for a server that cannot take the request right now.
const statusOverloaded = 529

func (e *Entry) name(deviceID string) string {
	if e.svc.DeviceName != nil {
		if n := e.svc.DeviceName(deviceID); n != "" {
			return n
		}
	}
	return deviceID
}

// peerTrouble turns the forwarding device's own refusal into Anthropic's error shape, keeping its words.
func (e *Entry) peerTrouble(w http.ResponseWriter, resp *http.Response, device string) {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var ours protocol.ErrorResponse
	if json.Unmarshal(body, &ours) == nil && ours.Error != "" {
		anthropicReply(w, resp.StatusCode, "invalid_request_error", ours.Error)
		return
	}
	if resp.StatusCode == http.StatusNotFound {
		// Its riftd has no relay route: a version from before relaying.
		anthropicReply(w, http.StatusBadGateway, "api_error", device+" 上的 Rift 版本太旧，请先更新")
		return
	}
	anthropicReply(w, http.StatusBadGateway, "api_error", fmt.Sprintf("转发设备 %s 返回了错误（%d）", device, resp.StatusCode))
}

func anthropicReply(w http.ResponseWriter, status int, typ, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": msg}})
}
