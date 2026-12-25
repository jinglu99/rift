package providers

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/devicesettings"
	"rift/internal/protocol"
)

// fakeProvider stands in for the model provider behind a relay: it records what reached it and streams SSE in two
// parts, holding the second until released, so a test can see whether the first went out at once.
type fakeProvider struct {
	srv *httptest.Server
	mu  sync.Mutex
	// seen and bodies are what reached it, request by request.
	seen   []http.Header
	bodies []string
	// status, redirect and header change the answer while the test runs.
	status   int
	redirect string
	header   map[string]string
	release  chan struct{}
}

func newFakeProvider(t *testing.T) *fakeProvider {
	t.Helper()
	p := &fakeProvider{release: make(chan struct{}), status: http.StatusOK}
	p.srv = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.srv.Close)
	// A failed assertion must not leave answers held back for ever, or closing the server would hang.
	t.Cleanup(p.letGo)
	return p
}

func (p *fakeProvider) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		// Cut off before the end: not a whole request, so not one that reached the provider.
		return
	}
	p.mu.Lock()
	p.seen = append(p.seen, r.Header.Clone())
	p.bodies = append(p.bodies, r.URL.Path+" "+string(body))
	status, redirect, extra, release := p.status, p.redirect, p.header, p.release
	p.mu.Unlock()
	if redirect != "" {
		http.Redirect(w, r, redirect, http.StatusFound)
		return
	}
	if status != http.StatusOK {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Request-Id", "req_1")
	w.Header().Set("Anthropic-Ratelimit-Requests-Remaining", "9")
	w.Header().Set("Set-Cookie", "session=secret-cookie")
	w.Header().Set("X-Internal-Secret", "shh")
	for k, v := range extra {
		w.Header().Set(k, v)
	}
	fl, _ := w.(http.Flusher)
	_, _ = w.Write([]byte("event: message_start\n"))
	fl.Flush()
	<-release
	_, _ = w.Write([]byte("event: message_stop\n"))
}

// letGo makes every later answer arrive in one piece.
func (p *fakeProvider) letGo() {
	p.mu.Lock()
	defer p.mu.Unlock()
	closed := make(chan struct{})
	close(closed)
	p.release = closed
}

func (p *fakeProvider) requests() ([]http.Header, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]http.Header(nil), p.seen...), append([]string(nil), p.bodies...)
}

// relayService is the home device of one provider that lives at up, holding its key.
func relayService(t *testing.T, up *fakeProvider, key string) (*Service, *fakeBackend, string) {
	t.Helper()
	a, _, srv := twoDevices(t)
	ctx := context.Background()
	v, err := a.Create(ctx, protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "网关", BaseURL: up.srv.URL,
		Models: []protocol.ModelInfo{{ID: "claude-sonnet"}}, APIKey: key})
	if err != nil {
		t.Fatal(err)
	}
	return a, srv, v.Provider.ID
}

// streamRecorder is a ResponseWriter a test can read while the handler is still writing. Like a real server it keeps
// written bytes to itself until the handler flushes, so what a test can see is what a client would have received.
type streamRecorder struct {
	mu      sync.Mutex
	status  int
	pending bytes.Buffer
	visible bytes.Buffer
	header  http.Header
	// wrote ticks on every flush.
	wrote chan struct{}
}

func newStreamRecorder() *streamRecorder {
	return &streamRecorder{header: http.Header{}, wrote: make(chan struct{}, 32)}
}

func (r *streamRecorder) Header() http.Header { return r.header }
func (r *streamRecorder) WriteHeader(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = status
}
func (r *streamRecorder) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.pending.Write(b)
}
func (r *streamRecorder) Flush() {
	r.mu.Lock()
	r.visible.Write(r.pending.Bytes())
	r.pending.Reset()
	r.mu.Unlock()
	select {
	case r.wrote <- struct{}{}:
	default:
	}
}
func (r *streamRecorder) snapshot() (int, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status, r.visible.String()
}

const relayBody = `{"model":"claude-sonnet","max_tokens":16,"stream":true,"messages":[{"role":"user","content":"hi"}]}`

