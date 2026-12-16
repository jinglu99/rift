package main

import (
	"io"
	"net/http"
	"net/http/httptest"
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
	h := handler("sk-fake", []string{"a", "b", "c"})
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
	}
	for _, tc := range cases {
		code, body := do(tc.method, tc.path, tc.key, tc.body)
		if code != tc.status || !strings.Contains(body, tc.want) {
			t.Fatalf("%s %s = %d %s", tc.method, tc.path, code, body)
		}
	}
}
