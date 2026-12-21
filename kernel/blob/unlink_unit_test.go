package blob_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A module lets go of an object in its own unit: when the unit fails after it (a purge's page fails before its rows are removed), the
// reference stays, and when the unit is run again the reference is removed once and one entry says so; a third run removes nothing and records
// nothing, so a page that is run again never lets go of an object twice.
func TestAnUnlinkInAUnitThatFailsLaterRemovesNothingAndTheRerunRemovesItOnce(t *testing.T) {
	w := newWorld(t)
	units := worktest.Units{Module: "image", Recorder: w.Ledger.rec, Checker: wall.Checker(t, w.Cell)}
	record := uuid.New()
	held := blob.Holder{Name: "image", ID: record}
	o, err := w.TryUpload(w.Ctx(), w.A, blob.KindArtifact, content(1000), 0, held)
	if err != nil {
		t.Fatal(err)
	}
	unlink := func(then error) error {
		return units.Do(w.Ctx(), w.A, false, func(ctx context.Context, u *work.Unit) error {
			if uerr := w.Svc.Units().UnlinkIn(ctx, u, o.ID, blob.Holder{Name: "image", ID: record}); uerr != nil {
				return uerr
			}
			return then
		})
	}
	unlinked := func() int { return w.Ledger.Count(t, blob.KindObjectUnlinked, w.A) }
	boom := errors.New("the unit failed after the release")
	if err = unlink(boom); !errors.Is(err, boom) || unlinked() != 0 {
		t.Fatalf("a unit that failed after the release: %v, %d entries of a release", err, unlinked())
	}
	if err = unlink(nil); err != nil || unlinked() != 1 {
		t.Fatalf("the unit run again: %v, %d entries of a release, want one", err, unlinked())
	}
	if err = unlink(nil); err != nil || unlinked() != 1 {
		t.Fatalf("the unit run a third time: %v, %d entries of a release, want one", err, unlinked())
	}
}
