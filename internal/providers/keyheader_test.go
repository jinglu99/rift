package providers

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"rift/internal/protocol"
)

const conflictBody = `{"error":{"code":"credential_conflict","message":"conflicting credentials"}}`

var keyHeaderCases = []struct {
	how            protocol.KeyHeader
	apiKey, bearer bool
}{
	{protocol.KeyHeaderBoth, true, true},
	{protocol.KeyHeaderAPIKey, true, false},
	{protocol.KeyHeaderBearer, false, true},
}

// wantKeyIn checks which of the two headers carried key; one that did not must be missing altogether.
func wantKeyIn(t *testing.T, h http.Header, key string, apiKey, bearer bool) {
	t.Helper()
	want := func(name, value string, on bool) {
		t.Helper()
		got := h.Values(name)
		if on && (len(got) != 1 || got[0] != value) || !on && len(got) != 0 {
			t.Errorf("%s = %q, sent = %v", name, got, on)
		}
	}
	want("X-Api-Key", key, apiKey)
	want("Authorization", "Bearer "+key, bearer)
}

func TestKeyHeaderOnEveryRequest(t *testing.T) {
	for _, tc := range keyHeaderCases {
		t.Run("how="+string(tc.how), func(t *testing.T) {
			ctx := context.Background()
			var u upstream
			s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					jsonReply(w, 200, `{"data":[{"id":"m1"}]}`)
					return
				}
				jsonReply(w, 200, `{"type":"message"}`)
			})
			a, _, _ := probing(t)
			probe := protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: s.URL, APIKey: probeKey, KeyHeader: tc.how, Model: "m1"}
			if _, err := a.ListModels(ctx, probe); err != nil {
				t.Fatal(err)
			}
			if r, err := a.TestProvider(ctx, probe); err != nil || !r.OK {
				t.Fatalf("test = %+v %v", r, err)
			}
			if len(u.reqs) != 2 {
				t.Fatalf("requests = %d", len(u.reqs))
			}
			for _, r := range u.reqs {
				wantKeyIn(t, r.Header, probeKey, tc.apiKey, tc.bearer)
			}

			// A task's requests follow the saved choice, after creating and after an edit.
			up := newFakeProvider(t)
			up.letGo()
			gw := gateway
			gw.BaseURL, gw.KeyHeader = up.srv.URL, tc.how
			v, err := a.Create(ctx, gw)
			if err != nil {
				t.Fatal(err)
			}
			send := func() http.Header {
				t.Helper()
				a.Relay(newStreamRecorder(), relayRequest("/v1/messages", relayBody), "dev_b", v.Provider.ID, "/v1/messages")
				seen, _ := up.requests()
				if len(seen) == 0 {
					t.Fatal("nothing reached the provider")
				}
				return seen[len(seen)-1]
			}
			wantKeyIn(t, send(), "sk-secret", tc.apiKey, tc.bearer)
			gw.APIKey, gw.KeyHeader, gw.Revision = "", protocol.KeyHeaderBearer, v.Provider.Revision
			if v, err = a.Update(ctx, v.Provider.ID, gw); err != nil || v.Provider.KeyHeader != protocol.KeyHeaderBearer {
				t.Fatalf("update = %+v %v", v.Provider, err)
			}
			wantKeyIn(t, send(), "sk-secret", false, true)
		})
	}
}

func TestKeyHeaderUnknownIsRefused(t *testing.T) {
	ctx := context.Background()
	a, _, _ := probing(t)
	s, keys := keyEcho(t)
	gw := gateway
	gw.BaseURL, gw.KeyHeader = s.URL, "cookie"
	_, err := a.Create(ctx, gw)
	wantStatus(t, err, 400, "密钥发送方式")
	probe := protocol.ProbeProviderRequest{Kind: gw.Kind, BaseURL: s.URL, APIKey: "k", KeyHeader: "cookie", Model: "m1"}
	_, err = a.ListModels(ctx, probe)
	wantStatus(t, err, 400, "密钥发送方式")
	_, err = a.TestProvider(ctx, probe)
	wantStatus(t, err, 400, "密钥发送方式")
	if len(keys()) != 0 {
		t.Fatalf("a refused probe reached the provider: %v", keys())
	}
}

// A gateway that refuses two credentials at once has to be told apart from a wrong key, with what to change.
func TestKeyHeaderConflictSaysWhatToChange(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		how    protocol.KeyHeader
		want   []string
		not    string
	}{
		{"both", 400, conflictBody, protocol.KeyHeaderBoth, []string{"密钥发送方式", "仅 x-api-key", "conflicting credentials"}, "看不懂"},
		{"both as 401", 401, conflictBody, protocol.KeyHeaderBoth, []string{"密钥发送方式", "conflicting credentials"}, "密钥被拒绝"},
		{"one already", 400, conflictBody, protocol.KeyHeaderAPIKey, []string{"状态码 400", "conflicting credentials"}, "密钥发送方式"},
		{"another 400", 400, `{"error":{"message":"tenant is missing ` + probeKey + `"}}`, protocol.KeyHeaderBoth, []string{"拒绝了这个请求（状态码 400）", "tenant is missing ***"}, "密钥发送方式"},
		{"a conflict of something else", 409, `{"error":{"message":"version conflict"}}`, protocol.KeyHeaderBoth, []string{"状态码 409", "version conflict"}, "密钥发送方式"},
		{"not json", 400, `<html>bad gateway</html>`, protocol.KeyHeaderBoth, []string{"看不懂的内容（状态码 400）"}, "<html>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var u upstream
			s := u.serve(t, func(w http.ResponseWriter, _ *http.Request) { jsonReply(w, tc.status, tc.body) })
			_, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, tc.how)
			res := testProber().Test(context.Background(), s.URL, probeKey, tc.how, protocol.ProtocolAnthropic, "m1")
			if res.OK || res.Reason == "" {
				t.Fatalf("test = %+v", res)
			}
			for what, msg := range map[string]string{"list": listErr(t, err), "test": res.Message} {
				for _, w := range tc.want {
					if !strings.Contains(msg, w) {
						t.Errorf("%s message %q lacks %q", what, msg, w)
					}
				}
				if strings.Contains(msg, tc.not) || strings.Contains(msg, probeKey) {
					t.Errorf("%s message = %q", what, msg)
				}
			}
		})
	}
}
