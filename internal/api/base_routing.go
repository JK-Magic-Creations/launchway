package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Which Organization a request is for (stage S8 of the wall, docs/development/the-wall.md). It is decided from the
// address the request came to, before anything else is read: no sign-in, no token, no body. With one Organization
// (the default, and every installation until multi_base is turned on) nothing here does anything and every request is
// the default Organization's.

// baseRouting resolves the request's Organization and carries it in the request's context. An address that names no
// active Organization gets one answer, whatever the reason (unknown, suspended, reserved, malformed, the bare domain):
// the same status, headers and body for all of them.
//
// other is what an Organization other than the server's own is served by: the same routes and the Git address aliases,
// without the container registry, which is not Organization-scoped yet.
func (s *Server) baseRouting(next, other http.Handler) http.Handler {
	if !s.Engine.Bases().Multi() {
		return next
	}
	if s.Router == nil {
		// Several Organizations are on and nothing says which one a request is for: answer none of them.
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { writeErr(w, http.StatusNotFound, "not found") })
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
		if sc != s.Engine.LiveScope() {
			other.ServeHTTP(w, r)
			return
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

// baseAware says whether a route reads and writes only through the Organization's scope: the configuration and
// variable routes (stage S4), and the few that touch no Organization's data. Every other route still acts on the
// installation's one set of tables (the run engine, Git hosting and the rest move in their stages), so a request
// for an Organization other than the server's own gets the not-found answer there instead of the default
// Organization's data. A route joins this list in the change that moves what it reads.
func baseAware(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	switch {
	case path == "/healthz", path == "/readyz", path == "/api/v1/info", path == "/mcp":
		return true
	case path == "/api/v1/config" || strings.HasPrefix(path, "/api/v1/config/"):
		return true
	case strings.HasPrefix(path, "/api/v1/projects/{name}/applications/{service}/config"), strings.HasPrefix(path, "/api/v1/projects/{name}/config-changes"),
		strings.HasPrefix(path, "/ofrep/"), path == "/flagd/v1/flags":
		return true // application configuration (schema 81) is kept per Organization; its toggles are not, and are not served in another Organization
	case path == "/api/v1/variables" || strings.HasPrefix(path, "/api/v1/variables/"), path == "/api/v1/projects/{name}/variables":
		return true
	case isGitRoute(pattern):
		// Git over HTTP: the repository is found in the Organization the address names, so a clone, a fetch, a push and a
		// ref listing against another Organization's repository is answered as one that does not exist.
		return true
	case path == "/api/runner/v2/join", path == "/api/runner/v2/token", path == "/api/runner/v2/rotate", path == "/api/runner/v1/lease":
		// A runner enrols in, and gets its tokens from, the Organization whose address it was given; it leases work of that
		// Organization only (and, until the run engine moves, that is none for any but the default one).
		return true
	case path == "/api/v1/cache-policy":
		return true // an Organization's own default policy for build caches (schema 90); the project routes read the Projects, which are not Organization tables yet
	case path == "/api/v1/runners":
		return true // the Runners' roster of the Organization (schema 90); what a runner holds is the default Organization's until the Flight engine moves
	case path == "/api/v1/runner-join-tokens" || strings.HasPrefix(path, "/api/v1/runner-join-tokens/"),
		path == "/api/v1/runners/{id}/revoke", path == "/api/v1/runners/{id}/rotate":
		return true
	case path == "/api/v1/repositories", path == "/api/v1/repositories/{owner}/{name}":
		return true
	case path == "/api/v1/repository-trash" || strings.HasPrefix(path, "/api/v1/repository-trash/"):
		return true
	case path == "/api/v1/user/ssh-keys" || strings.HasPrefix(path, "/api/v1/user/ssh-keys/"):
		return true
	case strings.HasPrefix(path, "/api/v1/repositories/{owner}/{name}/deploy-keys"):
		return true
	case path == "/api/v1/repositories/{owner}/{name}/protected-branches", path == "/api/v1/repositories/{owner}/{name}/protected-tags":
		return true // the rules of a repository (schema 87)
	case strings.HasPrefix(path, "/api/v1/repositories/{owner}/{name}/hooks"), strings.HasPrefix(path, "/api/v1/owners/{owner}/hooks"):
		return true // webhooks and their deliveries (schema 87)
	case path == "/api/v1/mirrors", strings.HasPrefix(path, "/api/v1/repositories/{owner}/{name}/mirrors"), path == "/api/v1/repositories/{owner}/{name}/stop-mirroring":
		return true // pull and push mirrors (schema 89); the sync loop walks the Organizations
	case strings.HasPrefix(path, "/api/v1/repositories/{owner}/{name}/archive/issues"):
		return true // the issues imported from outside and their comments (schema 89)
	case path == "/api/v1/repositories/{owner}/{name}/languages", path == "/api/v1/repositories/{owner}/{name}/contributors",
		path == "/api/v1/owners/{owner}/fork-settings":
		return true // the languages and contributors of the Overview and an owner's fork switch (schema 89)
	case pullRouteIsScoped(path):
		return true // pull requests, their conversation, merge queue and settings (schema 88)
	}
	return false
}

// liveRequest says whether a request is for the Organization the server runs on (the default one): the jobs and the
// installation's own lists that are not Organization-scoped yet (project watchers, token repository lists, work
// items) are only touched for it.
func (s *Server) liveRequest(r *http.Request) bool {
	return s.baseScope(r) == s.Engine.LiveScope()
}

// liveContext is liveRequest for work that has only a context (what the pull request service tells the rest of the
// system): the work of the Organization the server runs on. The projects, the work items, the notification rules and the
// runs are the installation's own until their stages move (S2, S4, S6), so what a pull request of another Organization
// would do to them is not done.
func (s *Server) liveContext(ctx context.Context) bool {
	return s.Engine.ScopeOf(ctx) == s.Engine.LiveScope()
}

// baseGate refuses, with the uniform not-found answer, a request for another Organization on a route that is not
// yet Organization-scoped. It covers the tools of the MCP endpoint too, which call the routes in process with the
// request's context.
func (s *Server) baseGate(pattern string, h http.Handler) http.Handler {
	if baseAware(pattern) {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if sc, ok := store.ScopeFrom(r.Context()); ok && sc != s.Engine.LiveScope() {
			writeErr(w, http.StatusNotFound, "not found")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// policyOf is the role policy an identity is judged by: the server's own for the Organization it runs, and for any other
// the one BasePolicy gives for that Organization. Without BasePolicy, or with no policy for it, nobody has any role there:
// the roles of the installation's bootstrap file are the default Organization's and are never applied to another's people.
func (s *Server) policyOf(id *identity) *auth.Policy {
	if id == nil || id.base == s.Engine.LiveScope() || !id.base.Valid() && !s.Engine.Bases().Multi() {
		return s.cur().Policy
	}
	if s.BasePolicy != nil {
		if p := s.BasePolicy(id.base); p != nil {
			return p
		}
	}
	p, _ := auth.NewPolicy(nil)
	return p
}

// pullRouteIsScoped says whether a pull request route reads and writes only through the Organization's scope: the pull
// requests themselves, their comments, reviews, review requests, viewed marks, merge queue, the pull request settings
// and the lists of what waits on a person. What stays out of the list reads the run engine (the checks of a pull
// request, stage S2) or the work items (stage S4): those answer not-found for another Organization until they move.
func pullRouteIsScoped(path string) bool {
	const repo = "/api/v1/repositories/{owner}/{name}"
	switch path {
	case repo + "/pulls", repo + "/pulls/{number}", repo + "/pulls/from-fork", repo + "/pull-settings", repo + "/merge-rules", "/api/v1/pulls/inbox", repo + "/compare":
		return true
	}
	rest, ok := strings.CutPrefix(path, repo+"/pulls/{number}/")
	if !ok {
		return false
	}
	switch rest {
	case "merge", "revert", "files", "patch", "commits", "conversation", "comments", "comments/{id}", "comments/{id}/apply", "suggestions/apply",
		"reviews", "reviews/{id}/dismiss", "review-requests", "review-requests/{reviewer}", "queue", "update-branch", "viewed",
		"maintainer-edits", "approve-run", "conflicts", "conflicts/resolve", "owners":
		return true
	}
	return false
}
