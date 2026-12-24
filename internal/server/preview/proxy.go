package preview

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
)

// maxRewrite bounds what is held in memory to be rewritten; anything longer goes through as it is.
const maxRewrite = 32 << 20

// dropped are response headers that would act on rift-server's own address, or that a sandboxed page trips over.
var dropped = []string{
	"Set-Cookie", "Clear-Site-Data", "Strict-Transport-Security", "Alt-Svc", "Service-Worker-Allowed",
	"Nel", "Report-To", "Reporting-Endpoints", "Content-Security-Policy", "Content-Security-Policy-Report-Only",
	"X-Frame-Options", "Referrer-Policy", "Cross-Origin-Opener-Policy", "Cross-Origin-Embedder-Policy", "Cross-Origin-Resource-Policy",
	"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Access-Control-Expose-Headers",
}

func newProxy(id string, port int, jar *cookiejar.Jar, rt http.RoundTripper) *httputil.ReverseProxy {
	local := localURL(port)
	base := Prefix + id
	// Browsers take localhost for secure, so cookies marked Secure count too.
	jarURL := func(path string) *url.URL { return &url.URL{Scheme: "https", Host: "localhost", Path: path} }
	return &httputil.ReverseProxy{
		Transport:     rt,
		FlushInterval: -1,
		ErrorHandler:  func(w http.ResponseWriter, _ *http.Request, err error) { failFor(w, err) },
		Rewrite: func(pr *httputil.ProxyRequest) {
			o := pr.Out
			o.URL.Scheme, o.URL.Host, o.Host = local.Scheme, local.Host, local.Host
			o.Header.Del("Cookie")
			for _, c := range jar.Cookies(jarURL(o.URL.Path)) {
				o.AddCookie(c)
			}
			if o.Header.Get("Origin") != "" {
				o.Header.Set("Origin", local.String())
			}
			if ref := localReferer(pr.In, local); ref != "" {
				o.Header.Set("Referer", ref)
			} else {
				o.Header.Del("Referer")
			}
			// Development servers refuse what looks like another site asking.
			if o.Header.Get("Sec-Fetch-Site") == "cross-site" {
				o.Header.Set("Sec-Fetch-Site", "same-origin")
			}
			// Only gzip can be unpacked here to be rewritten.
			if strings.Contains(o.Header.Get("Accept-Encoding"), "gzip") {
				o.Header.Set("Accept-Encoding", "gzip")
			} else {
				o.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if cs := resp.Cookies(); len(cs) > 0 {
				for _, c := range cs {
					c.Domain = ""
				}
				jar.SetCookies(jarURL(resp.Request.URL.Path), cs)
			}
			h := resp.Header
			var names []string
			for k := range h {
				names = append(names, k)
			}
			for _, k := range dropped {
				h.Del(k)
			}
			if resp.StatusCode == http.StatusSwitchingProtocols {
				return nil
			}
			h.Set("Access-Control-Expose-Headers", strings.Join(names, ", "))
			if loc := h.Get("Location"); loc != "" {
				h.Set("Location", movedTo(loc, resp.Request.URL, local, base))
			}
			return rewriteBody(resp, base, port)
		},
	}
}

// localReferer is the page's own address in place of the preview's.
func localReferer(r *http.Request, local *url.URL) string {
	ref, err := url.Parse(r.Referer())
	if err != nil || ref.Host != r.Host {
		return ""
	}
	id, path := idOf(ref)
	if id == "" {
		return ""
	}
	out := local.String() + path
	if q := withoutParam(ref.RawQuery); q != "" {
		out += "?" + q
	}
	return out
}

// movedTo keeps a redirect to the page's own server inside the preview.
func movedTo(loc string, at, local *url.URL, base string) string {
	u, err := at.Parse(loc)
	if err != nil {
		return loc
	}
	name := u.Hostname()
	if u.Port() != local.Port() || name != "localhost" && name != "127.0.0.1" && name != "::1" && name != "0.0.0.0" {
		return loc
	}
	out := base + u.EscapedPath()
	if u.EscapedPath() == "" {
		out += "/"
	}
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.EscapedFragment()
	}
	return out
}

func rewriteBody(resp *http.Response, base string, port int) error {
	if resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusNotModified || resp.StatusCode == http.StatusNoContent ||
		resp.Request.Method == http.MethodHead {
		return nil
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	var rewrite func([]byte, string) []byte
	switch kind {
	case "text/html", "application/xhtml+xml":
		rewrite = func(b []byte, base string) []byte { return rewriteHTML(b, base, port) }
	case "text/javascript", "application/javascript", "application/x-javascript":
		rewrite = rewriteScript
	default:
		return nil
	}
	enc := resp.Header.Get("Content-Encoding")
	if enc != "" && enc != "gzip" && enc != "identity" {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxRewrite+1))
	if err != nil {
		return fmt.Errorf("read page: %w", err)
	}
	if len(raw) > maxRewrite {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(raw), resp.Body), resp.Body}
		return nil
	}
	_ = resp.Body.Close()
	body := raw
	if enc == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			return fmt.Errorf("unpack page: %w", err)
		}
		if body, err = io.ReadAll(io.LimitReader(zr, maxRewrite+1)); err != nil {
			return fmt.Errorf("unpack page: %w", err)
		}
		if len(body) > maxRewrite {
			resp.Body = io.NopCloser(bytes.NewReader(raw))
			return nil
		}
	}
	body = rewrite(body, base)
	resp.Header.Del("Content-Encoding")
	resp.Header.Del("Accept-Ranges")
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	resp.ContentLength = int64(len(body))
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return nil
}

// fail answers with a page of its own, confined like any other under a preview.
func fail(w http.ResponseWriter, status int, msg string) {
	h := w.Header()
	confine(h)
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>打不开网页</title>`+
		`<style>body{font:16px/1.6 system-ui,sans-serif;margin:20vh auto 0;max-width:28em;padding:0 24px;color-scheme:light dark}</style></head><body><p>%s</p></body></html>`, html.EscapeString(msg))
}
