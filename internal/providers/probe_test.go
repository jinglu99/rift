package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

const probeKey = "sk-probe-secret-123"

// upstream records what the fake provider saw, so tests can check headers and paging.
type upstream struct {
	mu    sync.Mutex
	reqs  []*http.Request
	query []string
}

func (u *upstream) serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.mu.Lock()
		u.reqs = append(u.reqs, r.Clone(context.Background()))
		u.query = append(u.query, r.URL.Path+"?"+r.URL.RawQuery)
		u.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func testProber() *Prober { return newProber(2*time.Second, 2*time.Second) }

func jsonReply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func ids(ms []protocol.ModelInfo) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.ID+"|"+m.Name)
	}
	return strings.Join(out, ",")
}

func TestListModelsAnthropicPages(t *testing.T) {
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after_id") == "" {
			jsonReply(w, 200, `{"data":[{"id":"claude-a","display_name":"Claude A"},{"id":"claude-b"}],"has_more":true,"last_id":"claude-b"}`)
			return
		}
		jsonReply(w, 200, `{"data":[{"id":"claude-c","display_name":"Claude C"},{"id":"claude-a"}],"has_more":false}`)
	})
	got, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL+"/", probeKey, protocol.KeyHeaderBoth)
	if err != nil {
		t.Fatal(err)
	}
	if ids(got.Models) != "claude-a|Claude A,claude-b|,claude-c|Claude C" || got.Truncated || got.Unsupported {
		t.Fatalf("models = %+v", got)
	}
	if strings.Join(u.query, " ") != "/v1/models?limit=1000 /v1/models?after_id=claude-b&limit=1000" {
		t.Fatalf("requests = %v", u.query)
	}
	for _, r := range u.reqs {
		if r.Header.Get("x-api-key") != probeKey || r.Header.Get("Authorization") != "Bearer "+probeKey || r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Fatalf("headers = %v", r.Header)
		}
	}
}

func TestListModelsZhipuCamelCasePages(t *testing.T) {
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after_id") == "" {
			jsonReply(w, 200, `{"data":[{"id":"glm-5.4","display_name":"GLM-5.4","type":"model"}],"hasMore":true,"lastId":"glm-5.4"}`)
			return
		}
		jsonReply(w, 200, `{"data":[{"id":"glm-4.6","display_name":"GLM-4.6"}],"hasMore":false,"lastId":"glm-4.6"}`)
	})
	got, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
	if err != nil || ids(got.Models) != "glm-5.4|GLM-5.4,glm-4.6|GLM-4.6" {
		t.Fatalf("models = %+v err = %v", got, err)
	}
}

func TestListModelsOpenAIFormat(t *testing.T) {
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, 200, `{"object":"list","data":[{"id":"kimi-k2.5","object":"model","owned_by":"moonshot"},{"id":"kimi-k2.5"},{"id":""}]}`)
	})
	got, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
	if err != nil || ids(got.Models) != "kimi-k2.5|" {
		t.Fatalf("models = %+v err = %v", got, err)
	}
}

func TestListModelsPageLimit(t *testing.T) {
	var u upstream
	n := 0
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		var items []string
		for range 120 {
			n++
			items = append(items, fmt.Sprintf(`{"id":"m-%d"}`, n))
		}
		jsonReply(w, 200, fmt.Sprintf(`{"data":[%s],"has_more":true,"last_id":"m-%d"}`, strings.Join(items, ","), n))
	})
	got, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Models) != 500 || !got.Truncated || len(u.query) != 5 {
		t.Fatalf("models = %d truncated = %v pages = %d", len(got.Models), got.Truncated, len(u.query))
	}
}

func TestListModelsStopsWhenPagingDoesNotMove(t *testing.T) {
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		jsonReply(w, 200, `{"data":[{"id":"a"}],"has_more":true,"last_id":"a"}`)
	})
	got, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
	if err != nil || ids(got.Models) != "a|" || len(u.query) != 2 {
		t.Fatalf("models = %+v pages = %d err = %v", got, len(u.query), err)
	}
}

// listErr is the user-facing message of a failed listing.
func listErr(t *testing.T, err error) string {
	t.Helper()
	var se *ServiceError
	if !errors.As(err, &se) || se.Status != http.StatusBadGateway {
		t.Fatalf("err = %#v", err)
	}
	return se.Msg
}

