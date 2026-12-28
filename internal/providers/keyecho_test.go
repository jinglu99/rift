package providers

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// echoing is a provider that turns every request down and quotes the key it was sent, as some gateways do.
func echoing(t *testing.T, status int) *httptest.Server {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Incorrect API key provided: %s (%s)"}}`,
			r.Header.Get("X-Api-Key"), r.Header.Get("Authorization"))
	}))
	t.Cleanup(up.Close)
	return up
}

// What a provider says in an error ends up in the conversation, so a key it quotes must not get as far as the agent
// (decision 0220).
func TestAProvidersErrorDoesNotHandTheKeyToTheAgent(t *testing.T) {
	const key = "sk-quoted-by-the-provider"
	for _, status := range []int{400, 401, 403, 429, 500} {
		a, _, _ := twoDevices(t)
		v, err := a.Create(context.Background(), protocol.SaveProviderRequest{Kind: protocol.ProviderAnthropic, Name: "回显",
			BaseURL: echoing(t, status).URL, Models: []protocol.ModelInfo{{ID: "glm-5"}}, APIKey: key})
		if err != nil {
			t.Fatal(err)
		}
		e, err := a.OpenEntry()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = e.Close() })
		l, err := a.Launch(context.Background(), "t_1", v.Provider.ID, nil)
		if err != nil {
			t.Fatal(err)
		}
		l.Switch(v.Provider.ID, "glm-5")
		base, token := envKey(l.Env)
		// The small model Claude Code picks by itself takes another way through the entry.
		for _, model := range []string{"glm-5", "claude-haiku"} {
			got, _, body := post(t, base+"/v1/messages", token, `{"model":"`+model+`"}`, true)
			if want := "Incorrect API key provided: *** (Bearer ***)"; got != status || message(t, got, body) != want {
				t.Errorf("%d, model %s = %d %s, want %q", status, model, got, body, want)
			}
		}

		// A device that forwards for others knows the key; the one asking does not and could not hide it.
		rec := httptest.NewRecorder()
		a.Relay(rec, relayRequest("/v1/messages", `{"model":"glm-5"}`), "dev_b", v.Provider.ID, "/v1/messages")
		if rec.Code != status || strings.Contains(rec.Body.String(), key) || !strings.Contains(rec.Body.String(), "provided: ***") {
			t.Errorf("relayed %d = %d %s", status, rec.Code, rec.Body)
		}
	}
}

// The stand-in for a local model without a key is no secret, and a short key turns up in ordinary words.
func TestAnErrorKeepsWordsThatAreNoKey(t *testing.T) {
	for _, key := range []string{"", localPlaceholderKey, "model"} {
		const said = `{"error":{"message":"rift-local has no such model"}}`
		resp := &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(said))}
		hideKey(resp, key)
		if b, _ := io.ReadAll(resp.Body); string(b) != said {
			t.Errorf("key %q: %s", key, b)
		}
	}
}

func TestKeyNames(t *testing.T) {
	ctx := context.Background()
	a, _, _ := twoDevices(t)
	if _, err := a.Create(ctx, gateway); err != nil {
		t.Fatal(err)
	}
	a.LocalSecrets = NewSecrets(filepath.Join(t.TempDir(), "local-provider-secrets.json"))
	for id, v := range map[string]string{"p_gone": "sk-local-1", "p_keyless": localPlaceholderKey} {
		if err := a.LocalSecrets.Set(id, Key{Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.List(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := a.KeyNames(ctx)
	if want := map[string]string{"sk-secret": "供应商「网关」的密钥", "sk-local-1": "一个模型供应商的密钥"}; err != nil || !maps.Equal(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	// One file that cannot be read does not hide what the other has.
	if err := os.WriteFile(a.LocalSecrets.path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := a.KeyNames(ctx); err == nil || got["sk-secret"] == "" {
		t.Errorf("got %v, %v", got, err)
	}
}
