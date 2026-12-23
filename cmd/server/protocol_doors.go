package main

import (
	"fmt"
	"log/slog"
	"net/netip"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// protocolDeps are the parts every module's protocol door is made from: the same credential check, limits, Organization resolution, recorder and
// units as the Git door, for a module that serves a raw protocol of its own.
type protocolDeps struct {
	cell    *admin.Cell
	authn   api.TransportAuthenticator
	authz   api.Authorizer
	rec     entry.Recorder
	units   *work.Checker
	clock   clock.Clock
	log     *slog.Logger
	trusted [][]netip.Prefix
	limiter api.RateLimiter
}

// protocolMounts makes the door of each protocol a started module declared, to be served at its prefix by the API server (api.Config.Protocols).
// A module that declared none adds none, and a prefix that overlaps another is refused by the server.
func protocolMounts(started *module.Started, d protocolDeps) ([]api.ProtocolMount, error) {
	network, err := forwarded.New(d.trusted)
	if err != nil {
		return nil, fmt.Errorf("the protocol doors: %w", err)
	}
	var mounts []api.ProtocolMount
	for _, door := range started.Protocols() {
		handler, derr := api.NewProtocol(api.ProtocolConfig{
			Module: door.Module, ProtocolDecl: door.Decl, Organizations: api.CellOrganizations(d.cell), Authenticator: d.authn, Authorizer: d.authz,
			Limiter: d.limiter, TrustedProxies: network, Recorder: d.rec, Logger: d.log.With(slog.String("module", door.Module)), Units: d.units, Clock: d.clock,
			Reserved: admin.CannotBeSlug,
		})
		if derr != nil {
			return nil, fmt.Errorf("the protocol door of module %s: %w", door.Module, derr)
		}
		mounts = append(mounts, api.ProtocolMount{Prefix: door.Decl.Prefix, Handler: handler})
	}
	return mounts, nil
}

// bindDoors gives the modules the Authorizer the server's door uses, and makes the protocol doors the modules declared.
func bindDoors(p *parts, w wiring, a serveArgs, clk clock.Clock, log *slog.Logger) (api.Authenticator, api.Authorizer, []api.ProtocolMount, error) {
	authn, authz := w.hooks(p.access)
	if err := p.authz.Set(authz); err != nil { // the modules ask what the door would answer
		return nil, nil, nil, err
	}
	doors, err := protocolMounts(p.started, protocolDeps{cell: p.cell, authn: p.access, authz: authz, rec: p.rec, units: p.units, clock: clk, log: log, trusted: a.trusted,
		limiter: api.NewTokenBucket(clk, api.DefaultBuckets())})
	return authn, authz, doors, err
}