func TestListModelsFailures(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   []string
	}{
		{"200 without data", 200, `{"code":1000,"msg":"身份验证失败 ` + probeKey + `","success":false}`, []string{"服务拒绝了请求", "身份验证失败 ***"}},
		{"200 error object", 200, `{"error":{"code":"1000","message":"身份验证失败。"}}`, []string{"服务拒绝了请求", "身份验证失败。"}},
		{"401", 401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, []string{"密钥被拒绝", "invalid x-api-key", "改好密钥后会自动重新获取"}},
		{"403", 403, `forbidden`, []string{"密钥被拒绝", "forbidden"}},
		{"429", 429, `{"error":{"message":"余额不足"}}`, []string{"额度", "余额不足"}},
		{"500", 500, `{"error":"boom"}`, []string{"供应商服务出错", "boom"}},
		{"not json", 200, `<html>hello</html>`, []string{"返回的不是模型列表"}},
		{"redirect", 302, ``, []string{"状态码 302"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var u upstream
			s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 302 {
					w.Header().Set("Location", "https://elsewhere.example.com/v1/models")
				}
				jsonReply(w, tc.status, tc.body)
			})
			_, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
			msg := listErr(t, err)
			for _, w := range tc.want {
				if !strings.Contains(msg, w) {
					t.Fatalf("message %q lacks %q", msg, w)
				}
			}
			if strings.Contains(msg, probeKey) {
				t.Fatalf("key leaked: %q", msg)
			}
			if len(u.reqs) != 1 {
				t.Fatalf("requests = %d (a redirect must not be followed)", len(u.reqs))
			}
		})
	}
}

func TestListModelsWithoutListEndpoint(t *testing.T) {
	for _, status := range []int{404, 405} {
		var u upstream
		s := u.serve(t, func(w http.ResponseWriter, r *http.Request) { jsonReply(w, status, `{}`) })
		got, err := testProber().ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
		if err != nil || !got.Unsupported || len(got.Models) != 0 || got.Models == nil {
			t.Fatalf("%d: %+v %v", status, got, err)
		}
		if len(u.reqs) != 1 {
			t.Fatalf("third-party API tried %v", u.query)
		}
	}
}

func TestListModelsLocalFallsBackToOllamaTags(t *testing.T) {
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			jsonReply(w, 200, `{"models":[{"name":"qwen3-coder:30b","model":"qwen3-coder:30b"},{"name":"gpt-oss:20b"}]}`)
			return
		}
		http.NotFound(w, r)
	})
	got, err := testProber().ListModels(context.Background(), protocol.ProviderLocal, s.URL, localPlaceholderKey, protocol.KeyHeaderBoth)
	if err != nil || ids(got.Models) != "qwen3-coder:30b|,gpt-oss:20b|" || got.Unsupported {
		t.Fatalf("models = %+v err = %v", got, err)
	}
	if strings.Join(u.query, " ") != "/v1/models?limit=1000 /api/tags?" {
		t.Fatalf("requests = %v", u.query)
	}

	var bare upstream
	s = bare.serve(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	got, err = testProber().ListModels(context.Background(), protocol.ProviderLocal, s.URL, localPlaceholderKey, protocol.KeyHeaderBoth)
	if err != nil || !got.Unsupported {
		t.Fatalf("no tags either: %+v %v", got, err)
	}
}

func TestListModelsUnreachableAndTimeout(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	_, err = testProber().ListModels(context.Background(), protocol.ProviderAnthropic, "http://"+addr, probeKey, protocol.KeyHeaderBoth)
	if msg := listErr(t, err); !strings.Contains(msg, "连不上这个地址") {
		t.Fatalf("closed port: %q", msg)
	}

	release := make(chan struct{})
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) { <-release })
	defer close(release)
	p := newProber(100*time.Millisecond, time.Second)
	_, err = p.ListModels(context.Background(), protocol.ProviderAnthropic, s.URL, probeKey, protocol.KeyHeaderBoth)
	if msg := listErr(t, err); !strings.Contains(msg, "没有响应") {
		t.Fatalf("slow server: %q", msg)
	}
}

