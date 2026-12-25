package netproxy

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"rift/internal/protocol"
)

// hosts are where each agent asks its models and signs in; a name covers everything under it. Seen on 2026-12-25 with
// Claude Code 2.1.327 and agy 1.6.4. agy's are named one by one: the rest of googleapis.com is for gcloud and the like.
var hosts = map[protocol.AgentKind][]string{
	protocol.AgentClaudeCode: {"anthropic.com", "claude.com", "claude.ai"},
	protocol.AgentAntigravity: {"antigravity.google", "accounts.google.com", "oauth2.googleapis.com", "www.googleapis.com",
		"cloudcode-pa.googleapis.com", "daily-cloudcode-pa.googleapis.com", "aicode.googleapis.com", "businessaicode.googleapis.com",
		"play.googleapis.com", "antigravity-cli-auto-updater-974169037036.us-central1.run.app"},
}

// Targets are what a test of the way to each agent's models asks.
var Targets = map[protocol.AgentKind]string{
	protocol.AgentClaudeCode:  "https://api.anthropic.com/",
	protocol.AgentAntigravity: "https://cloudcode-pa.googleapis.com/",
}

func forModels(kind protocol.AgentKind, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, h := range hosts[kind] {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// Entry is a loopback proxy for agents signed in with their own account: their requests to their models and sign-in
// leave through what the user chose, everything else as it would have without it. It only carries TLS connections
// along and never sees what is in them, so the sign-in stays between the agent and its service (decision 0071).
type Entry struct {
	setting func(source string) protocol.ProxySetting
	ln      net.Listener
	srv     *http.Server

	mu     sync.Mutex
	tokens map[string]way
	conns  map[net.Conn]bool
	closed bool
}

type way struct {
	kind   protocol.AgentKind
	follow Pick
}

// Source is the name the proxy of kind's own account is set under.
func Source(kind protocol.AgentKind) string { return protocol.ProxyAgentPrefix + string(kind) }

// Open starts the entry on a random loopback port; setting is read for every connection.
func Open(setting func(source string) protocol.ProxySetting) (*Entry, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen on loopback for the proxy entry: %w", err)
	}
	e := &Entry{setting: setting, ln: ln, tokens: map[string]way{}, conns: map[net.Conn]bool{}}
	e.srv = &http.Server{Handler: e, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := e.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("本机代理入口已停止：%v", err)
		}
	}()
	return e, nil
}

func (e *Entry) Close() error {
	e.mu.Lock()
	e.closed, e.tokens = true, map[string]way{}
	for c := range e.conns {
		_ = c.Close()
	}
	e.mu.Unlock()
	return e.srv.Close()
}

// For is what a process of kind needs in its environment, which is env, to go through the entry; release ends that.
// There is nothing to add while the account follows the environment.
func (e *Entry) For(kind protocol.AgentKind, env []string) (vars []string, release func()) {
	if m := e.setting(Source(kind)).Mode; m == "" || m == protocol.ProxyFollow {
		return nil, func() {}
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	tok := hex.EncodeToString(b)
	e.mu.Lock()
	e.tokens[tok] = way{kind: kind, follow: FromEnv(env)}
	e.mu.Unlock()
	at := "http://rift:" + tok + "@" + e.ln.Addr().String()
	// The user's own exceptions are kept by the entry; left here they could take the models past it.
	const local = "127.0.0.1,localhost,::1"
	return []string{"HTTPS_PROXY=" + at, "https_proxy=" + at, "NO_PROXY=" + local, "no_proxy=" + local}, func() {
		e.mu.Lock()
		delete(e.tokens, tok)
		e.mu.Unlock()
	}
}

func token(r *http.Request) string {
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(r.Header.Get("Proxy-Authorization"), "Basic "))
	if err != nil {
		return ""
	}
	_, tok, _ := strings.Cut(string(b), ":")
	return tok
}

func (e *Entry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	t, ok := e.tokens[token(r)]
	e.mu.Unlock()
	if !ok {
		w.Header().Set("Proxy-Authenticate", `Basic realm="rift"`)
		w.WriteHeader(http.StatusProxyAuthRequired)
		return
	}
	host, _, err := net.SplitHostPort(r.Host)
	if r.Method != http.MethodConnect || err != nil {
		http.Error(w, "only CONNECT host:port", http.StatusMethodNotAllowed)
		return
	}
	pick := t.follow
	if forModels(t.kind, host) {
		pick = Chosen(e.setting(Source(t.kind)), t.follow)
	}
	up, err := pick(&url.URL{Scheme: "https", Host: r.Host})
	var out net.Conn
	if err == nil {
		out, err = dial(r.Context(), up, r.Host)
	}
	if err != nil {
		// Never err itself: it may name the user's proxy.
		why := Explain(err)
		if why == "" {
			why = "连不上 " + host
		}
		log.Printf("本机代理入口：%s：%s", host, why)
		http.Error(w, why, http.StatusBadGateway)
		return
	}
	defer out.Close()
	in, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer in.Close()
	if !e.hold(in, out) {
		return
	}
	defer e.letGo(in, out)
	if _, err := in.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Go(func() { carry(out, rw.Reader) })
	wg.Go(func() { carry(in, out) })
	wg.Wait()
}

// carry copies until from ends and passes the end on, leaving the other direction open.
func carry(to net.Conn, from io.Reader) {
	_, err := io.Copy(to, from)
	if b, ok := to.(*buffered); ok {
		to = b.Conn
	}
	if half, ok := to.(interface{ CloseWrite() error }); ok && err == nil {
		_ = half.CloseWrite()
		return
	}
	_ = to.Close()
}

func (e *Entry) hold(cs ...net.Conn) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return false
	}
	for _, c := range cs {
		e.conns[c] = true
	}
	return true
}

func (e *Entry) letGo(cs ...net.Conn) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range cs {
		delete(e.conns, c)
	}
}

// Test tries the way to kind's models with set, for an agent whose environment is env.
func Test(ctx context.Context, kind protocol.AgentKind, set protocol.ProxySetting, env []string) protocol.ProxyTestResult {
	return Try(ctx, Targets[kind], Chosen(set, FromEnv(env)))
}
