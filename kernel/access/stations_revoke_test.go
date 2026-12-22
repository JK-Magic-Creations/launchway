package access_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"runtime"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// racer is a Station with an item, and the transactions of the operations that race its revocation.
type racer struct {
	f       *apiWorld
	st      *station
	p       api.Principal
	item    uuid.UUID
	station uuid.UUID
}

func newRacer(t *testing.T) *racer {
	t.Helper()
	f := newAPIWorld(t, wall.Pool{})
	st := f.join(f.issue(f.owner, "acme", f.pool.ID, nil, 2).Code)
	p, ok := f.s.authenticates(t, f.request(st, "GET", claimsPath+"?wait=0", nil))
	if !ok {
		t.Fatal("the Station was refused")
	}
	return &racer{f: f, st: st, p: p, item: f.enqueue(f.pool.ID), station: st.joined.Station}
}

// revoke revokes the Station in a transaction of its own and returns its error.
func (r *racer) revoke() error {
	return wall.InOrg(asMemberOf(r.f.t), r.f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return r.f.s.svc.RevokeStation(ctx, tx, r.f.scope, r.station)
	})
}

// operateThenRevoke runs op in a transaction and, while it holds the Station's row, starts the revocation: which must wait for it
// (the database says a session waits for a lock). op's transaction then ends, and the revocation finishes.
func (r *racer) operateThenRevoke(op func(ctx context.Context, tx tenancy.Tx) error) error {
	t := r.f.t
	held, proceed := make(chan struct{}), make(chan struct{})
	opDone := make(chan error, 1)
	go func() {
		opDone <- wall.InOrg(asMemberOf(t), r.f.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if err := op(ctx, tx); err != nil {
				return err
			}
			close(held)
			<-proceed
			return nil
		})
	}()
	select {
	case <-held:
	case err := <-opDone:
		t.Fatalf("the operation ended before it could hold the Station: %v", err)
	}
	revoked := make(chan error, 1)
	go func() { revoked <- r.revoke() }()
	watch := testlib.Watch(t, r.f.w.url)
	for !watch.LockWaiting(t.Context()) {
		select {
		case err := <-revoked:
			t.Errorf("the revocation did not wait for the operation that holds the Station: %v", err)
			close(proceed)
			if oerr := <-opDone; oerr != nil {
				t.Errorf("the operation: %v", oerr)
			}
			return err
		default:
		}
		runtime.Gosched()
	}
	close(proceed)
	if err := <-opDone; err != nil {
		t.Fatalf("the operation: %v", err)
	}
	return <-revoked
}

// A claim in a transaction that holds the Station's row makes the revocation wait; the claim commits its lease, and the revocation,
// which then sees it, makes the item claimable at once under a larger fence, so the claim's holder can do nothing with it. A claim
// that comes after the revocation is refused in its own transaction and leases nothing.
func TestARevocationWaitsForAClaimAndReleasesWhatItLeasedAndANextClaimIsRefused(t *testing.T) {
	r := newRacer(t)
	var got []stations.Claim
	err := r.operateThenRevoke(func(ctx context.Context, tx tenancy.Tx) error {
		var cerr error
		got, cerr = r.f.s.svc.ClaimInForTest(ctx, tx, r.f.scope, r.p, 1)
		return cerr
	})
	if err != nil || len(got) != 1 || got[0].Item != r.item {
		t.Fatalf("the claim %v and the revocation %v", got, err)
	}
	state := r.f.s.item(t, r.f.scope, r.item)
	if state.State != "queued" || state.Fence != got[0].Fence+1 {
		t.Errorf("the item after the revocation is %+v: want it released under a larger fence than the claim's %d", state, got[0].Fence)
	}
	other := r.f.join(r.f.issue(r.f.owner, "acme", r.f.pool.ID, nil, 1).Code)
	if again := r.f.claimed(other); again.Item != r.item || again.Fence <= state.Fence {
		t.Errorf("another Station claimed %+v after the revocation, want the item under a fence above %d", again, state.Fence)
	}
	write(t, r.f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, cerr := r.f.s.svc.ClaimInForTest(ctx, tx, r.f.scope, r.p, 1); !errors.Is(cerr, api.ErrUnauthenticated) {
			t.Errorf("a claim after the revocation: %v", cerr)
		}
		return nil
	})
}

// A claim that comes after the revocation leases nothing.
func TestAClaimAfterARevocationLeasesNothing(t *testing.T) {
	r := newRacer(t)
	if err := r.revoke(); err != nil {
		t.Fatal(err)
	}
	write(t, r.f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := r.f.s.svc.ClaimInForTest(ctx, tx, r.f.scope, r.p, 1); !errors.Is(err, api.ErrUnauthenticated) {
			t.Errorf("a claim after the revocation: %v", err)
		}
		return nil
	})
	if state := r.f.s.item(t, r.f.scope, r.item); state.State != "queued" || state.Fence != 0 {
		t.Errorf("the item is %+v after a refused claim", state)
	}
}

// A renewal in a transaction that holds the Station's row makes the revocation wait, and after the revocation the old holder's
// renewal is refused by the fence; a renewal that comes after the revocation is refused in its own transaction and moves nothing:
// the item is claimable at once, not at the end of a lease the revoked Station extended.
func TestARevocationRacingARenewalLeavesTheItemClaimableAtOnce(t *testing.T) {
	r := newRacer(t)
	held := r.f.claimed(r.st)
	err := r.operateThenRevoke(func(ctx context.Context, tx tenancy.Tx) error {
		_, rerr := r.f.s.svc.RenewInForTest(ctx, tx, r.f.scope, r.p, r.item, held.Fence)
		return rerr
	})
	if err != nil {
		t.Fatal(err)
	}
	before := r.f.s.item(t, r.f.scope, r.item)
	write(t, r.f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, rerr := r.f.s.svc.RenewInForTest(ctx, tx, r.f.scope, r.p, r.item, held.Fence); !errors.Is(rerr, api.ErrUnauthenticated) {
			t.Errorf("a renewal after the revocation: %v", rerr)
		}
		return nil
	})
	if before.Fence != held.Fence+1 || r.f.s.item(t, r.f.scope, r.item) != before {
		t.Errorf("the item after the revocation: %+v, then %+v", before, r.f.s.item(t, r.f.scope, r.item))
	}
	other := r.f.join(r.f.issue(r.f.owner, "acme", r.f.pool.ID, nil, 1).Code)
	if again := r.f.claimed(other); again.Item != r.item {
		t.Errorf("another Station claimed %+v, want the item at once", again)
	}
}

// A Station moved to another key is refused in the transaction of an item's mutation, as a revoked one is.
func TestAStationMovedToAnotherKeyIsRefusedInTheTransactionOfAnItemsMutation(t *testing.T) {
	r := newRacer(t)
	held := r.f.claimed(r.st)
	newPub, newKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if rr := r.f.rotate(r.st, newPub, newKey); rr.status != 200 {
		t.Fatalf("the rotation: %d %s", rr.status, rr.body)
	}
	write(t, r.f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		if _, rerr := r.f.s.svc.RenewInForTest(ctx, tx, r.f.scope, r.p, r.item, held.Fence); !errors.Is(rerr, api.ErrUnauthenticated) {
			t.Errorf("a renewal under the key the Station was accepted with, after its rotation: %v", rerr)
		}
		return nil
	})
}
