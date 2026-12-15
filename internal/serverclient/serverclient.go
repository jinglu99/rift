// Package serverclient is riftd's client for rift-server: join, registration, identity tokens, device list.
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
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// Identity is what a device keeps after joining; it holds the device credential, so the file is 0600.
type Identity struct {
	ServerURL        string `json:"server_url"`
	DeviceCredential string `json:"device_credential"`
	ServerPubkey     string `json:"server_pubkey"`
	UserID           string `json:"user_id"`
	UserName         string `json:"user_name"`
}

func (id Identity) Pubkey() (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(id.ServerPubkey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("identity has an invalid server public key")
	}
	return ed25519.PublicKey(b), nil
}

func LoadIdentity(path string) (Identity, error) {
	var id Identity
	b, err := os.ReadFile(path)
	if err != nil {
		return id, fmt.Errorf("read identity: %w", err)
	}
	if err := json.Unmarshal(b, &id); err != nil {
		return id, fmt.Errorf("parse identity %s: %w", path, err)
	}
	return id, nil
}

func SaveIdentity(path string, id Identity) error {
	b, _ := json.MarshalIndent(id, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return fmt.Errorf("write identity: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write identity: %w", err)
	}
	return nil
}

// ParseJoin splits `<server url>#<code>` from a join command.
func ParseJoin(s string) (serverURL, code string, err error) {
	serverURL, code, ok := strings.Cut(strings.TrimSpace(s), "#")
	if !ok || code == "" || !(strings.HasPrefix(serverURL, "http://") || strings.HasPrefix(serverURL, "https://")) {
		return "", "", errors.New("加入命令格式不对，应为 <服务端地址>#<加入码>")
	}
	return strings.TrimRight(serverURL, "/"), code, nil
}

// ParseJoinLink reads the phone join link `rift://join?server=<url>&code=<code>`.
func ParseJoinLink(s string) (serverURL, code string, err error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Scheme != "rift" || u.Host != "join" {
		return "", "", errors.New("加入链接格式不对，请重新扫描电脑上的二维码")
	}
	return ParseJoin(u.Query().Get("server") + "#" + u.Query().Get("code"))
}

// ErrUnreachable means rift-server did not answer at all.
var ErrUnreachable = errors.New("连不上服务端")

// StatusError is a non-2xx answer from rift-server, carrying its user-facing message.
type StatusError struct {
	Status  int
	Message string
}

func (e *StatusError) Error() string { return fmt.Sprintf("rift-server %d: %s", e.Status, e.Message) }

type Client struct {
	hc  *http.Client
	now func() time.Time

	mu       sync.Mutex
	id       Identity
	tok      string
	tokIssue time.Time
	tokExp   time.Time
}

func New(id Identity, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{id: id, hc: hc, now: time.Now}
}

func call(ctx context.Context, hc *http.Client, method, url, cred string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, r)
	if err != nil {
		return fmt.Errorf("rift-server request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cred != "" {
		req.Header.Set("Authorization", "Bearer "+cred)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("%w：%w", ErrUnreachable, err)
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

// Join redeems a join code; the caller saves the identity and uses the auth key once.
func Join(ctx context.Context, hc *http.Client, serverURL, code string) (Identity, string, error) {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	var resp protocol.JoinResponse
	if err := call(ctx, hc, http.MethodPost, serverURL+"/v1/join", "", protocol.JoinRequest{Code: code}, &resp); err != nil {
		return Identity{}, "", err
	}
	return Identity{ServerURL: serverURL, DeviceCredential: resp.DeviceCredential, ServerPubkey: resp.ServerPubkey,
		UserID: resp.UserID, UserName: resp.UserName}, resp.AuthKey, nil
}

func (c *Client) Identity() Identity {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.id
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	id := c.Identity()
	return call(ctx, c.hc, method, id.ServerURL+path, id.DeviceCredential, body, out)
}

func (c *Client) Register(ctx context.Context, r protocol.RegisterDeviceRequest) error {
	return c.do(ctx, http.MethodPost, "/v1/devices/register", r, nil)
}

func (c *Client) Devices(ctx context.Context) ([]protocol.ServerDevice, error) {
	var out []protocol.ServerDevice
	err := c.do(ctx, http.MethodGet, "/v1/devices", nil, &out)
	return out, err
}

func (c *Client) JoinCommand(ctx context.Context, kind string) (protocol.JoinCommandResponse, error) {
	var out protocol.JoinCommandResponse
	err := c.do(ctx, http.MethodPost, "/v1/join-codes", protocol.JoinCommandRequest{Kind: kind}, &out)
	return out, err
}

// Token returns a valid identity token, renewing it once half its lifetime has passed.
// If renewal fails the cached token is used until it expires, so a server outage does not cut devices off.
func (c *Client) Token(ctx context.Context) (string, error) {
	c.mu.Lock()
	tok, issued, exp := c.tok, c.tokIssue, c.tokExp
	c.mu.Unlock()
	now := c.now()
	if tok != "" && now.Before(issued.Add(exp.Sub(issued)/2)) {
		return tok, nil
	}
	var resp protocol.TokenResponse
	err := c.do(ctx, http.MethodPost, "/v1/token", nil, &resp)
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
