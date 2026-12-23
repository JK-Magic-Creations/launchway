package blob_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// stored is the stored size of an object of n bytes of content, sealed in one chunk.
func stored(n int) int64 { return int64(n) + blob.HeaderSize + blob.TagSize }

// conserved checks that what is free, held and used is the limit, bytes and objects, whatever has been folded.
func conserved(t *testing.T, w *testWorld, scope tenancy.Scope, limit, objects int64) blob.Usage {
	t.Helper()
	u, err := w.Svc.Usage(w.Ctx(), scope)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.FreeBytes + u.HeldBytes + u.UsedBytes; got != limit {
		t.Errorf("free %d + held %d + used %d = %d, not the limit %d", u.FreeBytes, u.HeldBytes, u.UsedBytes, got, limit)
	}
	if got := u.FreeObjects + u.HeldObjects + u.UsedObjects; got != objects {
		t.Errorf("objects: free %d + held %d + used %d = %d, not %d", u.FreeObjects, u.HeldObjects, u.UsedObjects, got, objects)
	}
	return u
}

func setLimit(t testing.TB, w *testWorld, scope tenancy.Scope, bytes int64) {
	t.Helper()
	if err := w.Cell.SetLimit(t.Context(), scope.Organization(), tenancy.LimitStorageBytes, bytes); err != nil {
		t.Fatal(err)
	}
}

func TestTheByteLimitIsAHardCapWithItsOwnError(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	limit := 3*stored(1000) + 10
	setLimit(t, w, w.A, limit)
	p := blob.SessionParams{Kind: blob.KindSource, PlainSize: 1000}
	var sessions []blob.Session
	for range 3 {
		p.Holder = newHolder()
		s, err := w.Svc.CreateSession(ctx, w.A, p)
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, s)
	}
	p.Holder = newHolder()
	_, err := w.Svc.CreateSession(ctx, w.A, p)
	if !errors.Is(err, blob.ErrQuotaExceeded) || errors.Is(err, blob.ErrBusy) {
		t.Fatalf("the fourth session: %v", err)
	}
	conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	// Another Organization has its own limit.
	if _, err = w.Svc.CreateSession(ctx, w.B, p); err != nil {
		t.Errorf("B was refused for A's use: %v", err)
	}
	// Giving a session back makes room again, once the fold has applied the credit.
	if err = w.Svc.Abort(ctx, w.A, sessions[0].ID); err != nil {
		t.Fatal(err)
	}
	w.Settle(w.A)
	if _, err = w.Svc.CreateSession(ctx, w.A, p); err != nil {
		t.Errorf("after an abort and a fold: %v", err)
	}
	conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
}

func TestTheObjectLimitIsAHardCapToo(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.MaxObjectsPerOrg = blob.SliceCount }})
	w.PlaceAll(w.A, FSStore)
	var made int
	for range blob.SliceCount + 3 {
		_, err := w.Svc.CreateSession(w.Ctx(), w.A, blob.SessionParams{Kind: blob.KindLog, PlainSize: 1, Holder: newHolder()})
		if err == nil {
			made++
			continue
		}
		if !errors.Is(err, blob.ErrQuotaExceeded) {
			t.Fatalf("after %d sessions: %v", made, err)
		}
	}
	if made != blob.SliceCount {
		t.Errorf("%d sessions fit under a limit of %d objects", made, blob.SliceCount)
	}
}

func TestSessionsAtTheSameTimeCannotPassTheLimit(t *testing.T) {
	w := buildWorld(t, worldOptions{PoolSize: poolOf(40)})
	w.PlaceAll(w.A, FSStore)
	const fit, tries = 12, 48
	limit := fit*stored(1000) + 500
	setLimit(t, w, w.A, limit)
	var ok, exceeded, busy, other atomic.Int64
	var wg sync.WaitGroup
	for range tries {
		wg.Go(func() {
			_, err := w.Svc.CreateSession(w.Ctx(), w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1000, Holder: newHolder()})
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, blob.ErrQuotaExceeded):
				exceeded.Add(1)
			case errors.Is(err, blob.ErrBusy):
				busy.Add(1)
			default:
				other.Add(1)
				t.Errorf("a session: %v", err)
			}
		})
	}
	wg.Wait()
	t.Logf("%d made, %d over the limit, %d busy of %d", ok.Load(), exceeded.Load(), busy.Load(), tries)
	if ok.Load() > fit {
		t.Fatalf("%d sessions of %d bytes passed a limit that fits %d", ok.Load(), stored(1000), fit)
	}
	if ok.Load() == 0 {
		t.Error("no session was made")
	}
	u := conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	if u.HeldBytes != ok.Load()*stored(1000) || u.HeldObjects != ok.Load() {
		t.Errorf("held %d bytes in %d objects for %d sessions", u.HeldBytes, u.HeldObjects, ok.Load())
	}
	w.Settle(w.A)
	if u2 := conserved(t, w, w.A, limit, blob.DefaultMaxObjects); u2.Unfolded != 0 || u2.HeldBytes != u.HeldBytes {
		t.Errorf("after the fold %+v, before %+v", u2, u)
	}
}

