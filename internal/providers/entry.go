package providers

import (
	"bytes"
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

	"rift/internal/netproxy"
	"rift/internal/protocol"
)

var (
	errNoEntry = &ServiceError{http.StatusInternalServerError, "这台设备没有打开模型供应商的本机入口"}
	// errNoDial is what the entry's client answers while no session gives it a way to other devices.
	errNoDial = errors.New("没有登录")
)

// Entry is the loopback listener every provider task's Claude Code sends its model requests to (decisions 0107, 0137):
// the agent knows models only. A task's token stands in for the key; which provider a request goes to, and how this
// device reaches it, is settled per request.
type Entry struct {
	svc    *Service
	ln     net.Listener
	srv    *http.Server
	url    string
	client *http.Client

	mu     sync.Mutex
	tokens map[string]*taskRoute
}

// taskRoute is what one token is good for: the model requests of one task.
type taskRoute struct {
	taskID string
	// direct sends to providers this device reaches itself, through the proxies of the task's environment.
	direct *http.Client

	mu sync.Mutex
	// current serves the models nobody picked, such as the small one Claude Code uses on its own.
	current string
	// picked is the provider each model of this task was picked from.
	picked map[string]string
	// model is the one picked last, as requests name it.
	model string
}

// Switch makes model of provider providerID the task's; requests still under way with an earlier model keep its provider.
func (t *taskRoute) Switch(providerID, model string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.current, t.model = providerID, requested(model)
	if model != "" {
		t.picked[model] = providerID
	}
}

// mixed says whether the task has had models of more than one provider.
func (t *taskRoute) mixed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range t.picked {
		if id != t.current {
			return true
		}
	}
	return false
}

// maxTrouble bounds how much of an error answer is read.
const maxTrouble = 64 << 10

// requested is model as Claude Code's requests name it: [1m] only tells Claude Code how much context there is.
func requested(model string) string { return strings.TrimSuffix(model, "[1m]") }

// standIn is the task's model when body asks for one nobody picked.
func (t *taskRoute) standIn(body []byte) (string, bool) {
	var q struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &q) != nil || q.Model == "" {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for m := range t.picked {
		if requested(m) == requested(q.Model) {
			return "", false
		}
	}
	return t.model, t.model != ""
}

// lacksModel says whether a refusal with this status is about the model asked for; providers word and number it as they like.
func lacksModel(status int, said []byte) bool {
	switch status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusServiceUnavailable:
		low := bytes.ToLower(said)
		return bytes.Contains(low, []byte("model")) || bytes.Contains(low, []byte("模型"))
	}
	return false
}

// trouble reads the start of an error answer and leaves it to be read again.
func trouble(resp *http.Response) []byte {
	said, _ := io.ReadAll(io.LimitReader(resp.Body, maxTrouble))
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(said))
	return said
}

func withModel(body []byte, model string) ([]byte, error) {
	var q map[string]json.RawMessage
	if err := json.Unmarshal(body, &q); err != nil {
		return nil, err
	}
	name, err := json.Marshal(model)
	if err != nil {
		return nil, err
	}
	q["model"] = name
	return json.Marshal(q)
}

// ask sends body with send. A provider that lacks the small model Claude Code chose by itself gets the request again with
// the task's model (decision 0193). Claude Code leaves out what an earlier model thought once the model is another one, and
// some providers refuse a turn that began with thinking and goes on without: such a request goes again with thinking
// off. The next turn starts afresh.
// All of that is about Claude Code; a request in another protocol goes once, as it is.
func (t *taskRoute) ask(path string, body []byte, send func([]byte) (*http.Response, error)) (*http.Response, error) {
	resp, err := send(body)
	if how, _ := spokenAt(path); how != protocol.ProtocolAnthropic {
		return resp, err
	}
	if err == nil && resp.StatusCode >= 400 {
		if model, ok := t.standIn(body); ok && lacksModel(resp.StatusCode, trouble(resp)) {
			if other, merr := withModel(body, model); merr == nil {
				body = other
				resp, err = send(body)
			}
		}
	}
	if err != nil || resp.StatusCode != http.StatusBadRequest || !t.mixed() {
		return resp, err
	}
	if !bytes.Contains(bytes.ToLower(trouble(resp)), []byte("thinking")) {
		return resp, nil
	}
	plain, ok := withoutThinking(body)
	if !ok {
		return resp, nil
	}
	return send(plain)
}

