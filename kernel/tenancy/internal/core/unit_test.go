package core

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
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

// The definitions the start-up check compares the database with are the data layer's, handed through this part unchanged (the
// start-up check's own tests in kernel/work compare them with what the database holds).
func TestTheDefinitionsOfTheWallAreTheDataLayers(t *testing.T) {
	for _, leaf := range []bool{true, false} {
		if got, want := WallTriggers("fixture.widgets", "fixture.widgets", leaf), data.WallTriggers("fixture.widgets", "fixture.widgets", leaf); len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("the triggers of the wall, leaf %v: %v, want %v", leaf, got, want)
		}
	}
	files, lerr := data.Load(data.KernelSource())
	if lerr != nil {
		t.Fatal(lerr)
	}
	var all []int32
	for _, m := range files {
		all = append(all, m.Version)
	}
	schema, err := KernelSchemaOf(all)
	if err != nil {
		t.Fatal(err)
	}
	dataSchema, err := data.KernelSchemaOf(all)
	if err != nil {
		t.Fatal(err)
	}
	got, err := schema.UnitFunctions()
	want, werr := dataSchema.UnitFunctions()
	if err != nil || werr != nil || len(want) == 0 || !maps.Equal(got, want) {
		t.Errorf("the functions of the check at commit: %v, %v", err, werr)
	}
	if RecordMark != data.RecordMark {
		t.Error("the mark of the ledger's record is not the data layer's")
	}
}
