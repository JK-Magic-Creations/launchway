package access_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// station is the far end: a Station's key pair and the identity it received.
type station struct {
	pub    ed25519.PublicKey
	key    ed25519.PrivateKey
	joined access.Joined
}

func newStationKey(t testing.TB) *station {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &station{pub: pub, key: key}
}

// asMemberOf is the context of a member's request.
func asMemberOf(t testing.TB) context.Context {
	t.Helper()
	return actortest.User(t.Context(), uuid.New(), uuid.New())
}

// write runs fn in a transaction of the Organization, as a member's request would.
func write(t testing.TB, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) {
	t.Helper()
	if err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, fn); err != nil {
		t.Fatal(err)
	}
}

// poolAndCode makes a pool and a join code for it.
func (s *server) poolAndCode(t *testing.T, scope tenancy.Scope, name string, labels []string, uses int) (access.Pool, access.JoinCode) {
	t.Helper()
	var pool access.Pool
	var code access.JoinCode
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		if pool, err = s.svc.CreatePool(ctx, tx, scope, name); err != nil {
			return err
		}
		code, err = s.svc.IssueJoinCode(ctx, tx, scope, pool.ID, labels, uses, 0)
		return err
	})
	return pool, code
}

// joins counts the joins of the tests, so each comes from its own address: the address's tries are not what they test.
var joins atomic.Int64

func (s *server) join(t testing.TB, st *station, code string) error {
	t.Helper()
	n := joins.Add(1)
	j, err := s.svc.Join(t.Context(), fmt.Sprintf("198.51.%d.%d", n/250%250, n%250), code, stationkey.EncodeKey(st.pub), stationkey.JoinProof(st.key, code))
	if err == nil {
		st.joined = j
	}
	return err
}

// signed is a request of the Station to a path, signed for it.
func (st *station) signed(t *testing.T, method, path string, now time.Time) *http.Request {
	t.Helper()
	a, err := stationkey.New(st.key, st.joined.Organization, st.joined.Station, st.joined.KeyVersion, method+" "+path, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), method, path, nil)
	r.Header.Set("Authorization", "Station "+a)
	return r
}

func (s *server) authenticates(t *testing.T, r *http.Request) (api.Principal, bool) {
	t.Helper()
	p, err := s.svc.AuthenticateStation(t.Context(), r)
	if err != nil && !errors.Is(err, api.ErrUnauthenticated) && !errors.Is(err, api.ErrClockSkew) {
		t.Fatal(err)
	}
	return p, err == nil
}

// A Station joins with a join code and a proof of its key, once for each use; the code's secret, without the private key of the key
// it registers, is refused, and the uses are counted across servers. The pool, the code and the join are recorded, the join in the
// Station's name.
func TestAStationJoinsOnceForEachUseOfItsCodeAcrossServers(t *testing.T) {
	w := newWorld(t)
	a, b := w.server(), w.server()
	scope := a.org("acme")
	pool, code := a.poolAndCode(t, scope, "builders", []string{"linux", "x64"}, 2)

	thief := newStationKey(t)
	other := newStationKey(t)
	if _, err := a.svc.Join(t.Context(), "203.0.113.9", code.Code, stationkey.EncodeKey(thief.pub), stationkey.JoinProof(other.key, code.Code)); err == nil {
		t.Fatal("a join whose proof is not of the key it registers was accepted")
	}
	first, second, third := newStationKey(t), newStationKey(t), newStationKey(t)
	if err := a.join(t, first, code.Code); err != nil {
		t.Fatal(err)
	}
	if err := b.join(t, second, code.Code); err != nil {
		t.Fatal(err)
	}
	if err := a.join(t, third, code.Code); err == nil {
		t.Fatal("a third Station joined with a code of two uses")
	}
	if first.joined.Pool != pool.ID || first.joined.Organization != scope.Organization().ID() || len(first.joined.Labels) != 2 || first.joined.Station == second.joined.Station {
		t.Fatalf("joined %+v and %+v", first.joined, second.joined)
	}
	joinsRecorded(t, w, scope, first, second)
}

