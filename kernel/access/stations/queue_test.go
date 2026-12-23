package stations_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

var wallStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// The queue's tables are behind the wall: the suite runs every query of the queue in the transaction of one Organization against
// the rows of the other, and none may see or change them. An item needs a pool and a Station needs a pool, which the identity
// part's queries write: the seed reaches them through the transaction the suite hands to New.
func TestTheWallSuitePassesTheStationItems(t *testing.T) {
	var seedTx tenancy.Tx
	seeded := map[uuid.UUID]uuid.UUID{} // the Station seeded for each Organization
	wall.Run(t, wall.Module[itemdb.Queries]{
		Name:   "kernel",
		Tables: []string{"station_items", "station_seen"},
		New: func(tx tenancy.Tx) *itemdb.Queries {
			seedTx = tx
			return itemdb.New(tx)
		},
		Calls: itemCalls(),
		Seed: func(ctx context.Context, q *itemdb.Queries, org uuid.UUID, tag string) error {
			pool, station := uuid.New(), uuid.New()
			sq := stationdb.New(seedTx)
			if err := sq.InsertPool(ctx, stationdb.InsertPoolParams{OrgID: org, ID: pool, Name: "pool-" + tag}); err != nil {
				return err
			}
			if err := sq.InsertStation(ctx, stationdb.InsertStationParams{
				OrgID: org, ID: station, PoolID: pool, JoinCodeID: uuid.New(), PublicKey: make([]byte, 32), Labels: []string{tag}, Now: wallStart,
			}); err != nil {
				return err
			}
			seeded[org] = station
			if err := q.TouchSeen(ctx, itemdb.TouchSeenParams{OrgID: org, ID: station, Now: wallStart, StaleBefore: wallStart}); err != nil {
				return err
			}
			return q.EnqueueItem(ctx, itemdb.EnqueueItemParams{
				OrgID: org, ID: uuid.New(), PoolID: pool, Topic: "topic-" + tag, Subject: uuid.New(), Labels: []string{tag}, Now: wallStart, MaxAttempts: 3,
			})
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *itemdb.EnqueueItemParams:
				p.Topic, p.Labels, p.MaxAttempts = "probe", []string{}, 3
			case *itemdb.FinishItemParams:
				p.Outcome = stations.OutcomeSucceeded
			case *itemdb.SweepFinishedParams:
				p.Before, p.Batch = ptr(wallStart.AddDate(1, 0, 0)), 100
			case *itemdb.ClaimItemsParams:
				p.Want = 10
			case *itemdb.TouchSeenParams:
				p.ID = seeded[p.OrgID]
			}
		},
	})
}

