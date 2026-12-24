package preview

import (
	"bytes"
	_ "embed"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

//go:embed shim.js
var shimSource string

// shim is plain ASCII: it goes into pages of whatever encoding.
var shim = regexp.MustCompile(`[^\x00-\x7f]`).ReplaceAllStringFunc(shimSource, func(s string) string {
	return strings.Trim(strconv.QuoteToASCII(s), `"`)
})

// loads are the attributes a browser fetches by itself, before any script could mend them. Links and forms are left
// alone: the shim sees to them, and frameworks compare what they find with what they sent.
var loads = map[string][]string{
	"script": {"src"}, "link": {"href"}, "img": {"src", "srcset"}, "source": {"src", "srcset"}, "video": {"src", "poster"},
	"audio": {"src"}, "track": {"src"}, "iframe": {"src"}, "embed": {"src"}, "object": {"data"}, "input": {"src"},
	"image": {"href", "xlink:href"}, "use": {"href", "xlink:href"},
}

var (
	// What follows a slash must not be another one, which names a host, nor a star, which begins a comment.
	imports = regexp.MustCompile(`(\b(?:from|import)\s*\(?\s*)(["'])/([^/*"'])`)
	// The window's location is swapped for the shim's: a page leaving for another path cannot be caught in the sandbox,
	// and Safari keeps the preview's path in the address bar, where routers would take it for their own. One that belongs
	// to a router, or a string that goes by that name, is left alone.
	windows   = regexp.MustCompile(`\b(window|document|self|globalThis)\.location\b(\s*=[^=])?`)
	takes     = regexp.MustCompile(`(\{[^{}:]*)\blocation\b([^{}:]*\}\s*=\s*window\b)`)
	leaves    = regexp.MustCompile(`(^|[^.\w$])location(\.href\s*=[^=]|\.assign\(|\.replace\(\s*["'\x60]/[^"'\x60]*["'\x60]\s*\))`)
	mapped    = regexp.MustCompile(`(:\s*")/([^/"])`)
	styleURLs = regexp.MustCompile(`(url\(\s*["']?|@import\s+["'])/([^/])`)
)

func rewriteScript(b []byte, base string) []byte {
	b = imports.ReplaceAll(b, []byte("${1}${2}"+base+"/${3}"))
	b = leaves.ReplaceAll(b, []byte("${1}__riftLocation${2}"))
	b = takes.ReplaceAll(b, []byte("${1}__riftLocation: location${2}"))
	return windows.ReplaceAllFunc(b, func(m []byte) []byte {
		at := windows.FindSubmatch(m)
		out := append(append([]byte{}, at[1]...), ".__riftLocation"...)
		if len(at[2]) > 0 {
			out = append(append(out, ".href"...), at[2]...)
		}
		return out
	})
}

func rewriteStyle(b []byte, base string) []byte {
	return styleURLs.ReplaceAll(b, []byte("${1}"+base+"/${2}"))
}

func rooted(v, base string) (string, bool) {
	t := strings.TrimSpace(v)
	if !strings.HasPrefix(t, "/") || strings.HasPrefix(t, "//") || strings.HasPrefix(t, base+"/") {
		return v, false
	}
	return base + t, true
}

func rootedSet(v, base string) (string, bool) {
	parts := strings.Split(v, ",")
	changed := false
	for i, p := range parts {
		if to, ok := rooted(p, base); ok {
			parts[i], changed = " "+to, true
		}
	}
	return strings.TrimSpace(strings.Join(parts, ",")), changed
}

func shimTag(base string, port int) string {
	return `<script>` + strings.NewReplacer(`'__BASE__'`, strconv.Quote(base), `'__PORT__'`, strconv.Quote(strconv.Itoa(port))).Replace(shim) + `</script>`
}

// rewriteHTML points what the page loads by itself into the preview and puts the shim before every other script; all
// else stays byte for byte.
func rewriteHTML(b []byte, base string, port int) []byte {
	var out bytes.Buffer
	z := html.NewTokenizer(bytes.NewReader(b))
	placed := false
	place := func() {
		if !placed {
			placed = true
			out.WriteString(shimTag(base, port))
		}
	}
	// inside is the raw text element the next text belongs to, and what it holds.
	inside, holds := "", ""
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		raw := bytes.Clone(z.Raw())
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.Data != "html" && t.Data != "head" {
				place()
			}
			if edit(&t, base) {
				out.WriteString(t.String())
			} else {
				out.Write(raw)
			}
			if t.Data == "head" {
				place()
			}
			inside, holds = "", ""
			if tt == html.StartTagToken && (t.Data == "script" || t.Data == "style") {
				inside = t.Data
				for _, a := range t.Attr {
					if a.Key == "type" {
						holds = strings.ToLower(strings.TrimSpace(a.Val))
					}
				}
			}
			continue
		case html.TextToken:
			switch {
			case inside == "style":
				raw = rewriteStyle(raw, base)
			case inside == "script" && holds == "importmap":
				raw = mapped.ReplaceAll(raw, []byte("${1}"+base+"/${2}"))
			case inside == "script" && (holds == "" || holds == "module" || strings.Contains(holds, "javascript")):
				raw = rewriteScript(raw, base)
			}
		case html.EndTagToken:
			inside, holds = "", ""
		}
		out.Write(raw)
	}
	place()
	return out.Bytes()
}

func edit(t *html.Token, base string) bool {
	changed := false
	for i, a := range t.Attr {
		if a.Key == "style" {
			if v := string(rewriteStyle([]byte(a.Val), base)); v != a.Val {
				t.Attr[i].Val, changed = v, true
			}
			continue
		}
		if strings.HasPrefix(a.Key, "on") {
			if v := string(rewriteScript([]byte(a.Val), base)); v != a.Val {
				t.Attr[i].Val, changed = v, true
			}
			continue
		}
		for _, k := range loads[t.Data] {
			if a.Key != k {
				continue
			}
			to, ok := rooted(a.Val, base)
			if k == "srcset" {
				to, ok = rootedSet(a.Val, base)
			}
			if ok {
				t.Attr[i].Val, changed = to, true
			}
		}
		// The page's scripts are changed on the way, so their checksums no longer hold; they come from the same server.
		if a.Key == "integrity" && t.Data != "a" {
			t.Attr[i].Key, changed = "data-integrity", true
		}
	}
	return changed
}
