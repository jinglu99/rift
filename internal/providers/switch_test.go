package providers

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"rift/internal/protocol"
)

type sent struct{ provider, key, model, query, beta string }

// directRig is a device holding the keys of two providers, "glm" and "ds", with a task that started on glm-5.
type directRig struct {
	svc      *Service
	srv      *fakeBackend
	glm, ds  string
	base     string
	key      string
	switchTo func(providerID, model string)
	got      chan sent
}

func newDirectRig(t *testing.T, env []string) *directRig {
	t.Helper()
	a, _, srv := twoDevices(t)
	r := &directRig{svc: a, srv: srv, got: make(chan sent, 16)}
	add := func(name string, models ...string) string {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			b, _ := io.ReadAll(q.Body)
			model := ""
			if _, rest, ok := strings.Cut(string(b), `"model":"`); ok {
				model, _, _ = strings.Cut(rest, `"`)
			}
			r.got <- sent{name, q.Header.Get("X-Api-Key") + "|" + q.Header.Get("Authorization"), model, q.URL.RawQuery, q.Header.Get("Anthropic-Beta")}
			w.Header().Set("X-Should-Retry", "false")
			_, _ = io.WriteString(w, `{"type":"message"}`)
		}))
		t.Cleanup(up.Close)
		var infos []protocol.ModelInfo
		for _, m := range models {
			infos = append(infos, protocol.ModelInfo{ID: m})
		}
		v, err := a.Create(context.Background(), protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: name, BaseURL: up.URL, Models: infos, APIKey: "sk-" + name})
		if err != nil {
			t.Fatal(err)
		}
		return v.Provider.ID
	}
	r.glm, r.ds = add("glm", "glm-5"), add("ds", "deepseek-4")
	e, err := a.OpenEntry()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Close() })
	l, err := a.Launch(context.Background(), "t_1", r.glm, env)
	if err != nil {
		t.Fatal(err)
	}
	r.base, r.key = envKey(l.Env)
	r.switchTo = l.Switch
	r.switchTo(r.glm, "glm-5")
	if !strings.HasPrefix(r.base, "http://127.0.0.1:") || strings.Contains(strings.Join(l.Env, " "), "sk-glm") {
		t.Fatalf("env = %v", l.Env)
	}
	return r
}

func (r *directRig) ask(t *testing.T, model string) sent {
	t.Helper()
	status, h, body := post(t, r.base+"/v1/messages?beta=true", r.key, `{"model":"`+model+`"}`, true)
	if status != 200 || body != `{"type":"message"}` || h.Get("X-Should-Retry") != "false" {
		t.Fatalf("%s = %d %v %s", model, status, h, body)
	}
	return <-r.got
}

// The agent only names a model; the entry finds the provider it was picked from and adds that one's key.
func TestEntrySendsEachModelToTheProviderItWasPickedFrom(t *testing.T) {
	r := newDirectRig(t, nil)
	glm := sent{"glm", "sk-glm|Bearer sk-glm", "glm-5", "beta=true", ""}
	if got := r.ask(t, "glm-5"); got != glm {
		t.Fatalf("before the switch: %+v", got)
	}
	if got := r.ask(t, "claude-haiku"); got.provider != "glm" {
		t.Fatalf("a model nobody picked: %+v", got)
	}

	r.switchTo(r.ds, "deepseek-4")
	if got := r.ask(t, "deepseek-4"); got.provider != "ds" || got.key != "sk-ds|Bearer sk-ds" {
		t.Fatalf("after the switch: %+v", got)
	}
	if got := r.ask(t, "glm-5"); got != glm {
		t.Fatalf("a request still under way with the earlier model: %+v", got)
	}
	if got := r.ask(t, "claude-haiku"); got.provider != "ds" {
		t.Fatalf("a model nobody picked, after the switch: %+v", got)
	}

	// Two providers may offer a model of one name: the last pick counts.
	r.switchTo(r.ds, "glm-5")
	if got := r.ask(t, "glm-5"); got.provider != "ds" {
		t.Fatalf("same name at another provider: %+v", got)
	}
}