// The identity part's Station tables are behind the wall alike.
func TestTheWallSuitePassesTheStationsTables(t *testing.T) {
	pools := map[uuid.UUID]uuid.UUID{} // the pool seeded for each Organization
	wall.Run(t, wall.Module[stationdb.Queries]{
		Name:   "kernel",
		Tables: []string{"station_pools", "station_join_codes", "stations", "station_claim_assertions"},
		New:    func(tx tenancy.Tx) *stationdb.Queries { return stationdb.New(tx) },
		Calls:  stationCalls(),
		Seed: func(ctx context.Context, q *stationdb.Queries, org uuid.UUID, tag string) error {
			pool, code, maker := uuid.New(), uuid.New(), uuid.New()
			if err := q.InsertPool(ctx, stationdb.InsertPoolParams{OrgID: org, ID: pool, Name: "pool-" + tag, CreatedBy: &maker}); err != nil {
				return err
			}
			pools[org] = pool
			if err := q.InsertJoinCode(ctx, stationdb.InsertJoinCodeParams{
				OrgID: org, ID: code, PoolID: pool, VerifierSealed: crypttest.Envelope(), Labels: []string{tag}, UsesLeft: 5, ExpiresAt: wallStart.Add(time.Hour),
			}); err != nil {
				return err
			}
			if err := q.InsertStation(ctx, stationdb.InsertStationParams{
				OrgID: org, ID: uuid.New(), PoolID: pool, JoinCodeID: code, PublicKey: make([]byte, 32), Labels: []string{tag}, Now: wallStart,
			}); err != nil {
				return err
			}
			_, err := q.TakeClaimAssertion(ctx, stationdb.TakeClaimAssertionParams{OrgID: org, ID: uuid.New(), ExpiresAt: wallStart.Add(time.Hour)})
			return err
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *stationdb.InsertJoinCodeParams:
				p.PoolID, p.VerifierSealed, p.Labels, p.UsesLeft, p.ExpiresAt = pools[p.OrgID], crypttest.Envelope(), []string{}, 1, wallStart.Add(time.Hour)
			case *stationdb.InsertPoolParams:
				p.Name = "probe"
			case *stationdb.InsertStationParams:
				p.PoolID, p.PublicKey, p.Labels = pools[p.OrgID], make([]byte, 32), []string{}
			case *stationdb.RotateStationKeyParams:
				p.PublicKey = make([]byte, 32)
			case *stationdb.TakeClaimAssertionParams:
				p.ExpiresAt = wallStart.Add(time.Hour)
			case *stationdb.PoolPresenceParams:
				p.PoolID, p.SeenSince, p.Now, p.RowLimit = pools[p.OrgID], wallStart.Add(-time.Hour), wallStart, 100
			case *stationdb.SetPoolServesParams:
				p.ID = pools[p.OrgID]
			case *stationdb.SetPoolInstallsParams:
				p.ID = pools[p.OrgID]
			case *stationdb.ListPoolsParams:
				p.RowLimit = 100
			case *stationdb.ListStationsParams:
				p.RowLimit = 100
			}
		},
	})
}

// The API tokens' tables are behind the wall alike.
func TestTheWallSuitePassesTheTokenQueries(t *testing.T) {
	tokens := map[uuid.UUID]uuid.UUID{} // the token seeded for each Organization
	wall.Run(t, wall.Module[tokendb.Queries]{
		Name:   "kernel",
		Tables: []string{"service_accounts", "tokens", "token_use", "delegations", "delegation_uses"},
		New:    func(tx tenancy.Tx) *tokendb.Queries { return tokendb.New(tx) },
		Calls:  tokenCalls(),
		Seed:   seedTokens(tokens),
		Tune:   tuneTokens(tokens),
	})
}

// seedTokens puts a service account, a token with its use and a delegation with one use in an Organization, and notes the token.
func seedTokens(tokens map[uuid.UUID]uuid.UUID) func(context.Context, *tokendb.Queries, uuid.UUID, string) error {
	return func(ctx context.Context, q *tokendb.Queries, org uuid.UUID, tag string) error {
		if err := q.InsertServiceAccount(ctx, tokendb.InsertServiceAccountParams{OrgID: org, ID: uuid.New(), Kind: "service", Name: "account-" + tag, Role: "developer", Now: wallStart}); err != nil {
			return err
		}
		tokens[org] = uuid.New()
		maker := uuid.New()
		if err := q.InsertAuth(ctx, tokendb.InsertAuthParams{
			OrgID: org, ID: tokens[org], HolderKind: "member", HolderID: uuid.New(), Scheme: "lwp", Name: "token-" + tag, Role: "developer",
			VerifierSealed: crypttest.Envelope(), Now: wallStart, ExpiresAt: wallStart.Add(time.Hour), CreatedByKind: "member", CreatedBy: &maker,
		}); err != nil {
			return err
		}
		if err := q.UpsertAuthUse(ctx, tokendb.UpsertAuthUseParams{
			OrgID: org, ID: tokens[org], UsedAt: wallStart, Uses: 1, HourAt: wallStart.Truncate(time.Hour), LastAddrSealed: crypttest.Envelope(),
		}); err != nil {
			return err
		}
		return seedDelegation(ctx, q, org, tokens[org], maker, tag)
	}
}

