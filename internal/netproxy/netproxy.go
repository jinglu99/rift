// Package netproxy sends requests out through the proxy the user chose for a model provider or for the account an agent
// is signed in with, and gives those agents a loopback entry that does it for them (decision 0202).
package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/http/httpproxy"
	"golang.org/x/net/proxy"

	"rift/internal/protocol"
)

// maxURL bounds a proxy address, its user name and password included.
const maxURL = 1000

// dialTimeout is how long the proxy may take to answer and to connect on.
const dialTimeout = 20 * time.Second

// Error is a failure of the proxy itself, in words for the user.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

var (
	errAuth        = &Error{"代理要求用户名和密码，或者填的不对"}
	errUnreachable = &Error{"连不上设置的代理"}
)

func refused(status int) *Error {
	if status == http.StatusProxyAuthRequired {
		return errAuth
	}
	return &Error{fmt.Sprintf("代理拒绝了连接（%d）", status)}
}

// Parse reads a proxy address the way the user types it.
func Parse(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, &Error{"请填写代理地址"}
	}
	if len(raw) > maxURL {
		return nil, &Error{"代理地址太长"}
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		// The parse error would quote the password.
		return nil, &Error{"代理地址不对，例如 http://127.0.0.1:7890"}
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, &Error{"代理地址要以 http://、https:// 或 socks5:// 开头"}
	}
	if u.Port() == "" {
		return nil, &Error{"代理地址要写端口，例如 http://127.0.0.1:7890"}
	}
	return &url.URL{Scheme: u.Scheme, User: u.User, Host: u.Host}, nil
}

// Bare is u without its password, and whether it had one.
func Bare(u *url.URL) (string, bool) {
	b := *u
	_, has := u.User.Password()
	if has {
		b.User = url.User(u.User.Username())
		if u.User.Username() == "" {
			b.User = nil
		}
	}
	return b.String(), has
}

// loopback says whether host is this device itself, which no proxy can reach for it.
func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// Pick is the proxy for a request to a host; nil means none.
type Pick func(*url.URL) (*url.URL, error)

// FromEnv picks as programs started with env would; later values win.
func FromEnv(env []string) Pick {
	vars := map[string]string{}
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); v != "" {
			vars[strings.ToUpper(k)] = v
		}
	}
	cfg := httpproxy.Config{HTTPProxy: vars["HTTP_PROXY"], HTTPSProxy: vars["HTTPS_PROXY"], NoProxy: vars["NO_PROXY"]}
	if cfg.HTTPSProxy == "" {
		cfg.HTTPSProxy = vars["ALL_PROXY"]
	}
	return cfg.ProxyFunc()
}

// Chosen picks as the user set it; follow is for a setting that leaves it to the environment.
func Chosen(set protocol.ProxySetting, follow Pick) Pick {
	switch set.Mode {
	case protocol.ProxyNone:
		return func(*url.URL) (*url.URL, error) { return nil, nil }
	case protocol.ProxyCustom:
		u, err := Parse(set.URL)
		return func(to *url.URL) (*url.URL, error) {
			if err != nil {
				return nil, err
			}
			if loopback(to.Hostname()) {
				return nil, nil
			}
			return u, nil
		}
	}
	return follow
}

// Client is base sending through what pick picks. A proxy that fails is an error, never a reason to go without.
func Client(base *http.Client, pick Pick) *http.Client {
	tr, ok := base.Transport.(*http.Transport)
	if !ok {
		tr = http.DefaultTransport.(*http.Transport)
	}
	tr = tr.Clone()
	tr.Proxy = func(r *http.Request) (*url.URL, error) { return pick(r.URL) }
	tr.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
		if resp.StatusCode != http.StatusOK {
			return refused(resp.StatusCode)
		}
		return nil
	}
	c := *base
	c.Transport = tr
	return &c
}

// Explain says why the proxy failed a request; "" when err is about something else.
func Explain(err error) string {
	var pe *Error
	if errors.As(err, &pe) {
		return pe.Msg
	}
	var op *net.OpError
	if errors.As(err, &op) && (op.Op == "proxyconnect" || op.Op == "socks connect") {
		return errUnreachable.Msg
	}
	return ""
}

// dial connects to addr, through the proxy at up unless that is nil.
func dial(ctx context.Context, up *url.URL, addr string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	d := &net.Dialer{}
	if up == nil {
		return d.DialContext(ctx, "tcp", addr)
	}
	if strings.HasPrefix(up.Scheme, "socks5") {
		var auth *proxy.Auth
		if up.User != nil {
			pw, _ := up.User.Password()
			auth = &proxy.Auth{User: up.User.Username(), Password: pw}
		}
		s, err := proxy.SOCKS5("tcp", up.Host, auth, d)
		if err != nil {
			return nil, errUnreachable
		}
		c, err := s.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errUnreachable, err)
		}
		return c, nil
	}
	c, err := d.DialContext(ctx, "tcp", up.Host)
	if err != nil {
		return nil, errUnreachable
	}
	if up.Scheme == "https" {
		t := tls.Client(c, &tls.Config{ServerName: up.Hostname(), MinVersion: tls.VersionTLS12})
		if err := t.HandshakeContext(ctx); err != nil {
			_ = c.Close()
			return nil, errUnreachable
		}
		c = t
	}
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if up.User != nil {
		pw, _ := up.User.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(up.User.Username()+":"+pw)))
	}
	if err := req.Write(c); err != nil {
		_ = c.Close()
		return nil, errUnreachable
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		_ = c.Close()
		return nil, errUnreachable
	}
	if resp.StatusCode != http.StatusOK {
		_ = c.Close()
		return nil, refused(resp.StatusCode)
	}
	if !stop() {
		_ = c.Close()
		return nil, errUnreachable
	}
	return &buffered{Conn: c, r: br}, nil
}

// buffered reads first what came in behind the proxy's answer.
type buffered struct {
	net.Conn
	r *bufio.Reader
}

func (b *buffered) Read(p []byte) (int, error) { return b.r.Read(p) }

// Try asks target for anything at all through pick, without credentials, to see that the way there works.
func Try(ctx context.Context, target string, pick Pick) protocol.ProxyTestResult {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	c := Client(&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, pick)
	defer c.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return protocol.ProxyTestResult{Message: "测试不了这个地址"}
	}
	start := time.Now()
	resp, err := c.Do(req)
	switch {
	case err == nil && resp.StatusCode == http.StatusProxyAuthRequired:
		_ = resp.Body.Close()
		return protocol.ProxyTestResult{Message: errAuth.Msg}
	case err == nil:
		_ = resp.Body.Close()
		return protocol.ProxyTestResult{OK: true, LatencyMS: max(time.Since(start).Milliseconds(), 1)}
	case Explain(err) != "":
		return protocol.ProxyTestResult{Message: Explain(err)}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return protocol.ProxyTestResult{Message: fmt.Sprintf("等了 %d 秒没有回应", int(dialTimeout/time.Second))}
	}
	return protocol.ProxyTestResult{Message: "连不上 " + req.URL.Hostname()}
}
