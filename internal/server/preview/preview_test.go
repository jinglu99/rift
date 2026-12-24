package preview

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type rig struct {
	m     *Manager
	srv   *httptest.Server
	port  int
	now   atomic.Int64
	valid atomic.Bool
	seen  chan *http.Request
	dial  Dial
}

var ctxbg = context.Background()

// newRig runs a page's server and rift-server in front of it; anything that is no preview's gets "rift".
func newRig(t *testing.T, h http.HandlerFunc) *rig {
	t.Helper()
	r := &rig{seen: make(chan *http.Request, 100)}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.seen <- q.Clone(ctxbg)
		h(w, q)
	}))
	t.Cleanup(func() { page.CloseClientConnections(); page.Close() })
	r.port = page.Listener.Addr().(*net.TCPAddr).Port
	r.dial = func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", page.Listener.Addr().String())
	}
	r.now.Store(time.Now().UnixNano())
	r.valid.Store(true)
	r.m = New(func() time.Time { return time.Unix(0, r.now.Load()) })
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if Match(q) {
			r.m.ServeHTTP(w, q)
			return
		}
		fmt.Fprint(w, "rift")
	}))
	t.Cleanup(func() { r.m.Close(); r.srv.Close() })
	return r
}

func (r *rig) owner(user, login string) Owner {
	return Owner{UserID: user, Login: login, Valid: func(context.Context) error {
		if r.valid.Load() {
			return nil
		}
		return errors.New("logged out")
	}}
}

// pass lets time go by once every request is over: the server notes that just after the client has its answer.
func (r *rig) pass(t *testing.T, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		busy := 0
		r.m.mu.Lock()
		for _, p := range r.m.open {
			p.mu.Lock()
			busy += p.busy
			p.mu.Unlock()
		}
		r.m.mu.Unlock()
		if busy == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("a request never ended")
		}
	}
	r.now.Add(int64(d))
}

func (r *rig) open() string {
	p, _ := r.m.Open(r.owner("u", "l"), "box", r.port, r.dial)
	return p
}

func (r *rig) get(t *testing.T, path string, h map[string]string) (*http.Response, string) {
	t.Helper()
	return r.send(t, "GET", path, h)
}

func (r *rig) send(t *testing.T, method, path string, h map[string]string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, r.srv.URL+path, nil)
	for k, v := range h {
		req.Header.Set(k, v)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// Whatever the page's server says and whatever goes wrong, nothing under a preview may leave the sandbox: outside it
// the page could act as the person logged in to the web app.
func TestEverythingIsConfined(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "sandbox allow-scripts allow-same-origin")
		h.Set("Set-Cookie", "rift_web=evil; Path=/web/api")
		h.Set("Clear-Site-Data", `"cookies"`)
		h.Set("Strict-Transport-Security", "max-age=9999")
		h.Set("Service-Worker-Allowed", "/")
		h.Set("Access-Control-Allow-Origin", "https://evil.test")
		switch q.URL.Path {
		case "/svg":
			h.Set("Content-Type", "image/svg+xml")
		case "/moved":
			h.Set("Location", "/x")
			w.WriteHeader(302)
		case "/broken":
			w.WriteHeader(500)
		case "/cut":
			c, _, _ := w.(http.Hijacker).Hijack()
			c.Close()
			return
		}
		fmt.Fprint(w, "<p>hi")
	})
	at := r.open()
	id := strings.TrimPrefix(at, Prefix)
	gone := Prefix + strings.Repeat("0", 32)
	for _, c := range []struct {
		method, path string
		h            map[string]string
		code         int
	}{
		{"GET", at + "/", nil, 200},
		{"GET", at, nil, 200},
		{"HEAD", at + "/", nil, 200},
		{"GET", at + "/svg", nil, 200},
		{"GET", at + "/moved", nil, 302},
		{"GET", at + "/broken", nil, 500},
		{"GET", at + "/cut", nil, 502},
		{"GET", "/dash?__rift=" + id, nil, 200},
		{"GET", "/web/api/v1/account?__rift=" + id, nil, 200},
		{"GET", "/a.js", map[string]string{"Referer": r.srv.URL + at + "/b.js"}, 307},
		{"GET", gone + "/", nil, 410},
		{"GET", "/a.js", map[string]string{"Referer": r.srv.URL + gone + "/"}, 307},
		{"GET", "/preview/nonsense/", nil, 404},
		{"OPTIONS", at + "/", map[string]string{"Origin": "null", "Access-Control-Request-Method": "PUT"}, 204},
	} {
		resp, body := r.send(t, c.method, c.path, c.h)
		csp := resp.Header.Values("Content-Security-Policy")
		if resp.StatusCode != c.code {
			t.Errorf("%s %s = %d, want %d: %s", c.method, c.path, resp.StatusCode, c.code, body)
		}
		if len(csp) != 1 || csp[0] != Sandbox || strings.Contains(csp[0], "allow-same-origin") {
			t.Errorf("%s %s: policy %q", c.method, c.path, csp)
		}
		for _, k := range []string{"Set-Cookie", "Clear-Site-Data", "Strict-Transport-Security", "Service-Worker-Allowed"} {
			if v := resp.Header.Get(k); v != "" {
				t.Errorf("%s %s: %s: %s", c.method, c.path, k, v)
			}
		}
		if v := resp.Header.Get("Access-Control-Allow-Origin"); v != "" && v != "null" {
			t.Errorf("%s %s: lets %s read it", c.method, c.path, v)
		}
	}
}