func relayRequest(path, body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/v1/provider-relay/p_1"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "text/event-stream")
	r.Header.Set("Anthropic-Version", "2023-06-01")
	r.Header.Set("Anthropic-Beta", "fine-grained-1")
	// What the asking device sends: its loopback token and its identity towards this device.
	r.Header.Set("X-Api-Key", "loopback-token-of-b")
	r.Header.Set("Authorization", "Rift b-identity-token")
	return r
}

func waitWritten(t *testing.T, rec *streamRecorder, what string) {
	t.Helper()
	select {
	case <-rec.wrote:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// The body goes on as it came, with this device's key instead of the caller's; the SSE answer streams back chunk by
// chunk with only the headers Claude Code needs (decision 0107, PX-1).
func TestRelayForwardsWithTheHomeKey(t *testing.T) {
	up := newFakeProvider(t)
	a, _, id := relayService(t, up, "sk-home-secret")
	rec := newStreamRecorder()
	req := relayRequest("/v1/messages", relayBody)
	done := make(chan struct{})
	go func() {
		a.Relay(rec, req, "dev_b", id, "/v1/messages")
		close(done)
	}()

	// The first chunk reaches the caller while the provider still holds the second.
	waitWritten(t, rec, "the first SSE chunk")
	if _, body := rec.snapshot(); !strings.Contains(body, "message_start") || strings.Contains(body, "message_stop") {
		t.Fatalf("stream so far = %q", body)
	}
	close(up.release)
	<-done

	if status, body := rec.snapshot(); status != http.StatusOK || body != "event: message_start\nevent: message_stop\n" {
		t.Fatalf("relay answer = %d %q", status, body)
	}
	want := map[string]string{"Content-Type": "text/event-stream", "Request-Id": "req_1", "Anthropic-Ratelimit-Requests-Remaining": "9"}
	for k, v := range want {
		if got := rec.header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	for _, k := range []string{"Set-Cookie", "X-Internal-Secret"} {
		if got := rec.header.Get(k); got != "" {
			t.Errorf("header %s went back to the caller: %q", k, got)
		}
	}
	seen, bodies := up.requests()
	if len(seen) != 1 || bodies[0] != "/v1/messages "+relayBody {
		t.Fatalf("provider saw %d requests: %q", len(seen), bodies)
	}
	h := seen[0]
	if h.Get("X-Api-Key") != "sk-home-secret" || h.Get("Authorization") != "Bearer sk-home-secret" {
		t.Errorf("key the provider saw = %q / %q", h.Get("X-Api-Key"), h.Get("Authorization"))
	}
	for _, k := range []string{"Content-Type", "Accept", "Anthropic-Version", "Anthropic-Beta"} {
		if h.Get(k) == "" {
			t.Errorf("request header %s did not reach the provider", k)
		}
	}
	if strings.Contains(h.Get("Authorization"), "b-identity-token") || strings.Contains(h.Get("X-Api-Key"), "loopback-token") {
		t.Errorf("the caller's credentials went on to the provider: %v", h)
	}

	// Token counting takes the other allowed path.
	up.letGo()
	req = relayRequest("/v1/messages/count_tokens", `{"model":"claude-sonnet","messages":[]}`)
	req.Header.Set("Accept", "application/json")
	rec2 := httptest.NewRecorder()
	a.Relay(rec2, req, "dev_b", id, "/v1/messages/count_tokens")
	if rec2.Code != http.StatusOK {
		t.Fatalf("count_tokens = %d %s", rec2.Code, rec2.Body)
	}
	if _, bodies := up.requests(); len(bodies) != 2 || !strings.HasPrefix(bodies[1], "/v1/messages/count_tokens ") {
		t.Fatalf("provider saw %q", bodies)
	}
}

func TestRelayRefusals(t *testing.T) {
	up := newFakeProvider(t)
	a, srv, id := relayService(t, up, "sk-home-secret")
	ctx := context.Background()
	call := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		a.Relay(rec, relayRequest(path, body), "dev_b", id, path)
		return rec
	}
	// Any other path would turn the relay into an open proxy to the provider.
	if rec := call("/v1/models", "{}"); rec.Code != http.StatusNotFound {
		t.Errorf("other path = %d %s", rec.Code, rec.Body)
	}
	rec := httptest.NewRecorder()
	a.Relay(rec, relayRequest("/v1/messages", "{}"), "dev_b", "p_missing", "/v1/messages")
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown provider = %d %s", rec.Code, rec.Body)
	}
	srv.mu.Lock()
	srv.resp.Routes = []protocol.ProviderDeviceRoute{{ProviderID: id, DeviceID: "dev_a", Mode: protocol.RouteOff}}
	srv.mu.Unlock()
	if rec := call("/v1/messages", "{}"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "这台设备已关闭这个模型供应商") {
		t.Errorf("route off = %d %s", rec.Code, rec.Body)
	}
	srv.mu.Lock()
	srv.resp.Routes = nil
	srv.mu.Unlock()
	if err := a.Secrets.Delete(id); err != nil {
		t.Fatal(err)
	}
	if rec := call("/v1/messages", "{}"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "这台设备没有这个供应商的密钥") {
		t.Errorf("no key = %d %s", rec.Code, rec.Body)
	}
	if _, bodies := up.requests(); len(bodies) != 0 {
		t.Fatalf("a refused request reached the provider: %q", bodies)
	}

	// A local model needs no key: the placeholder keeps Claude Code off its own login.
	up.letGo()
	if _, err := a.Create(ctx, protocol.SaveProviderRequest{Kind: protocol.ProviderLocal, Name: "本地", BaseURL: up.srv.URL, Models: []protocol.ModelInfo{{ID: "local-1"}}}); err != nil {
		t.Fatal(err)
	}
	local := ""
	for _, p := range srv.resp.Providers {
		if p.Kind == protocol.ProviderLocal {
			local = p.ID
		}
	}
	rec = httptest.NewRecorder()
	a.Relay(rec, relayRequest("/v1/messages", "{}"), "dev_b", local, "/v1/messages")
	if rec.Code != http.StatusOK {
		t.Fatalf("local model without a key = %d %s", rec.Code, rec.Body)
	}
	seen, _ := up.requests()
	if last := seen[len(seen)-1]; last.Get("X-Api-Key") != localPlaceholderKey || last.Get("Authorization") != "Bearer "+localPlaceholderKey {
		t.Errorf("local model got %q / %q", last.Get("X-Api-Key"), last.Get("Authorization"))
	}
}

func TestRelayPassesProviderTroubleThrough(t *testing.T) {
	up := newFakeProvider(t)
	a, _, id := relayService(t, up, "sk-home-secret")
	up.letGo()

	// The provider's own error is already in Anthropic's shape: status and body go on unchanged.
	up.status = http.StatusUnauthorized
	rec := httptest.NewRecorder()
	a.Relay(rec, relayRequest("/v1/messages", relayBody), "dev_b", id, "/v1/messages")
	want := `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`
	if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("provider 401 = %d %q", rec.Code, rec.Body)
	}
	up.status = http.StatusOK

	// A redirect is not followed: it could lead the key to another host.
	other := newFakeProvider(t)
	other.letGo()
	up.redirect = other.srv.URL + "/v1/messages"
	rec = httptest.NewRecorder()
	a.Relay(rec, relayRequest("/v1/messages", relayBody), "dev_b", id, "/v1/messages")
	if rec.Code != http.StatusFound {
		t.Fatalf("redirect = %d %s", rec.Code, rec.Body)
	}
	if seen, _ := other.requests(); len(seen) != 0 {
		t.Fatalf("the relay followed a redirect with the key: %v", seen)
	}
	up.redirect = ""

	// When the provider cannot be reached the caller gets a reason, not a hang.
	up.srv.Close()
	rec = httptest.NewRecorder()
	a.Relay(rec, relayRequest("/v1/messages", relayBody), "dev_b", id, "/v1/messages")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "连不上") {
		t.Fatalf("unreachable provider = %d %s", rec.Code, rec.Body)
	}
}