// joinsRecorded checks the ledger of a pool, a code and two joins, each join in its Station's name.
func joinsRecorded(t *testing.T, w *world, scope tenancy.Scope, first, second *station) {
	t.Helper()
	kinds := w.ledgerKinds(scope)
	if kinds[access.KindStationPoolCreated] != 1 || kinds[access.KindStationCodeIssued] != 1 || kinds[access.KindStationJoined] != 2 {
		t.Fatalf("ledger %v", kinds)
	}
	for _, r := range w.ledgerOf(scope, access.KindStationJoined) {
		if r.Actor.Kind != entry.ActorStation || (r.Actor.Ref != first.joined.Station && r.Actor.Ref != second.joined.Station) {
			t.Fatalf("the join is recorded as %+v", r.Actor)
		}
	}
}

// A join code that is not one a server issued, cut or changed, is refused.
func TestAMalformedJoinCodeIsRefused(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	scope := a.org("acme")
	_, code := a.poolAndCode(t, scope, "builders", nil, 5)
	for _, bad := range []string{"", "lwj_", code.Code + "x", "lwj_" + code.Code[4:len(code.Code)-2] + "AA"} {
		if err := a.join(t, newStationKey(t), bad); err == nil {
			t.Fatalf("the code %q was accepted", bad)
		}
	}
}

// signedWorld is two servers, an Organization with two joined Stations, and another Organization.
type signedWorld struct {
	w        *world
	a, b     *server
	scope    tenancy.Scope
	otherOrg tenancy.Scope
	st, peer *station
	now      time.Time
}

func newSignedWorld(t *testing.T) *signedWorld {
	t.Helper()
	w := newWorld(t)
	sw := &signedWorld{w: w, a: w.server(), b: w.server()}
	sw.scope, sw.otherOrg = sw.a.org("acme"), sw.a.org("globex")
	_, code := sw.a.poolAndCode(t, sw.scope, "builders", nil, 2)
	sw.st, sw.peer = newStationKey(t), newStationKey(t)
	for _, st := range []*station{sw.st, sw.peer} {
		if err := sw.a.join(t, st, code.Code); err != nil {
			t.Fatal(err)
		}
	}
	sw.now = w.clk.Now()
	return sw
}

// principal is the Station's principal from one signed request on the second server.
func (sw *signedWorld) principal(t *testing.T) api.Principal {
	t.Helper()
	p, ok := sw.b.authenticates(t, sw.st.signed(t, "POST", "/x", sw.now))
	if !ok {
		t.Fatal("the Station's request was refused")
	}
	return p
}

// A Station's signed request is its principal on any server: once, for its own method and path, within its times. A Station that
// names another Station's id, or its own id in another Organization, is refused.
func TestAStationsSignedRequestIsItsOwnOnceForItsPathAndTime(t *testing.T) {
	sw := newSignedWorld(t)
	st, a, b := sw.st, sw.a, sw.b
	r := st.signed(t, "POST", "/v1/organizations/acme/station-items/claim", sw.now)
	p, ok := b.authenticates(t, r)
	if !ok || p.ID != st.joined.Station || p.Kind != entry.ActorStation || p.Via != entry.ViaStation || p.Organization != sw.scope.Organization().ID().String() || p.TokenRef == uuid.Nil {
		t.Fatalf("principal %+v %v", p, ok)
	}
	if _, ok = b.authenticates(t, r); ok {
		t.Fatal("an assertion was accepted twice")
	}
	moved := st.signed(t, "POST", "/v1/organizations/acme/station-items/claim", sw.now)
	moved.URL.Path = "/v1/organizations/acme/stations"
	forged := &station{pub: st.pub, key: st.key, joined: sw.peer.joined}
	elsewhere := &station{pub: st.pub, key: st.key, joined: st.joined}
	elsewhere.joined.Organization = sw.otherOrg.Organization().ID()
	for name, req := range map[string]*http.Request{
		"for another path":          moved,
		"too old":                   st.signed(t, "POST", "/x", sw.now.Add(-10*time.Minute)),
		"in another Station's name": forged.signed(t, "POST", "/x", sw.now),
		"in another Organization":   elsewhere.signed(t, "POST", "/x", sw.now),
	} {
		if _, ok = a.authenticates(t, req); ok {
			t.Errorf("a request %s was accepted", name)
		}
	}
}