// errBackOut ends a transaction that a test wants rolled back.
var errBackOut = errors.New("back out")

func TestAReservationNeverWaitsForOneAnotherRequestHolds(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()}); err != nil {
		t.Fatal(err)
	}
	// A request that holds every slice (it has taken from them and not committed yet), until the test lets it go.
	held, release := make(chan struct{}), make(chan struct{})
	holder := spawn.Go(ctx, "holder", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, w.A, tenancy.Options{}, func(txCtx context.Context, tx tenancy.Tx) error {
			rows, rerr := blobdb.New(tx).ReserveQuota(txCtx, blobdb.ReserveQuotaParams{OrgID: w.A.Organization().ID(), Bytes: 1, Objects: 1})
			if rerr != nil || len(rows) == 0 || !rows[0].Fits {
				return fmt.Errorf("the holding request: %v, %w", rows, rerr)
			}
			close(held)
			<-release
			return errBackOut
		})
	})
	<-held
	// The request looks again for a short time only: it is answered long before the deadline, which is under the lock timeout.
	bounded, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	_, during := w.Svc.CreateSession(bounded, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()})
	if longest := blob.LongestSliceWait(); longest != 508*time.Millisecond {
		t.Errorf("a request waits %s for a slice at the longest", longest)
	}
	close(release)
	if err := holder.Wait(ctx); !errors.Is(err, errBackOut) {
		t.Fatalf("the holding transaction was not rolled back: %v", err)
	}
	if !errors.Is(during, blob.ErrBusy) || errors.Is(during, blob.ErrQuotaExceeded) {
		t.Errorf("a request that finds every slice held: %v, want ErrBusy and not a quota error", during)
	}
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()}); err != nil {
		t.Errorf("after the other request ended: %v", err)
	}
}

func TestACommitSettlesWhatTheSessionHeld(t *testing.T) {
	w := newWorld(t)
	limit := int64(100_000)
	setLimit(t, w, w.A, limit)
	o := w.Upload(w.A, blob.KindSource, content(5000), 0)
	u := conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	if u.UsedBytes != o.Size || u.UsedObjects != 1 || u.HeldBytes != 0 || u.HeldObjects != 0 {
		t.Errorf("usage after the commit: %+v", u)
	}
	w.Settle(w.A)
	if u2 := conserved(t, w, w.A, limit, blob.DefaultMaxObjects); u2.Unfolded != 0 || u2.UsedBytes != o.Size {
		t.Errorf("usage after the fold: %+v", u2)
	}
	if err := w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	if u3 := conserved(t, w, w.A, limit, blob.DefaultMaxObjects); u3.UsedBytes != o.Size {
		t.Errorf("a tombstoned object still holds its bytes in the store, so still counts: %+v", u3)
	}
}

func TestAChangeOfTheLimitReachesTheSlices(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	setLimit(t, w, w.A, 1_000_000)
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1000, Holder: newHolder()}); err != nil {
		t.Fatal(err)
	}
	w.Settle(w.A)
	setLimit(t, w, w.A, 2_000_000)
	w.Settle(w.A)
	conserved(t, w, w.A, 2_000_000, blob.DefaultMaxObjects)
	setLimit(t, w, w.A, 500_000)
	w.Settle(w.A)
	u := conserved(t, w, w.A, 500_000, blob.DefaultMaxObjects)
	if u.FreeBytes != 500_000-stored(1000) {
		t.Errorf("free %d after the limit went down", u.FreeBytes)
	}
	// A limit below what is used leaves nothing free and takes no more.
	setLimit(t, w, w.A, 100)
	w.Settle(w.A)
	if u2, err := w.Svc.Usage(ctx, w.A); err != nil || u2.FreeBytes != 0 {
		t.Errorf("free %d under a limit lower than the use: %v", u2.FreeBytes, err)
	}
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()}); !errors.Is(err, blob.ErrQuotaExceeded) {
		t.Errorf("a session under a limit lower than the use: %v", err)
	}
}

func TestUsageIsReadWithoutScanningTheObjects(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	for range 3 {
		w.Upload(w.A, blob.KindSource, content(100), 0)
	}
	u, err := w.Svc.Usage(ctx, w.A)
	if err != nil || u.UsedObjects != 3 || u.UsedBytes != 3*stored(100) {
		t.Fatalf("usage %+v, %v", u, err)
	}
	if other, oerr := w.Svc.Usage(ctx, w.B); oerr != nil || other != (blob.Usage{}) {
		t.Errorf("an Organization that has used nothing: %+v, %v", other, oerr)
	}
}

func poolOf(n int32) wall.Pool { return wall.Pool{MaxConns: n} }
