package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"rift/internal/protocol"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]string{
		"127.0.0.1:7890":                    "http://127.0.0.1:7890",
		" http://127.0.0.1:7890/path?q=1 ":  "http://127.0.0.1:7890",
		"socks5://u:p%40ss@proxy.corp:1080": "socks5://u:p%40ss@proxy.corp:1080",
		"https://proxy.corp:8443":           "https://proxy.corp:8443",
	} {
		u, err := Parse(in)
		if err != nil || u.String() != want {
			t.Errorf("Parse(%q) = %v, %v; want %s", in, u, err, want)
		}
	}
	for _, in := range []string{"", "http://", "ftp://h:1", "http://h", "http://u:secret@h:port", strings.Repeat("a", 2000) + ":1"} {
		if u, err := Parse(in); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("Parse(%q) = %v, %v; want an error that keeps the password out", in, u, err)
		}
	}
	u, _ := Parse("http://u:p@h:1")
	if bare, had := Bare(u); bare != "http://u@h:1" || !had {
		t.Errorf("Bare = %s %v", bare, had)
	}
}

// aProxy is an HTTP proxy that wants u:p and notes what it is asked for; answer other than 200 refuses everybody.
type aProxy struct {
	*httptest.Server
	mu     sync.Mutex
	seen   []string
	answer int
	// to replaces every destination.
	to string
}

func newProxy(t *testing.T, to string) *aProxy {
	p := &aProxy{answer: http.StatusOK, to: to}
	p.Server = httptest.NewServer(p)
	t.Cleanup(p.Close)
	return p
}

func (p *aProxy) url() string { return strings.Replace(p.URL, "http://", "http://u:p@", 1) }

func (p *aProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Header.Set("Authorization", r.Header.Get("Proxy-Authorization"))
	u, pw, _ := r.BasicAuth()
	p.mu.Lock()
	p.seen = append(p.seen, r.Host)
	answer := p.answer
	p.mu.Unlock()
	switch {
	case u != "u" || pw != "p":
		w.WriteHeader(http.StatusProxyAuthRequired)
		return
	case answer != http.StatusOK:
		w.WriteHeader(answer)
		return
	}
	out, err := net.Dial("tcp", p.to)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	in, _, _ := http.NewResponseController(w).Hijack()
	_, _ = in.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
	go func() { _, _ = io.Copy(out, in); _ = out.Close() }()
	go func() { _, _ = io.Copy(in, out); _ = in.Close() }()
}

func (p *aProxy) asked() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.seen, " ")
}

// socks is a SOCKS5 proxy without a password that sends everybody to one place.
func socks(t *testing.T, to string) (addr string, asked func() string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	names := make(chan string, 10)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 300)
				_, _ = io.ReadFull(c, b[:2])
				_, _ = io.ReadFull(c, b[:b[1]])
				_, _ = c.Write([]byte{5, 0})
				_, _ = io.ReadFull(c, b[:5])
				n := int(b[4])
				_, _ = io.ReadFull(c, b[:n+2])
				names <- string(b[:n])
				_ = binary.BigEndian.Uint16(b[n : n+2])
				out, err := net.Dial("tcp", to)
				if err != nil {
					return
				}
				defer out.Close()
				_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
				go func() { _, _ = io.Copy(out, c) }()
				_, _ = io.Copy(c, out)
			}()
		}
	}()
	return ln.Addr().String(), func() string {
		select {
		case n := <-names:
			return n
		case <-time.After(5 * time.Second):
			return ""
		}
	}
}

// service is a TLS server standing in for every host by name.
func service(t *testing.T) (*httptest.Server, *tls.Config) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "hi "+r.Host) }))
	t.Cleanup(s.Close)
	pool := x509.NewCertPool()
	pool.AddCert(s.Certificate())
	return s, &tls.Config{RootCAs: pool, ServerName: "example.com"}
}

func get(c *http.Client, target string) (string, error) {
	resp, err := c.Get(target)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), err
}

