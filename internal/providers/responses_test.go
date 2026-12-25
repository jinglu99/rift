package providers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"rift/internal/protocol"
)

// A Responses request in the shape Codex 0.146 makes, with a model nobody picked and the word thinking in it: whatever
// would make the entry rewrite a Messages request.
const responsesBody = `{"model":"gpt-other","stream":true,"store":false,"input":[{"type":"message","role":"user"}],"thinking":{"type":"enabled"}}`

func responsesProvider(t *testing.T, up *fakeProvider, protocols ...protocol.ModelProtocol) (*Service, string) {
	t.Helper()
	a, _, _ := twoDevices(t)
	form := gateway
	form.BaseURL, form.Protocols = up.srv.URL, protocols
	v, err := a.Create(context.Background(), form)
	if err != nil {
		t.Fatal(err)
	}
	return a, v.Provider.ID
}

// The answer streams back as it comes, with the headers Codex uses and this device's key in place of the caller's.
func TestRelayPassesResponsesThrough(t *testing.T) {
	up := newFakeProvider(t)
	up.header = map[string]string{"X-Codex-Turn-State": "ts-1", "Openai-Model": "m", "X-Request-Id": "req_o"}
	a, id := responsesProvider(t, up, protocol.ProtocolAnthropic, protocol.ProtocolResponses)
	rec, done := newStreamRecorder(), make(chan struct{})
	req := relayRequest("/v1/responses", responsesBody)
	req.Header.Set("X-Codex-Turn-State", "ts-0")
	go func() {
		a.Relay(rec, req, "dev_b", id, "/v1/responses")
		close(done)
	}()
	waitWritten(t, rec, "the first event")
	if _, body := rec.snapshot(); strings.Contains(body, "message_stop") {
		t.Fatalf("the answer was held back: %q", body)
	}
	close(up.release)
	<-done
	for k, want := range map[string]string{"X-Codex-Turn-State": "ts-1", "Openai-Model": "m", "X-Request-Id": "req_o", "Set-Cookie": "", "X-Internal-Secret": ""} {
		if got := rec.header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	seen, bodies := up.requests()
	if len(bodies) != 1 || bodies[0] != "/v1/responses "+responsesBody {
		t.Fatalf("the provider saw %q", bodies)
	}
	if seen[0].Get("Authorization") != "Bearer sk-secret" || seen[0].Get("X-Codex-Turn-State") != "ts-0" {
		t.Fatalf("with headers %v", seen[0])
	}
}

func TestRelayKeepsToTheProtocolsOfAProvider(t *testing.T) {
	up := newFakeProvider(t)
	up.letGo()
	for _, tc := range []struct {
		name      string
		protocols []protocol.ModelProtocol
		path      string
		status    int
	}{
		{"from before", nil, "/v1/responses", 400},
		{"from before", nil, "/v1/messages", 200},
		{"messages only", []protocol.ModelProtocol{protocol.ProtocolAnthropic}, "/v1/responses", 400},
		{"responses only", []protocol.ModelProtocol{protocol.ProtocolResponses}, "/v1/messages", 400},
		{"responses only", []protocol.ModelProtocol{protocol.ProtocolResponses}, "/v1/responses", 200},
		{"another path", []protocol.ModelProtocol{protocol.ProtocolResponses}, "/v1/responses/compact", 404},
		{"chat completions", []protocol.ModelProtocol{protocol.ProtocolResponses}, "/v1/chat/completions", 404},
	} {
		a, id := responsesProvider(t, up, tc.protocols...)
		_, before := up.requests()
		rec := httptest.NewRecorder()
		a.Relay(rec, relayRequest(tc.path, "{}"), "dev_b", id, tc.path)
		_, after := up.requests()
		if rec.Code != tc.status || (len(after) > len(before)) != (tc.status == 200) {
			t.Errorf("%s, %s = %d %s, %d requests went on", tc.name, tc.path, rec.Code, rec.Body, len(after)-len(before))
		}
	}
}

// On the device itself the request goes out once and untouched, also when the provider refuses it in words that would
// have a Messages request sent again with another model.
func TestEntryLeavesResponsesAlone(t *testing.T) {
	var bodies []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(b))
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"type":"invalid_request_error","message":"no such model"}}`))
	}))
	defer up.Close()
	a, _, _ := twoDevices(t)
	form := gateway
	form.BaseURL, form.Protocols = up.URL, []protocol.ModelProtocol{protocol.ProtocolAnthropic, protocol.ProtocolResponses}
	v, err := a.Create(context.Background(), form)
	if err != nil {
		t.Fatal(err)
	}
	e, err := a.OpenEntry()
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	l, err := a.Launch(context.Background(), "t_1", v.Provider.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	l.Switch(v.Provider.ID, "claude-sonnet")
	base, tok := envKey(l.Env)
	status, _, body := post(t, base+"/v1/responses", tok, responsesBody, true)
	if status != 400 || !strings.Contains(body, "no such model") {
		t.Fatalf("answer = %d %s", status, body)
	}
	if len(bodies) != 1 || bodies[0] != "/v1/responses Bearer sk-secret "+responsesBody {
		t.Fatalf("the provider saw %q", bodies)
	}
	if status, _, _ := post(t, base+"/v1/responses", "wrong", responsesBody, true); status != 401 {
		t.Fatalf("a wrong token = %d", status)
	}

	// No longer marked, it takes none, and the task goes on.
	ended := 0
	a.EndTask = func(string, string) { ended++ }
	form.APIKey, form.Protocols, form.Revision = "", []protocol.ModelProtocol{protocol.ProtocolAnthropic}, v.Provider.Revision
	if _, err := a.Update(context.Background(), v.Provider.ID, form); err != nil {
		t.Fatal(err)
	}
	if status, _, body := post(t, base+"/v1/responses", tok, responsesBody, true); status != 400 || !strings.Contains(body, "没有标明支持 OpenAI Responses") || len(bodies) != 1 || ended != 0 {
		t.Fatalf("unmarked = %d %s, %d requests, ended %d", status, body, len(bodies), ended)
	}
	// An edit that says nothing of them keeps them.
	form.Protocols, form.Revision = nil, v.Provider.Revision+1
	if v, err := a.Update(context.Background(), v.Provider.ID, form); err != nil || len(v.Provider.Protocols) != 1 {
		t.Fatalf("kept = %+v %v", v.Provider, err)
	}
}

func TestTestingOverResponses(t *testing.T) {
	var got map[string]any
	status, answer := 200, `{"id":"resp_1","object":"response","error":null}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		if r.URL.Path == "/v1/responses" {
			_ = json.NewDecoder(r.Body).Decode(&got)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer up.Close()
	a, _, _ := twoDevices(t)
	req := protocol.ProbeProviderRequest{Kind: protocol.ProviderAnthropic, BaseURL: up.URL, APIKey: "sk-1", Model: "gpt-x", Protocol: protocol.ProtocolResponses}
	res, err := a.TestProvider(context.Background(), req)
	if err != nil || !res.OK || got["model"] != "gpt-x" || got["store"] != false || got["input"] == nil {
		t.Fatalf("test = %+v %v, sent %v", res, err, got)
	}
	status, answer = 404, "not here"
	if res, _ := a.TestProvider(context.Background(), req); res.OK || !strings.Contains(res.Message, "没有 Responses 接口") {
		t.Fatalf("without the API = %+v", res)
	}
	status, answer = 401, `{"error":{"message":"bad key sk-1"}}`
	if res, _ := a.TestProvider(context.Background(), req); res.Reason != protocol.TestKeyRejected || strings.Contains(res.Message, "sk-1") {
		t.Fatalf("wrong key = %+v", res)
	}
	req.Protocol = "openai_chat"
	if _, err := a.TestProvider(context.Background(), req); err == nil {
		t.Fatal("an unknown protocol was tested")
	}
}
