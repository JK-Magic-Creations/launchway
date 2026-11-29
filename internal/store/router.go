package store

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Request routing (stage S8): which Organization a request is for, decided from the
// address it came to before anything else about it is read (no sign-in, no
// token, no body). With one Organization the answer is always the default one
// and the address is ignored. With several, an address that names no active
// Organization (unknown, suspended, reserved, malformed, the bare domain) gets
// the one error ErrNotFound, after the same single lookup, so a visitor learns
// nothing about which Organizations exist.

// PathPrefix is the first segment of the path form: /b/<label>/...
const PathPrefix = "/b/"

// Router resolves requests to Scopes.
type Router struct {
	reg        *Registry
	suffix     string // ".example.com" for the pattern "*.example.com"; empty: no host form
	pathPrefix bool

	mu     sync.Mutex
	bases  map[BaseID]baseEntry
	lookup func(ctx context.Context, id BaseID) (Base, error) // the registry's, unless a test says otherwise
}

// NewRouter returns the router. hostPattern is a wildcard domain ("*.example.com": the part
// that stands for the star is the Organization's label) or empty; pathForm turns on
// the path form (/b/<label>/) for installations that have one host name. With the
// switch off (reg.Multi() is false) both are ignored.
func NewRouter(reg *Registry, hostPattern string, pathForm bool) (*Router, error) {
	rt := &Router{reg: reg, pathPrefix: pathForm}
	if hostPattern != "" {
		sfx, err := patternSuffix(hostPattern)
		if err != nil {
			return nil, err
		}
		rt.suffix = sfx
		reg.SetDomainSuffix(sfx)
	}
	if reg.Multi() && rt.suffix == "" && !pathForm {
		return nil, fmt.Errorf("several Organizations are on, but neither bases.host (a wildcard domain such as *.example.com) nor bases.path_prefix is set, so no request could be told which Organization it is for")
	}
	return rt, nil
}

// patternSuffix checks a wildcard domain and returns the part after the star.
func patternSuffix(p string) (string, error) {
	p = strings.ToLower(strings.TrimSpace(p))
	if !strings.HasPrefix(p, "*.") || strings.Count(p, "*") != 1 {
		return "", fmt.Errorf("bases.host %q: write a wildcard domain such as *.example.com", p)
	}
	rest := p[1:] // ".example.com"
	if !strings.Contains(rest[1:], ".") {
		return "", fmt.Errorf("bases.host %q: a wildcard needs a domain of at least two parts, such as *.example.com", p)
	}
	for _, label := range strings.Split(rest[1:], ".") {
		if label == "" || !labelRe.MatchString(label) {
			return "", fmt.Errorf("bases.host %q is not a domain name", p)
		}
	}
	return rest, nil
}

// ScopeForRequest is the router's door: the Organization a request addressed to host with
// URL path path is for, and the path with the Organization's prefix removed (path form;
// otherwise path unchanged). It is the only call that turns an address into a
// Scope, and the architecture test names the file that may make it.
func (rt *Router) ScopeForRequest(ctx context.Context, host, path string) (Scope, string, error) {
	if !rt.reg.Multi() {
		return rt.reg.DefaultScope(), path, nil
	}
	host = cleanHost(host)
	if rt.pathPrefix && rt.suffix == "" {
		label, rest, ok := splitPrefix(path)
		sc, err := rt.reg.ScopeForHandle(ctx, labelOrDecoy(label, ok))
		if err != nil || !ok {
			return Scope{}, path, ErrNotFound
		}
		return sc, rest, nil
	}
	// A host that was given to one Organization by name (its own domain) is looked up, but never under the wildcard
	// domain: there the label alone decides, so a host name recorded for one Organization cannot be another's address.
	if rt.suffix == "" || !strings.HasSuffix(host, rt.suffix) {
		if sc, err := rt.reg.ScopeForHost(ctx, host); err == nil {
			return sc, path, nil
		}
	}
	label, ok := "", false
	if rt.suffix != "" && strings.HasSuffix(host, rt.suffix) {
		label, ok = strings.TrimSuffix(host, rt.suffix), true
		if strings.Contains(label, ".") {
			ok = false
		}
	}
	sc, err := rt.reg.ScopeForHandle(ctx, labelOrDecoy(label, ok))
	if err != nil || !ok {
		return Scope{}, path, ErrNotFound
	}
	return sc, path, nil
}

// ScopeForSSHUser is the door of Git over SSH: the Organization an SSH connection is for, from the user name the client
// connected as. With one Organization it is always the default one. With several, "git+<label>" is the Organization with
// that label (an unknown, suspended or reserved label is refused as an unknown key is, after the same lookup) and any
// other user name, "git" the usual, is the default Organization, as it was before there were several.
func (rt *Router) ScopeForSSHUser(ctx context.Context, user string) (Scope, error) {
	if !rt.reg.Multi() {
		return rt.reg.DefaultScope(), nil
	}
	label, ok := strings.CutPrefix(strings.ToLower(user), "git+")
	if !ok {
		return rt.reg.DefaultScope(), nil
	}
	sc, err := rt.reg.ScopeForHandle(ctx, labelOrDecoy(label, true))
	if err != nil || label == "" {
		return Scope{}, ErrNotFound
	}
	return sc, nil
}

