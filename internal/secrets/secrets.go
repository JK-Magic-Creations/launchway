// Package secrets looks up secret values on a runner.
//
// The server never sees a secret value. Pipelines hold references
// (pipeline.SecretRef); the runner resolves them through the stores
// configured on it, just before a step runs, and masks the values in the
// step's output.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// Store reads secret values. Errors are *NotFoundError or *UnavailableError,
// and never contain a value.
type Store interface {
	Get(ctx context.Context, key, field string) (string, error)
}

// NotFoundError means the secret does not exist or may not be read. The
// step fails.
type NotFoundError struct{ Reason string }

func (e *NotFoundError) Error() string { return e.Reason }

// UnavailableError means the store could not answer: it is unreachable,
// sealed or failing. Trying again later may work, so the step is run again.
type UnavailableError struct{ Reason string }

func (e *UnavailableError) Error() string { return e.Reason }

func notFound(format string, a ...any) error {
	return &NotFoundError{Reason: fmt.Sprintf(format, a...)}
}

func unavailable(format string, a ...any) error {
	return &UnavailableError{Reason: fmt.Sprintf(format, a...)}
}

// IsUnavailable reports whether err means the store could not answer.
func IsUnavailable(err error) bool {
	var u *UnavailableError
	return errors.As(err, &u)
}

// Resolver holds the stores configured on a runner and who may read them.
type Resolver struct {
	stores map[string]entry
}

type entry struct {
	store    Store
	projects []string // glob patterns; empty allows every project
	keys     []string // glob patterns; empty allows every key
	// branches and events limit a store to runs of certain branches and events. When either is set, a
	// lookup needs both the run's branch and its event, and each set list must match (see Origin).
	branches []string // glob patterns; empty: no limit on the branch
	events   []string // exact event names; empty: no limit on the event
}

// Origin is what started the run a lookup is for: the branch and the event, as the server set them
// (LAUNCHWAY_BRANCH and LAUNCHWAY_EVENT in the job). A lookup with none, for a store that is limited by
// branch or event, is refused: the store is only for runs that can say where they come from.
type Origin struct {
	Branch string
	Event  string
}

// NewResolver returns a resolver with only the default store, env, which
// reads the runner's own environment variables.
func NewResolver() *Resolver {
	return &Resolver{stores: map[string]entry{}}
}

// AddLocalEnv adds an env store called "env" unless one is defined. It is
// for running a pipeline on your own machine, where the environment is
// yours. A server or shared runner must not do this: it would let any
// pipeline read any variable in the runner's environment.
func (r *Resolver) AddLocalEnv() *Resolver {
	if _, ok := r.stores["env"]; !ok {
		r.Add("env", Env{}, nil, nil)
	}
	return r
}

// Add makes s available under name, replacing any store of that name. Only
// jobs whose project matches one of projects, asking for a key that matches
// one of keys, may read it; an empty list allows everything. Patterns are
// path.Match globs, so * does not match a slash.
func (r *Resolver) Add(name string, s Store, projects, keys []string) {
	r.stores[name] = entry{store: s, projects: projects, keys: keys}
}

// AddLimited is Add for a store that is also limited by the branch and the event of the run: a lookup is
// allowed only when the run's Origin has a branch matching one of branches (path.Match globs) and an event
// that is one of events, for each list that is set, and both values are present whenever either list is set.
func (r *Resolver) AddLimited(name string, s Store, projects, keys, branches, events []string) {
	r.stores[name] = entry{store: s, projects: projects, keys: keys, branches: branches, events: events}
}

// Limited says whether the store is limited by branch or event (and so is read only by one kind of run).
// A store this resolver does not have is not limited.
func (r *Resolver) Limited(name string) bool {
	e, ok := r.stores[name]
	return ok && (len(e.branches) > 0 || len(e.events) > 0)
}

// Lookup returns the value a reference points to, for a job of the given
// project. The store's allow-lists are checked before the store is asked.
//
// A caller that has no run behind it (a notification, a model key, a mail account) has no origin, so a store
// limited by branch or event refuses it; use LookupFrom for a step of a run.
func (r *Resolver) Lookup(ctx context.Context, project string, ref pipeline.SecretRef) (string, error) {
	return r.LookupFrom(ctx, project, Origin{}, ref)
}

// LookupFrom is Lookup for a step of a run that came from the given origin. Nothing about a refused lookup is
// kept: every call decides again from its own arguments, and a value is never held by the resolver.
func (r *Resolver) LookupFrom(ctx context.Context, project string, o Origin, ref pipeline.SecretRef) (string, error) {
	e, ok := r.stores[ref.Store]
	if !ok {
		return "", notFound("this runner has no secret store called %q", ref.Store)
	}
	if !matchAny(e.projects, project) {
		return "", notFound("store %q does not allow project %q (projects: %s)", ref.Store, project, strings.Join(e.projects, ", "))
	}
	if !matchAny(e.keys, ref.Key) {
		return "", notFound("store %q does not allow key %q (keys: %s)", ref.Store, ref.Key, strings.Join(e.keys, ", "))
	}
	if err := e.allowsOrigin(ref.Store, o); err != nil {
		return "", err
	}
	return e.store.Get(ctx, ref.Key, ref.Field)
}

// allowsOrigin checks the branch and event limits. It fails closed: a limited store needs both values.
func (e entry) allowsOrigin(name string, o Origin) error {
	if len(e.branches) == 0 && len(e.events) == 0 {
		return nil
	}
	if o.Branch == "" || o.Event == "" {
		return notFound("store %q is limited by branch and event, and this run has no branch or no event (for example a pull request, a tag or a draft)", name)
	}
	if !matchAny(e.branches, o.Branch) {
		return notFound("store %q does not allow branch %q (branches: %s)", name, o.Branch, strings.Join(e.branches, ", "))
	}
	if len(e.events) > 0 && !slices.Contains(e.events, o.Event) {
		return notFound("store %q does not allow event %q (events: %s)", name, o.Event, strings.Join(e.events, ", "))
	}
	return nil
}

func matchAny(patterns []string, value string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, p := range patterns {
		if ok, _ := path.Match(p, value); ok {
			return true
		}
	}
	return false
}
