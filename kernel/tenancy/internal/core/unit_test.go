package core

import (
	"context"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
)

// A transaction bound for a unit of work says so to the function it runs, for that transaction only, and the database refuses
// its commit when it wrote a row behind the wall and recorded nothing; a transaction bound for other work is not checked.
func TestATransactionBoundForAUnitIsCheckedAtItsCommit(t *testing.T) {
	w := newWorld(t)
	for _, unit := range []bool{true, false} {
		err := InOrg(t.Context(), OrgScope(w.a), Options{Unit: unit}, func(ctx context.Context, tx Tx) error {
			if CheckedUnit(ctx, tx) != unit || CheckedUnit(ctx, nil) || CheckedUnit(context.WithValue(ctx, unitKey{}, nil), tx) {
				t.Errorf("bound with Unit %v: says it is checked %v", unit, CheckedUnit(ctx, tx))
			}
			_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: "unrecorded"})
			return err
		})
		tables, refused := Unrecorded(err)
		if refused != unit || (unit && !slices.Contains(tables, "fixture.widgets")) {
			t.Errorf("bound with Unit %v: refused %v (%v): %v", unit, refused, tables, err)
		}
	}
}

// The definitions the start-up check compares with are the ones the database holds: the triggers kernel.wall gave a table, as
// the database prints them, and the bodies of the three functions of the check at commit.
func TestTheDefinitionsOfTheWallAreTheDatabases(t *testing.T) {
	w := newWorld(t)
	want := WallTriggers("fixture.widgets", "fixture.widgets", true)
	var got []WallTrigger
	err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
		rows, err := tx.Query(ctx, `SELECT tgname, pg_get_triggerdef(oid) FROM pg_trigger
			WHERE tgrelid = 'fixture.widgets'::regclass AND NOT tgisinternal AND tgname LIKE 'unit\_%' ORDER BY tgname`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var tr WallTrigger
			if err = rows.Scan(&tr.Name, &tr.Definition); err != nil {
				return err
			}
			got = append(got, tr)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the triggers of the wall: the database holds %v, the definitions say %v", got, want)
	}
	bodies, err := UnitFunctions()
	if err != nil || len(bodies) != 3 {
		t.Errorf("the functions of the check at commit: %d bodies, %v", len(bodies), err)
	}
	if RecordMark == "" {
		t.Error("no definition of the mark of the ledger's record")
	}
}
