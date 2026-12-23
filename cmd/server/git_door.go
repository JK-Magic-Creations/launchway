package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// gitDoorFactory joins the started module's declaration to the role's raw handler. The transport's one credential is an API token,
// sent as a Bearer credential or as the password of a Basic one, which the identity part checks; every token has a limit of its own
// on this transport. A receive is decided for each request by the Authorizer (git.push), which only a caller holding the right passes.
func gitDoorFactory(p *parts, authz api.Authorizer, clk clock.Clock, log *slog.Logger, prefixes []string, trusted [][]netip.Prefix, marks forwarded.Marks, deciding int) func(*role.Server) (http.Handler, error) {
	parts := gitDoorParts{started: p.started, cell: p.cell, rec: p.rec, units: p.units, log: log, prefixes: prefixes}
	limiter := api.NewTokenBucket(clk, api.DefaultBuckets())
	return func(srv *role.Server) (http.Handler, error) {
		network, err := forwarded.New(trusted)
		if err != nil {
			return nil, err
		}
		return tuneGitDoor(parts, p.access, authz, clk, srv, func(c *api.TransportConfig) {
			c.Limiter, c.TrustedProxies, c.MaxDeciding = limiter, network.With(marks), deciding
		})
	}
}

// bindBrowser gives the Git module the server that reads repositories (the role's Server) before the door is made, so the module's read
// operations have something to ask once the transport is up.
func bindBrowser(disk *gitmodule.DiskLink, next func(*role.Server) (http.Handler, error)) func(*role.Server) (http.Handler, error) {
	return func(srv *role.Server) (http.Handler, error) {
		if disk != nil {
			if err := disk.SetBrowser(srv); err != nil {
				return nil, err
			}
		}
		return next(srv)
	}
}

type gitDoorParts struct {
	started *module.Started
	cell    *admin.Cell
	rec     entry.Recorder
	units   *work.Checker
	log     *slog.Logger
	// prefixes are the address prefixes the door accepts besides nothing: empty means the bare form only.
	prefixes []string
}

func makeGitDoor(p gitDoorParts, authn api.TransportAuthenticator, authz api.Authorizer, clk clock.Clock, srv *role.Server) (http.Handler, error) {
	return tuneGitDoor(p, authn, authz, clk, srv, nil)
}

func tuneGitDoor(p gitDoorParts, authn api.TransportAuthenticator, authz api.Authorizer, clk clock.Clock, srv *role.Server,
	tune func(*api.TransportConfig),
) (http.Handler, error) {
	path, routes, validate, decide, record, ok := p.started.Transport(gitmodule.Name)
	if !ok {
		return nil, errors.New("server: the Git module declared no transport")
	}
	cfg := api.TransportConfig{
		Module: gitmodule.Name, Path: path, Routes: routes, ValidateName: validate, Decide: decide, Record: record, Judge: p.started.TransportJudge(gitmodule.Name), Backend: roleTransport{srv: srv},
		Organizations: api.CellOrganizations(p.cell), Authenticator: authn, Authorizer: authz, Permissions: map[string][]string{api.TransportFetch: {"git.read"}, api.TransportReceive: {"git.push", "git.read"}}, Recorder: p.rec, Logger: p.log, Units: p.units, Clock: clk,
		// A receive is decided for each request by the Authorizer (git.push) whenever there is an authenticator to know who asks: a
		// door with none has only anonymous callers, and none of them may push.
		PushEnabled: authn != nil,
		Prefixes:    p.prefixes, Reserved: admin.CannotBeSlug,
		// A push starts Flights of the pipelines linked to the repository, as far as the pusher could have started them (pipelines.run).
		RecordPermissions: []string{"pipelines.run"},
	}
	if tune != nil {
		tune(&cfg)
	}
	return api.NewTransport(cfg)
}

type roleTransport struct{ srv *role.Server }

type transportCallKey struct{}

// ServeTransport replaces the public names with the decided ids only after the door's unit has committed. The original escaped
// path was checked by both wrappers before this rewrite; RawPath is cleared so it cannot carry the old spelling downstream.
func (t roleTransport) ServeTransport(w http.ResponseWriter, r *http.Request, call api.TransportCall) {
	inner := r.Clone(context.WithValue(r.Context(), transportCallKey{}, call))
	inner.URL.Path = "/" + call.Organization.String() + "/" + call.Repository.String() + ".git/" + call.Tail
	inner.URL.RawPath = ""
	t.srv.ServeHTTP(w, inner)
}

// gitAuthorizer reads only the door's completed decision. It never reads a repository mark, a session cookie or a permission.
type gitAuthorizer struct{}