// withoutThinking is a Messages request with thinking off; false when it asks for none.
func withoutThinking(body []byte) ([]byte, bool) {
	var q map[string]json.RawMessage
	var th struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(body, &q) != nil || json.Unmarshal(q["thinking"], &th) != nil || th.Type == "disabled" {
		return nil, false
	}
	q["thinking"] = json.RawMessage(`{"type":"disabled"}`)
	// Its edits are about thinking blocks, which providers take only with thinking on.
	delete(q, "context_management")
	b, err := json.Marshal(q)
	return b, err == nil
}

func (t *taskRoute) providerOf(model string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if id := t.picked[model]; id != "" {
		return id
	}
	return t.current
}

// OpenEntry starts the loopback entry on a random port; it stays up whatever the login state.
func (s *Service) OpenEntry() (*Entry, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen on loopback for the provider entry: %w", err)
	}
	e := &Entry{svc: s, ln: ln, url: "http://" + ln.Addr().String(), tokens: map[string]*taskRoute{}}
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
	e.tokens = map[string]*taskRoute{}
	e.mu.Unlock()
	return e.srv.Close()
}

// forTask issues a task its token and the environment that points Claude Code at the entry; base is the environment
// the task's agent starts with.
func (e *Entry) forTask(taskID, providerID string, base []string) ([]string, *taskRoute, func()) {
	tok := randHex(32)
	client, bypass := proxied(e.svc.prober().client, base)
	t := &taskRoute{taskID: taskID, direct: client, current: providerID, picked: map[string]string{}}
	e.mu.Lock()
	e.tokens[tok] = t
	e.mu.Unlock()
	return append([]string{"ANTHROPIC_BASE_URL=" + e.url, "ANTHROPIC_API_KEY=" + tok}, bypass...), t, func() {
		e.mu.Lock()
		delete(e.tokens, tok)
		e.mu.Unlock()
		if len(bypass) > 0 {
			client.CloseIdleConnections()
		}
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
	how, known := spokenAt(r.URL.Path)
	if r.Method != http.MethodPost || !known {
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
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRelayBody))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			anthropicReply(w, http.StatusRequestEntityTooLarge, "request_too_large", errTooBig.Msg)
		}
		return
	}
	var asked struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(body, &asked)
	providerID := t.providerOf(asked.Model)
	l, err := e.svc.reach(r.Context(), providerID)
	stop := ""
	if err == nil && e.svc.MayAsk != nil {
		// Before anything goes out: which models a task may use can change while its process runs (decision 0268).
		if no := e.svc.MayAsk(t.taskID, l.Provider.ID, protocol.HostOf(l.Provider.BaseURL)); no != nil {
			why := no.Error() + "，已经停下，没有再发给它"
			anthropicReply(w, http.StatusForbidden, "permission_error", why)
			if e.svc.EndTask != nil {
				e.svc.EndTask(t.taskID, why)
			}
			return
		}
	}
	if err == nil {
		// Another model of the task may still be answered, so its process goes on.
		if no := speaks(l.Provider, how); no != nil {
			anthropicReply(w, http.StatusBadRequest, "invalid_request_error", no.Error())
			return
		}
	}
	switch {
	case err == nil && l.Mode == protocol.RouteVia:
		if e.svc.MayRelay != nil {
			if no := e.svc.MayRelay(t.taskID, l.ViaDeviceID); no != nil {
				stop = no.Error()
				anthropicReply(w, http.StatusForbidden, "permission_error", stop)
				break
			}
		}
		stop = e.forward(w, r, l, t, body)
	case err == nil:
		e.send(w, r, l, t, body)
	default:
		// The provider is gone, switched off or out of reach for good: the process cannot be answered any more, so it ends.
		// rift-server or the key file being out of reach says nothing about the route, so there the process stays.
		var se *ServiceError
		if errors.As(err, &se) {
			stop = se.Msg
			anthropicReply(w, se.Status, "invalid_request_error", stop)
		} else {
			log.Printf("providers: route of %s refused: %v", providerID, err)
			anthropicReply(w, http.StatusBadGateway, "api_error", "暂时连不上服务端，请稍后再试")
		}
	}
	if stop != "" && e.svc.EndTask != nil {
		e.svc.EndTask(t.taskID, stop)
	}
}