// A Station is allowed only its own work, and only in its own Organization.
func TestAStationIsAllowedOnlyItsOwnWorkInItsOwnOrganization(t *testing.T) {
	sw := newSignedWorld(t)
	p := sw.principal(t)
	for _, c := range []struct {
		org        tenancy.Scope
		permission string
		allowed    bool
	}{
		{sw.otherOrg, access.PermissionStationWork, false}, {sw.scope, "audit.read", false}, {sw.scope, access.PermissionStationWork, true},
	} {
		err := access.AuthorizeStation(p, api.AuthzRequest{Principal: p, Organization: c.org.Organization(), Permission: c.permission})
		if c.allowed != (err == nil) || (err != nil && !errors.Is(err, api.ErrDenied)) {
			t.Errorf("%s in %v: %v", c.permission, c.org.Organization().ID(), err)
		}
	}
}

// After a rotation the old key is refused and the new one accepted, on every server; a rotation proved by the old key alone is
// refused.
func TestAStationsRotationEndsItsOldKey(t *testing.T) {
	sw := newSignedWorld(t)
	st, p := sw.st, sw.principal(t)
	newPub, newKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rot, err := stationkey.Sign(st.key, stationkey.Claims{Issuer: st.joined.Station.String(), Subject: st.joined.Station.String(), Organization: sw.scope.Organization().ID().String(), KeyVersion: 1, Audience: "POST /rotate", IssuedAt: sw.now.Unix(), Expires: sw.now.Unix() + 30, ID: "rotate-1", NewKey: stationkey.EncodeKey(newPub)})
	if err != nil {
		t.Fatal(err)
	}
	var version int32
	write(t, sw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, rerr := sw.a.svc.RotateStationKey(ctx, tx, sw.scope, p, rot, stationkey.RotateProof(st.key, rot)); rerr == nil {
			t.Error("a rotation proved by the old key alone was accepted")
		}
		var rerr error
		version, rerr = sw.a.svc.RotateStationKey(ctx, tx, sw.scope, p, rot, stationkey.RotateProof(newKey, rot))
		return rerr
	})
	if version != 2 {
		t.Fatalf("version %d", version)
	}
	if _, ok := sw.b.authenticates(t, st.signed(t, "POST", "/x", sw.now)); ok {
		t.Fatal("an assertion under the old key was accepted after the rotation")
	}
	st.key, st.pub, st.joined.KeyVersion = newKey, newPub, 2
	if _, ok := sw.b.authenticates(t, st.signed(t, "POST", "/x", sw.now)); !ok {
		t.Fatal("the new key was refused")
	}
	if n := sw.w.ledgerKinds(sw.scope)[access.KindStationKeyRotated]; n != 1 {
		t.Fatalf("%d rotations recorded", n)
	}
}

// A revoked Station is refused on every server, and still listed, as revoked.
func TestARevokedStationIsRefusedOnEveryServer(t *testing.T) {
	sw := newSignedWorld(t)
	st := sw.st
	write(t, sw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return sw.a.svc.RevokeStation(ctx, tx, sw.scope, st.joined.Station)
	})
	if _, ok := sw.b.authenticates(t, st.signed(t, "POST", "/x", sw.now)); ok {
		t.Fatal("a revoked Station was accepted on another server")
	}
	if n := sw.w.ledgerKinds(sw.scope)[access.KindStationRevoked]; n != 1 {
		t.Fatalf("%d revocations recorded", n)
	}
	var list []access.StationInfo
	write(t, sw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var lerr error
		list, lerr = access.ListStations(ctx, tx, sw.scope, st.joined.Pool, uuid.Nil, 10)
		return lerr
	})
	revoked := 0
	for _, s := range list {
		if s.RevokedAt != nil {
			revoked++
		}
	}
	if len(list) != 2 || revoked != 1 {
		t.Fatalf("listed %+v", list)
	}
}

