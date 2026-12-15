// Package tsapi is the small slice of the Tailscale API rift-server needs: tagged auth keys, device deletion and the tailnet policy.
package tsapi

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
	"sync"
	"time"
)

// DefaultBase is the public Tailscale API.
const DefaultBase = "https://api.tailscale.com"

// ErrConflict means the policy changed since it was read.
var ErrConflict = errors.New("tailnet policy changed concurrently")

var errNotFound = errors.New("not found")

type Client struct {
	base, id, secret string
	hc               *http.Client
	now              func() time.Time

	mu     sync.Mutex
	access string
	exp    time.Time
}

func New(base, clientID, clientSecret string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{base: strings.TrimRight(base, "/"), id: clientID, secret: clientSecret, hc: hc, now: time.Now}
}

func (c *Client) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.access != "" && c.now().Before(c.exp) {
		return c.access, nil
	}
	form := url.Values{"client_id": {c.id}, "client_secret": {c.secret}, "grant_type": {"client_credentials"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v2/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("oauth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if _, err := c.send(req, &out); err != nil {
		return "", fmt.Errorf("Tailscale OAuth: %w", err)
	}
	c.access = out.AccessToken
	// Renew a minute early so a request never carries an expiring token.
	c.exp = c.now().Add(time.Duration(out.ExpiresIn)*time.Second - time.Minute)
	return c.access, nil
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, hdr http.Header, out any) (http.Header, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, fmt.Errorf("tailscale request: %w", err)
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	return c.send(req, out)
}

func (c *Client) send(req *http.Request, out any) (http.Header, error) {
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, err)
	}
	if resp.StatusCode == http.StatusPreconditionFailed {
		return nil, ErrConflict
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, errNotFound
	}
	if resp.StatusCode/100 != 2 {
		// Only the API's own message: the body never contains our secrets, the request does.
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		return nil, fmt.Errorf("%s %s: HTTP %d %s", req.Method, req.URL.Path, resp.StatusCode, e.Message)
	}
	if b, ok := out.(*[]byte); ok {
		*b = raw
	} else if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, fmt.Errorf("%s %s: decode: %w", req.Method, req.URL.Path, err)
		}
	}
	return resp.Header, nil
}

// CreateAuthKey issues a single-use, pre-authorized key that joins with the given tags.
func (c *Client) CreateAuthKey(ctx context.Context, tags []string, expiry time.Duration) (string, error) {
	type create struct {
		Reusable      bool     `json:"reusable"`
		Ephemeral     bool     `json:"ephemeral"`
		Preauthorized bool     `json:"preauthorized"`
		Tags          []string `json:"tags"`
	}
	var body struct {
		Capabilities struct {
			Devices struct {
				Create create `json:"create"`
			} `json:"devices"`
		} `json:"capabilities"`
		ExpirySeconds int    `json:"expirySeconds"`
		Description   string `json:"description"`
	}
	body.Capabilities.Devices.Create = create{Preauthorized: true, Tags: tags}
	body.ExpirySeconds = int(expiry / time.Second)
	body.Description = "rift join"
	b, _ := json.Marshal(body)
	var out struct {
		Key string `json:"key"`
	}
	if _, err := c.do(ctx, http.MethodPost, "/api/v2/tailnet/-/keys", b, http.Header{"Content-Type": {"application/json"}}, &out); err != nil {
		return "", fmt.Errorf("create auth key: %w", err)
	}
	if out.Key == "" {
		return "", errors.New("create auth key: empty key in response")
	}
	return out.Key, nil
}

// DeleteDevice removes a node from the tailnet; a node that is already gone counts as deleted.
func (c *Client) DeleteDevice(ctx context.Context, nodeID string) error {
	_, err := c.do(ctx, http.MethodDelete, "/api/v2/device/"+url.PathEscape(nodeID), nil, nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("delete device: %w", err)
	}
	return nil
}

// Policy returns the tailnet policy as HuJSON, comments included, with its ETag.
func (c *Client) Policy(ctx context.Context) ([]byte, string, error) {
	var raw []byte
	h, err := c.do(ctx, http.MethodGet, "/api/v2/tailnet/-/acl", nil, http.Header{"Accept": {"application/hujson"}}, &raw)
	if err != nil {
		return nil, "", fmt.Errorf("read tailnet policy: %w", err)
	}
	return raw, h.Get("ETag"), nil
}

// SetPolicy replaces the policy only if it still has the given ETag; otherwise ErrConflict.
func (c *Client) SetPolicy(ctx context.Context, policy []byte, etag string) error {
	hdr := http.Header{"Content-Type": {"application/hujson"}, "If-Match": {etag}}
	if _, err := c.do(ctx, http.MethodPost, "/api/v2/tailnet/-/acl", policy, hdr, nil); err != nil {
		return fmt.Errorf("write tailnet policy: %w", err)
	}
	return nil
}
