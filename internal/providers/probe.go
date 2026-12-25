package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"rift/internal/netproxy"
	"rift/internal/protocol"
)

const (
	listTimeout   = 15 * time.Second
	testTimeout   = 30 * time.Second
	maxListPages  = 5
	maxListed     = 500
	maxRawRunes   = 200
	maxListBody   = 4 << 20
	maxTestBody   = 64 << 10
	anthropicVers = "2023-06-01"
)

// Prober asks a provider for its models or sends it one tiny message, from this device only (decision 0084).
type Prober struct {
	client      *http.Client
	listTimeout time.Duration
	testTimeout time.Duration
}

// NewProber is the production prober: 15 seconds to list, 30 to test.
func NewProber() *Prober { return newProber(listTimeout, testTimeout) }

func newProber(list, test time.Duration) *Prober {
	return &Prober{
		client: &http.Client{
			Transport: http.DefaultTransport.(*http.Transport).Clone(),
			// x-api-key survives Go's cross-host redirects, so a redirect could hand the key to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		listTimeout: list,
		testTimeout: test,
	}
}

const (
	messagesPath  = "/v1/messages"
	responsesPath = "/v1/responses"
)

func endpoint(base, path string) string {
	return strings.TrimRight(strings.TrimSpace(base), "/") + path
}

// carryKey puts key in the headers how names; a request must not also carry a credential from elsewhere.
func carryKey(h http.Header, how protocol.KeyHeader, key string) {
	h.Del("x-api-key")
	h.Del("Authorization")
	if how != protocol.KeyHeaderBearer {
		h.Set("x-api-key", key)
	}
	if how != protocol.KeyHeaderAPIKey {
		h.Set("Authorization", "Bearer "+key)
	}
}

func (p *Prober) send(ctx context.Context, method, target, key string, how protocol.KeyHeader, body []byte, limit int64) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return 0, nil, err
	}
	carryKey(req.Header, how, key)
	req.Header.Set("anthropic-version", anthropicVers)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	return resp.StatusCode, b, err
}

func timedOut(ctx context.Context, err error) bool {
	var ne interface{ Timeout() bool }
	return errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout())
}

func seconds(d time.Duration) int64 { return int64((d + time.Second - 1) / time.Second) }

// upstreamMsg is the provider's own words in an error body, in the shapes Anthropic, OpenAI and Zhipu use.
type upstreamMsg struct {
	Error   json.RawMessage `json:"error"`
	Msg     string          `json:"msg"`
	Message string          `json:"message"`
}

type upstreamErr struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// said pulls a human message out of a body, falling back to the text itself when it is not JSON; errType is error.type.
func said(body []byte) (text, errType string) {
	var m upstreamMsg
	if json.Unmarshal(body, &m) != nil {
		return string(body), ""
	}
	var e upstreamErr
	var s string
	switch {
	case json.Unmarshal(m.Error, &e) == nil && e.Message != "":
		return e.Message, e.Type
	case json.Unmarshal(m.Error, &s) == nil && s != "":
		return s, ""
	case m.Msg != "":
		return m.Msg, e.Type
	case m.Message != "":
		return m.Message, e.Type
	}
	return "", e.Type
}

const oneHeaderHint = "这个服务不接受同时用两种方式发送密钥，请把「密钥发送方式」改成「仅 x-api-key」再试"

// refusesBoth recognises a gateway that turned the request down for carrying the key twice.
func refusesBoth(how protocol.KeyHeader, status int, body []byte) bool {
	if how != protocol.KeyHeaderBoth || status/100 != 4 {
		return false
	}
	s := bytes.ToLower(body)
	return bytes.Contains(s, []byte("conflict")) && (bytes.Contains(s, []byte("credential")) ||
		bytes.Contains(s, []byte("api-key")) || bytes.Contains(s, []byte("authorization")))
}

// redact masks the key, folds whitespace so the text stays on one line, and cuts it to 200 characters.
func redact(s, key string) string {
	if key != "" {
		s = strings.ReplaceAll(s, key, "***")
	}
	s = strings.Join(strings.Fields(s), " ")
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	if utf8.RuneCountInString(s) > maxRawRunes {
		s = string([]rune(s)[:maxRawRunes]) + "…"
	}
	return s
}

// withQuote adds the provider's words on a second line the window shows smaller.
func withQuote(msg, label, raw, tail string) string {
	second := ""
	if raw != "" {
		second = label + raw
		if !strings.HasSuffix(raw, "。") && !strings.HasSuffix(raw, ".") {
			second += "。"
		}
	}
	second += tail
	if second == "" {
		return msg
	}
	return msg + "\n" + second
}