// seedDelegation puts a delegation of the token and one use of it.
func seedDelegation(ctx context.Context, q *tokendb.Queries, org, tokenID, maker uuid.UUID, tag string) error {
	delegation := uuid.New()
	if err := q.InsertDelegation(ctx, tokendb.InsertDelegationParams{
		OrgID: org, ID: delegation, TokenID: tokenID, MakerID: maker, IsEverything: true, Areas: []string{}, Secrets: []byte(`[{"store":"s","key":"k"}]`), Networks: []byte("[]"),
		Now: wallStart, ExpiresAt: wallStart.Add(time.Hour),
	}); err != nil {
		return err
	}
	return q.InsertDelegationUse(ctx, tokendb.InsertDelegationUseParams{OrgID: org, ID: uuid.New(), DelegationID: delegation, Operation: "createPool", RequestRef: tag, Now: wallStart})
}

// tuneTokens gives each query of the token tables the values its table's checks take.
func tuneTokens(tokens map[uuid.UUID]uuid.UUID) func(string, any) {
	return func(_ string, params any) {
		tuneTokenReads(params)
		tuneTokenWrites(tokens, params)
		tuneTokenEnds(params)
		tuneDelegations(tokens, params)
	}
}

// tuneTokenWrites tunes what makes and changes a row.
func tuneTokenWrites(tokens map[uuid.UUID]uuid.UUID, params any) {
	switch p := params.(type) {
	case *tokendb.InsertServiceAccountParams:
		p.Kind, p.Name, p.Role = "service", "probe", "developer"
	case *tokendb.InsertAuthParams:
		maker := uuid.New()
		p.HolderKind, p.Scheme, p.Name, p.Role, p.CreatedByKind, p.CreatedBy = "member", "lwp", "probe", "viewer", "member", &maker
		p.VerifierSealed, p.Now, p.ExpiresAt = crypttest.Envelope(), wallStart, wallStart.Add(time.Hour)
	case *tokendb.InsertServiceAccountOnceParams:
		p.Kind, p.Name, p.Role, p.Now = "service", "probe-once", "developer", wallStart
	case *tokendb.SetAuthUseAddressParams:
		p.ID, p.UsedAt, p.LastAddrSealed = tokens[p.OrgID], wallStart, crypttest.Envelope()
	case *tokendb.UpsertAuthUseParams:
		p.ID, p.UsedAt, p.Uses, p.HourAt, p.LastAddrSealed = tokens[p.OrgID], wallStart, 1, wallStart.Truncate(time.Hour), crypttest.Envelope()
	}
}

// tuneTokenEnds tunes what counts and ends tokens.
func tuneTokenEnds(params any) {
	switch p := params.(type) {
	case *tokendb.RevokeAuthParams:
		p.Reason, p.Now = "revoked", wallStart
	case *tokendb.EndHolderAuthsParams:
		p.Reason, p.HolderKind, p.Now = "revoked", "member", wallStart
	}
}

// tuneDelegations tunes the queries of the delegations.
func tuneDelegations(tokens map[uuid.UUID]uuid.UUID, params any) {
	switch p := params.(type) {
	case *tokendb.InsertDelegationParams:
		p.IsEverything, p.Areas, p.Secrets, p.Now, p.ExpiresAt = true, []string{}, []byte(`[{"store":"s","key":"k"}]`), wallStart, wallStart.Add(time.Hour)
	case *tokendb.InsertDelegationUseParams:
		p.Now = wallStart
	case *tokendb.GetLiveDelegationParams:
		p.TokenID, p.Now = tokens[p.OrgID], wallStart
	case *tokendb.HoldLiveDelegationParams:
		p.TokenID, p.Now = tokens[p.OrgID], wallStart
	case *tokendb.EndLiveDelegationParams:
		p.TokenID, p.Now = tokens[p.OrgID], wallStart
	case *tokendb.EndDelegationsParams:
		p.Now = wallStart
	case *tokendb.ListDelegationsParams:
		p.RowLimit = 100
	}
}

