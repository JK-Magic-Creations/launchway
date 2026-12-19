package secrets

import (
	"context"
	"path"
	"slices"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

// Use says what a secret is for, which decides where it may go.
type Use string

const (
	// UseEnv is a value handed to a step as an environment variable. It goes nowhere else, so it has no destination.
	UseEnv Use = "env"
	// UseGit is a credential sent to a Git server.
	UseGit Use = "git"
	// UseRegistry is a credential sent to a container or package registry.
	UseRegistry Use = "registry"
)

// valid reports whether u is one of the uses.
func (u Use) valid() bool { return u == UseEnv || u == UseGit || u == UseRegistry }

// sent reports whether a secret of this use is sent to an address, and so has a destination to check.
func (u Use) sent() bool { return u == UseGit || u == UseRegistry }

// Refusals the layer makes before any reader runs.
const (
	// ErrInvalidUse means the use is not one the Station knows.
	ErrInvalidUse Refusal = "secrets: the use is not env, git or registry"
	// ErrNoDestination means a secret that is sent somewhere was asked for without the address it goes to.
	ErrNoDestination Refusal = "secrets: a credential is asked for without the address it goes to"
	// ErrNotAllowed means the Station's ceiling does not allow the store, key, use and destination. It says nothing about whether the
	// secret exists.
	ErrNotAllowed Refusal = "secrets: this Station's ceiling does not allow that"
	// ErrDestination means the credential's list does not hold the address it is to be sent to.
	ErrDestination Refusal = "secrets: the credential may not be sent to that host, port and path"
)

// Rule is one line of a ceiling: the stores and keys (globs where * stops at a slash) a Station will read, for which uses, and for a
// use that is sent somewhere, the destinations it may go to. A destination entry is host, host:port or either with a path prefix,
// and "*" means anywhere.
type Rule struct {
	Stores, Keys []string
	Uses         []Use
	Hosts        []string
}

// Ceiling is what a Station will ever read, whatever the platform says. A request must be allowed by some rule. A Ceiling is made by
// NewCeiling or AllowAll and is not changed after.
type Ceiling struct {
	rules []Rule
}

// NewCeiling checks the rules and makes a ceiling. A rule needs a store glob, a key glob and a use; a rule for git or registry needs
// destinations, each "*" or an entry that parses.
func NewCeiling(rules []Rule) (Ceiling, error) {
	for _, r := range rules {
		if len(r.Stores) == 0 || len(r.Keys) == 0 || len(r.Uses) == 0 {
			return Ceiling{}, ErrBadRule
		}
		for _, g := range slices.Concat(r.Stores, r.Keys) {
			if _, err := path.Match(g, ""); err != nil {
				return Ceiling{}, ErrBadRule
			}
		}
		sent := false
		for _, u := range r.Uses {
			if !u.valid() {
				return Ceiling{}, ErrBadRule
			}
			sent = sent || u.sent()
		}
		if sent && len(r.Hosts) == 0 {
			return Ceiling{}, ErrBadRule
		}
		for _, h := range r.Hosts {
			if _, ok := ParseEntry(h); h != "*" && !ok {
				return Ceiling{}, ErrBadRule
			}
		}
	}
	return Ceiling{rules: slices.Clone(rules)}, nil
}

// AllowAll is the ceiling of a Station whose owner set none: every configured store and key, every use, and any destination the
// credential's own list holds. The Station's store file still decides what exists.
func AllowAll() Ceiling {
	return Ceiling{rules: []Rule{{Stores: []string{"*"}, Keys: []string{"*"}, Uses: []Use{UseEnv, UseGit, UseRegistry}, Hosts: []string{"*"}}}}
}

// allows reports whether some rule allows the request and returns the longest path prefix the rules that do limit the destination to.
func (c Ceiling) allows(req Request) (prefix string, ok bool) {
	for _, r := range c.rules {
		if !matchesAny(r.Stores, req.Ref.Store) || !matchesAny(r.Keys, req.Ref.Key) || !slices.Contains(r.Uses, req.Use) {
			continue
		}
		if !req.Use.sent() {
			return "", true
		}
		p, hit := "", false
		if slices.Contains(r.Hosts, "*") {
			hit = true
		} else {
			p, hit = Match(r.Hosts, req.Host, req.Port, req.Path)
		}
		if hit && (!ok || len(p) > len(prefix)) {
			prefix, ok = p, true
		}
	}
	return prefix, ok
}

// matchesAny reports whether name matches one of the globs. A glob that does not parse matches nothing.
func matchesAny(globs []string, name string) bool {
	return slices.ContainsFunc(globs, func(g string) bool {
		m, err := path.Match(g, name)
		return err == nil && m
	})
}

// Ref names one secret: the Station's store, the key in it and, for a store that keeps several values under a key, the field. It is
// the platform's own form of a reference (kernel/keys.SecretRef), here under a name the rest of the Station may use.
type Ref = keys.SecretRef

// Request asks the layer for one secret. Hosts is the list the platform holds for the entry (V1-4 hands it over): the destinations
// the credential may go to. For a use that is sent, Host and Port (lower case) and Path ("/a/b", or "" for none) are the address.
type Request struct {
	Ref   Ref
	Use   Use
	Host  string
	Port  string
	Path  string
	Hosts []string
}

// Grant is a secret and where it is scoped: the path prefix of the narrowest list entry that allowed the address, "" for the whole
// host. The value is for local use and must be given to the masker before anything is run.
type Grant struct {
	Value string
	Scope string
}

// Layer is the Station's one way to read a secret: it checks a request against the stores, the ceiling and the credential's list
// before it asks any reader, and then reads the value through a Resolver.
type Layer struct {
	resolver *Resolver
	ceiling  Ceiling
}

// NewLayer makes a layer over the named readers and a ceiling.
func NewLayer(stores map[string]Reader, ceiling Ceiling) *Layer {
	return &Layer{resolver: New(stores), ceiling: ceiling}
}

// Resolve checks the request and reads the secret. Every refusal comes before any reader runs, so a refused request reads nothing and
// the answer says nothing about whether the secret exists. A credential that is sent must be allowed by the ceiling and by the
// request's own list; the scope is the narrower of the two.
func (l *Layer) Resolve(ctx context.Context, req Request) (Grant, error) {
	if err := ctx.Err(); err != nil {
		return Grant{}, err
	}
	if req.Ref.Store == "" || req.Ref.Key == "" {
		return Grant{}, ErrInvalidReference
	}
	if !req.Use.valid() {
		return Grant{}, ErrInvalidUse
	}
	if req.Use.sent() && (req.Host == "" || req.Port == "") {
		return Grant{}, ErrNoDestination
	}
	if l.resolver.stores[req.Ref.Store] == nil {
		return Grant{}, ErrUnknownStore
	}
	scope, ok := l.ceiling.allows(req)
	if !ok {
		return Grant{}, ErrNotAllowed
	}
	if req.Use.sent() {
		own, found := Match(req.Hosts, req.Host, req.Port, req.Path)
		if !found {
			return Grant{}, ErrDestination
		}
		if len(own) > len(scope) {
			scope = own
		}
	}
	value, err := l.resolver.Resolve(ctx, req.Ref)
	if err != nil {
		return Grant{}, err
	}
	return Grant{Value: value, Scope: scope}, nil
}
