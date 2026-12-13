package blob_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func TestTheSweepWaitsForTheBlobPartAndDeletesNoRowUntilTheBytesAreGone(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	scope := w.NewOrg("deleteme")
	fillOrg(t, w, scope)
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(w.Op(), id); err != nil {
		t.Fatal(err)
	}
	// Few objects per call: the part erases a bounded amount, so the sweep says who it waits for until the bytes are gone.
	waited := false
	for range 40 {
		res, err := w.Cell.Sweep(w.Op(), id, admin.SweepOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Waiting != "" {
			waited = true
			if res.Removed != 0 {
				t.Fatalf("rows were deleted (%d) while %s had bytes left", res.Removed, res.Waiting)
			}
			if res.Waiting != blob.ParticipantName {
				t.Fatalf("the sweep waits for %q", res.Waiting)
			}
		}
		if res.Done {
			break
		}
		w.Clock.Advance(w.Svc.ErasureFence())
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Fatalf("%d files of the deleted Organization are left in the store", n)
	}
	if !w.KeysGone.Destroyed(id) {
		t.Error("the keys of the Organization were not destroyed")
	}
	_ = waited
	got, err := w.Cell.GetByID(t.Context(), id)
	if err != nil || got.State() != tenancy.Deleted {
		t.Errorf("the Organization after the sweeps: %v, %v", got.State(), err)
	}
}

func TestAnActiveHoldOfAnyKindRefusesTheDeletionOfTheOrganizationAndSurvives(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := w.Ctx()
	scope := w.NewOrg("heldthrough")
	o := fillOrg(t, w, scope)
	if err := runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, scope, o.ID, hold("case"))
	}); err != nil {
		t.Fatal(err)
	}
	_, err := w.Cell.BeginDeletion(w.Op(), scope.Organization().ID())
	if !errors.Is(err, tenancy.ErrDeletionRefused) || !errors.Is(err, blob.ErrOrganizationHeld) {
		t.Fatalf("deleting an Organization with an active hold: %v", err)
	}
	if got, gerr := w.Cell.GetByID(ctx, scope.Organization().ID()); gerr != nil || got.State() != tenancy.Active {
		t.Fatalf("the Organization after the refusal: %v, %v", got.State(), gerr)
	}
	if _, err = w.Svc.Get(ctx, scope, o.ID); err != nil {
		t.Errorf("the held object after the refusal: %v", err)
	}
	if err = runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, scope, o.ID, hold("case"))
	}); err != nil {
		t.Fatal(err)
	}
	sweepAll(t, w, scope) // lifted: the deletion goes through
}

// holdOpen runs fn inside a transaction of the Organization that commits when release is closed.
func holdOpen(ctx context.Context, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) (ready, release chan struct{}, done *spawn.Task) {
	ready, release = make(chan struct{}), make(chan struct{})
	done = spawn.Go(ctx, "open", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(txCtx context.Context, tx tenancy.Tx) error {
			err := fn(txCtx, tx)
			close(ready)
			if err != nil {
				return err
			}
			<-release
			return nil
		})
	})
	return ready, release, done
}

// A hold in a request that is still running when the deletion begins: the deletion waits for the request to commit and then sees the
// hold, and is refused.
func TestAHoldPlacedWhileTheDeletionBeginsEitherCommitsFirstAndRefusesItOrIsRefusedGone(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	ctx := w.Ctx()
	scope := w.NewOrg("raceone")
	o := fillOrg(t, w, scope)
	id := scope.Organization().ID()

	watch := testlib.Watch(t, w.AppURL)
	ready, release, task := holdOpen(ctx, scope, func(txCtx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(txCtx, tx, scope, o.ID, hold("open"))
	})
	<-ready
	ended := make(chan struct{})
	deletion := spawn.Go(w.Op(), "begin-deletion", func(ctx context.Context) error {
		defer close(ended)
		_, err := w.Cell.BeginDeletion(ctx, id)
		return err
	})
	// The deletion waits for the Organization's lock, which the open request holds: the database says a session waits.
	for !watch.LockWaiting(ctx) {
		select {
		case <-ended:
			close(release)
			t.Fatalf("the deletion ended while the request held the Organization's lock: %v", deletion.Wait(ctx))
		default:
		}
	}
	close(release) // the hold commits; the deletion that was waiting for the Organization's lock now sees it
	if err := task.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := deletion.Wait(ctx); !errors.Is(err, blob.ErrOrganizationHeld) {
		t.Fatalf("a deletion that began while a hold was being placed: %v", err)
	}
	if got, err := w.Cell.GetByID(ctx, id); err != nil || got.State() != tenancy.Active {
		t.Fatalf("the Organization after the refusal: %v, %v", got.State(), err)
	}

	// The other order: the deletion begins first, and every door is closed after it.
	if err := runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, scope, o.ID, hold("open"))
	}); err != nil {
		t.Fatal(err)
	}
	sess, err := w.Svc.CreateSession(ctx, scope, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 100, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, scope, sess, content(100)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Cell.BeginDeletion(w.Op(), id); err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, scope, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, scope, o.ID, hold("late"))
	}); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("a hold placed after the deletion began: %v", err)
	}
	if _, err = w.Svc.CreateSession(ctx, scope, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 5, Holder: newHolder()}); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("an upload begun after the deletion began: %v", err)
	}
	if _, err = w.Svc.Commit(ctx, scope, sess.ID); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("the commit of an upload that was open when the deletion began: %v", err)
	}
}