// tuneTokenReads gives the queries that count, list or end by time the suite's time, and the lists their start.
func tuneTokenReads(params any) {
	switch p := params.(type) {
	case *tokendb.ListBranchAuthsParams: // from the start, so that the seeded row of the own Organization is in reach
		p.After, p.Now = uuid.Nil, wallStart
	case *tokendb.ListBranchServiceAccountsParams:
		p.After = uuid.Nil
	case *tokendb.CountLiveHolderAuthsOfRoleParams:
		p.Now = wallStart
	case *tokendb.DisableServiceAccountParams:
		p.Now = wallStart
	case *tokendb.CountLiveHolderAuthsParams:
		p.Now = wallStart
	case *tokendb.EndConnectionAuthsParams:
		p.Now = wallStart
	case *tokendb.EndMakerConnectionAuthsParams:
		p.Now = wallStart
	}
}

// The call tables are kept by hand in a test file; this test fails when a query is added to a package and left out of its table.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	for dir, table := range map[string][]string{"internal/itemdb": names(itemCalls().Calls), "../internal/stationdb": names(stationCalls().Calls), "../internal/tokendb": names(tokenCalls().Calls)} {
		files, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		methods := queryMethods(t, dir, files)
		slices.Sort(table)
		if len(methods) == 0 || !slices.Equal(methods, table) {
			t.Errorf("%s has the queries %v, its table names %v", dir, methods, table)
		}
	}
}

func names[Q any](calls []call.Call[Q]) []string {
	var out []string
	for _, c := range calls {
		out = append(out, c.Name)
	}
	return out
}

// queryMethods are the exported methods of the generated package in dir, in order.
func queryMethods(t *testing.T, dir string, files []os.DirEntry) []string {
	t.Helper()
	fset := token.NewFileSet()
	var methods []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") {
			continue
		}
		parsed, perr := parser.ParseFile(fset, dir+"/"+f.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		for _, d := range parsed.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv != nil && fn.Name.IsExported() && fn.Name.Name != "WithTx" {
				methods = append(methods, fn.Name.Name)
			}
		}
	}
	slices.Sort(methods)
	return methods
}

func ptr[T any](v T) *T { return &v }

// recorder keeps the entries a queue records.
type recorder struct {
	mu      sync.Mutex
	entries []entry.Entry
}

func (r *recorder) Record(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, e entry.Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
	return nil
}

type fixture struct {
	t     *testing.T
	scope tenancy.Scope
	q     *stations.Queue
	clk   *clock.Fake
	rec   *recorder
	pool  uuid.UUID
	woken int
}

// newFixture makes an Organization with a pool and the queue of one server.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	scope := wall.NewOrganization(t, cell, "acme")
	f := &fixture{t: t, scope: scope, clk: clock.NewFake(wallStart), rec: &recorder{}, pool: uuid.New()}
	q, err := stations.New(stations.Config{Clock: f.clk, Recorder: f.rec, Wake: func(uuid.UUID, uuid.UUID, []string) { f.woken++ }})
	if err != nil {
		t.Fatal(err)
	}
	f.q = q
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		return stationdb.New(tx).InsertPool(ctx, stationdb.InsertPoolParams{OrgID: scope.Organization().ID(), ID: f.pool, Name: "builders"})
	})
	return f
}

func (f *fixture) do(fn func(ctx context.Context, tx tenancy.Tx) error) {
	f.t.Helper()
	if err := f.try(fn); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) try(fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return wall.InOrg(f.t.Context(), f.scope, tenancy.Options{}, fn)
}

// station adds a Station of the pool with the labels given.
func (f *fixture) station(labels ...string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		return stationdb.New(tx).InsertStation(ctx, stationdb.InsertStationParams{
			OrgID: f.scope.Organization().ID(), ID: id, PoolID: f.pool, JoinCodeID: uuid.New(), PublicKey: make([]byte, 32), Labels: labels, Now: f.clk.Now(),
		})
	})
	return id
}

