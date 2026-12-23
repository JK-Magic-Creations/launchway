package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/orgs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// loadKeys reads the keyring and builds the key service on it: the keyring wraps the keys of the Organizations and of the
// directory (the operators' secrets) under the key -key-ref.
func loadKeys(log *slog.Logger, clk clock.Clock, a serveArgs) (*crypt.Keyring, *crypt.Service, error) {
	ring, err := crypt.LoadKeyring(a.keyringFile)
	if err != nil {
		return nil, nil, fmt.Errorf("the keyring: %w", err)
	}
	keys, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Directory: keystore.NewDirectory(), Refs: crypt.FixedRef(crypt.KeyRef(a.keyRef)), Clock: clk, Logger: log})
	if err != nil {
		return nil, nil, fmt.Errorf("the key service: %w", err)
	}
	return ring, keys, nil
}

// keyService is the key service alone, for the host's code commands.
func keyService(log *slog.Logger, clk clock.Clock, a serveArgs) (*crypt.Service, error) {
	_, keys, err := loadKeys(log, clk, a)
	return keys, err
}

// identityParts are what the identity part needs of the server to serve members: the ledger, the Organizations by slug and the
// contract's catalogue of permissions. The host's commands give none: they serve no request.
type identityParts struct {
	rec         access.Recorder
	orgs        access.Organizations
	permissions []contract.Permission
	// queue and waiters are the queue of station items and where a claim waits; the host's commands serve no Station and give none.
	queue   *stations.Queue
	waiters *stations.Waiters
	objects *stations.Objects
	jobs    access.SweepSubscriber
	// roleEntries is -role-entries-enabled.
	roleEntries bool
	// repositories tells which repositories the Git part holds, for the deploy keys; the commands of the host give none.
	repositories access.RepositoryDirectory
	// providerOptions are wiring.providerOptions.
	providerOptions []httpclient.Option
	// memoryOff is wiring.memoryOff.
	memoryOff bool
	// stationLimits is wiring.stationLimits.
	stationLimits access.StationLimits
}

// identity is the identity part of the cell: the operators and the people, their passkeys and sessions, and the members.
func identity(log *slog.Logger, clk clock.Clock, a serveArgs, cell *admin.Cell, keys *crypt.Service, pacer wait.Pacer, ip identityParts) (*access.Service, error) {
	svc, err := access.New(access.Config{
		Door: directory.New(cell), Keys: keys, Origin: a.origin, Cell: a.cell, Clock: clk, Pacer: pacer, Logger: log, ReadPlaces: a.readPlaces(),
		Recorder: ip.rec, Organizations: ip.orgs, OrganizationByID: cell.GetByID, Migrated: cell.Migrated, Permissions: ip.permissions, PrivateProviders: a.providers, ProviderOptions: ip.providerOptions, NoticeKinds: orgs.NoticeKinds(), Queue: ip.queue, Objects: ip.objects, Waiters: ip.waiters, Jobs: ip.jobs, RoleEntries: ip.roleEntries, Repositories: ip.repositories, MemoryOff: ip.memoryOff, Stations: ip.stationLimits,
	})
	if err != nil {
		return nil, fmt.Errorf("the identity part (is -public-origin https://host?): %w", err)
	}
	return svc, nil
}

// startIdentity builds the identity part and makes the directory's key if there is none: a key service that cannot be reached
// stops the start.
func startIdentity(ctx context.Context, log *slog.Logger, clk clock.Clock, a serveArgs, cell *admin.Cell, keys *crypt.Service, ip identityParts) (*access.Service, error) {
	ids, err := identity(log, clk, a, cell, keys, wait.Real(), ip)
	if err != nil {
		return nil, err
	}
	if err = ids.Provision(ctx); err != nil {
		return nil, fmt.Errorf("the key of the operators' secrets: %w", err)
	}
	return ids, nil
}

// runIdentity starts the identity part's own loops on every server: one reads the feed of ended sessions each second; the other,
// beside it, delivers the notices each second and once a minute writes the use of tokens, counts the refused ceremonies and sweeps
// what has expired. Both end with life; stop waits for them.
func runIdentity(life context.Context, ids *access.Service) func(context.Context) error {
	task := spawn.Go(life, "access-feed", ids.Run)
	return func(grace context.Context) error {
		if err := task.Wait(grace); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	}
}

// operatorsLine is the line of -check about the operators: whether the first one is set up, and how to set it up if not.
func operatorsLine(ctx context.Context, ids *access.Service) (string, error) {
	has, err := ids.HasOperator(ctx)
	switch {
	case err != nil:
		return "FAILED operators", fmt.Errorf("operators: %w", err)
	case has:
		return "operators: set up", nil
	default:
		return "operators: none yet: run server setup-code on the host and register the first passkey", nil
	}
}

// noticesLine is the line of -check about the notices for the ledgers of Organizations not yet delivered: how many wait, how long
// the oldest has waited, and how many are parked. warn is true when one is parked or late; it is for the operator to look at, and
// does not fail the check, so a server that brings the fix can still start.
func noticesLine(ctx context.Context, ids *access.Service) (string, error) {
	b, err := ids.Notices(ctx)
	if err != nil {
		return "FAILED ledger notices", fmt.Errorf("ledger notices: %w", err)
	}
	return fmt.Sprintf("ledger notices: %d waiting, oldest %s, %d parked, warn %t", b.Waiting, b.Oldest, b.Parked, b.Late || b.Parked > 0), nil
}
