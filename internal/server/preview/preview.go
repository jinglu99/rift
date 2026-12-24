// Package preview shows web pages served on a device through rift-server, under /preview/<id>/ of its own address
// (decision 0168). Pages share an origin with the web app, so every response confines them to a sandbox.
package preview

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Prefix is where previews live on rift-server.
	Prefix = "/preview/"
	// Param carries the id once the page's own path is in the address bar.
	Param = "__rift"
	// Sandbox gives a page an origin of its own: without allow-same-origin it can neither send nor read anything as the
	// person logged in to the web app. Never add allow-same-origin.
	Sandbox = "sandbox allow-scripts allow-forms allow-popups allow-modals allow-downloads"

	maxAge     = 8 * time.Hour
	maxIdle    = 30 * time.Minute
	recheck    = 5 * time.Second
	maxPerUser = 20
)

// Owner is who opened a preview.
type Owner struct {
	UserID string
	// Login tells apart the logins of a user: a preview ends with the one that opened it.
	Login string
	// Valid fails once the login ended or may no longer use the device.
	Valid func(ctx context.Context) error
}

// Dial connects to port on the device as the owner's user.
type Dial func(ctx context.Context) (net.Conn, error)

// Manager holds the open previews; they end with the process.
type Manager struct {
	Now func() time.Time

	mu   sync.Mutex
	open map[string]*preview
}

type preview struct {
	id     string
	owner  Owner
	device string
	port   int
	made   time.Time
	ctx    context.Context
	cancel context.CancelFunc
	proxy  *httputil.ReverseProxy
	rt     *http.Transport

	mu   sync.Mutex
	used time.Time
	busy int
}

func New(now func() time.Time) *Manager {
	return &Manager{Now: now, open: map[string]*preview{}}
}

// Open makes port of device reachable and returns the path it is at and when that ends at the latest; the same login
// opening the same port again gets the same one, with the cookies the page has set.
func (m *Manager) Open(owner Owner, device string, port int, dial Dial) (path string, expires time.Time) {
	now := m.Now()
	m.mu.Lock()
	var mine []*preview
	for _, p := range m.open {
		if p.owner.UserID != owner.UserID {
			continue
		}
		if p.owner.Login == owner.Login && p.device == device && p.port == port && !p.over(now) {
			p.touch(now, 0)
			m.mu.Unlock()
			return Prefix + p.id, p.made.Add(maxAge)
		}
		mine = append(mine, p)
	}
	var evicted *preview
	if len(mine) >= maxPerUser {
		evicted = mine[0]
		for _, p := range mine {
			if p.lastUse().Before(evicted.lastUse()) {
				evicted = p
			}
		}
		delete(m.open, evicted.id)
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	p := &preview{id: hex.EncodeToString(b), owner: owner, device: device, port: port, made: now, used: now}
	p.ctx, p.cancel = context.WithCancel(context.Background())
	jar, _ := cookiejar.New(nil)
	p.rt = &http.Transport{
		DialContext:        func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		DisableCompression: true,
		MaxConnsPerHost:    32,
		IdleConnTimeout:    90 * time.Second,
	}
	p.proxy = newProxy(p.id, port, jar, p.rt)
	m.open[p.id] = p
	m.mu.Unlock()
	if evicted != nil {
		evicted.end()
	}
	return Prefix + p.id, p.made.Add(maxAge)
}

func (p *preview) lastUse() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.used
}

func (p *preview) touch(now time.Time, busy int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.used = now
	p.busy += busy
}

func (p *preview) over(now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return now.Sub(p.made) >= maxAge || p.busy == 0 && now.Sub(p.used) >= maxIdle
}

func (p *preview) end() {
	p.cancel()
	p.rt.CloseIdleConnections()
}

// Run ends previews whose time is up or whose login or access ended, also while a page keeps a connection open.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(recheck)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			m.Close()
			return
		case <-t.C:
			m.Sweep(ctx)
		}
	}
}

// Sweep is one round of Run.
func (m *Manager) Sweep(ctx context.Context) {
	m.mu.Lock()
	all := make([]*preview, 0, len(m.open))
	for _, p := range m.open {
		all = append(all, p)
	}
	m.mu.Unlock()
	for _, p := range all {
		if p.over(m.Now()) || p.owner.Valid(ctx) != nil && ctx.Err() == nil {
			m.drop(p)
		}
	}
}

func (m *Manager) drop(p *preview) {
	m.mu.Lock()
	delete(m.open, p.id)
	m.mu.Unlock()
	p.end()
}

func (m *Manager) Close() {
	m.mu.Lock()
	all := m.open
	m.open = map[string]*preview{}
	m.mu.Unlock()
	for _, p := range all {
		p.end()
	}
}

