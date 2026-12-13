package tenancy_test

import (
	"context"
	"embed"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// noTrailMonths is a source of migrations that detaches every month of the installation's trail (see the file).
//
//go:embed testdata/notrail/*.sql
var noTrailMonths embed.FS

// cellOn makes a cell on the database of appURL, with the configuration tune changes.
func cellOn(t *testing.T, appURL string, tune func(cfg *admin.Config)) (*admin.Cell, error) {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: appURL, LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cfg := admin.Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))}
	if tune != nil {
		tune(&cfg)
	}
	return admin.New(cfg)
}

// The tables that only grow, as the tenancy part hands them on, are the data layer's pinned list, and each is a table of the
// database: the ledger of the Organizations, its sealed side and the installation's trail.
func TestTheTablesThatOnlyGrowAreThePinnedList(t *testing.T) {
	want := []string{"kernel.cell_entries", "kernel.record_entries", "kernel.record_private"}
	got := tenancy.AppendOnlyTables()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("the tables that only grow are %v, want %v", got, want)
	}
	cell, err := cellOn(t, testlib.DatabaseURL(t, fixture.Source()), nil)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := cell.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range got {
		if !slices.ContainsFunc(tables, func(tb admin.Table) bool { return tb.Schema+"."+tb.Name == name && !tb.CanDelete }) {
			t.Errorf("%s is not a table the application cannot delete from", name)
		}
	}
}

// A pool given for the erasure of the ledger that was not opened on the erase login is refused when the cell is made: one on the
// application login, one on the read login, and one on the erase login opened as an ordinary pool rather than by OpenErase.
func TestACellRefusesAnErasePoolThatIsNotTheEraseLogins(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source())
	for name, url := range map[string]string{
		"the application": appURL, "the read login": testlib.ReadURL(t, appURL), "the erase login opened as an ordinary pool": testlib.EraseURL(t, appURL),
	} {
		other, err := data.Open(t.Context(), data.Config{URL: url})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(other.Close)
		if _, err = cellOn(t, appURL, func(cfg *admin.Config) { cfg.ErasePool = other }); !errors.Is(err, admin.ErrNoErasePool) {
			t.Errorf("a cell with %s as its erase pool: %v", name, err)
		}
	}
}

// The answers about a refusal of the database, each from the error's code: a duplicate is a violation and nothing else, a value
// a CHECK refuses is a refused value, and a row no partition takes is a violation and a missing partition, never a refused value.
// An error that is not the database's is none of them.
func TestTheAnswersAboutARefusalOfTheDatabase(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source(), data.Source{Name: "notrail", FS: noTrailMonths, Dir: "testdata/notrail"})
	cell, err := cellOn(t, appURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, noMonth := cell.Create(t.Context(), admin.CreateParams{Slug: "no-month", Name: "No month"})

	healthy, err := cellOn(t, testlib.DatabaseURL(t, fixture.Source()), nil)
	if err != nil {
		t.Fatal(err)
	}
	org, err := healthy.Create(t.Context(), admin.CreateParams{Slug: "answers", Name: "Answers"})
	if err != nil {
		t.Fatal(err)
	}
	scope := admin.OrgScope(org)
	widget := func(id uuid.UUID, name string) error {
		return tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, werr := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org.ID(), ID: id, Name: name})
			return werr
		})
	}
	id := uuid.Must(uuid.NewV7())
	if err = widget(id, "first"); err != nil {
		t.Fatal(err)
	}
	duplicate := widget(id, "again")
	refused := widget(uuid.Must(uuid.NewV7()), strings.Repeat("x", 101))

	for name, c := range map[string]struct {
		err                               error
		violation, refusedValue, noPartit bool
	}{
		"a duplicate":               {duplicate, true, false, false},
		"a value a CHECK refuses":   {refused, true, true, false},
		"a month with no partition": {noMonth, true, false, true},
		"not the database's":        {errors.New("x"), false, false, false},
	} {
		if tenancy.IsViolation(c.err) != c.violation || tenancy.IsRefusedValue(c.err) != c.refusedValue || tenancy.IsNoPartition(c.err) != c.noPartit {
			t.Errorf("%s: violation %v, refused value %v, no partition %v; want %v, %v, %v (%v)", name,
				tenancy.IsViolation(c.err), tenancy.IsRefusedValue(c.err), tenancy.IsNoPartition(c.err), c.violation, c.refusedValue, c.noPartit, c.err)
		}
	}
	if !errors.Is(noMonth, admin.ErrTrailHasNoMonth) || tenancy.IsIdleInTransaction(noMonth) {
		t.Errorf("the refusal of a month with no partition: %v", noMonth)
	}
}

// A participant refuses with Refused: the error is the refusal and keeps the reason it was given; with no reason it is the
// refusal alone.
func TestRefusedIsTheRefusalAndKeepsItsReason(t *testing.T) {
	reason := errors.New("a hold")
	if err := tenancy.Refused(reason); !errors.Is(err, tenancy.ErrDeletionRefused) || !errors.Is(err, reason) {
		t.Errorf("a refusal with a reason: %v", err)
	}
	if err := tenancy.Refused(nil); !errors.Is(err, tenancy.ErrDeletionRefused) {
		t.Errorf("a refusal with no reason: %v", err)
	}
}