func TestTheQueueTakesItsSettingsAndRefusesWhatIsNotValid(t *testing.T) {
	if _, err := stations.New(stations.Config{}); !errors.Is(err, stations.ErrConfig) {
		t.Fatalf("a queue without a clock: %v", err)
	}
	q, err := stations.New(stations.Config{Clock: clock.NewFake(wallStart), Recorder: &recorder{}, Limits: stations.Limits{Lease: time.Minute, MaxLabels: 99}})
	if err != nil {
		t.Fatal(err)
	}
	if l := q.Limits(); l.Lease != time.Minute || l.MaxLabels != 32 || l.MaxClaim != stations.Defaults().MaxClaim || l.Retention != stations.Defaults().Retention {
		t.Fatalf("limits %+v", l)
	}
	for _, c := range []struct {
		in   []string
		want []string
		ok   bool
	}{
		{nil, []string{}, true}, {[]string{"x64", "linux", "x64"}, []string{"linux", "x64"}, true}, {[]string{"os=linux"}, []string{"os=linux"}, true},
		{[]string{"Linux"}, nil, false}, {[]string{"a", "b", "c"}, nil, false},
	} {
		got, ok := stations.Labels(c.in, 2)
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("%v: %v %v", c.in, got, ok)
		}
	}
}

// afterCommit is the After of a test's transaction: it keeps the functions, which run runs once the transaction committed.
type afterCommit []func()

func (a *afterCommit) add(fn func()) error {
	*a = append(*a, fn)
	return nil
}

func (a afterCommit) run() {
	for _, fn := range a {
		fn()
	}
}

// enqueue queues an item for the fixture's pool with the labels given.
func (f *fixture) enqueue(labels ...string) uuid.UUID {
	f.t.Helper()
	return f.enqueueOn(f.q, labels...)
}

// enqueueOn queues an item through the queue given, and runs its after-commit functions once its transaction committed.
func (f *fixture) enqueueOn(q *stations.Queue, labels ...string) uuid.UUID {
	f.t.Helper()
	var item uuid.UUID
	var after afterCommit
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = q.Enqueue(ctx, tx, f.scope, stations.Item{Pool: f.pool, Kind: "test.step", Subject: uuid.New(), Labels: labels}, after.add)
		return err
	})
	after.run()
	return item
}

// claim claims up to want items for the Station.
func (f *fixture) claim(st uuid.UUID, want int) []stations.Claim {
	f.t.Helper()
	var claims []stations.Claim
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		claims, err = f.q.Claim(ctx, tx, f.scope, stations.Claimer{Station: st}, want)
		return err
	})
	return claims
}

// A queued item wakes its waiters; a claim of none takes nothing; a claim of more than the setting takes what there is under a
// lease of the setting; a renewal extends it from now; a hand-back queues it again, not counted.
// A claim of want items takes exactly want, however few items the pool has: the rows to take are chosen once (a claim whose choice
// was run again for each row it updated took want more each time, and a Station was given more than it asked for).
func TestAClaimTakesNoMoreItemsThanItAsksFor(t *testing.T) {
	f := newFixture(t)
	st := f.station([]string{}...)
	for range 3 {
		f.enqueue()
	}
	for _, want := range []int{1, 2} {
		if got := f.claim(st, want); len(got) != want {
			t.Fatalf("a claim of %d took %d", want, len(got))
		}
	}
	if got := f.claim(st, 5); len(got) != 0 {
		t.Fatalf("a Station that took all three claimed %d more", len(got))
	}
}

// A renewal never shortens a lease: one made by a server whose clock is behind the clock that gave the lease leaves the end where it
// was, and answers it.
func TestARenewalNeverShortensALease(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	f.enqueue("linux")
	claim := f.claim(st, 1)[0]
	f.clk.Set(wallStart.Add(-time.Hour))
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		got, err := f.q.Renew(ctx, tx, f.scope, st, claim.Item, claim.Fence)
		if err == nil && !got.LeaseExpires.Equal(claim.LeaseExpires) {
			t.Errorf("a renewal by a clock an hour behind answered %v, want the lease as it was, %v", got.LeaseExpires, claim.LeaseExpires)
		}
		return err
	})
	f.clk.Set(wallStart.Add(stations.Defaults().Lease - time.Second))
	if again := f.claim(f.station("linux"), 1); len(again) != 0 {
		t.Errorf("a renewal by an earlier clock made the item claimable before its lease ended: %v", again)
	}
}

