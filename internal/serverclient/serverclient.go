// Package serverclient is riftd's client for rift-server: login, registration, identity tokens, trust snapshots.
package serverclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// Saved is what a device keeps after logging in; it holds the device credential, so the file is 0600.
type Saved struct {
	ServerURL        string           `json:"server_url"`
	DeviceID         string           `json:"device_id"`
	DeviceCredential string           `json:"device_credential"`
	ServerPubkey     string           `json:"server_pubkey"`
	Account          protocol.Account `json:"account"`
}

func (s Saved) Pubkey() (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(s.ServerPubkey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("登录信息里的服务端公钥无效")
	}
	return ed25519.PublicKey(b), nil
}

// LoadJSON reads a file written by SaveJSON.
func LoadJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

// SaveJSON writes v atomically with mode 0600.
func SaveJSON(path string, v any) error {
	b, _ := json.MarshalIndent(v, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// CheckServerURL accepts only https, except for loopback and private-network IPs, and drops a trailing slash.
// Host names stay https-only even when they resolve to a private address (decision 0063).
func CheckServerURL(s string) (string, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("服务端地址格式不对，应为 https://…")
	}
	switch u.Scheme {
	case "https":
		return s, nil
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); host == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsPrivate())) {
			return s, nil
		}
		return "", errors.New("服务端地址要以 https:// 开头（局域网地址可以用 http://）")
	}
	return "", errors.New("服务端地址格式不对，应为 https://…")
}

// ParseInviteLink splits an invite link `<server>/invite/<code>`.
func ParseInviteLink(s string) (serverURL, code string, err error) {
	s = strings.TrimSpace(s)
	i := strings.LastIndex(s, "/invite/")
	if i < 0 {
		return "", "", errors.New("邀请链接格式不对，请向管理员重新要一个")
	}
	code = strings.TrimRight(s[i+len("/invite/"):], "/")
	if code == "" || strings.ContainsAny(code, "/?#") {
		return "", "", errors.New("邀请链接格式不对，请向管理员重新要一个")
	}
	if serverURL, err = CheckServerURL(s[:i]); err != nil {
		return "", "", err
	}
	return serverURL, code, nil
}

// ParseLoginLink splits a one-time login link `<server>#<code>` from an install command.
func ParseLoginLink(s string) (serverURL, code string, err error) {
	serverURL, code, ok := strings.Cut(strings.TrimSpace(s), "#")
	if !ok || code == "" {
		return "", "", errors.New("登录码格式不对，应为 <服务端地址>#<登录码>")
	}
	if serverURL, err = CheckServerURL(serverURL); err != nil {
		return "", "", err
	}
	return serverURL, code, nil
}

// ErrUnreachable means rift-server did not answer at all.
var ErrUnreachable = errors.New("连不上服务端")

// StatusError is a non-2xx answer from rift-server, carrying its user-facing message.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string { return fmt.Sprintf("rift-server %d: %s", e.Status, e.Message) }

// HTTPStatus lets callers outside this package pass the server's status and message on.
func (e *StatusError) HTTPStatus() int { return e.Status }

// UserMessage is rift-server's own user-facing explanation.
func (e *StatusError) UserMessage() string { return e.Message }

// IsUnauthorized reports whether rift-server rejected the device credential.
func IsUnauthorized(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Status == http.StatusUnauthorized
}

func newRequest(ctx context.Context, method, url, cred string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, fmt.Errorf("rift-server request: %w", err)
	}
	if cred != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
	return req, nil
}

// do never puts the transport error in the message: an invite link carries its code in the URL.
func do(hc *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := hc.Do(req)
	if err != nil {
		return nil, ErrUnreachable
	}
	return resp, nil
}

func call(ctx context.Context, hc *http.Client, method, url, cred string, body, out any) error {
	return callHeaders(ctx, hc, method, url, cred, nil, body, out)
}

