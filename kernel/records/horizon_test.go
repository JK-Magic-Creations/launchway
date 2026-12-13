package records_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// horizonAt runs the check of the months ahead on a fresh database as if it were now.
func horizonAt(t *testing.T, scope tenancy.Scope, now time.Time) (h records.Horizon, err error) {
	t.Helper()
	ierr := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		h, err = records.CheckHorizon(ctx, tx, now)
		return nil
	})
	if ierr != nil {
		t.Fatal(ierr)
	}
	return h, err
}

// The months of the tables that only grow end at the same moment in all three (the end of November 2028, as the migrations make
// them). Six months or more ahead the server is ready and quiet; less than six it is ready and warns; less than three it is not ready.
func TestTheServerIsNotReadyWhenTheMonthsAheadRunShort(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "horizon")
	end := time.Date(2028, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		now        time.Time
		warn, fail bool
	}{
		"two years ahead":          {time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), false, false},
		"exactly six months ahead": {end.AddDate(0, -6, 0), false, false},
		"just under six months":    {end.AddDate(0, -6, 0).Add(time.Second), true, false},
		"exactly three months":     {end.AddDate(0, -3, 0), true, false},
		"just under three months":  {end.AddDate(0, -3, 0).Add(time.Second), true, true},
		"after the last month":     {end.AddDate(0, 1, 0), true, true},
	} {
		h, err := horizonAt(t, scope, c.now)
		if errors.Is(err, records.ErrHorizon) != c.fail || h.Warn != c.warn {
			t.Errorf("%s: warn %v, err %v; want warn %v, failed %v", name, h.Warn, err, c.warn, c.fail)
		}
		if !h.End.Equal(end) {
			t.Errorf("%s: the months end at %v in %s, want %v", name, h.End, h.Table, end)
		}
	}
}

// A table whose months are all gone (every partition detached) is not ready whatever the date.
func TestATableWithNoMonthIsNotReady(t *testing.T) {
	cell := wall.NewCell(t, wall.SourceOf("nomonths", module.Migrations{FS: noMonths, Dir: "testdata/nomonths"}))
	scope := wall.NewOrganization(t, cell, "no-months")
	h, err := horizonAt(t, scope, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, records.ErrHorizon) || h.Table != "kernel.record_entries" && h.Table != "kernel.record_private" {
		t.Errorf("no partition at all: %+v, %v", h, err)
	}
}

// The months the migrations make must run at least a year past the day the code is built, so that a release never ships with less.
// This test reads the real date on purpose (and is the only one that does): it goes red a year before the months end, which is the
// alarm that the next months must be added, by a migration or by the partition maintainer once it exists.
func TestTheMigrationsMakeMonthsAtLeastAYearAhead(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "a-year-ahead")
	today := time.Now()
	h, err := horizonAt(t, scope, today)
	if err != nil {
		t.Fatal(err)
	}
	if h.End.Before(today.AddDate(1, 0, 0)) {
		t.Errorf("the months of %s end at %v, less than a year from today: add the next months", h.Table, h.End)
	}
}

// Every server gets its Recorder from New, which checks the months ahead at the clock's time: fewer than three months left and
// there is no Recorder (the server cannot start); fewer than six and there is one, which says Warn; more and it is quiet. A later
// check, once a day while running, sees the clock move on.
func TestNewChecksTheMonthsAheadBeforeItHandsOutARecorder(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "new-horizon")
	end := time.Date(2028, 12, 1, 0, 0, 0, 0, time.UTC)
	newAt := func(now time.Time) (*records.Recorder, *clock.Fake, error) {
		reg := entry.NewRegistry()
		c := clock.NewFake(now)
		rec, err := records.New(t.Context(), reg, catalogIn(scope), entry.WithClock(c))
		return rec, c, err
	}
	if rec, _, err := newAt(end.AddDate(0, -3, 0).Add(time.Second)); !errors.Is(err, records.ErrHorizon) || rec != nil {
		t.Errorf("under three months ahead: %v, %v", rec, err)
	}
	rec, _, err := newAt(end.AddDate(0, -6, 0).Add(time.Second))
	if err != nil || !rec.Horizon().Warn || !rec.Horizon().End.Equal(end) {
		t.Fatalf("under six months ahead: %+v, %v", rec, err)
	}
	rec, c, err := newAt(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	if err != nil || rec.Horizon().Warn {
		t.Fatalf("two years ahead: %+v, %v", rec, err)
	}
	c.Set(end.AddDate(0, -5, 0))
	if h, cerr := rec.CheckHorizon(t.Context()); cerr != nil || !h.Warn || !rec.Horizon().Warn {
		t.Errorf("the daily check five months before the end: %+v, %v", h, cerr)
	}
	c.Set(end.AddDate(0, -2, 0))
	if _, cerr := rec.CheckHorizon(t.Context()); !errors.Is(cerr, records.ErrHorizon) {
		t.Errorf("the daily check two months before the end: %v", cerr)
	}
	failing := func(context.Context, func(ctx context.Context, tx tenancy.Tx) error) error { return errBroken }
	if _, err = records.New(t.Context(), entry.NewRegistry(), failing, entry.WithClock(clock.NewFake(end))); !errors.Is(err, errBroken) {
		t.Errorf("a catalogue that cannot be read: %v", err)
	}
}

// errBroken is the error of a catalogue that cannot be read.
var errBroken = errors.New("the catalogue cannot be read")