func TestClientGoesThroughTheProxyChosen(t *testing.T) {
	s, trust := service(t)
	p := newProxy(t, s.Listener.Addr().String())
	base := &http.Client{Transport: &http.Transport{TLSClientConfig: trust}}
	set := func(u string) *http.Client {
		return Client(base, Chosen(protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: u}, nil))
	}
	if got, err := get(set(p.url()), "https://gw.example/"); err != nil || got != "hi gw.example" || p.asked() != "gw.example:443" {
		t.Fatalf("through http proxy: %q %v, asked %q", got, err, p.asked())
	}
	addr, asked := socks(t, s.Listener.Addr().String())
	if got, err := get(set("socks5://"+addr), "https://gw.example/"); err != nil || got != "hi gw.example" || asked() != "gw.example" {
		t.Fatalf("through socks5 proxy: %q %v", got, err)
	}
	// This device's own addresses are no proxy's business.
	if got, err := get(set(p.url()), s.URL); err != nil || !strings.HasPrefix(got, "hi 127.0.0.1") || p.asked() != "gw.example:443" {
		t.Fatalf("loopback: %q %v, asked %q", got, err, p.asked())
	}
	none := Client(base, Chosen(protocol.ProxySetting{Mode: protocol.ProxyNone}, FromEnv([]string{"HTTPS_PROXY=" + p.url()})))
	if _, err := get(none, "https://gw.invalid/"); err == nil || p.asked() != "gw.example:443" {
		t.Fatalf("no proxy: %v, asked %q", err, p.asked())
	}
	follow := Client(base, Chosen(protocol.ProxySetting{}, FromEnv([]string{"https_proxy=" + p.url(), "NO_PROXY=other.example"})))
	if got, err := get(follow, "https://env.example/"); err != nil || got != "hi env.example" {
		t.Fatalf("following the environment: %q %v", got, err)
	}
}

func TestAFailingProxyIsSaidAndNeverGoneAround(t *testing.T) {
	s, trust := service(t)
	p := newProxy(t, s.Listener.Addr().String())
	base := &http.Client{Transport: &http.Transport{TLSClientConfig: trust}}
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	dead.Close()
	for _, tc := range []struct {
		name, url string
		answer    int
		want      string
	}{
		{"nobody there", "http://" + dead.Addr().String(), 200, errUnreachable.Msg},
		{"nobody there, socks5", "socks5://" + dead.Addr().String(), 200, errUnreachable.Msg},
		{"wrong password", strings.Replace(p.URL, "http://", "http://u:no@", 1), 200, errAuth.Msg},
		{"refused", p.url(), 403, "代理拒绝了连接（403）"},
		{"an address that cannot be read", "nonsense://x", 200, "代理地址要以 http://、https:// 或 socks5:// 开头"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p.mu.Lock()
			p.answer = tc.answer
			p.mu.Unlock()
			pick := Chosen(protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: tc.url}, nil)
			got, err := get(Client(base, pick), "https://gw.example/")
			if err == nil || Explain(err) != tc.want {
				t.Errorf("client: %q, %v; explained %q, want %q", got, err, Explain(err), tc.want)
			}
			if r := Try(context.Background(), "https://gw.example/", pick); r.OK || r.Message != tc.want {
				t.Errorf("test: %+v, want %q", r, tc.want)
			}
		})
	}
}

type settings struct {
	mu sync.Mutex
	m  map[string]protocol.ProxySetting
}

func (s *settings) get(source string) protocol.ProxySetting {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[source]
}

func (s *settings) set(source string, p protocol.ProxySetting) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[source] = p
}

func value(env []string, name string) string {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			return v
		}
	}
	return ""
}

