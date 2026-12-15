// Package web serves the browser app built from the desktop renderer (decision 0077).
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// CSP allows only this server's own scripts and connections; inline styles match the desktop renderer's policy.
const CSP = "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' blob: data:; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// placeholder answers when this binary was built without `make web`; the built files are not checked in.
const placeholder = `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>Rift</title></head>` +
	`<body><p>这个版本的 rift-server 没有打包网页版。</p></body></html>`

// Handler serves the built files, falling back to index.html for app routes.
func Handler() http.Handler {
	return handler(mustSub(dist, "dist"))
}

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}

func handler(files fs.FS) http.Handler {
	fileServer := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", CSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(files, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					h.Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		h.Set("Cache-Control", "no-cache")
		b, err := fs.ReadFile(files, "index.html")
		if err != nil {
			b = []byte(placeholder)
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})
}