var idForm = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Match says whether r belongs to a preview. It is asked before any route of rift-server's own: a page asks for
// /assets/app.js and /v1/x of its own server, and only where it asks from tells them apart.
func Match(r *http.Request) bool {
	id, _ := idOf(r.URL)
	return id != "" || refererID(r) != "" || strings.HasPrefix(r.URL.Path, Prefix)
}

// idOf finds the preview a URL names and the path it has on the device; both are empty when it names none.
func idOf(u *url.URL) (id, path string) {
	if rest, ok := strings.CutPrefix(u.EscapedPath(), Prefix); ok {
		id, path, _ := strings.Cut(rest, "/")
		if idForm.MatchString(id) {
			return id, "/" + path
		}
		return "", ""
	}
	if id := u.Query().Get(Param); idForm.MatchString(id) {
		return id, u.EscapedPath()
	}
	return "", ""
}

func refererID(r *http.Request) string {
	ref, err := url.Parse(r.Referer())
	if err != nil || ref.Host != r.Host {
		return ""
	}
	id, _ := idOf(ref)
	return id
}

// withoutParam drops Param and leaves the rest of the query as it was written.
func withoutParam(raw string) string {
	var out []string
	for part := range strings.SplitSeq(raw, "&") {
		if part != "" && !strings.HasPrefix(part, Param+"=") {
			out = append(out, part)
		}
	}
	return strings.Join(out, "&")
}

func (m *Manager) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	confine(w.Header())
	id, path := idOf(r.URL)
	if id == "" {
		if id = refererID(r); id == "" {
			fail(w, http.StatusNotFound, "没有这个网页")
			return
		}
		// What a script or style sheet of the page points at by its path. The page stays the same place for what it loads next.
		allowPage(w.Header(), r)
		q := withoutParam(r.URL.RawQuery)
		if q != "" {
			q = "?" + q
		}
		http.Redirect(w, r, Prefix+id+r.URL.EscapedPath()+q, http.StatusTemporaryRedirect)
		return
	}
	m.mu.Lock()
	p := m.open[id]
	m.mu.Unlock()
	if p != nil && (p.over(m.Now()) || p.owner.Valid(r.Context()) != nil && r.Context().Err() == nil) {
		m.drop(p)
		p = nil
	}
	if p == nil {
		fail(w, http.StatusGone, "这个网页的地址已经失效，请回到 Rift 重新打开")
		return
	}
	if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" && r.Header.Get("Origin") == "null" {
		preflight(w, r)
		return
	}
	allowPage(w.Header(), r)
	p.touch(m.Now(), 1)
	defer func() { p.touch(m.Now(), -1) }()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	defer context.AfterFunc(p.ctx, cancel)()

	out := r.Clone(ctx)
	out.URL.RawPath = path
	if un, err := url.PathUnescape(path); err == nil {
		out.URL.Path = un
	} else {
		fail(w, http.StatusBadRequest, "网址不对")
		return
	}
	out.URL.RawQuery = withoutParam(r.URL.RawQuery)
	p.proxy.ServeHTTP(w, out)
}

// confine puts what every response under a preview must carry, errors included.
func confine(h http.Header) {
	h.Set("Content-Security-Policy", Sandbox)
	h.Set("Referrer-Policy", "same-origin")
	h.Set("X-Robots-Tag", "noindex")
}

// allowPage lets the page read an answer: in the sandbox its own server is another origin to it, called "null".
func allowPage(h http.Header, r *http.Request) {
	if r.Header.Get("Origin") == "null" {
		h.Set("Access-Control-Allow-Origin", "null")
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	h.Add("Vary", "Origin")
}

// preflight answers for the page's server, which on its own origin would never have been asked.
func preflight(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	allowPage(h, r)
	h.Set("Access-Control-Allow-Methods", r.Header.Get("Access-Control-Request-Method"))
	if v := r.Header.Get("Access-Control-Request-Headers"); v != "" {
		h.Set("Access-Control-Allow-Headers", v)
	}
	if r.Header.Get("Access-Control-Request-Private-Network") != "" {
		h.Set("Access-Control-Allow-Private-Network", "true")
	}
	h.Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

// UserError is an error whose text is written for the user.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// localURL is the address the page's server knows itself by.
func localURL(port int) *url.URL {
	return &url.URL{Scheme: "http", Host: "localhost:" + strconv.Itoa(port)}
}

func failFor(w http.ResponseWriter, err error) {
	var ue *UserError
	if errors.As(err, &ue) {
		fail(w, http.StatusBadGateway, ue.Msg)
		return
	}
	fail(w, http.StatusBadGateway, "网页没有回应，请确认服务还在运行，然后刷新")
}