func TestTheQueueClaimsRenewsAndHandsBack(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	item := f.enqueue("linux")
	if f.woken != 1 {
		t.Fatalf("woken %d", f.woken)
	}
	if none := f.claim(st, 0); len(none) != 0 {
		t.Fatalf("a claim of none: %v", none)
	}
	claims := f.claim(st, 1000)
	if len(claims) != 1 || claims[0].Item != item || claims[0].Kind != "test.step" || !claims[0].LeaseExpires.Equal(wallStart.Add(stations.Defaults().Lease)) {
		t.Fatalf("claims %+v", claims)
	}
	f.clk.Advance(time.Minute)
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		got, err := f.q.Renew(ctx, tx, f.scope, st, item, claims[0].Fence)
		if err == nil && (!got.LeaseExpires.Equal(f.clk.Now().Add(stations.Defaults().Lease)) || got.Stop) {
			t.Errorf("renewed to %+v", got)
		}
		return err
	})
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		return f.q.Release(ctx, tx, f.scope, st, item, claims[0].Fence)
	})
	if s := f.get(item); s.State != "queued" || s.Attempts != 0 {
		t.Fatalf("handed back %+v", s)
	}
}

// A Station's items are made claimable at once by another, under a larger fence; that Station's finish is recorded once; writes
// under no fence or of no item are refused; the time seen is written; a finished item is swept after its retention.
func TestTheQueueReleasesAStationsItemsFinishesAndSweeps(t *testing.T) {
	f := newFixture(t)
	st, other := f.station("linux"), f.station("linux")
	item := f.enqueue("linux")
	claims := f.claim(st, 1)
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		n, err := f.q.ReleaseStation(ctx, tx, f.scope, st)
		if n != 1 {
			t.Errorf("released %d", n)
		}
		return err
	})
	got := f.claim(other, 1)
	if len(got) != 1 || got[0].Fence != claims[0].Fence+2 {
		t.Fatalf("after the release %+v", got)
	}
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Finish(ctx, tx, f.scope, other, item, got[0].Fence, stations.OutcomeFailed, "exit.1")
		return err
	})
	if n := len(f.rec.entries); n != 3 || f.rec.entries[n-1].Kind != stations.KindItemFinished {
		t.Fatalf("entries %+v", f.rec.entries)
	}
	for name, c := range map[string]struct {
		fn   func(ctx context.Context, tx tenancy.Tx) error
		want error
	}{
		"a renewal under no fence": {func(ctx context.Context, tx tenancy.Tx) error {
			_, err := f.q.Renew(ctx, tx, f.scope, other, item, 99)
			return err
		}, stations.ErrFence},
		"a finish of no item": {func(ctx context.Context, tx tenancy.Tx) error {
			_, err := f.q.Finish(ctx, tx, f.scope, other, uuid.New(), 1, stations.OutcomeFailed, "x")
			return err
		}, stations.ErrFence},
		"a read of no item": {func(ctx context.Context, tx tenancy.Tx) error {
			_, err := f.q.Get(ctx, tx, f.scope, uuid.New())
			return err
		}, stations.ErrNotFound},
	} {
		if err := f.try(c.fn); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for range 2 {
		f.do(func(ctx context.Context, tx tenancy.Tx) error { return f.q.Seen(ctx, tx, f.scope, other) })
	}
	f.clk.Advance(stations.Defaults().Retention + time.Hour)
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		n, err := f.q.Sweep(ctx, tx, f.scope)
		if n != 1 {
			t.Errorf("swept %d", n)
		}
		return err
	})
}

func (f *fixture) get(item uuid.UUID) stations.State {
	f.t.Helper()
	var out stations.State
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		out, err = f.q.Get(ctx, tx, f.scope, item)
		return err
	})
	return out
}