func TestEntrySendsOnlyModelsAndSignInThroughTheProxy(t *testing.T) {
	s, trust := service(t)
	to := s.Listener.Addr().String()
	mine, envs := newProxy(t, to), newProxy(t, to)
	set := &settings{m: map[string]protocol.ProxySetting{}}
	e, err := Open(set.get)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	env := []string{"HTTPS_PROXY=" + envs.url()}
	if vars, _ := e.For(protocol.AgentClaudeCode, env); vars != nil {
		t.Fatalf("an account that follows the environment got %v", vars)
	}
	source := Source(protocol.AgentClaudeCode)
	set.set(source, protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: mine.url()})
	vars, release := e.For(protocol.AgentClaudeCode, env)
	for _, kv := range vars {
		if strings.Contains(kv, mine.Listener.Addr().String()) || strings.Contains(kv, "u:p") {
			t.Fatalf("the agent is told the user's proxy: %s", kv)
		}
	}
	if value(vars, "https_proxy") != value(vars, "HTTPS_PROXY") || !strings.Contains(value(vars, "NO_PROXY"), "127.0.0.1") {
		t.Fatalf("vars = %v", vars)
	}
	at, _ := url.Parse(value(vars, "HTTPS_PROXY"))
	agent := func() *http.Client {
		return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(at), TLSClientConfig: trust, DisableKeepAlives: true}}
	}
	for _, host := range []string{"api.anthropic.com", "platform.claude.com", "git.corp.example", "notanthropic.com"} {
		if got, err := get(agent(), "https://"+host+"/"); err != nil || got != "hi "+host {
			t.Fatalf("%s: %q %v", host, got, err)
		}
	}
	if mine.asked() != "api.anthropic.com:443 platform.claude.com:443" || envs.asked() != "git.corp.example:443 notanthropic.com:443" {
		t.Fatalf("chosen proxy saw %q, the environment's %q", mine.asked(), envs.asked())
	}
	// A change counts from the next connection on, for a process already running.
	set.set(source, protocol.ProxySetting{Mode: protocol.ProxyFollow})
	if _, err := get(agent(), "https://api.anthropic.com/"); err != nil || !strings.HasSuffix(envs.asked(), "api.anthropic.com:443") {
		t.Fatalf("after going back to the environment: %v, it saw %q", err, envs.asked())
	}
	// Nor does a proxy that fails send the models the direct way.
	set.set(source, protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: "http://127.0.0.1:1"})
	if _, err := get(agent(), "https://api.anthropic.com/"); err == nil || !strings.Contains(err.Error(), "Bad Gateway") {
		t.Fatalf("a dead proxy was gone around: %v", err)
	}
	release()
	set.set(source, protocol.ProxySetting{Mode: protocol.ProxyCustom, URL: mine.url()})
	if _, err := get(agent(), "https://api.anthropic.com/"); err == nil || !strings.Contains(err.Error(), "Proxy Authentication Required") {
		t.Fatalf("after the process ended: %v", err)
	}
}

func TestEntryRefusesStrangersAndPlainRequests(t *testing.T) {
	set := &settings{m: map[string]protocol.ProxySetting{"agent:agy": {Mode: protocol.ProxyNone}}}
	e, err := Open(set.get)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	vars, release := e.For(protocol.AgentAntigravity, nil)
	defer release()
	at, _ := url.Parse(value(vars, "HTTPS_PROXY"))
	ask := func(lines string) string {
		c, err := net.Dial("tcp", at.Host)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.WriteString(c, lines+"\r\n\r\n")
		first, _ := bufio.NewReader(c).ReadString('\n')
		return strings.TrimSpace(first)
	}
	r, _ := http.NewRequest("GET", "/", nil)
	r.SetBasicAuth("rift", func() string { p, _ := at.User.Password(); return p }())
	auth := "\r\nProxy-Authorization: " + r.Header.Get("Authorization")
	for lines, want := range map[string]string{
		"CONNECT a.example:443 HTTP/1.1\r\nHost: a.example:443":                                                "HTTP/1.1 407",
		"CONNECT a.example:443 HTTP/1.1\r\nHost: a.example:443\r\nProxy-Authorization: Basic cmlmdDpub3BlCg==": "HTTP/1.1 407",
		"GET http://a.example/ HTTP/1.1\r\nHost: a.example" + auth:                                             "HTTP/1.1 405",
	} {
		if got := ask(lines); !strings.HasPrefix(got, want) {
			t.Errorf("%q answered %q, want %s", lines, got, want)
		}
	}
}

func TestForModels(t *testing.T) {
	for host, want := range map[string]bool{
		"cloudcode-pa.googleapis.com": true, "daily-cloudcode-pa.googleapis.com": true, "OAUTH2.googleapis.com.": true,
		"storage.googleapis.com": false, "googleapis.com": false, "api.anthropic.com": false,
	} {
		if got := forModels(protocol.AgentAntigravity, host); got != want {
			t.Errorf("agy, %s: %v", host, got)
		}
	}
	for _, k := range []protocol.AgentKind{protocol.AgentClaudeCode, protocol.AgentAntigravity} {
		u, err := url.Parse(Targets[k])
		if err != nil || !forModels(k, u.Hostname()) {
			t.Errorf("the test target of %s does not go where its models do: %q", k, Targets[k])
		}
	}
}
