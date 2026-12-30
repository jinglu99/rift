package providers

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakePeer answers the way the forwarding device's relay does; each test sets how.
type fakePeer struct {
	mu     sync.Mutex
	seen   []*http.Request
	bodies []string

	// offline makes reaching it fail, as a device that is not online.
	offline bool
	// answer is a plain answer with one body.
	answer statusBody
	// stream, when set, writes an SSE answer itself.
	stream func(w io.Writer)
}

type statusBody struct {
	status int
	header map[string]string
	body   string
}

func (p *fakePeer) set(f func(*fakePeer)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(p)
}

func (p *fakePeer) transport() http.RoundTripper {
	return roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.seen = append(p.seen, r)
		p.bodies = append(p.bodies, string(body))
		offline, answer, stream := p.offline, p.answer, p.stream
		p.mu.Unlock()
		if offline {
			return nil, errors.New("dial: no route to host")
		}
		if stream != nil {
			rp, wp := io.Pipe()
			go func() { stream(wp); _ = wp.Close() }()
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: rp, Request: r}, nil
		}
		rec := httptest.NewRecorder()
		for k, v := range answer.header {
			rec.Header().Set(k, v)
		}
		if answer.body != "" {
			rec.Header().Set("Content-Type", "application/json")
		}
		rec.WriteHeader(answer.status)
		_, _ = rec.Write([]byte(answer.body))
		res := rec.Result()
		res.Request = r
		return res, nil
	})
}

func (p *fakePeer) requests() ([]*http.Request, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]*http.Request(nil), p.seen...), append([]string(nil), p.bodies...)
}

type entryRig struct {
	svc   *Service
	entry *Entry
	peer  *fakePeer
	srv   *fakeBackend
	self  string
	// ended lists each "task: reason" the entry asked to have its process ended.
	ended []string
}

// newEntryRig is dev_a, which reaches provider p_1 through its home dev_b, named "mbp".
func newEntryRig(t *testing.T) *entryRig {
	t.Helper()
	a, _, srv := twoDevices(t)
	srv.resp = protocol.ProvidersResponse{Providers: []protocol.ProviderConfig{{ID: "p_1", Kind: protocol.ProviderAnthropic, Name: "智谱",
		BaseURL: "https://api.example.com", HomeDeviceID: "dev_b", Revision: 1, Models: []protocol.ModelInfo{{ID: "glm-4"}}}}}
	r := &entryRig{svc: a, peer: &fakePeer{answer: statusBody{status: 200, body: `{"type":"message"}`}}, srv: srv, self: "dev_a"}
	a.Dial = func() http.RoundTripper { return r.peer.transport() }
	a.EndTask = func(taskID, why string) { r.ended = append(r.ended, taskID+": "+why) }
	a.DeviceName = func(deviceID string) string {
		if deviceID == "dev_b" {
			return "mbp"
		}
		return deviceID
	}
	e, err := a.OpenEntry()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	r.entry = e
	return r
}

// token is what a task's Claude Code gets for provider p_1: the loopback entry and its stand-in for the key.
func (r *entryRig) token(t *testing.T, taskID string) (env []string, release func()) {
	t.Helper()
	l, err := r.svc.Launch(context.Background(), taskID, "p_1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if l.Mode != protocol.RouteVia || l.ViaDeviceID != "dev_b" || l.Release == nil {
		t.Fatalf("launch = %+v", l)
	}
	return l.Env, l.Release
}

func envKey(env []string) (base, key string) {
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); k == "ANTHROPIC_BASE_URL" {
			base = v
		} else if k == "ANTHROPIC_API_KEY" {
			key = v
		}
	}
	return base, key
}