// A join code is refused when voided, expired, of another life than allowed or for a pool that does not exist, and the names of
// pools are addresses, once each.
func TestAJoinCodeIsRefusedVoidedExpiredOrOutsideItsLimits(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	scope := a.org("acme")
	pool, code := a.poolAndCode(t, scope, "builders", nil, 5)
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := a.svc.CreatePool(ctx, tx, scope, "builders"); !errors.Is(err, access.ErrPoolExists) {
			t.Errorf("a second pool of one name: %v", err)
		}
		for _, name := range []string{"", "Builders", "1x", "a b"} {
			if _, err := a.svc.CreatePool(ctx, tx, scope, name); !errors.Is(err, access.ErrStationRequest) {
				t.Errorf("pool %q: %v", name, err)
			}
		}
		for _, c := range []struct {
			labels []string
			uses   int
			life   time.Duration
		}{{nil, 0, 0}, {nil, 1001, 0}, {nil, 1, time.Second}, {nil, 1, 8 * 24 * time.Hour}, {[]string{"UPPER"}, 1, 0}} {
			if _, err := a.svc.IssueJoinCode(ctx, tx, scope, pool.ID, c.labels, c.uses, c.life); !errors.Is(err, access.ErrStationRequest) {
				t.Errorf("%+v: %v", c, err)
			}
		}
		if _, err := a.svc.IssueJoinCode(ctx, tx, scope, uuid.New(), nil, 1, 0); !errors.Is(err, access.ErrNotFound) {
			t.Errorf("a code for no pool: %v", err)
		}
		return a.svc.VoidJoinCode(ctx, tx, scope, code.ID)
	})
	if err := a.join(t, newStationKey(t), code.Code); err == nil {
		t.Fatal("a voided code was accepted")
	}
	_, late := a.poolAndCode(t, scope, "late", nil, 1)
	w.clk.Advance(2 * time.Hour)
	if err := a.join(t, newStationKey(t), late.Code); err == nil {
		t.Fatal("an expired code was accepted")
	}
}

// claimer is a Station that joined, for the queue's tests.
func (s *server) claimer(t *testing.T, code string) uuid.UUID {
	t.Helper()
	st := newStationKey(t)
	if err := s.join(t, st, code); err != nil {
		t.Fatal(err)
	}
	return st.joined.Station
}

func (s *server) enqueue(t *testing.T, scope tenancy.Scope, pool uuid.UUID, labels ...string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		id, err = s.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: "test.step", Subject: uuid.New(), Labels: labels}, unwoken)
		return err
	})
	return id
}

// unwoken is the After of a queue that wakes no one: these servers' queues have no waiters.
func unwoken(func()) error { return nil }

func (s *server) claim(t *testing.T, scope tenancy.Scope, st uuid.UUID, want int) []stations.Claim {
	t.Helper()
	var out []stations.Claim
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		out, err = s.queue.Claim(ctx, tx, scope, stations.Claimer{Station: st}, want)
		return err
	})
	return out
}

func (s *server) item(t *testing.T, scope tenancy.Scope, id uuid.UUID) stations.State {
	t.Helper()
	var out stations.State
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		out, err = s.queue.Get(ctx, tx, scope, id)
		return err
	})
	return out
}

// try runs fn in a transaction of the Organization and returns its error; the transaction rolls back when it fails.
func try(t *testing.T, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	t.Helper()
	return wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, fn)
}

// A Station paused past its lease loses the item to another Station under a larger fence: every write of the old holder (renew,
// finish, hand back) is refused, the new holder's finish takes effect once, a repeat answers the same and another result under the
// same fence is a conflict. One entry records the finish.
func TestAStationPausedPastItsLeaseCannotWriteAndAFinishTakesEffectOnce(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	scope := a.org("acme")
	pool, code := a.poolAndCode(t, scope, "builders", nil, 2)
	first, second := a.claimer(t, code.Code), a.claimer(t, code.Code)
	item := a.enqueue(t, scope, pool.ID)

	got := a.claim(t, scope, first, 5)
	if len(got) != 1 || got[0].Item != item || got[0].Fence != 1 || got[0].Attempt != 1 {
		t.Fatalf("claimed %+v", got)
	}
	if again := a.claim(t, scope, second, 5); len(again) != 0 {
		t.Fatalf("a leased item was claimed again: %+v", again)
	}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := a.queue.Renew(ctx, tx, scope, first, item, 1)
		return err
	})
	w.clk.Advance(a.queue.Limits().Lease + time.Second)
	taken := a.claim(t, scope, second, 5)
	if len(taken) != 1 || taken[0].Fence != 2 || taken[0].Attempt != 2 {
		t.Fatalf("taken %+v", taken)
	}
	oldHolderRefused(t, a, scope, first, item)
	finishOnce(t, w, a, scope, second, item)
}