func TestOwnPathsStayRifts(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "page") })
	at := r.open()
	for _, c := range []struct{ path, referer string }{
		{"/", ""}, {"/web/api/v1/account", r.srv.URL + "/"}, {"/x", "https://elsewhere.test" + at + "/"},
		{"/x?__rift=short", ""}, {"/previews", ""},
	} {
		if _, body := r.get(t, c.path, map[string]string{"Referer": c.referer}); body != "rift" {
			t.Errorf("%s from %q went to a page", c.path, c.referer)
		}
	}
}

func TestPageSeesItsOwnAddress(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) { fmt.Fprint(w, "ok") })
	at := r.open()
	id := strings.TrimPrefix(at, Prefix)
	own := fmt.Sprintf("localhost:%d", r.port)
	resp, body := r.get(t, at+"/a%2Fb/c?x=1&__rift="+id+"&y=%20", map[string]string{
		"Origin": "null", "Referer": r.srv.URL + "/dash?q=2&__rift=" + id, "Cookie": "rift_web=secret; other=1",
		"Sec-Fetch-Site": "cross-site", "X-Forwarded-For": "1.2.3.4", "Authorization": "Bearer the-pages-own",
	})
	if body != "ok" || resp.Header.Get("Access-Control-Allow-Origin") != "null" || resp.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatalf("answer = %q %v", body, resp.Header)
	}
	q := <-r.seen
	if q.Host != own || q.RequestURI != "/a%2Fb/c?x=1&y=%20" {
		t.Errorf("asked %s %s", q.Host, q.RequestURI)
	}
	for k, want := range map[string]string{
		"Origin": "http://" + own, "Referer": "http://" + own + "/dash?q=2", "Cookie": "", "Sec-Fetch-Site": "same-origin",
		"X-Forwarded-For": "", "Authorization": "Bearer the-pages-own",
	} {
		if got := q.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	// Without a preview's address the referrer is nobody's business.
	r.get(t, at+"/", map[string]string{"Referer": "https://elsewhere.test/secret"})
	if got := (<-r.seen).Header.Get("Referer"); got != "" {
		t.Errorf("Referer = %q", got)
	}
}

func TestCookiesStayOnTheServer(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/login" {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "s1", Path: "/", HttpOnly: true, Secure: true, Domain: "localhost"})
		}
	})
	at := r.open()
	r.get(t, at+"/login", nil)
	<-r.seen
	r.get(t, at+"/", nil)
	if got := (<-r.seen).Header.Get("Cookie"); got != "sid=s1" {
		t.Fatalf("cookie = %q", got)
	}
	// Another login's preview of the same page has none of it.
	other, _ := r.m.Open(r.owner("u", "l2"), "box", r.port, r.dial)
	r.get(t, other+"/", nil)
	if got := (<-r.seen).Header.Get("Cookie"); got != "" || other == at {
		t.Fatalf("another login got %q", got)
	}
}