// claimFor is the claim a waiting Station makes: in its own transaction, up to want items.
func (f *fixture) claimFor(q *stations.Queue, st uuid.UUID) func(context.Context) ([]stations.Claim, error) {
	return func(ctx context.Context) ([]stations.Claim, error) {
		var got []stations.Claim
		err := wall.InOrg(ctx, f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			got, err = q.Claim(ctx, tx, f.scope, stations.Claimer{Station: st}, 1)
			return err
		})
		return got, err
	}
}

// waitFor waits until n Stations wait in the registry.
func waitFor(t *testing.T, w *stations.Waiters, n int) {
	t.Helper()
	for w.Waiting() != n {
		if t.Context().Err() != nil {
			t.Fatal("no Station came to wait")
		}
		runtime.Gosched()
	}
}

type waited struct {
	got []stations.Claim
	err error
	in  time.Duration
}

// waitIn starts a wait of the Station and returns where its end arrives.
func (f *fixture) waitIn(ctx context.Context, w *stations.Waiters, q *stations.Queue, st uuid.UUID, d time.Duration) <-chan waited {
	out := make(chan waited, 1)
	start := time.Now()
	go func() {
		got, err := w.Wait(ctx, stations.Want{Org: f.scope.Organization().ID(), Pool: f.pool, Station: st, Labels: []string{"linux"}}, d, f.claimFor(q, st))
		out <- waited{got, err, time.Since(start)}
	}()
	return out
}

// An item queued while a Station waits reaches it at once, by the wake its commit gives; an item whose transaction rolled back
// wakes no one; an item queued through another server's queue reaches it at the sweep.
func TestAWaitingStationGetsAnItemAtOnceOrAtTheSweep(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	here := stations.NewWaiters(stations.WaitLimits{})
	q, err := stations.New(stations.Config{Clock: f.clk, Recorder: f.rec, Wake: here.Wake})
	if err != nil {
		t.Fatal(err)
	}
	done := f.waitIn(t.Context(), here, q, st, 20*time.Second)
	waitFor(t, here, 1)
	var after afterCommit
	rolledBack := errors.New("rolled back")
	if err = f.try(func(ctx context.Context, tx tenancy.Tx) error {
		if _, eerr := q.Enqueue(ctx, tx, f.scope, stations.Item{Pool: f.pool, Kind: "test.step", Subject: uuid.New(), Labels: []string{"linux"}}, after.add); eerr != nil {
			return eerr
		}
		return rolledBack
	}); !errors.Is(err, rolledBack) || len(after) != 1 || here.Waiting() != 1 {
		t.Fatalf("a rolled-back item: %v, %d functions, %d waiting", err, len(after), here.Waiting())
	}
	f.enqueueOn(q, "linux")
	if r := <-done; r.err != nil || len(r.got) != 1 || r.in > 5*time.Second {
		t.Fatalf("the waiting Station got %+v %v after %v", r.got, r.err, r.in)
	}
	done = f.waitIn(t.Context(), here, q, st, 20*time.Second)
	waitFor(t, here, 1)
	f.enqueue("linux") // through the fixture's queue: another server, which does not wake this one
	here.Sweep()
	if r := <-done; r.err != nil || len(r.got) != 1 {
		t.Fatalf("the sweep did not find work of another server: %+v %v", r.got, r.err)
	}
}