func TestProbeTest(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		reason protocol.ProviderTestReason
		want   string
	}{
		{"ok", 200, `{"type":"message","content":[{"type":"text","text":"h"}]}`, "", "可用"},
		{"401", 401, `{"error":{"type":"authentication_error","message":"bad key ` + probeKey + `"}}`, protocol.TestKeyRejected, "密钥被拒绝"},
		{"403", 403, `{}`, protocol.TestKeyRejected, "密钥被拒绝"},
		{"400 model", 400, `{"error":{"code":"1211","message":"[1211] 模型不存在，请检查模型代码"}}`, protocol.TestModelNotFound, "模型不存在"},
		{"400 model en", 400, `{"type":"error","error":{"type":"invalid_request_error","message":"model: claude-x"}}`, protocol.TestModelNotFound, "没有这个模型"},
		{"400 other", 400, `{"error":{"message":"max_tokens too small"}}`, protocol.TestBadResponse, "max_tokens too small"},
		{"404 not_found_error", 404, `{"type":"error","error":{"type":"not_found_error","message":"model: claude-x"}}`, protocol.TestModelNotFound, "没有这个模型"},
		{"404 other", 404, `404 page not found`, protocol.TestNotFound, "没有 Messages 接口"},
		{"429", 429, `{"error":{"message":"余额不足"}}`, protocol.TestRateLimited, "余额不足"},
		{"500", 500, `{"error":{"message":"upstream exploded"}}`, protocol.TestServerError, "upstream exploded"},
		{"not json", 302, `<html>`, protocol.TestBadResponse, "状态码 302"},
		{"200 error", 200, `{"error":{"message":"欠费"}}`, protocol.TestBadResponse, "欠费"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var u upstream
			s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 302 {
					w.Header().Set("Location", "https://elsewhere.example.com/")
				}
				jsonReply(w, tc.status, tc.body)
			})
			var logs bytes.Buffer
			log.SetOutput(&logs)
			defer log.SetOutput(io.Discard)
			got := testProber().Test(context.Background(), s.URL+"/", probeKey, protocol.KeyHeaderBoth, protocol.ProtocolAnthropic, "glm-5.4")
			if got.OK != (tc.reason == "") || got.Reason != tc.reason || !strings.Contains(got.Message, tc.want) {
				t.Fatalf("result = %+v", got)
			}
			if strings.Contains(got.Message, probeKey) || strings.Contains(logs.String(), probeKey) {
				t.Fatalf("key leaked: %+v %q", got, logs.String())
			}
			if len(u.reqs) != 1 {
				t.Fatalf("requests = %d", len(u.reqs))
			}
			r := u.reqs[0]
			if r.Method != "POST" || r.URL.Path != "/v1/messages" || r.Header.Get("x-api-key") != probeKey ||
				r.Header.Get("Authorization") != "Bearer "+probeKey || r.Header.Get("anthropic-version") != "2023-06-01" {
				t.Fatalf("request = %s %s %v", r.Method, r.URL.Path, r.Header)
			}
		})
	}
}

func TestProbeTestBody(t *testing.T) {
	var body map[string]any
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		time.Sleep(20 * time.Millisecond)
		jsonReply(w, 200, `{"type":"message"}`)
	})
	got := testProber().Test(context.Background(), s.URL, probeKey, protocol.KeyHeaderBoth, protocol.ProtocolAnthropic, "glm-5.4")
	if !got.OK || got.LatencyMS < 20 || got.Message == "" {
		t.Fatalf("result = %+v", got)
	}
	b, _ := json.Marshal(body)
	if string(b) != `{"max_tokens":1,"messages":[{"content":"hi","role":"user"}],"model":"glm-5.4"}` {
		t.Fatalf("body = %s", b)
	}
}

func TestProbeTestUnreachableAndTimeout(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	if got := testProber().Test(context.Background(), "http://"+addr, probeKey, protocol.KeyHeaderBoth, protocol.ProtocolAnthropic, "m"); got.OK || got.Reason != protocol.TestUnreachable {
		t.Fatalf("closed port: %+v", got)
	}

	release := make(chan struct{})
	var u upstream
	s := u.serve(t, func(w http.ResponseWriter, r *http.Request) { <-release })
	defer close(release)
	got := newProber(time.Second, 100*time.Millisecond).Test(context.Background(), s.URL, probeKey, protocol.KeyHeaderBoth, protocol.ProtocolAnthropic, "m")
	if got.OK || got.Reason != protocol.TestTimeout || !strings.Contains(got.Message, "没有响应") {
		t.Fatalf("slow server: %+v", got)
	}
}

func TestRedactAndCut(t *testing.T) {
	long := strings.Repeat("错", 300)
	cases := []struct{ in, key, want string }{
		{"bad " + probeKey + " again " + probeKey, probeKey, "bad *** again ***"},
		{"  a \n\t b  ", probeKey, "a b"},
		{"no key", "", "no key"},
		{long, probeKey, strings.Repeat("错", 200) + "…"},
	}
	for _, tc := range cases {
		if got := redact(tc.in, tc.key); got != tc.want {
			t.Fatalf("redact(%q) = %q", tc.in, got)
		}
	}
}
