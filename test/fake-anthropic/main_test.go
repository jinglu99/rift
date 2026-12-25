package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListenOnlyOnLoopback(t *testing.T) {
	for _, tc := range []struct {
		addr, key string
		ok        bool
	}{
		{"127.0.0.1:0", "k", true},
		{"localhost:0", "k", true},
		{"0.0.0.0:0", "k", false},
		{":0", "k", false},
		{"127.0.0.1:0", "", false},
	} {
		l, err := listen(tc.addr, tc.key, []string{"m"})
		if (err == nil) != tc.ok {
			t.Fatalf("listen(%q, %q) err = %v", tc.addr, tc.key, err)
		}
		if l != nil {
			l.Close()
		}
	}
}

func TestHandler(t *testing.T) {
	h := handler("sk-fake", []string{"a", "b", "c"}, func(string) {})
	do := func(method, path, key, body string) (int, string) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			r.Header.Set("Authorization", "Bearer "+key)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		b, _ := io.ReadAll(rec.Body)
		return rec.Code, string(b)
	}
	cases := []struct {
		method, path, key, body string
		status                  int
		want                    string
	}{
		{"GET", "/v1/models?limit=1000", "sk-fake", "", 200, `"has_more":true`},
		{"GET", "/v1/models?limit=1000", "sk-fake", "", 200, `"last_id":"b"`},
		{"GET", "/v1/models?after_id=b", "sk-fake", "", 200, `"id":"c"`},
		{"GET", "/v1/models?after_id=b", "sk-fake", "", 200, `"has_more":false`},
		{"GET", "/v1/models", "sk-wrong", "", http.StatusUnauthorized, "authentication_error"},
		{"POST", "/v1/messages", "sk-fake", `{"model":"a","max_tokens":1}`, 200, `"type":"message"`},
		{"POST", "/v1/messages", "sk-fake", `{"model":"zz"}`, http.StatusBadRequest, "model: zz"},
		{"POST", "/v1/messages", "", `{"model":"a"}`, http.StatusUnauthorized, "invalid x-api-key"},
		{"POST", "/v1/responses", "sk-fake", `{"model":"a"}`, 200, `"object":"response"`},
		{"POST", "/v1/responses", "sk-fake", `{"model":"a","stream":true}`, 200, "event: response.completed"},
		{"POST", "/v1/responses", "sk-fake", `{"model":"zz"}`, http.StatusBadRequest, "model zz"},
		{"POST", "/v1/responses", "sk-wrong", `{"model":"a"}`, http.StatusUnauthorized, "Incorrect API key"},
	}
	for _, tc := range cases {
		code, body := do(tc.method, tc.path, tc.key, tc.body)
		if code != tc.status || !strings.Contains(body, tc.want) {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, code, body)
		}
	}
}

// Only Messages requests that were answered count as having arrived with their key.
func TestHandlerRecordsAnsweredKeys(t *testing.T) {
	seen := filepath.Join(t.TempDir(), "seen.txt")
	h := handler("sk-fake", []string{"a"}, recordSeen(seen))
	for _, c := range []struct{ path, key, body string }{
		{"/v1/models", "sk-fake", ""},
		{"/v1/messages", "sk-wrong", `{"model":"a"}`},
		{"/v1/messages", "sk-fake", `{"model":"zz"}`},
		{"/v1/messages", "sk-fake", `{"model":"a"}`},
		{"/v1/messages", "", `{"model":"a"}`},
	} {
		r := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(c.body))
		r.Header.Set("X-Api-Key", c.key)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	b, err := os.ReadFile(seen)
	if err != nil || strings.TrimSpace(string(b)) != "sk-fake" {
		t.Fatalf("seen = %q %v, want the one answered request's key", b, err)
	}
}

func TestOneCredentialRefusesBoth(t *testing.T) {
	h := oneCredential(handler("sk-fake", []string{"a"}, func(string) {}))
	for _, tc := range []struct {
		apiKey, bearer string
		status         int
	}{
		{"sk-fake", "Bearer sk-fake", http.StatusBadRequest},
		{"sk-fake", "", http.StatusOK},
		{"", "Bearer sk-fake", http.StatusOK},
		{"sk-wrong", "", http.StatusUnauthorized},
	} {
		r := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		for k, v := range map[string]string{"X-Api-Key": tc.apiKey, "Authorization": tc.bearer} {
			if v != "" {
				r.Header.Set(k, v)
			}
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != tc.status {
			t.Errorf("%+v = %d %s", tc, rec.Code, rec.Body)
		}
	}
}
