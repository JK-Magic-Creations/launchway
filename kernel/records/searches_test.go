package records_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The set of valid indexes holds exactly the indexes it was made of, and names the others.
func TestSearchesHoldTheirIndexesAndNameTheOthers(t *testing.T) {
	s := records.SearchesOf(records.TimeIndex, records.KindIndex, "not_an_index")
	if !s.Has(records.TimeIndex) || !s.Has(records.KindIndex) || s.Has(records.ActorIndex) || s.Has("not_an_index") {
		t.Errorf("%+v", s)
	}
	if got := records.AllSearches().Missing(); len(got) != 0 || got == nil {
		t.Errorf("all: missing %v", got)
	}
	if got := s.Missing(); slices.Contains(got, records.TimeIndex) || !slices.Contains(got, records.RequestIndex) || len(got) != 7 {
		t.Errorf("missing %v", got)
	}
	if (records.Searches{}).Has(records.TimeIndex) {
		t.Error("the zero value has an index")
	}
}

// The required indexes that are not valid are named apart from the search indexes the step after rollout builds.
func TestSearchesNameTheRequiredIndexesThatAreNotValid(t *testing.T) {
	s := records.SearchesOf(records.TimeIndex, records.KindIndex)
	if got := s.MissingRequired(); slices.Contains(got, records.TimeIndex) || slices.Contains(got, records.RequestIndex) || len(got) != 5 {
		t.Errorf("missing of the required %v", got)
	}
	if got := records.SearchesOf(records.RequiredIndexes()...).MissingRequired(); len(got) != 0 || got == nil {
		t.Errorf("all required: missing %v", got)
	}
}

// The watch reads the indexes when it is made, refuses to be made without one every read walks, and reads them again on each
// beat: an index dropped after the start is seen at the next one, and a reading that fails keeps what was held.
func TestTheWatchReadsTheIndexesAtTheStartAndOnEachBeat(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "watch")
	reg := entry.NewRegistry()
	declare(t, reg)
	var broken atomic.Bool
	errBroken := errors.New("the catalogue does not answer")
	catalog := func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		if broken.Load() {
			return errBroken
		}
		return catalogIn(scope)(ctx, fn)
	}
	rec, err := records.New(t.Context(), reg, catalog, entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	watch, err := rec.WatchSearches(t.Context())
	if err != nil || watch.Searches() != records.AllSearches() {
		t.Fatalf("at the start: %+v, %v", watch, err)
	}
	pacer := wait.NewFakePacer()
	type reading struct {
		before, after records.Searches
		err           error
	}
	readings := make(chan reading, 4)
	ctx, stop := context.WithCancel(t.Context())
	run := spawn.Go(ctx, "watch", func(ctx context.Context) error {
		return watch.Run(ctx, pacer, func(before, after records.Searches, err error) { readings <- reading{before, after, err} })
	})
	for pacer.Beats() == 0 {
		runtime.Gosched()
	}
	testlib.DropIndex(t, url, "kernel."+records.TargetIndex)
	pacer.Advance(records.SearchCheckEvery)
	r := <-readings
	if r.err != nil || r.before != records.AllSearches() || r.after.Has(records.TargetIndex) || watch.Searches() != r.after {
		t.Fatalf("the reading after the drop: %+v", r)
	}
	// A reading that fails keeps what was held and says why.
	broken.Store(true)
	pacer.Advance(records.SearchCheckEvery)
	if r = <-readings; !errors.Is(r.err, errBroken) || r.after != r.before || watch.Searches() != r.before {
		t.Errorf("a reading that failed: %+v", r)
	}
	broken.Store(false)
	stop()
	if err = run.Wait(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	// A watch is not made on a database without an index every read walks.
	if _, err = rec.WatchSearches(t.Context()); !errors.Is(err, records.ErrNoIndex) {
		t.Errorf("without %s: %v", records.TargetIndex, err)
	}
}
