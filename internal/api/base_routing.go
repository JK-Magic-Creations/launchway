package api

import (
	"net/http"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Which Organization a request is for (stage S8 of the wall, docs/development/the-wall.md). It is decided from the
// address the request came to, before anything else is read: no sign-in, no token, no body. With one Organization
// (the default, and every installation until multi_base is turned on) nothing here does anything and every request is
// the default Organization's.

// baseRouting resolves the request's Organization and carries it in the request's context. An address that names no
// active Organization gets one answer, whatever the reason (unknown, suspended, reserved, malformed, the bare domain):
// the same status, headers and body as a path that does not exist.
func (s *Server) baseRouting(next http.Handler) http.Handler {
	if s.Router == nil || !s.Engine.Bases().Multi() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, path, err := s.Router.ScopeForRequest(r.Context(), r.Host, r.URL.Path)
		if err != nil {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		if path != r.URL.Path {
			r2 := r.Clone(store.WithScope(r.Context(), sc))
			r2.URL.Path, r2.URL.RawPath = path, ""
			r = r2
		} else {
			r = r.WithContext(store.WithScope(r.Context(), sc))
		}
		next.ServeHTTP(w, r)
	})
}

// baseScope is the Organization a handler acts for. With one Organization it is the default one; with several it is the
// one the request was resolved to, and a request that was not resolved has none, so that the store refuses it.
func (s *Server) baseScope(r *http.Request) store.Scope {
	if sc, ok := store.ScopeFrom(r.Context()); ok {
		return sc
	}
	if s.Engine.Bases().Multi() {
		return store.Scope{}
	}
	return s.Engine.LiveScope()
}