func TestRedirectsStayInside(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Location", q.URL.Query().Get("to"))
		w.WriteHeader(302)
	})
	at := r.open()
	own := fmt.Sprintf("http://localhost:%d", r.port)
	for to, want := range map[string]string{
		"/a?b=1":                at + "/a?b=1",
		own + "/a":              at + "/a",
		own:                     at + "/",
		"next":                  at + "/dir/next",
		"https://example.com/":  "https://example.com/",
		"http://localhost:1/up": "http://localhost:1/up",
	} {
		resp, _ := r.get(t, at+"/dir/x?to="+strings.ReplaceAll(to, "&", "%26"), nil)
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("%s → %s, want %s", to, got, want)
		}
	}
	resp, _ := r.get(t, "/src/a.js?t=1", map[string]string{"Referer": r.srv.URL + at + "/src/main.js", "Origin": "null"})
	if resp.Header.Get("Location") != at+"/src/a.js?t=1" || resp.Header.Get("Access-Control-Allow-Origin") != "null" {
		t.Errorf("a script's import → %v", resp.Header)
	}
}

func TestPagesAreRewritten(t *testing.T) {
	const page = `<!doctype html><html><head><title>a "/b"</title><script type="module">import x from "/@refresh"; import("/y"); a = "/keep"</script>` +
		`<link rel="stylesheet" href="/a.css" integrity="sha256-x"><style>b{background:url(/i.png)}</style></head>` +
		`<body><img src="/p.svg" srcset="/p.svg 1x, /q.svg 2x"><img src="//cdn.test/x.png"><img src="rel.png"><a href="/two">two</a>` +
		`<script type="importmap">{"imports":{"a":"/a.js"}}</script><script src="/m.js"></script><p>5 < 6 & "/x"</p></body></html>`
	const script = `import{a}from"/src/a.js";export*from '/src/b.js';const c=()=>import("/c.js");import"//cdn/x.js";fetch("/api")`
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) {
		body := page
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if q.URL.Path == "/s.js" {
			body = script
			w.Header().Set("Content-Type", "text/javascript")
		}
		if q.Header.Get("Accept-Encoding") == "gzip" {
			w.Header().Set("Content-Encoding", "gzip")
			zw := gzip.NewWriter(w)
			_, _ = zw.Write([]byte(body))
			zw.Close()
			return
		}
		fmt.Fprint(w, body)
	})
	at := r.open()
	for _, enc := range []string{"identity", "br, gzip"} {
		resp, got := r.get(t, at+"/", map[string]string{"Accept-Encoding": enc})
		if resp.Header.Get("Content-Encoding") != "" {
			t.Fatalf("still packed: %v", resp.Header)
		}
		for _, want := range []string{
			`from "` + at + `/@refresh"`, `import("` + at + `/y")`, `a = "/keep"`, `href="` + at + `/a.css"`, `data-integrity=`, `url(` + at + `/i.png)`,
			`src="` + at + `/p.svg"`, at + `/q.svg 2x`, `src="//cdn.test/x.png"`, `src="rel.png"`, `<a href="/two">`, `"a":"` + at + `/a.js"`,
			`<script src="` + at + `/m.js">`, `<p>5 < 6 & "/x"</p>`, `<title>a "/b"</title>`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %s in\n%s", enc, want, got[strings.Index(got, "</script>"):])
			}
		}
		// Before every script of the page.
		if i, j := strings.Index(got, "__rift"), strings.Index(got, "@refresh"); i < 0 || i > j {
			t.Errorf("the shim comes at %d, the page's first script at %d", i, j)
		}
		_, got = r.get(t, at+"/s.js", map[string]string{"Accept-Encoding": enc})
		want := `import{a}from"` + at + `/src/a.js";export*from '` + at + `/src/b.js';const c=()=>import("` + at + `/c.js");import"//cdn/x.js";fetch("/api")`
		if got != want {
			t.Errorf("script = %s\nwant %s", got, want)
		}
	}
	if got := string(rewriteHTML([]byte("just text"), at, 1)); !strings.HasPrefix(got, "just text<script>") {
		t.Errorf("a page without tags = %.40s", got)
	}
}

