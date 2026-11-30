package api

import (
	"fmt"
	"io/fs"
	"net/http"
	"strings"
)

// ui serves the single-page app, sending index.html for client-side routes.
func (s *Server) ui() http.Handler {
	page := s.page()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/debug/") {
			http.NotFound(w, r) // profiles live on the metrics listener only; never the page for an unknown path
			return
		}
		page.ServeHTTP(w, r)
	})
}

func (s *Server) page() http.Handler {
	if s.UI == nil {
		return http.HandlerFunc(noUI)
	}
	if _, err := fs.Stat(s.UI, "index.html"); err != nil {
		return http.HandlerFunc(noUI)
	}
	files := textFiles(s.UI, http.FileServerFS(s.UI))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path != "" {
			if _, err := fs.Stat(s.UI, path); err == nil {
				if strings.HasPrefix(path, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, s.UI, "index.html")
	})
}

func noUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "Launchway is running, but this build has no web UI. Build it with: make web")
}
