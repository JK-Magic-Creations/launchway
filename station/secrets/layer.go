package secrets

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/pattern"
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
	// ErrBadLimit means a rule's limits by Repository, branch or event are not usable.
	ErrBadLimit Refusal = "secrets: a limit by branch or event needs events [push], branches and repositories; patterns must parse and not be empty"
	// ErrNotAllowed means the Station's ceiling does not allow the store, key, use and destination. It says nothing about whether the
	// secret exists.
	ErrNotAllowed Refusal = "secrets: this Station's ceiling does not allow that"
	// ErrDestination means the credential's list does not hold the address it is to be sent to.
	ErrDestination Refusal = "secrets: the credential may not be sent to that host, port and path"
)

// Rule is one line of a ceiling: the stores and keys (globs where * stops at a slash) a Station will read, for which uses, and for a
// use that is sent somewhere, the destinations it may go to. A destination entry is host, host:port or either with a path prefix,
// and "*" means anywhere.
//
// A rule may also limit who reads: Repositories, Branches and Events. A rule with Repositories applies only to a request whose
// Repository matches one of the globs. A rule with Branches or Events is for one kind of run only: its Events must be exactly
// EventPush, and it must name Branches and Repositories, since every other event can run code or take inputs that were never on the
// branch while the branch still names it. A request with no Repository, branch or event never matches a rule that limits by it: the
// limit fails closed.
type Rule struct {
	Stores, Keys []string
	Uses         []Use
	Hosts        []string
	Repositories []string
	Branches     []string
	Events       []string
}

// EventPush is the one event a rule limited by branch may name: a push of commits to a branch that is already reviewed.
const EventPush = "push"

// Ceiling is what a Station will ever read, whatever the platform says. A request must be allowed by some rule. A Ceiling is made by
// NewCeiling and is not changed after. The zero Ceiling allows nothing.
type Ceiling struct {
	rules []Rule
}

// NewCeiling checks the rules and makes a ceiling. A rule needs a store glob, a key glob and a use; a rule for git or registry needs
// destinations, each "*" or an entry that parses.
func NewCeiling(rules []Rule) (Ceiling, error) {
	for _, r := range rules {
		if !ruleHolds(r) {
			return Ceiling{}, ErrBadRule
		}
		if !limitsHold(r) {
			return Ceiling{}, ErrBadLimit
		}
	}
	return Ceiling{rules: slices.Clone(rules)}, nil
}

// ruleHolds checks the stores, keys, uses and destinations of a rule.
func ruleHolds(r Rule) bool {
	if len(r.Stores) == 0 || len(r.Keys) == 0 || len(r.Uses) == 0 {
		return false
	}
	for _, g := range slices.Concat(r.Stores, r.Keys) {
		if err := pattern.CheckScope(g); err != nil {
			return false
		}
	}
	sent := false
	for _, u := range r.Uses {
		if !u.valid() {
			return false
		}
		sent = sent || u.sent()
	}
	if sent && len(r.Hosts) == 0 {
		return false
	}
	for _, h := range r.Hosts {
		if _, ok := ParseEntry(h); h != "*" && !ok {
			return false
		}
	}
	return true
}

// limitsHold checks the limits of a rule by Repository, branch and event.
func limitsHold(r Rule) bool {
	for _, g := range slices.Concat(r.Repositories, r.Branches) {
		if g == "" {
			return false
		}
		if err := pattern.CheckScope(g); err != nil {
			return false
		}
	}
	if len(r.Branches) == 0 && len(r.Events) == 0 {
		return true
	}
	return len(r.Events) > 0 && !slices.ContainsFunc(r.Events, func(e string) bool { return e != EventPush }) && len(r.Branches) > 0 && len(r.Repositories) > 0
}

// limitedBy says whether the request is of a kind the rule's limits allow. A limit the request cannot answer (no Repository, no
// branch, no event) is not met.
func limitedBy(r Rule, req Request) bool {
	if len(r.Repositories) > 0 && !matchesAny(r.Repositories, req.Repository) {
		return false
	}
	if len(r.Branches) == 0 && len(r.Events) == 0 {
		return true
	}
	return req.Branch != "" && !strings.HasPrefix(req.Branch, "refs/") && req.Event != "" && matchesAny(r.Branches, req.Branch) && slices.Contains(r.Events, req.Event)
}