func TestLeavingThePageGoesThroughTheShim(t *testing.T) {
	for in, want := range map[string]string{
		`location.href="/a"`:                    `__riftLocation.href="/a"`,
		`if(x)window.location.href = y`:         `if(x)window.__riftLocation.href = y`,
		`window.location="/a"`:                  `window.__riftLocation.href="/a"`,
		`document.location = a`:                 `document.__riftLocation.href = a`,
		`location.assign("/a")`:                 `__riftLocation.assign("/a")`,
		`window.location.replace(u)`:            `window.__riftLocation.replace(u)`,
		`location.replace("/a")`:                `__riftLocation.replace("/a")`,
		"a;location.replace(`/a`)":              "a;__riftLocation.replace(`/a`)",
		`location.replace(/a/g,"b")`:            `location.replace(/a/g,"b")`,
		`router.location.href="/a"`:             `router.location.href="/a"`,
		`if(location.href=="/a")`:               `if(location.href=="/a")`,
		`let{pathname:p}=window.location;`:      `let{pathname:p}=window.__riftLocation;`,
		`const { history, location } = window;`: `const { history, __riftLocation: location } = window;`,
		`const p=location.href`:                 `const p=location.href`,
		`const location=useLocation()`:          `const location=useLocation()`,
		`e={location:window.location,a:"b=c"}`:  `e={location:window.__riftLocation,a:"b=c"}`,
	} {
		if got := string(rewriteScript([]byte(in), "/preview/x")); got != want {
			t.Errorf("%s → %s, want %s", in, got, want)
		}
	}
	if strings.ContainsFunc(shim, func(r rune) bool { return r > 127 }) || !strings.Contains(shim, `\u8fd9`) {
		t.Error("the shim does not survive a page in another encoding")
	}
	if got := string(rewriteHTML([]byte(`<b onclick="location.href='/a'">`), "/preview/x", 1)); !strings.Contains(got, "__riftLocation.href=&#39;/a&#39;") {
		t.Errorf("a handler in the page = %s", got[strings.LastIndex(got, "<b"):])
	}
}

