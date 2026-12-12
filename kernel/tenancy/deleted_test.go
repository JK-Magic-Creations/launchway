package tenancy_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const farewell entry.Kind = "tenancy.test.farewell"

// untouchedBySweep lists the tables with an Organization column that the sweep does not visit: the ones the application login
// cannot delete from.
func untouchedBySweep(t *testing.T, cell *admin.Cell) []string {
	t.Helper()
	tables, err := cell.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tb := range tables {
		if tb.HasScope && !tb.CanDelete {
			out = append(out, tb.Schema+"."+tb.Name)
		}
	}
	slices.Sort(out)
	return out
}

// A deleted Organization holds no row except in the tables that only ever grow, which the application cannot delete from and
// the sweep therefore leaves alone. Those are the tables of the ledger; nobody reads them through the door once it is deleted.
func TestADeletedOrganizationHoldsNoRowExceptInTheTablesThatOnlyGrow(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: appURL, LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	clk := clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	org, err := cell.Create(t.Context(), admin.CreateParams{Slug: "leaving", Name: "Leaving"})
	if err != nil {
		t.Fatal(err)
	}
	reg := entry.NewRegistry()
	if err = reg.Declare("tenancy", entry.Spec{Kind: farewell, Explain: "An Organization said goodbye."}); err != nil {
		t.Fatal(err)
	}
	rec, err := records.New(reg, entry.WithClock(clk))
	if err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(org)
	who := entry.WithActor(t.Context(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	err = tenancy.InOrg(who, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		id := uuid.Must(uuid.NewV7())
		if _, werr := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org.ID(), ID: id, Name: "w"}); werr != nil {
			return werr
		}
		return rec.Record(ctx, tx, scope, entry.Entry{Kind: farewell, Target: entry.Ref{Kind: "fixture.widget", ID: id}})
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cell.BeginDeletion(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	for done := false; !done; {
		res, serr := cell.Sweep(t.Context(), org.ID(), admin.SweepOptions{})
		if serr != nil {
			t.Fatal(serr)
		}
		done = res.Done
	}
	// The sweep deletes as the application login, so what it leaves is exactly the tables that login cannot delete from.
	want := []string{"kernel.record_entries", "kernel.record_private"}
	if got := untouchedBySweep(t, cell); !slices.Equal(got, want) {
		t.Errorf("the sweep leaves the rows of %v, want only %v", got, want)
	}
	// Nobody reads what stays through the door: it refuses an Organization that is deleted.
	err = tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, lerr := records.List(ctx, tx, scope, records.Query{})
		return lerr
	})
	if !errors.Is(err, tenancy.ErrGone) && !errors.Is(err, tenancy.ErrInvalidState) {
		t.Errorf("a read of the deleted Organization's ledger: %v", err)
	}
}