func TestEntryGoesOnDirectlyWithoutRiftServer(t *testing.T) {
	r := newDirectRig(t, nil)
	r.srv.mu.Lock()
	r.srv.down = true
	r.srv.mu.Unlock()
	r.svc.mu.Lock()
	r.svc.readAt = time.Now().Add(-time.Hour)
	r.svc.mu.Unlock()
	for range 2 {
		if got := r.ask(t, "glm-5"); got.provider != "glm" {
			t.Fatalf("while rift-server is away: %+v", got)
		}
	}
}

func TestEntryBoundsTheBody(t *testing.T) {
	r := newDirectRig(t, nil)
	status, _, body := post(t, r.base+"/v1/messages", r.key, strings.Repeat("a", maxRelayBody+1), true)
	if status != 413 || message(t, status, body) != errTooBig.Msg || len(r.got) != 0 {
		t.Fatalf("oversized = %d %s", status, body)
	}
}

// riftd makes the request now, so it has to take the way out the task's environment names.
func TestEntryUsesTheProxyOfTheTasksEnvironment(t *testing.T) {
	seen := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		seen <- q.URL.String()
		_, _ = io.WriteString(w, `{}`)
	}))
	defer proxy.Close()
	client, bypass := proxied(NewProber().client, []string{"http_proxy=" + proxy.URL, "NO_PROXY=corp.example"})
	if !slices.Equal(bypass, []string{"NO_PROXY=corp.example,127.0.0.1", "no_proxy=corp.example,127.0.0.1"}) {
		t.Fatalf("bypass = %v", bypass)
	}
	resp, err := client.Get("http://api.example.test/v1/messages")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := <-seen; got != "http://api.example.test/v1/messages" {
		t.Fatalf("proxy saw %q", got)
	}
	pick := client.Transport.(*http.Transport).Proxy
	for _, u := range []string{"http://127.0.0.1:11434/v1", "http://corp.example/v1"} {
		at, _ := url.Parse(u)
		if p, err := pick(&http.Request{URL: at}); err != nil || p != nil {
			t.Fatalf("%s goes through %v %v", u, p, err)
		}
	}

	plain := NewProber().client
	if same, bypass := proxied(plain, []string{"PATH=/bin", "HTTPS_PROXY="}); same != plain || bypass != nil {
		t.Fatalf("no proxy named, yet %v", bypass)
	}
}

// Claude Code drops an earlier model's thinking once the model is another one; a provider that wants it back in the turn
// gets the request again with thinking off, and nothing changes for a task that never switched.
func TestEntryTurnsThinkingOffForATurnAnotherModelBegan(t *testing.T) {
	const refusal = `{"type":"error","error":{"type":"invalid_request_error","message":"The content[].thinking must be passed back"}}`
	refuse := refusal
	send := func(got *[]string) func([]byte) (*http.Response, error) {
		return func(b []byte) (*http.Response, error) {
			*got = append(*got, string(b))
			rec := httptest.NewRecorder()
			if strings.Contains(string(b), `"adaptive"`) {
				rec.WriteHeader(400)
				_, _ = rec.WriteString(refuse)
			}
			return rec.Result(), nil
		}
	}
	const asked = `{"model":"m","thinking":{"type":"adaptive"},"context_management":{"edits":[]}}`
	switched := &taskRoute{current: "p_ds", picked: map[string]string{"glm-5": "p_glm", "deepseek-4": "p_ds"}}
	single := &taskRoute{current: "p_glm", picked: map[string]string{"glm-5": "p_glm", "glm-6": "p_glm"}}
	for _, c := range []struct {
		name    string
		route   *taskRoute
		body    string
		refusal string
		sent    []string
		status  int
	}{
		{"switched", switched, asked, refusal, []string{asked, `{"model":"m","thinking":{"type":"disabled"}}`}, 200},
		{"never switched", single, asked, refusal, []string{asked}, 400},
		{"refused for something else", switched, asked, `{"error":{"message":"bad tool"}}`, []string{asked}, 400},
		{"no thinking to turn off", switched, `{"model":"m"}`, refusal, []string{`{"model":"m"}`}, 200},
	} {
		refuse = c.refusal
		var got []string
		resp, err := c.route.ask([]byte(c.body), send(&got))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != c.status || !slices.Equal(got, c.sent) || (c.status == 400 && string(b) != c.refusal) {
			t.Errorf("%s: %d %q, sent %q", c.name, resp.StatusCode, b, got)
		}
	}
}