func callHeaders(ctx context.Context, hc *http.Client, method, url, cred string, headers map[string]string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := newRequest(ctx, method, url, cred, r)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := do(hc, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e protocol.ErrorResponse
		_ = json.Unmarshal(raw, &e)
		return &StatusError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("rift-server response: %w", err)
		}
	}
	return nil
}

func defaultHTTP(hc *http.Client) *http.Client {
	if hc == nil {
		return &http.Client{Timeout: 30 * time.Second}
	}
	return hc
}

func saved(serverURL string, resp protocol.LoginResponse) Saved {
	return Saved{ServerURL: serverURL, DeviceID: resp.DeviceID, DeviceCredential: resp.DeviceCredential,
		ServerPubkey: resp.ServerPubkey, Account: resp.Account}
}

// ServerInfo asks rift-server which connectivity capabilities (tailnet, relay) it provides.
func ServerInfo(ctx context.Context, hc *http.Client, serverURL string) (protocol.ServerInfo, error) {
	var out protocol.ServerInfo
	err := call(ctx, defaultHTTP(hc), http.MethodGet, serverURL+"/v1/server-info", "", nil, &out)
	return out, err
}

// Login signs this device in; the caller uses the auth key once and saves the result only after tailnet is up.
func Login(ctx context.Context, hc *http.Client, serverURL string, req protocol.LoginRequest) (Saved, string, error) {
	var resp protocol.LoginResponse
	if err := call(ctx, defaultHTTP(hc), http.MethodPost, serverURL+"/v1/login", "", req, &resp); err != nil {
		return Saved{}, "", err
	}
	return saved(serverURL, resp), resp.AuthKey, nil
}

// AcceptInvite creates the account and signs this device in with it.
func AcceptInvite(ctx context.Context, hc *http.Client, serverURL, code string, req protocol.AcceptInviteRequest) (Saved, string, error) {
	var resp protocol.AcceptInviteResponse
	if err := call(ctx, defaultHTTP(hc), http.MethodPost, serverURL+"/v1/invites/"+url.PathEscape(code)+"/accept", "", req, &resp); err != nil {
		return Saved{}, "", err
	}
	if resp.Login == nil {
		return Saved{}, "", errors.New("服务端没有为这台设备登录")
	}
	return saved(serverURL, *resp.Login), resp.Login.AuthKey, nil
}

type Client struct {
	hc  *http.Client
	now func() time.Time

	mu       sync.Mutex
	saved    Saved
	tok      string
	tokIssue time.Time
	tokExp   time.Time
}

// NewHTTP is an HTTP client that gives up a connection on which nothing arrives for idle, nor within answer after asking
// the other end. HTTP/2 sends every request over the same one, so all of them would fail until the system gives it up,
// which takes a quarter of an hour (decision 0244).
func NewHTTP(idle, answer time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.HTTP2 = &http.HTTP2Config{SendPingTimeout: idle, PingTimeout: answer}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}

func New(s Saved, hc *http.Client) *Client {
	if hc == nil {
		hc = NewHTTP(15*time.Second, 20*time.Second)
	}
	return &Client{saved: s, hc: hc, now: time.Now}
}

// HTTP returns the client's underlying HTTP client.
func (c *Client) HTTP() *http.Client { return c.hc }

func (c *Client) Saved() Saved {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saved
}

func (c *Client) SetAccount(a protocol.Account) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.saved.Account = a
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	s := c.Saved()
	return call(ctx, c.hc, method, s.ServerURL+path, s.DeviceCredential, body, out)
}

func (c *Client) Register(ctx context.Context, nodeID string) error {
	return c.do(ctx, http.MethodPost, "/v1/devices/register", protocol.RegisterDeviceRequest{NodeID: nodeID}, nil)
}

// ServerInfo fetches the server's advertised connectivity capabilities.
func (c *Client) ServerInfo(ctx context.Context) (protocol.ServerInfo, error) {
	s := c.Saved()
	return ServerInfo(ctx, c.hc, s.ServerURL)
}