// post sends body to url with key, reading the answer as a client does.
func post(t *testing.T, url, key, body string, bearer bool) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	} else {
		req.Header.Set("X-Api-Key", key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(b)
}

// relayErrorBody is the error shape Claude Code reads; message pulls its text out of an answer.
type relayErrorBody struct {
	Type  string `json:"type"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func message(t *testing.T, status int, body string) string {
	t.Helper()
	var e relayErrorBody
	if err := json.Unmarshal([]byte(body), &e); err != nil || e.Type != "error" || e.Error.Message == "" {
		t.Fatalf("answer %d is not an Anthropic error: %q (%v)", status, body, err)
	}
	return e.Error.Message
}

func TestLaunchViaPointsAtTheEntry(t *testing.T) {
	r := newEntryRig(t)
	env, release := r.token(t, "t_1")
	base, key := envKey(env)
	if base != r.entry.URL() || !strings.HasPrefix(base, "http://127.0.0.1:") || len(key) < 32 || key == "sk" {
		t.Fatalf("via env = %q %q", base, key)
	}

	// Both ways of carrying the key reach the forwarding device's relay, body untouched.
	r.peer.set(func(p *fakePeer) {
		p.answer = statusBody{status: 200, header: map[string]string{"Request-Id": "req_9", "Set-Cookie": "a=b"}, body: `{"type":"message"}`}
	})
	for _, bearer := range []bool{false, true} {
		if status, h, body := post(t, base+"/v1/messages", key, `{"model":"glm-4"}`, bearer); status != 200 || body != `{"type":"message"}` || h.Get("Request-Id") != "req_9" || h.Get("Set-Cookie") != "" {
			t.Fatalf("relayed answer = %d %v %q", status, h, body)
		}
	}
	seen, bodies := r.peer.requests()
	if len(seen) != 2 || bodies[0] != `{"model":"glm-4"}` {
		t.Fatalf("forwarding device saw %d requests %q", len(seen), bodies)
	}
	if u := seen[0].URL; u.Scheme != "https" || u.Host != "dev_b:7443" || u.Path != "/v1/provider-relay/p_1/v1/messages" {
		t.Errorf("relayed to %s", u)
	}
	for _, h := range []string{seen[0].Header.Get("X-Api-Key"), seen[0].Header.Get("Authorization")} {
		if strings.Contains(h, key) {
			t.Errorf("the task's token went on to the forwarding device: %q", h)
		}
	}

	// Once the task's process is gone its token is worth nothing.
	release()
	if status, _, body := post(t, base+"/v1/messages", key, `{}`, false); status != 401 {
		t.Fatalf("released token = %d %s", status, body)
	}

	// Without a task there is nothing to issue a token for: a route check needs no secret.
	l, err := r.svc.Launch(context.Background(), "", "p_1", nil)
	if err != nil || l.Mode != protocol.RouteVia || len(l.Env) != 0 || l.Release != nil {
		t.Fatalf("route check = %+v %v", l, err)
	}
}

func TestEntryStreamsTheAnswer(t *testing.T) {
	r := newEntryRig(t)
	env, _ := r.token(t, "t_1")
	base, key := envKey(env)
	second := make(chan struct{})
	r.peer.set(func(p *fakePeer) {
		p.stream = func(w io.Writer) {
			_, _ = io.WriteString(w, "event: message_start\n")
			<-second
			_, _ = io.WriteString(w, "event: message_stop\n")
		}
	})
	req, _ := http.NewRequest(http.MethodPost, base+"/v1/messages", strings.NewReader(`{}`))
	req.Header.Set("X-Api-Key", key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := bufio.NewScanner(resp.Body)
	got := make(chan string, 4)
	go func() {
		for lines.Scan() {
			got <- lines.Text()
		}
		close(got)
	}()
	// The first line must arrive while the forwarding device still holds the second.
	select {
	case line := <-got:
		if line != "event: message_start" {
			t.Fatalf("first line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the answer waited for its last chunk")
	}
	close(second)
	select {
	case line := <-got:
		if line != "event: message_stop" {
			t.Fatalf("second line = %q", line)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second line never came")
	}
}

func TestEntryRefusesWhatItShouldNotServe(t *testing.T) {
	r := newEntryRig(t)
	env, release := r.token(t, "t_1")
	base, key := envKey(env)
	for name, req := range map[string]*http.Request{
		"no token":      httptest.NewRequest(http.MethodPost, base+"/v1/messages", strings.NewReader(`{}`)),
		"unknown token": httptest.NewRequest(http.MethodPost, base+"/v1/messages", strings.NewReader(`{}`)),
		"other path":    httptest.NewRequest(http.MethodPost, base+"/v1/models", strings.NewReader(`{}`)),
		"GET":           httptest.NewRequest(http.MethodGet, base+"/v1/messages", nil),
	} {
		req.Header.Set("X-Api-Key", "unknown")
		if name == "other path" || name == "GET" {
			req.Header.Set("X-Api-Key", key)
		}
		req.RequestURI = ""
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		want := 401
		if name == "other path" || name == "GET" {
			want = 404
		}
		if resp.StatusCode != want {
			t.Errorf("%s = %d %s, want %d", name, resp.StatusCode, b, want)
		}
	}
	// A token belongs to its task and its provider; it is not a key for anything else.
	if status, _, _ := post(t, base+"/v1/messages/count_tokens", key, `{}`, false); status != 200 {
		t.Fatalf("count_tokens with the task's token = %d", status)
	}
	release()
	if status, _, body := post(t, base+"/v1/messages", key, `{}`, false); status != 401 {
		t.Fatalf("released token = %d %s", status, body)
	}
	if seen, _ := r.peer.requests(); len(seen) != 1 {
		t.Fatalf("a refused request was forwarded: %d", len(seen))
	}
}

func TestEntryReportsTrouble(t *testing.T) {
	r := newEntryRig(t)
	env, _ := r.token(t, "t_1")
	base, key := envKey(env)
	for _, c := range []struct {
		name   string
		set    func(*fakePeer)
		status int
		want   string
	}{
		{"forwarding device offline", func(p *fakePeer) { p.offline = true }, 529, "转发设备 mbp 不在线；可以在设置里把这台改成本机直连"},
		{"no key on the forwarding device", func(p *fakePeer) {
			p.answer = statusBody{status: 409, body: `{"error":"这台设备没有这个供应商的密钥"}`}
		}, 409, "这台设备没有这个供应商的密钥"},
		{"caller refused", func(p *fakePeer) {
			p.answer = statusBody{status: 403, body: `{"error":"只有同账号的电脑和服务器能转发模型请求"}`}
		}, 403, "只有同账号的电脑和服务器能转发模型请求"},
		{"old version", func(p *fakePeer) { p.answer = statusBody{status: 404, body: "404 page not found\n"} }, 502, "mbp 上的 Rift 版本太旧，请先更新"},
		{"the provider's own refusal", func(p *fakePeer) {
			p.answer = statusBody{status: 400, body: `{"type":"error","error":{"type":"invalid_request_error","message":"model not found"}}`}
		}, 400, "model not found"},
		{"broken answer", func(p *fakePeer) { p.answer = statusBody{status: 500, body: "<html>boom</html>"} }, 502, "转发设备 mbp 返回了错误（500）"},
	} {
		r.peer.set(func(p *fakePeer) { p.offline, p.answer = false, statusBody{} })
		r.peer.set(c.set)
		status, _, body := post(t, base+"/v1/messages", key, `{}`, false)
		if status != c.status || message(t, status, body) != c.want {
			t.Errorf("%s = %d %s, want %d %q", c.name, status, body, c.status, c.want)
		}
	}
}

func TestEntryEndsTheTaskWhenTheRouteChanged(t *testing.T) {
	r := newEntryRig(t)
	env, _ := r.token(t, "t_1")
	base, key := envKey(env)
	r.peer.set(func(p *fakePeer) { p.answer = statusBody{status: 200, body: `{"type":"message"}`} })

	// Switched to direct, but this device has no key for it.
	r.srv.mu.Lock()
	r.srv.resp.Routes = []protocol.ProviderDeviceRoute{{ProviderID: "p_1", DeviceID: r.self, Mode: protocol.RouteDirect}}
	r.srv.mu.Unlock()
	status, _, body := post(t, base+"/v1/messages", key, `{}`, false)
	if status != 409 {
		t.Fatalf("route now direct = %d %s", status, body)
	}
	noKey := message(t, status, body)
	// Switched off.
	r.srv.mu.Lock()
	r.srv.resp.Routes = []protocol.ProviderDeviceRoute{{ProviderID: "p_1", DeviceID: r.self, Mode: protocol.RouteOff}}
	r.srv.mu.Unlock()
	if status, _, body := post(t, base+"/v1/messages/count_tokens", key, `{}`, false); status != 409 || message(t, status, body) != ErrOff.Error() {
		t.Fatalf("route now off = %d %s", status, body)
	}
	want := []string{"t_1: " + noKey, "t_1: " + ErrOff.Error()}
	if strings.Join(r.ended, "|") != strings.Join(want, "|") {
		t.Fatalf("ended = %v", r.ended)
	}
	// The provider gone altogether ends the task too, with the reason.
	r.srv.mu.Lock()
	r.srv.resp.Providers = nil
	r.srv.mu.Unlock()
	if status, _, body := post(t, base+"/v1/messages", key, `{}`, false); status != 404 || message(t, status, body) != ErrNotFound.Error() {
		t.Fatalf("provider gone = %d %s", status, body)
	}
	if len(r.ended) != 3 || !strings.HasPrefix(r.ended[2], "t_1: ") {
		t.Fatalf("ended = %v", r.ended)
	}
}

func TestEntryNeedsADeviceToForwardTo(t *testing.T) {
	r := newEntryRig(t)
	env, _ := r.token(t, "t_1")
	base, key := envKey(env)
	r.svc.Dial = func() http.RoundTripper { return nil }
	status, _, body := post(t, base+"/v1/messages", key, `{}`, false)
	if status != 503 || message(t, status, body) != ErrNotLoggedIn.Error() {
		t.Fatalf("logged out = %d %s", status, body)
	}
	if len(r.ended) != 1 {
		t.Fatalf("a logged-out relay left the process running: %v", r.ended)
	}
}

// The entry is for this device's own processes only.
func TestEntryListensOnLoopbackOnly(t *testing.T) {
	r := newEntryRig(t)
	host, _, err := net.SplitHostPort(strings.TrimPrefix(r.entry.URL(), "http://"))
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("entry address = %q %v", r.entry.URL(), err)
	}
}

func TestRelayTheTaskMayNotUse(t *testing.T) {
	r := newEntryRig(t)
	env, _ := r.token(t, "t_1")
	base, key := envKey(env)
	r.svc.MayRelay = func(taskID, deviceID string) error {
		if taskID == "t_1" && deviceID == "dev_b" {
			return errors.New("「工作」的事不能经 mbp 转发")
		}
		return nil
	}
	status, _, body := post(t, base+"/v1/messages", key, `{"model":"glm-4"}`, false)
	if status != http.StatusForbidden || !strings.Contains(message(t, status, body), "不能经 mbp") {
		t.Errorf("answered %d %s", status, body)
	}
	r.peer.mu.Lock()
	n := len(r.peer.seen)
	r.peer.mu.Unlock()
	if n != 0 {
		t.Errorf("%d requests reached the other device", n)
	}
	if len(r.ended) != 1 {
		t.Errorf("ended %v", r.ended)
	}
	env, _ = r.token(t, "t_2")
	_, key = envKey(env)
	if status, _, body := post(t, base+"/v1/messages", key, `{"model":"glm-4"}`, false); status != 200 {
		t.Errorf("another task: %d %s", status, body)
	}
}

func TestAProviderTheTaskMayNotUseHearsNothing(t *testing.T) {
	r := newEntryRig(t)
	env, _ := r.token(t, "t_1")
	base, key := envKey(env)
	var asked []string
	r.svc.MayAsk = func(taskID, providerID, host string) error {
		asked = append(asked, taskID+" "+providerID+" "+host)
		return errors.New("青松不在小北的名单里")
	}
	status, _, body := post(t, base+"/v1/messages", key, `{"model":"glm-4"}`, false)
	if status != http.StatusForbidden || !strings.Contains(message(t, status, body), "不在小北的名单里") {
		t.Errorf("answered %d %s", status, body)
	}
	r.peer.mu.Lock()
	n := len(r.peer.seen)
	r.peer.mu.Unlock()
	if n != 0 || len(r.ended) != 1 {
		t.Errorf("%d requests went out, ended %v", n, r.ended)
	}
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "t_1 ") || strings.HasSuffix(asked[0], " ") {
		t.Errorf("it was asked about %q", asked)
	}
}
