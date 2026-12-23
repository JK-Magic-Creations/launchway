// Package stationsfix makes a pool and a joined Station of an Organization for the tests of a module's work for Stations, through the
// access part's own exported methods: CreatePool, IssueJoinCode and Join, which a Station makes with its key and a proof it signs. It
// queues and claims an item through the queue the same way the server does. It copies no table of the identity part; the Station's
// token reference is the one the identity part gives its first key version. It is a test helper: no product imports it.
package stationsfix

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Station is a joined Station: its id, its key, its pool, and the token reference of its first key version (the text the unit's
// actor carries).
type Station struct {
	ID       uuid.UUID
	Key      ed25519.PrivateKey
	Pool     uuid.UUID
	TokenRef string
}

// Fixture is the identity part of a cell and the queue of one server, for one Organization of the cell.
type Fixture struct {
	t     testing.TB
	scope tenancy.Scope
	clk   *clock.Fake
	// Queue is the queue of station items; its units are what a module's work uses (Queue.Units with access.HoldStation).
	Queue *stations.Queue
	svc   *access.Service
}

// noRecord is the recorder of these fixtures: their own changes (the Stations, the items) are the tests' concern, not the ledger's.
type noRecord struct{}

func (noRecord) Record(context.Context, tenancy.Tx, tenancy.Scope, entry.Entry) error { return nil }

// New makes the identity part and the queue over the cell, for the Organization of scope. keys is the key service the Organization
// was provisioned with; kinds are the kinds of item the module declares (the queue's ModuleKinds).
func New(t testing.TB, cell *wall.Cell, keys *crypt.Service, scope tenancy.Scope, kinds map[string]string) *Fixture {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	q, err := stations.New(stations.Config{Clock: clk, Recorder: noRecord{}, ModuleKinds: kinds, Keys: keys})
	must(t, err)
	svc, err := access.New(access.Config{
		Door: directory.New(cell), Keys: keys, Origin: "https://launchway.test", Cell: "test", Clock: clk, Pacer: wait.Real(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Recorder: noRecord{}, Organizations: api.CellOrganizations(cell), Queue: q, Waiters: stations.NewWaiters(stations.WaitLimits{}),
	})
	must(t, err)
	return &Fixture{t: t, scope: scope, clk: clk, Queue: q, svc: svc}
}

// Provision makes a pool of the Organization and joins a new Station to it with a join code of one use, through the identity part.
func (f *Fixture) Provision(t testing.TB) (uuid.UUID, Station) {
	t.Helper()
	ctx := t.Context()
	var pool access.Pool
	var code access.JoinCode
	must(t, wall.InOrg(ctx, f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		if pool, err = f.svc.CreatePool(ctx, tx, f.scope, "builders"); err != nil {
			return err
		}
		code, err = f.svc.IssueJoinCode(ctx, tx, f.scope, pool.ID, nil, 1, 0)
		return err
	}))
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	joined, err := f.svc.Join(ctx, "203.0.113.7", code.Code, base64.RawURLEncoding.EncodeToString(pub), proof("join", code.Code, pub, key))
	must(t, err)
	if joined.Pool != pool.ID || joined.Organization != f.scope.Organization().ID() {
		t.Fatalf("the Station joined %+v, want pool %v", joined, pool.ID)
	}
	return pool.ID, Station{ID: joined.Station, Key: key, Pool: pool.ID, TokenRef: uuid.NewSHA1(joined.Station, []byte("1")).String()}
}

// JoinPool joins one more Station to a pool that exists, with a join code of one use that gives it the labels.
func (f *Fixture) JoinPool(t testing.TB, pool uuid.UUID, labels ...string) Station {
	t.Helper()
	ctx := t.Context()
	var code access.JoinCode
	must(t, wall.InOrg(ctx, f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		code, err = f.svc.IssueJoinCode(ctx, tx, f.scope, pool, labels, 1, 0)
		return err
	}))
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	must(t, err)
	joined, err := f.svc.Join(ctx, "203.0.113.8", code.Code, base64.RawURLEncoding.EncodeToString(pub), proof("join", code.Code, pub, key))
	must(t, err)
	return Station{ID: joined.Station, Key: key, Pool: pool, TokenRef: uuid.NewSHA1(joined.Station, []byte("1")).String()}
}

// NewPool makes another pool of the Organization with the name given.
func (f *Fixture) NewPool(t testing.TB, name string) uuid.UUID {
	t.Helper()
	var pool access.Pool
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		pool, err = f.svc.CreatePool(ctx, tx, f.scope, name)
		return err
	}))
	return pool.ID
}

// PoolServes is what a pool is to serve, for the tests of a module, which does not import the identity part.
type PoolServes = access.PoolServes

// PoolPipeline is one pipeline a pool serves, as it read when it was listed.
type PoolPipeline = access.PoolPipeline

// Serves says whose work a pool takes and what may have started it, as a member who manages Stations does.
func (f *Fixture) Serves(t testing.TB, pool uuid.UUID, serves PoolServes) {
	t.Helper()
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.svc.SetPoolServes(ctx, tx, f.scope, pool, serves)
		return err
	}))
}

// TryClaim claims at most one item as the Station and says whether there was one.
func (f *Fixture) TryClaim(t testing.TB, st Station) (item uuid.UUID, fence int64, got bool) {
	t.Helper()
	var claims []stations.Claim
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		claims, err = f.Queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.ID}, 1)
		return err
	}))
	if len(claims) == 0 {
		return uuid.Nil, 0, false
	}
	return claims[0].Item, claims[0].Fence, true
}