// labelOrDecoy keeps the cost of an address that cannot name an Organization the same as one that does: it
// is looked up like any other, finds nothing, and gets the same answer.
func labelOrDecoy(label string, ok bool) string {
	if !ok || !handleRe.MatchString(label) || reserved[label] {
		return "-"
	}
	return label
}

func splitPrefix(path string) (label, rest string, ok bool) {
	if !strings.HasPrefix(path, PathPrefix) {
		return "", path, false
	}
	p := path[len(PathPrefix):]
	i := strings.IndexByte(p, '/')
	if i < 0 {
		return p, "/", p != ""
	}
	return p[:i], p[i:], i > 0
}

func cleanHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if hh, _, err := net.SplitHostPort(h); err == nil {
		h = hh
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(h, "."), "["), "]")
}

// PatternSuffix returns the part after the star of a wildcard domain such as *.example.com, and an error if it is not one.
func PatternSuffix(p string) (string, error) { return patternSuffix(p) }

// IsReservedHandle reports whether a label is one no Organization may take.
func IsReservedHandle(label string) bool { return reserved[strings.ToLower(label)] }

type scopeKey struct{}

// WithScope returns a context that carries the Organization a request was resolved to. Only a
// Scope that one of the doors issued can be put there; nothing here can make one.
func WithScope(ctx context.Context, sc Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, sc)
}

// ScopeFrom returns the Organization the request was resolved to; false if there was none.
func ScopeFrom(ctx context.Context) (Scope, bool) {
	sc, ok := ctx.Value(scopeKey{}).(Scope)
	return sc, ok && sc.Valid()
}

// CloneHost is where an Organization's own address is, for the clone addresses of its repositories.
type CloneHost struct {
	// HTTPSBase is the address clients reach the Organization at (https://acme.example.com, or the server's address
	// with /b/<label> after it), without a trailing slash.
	HTTPSBase string
	// SSHUser is the user name Git over SSH is reached as for the Organization ("git+<label>").
	SSHUser string
}

// CloneHost says where an Organization is reached, built from the address the server itself is reached at (its scheme and
// port are kept): under the wildcard domain by its label, at a host of its own when it has one, or under /b/<label> in the
// path form. It says false for the default Organization, which is the server's own address, and when several
// Organizations are not on.
func (rt *Router) CloneHost(ctx context.Context, sc Scope, server string) (CloneHost, bool) {
	if !rt.reg.Multi() || !sc.Valid() || sc == rt.reg.DefaultScope() {
		return CloneHost{}, false
	}
	b, ok := rt.baseOf(ctx, sc.id)
	if !ok {
		return CloneHost{}, false
	}
	scheme, port := "https", ""
	if u, err := url.Parse(server); err == nil && u.Host != "" {
		scheme, port = u.Scheme, u.Port()
	}
	withPort := func(h string) string {
		if port != "" {
			return h + ":" + port
		}
		return h
	}
	out := CloneHost{SSHUser: "git+" + b.Handle}
	host := strings.ToLower(b.Host)
	switch {
	case host != "" && (rt.suffix == "" || !strings.HasSuffix(host, rt.suffix)):
		out.HTTPSBase = scheme + "://" + withPort(host)
	case rt.suffix != "":
		out.HTTPSBase = scheme + "://" + withPort(b.Handle+rt.suffix)
	case rt.pathPrefix:
		out.HTTPSBase = strings.TrimSuffix(server, "/") + PathPrefix + b.Handle
	default:
		return CloneHost{}, false
	}
	return out, true
}

// baseTTL and baseMissTTL are how long an Organization's address is remembered, and how long a failed lookup is (so that
// a database that is down is not asked again by every repository of a list).
const (
	baseTTL      = 30 * time.Second
	baseMissTTL  = 3 * time.Second
	baseCacheMax = 4096
)

type baseEntry struct {
	b  Base
	ok bool
	at time.Time
}

// baseOf finds one Organization's row by its ID. The answer is remembered for a short while (a failure for a shorter one);
// the database is asked outside the lock, so one slow lookup holds up no other Organization's.
func (rt *Router) baseOf(ctx context.Context, id BaseID) (Base, bool) {
	now := time.Now()
	rt.mu.Lock()
	if e, ok := rt.bases[id]; ok {
		ttl := baseTTL
		if !e.ok {
			ttl = baseMissTTL
		}
		if now.Sub(e.at) < ttl {
			rt.mu.Unlock()
			return e.b, e.ok
		}
	}
	rt.mu.Unlock()
	look := rt.lookup
	if look == nil {
		look = rt.reg.base
	}
	b, err := look(ctx, id)
	e := baseEntry{b: b, ok: err == nil, at: time.Now()}
	rt.mu.Lock()
	if rt.bases == nil || len(rt.bases) >= baseCacheMax {
		rt.bases = map[BaseID]baseEntry{}
	}
	rt.bases[id] = e
	rt.mu.Unlock()
	return e.b, e.ok
}
