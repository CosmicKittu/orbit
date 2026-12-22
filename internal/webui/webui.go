// Package webui serves the website that was built into the binary.
package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

const notBuilt = `<!doctype html><meta charset="utf-8"><title>Orbit</title>
<p style="font:16px system-ui;margin:3rem">This Orbit was built without the website. Run <code>make build</code> and install it again. The API and the orbit command still work.</p>`

// Handler serves the embedded website.
func Handler() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // impossible: the folder is embedded above
	}
	return handler(dist)
}

func handler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.Trim(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		if strings.HasPrefix(name, "_next/static/") {
			// These names contain a hash of their content.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if info, err := fs.Stat(dist, name); err == nil {
			if !info.IsDir() {
				files.ServeHTTP(w, r)
				return
			}
			if _, err := fs.Stat(dist, path.Join(name, "index.html")); err == nil {
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if name == "." {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(notBuilt))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		if page, err := fs.ReadFile(dist, "404.html"); err == nil {
			w.Write(page)
		}
	})
}