func listFailed(msg string) error { return &ServiceError{http.StatusBadGateway, msg} }

type modelPage struct {
	Data *[]struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"data"`
	HasMore      bool   `json:"has_more"`
	HasMoreCamel bool   `json:"hasMore"`
	LastID       string `json:"last_id"`
	LastIDCamel  string `json:"lastId"`
}

type ollamaTags struct {
	Models *[]struct {
		Name string `json:"name"`
	} `json:"models"`
}

// ListModels reads the provider's model list, following pages; a provider without one answers Unsupported.
func (p *Prober) ListModels(ctx context.Context, kind protocol.ProviderKind, base, key string, how protocol.KeyHeader) (protocol.ProviderModelsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, p.listTimeout)
	defer cancel()
	out := protocol.ProviderModelsResponse{Models: []protocol.ModelInfo{}}
	seen := map[string]bool{}
	after := ""
	for page := 0; ; page++ {
		if page == maxListPages {
			out.Truncated = true
			return out, nil
		}
		q := url.Values{"limit": {"1000"}}
		if after != "" {
			q.Set("after_id", after)
		}
		status, body, err := p.send(ctx, http.MethodGet, endpoint(base, "/v1/models")+"?"+q.Encode(), key, how, nil, maxListBody)
		if err != nil {
			return out, p.unreachable(ctx, err)
		}
		if page == 0 && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) {
			if kind == protocol.ProviderLocal {
				return p.ollama(ctx, base, key, how)
			}
			out.Unsupported = true
			return out, nil
		}
		if err := listStatus(status, body, key, how); err != nil {
			return out, err
		}
		var pg modelPage
		if json.Unmarshal(body, &pg) != nil {
			return out, listFailed("返回的不是模型列表，请检查服务地址")
		}
		if pg.Data == nil {
			raw, _ := said(body)
			return out, listFailed(withQuote("服务拒绝了请求，没能获取模型列表", "服务返回：", redact(raw, key), ""))
		}
		for _, m := range *pg.Data {
			if m.ID == "" || seen[m.ID] {
				continue
			}
			if len(out.Models) == maxListed {
				out.Truncated = true
				return out, nil
			}
			seen[m.ID] = true
			out.Models = append(out.Models, protocol.ModelInfo{ID: m.ID, Name: m.DisplayName})
		}
		next := pg.LastID
		if next == "" {
			next = pg.LastIDCamel
		}
		if !(pg.HasMore || pg.HasMoreCamel) || next == "" || next == after {
			return out, nil
		}
		after = next
	}
}

// noWay says whether it was the proxy or the address that could not be reached.
func noWay(err error) string {
	if why := netproxy.Explain(err); why != "" {
		return why
	}
	return "连不上这个地址"
}

func (p *Prober) unreachable(ctx context.Context, err error) error {
	if timedOut(ctx, err) {
		return listFailed(fmt.Sprintf("等了 %d 秒没有响应", seconds(p.listTimeout)))
	}
	return listFailed(noWay(err))
}

// listStatus explains a non-2xx answer to the list request.
func listStatus(status int, body []byte, key string, how protocol.KeyHeader) error {
	if status/100 == 2 {
		return nil
	}
	raw, _ := said(body)
	raw = redact(raw, key)
	switch {
	case refusesBoth(how, status, body):
		return listFailed(withQuote(oneHeaderHint, "服务返回：", raw, ""))
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return listFailed(withQuote("密钥被拒绝，没能获取模型列表", "服务返回：", raw, "改好密钥后会自动重新获取。"))
	case status == http.StatusTooManyRequests:
		return listFailed(withQuote("请求太频繁或额度用完，没能获取模型列表", "服务返回：", raw, ""))
	case status >= 500:
		return listFailed(withQuote("供应商服务出错，没能获取模型列表", "服务返回：", raw, ""))
	case status/100 == 4 && json.Valid(body):
		return listFailed(withQuote(fmt.Sprintf("供应商拒绝了这个请求（状态码 %d）", status), "服务返回：", raw, ""))
	}
	return listFailed(fmt.Sprintf("供应商返回了看不懂的内容（状态码 %d）", status))
}

// ollama is the fallback for local models whose server has no /v1/models.
func (p *Prober) ollama(ctx context.Context, base, key string, how protocol.KeyHeader) (protocol.ProviderModelsResponse, error) {
	out := protocol.ProviderModelsResponse{Models: []protocol.ModelInfo{}}
	status, body, err := p.send(ctx, http.MethodGet, endpoint(base, "/api/tags"), key, how, nil, maxListBody)
	if err != nil {
		return out, p.unreachable(ctx, err)
	}
	var tags ollamaTags
	if status != http.StatusOK || json.Unmarshal(body, &tags) != nil || tags.Models == nil {
		out.Unsupported = true
		return out, nil
	}
	seen := map[string]bool{}
	for _, m := range *tags.Models {
		if m.Name == "" || seen[m.Name] {
			continue
		}
		if len(out.Models) == maxListed {
			out.Truncated = true
			break
		}
		seen[m.Name] = true
		out.Models = append(out.Models, protocol.ModelInfo{ID: m.Name})
	}
	return out, nil
}

// Test sends the shortest possible message; every outcome, including a failure, is a result for the user.
func (p *Prober) Test(ctx context.Context, base, key string, how protocol.KeyHeader, speak protocol.ModelProtocol, model string) protocol.ProviderTestResult {
	ctx, cancel := context.WithTimeout(ctx, p.testTimeout)
	defer cancel()
	path, noPath := messagesPath, "地址不对：这个地址下没有 Messages 接口"
	ask := map[string]any{
		"model":      model,
		"max_tokens": 1,
		"messages":   []map[string]string{{"role": "user", "content": "hi"}},
	}
	if speak == protocol.ProtocolResponses {
		path, noPath = responsesPath, "地址不对：这个地址下没有 Responses 接口"
		// 16 is the fewest tokens OpenAI takes. The message is a list because some gateways take no plain text there.
		ask = map[string]any{
			"model":             model,
			"max_output_tokens": 16,
			"store":             false,
			"input":             []map[string]any{{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": "hi"}}}},
		}
	}
	body, _ := json.Marshal(ask)
	start := time.Now()
	status, resp, err := p.send(ctx, http.MethodPost, endpoint(base, path), key, how, body, maxTestBody)
	took := time.Since(start)
	if err != nil {
		if timedOut(ctx, err) {
			return failed(protocol.TestTimeout, fmt.Sprintf("等了 %d 秒没有响应", seconds(p.testTimeout)))
		}
		return failed(protocol.TestUnreachable, noWay(err))
	}
	text, errType := said(resp)
	raw := redact(text, key)
	quote := func(reason protocol.ProviderTestReason, msg string) protocol.ProviderTestResult {
		return failed(reason, withQuote(msg, "供应商原话：", raw, ""))
	}
	var m upstreamMsg
	jsonOK := json.Unmarshal(resp, &m) == nil
	switch {
	case status/100 == 2 && jsonOK && len(m.Error) > 0 && string(m.Error) != "null":
		return quote(protocol.TestBadResponse, "供应商拒绝了这个请求")
	case status/100 == 2:
		ms := max(took.Milliseconds(), 1)
		return protocol.ProviderTestResult{OK: true, LatencyMS: ms, Message: fmt.Sprintf("可用 · %.1f 秒", float64(ms)/1000)}
	case refusesBoth(how, status, resp):
		return quote(protocol.TestBadResponse, oneHeaderHint)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return quote(protocol.TestKeyRejected, "密钥被拒绝，请检查密钥")
	case status == http.StatusBadRequest && mentionsModel(text):
		return quote(protocol.TestModelNotFound, "没有这个模型，请检查模型名")
	case status == http.StatusNotFound && errType == "not_found_error":
		return quote(protocol.TestModelNotFound, "没有这个模型，请检查模型名")
	case status == http.StatusNotFound:
		return failed(protocol.TestNotFound, noPath)
	case status == http.StatusTooManyRequests:
		return quote(protocol.TestRateLimited, "请求太频繁或额度用完")
	case status >= 500:
		return quote(protocol.TestServerError, "供应商服务出错")
	case status/100 == 4 && jsonOK:
		return quote(protocol.TestBadResponse, fmt.Sprintf("供应商拒绝了这个请求（状态码 %d）", status))
	}
	return failed(protocol.TestBadResponse, fmt.Sprintf("供应商返回了看不懂的内容（状态码 %d）", status))
}

func failed(reason protocol.ProviderTestReason, msg string) protocol.ProviderTestResult {
	return protocol.ProviderTestResult{Reason: reason, Message: msg}
}

func mentionsModel(s string) bool {
	return strings.Contains(strings.ToLower(s), "model") || strings.Contains(s, "模型")
}