// allows reports whether some rule allows the request and returns the longest path prefix the rules that do limit the destination to.
func (c Ceiling) allows(req Request) (prefix string, ok bool) {
	for _, r := range c.rules {
		if !matchesAny(r.Stores, req.Ref.Store) || !matchesAny(r.Keys, req.Ref.Key) || !slices.Contains(r.Uses, req.Use) || !limitedBy(r, req) {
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
		return pattern.Scope(g, name)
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
	// Repository, Branch and Event say which run asks (Branch is the bare name, main, never refs/heads/main, and a name that starts with refs/ matches no limited rule): the rules that limit by them look here. A caller with no run behind it (the
	// Station's own start-up) leaves them empty and so is refused by every limited rule.
	Repository string
	Branch     string
	Event      string
}

// Grant is a secret and where it is scoped: the path prefix of the narrowest list entry that allowed the address, "" for the whole
// host. The value is for local use and must be given to the masker before anything is run.
type Grant struct {
	Value string
	Scope string
	// User is set for a credential that is made for the address (a codecommit store): the value is its password.
	User string
	// Files are what a store that makes them for one step gives in place of a value, by name, and Masks the values among them that a
	// log must not show.
	Files map[string]string
	Masks []string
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

// UsesCloudIdentity says a store of the layer makes credentials from the role the Station runs as.
func (l *Layer) UsesCloudIdentity() bool {
	for _, r := range l.resolver.stores {
		switch r.(type) {
		case gitSigner, filesMaker:
			return true
		}
	}
	return false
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
	// The ceiling comes before the check that the store exists, so a caller whose request the ceiling refuses learns nothing about
	// which stores this Station has.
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
	return l.obtain(ctx, req, scope)
}

// obtain is the reading itself, of a request every check has allowed: a stored value, or what a store makes for it.
func (l *Layer) obtain(ctx context.Context, req Request, scope string) (Grant, error) {
	if l.resolver.stores[req.Ref.Store] == nil {
		return Grant{}, ErrUnknownStore
	}
	if signer, ok := l.resolver.stores[req.Ref.Store].(gitSigner); ok {
		return l.sign(ctx, signer, req, scope)
	}
	if maker, ok := l.resolver.stores[req.Ref.Store].(filesMaker); ok {
		return l.files(ctx, maker, req, scope)
	}
	value, err := l.resolver.Resolve(ctx, req.Ref)
	if err != nil {
		return Grant{}, err
	}
	return Grant{Value: value, Scope: scope}, nil
}

// files asks a store for a step's files, under the same time limit and with the same classes of failure as a read.
func (*Layer) files(ctx context.Context, maker filesMaker, req Request, scope string) (Grant, error) {
	within, cancel := context.WithTimeout(ctx, ecrTimeout)
	defer cancel()
	files, masks, err := maker.makeFiles(within, req)
	if fault := madeFault(ctx, err); fault != nil {
		return Grant{}, fault
	}
	return Grant{Files: files, Masks: masks, Scope: scope}, nil
}

// madeFault is the class of a failure to make a credential, with nothing of the store's text.
func madeFault(ctx context.Context, err error) error {
	var refused Refusal
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.As(err, &refused):
		return refused
	case errors.Is(err, ErrReaderUnavailable):
		return ErrUnavailable
	case err != nil:
		return ErrRead
	}
	return nil
}

// sign asks a store for a credential made for the address, under the same time limit and with the same classes of failure as a read.
func (l *Layer) sign(ctx context.Context, signer gitSigner, req Request, scope string) (Grant, error) {
	within, cancel := context.WithTimeout(ctx, l.resolver.timeout)
	defer cancel()
	user, password, err := signer.signGit(within, req)
	if fault := madeFault(ctx, err); fault != nil {
		return Grant{}, fault
	}
	return Grant{Value: password, User: user, Scope: scope}, nil
}