// TailnetKey requests a fresh one-time tailnet auth key for this already-logged-in device.
func (c *Client) TailnetKey(ctx context.Context) (string, error) {
	var out protocol.TailnetKeyResponse
	if err := c.do(ctx, http.MethodPost, "/v1/devices/self/tailnet-key", nil, &out); err != nil {
		return "", err
	}
	return out.AuthKey, nil
}

func (c *Client) Trust(ctx context.Context) (protocol.Trust, error) {
	var out protocol.Trust
	err := c.do(ctx, http.MethodGet, "/v1/trust", nil, &out)
	return out, err
}

func (c *Client) Account(ctx context.Context) (protocol.Account, error) {
	var out protocol.Account
	err := c.do(ctx, http.MethodGet, "/v1/account", nil, &out)
	return out, err
}

func (c *Client) AccessibleDevices(ctx context.Context) ([]protocol.AccessibleDevice, error) {
	var out []protocol.AccessibleDevice
	err := c.do(ctx, http.MethodGet, "/v1/accessible-devices", nil, &out)
	return out, err
}

// CreateDelegation lets execDeviceID run agents on agentDeviceID for this device's user (decision 0072).
func (c *Client) CreateDelegation(ctx context.Context, execDeviceID, agentDeviceID string) error {
	return c.do(ctx, http.MethodPost, "/v1/delegations", protocol.CreateDelegationRequest{ExecDeviceID: execDeviceID, AgentDeviceID: agentDeviceID}, nil)
}

// DelegationToken asks for a short-lived token to act for userID on agentDeviceID from this execution device.
func (c *Client) DelegationToken(ctx context.Context, userID, agentDeviceID string) (protocol.DelegationTokenResponse, error) {
	var out protocol.DelegationTokenResponse
	err := c.do(ctx, http.MethodPost, "/v1/delegation-token", protocol.DelegationTokenRequest{UserID: userID, AgentDeviceID: agentDeviceID}, &out)
	return out, err
}

// Providers fetches the account's provider metadata and explicit routes; there are never keys in it.
func (c *Client) Providers(ctx context.Context) (protocol.ProvidersResponse, error) {
	var out protocol.ProvidersResponse
	err := c.do(ctx, http.MethodGet, "/v1/providers", nil, &out)
	return out, err
}

// PutProvider creates (Revision 0) or updates one provider's non-secret config.
func (c *Client) PutProvider(ctx context.Context, p protocol.ProviderConfig) (protocol.ProviderConfig, error) {
	var out protocol.ProviderConfig
	err := c.do(ctx, http.MethodPut, "/v1/providers/"+url.PathEscape(p.ID), p, &out)
	return out, err
}

func (c *Client) DeleteProvider(ctx context.Context, id string, revision int64) error {
	return c.do(ctx, http.MethodDelete, "/v1/providers/"+url.PathEscape(id)+"?revision="+strconv.FormatInt(revision, 10), nil, nil)
}

// EnvVars fetches what the server knows of the account's variables; there are never values in it.
// AgentPrefs reads the account's model settings per agent.
func (c *Client) AgentPrefs(ctx context.Context) (protocol.AgentPrefsResponse, error) {
	var out protocol.AgentPrefsResponse
	err := c.do(ctx, http.MethodGet, "/v1/agent-prefs", nil, &out)
	return out, err
}

func (c *Client) PutAgentPrefs(ctx context.Context, agent protocol.AgentKind, req protocol.SaveAgentPrefsRequest) (protocol.AgentPrefs, error) {
	var out protocol.AgentPrefs
	err := c.do(ctx, http.MethodPut, "/v1/agent-prefs/"+url.PathEscape(string(agent)), req, &out)
	return out, err
}

func (c *Client) EnvVars(ctx context.Context) (protocol.EnvVarsResponse, error) {
	var out protocol.EnvVarsResponse
	err := c.do(ctx, http.MethodGet, "/v1/env-vars", nil, &out)
	return out, err
}