func (gitAuthorizer) Authorize(ctx context.Context, a role.Access) (role.Decision, error) {
	call, ok := ctx.Value(transportCallKey{}).(api.TransportCall)
	if !ok {
		return role.Decision{}, errors.New("server: the transport request has no door decision")
	}
	provisionalOrg, provisionalRepo := call.Organization, call.Repository
	if call.Resolve != nil {
		call = call.Resolve(ctx)
	}
	operation := api.TransportFetch
	if a.Operation == role.Write {
		operation = api.TransportReceive
	}
	if operation != call.Operation || a.Organization != provisionalOrg || a.Repository != provisionalRepo {
		return role.Decision{}, errors.New("server: the transport route and door decision disagree")
	}
	var limited api.RateLimited
	if errors.As(call.Err, &limited) {
		return role.Decision{}, role.RateLimited{RetryAfter: limited.RetryAfter}
	}
	if errors.Is(call.Err, api.ErrUnauthenticated) {
		return role.Decision{}, role.CredentialRefused{}
	}
	if call.Err != nil {
		return role.Decision{}, call.Err
	}
	if !call.Allowed {
		if call.Denied {
			return role.Decision{Verdict: role.Deny, Caller: call.Caller}, nil
		}
		return role.Decision{Verdict: role.NotFound, Caller: call.Caller}, nil
	}
	decision := role.Decision{Verdict: role.Allow, Organization: call.Organization, Repository: call.Repository, Caller: call.Caller,
		StartBy: call.StartBy, RepositoryVersion: call.RepositoryVersion, Still: stillOf(call.Still)}
	if call.Operation == api.TransportReceive {
		notifier := transportNotifier{call: call}
		if key, isSSH := ctx.Value(sshKeyContext{}).(string); isSSH {
			notifier.via = &api.TransportVia{Way: "ssh", Credential: key}
		}
		decision.Notify = notifier
		decision.Judge = judgeOf(call.Judge)
	}
	return decision, nil
}

// stillOf is the door's question whether a caller may still go on, as the role asks it.
func stillOf(still func(context.Context) error) func(context.Context) error {
	if still == nil {
		return nil
	}
	return func(ctx context.Context) error {
		err := still(ctx)
		var refused *api.RefusedPush
		if errors.As(err, &refused) {
			return fmt.Errorf("%w: %w", role.ErrAccessEnded, &role.Refusal{Message: refused.Message})
		}
		if errors.Is(err, api.ErrDenied) {
			return role.ErrAccessEnded
		}
		return err
	}
}

type transportNotifier struct {
	call api.TransportCall
	// via is how the caller came in, when it was not the smart HTTP protocol; the record of the push names it.
	via *api.TransportVia
}

func (n transportNotifier) PushReceived(ctx context.Context, result role.PushResult) error {
	if len(result.Updates) == 0 {
		return nil
	}
	if n.call.Record == nil {
		return errors.New("server: an allowed receive has no push recorder")
	}
	if result.RepositoryVersion != n.call.RepositoryVersion {
		return errors.New("server: the push notice and door decision have different repository versions")
	}
	updates := make(map[string]api.RefUpdate, len(result.Updates))
	for _, update := range result.Updates {
		moved := api.RefUpdate{Old: update.Old, New: update.New}
		if changed, ok := result.Changed[update.Ref]; ok && changed.Known {
			moved.Changed, moved.ChangedKnown = changed.Paths, true
		}
		updates[update.Ref] = moved
	}
	if n.via != nil {
		ctx = api.WithTransportVia(ctx, *n.via)
	}
	return n.call.Record(ctx, updates)
}

// judgeOf is the door's judgement of a push as the role asks it: the refs the push asks to move go to the module's judge, a refusal of it
// is the role's refusal with the same words, and the plan it makes is the role's. A door with no judge gives the role none.
func judgeOf(judge func(context.Context, []api.RefChange) (api.RefPlan, error)) role.Judge {
	if judge == nil {
		return nil
	}
	return func(ctx context.Context, p role.Push) (role.Plan, error) {
		changes := make([]api.RefChange, 0, len(p.Updates))
		for _, u := range p.Updates {
			changes = append(changes, api.RefChange{Ref: u.Ref, Old: u.Old, New: u.New})
		}
		plan, err := judge(ctx, changes)
		var refused *api.RefusedPush
		if errors.As(err, &refused) {
			return role.Plan{}, &role.Refusal{Message: refused.Message}
		}
		return role.Plan{DenyNonFastForward: plan.DenyNonFastForward}, err
	}
}