// oldHolderRefused checks that every write of a Station whose lease was taken is refused by the fence.
func oldHolderRefused(t *testing.T, a *server, scope tenancy.Scope, first, item uuid.UUID) {
	t.Helper()
	for name, fn := range map[string]func(ctx context.Context, tx tenancy.Tx) error{
		"renew": func(ctx context.Context, tx tenancy.Tx) error {
			_, err := a.queue.Renew(ctx, tx, scope, first, item, 1)
			return err
		},
		"finish": func(ctx context.Context, tx tenancy.Tx) error {
			_, err := a.queue.Finish(ctx, tx, scope, first, item, 1, stations.OutcomeSucceeded, "ok")
			return err
		},
		"release":            func(ctx context.Context, tx tenancy.Tx) error { return a.queue.Release(ctx, tx, scope, first, item, 1) },
		"new fence, old one": func(ctx context.Context, tx tenancy.Tx) error { return a.queue.Release(ctx, tx, scope, first, item, 2) },
	} {
		if err := try(t, scope, fn); !errors.Is(err, stations.ErrFence) {
			t.Errorf("%s by the old holder: %v", name, err)
		}
	}
}

// finishOnce checks that the holder's finish under fence 2 takes effect once: a repeat is a replay, another result a conflict, an
// unknown outcome refused, and one entry records it.
func finishOnce(t *testing.T, w *world, a *server, scope tenancy.Scope, second, item uuid.UUID) {
	t.Helper()
	var replay stations.Finished
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := a.queue.Finish(ctx, tx, scope, second, item, 2, stations.OutcomeSucceeded, "ok"); err != nil {
			return err
		}
		var err error
		replay, err = a.queue.Finish(ctx, tx, scope, second, item, 2, stations.OutcomeSucceeded, "ok")
		return err
	})
	if !replay.Replayed {
		t.Fatal("a repeated finish was not a replay")
	}
	if err := try(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := a.queue.Finish(ctx, tx, scope, second, item, 2, stations.OutcomeFailed, "ok")
		return err
	}); !errors.Is(err, stations.ErrConflict) {
		t.Fatalf("another result under the same fence: %v", err)
	}
	if st := a.item(t, scope, item); st.State != "succeeded" || st.Outcome != "succeeded" || st.ResultCode != "ok" || st.Fence != 2 {
		t.Fatalf("item %+v", st)
	}
	if n := w.ledgerKinds(scope)[stations.KindItemFinished]; n != 1 {
		t.Fatalf("%d entries of the finish", n)
	}
	if err := try(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := a.queue.Finish(ctx, tx, scope, second, item, 2, "maybe", "ok")
		return err
	}); !errors.Is(err, stations.ErrOutcome) {
		t.Fatalf("an unknown outcome: %v", err)
	}
}

