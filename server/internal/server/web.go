package server

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// webdist is filled by `npm run build` in web/ (vite outDir).
//
//go:embed all:webdist
var webdist embed.FS

// webUI serves the built admin page; unknown paths fall back to index.html for client-side routing.
func webUI() http.Handler {
	sub, _ := fs.Sub(webdist, "webdist")
	files := http.FileServerFS(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if _, err := fs.Stat(sub, p); p == "" || err != nil {
			index, err := fs.ReadFile(sub, "index.html")
			if err != nil {
				http.Error(w, "web UI not built: run `npm run build` in web/", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Write(index)
			return
		}
		if strings.HasPrefix(p, "assets/") { // content-hashed by vite
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	})
}