// forward sends the request to the forwarding device's relay and streams the answer back; it returns why the task's
// process has to end, or "" when the task can go on.
func (e *Entry) forward(w http.ResponseWriter, r *http.Request, l Launch, t *taskRoute, body []byte) string {
	target := fmt.Sprintf("https://%s:%d/v1/provider-relay/%s%s", l.ViaDeviceID, protocol.Port, url.PathEscape(l.Provider.ID), r.URL.Path)
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	resp, err := t.ask(r.URL.Path, body, func(body []byte) (*http.Response, error) {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, v := range r.Header {
			if relayRequestHeader(k) {
				req.Header[k] = v
			}
		}
		return e.client.Do(req)
	})
	if err != nil {
		switch {
		case errors.Is(err, errNoDial):
			anthropicReply(w, http.StatusServiceUnavailable, "invalid_request_error", ErrNotLoggedIn.Error())
			return ErrNotLoggedIn.Error()
		default:
			log.Printf("providers: relay to %s failed: %v", l.ViaDeviceID, err)
			why := "转发设备 " + e.name(l.ViaDeviceID) + " 不在线"
			if l.Provider.Sharing.PerDevice() {
				why += "；可以在设置里把这台改成本机直连"
			}
			anthropicReply(w, statusOverloaded, "overloaded_error", why)
		}
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		e.peerTrouble(w, resp, e.name(l.ViaDeviceID))
		return ""
	}
	answer(w, resp)
	return ""
}

// send answers from a provider this device reaches itself, with its key in place of the task's token.
func (e *Entry) send(w http.ResponseWriter, r *http.Request, l Launch, t *taskRoute, body []byte) {
	client := e.svc.clientFor(l.Provider.ID, func() *http.Client { return t.direct })
	resp, err := t.ask(r.URL.Path, body, func(body []byte) (*http.Response, error) {
		return toProvider(r, client, l.Provider, l.key, r.URL.Path, bytes.NewReader(body), int64(len(body)))
	})
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("providers: request to %s failed: %v", l.Provider.ID, err)
		}
		anthropicReply(w, http.StatusBadGateway, "api_error", unreached(l.Provider.Name, err))
		return
	}
	defer resp.Body.Close()
	answer(w, resp)
}

// unreached says why the provider called name was not reached: the proxy on the way there, or the provider itself.
func unreached(name string, err error) string {
	if why := netproxy.Explain(err); why != "" {
		return "没连上模型供应商「" + name + "」：" + why
	}
	return "这台设备连不上模型供应商「" + name + "」"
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

// peerTrouble passes on what the provider said through the forwarding device, and turns that device's own refusal into
// Anthropic's error shape, keeping its words.
func (e *Entry) peerTrouble(w http.ResponseWriter, resp *http.Response, device string) {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxTrouble))
	var theirs struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &theirs) == nil && theirs.Error.Message != "" {
		resp.Body = io.NopCloser(bytes.NewReader(body))
		answer(w, resp)
		return
	}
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