func TestRelayBoundsTheBody(t *testing.T) {
	up := newFakeProvider(t)
	a, _, id := relayService(t, up, "sk-home-secret")
	big := io.LimitReader(zeros{}, maxRelayBody+1)
	req := httptest.NewRequest(http.MethodPost, "/v1/provider-relay/"+id+"/v1/messages", big)
	rec := httptest.NewRecorder()
	a.Relay(rec, req, "dev_b", id, "/v1/messages")
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body = %d %s", rec.Code, rec.Body)
	}
	if _, bodies := up.requests(); len(bodies) != 0 {
		t.Fatalf("an oversized request was forwarded: %d", len(bodies))
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'a'
	}
	return len(b), nil
}

// Model answers can take minutes to begin and must not be cut: the client the relay uses has no response-header
// timeout, and never hands the key to a redirect target.
func TestRelayClientWaitsForSlowAnswers(t *testing.T) {
	p := NewProber()
	tr := p.client.Transport.(*http.Transport)
	if tr.ResponseHeaderTimeout != 0 || tr.TLSHandshakeTimeout == 0 {
		t.Fatalf("relay transport timeouts = header %v, handshake %v", tr.ResponseHeaderTimeout, tr.TLSHandshakeTimeout)
	}
	if p.client.CheckRedirect == nil {
		t.Fatal("relay client would follow redirects")
	}
}