// A Station is offered only the items of its own pool whose labels its own cover, and nothing once revoked; a revocation makes the
// items it held claimable at once by another Station.
func TestAStationIsOfferedOnlyItsPoolsItemsItsLabelsCover(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	scope := a.org("acme")
	pool, plain := a.poolAndCode(t, scope, "builders", []string{"linux"}, 2)
	other, otherCode := a.poolAndCode(t, scope, "deployers", []string{"linux", "gpu"}, 1)
	var gpuCode access.JoinCode
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		gpuCode, err = a.svc.IssueJoinCode(ctx, tx, scope, pool.ID, []string{"gpu", "linux"}, 1, 0)
		return err
	})
	cpu, gpu, deployer := a.claimer(t, plain.Code), a.claimer(t, gpuCode.Code), a.claimer(t, otherCode.Code)
	needsGPU := a.enqueue(t, scope, pool.ID, "gpu")
	plainItem := a.enqueue(t, scope, pool.ID)
	elsewhere := a.enqueue(t, scope, other.ID)

	if got := a.claim(t, scope, cpu, 10); len(got) != 1 || got[0].Item != plainItem {
		t.Fatalf("the Station without the label claimed %+v", got)
	}
	if got := a.claim(t, scope, gpu, 10); len(got) != 1 || got[0].Item != needsGPU {
		t.Fatalf("the Station with the label claimed %+v", got)
	}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error { return a.svc.RevokeStation(ctx, tx, scope, gpu) })
	if got := a.claim(t, scope, deployer, 10); len(got) != 1 || got[0].Item != elsewhere {
		t.Fatalf("the other pool's Station claimed %+v", got)
	}
	spare := a.claimer(t, plain.Code)
	if got := a.claim(t, scope, spare, 10); len(got) != 0 {
		t.Fatalf("a Station without the label took the revoked one's item: %+v", got)
	}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		c, err := a.svc.IssueJoinCode(ctx, tx, scope, pool.ID, []string{"gpu", "linux"}, 1, 0)
		gpuCode = c
		return err
	})
	again := a.claimer(t, gpuCode.Code)
	if got := a.claim(t, scope, again, 10); len(got) != 1 || got[0].Item != needsGPU || got[0].Fence != 3 {
		t.Fatalf("the revoked Station's item was not claimable at once: %+v", got)
	}
	if got := a.claim(t, scope, gpu, 10); len(got) != 0 {
		t.Fatalf("a revoked Station claimed %+v", got)
	}
}

// An item whose lease ends with no claim left fails as lost; an item handed back is not counted and is claimable at once.
func TestAnItemLostTooOftenFailsAndOneHandedBackIsNotCounted(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	scope := a.org("acme")
	pool, code := a.poolAndCode(t, scope, "builders", nil, 1)
	st := a.claimer(t, code.Code)
	var item uuid.UUID
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		item, err = a.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool.ID, Kind: "test.step", Subject: uuid.New(), MaxAttempts: 2}, unwoken)
		return err
	})
	got := a.claim(t, scope, st, 1)
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return a.queue.Release(ctx, tx, scope, st, item, got[0].Fence)
	})
	for range 2 {
		if got = a.claim(t, scope, st, 1); len(got) != 1 {
			t.Fatalf("claimed %+v", got)
		}
		w.clk.Advance(a.queue.Limits().Lease + time.Second)
	}
	if got = a.claim(t, scope, st, 1); len(got) != 0 {
		t.Fatalf("a lost item was claimed: %+v", got)
	}
	if s := a.item(t, scope, item); s.State != "failed" || s.Outcome != "lost" || s.Attempts != 2 || s.Fence != 4 {
		t.Fatalf("item %+v", s)
	}
	for _, bad := range []stations.Item{{Kind: "test.step", Subject: uuid.New()}, {Pool: pool.ID, Kind: "Bad Kind", Subject: uuid.New()}, {Pool: pool.ID, Kind: "k"}, {Pool: pool.ID, Kind: "k", Subject: uuid.New(), Labels: []string{"A"}}, {Pool: pool.ID, Kind: "k", Subject: uuid.New()}} {
		after := stations.After(unwoken)
		if bad.Labels == nil && bad.Pool != uuid.Nil && bad.Subject != uuid.Nil && bad.Kind == "k" {
			after = nil // a good item with nowhere to register its wake
		}
		if err := try(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := a.queue.Enqueue(ctx, tx, scope, bad, after)
			return err
		}); !errors.Is(err, stations.ErrItem) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	w.clk.Advance(a.queue.Limits().Retention + time.Hour)
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		n, err := a.queue.Sweep(ctx, tx, scope)
		if n != 1 {
			t.Errorf("swept %d", n)
		}
		return err
	})
}

// Eight Stations claiming at once take every item exactly once: no item is claimed by two, and each is finished once.
func TestEightStationsClaimingAtOnceTakeEachItemOnce(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	scope := a.org("acme")
	pool, code := a.poolAndCode(t, scope, "builders", nil, 8)
	var claimers []uuid.UUID
	for range 8 {
		claimers = append(claimers, a.claimer(t, code.Code))
	}
	const items = 400
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		for range items {
			if _, err := a.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool.ID, Kind: "test.step", Subject: uuid.New()}, unwoken); err != nil {
				return err
			}
		}
		return nil
	})
	claimed, twice := drain(t, a, scope, claimers, 7)
	if twice != 0 || len(claimed) != items {
		t.Fatalf("%d claims of %d items, %d of an item claimed before", len(claimed), items, twice)
	}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		for _, id := range claimed {
			st, err := a.queue.Get(ctx, tx, scope, id)
			if err != nil {
				return err
			}
			if st.State != "succeeded" || st.Fence != 1 {
				t.Errorf("item %s ended %+v", id, st)
			}
		}
		return nil
	})
}