// A wait with nothing to claim ends empty after its time, and with the context's error when its caller goes away; either way the
// Station waits no more.
func TestAWaitEndsEmptyAfterItsTimeOrWhenItsCallerLeaves(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	w := stations.NewWaiters(stations.WaitLimits{})
	if r := <-f.waitIn(t.Context(), w, f.q, st, 50*time.Millisecond); r.err != nil || len(r.got) != 0 {
		t.Fatalf("an empty wait ended with %+v %v", r.got, r.err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := f.waitIn(ctx, w, f.q, st, 20*time.Second)
	waitFor(t, w, 1)
	cancel()
	if r := <-done; !errors.Is(r.err, context.Canceled) || w.Waiting() != 0 {
		t.Fatalf("a wait whose caller left ended with %v, %d waiting", r.err, w.Waiting())
	}
	if _, err := w.Wait(t.Context(), stations.Want{}, 0, f.claimFor(f.q, st)); !errors.Is(err, stations.ErrWaiting) {
		t.Fatalf("a wait for nobody: %v", err)
	}
}

// Every change to an item is recorded in the Organization's ledger in its transaction, except the three the kernel keeps as
// bookkeeping because each Station makes them all the time: a claim (with the expiry and the loss it finds), a renewal, and the
// time a Station was seen. The queuing, the finish, the hand-back, the release of a revoked Station's items and the sweep of
// finished items each write their entry.
func TestOnlyClaimsRenewalsAndTheTimeSeenGoUnrecorded(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	recorded := func(name string, want entry.Kind, fn func(ctx context.Context, tx tenancy.Tx) error) {
		t.Helper()
		before := len(f.rec.entries)
		f.do(fn)
		got := f.rec.entries[before:]
		switch {
		case want == "" && len(got) != 0:
			t.Errorf("%s recorded %+v, and is bookkeeping", name, got)
		case want != "" && (len(got) != 1 || got[0].Kind != want):
			t.Errorf("%s recorded %+v, want one entry %s", name, got, want)
		}
	}
	var item uuid.UUID
	var fence int64
	recorded("a queuing", stations.KindItemQueued, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = f.q.Enqueue(ctx, tx, f.scope, stations.Item{Pool: f.pool, Kind: "test.step", Subject: uuid.New()}, new(afterCommit).add)
		return err
	})
	claim := func(ctx context.Context, tx tenancy.Tx) error {
		got, err := f.q.Claim(ctx, tx, f.scope, stations.Claimer{Station: st}, 1)
		if len(got) == 1 {
			fence = got[0].Fence
		}
		return err
	}
	recorded("a claim", "", claim)
	recorded("a renewal", "", func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Renew(ctx, tx, f.scope, st, item, fence)
		return err
	})
	recorded("the time seen", "", func(ctx context.Context, tx tenancy.Tx) error { return f.q.Seen(ctx, tx, f.scope, st) })
	recorded("a hand-back", stations.KindItemReleased, func(ctx context.Context, tx tenancy.Tx) error {
		return f.q.Release(ctx, tx, f.scope, st, item, fence)
	})
	recorded("a claim after the hand-back", "", claim)
	recorded("the release of a revoked Station's items", stations.KindItemsReleased, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.ReleaseStation(ctx, tx, f.scope, st)
		return err
	})
	recorded("the claim again", "", claim)
	recorded("a finish", stations.KindItemFinished, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Finish(ctx, tx, f.scope, st, item, fence, stations.OutcomeSucceeded, "ok")
		return err
	})
	f.clk.Advance(stations.Defaults().Retention + time.Hour)
	recorded("a sweep", stations.KindItemsSwept, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Sweep(ctx, tx, f.scope)
		return err
	})
	recorded("a sweep with nothing to remove", "", func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Sweep(ctx, tx, f.scope)
		return err
	})
}

// A Station is asked for a renewal often enough to hear of a stop soon, and never so rarely that two that fail lose the lease.
func TestTheTimeBetweenRenewalsIsWithinAThirdOfTheLease(t *testing.T) {
	for _, c := range []struct{ lease, every, want time.Duration }{
		{0, 0, 10 * time.Second}, {0, 20 * time.Second, 20 * time.Second}, {0, time.Hour, 30 * time.Second}, {15 * time.Second, 0, 5 * time.Second},
	} {
		q, err := stations.New(stations.Config{Clock: clock.NewFake(wallStart), Recorder: &recorder{}, Limits: stations.Limits{Lease: c.lease, RenewEvery: c.every}})
		if err != nil {
			t.Fatal(err)
		}
		if got := q.Limits().RenewEvery; got != c.want {
			t.Errorf("a lease of %s and a renewal every %s: %s, want %s", c.lease, c.every, got, c.want)
		}
	}
}