// The owner can stop this device from forwarding for the others, per provider (decision 0111). The relay then says so
// in its own words, naming itself, and the provider is not asked.
func TestRelayRefusesOnceTheOwnerTurnedItOff(t *testing.T) {
	up := newFakeProvider(t)
	up.letGo()
	a, _, id := relayService(t, up, "sk-home-secret")
	st, err := devicesettings.Open(filepath.Join(t.TempDir(), "device-settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	a.Settings, a.SelfName = st, func() string { return "mbp" }
	call := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		a.Relay(rec, relayRequest("/v1/messages", "{}"), "dev_b", id, "/v1/messages")
		return rec
	}
	if rec := call(); rec.Code != http.StatusOK {
		t.Fatalf("before turning it off = %d %s", rec.Code, rec.Body)
	}
	if _, err := st.Update(protocol.DeviceSettings{RelayProviders: map[string]bool{id: false}}); err != nil {
		t.Fatal(err)
	}
	rec := call()
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "mbp 不替其他设备转发「网关」") {
		t.Fatalf("after turning it off = %d %s", rec.Code, rec.Body)
	}
	if _, bodies := up.requests(); len(bodies) != 1 {
		t.Fatalf("a refused request reached the provider: %q", bodies)
	}
}

func TestRelayingCountsUntilTheAnswerIsOver(t *testing.T) {
	up := newFakeProvider(t)
	a, _, id := relayService(t, up, "key")
	if n := a.Relaying(); n != 0 {
		t.Fatalf("relaying %d before anything was asked", n)
	}
	for _, end := range []string{"answered", "caller gone"} {
		ctx, cancel := context.WithCancel(context.Background())
		rec, done := newStreamRecorder(), make(chan struct{})
		go func() {
			defer close(done)
			a.Relay(rec, relayRequest("/v1/messages", relayBody).WithContext(ctx), "dev_b", id, "/v1/messages")
		}()
		waitWritten(t, rec, "the first part")
		if n := a.Relaying(); n != 1 {
			t.Errorf("%s: relaying %d while the answer streams", end, n)
		}
		if end == "caller gone" {
			cancel()
			<-done
			// The provider itself still holds its answer.
			up.release <- struct{}{}
		} else {
			up.release <- struct{}{}
			<-done
		}
		cancel()
		if n := a.Relaying(); n != 0 {
			t.Errorf("%s: relaying %d after it", end, n)
		}
	}
	a.Relay(newStreamRecorder(), relayRequest("/v1/files", relayBody), "dev_b", id, "/v1/files")
	if n := a.Relaying(); n != 0 {
		t.Errorf("relaying %d after a refusal", n)
	}
}