// drain has the Stations claim at once, each in a loop of claim-and-finish transactions of want items, until none is left. It
// returns every item claimed, in no order, and how many claims took an item already claimed.
func drain(tb testing.TB, a *server, scope tenancy.Scope, claimers []uuid.UUID, want int) (claimed []uuid.UUID, twice int) {
	return drainWith(tb, a, scope, claimers, want, true)
}

// drainWith is drain, finishing what each claim took in its transaction only when finish is set.
func drainWith(tb testing.TB, a *server, scope tenancy.Scope, claimers []uuid.UUID, want int, finish bool) (claimed []uuid.UUID, twice int) {
	var mu sync.Mutex
	seen := map[uuid.UUID]int{}
	var wg sync.WaitGroup
	for _, st := range claimers {
		wg.Go(func() {
			for {
				got, err := claimAndFinish(tb, a, scope, st, want, finish)
				if err != nil {
					tb.Error(err)
					return
				}
				if len(got) == 0 {
					return
				}
				mu.Lock()
				for _, c := range got {
					if seen[c.Item]++; seen[c.Item] > 1 {
						twice++
					}
					claimed = append(claimed, c.Item)
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return claimed, twice
}

// claimAndFinish claims up to want items for the Station and, when finish is set, finishes each, in one transaction.
func claimAndFinish(tb testing.TB, a *server, scope tenancy.Scope, st uuid.UUID, want int, finish bool) ([]stations.Claim, error) {
	var got []stations.Claim
	err := wall.InOrg(asMemberOf(tb), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		if got, err = a.queue.Claim(ctx, tx, scope, stations.Claimer{Station: st}, want); err != nil || !finish {
			return err
		}
		for _, c := range got {
			if _, err = a.queue.Finish(ctx, tx, scope, st, c.Item, c.Fence, stations.OutcomeSucceeded, "ok"); err != nil {
				return err
			}
		}
		return nil
	})
	return got, err
}

// One Organization's Station never claims, renews or finishes another's items, even by naming their ids and fences: the queue reads
// and writes only rows of the transaction's own Organization.
func TestAStationOfOneOrganizationNeverReachesAnothersItems(t *testing.T) {
	w := newWorld(t)
	a := w.server()
	acme, globex := a.org("acme"), a.org("globex")
	acmePool, acmeCode := a.poolAndCode(t, acme, "builders", nil, 1)
	_, globexCode := a.poolAndCode(t, globex, "builders", nil, 1)
	acmeStation, globexStation := a.claimer(t, acmeCode.Code), a.claimer(t, globexCode.Code)
	item := a.enqueue(t, acme, acmePool.ID)
	if got := a.claim(t, globex, globexStation, 10); len(got) != 0 {
		t.Fatalf("another Organization's Station claimed %+v", got)
	}
	// The Station of acme, named in a transaction of globex, claims nothing of acme's.
	if got := a.claim(t, globex, acmeStation, 10); len(got) != 0 {
		t.Fatalf("a Station claimed through another Organization: %+v", got)
	}
	got := a.claim(t, acme, acmeStation, 10)
	if len(got) != 1 {
		t.Fatalf("claimed %+v", got)
	}
	if err := try(t, globex, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := a.queue.Finish(ctx, tx, globex, acmeStation, item, got[0].Fence, stations.OutcomeSucceeded, "ok")
		return err
	}); !errors.Is(err, stations.ErrFence) {
		t.Fatalf("a finish through another Organization: %v", err)
	}
	if err := try(t, globex, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := a.queue.Get(ctx, tx, globex, item)
		return err
	}); !errors.Is(err, stations.ErrNotFound) {
		t.Fatalf("another Organization read the item: %v", err)
	}
}
