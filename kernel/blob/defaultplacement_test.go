package blob_test

import (
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// defaultWorld is a world whose part places a kind on the filesystem store at its first write; nothing is placed by hand.
func defaultWorld(t *testing.T) *testWorld {
	t.Helper()
	return buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.DefaultStore = FSStore }})
}

// placementsOf are the placements of the Organization for the kind.
func (w *testWorld) placementsOf(t *testing.T, scope tenancy.Scope, kind string) []blob.Placement {
	t.Helper()
	all, err := w.Svc.Placements(w.Ctx(), scope)
	if err != nil {
		t.Fatal(err)
	}
	var out []blob.Placement
	for _, p := range all {
		if p.Kind == kind {
			out = append(out, p)
		}
	}
	return out
}

// The first write of a kind places it on the default store, once: two writers at once make one row and one entry, and the row is the
// Organization's own.
func TestTheFirstWriteOfAKindPlacesItOnTheDefaultStoreOnce(t *testing.T) {
	w := defaultWorld(t)
	org, other := w.org("fresh"), w.org("other")
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() {
			_, _, errs[i] = w.Svc.CreateGrowing(w.Ctx(), org, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	got := w.placementsOf(t, org, blob.KindLog)
	if len(got) != 1 || got[0].Store != FSStore || got[0].Generation != 1 || got[0].SealMode != blob.SealHosted {
		t.Fatalf("the placement: %+v", got)
	}
	if n := w.Ledger.Count(t, blob.KindPlacementSet, org); n != 1 {
		t.Errorf("%d entries say the kind was placed, want one", n)
	}
	if left := w.placementsOf(t, other, blob.KindLog); len(left) != 0 {
		t.Errorf("another Organization was placed too: %+v", left)
	}
}

// A placement someone set is the one a write uses, and it is not changed. An upload session places its kind as a growing object does.
func TestAPlacementThatWasSetWinsOverTheDefaultStore(t *testing.T) {
	w := defaultWorld(t)
	org := w.org("fresh")
	set, err := w.Svc.SetPlacement(w.Ctx(), org, blob.Placement{Kind: blob.KindLog, Store: SecondFS})
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := w.Svc.CreateGrowing(w.Ctx(), org, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
	if err != nil || g.ID == uuid.Nil {
		t.Fatal(err)
	}
	if got := w.placementsOf(t, org, blob.KindLog); len(got) != 1 || got[0].Store != SecondFS || got[0].Generation != set.Generation {
		t.Errorf("the placement that was set: %+v", got)
	}
	if _, err = w.Svc.CreateSession(w.Ctx(), org, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 10, Holder: newHolder()}); err != nil {
		t.Fatal(err)
	}
	if got := w.placementsOf(t, org, blob.KindArtifact); len(got) != 1 || got[0].Store != FSStore {
		t.Errorf("the placement an upload made: %+v", got)
	}
}

// With no default store a kind nobody placed cannot be written, and a default store that is not registered stops the part.
func TestWithNoDefaultStoreAKindNobodyPlacedIsRefused(t *testing.T) {
	w := newWorld(t)
	org := w.org("fresh")
	if _, _, err := w.Svc.CreateGrowing(w.Ctx(), org, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()}); !errors.Is(err, blob.ErrNoPlacement) {
		t.Errorf("a growing object: %v", err)
	}
	if _, err := w.Svc.CreateSession(w.Ctx(), org, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 10, Holder: newHolder()}); !errors.Is(err, blob.ErrNoPlacement) {
		t.Errorf("an upload: %v", err)
	}
	if got := w.placementsOf(t, org, blob.KindLog); len(got) != 0 {
		t.Errorf("a placement was made: %+v", got)
	}
}
