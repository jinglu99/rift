package providers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

// keyEcho is a provider that lists one model and answers messages, remembering which key each request carried.
func keyEcho(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var keys []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		keys = append(keys, r.Header.Get("x-api-key"))
		mu.Unlock()
		if r.URL.Path == "/v1/models" {
			jsonReply(w, 200, `{"data":[{"id":"m1"}]}`)
			return
		}
		jsonReply(w, 200, `{"type":"message"}`)
	}))
	t.Cleanup(s.Close)
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), keys...)
	}
}

func probing(t *testing.T) (a, b *Service, srv *fakeBackend) {
	a, b, srv = twoDevices(t)
	a.Prober = newProber(2*time.Second, 2*time.Second)
	b.Prober = a.Prober
	return a, b, srv
}

func wantStatus(t *testing.T, err error, status int, msg string) {
	t.Helper()
	var se *ServiceError
	var ve *ValidationError
	switch {
	case errors.As(err, &se) && se.Status == status && strings.Contains(se.Msg, msg):
	case errors.As(err, &ve) && status == 400 && strings.Contains(ve.Msg, msg):
	default:
		t.Fatalf("err = %#v, want %d %q", err, status, msg)
	}
}

func TestServiceProbeUsesFormKeyThenSavedKey(t *testing.T) {
	ctx := context.Background()
	a, _, _ := probing(t)
	s, keys := keyEcho(t)
	got, err := a.ListModels(ctx, protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: s.URL, APIKey: " sk-form "})
	if err != nil || len(got.Models) != 1 {
		t.Fatalf("list = %+v %v", got, err)
	}
	gw := gateway
	gw.BaseURL = s.URL
	created, err := a.Create(ctx, gw)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Provider.ID
	if r, err := a.TestProvider(ctx, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: s.URL + " ", Model: "m1"}); err != nil || !r.OK {
		t.Fatalf("saved key test = %+v %v", r, err)
	}
	if r, err := a.TestProvider(ctx, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: s.URL, APIKey: "sk-new", Model: "m1"}); err != nil || !r.OK {
		t.Fatalf("typed key test = %+v %v", r, err)
	}
	if strings.Join(keys(), ",") != "sk-form,sk-secret,sk-new" {
		t.Fatalf("keys sent = %v", keys())
	}
}

func TestServiceProbeRefusals(t *testing.T) {
	ctx := context.Background()
	a, b, _ := probing(t)
	s, keys := keyEcho(t)
	gw := gateway
	gw.BaseURL = s.URL
	created, err := a.Create(ctx, gw)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Provider.ID
	cases := []struct {
		name   string
		svc    *Service
		req    protocol.ProbeProviderRequest
		status int
		msg    string
	}{
		{"new without key", a, protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: s.URL}, 400, "请先填写密钥"},
		{"plain http off loopback", a, protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: "http://api.example.com", APIKey: "k"}, 400, "https"},
		{"local off loopback", a, protocol.ProbeProviderRequest{Kind: protocol.ProviderLocal, BaseURL: "http://10.0.0.2:11434"}, 400, "本机地址"},
		{"key in url", a, protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: s.URL + "?key=sk", APIKey: "k"}, 400, "查询参数"},
		{"unknown kind", a, protocol.ProbeProviderRequest{Kind: "openai", BaseURL: s.URL, APIKey: "k"}, 400, "类型"},
		{"saved key to a new address", a, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: s.URL + "/other"}, 400, "改了服务地址"},
		{"not direct here", b, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: s.URL}, 409, "直接连接"},
		{"unknown provider", a, protocol.ProbeProviderRequest{ProviderID: "p_gone", Kind: gw.Kind, BaseURL: s.URL}, 404, "找不到"},
	}
	for _, tc := range cases {
		_, err := tc.svc.ListModels(ctx, tc.req)
		t.Run(tc.name+" list", func(t *testing.T) { wantStatus(t, err, tc.status, tc.msg) })
		tc.req.Model = "m1"
		_, err = tc.svc.TestProvider(ctx, tc.req)
		t.Run(tc.name+" test", func(t *testing.T) { wantStatus(t, err, tc.status, tc.msg) })
	}
	_, err = a.TestProvider(ctx, protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: s.URL, APIKey: "k", Model: " "})
	wantStatus(t, err, 400, "模型")
	if len(keys()) != 0 {
		t.Fatalf("a refused probe reached the provider: %v", keys())
	}
}

func TestServiceProbeLocalUsesPlaceholderKey(t *testing.T) {
	a, _, _ := probing(t)
	a.Account = nil
	s, keys := keyEcho(t)
	if _, err := a.ListModels(context.Background(), protocol.ProbeProviderRequest{Kind: protocol.ProviderLocal, BaseURL: s.URL}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(keys(), ",") != localPlaceholderKey {
		t.Fatalf("keys = %v", keys())
	}
}

func TestServiceProbeListFailureIs502(t *testing.T) {
	a, _, _ := probing(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, 401, `{"error":{"message":"bad key sk-typed"}}`)
	}))
	defer s.Close()
	_, err := a.ListModels(context.Background(), protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: s.URL, APIKey: "sk-typed"})
	wantStatus(t, err, 502, "密钥被拒绝")
	if strings.Contains(err.Error(), "sk-typed") {
		t.Fatalf("key leaked: %v", err)
	}
}

// A key the account moved on from is not used to list models or test, even while this device still keeps it: the
// provider would see a key that may be dead, or worse, one that was replaced on purpose (decision 0108).
func TestServiceProbeRefusesAStaleKey(t *testing.T) {
	ctx := context.Background()
	a, b, srv := probing(t)
	echo, sent := keyEcho(t)
	gw := gateway
	gw.BaseURL = echo.URL
	created, err := a.Create(ctx, gw)
	if err != nil {
		t.Fatal(err)
	}
	id := created.Provider.ID
	if r, err := a.TestProvider(ctx, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: echo.URL, Model: "m1"}); err != nil || !r.OK {
		t.Fatalf("test with the current key = %+v %v", r, err)
	}
	// B types a new key: A's copy is one revision behind until it arrives.
	next := withKey(srv, id, "sk-new")
	next.BaseURL = echo.URL
	if _, err := b.Update(ctx, id, next); err != nil {
		t.Fatal(err)
	}
	_, err = a.ListModels(ctx, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: echo.URL})
	wantStatus(t, err, 409, waitingForKey)
	_, err = a.TestProvider(ctx, protocol.ProbeProviderRequest{ProviderID: id, Kind: gw.Kind, BaseURL: echo.URL, Model: "m1"})
	wantStatus(t, err, 409, waitingForKey)
	if got := sent(); len(got) != 1 || got[0] != "sk-secret" {
		t.Fatalf("keys the provider saw = %v, want only the one from before the change", got)
	}
}