func TestLongAndOtherBodiesPassUntouched(t *testing.T) {
	long := bytes.Repeat([]byte(`import "/x";`), maxRewrite/12+10)
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/long.js":
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(long)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"src":"/x"}`)
		}
	})
	at := r.open()
	if _, got := r.get(t, at+"/long.js", nil); got != string(long) {
		t.Errorf("long script: %d bytes, want %d", len(got), len(long))
	}
	if _, got := r.get(t, at+"/data", nil); got != `{"src":"/x"}` {
		t.Errorf("json = %s", got)
	}
}

func TestPreflightIsAnsweredForThePage(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {})
	at := r.open()
	resp, _ := r.send(t, "OPTIONS", at+"/api", map[string]string{"Origin": "null", "Access-Control-Request-Method": "PUT", "Access-Control-Request-Headers": "x-token"})
	if resp.Header.Get("Access-Control-Allow-Methods") != "PUT" || resp.Header.Get("Access-Control-Allow-Headers") != "x-token" || resp.Header.Get("Access-Control-Allow-Origin") != "null" {
		t.Fatalf("%v", resp.Header)
	}
	if len(r.seen) != 0 {
		t.Fatal("the page's server was asked")
	}
	// Another site's, or the page's own use of OPTIONS, is not.
	resp, _ = r.send(t, "OPTIONS", at+"/api", map[string]string{"Origin": "https://evil.test", "Access-Control-Request-Method": "PUT"})
	if resp.Header.Get("Access-Control-Allow-Origin") != "" || len(r.seen) != 1 {
		t.Fatalf("evil.test: %v, asked %d", resp.Header, len(r.seen))
	}
}

func TestEndsWithTimeLoginAndAccess(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "page") })
	ok := func(at string, want int) {
		t.Helper()
		if resp, _ := r.get(t, at+"/", nil); resp.StatusCode != want {
			t.Fatalf("= %d, want %d", resp.StatusCode, want)
		}
	}
	at := r.open()
	if again := r.open(); again != at {
		t.Fatal("the same page got another address")
	}
	ok(at, 200)
	r.pass(t, maxIdle-time.Second)
	ok(at, 200) // used again, so it goes on
	r.pass(t, maxIdle-time.Second)
	ok(at, 200)
	r.pass(t, maxIdle)
	ok(at, 410)
	next := r.open()
	if next == at {
		t.Fatal("an ended address came back")
	}
	for range 17 {
		r.pass(t, maxIdle-time.Second)
		r.get(t, next+"/", nil)
	}
	ok(next, 410) // eight hours, however busy
	last := r.open()
	ok(last, 200)
	r.valid.Store(false)
	ok(last, 410)
	r.valid.Store(true)
	ok(last, 410) // for good
}

func TestOpenSocketEndsWithTheLogin(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, q *http.Request) {
		c, err := websocket.Accept(w, q, nil)
		if err != nil {
			return
		}
		for {
			typ, b, err := c.Read(ctxbg)
			if err != nil {
				return
			}
			_ = c.Write(ctxbg, typ, b)
		}
	})
	at := r.open()
	ws, _, err := websocket.Dial(t.Context(), r.srv.URL+at+"/hot", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"null"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	_ = ws.Write(t.Context(), websocket.MessageText, []byte("hi"))
	if _, b, err := ws.Read(t.Context()); err != nil || string(b) != "hi" {
		t.Fatalf("echo = %q %v", b, err)
	}
	// An open socket keeps an otherwise idle page.
	r.now.Add(int64(maxIdle + time.Minute))
	r.m.Sweep(t.Context())
	_ = ws.Write(t.Context(), websocket.MessageText, []byte("still"))
	if _, b, err := ws.Read(t.Context()); err != nil || string(b) != "still" {
		t.Fatalf("after idling = %q %v", b, err)
	}
	r.valid.Store(false)
	r.m.Sweep(t.Context())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, _, err := ws.Read(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("the socket outlived the login: %v", err)
	}
}

func TestTooManyDropTheLeastUsed(t *testing.T) {
	r := newRig(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "page") })
	first := r.open()
	theirs, _ := r.m.Open(r.owner("other", "x"), "box", r.port, r.dial)
	var second string
	for i := 1; i < maxPerUser; i++ {
		r.pass(t, time.Second)
		p, _ := r.m.Open(r.owner("u", fmt.Sprint(i)), "box", r.port, r.dial)
		if i == 1 {
			second = p
		}
	}
	r.pass(t, time.Second)
	r.get(t, first+"/", nil)
	r.m.Open(r.owner("u", "one more"), "box", r.port, r.dial)
	for at, want := range map[string]int{first: 200, second: 410, theirs: 200} {
		if resp, _ := r.get(t, at+"/", nil); resp.StatusCode != want {
			t.Errorf("%d, want %d", resp.StatusCode, want)
		}
	}
}

func TestSaysWhyThePageIsUnreachable(t *testing.T) {
	r := newRig(t, func(http.ResponseWriter, *http.Request) {})
	for _, c := range []struct {
		err  error
		want string
	}{
		{&UserError{"这个端口没有服务在运行<b>"}, "这个端口没有服务在运行&lt;b&gt;"},
		{errors.New("dial tcp 10.0.0.1: secret"), "网页没有回应"},
	} {
		at, _ := r.m.Open(r.owner("u", c.want), "box", r.port, func(context.Context) (net.Conn, error) { return nil, c.err })
		resp, body := r.get(t, at+"/", nil)
		if resp.StatusCode != 502 || !strings.Contains(body, c.want) || strings.Contains(body, "secret") {
			t.Errorf("%v = %d %s", c.err, resp.StatusCode, body)
		}
	}
}
