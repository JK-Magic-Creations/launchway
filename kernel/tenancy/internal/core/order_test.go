package core

import (
	"embed"
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

//go:embed testdata/keyorder
var orderTables embed.FS

//go:embed testdata/rings
var circleTables embed.FS

//go:embed testdata/restrict
var restrictTables embed.FS

func orderCell(t *testing.T, name string, fsys embed.FS) (*Cell, string) {
	t.Helper()
	url := testlib.DatabaseURL(t, fixture.Source(), data.Source{Name: name, FS: fsys, Dir: "testdata/" + name})
	pool, err := data.Open(t.Context(), data.Config{URL: url, LockTimeout: 400 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return cellOn(t, pool, "c1"), url
}

// Rows that refer go before the rows they refer to, whatever the tables are called: across tables, within a tree of one table
// (whose younger rows may have the older ids) and around a circle whose checks are put off. Another Organization keeps its rows.
func TestTheSweepEmptiesTablesInTheOrderOfTheirKeys(t *testing.T) {
	c, url := orderCell(t, "keyorder", orderTables)
	gone, kept := mustCreate(t, c, "gone"), mustCreate(t, c, "kept")
	rows := testlib.NewOrgRows(t, url, "fixture.")
	rows.Fill(t, gone.ID())
	rows.Fill(t, kept.ID())
	before := rows.Count(t, kept.ID())
	if _, err := c.BeginDeletion(t.Context(), gone.ID()); err != nil {
		t.Fatal(err)
	}
	// One row to a batch: a batch could not end with a row referring to one already removed.
	res, err := c.Sweep(t.Context(), gone.ID(), SweepOptions{BatchSize: 1})
	if err != nil || !res.Done {
		t.Fatalf("the sweep: %+v, %v", res, err)
	}
	if left := rows.Count(t, gone.ID()); slices.ContainsFunc(slices.Collect(maps.Values(left)), func(n int) bool { return n != 0 }) {
		t.Errorf("left of the deleted Organization: %v", left)
	}
	if after := rows.Count(t, kept.ID()); !maps.Equal(before, after) || after["fixture.trees"] != 2 {
		t.Errorf("the other Organization holds %v, had %v", after, before)
	}
}

// A schema the sweep cannot empty is refused before the deletion begins, and, for one that began before the schema changed, before
// anything is erased.
func TestADeletionThatCannotFinishDestroysNothing(t *testing.T) {
	rings := data.Source{Name: "rings", FS: circleTables, Dir: "testdata/rings"}
	var calls []string
	w := worldWith(t, &part{name: "keys", calls: &calls})
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	// An update of the server brings tables the sweep cannot empty.
	if _, err := data.Migrate(t.Context(), data.MigrateConfig{URL: testlib.OwnerURL(t, w.url), Logins: testlib.Logins(), Clock: clock.NewFake(time.Unix(0, 0))},
		fixture.Source(), rings); err != nil {
		t.Fatal(err)
	}
	calls = nil
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if !errors.Is(err, ErrCannotSweep) || res.Done || res.Removed != 0 || len(calls) != 0 {
		t.Errorf("a sweep with a circle: %+v, %v, the participants were asked %v", res, err, calls)
	}
	_, err = w.cell.BeginDeletion(t.Context(), w.b.ID())
	got, gerr := w.cell.GetByID(t.Context(), w.b.ID())
	if !errors.Is(err, ErrCannotSweep) || gerr != nil || got.State() != Active || len(calls) != 0 {
		t.Errorf("beginning a deletion with a circle: %v; then %v, %v; the participants were asked %v", err, got.State(), gerr, calls)
	}
}

// PostgreSQL checks ON DELETE RESTRICT at once even in a key that says it is deferred, so a circle with one is refused.
func TestACircleWithARestrictingKeyIsRefused(t *testing.T) {
	c, _ := orderCell(t, "restrict", restrictTables)
	o := mustCreate(t, c, "stuck")
	if _, err := c.BeginDeletion(t.Context(), o.ID()); !errors.Is(err, ErrCannotSweep) {
		t.Errorf("beginning a deletion with a restricting circle: %v", err)
	}
}

func TestSweepOrder(t *testing.T) {
	tables := []Table{{Schema: "s", Name: "a"}, {Schema: "s", Name: "b"}, {Schema: "s", Name: "c"}, {Schema: "s", Name: "d"}}
	key := func(child, parent string) foreignKey {
		return foreignKey{name: child + parent, child: "s." + child, parent: "s." + parent}
	}
	cascade := func(child, parent string) foreignKey {
		k := key(child, parent)
		k.cascades = true
		return k
	}
	for name, c := range map[string]struct {
		keys []foreignKey
		want []string
	}{
		"no keys":                           {nil, []string{"a", "b", "c", "d"}},
		"children first":                    {[]foreignKey{key("c", "a"), key("d", "c")}, []string{"b", "d", "c", "a"}},
		"a cascade orders too":              {[]foreignKey{cascade("d", "a")}, []string{"b", "c", "d", "a"}},
		"a cascade does not close a circle": {[]foreignKey{key("a", "b"), cascade("b", "a")}, []string{"a", "b", "c", "d"}},
		"a key to or from an unknown table": {[]foreignKey{key("a", "x"), key("x", "a")}, []string{"a", "b", "c", "d"}},
		"a table that cascades to itself":   {[]foreignKey{cascade("a", "a")}, []string{"a", "b", "c", "d"}},
		"a deferred circle, after what names it": {[]foreignKey{
			{name: "ab", child: "s.a", parent: "s.b", deferred: true}, {name: "ba", child: "s.b", parent: "s.a", deferred: true}, key("d", "b"),
		}, []string{"c", "d", "a+b"}},
	} {
		steps, err := sweepOrder(tables, c.keys)
		var got []string
		for _, s := range steps {
			names := ""
			for _, tb := range s.tables {
				names += "+" + tb.Name
			}
			got = append(got, names[1:])
		}
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, %v, want %v", name, got, err, c.want)
		}
	}
}