// PutEnvVar creates (Revision 0) or updates what the server knows of one variable.
func (c *Client) PutEnvVar(ctx context.Context, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	var out protocol.EnvVarMeta
	err := c.do(ctx, http.MethodPut, "/v1/env-vars/"+url.PathEscape(v.ID), v, &out)
	return out, err
}

// ReplaceEnvVar puts v in the place of variable id at revision, both steps or neither.
func (c *Client) ReplaceEnvVar(ctx context.Context, id string, revision int64, v protocol.EnvVarMeta) (protocol.EnvVarMeta, error) {
	var out protocol.EnvVarMeta
	err := c.do(ctx, http.MethodPost, "/v1/env-vars/"+url.PathEscape(id)+"/replace?revision="+strconv.FormatInt(revision, 10), v, &out)
	return out, err
}

func (c *Client) DeleteEnvVar(ctx context.Context, id string, revision int64) error {
	return c.do(ctx, http.MethodDelete, "/v1/env-vars/"+url.PathEscape(id)+"?revision="+strconv.FormatInt(revision, 10), nil, nil)
}

// PutEnvVarHeld reports which revisions this device holds, for the other devices to show.
func (c *Client) PutEnvVarHeld(ctx context.Context, h protocol.EnvVarHeld) error {
	return c.do(ctx, http.MethodPut, "/v1/env-vars-held", h, nil)
}

// PutProviderRoute sets one device's route; an empty Mode returns it to the derived default.
func (c *Client) PutProviderRoute(ctx context.Context, r protocol.ProviderDeviceRoute) error {
	return c.do(ctx, http.MethodPut, "/v1/provider-routes", r, nil)
}

// Logout revokes this device's credential on the server.
func (c *Client) Logout(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/logout", nil, nil)
}

// Token returns a valid identity token, renewing it once half its lifetime has passed.
// If renewal fails the cached token is used until it expires, so a server outage does not cut devices off.
func (c *Client) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	tok, issued, exp := c.tok, c.tokIssue, c.tokExp
	c.mu.Unlock()
	// The wall clock decides: the monotonic one stops during system sleep, so by it a token issued before a long
	// sleep still looks fresh long after it expired.
	now := c.now().Round(0)
	if tok != "" && now.Before(issued.Add(exp.Sub(issued)/2)) {
		return tok, nil
	}
	var resp protocol.TokenResponse
	s := c.Saved()
	err := callHeaders(ctx, c.hc, http.MethodPost, s.ServerURL+"/v1/token", s.DeviceCredential,
		map[string]string{"X-Rift-Protocol": strconv.Itoa(protocol.MinVersion)}, nil, &resp)
	if err == nil {
		var t time.Time
		t, err = time.Parse(time.RFC3339, resp.ExpiresAt)
		if err == nil {
			c.mu.Lock()
			c.tok, c.tokIssue, c.tokExp = resp.Token, now, t
			c.mu.Unlock()
			return resp.Token, nil
		}
	}
	if tok != "" && now.Before(exp) {
		return tok, nil
	}
	return "", fmt.Errorf("拿不到身份令牌：%w", err)
}

// TokenExpiry is when the cached identity token expires; zero before the first token.
func (c *Client) TokenExpiry() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.tokExp
}

// Forward relays one whitelisted account request to rift-server /v1/<rest> with this device's credential.
func (c *Client) Forward(w http.ResponseWriter, r *http.Request, rest string) {
	if !protocol.AccountForwardAllowed(r.Method, rest) {
		writeError(w, http.StatusNotFound, "不支持转发这个请求")
		return
	}
	s := c.Saved()
	u := s.ServerURL + "/v1/" + rest
	if r.URL.RawQuery != "" {
		u += "?" + r.URL.RawQuery
	}
	req, err := newRequest(r.Context(), r.Method, u, s.DeviceCredential, http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "请求无效")
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	resp, err := do(c.hc, req)
	if err != nil {
		writeError(w, http.StatusBadGateway, "服务端暂时连不上，请稍后再试")
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 4<<20))
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Error: msg})
}