// Seen notes that the Station was here, as its requests do.
func (f *Fixture) Seen(t testing.TB, st Station) {
	t.Helper()
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return f.Queue.Seen(ctx, tx, f.scope, st.ID)
	}))
}

// Release hands an item the Station holds back to the queue, as the Station's release route does.
func (f *Fixture) Release(t testing.TB, st Station, item uuid.UUID, fence int64) {
	t.Helper()
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return f.Queue.Release(ctx, tx, f.scope, st.ID, item, fence)
	}))
}

// TryRelease is Release that answers the queue's error instead of failing the test.
func (f *Fixture) TryRelease(t testing.TB, st Station, item uuid.UUID, fence int64) error {
	t.Helper()
	return wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return f.Queue.Release(ctx, tx, f.scope, st.ID, item, fence)
	})
}

// ReleaseStation does to the items the Station holds what its revocation does, and answers how many it released or failed.
func (f *Fixture) ReleaseStation(t testing.TB, st Station) int64 {
	t.Helper()
	var n int64
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		n, err = f.Queue.ReleaseStation(ctx, tx, f.scope, st.ID)
		return err
	}))
	return n
}

// NothingQueued fails the test when the pool of the Station has an item for it.
func (f *Fixture) NothingQueued(t testing.TB, st Station) {
	t.Helper()
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := f.Queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.ID}, 1)
		if len(got) != 0 {
			t.Errorf("the Station was given %d items, want none", len(got))
		}
		return err
	}))
}

// Claim2 makes a claim as the Station and asks nothing of the result: the claim of a Station whose pool holds items with an ended lease
// fails those as lost, whether or not it gets one.
func (f *Fixture) Claim2(t testing.TB, st Station) {
	t.Helper()
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.Queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.ID}, 1)
		return err
	}))
}

// Renew extends the lease of an item the Station holds, and answers what the Station is told: the end of the lease, and whether to stop.
func (f *Fixture) Renew(t testing.TB, st Station, item uuid.UUID, fence int64) stations.Renewal {
	t.Helper()
	var out stations.Renewal
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = f.Queue.Renew(ctx, tx, f.scope, st.ID, item, fence)
		return err
	}))
	return out
}

// Drop says for the Station that it no longer works on the item under the fence, or with the nil id on anything it held, as its route does.
func (f *Fixture) Drop(t testing.TB, st Station, item uuid.UUID, fence int64) int64 {
	t.Helper()
	var n int64
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = f.Queue.Drop(ctx, tx, f.scope, st.ID, stations.Dropped{Item: item, Fence: fence})
		return err
	}))
	return n
}

// AdvanceTo moves the fixture's clock on to a time, which makes it the one of units on a clock of their own.
func (f *Fixture) AdvanceTo(at time.Time) { f.clk.Advance(at.Sub(f.clk.Now())) }

// Advance moves the fixture's clock on, which ends the leases that have run out.
func (f *Fixture) Advance(d time.Duration) { f.clk.Advance(d) }

// Claim queues an item of the kind and subject for the Station's pool, with the labels given, and claims it as the Station: the item and
// its fence. The Station's first claim of its pool must be that item, or the test fails.
func (f *Fixture) Claim(t testing.TB, st Station, kind string, subject uuid.UUID, labels []string) (uuid.UUID, int64) {
	t.Helper()
	var item uuid.UUID
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = f.Queue.Enqueue(ctx, tx, f.scope, stations.Item{Pool: st.Pool, Kind: kind, Subject: subject, Labels: labels}, func(func()) error { return nil })
		return err
	}))
	got, fence := f.ClaimQueued(t, st)
	if got != item {
		t.Fatalf("the Station claimed %v, want the item %v", got, item)
	}
	return got, fence
}

// ClaimQueued claims the oldest item the Station's pool holds that it may claim: an item a module queued through its units, for
// instance. It returns the item and its fence.
func (f *Fixture) ClaimQueued(t testing.TB, st Station) (uuid.UUID, int64) {
	t.Helper()
	var got []stations.Claim
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		got, err = f.Queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.ID}, 1)
		return err
	}))
	if len(got) != 1 {
		t.Fatalf("the Station claimed %d items, want 1", len(got))
	}
	return got[0].Item, got[0].Fence
}

// Units is the queue as a module uses it, with the identity part's Station check (access.HoldStation).
func (f *Fixture) Units() *stations.Units { return f.Queue.Units(access.HoldStation) }

// must fails the test when err is not nil.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// proof is the Station's proof of a join: its signature over the kind, the digest of what it binds and its public key.
func proof(kind, bound string, pub ed25519.PublicKey, key ed25519.PrivateKey) string {
	sum := sha256.Sum256([]byte(bound))
	return base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte("launchway-station-"+kind+"\n"+base64.RawURLEncoding.EncodeToString(sum[:])+"\n"+base64.RawURLEncoding.EncodeToString(pub))))
}

// Installs says whether the steps a pool takes may install packages, as a member who manages Stations does.
func (f *Fixture) Installs(t testing.TB, pool uuid.UUID, allowed bool) {
	t.Helper()
	must(t, wall.InOrg(t.Context(), f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.svc.SetPoolInstalls(ctx, tx, f.scope, pool, allowed)
		return err
	}))
}
