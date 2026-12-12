package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestTablesListsEveryTableWithWhatTheSweepNeedsToKnow(t *testing.T) {
	w := newWorld(t)
	trail := len(eventsOf(t, w.cell))
	tables, err := w.cell.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]Table, len(tables))
	for _, tb := range tables {
		got[tb.Schema+"."+tb.Name] = tb
	}
	want := map[string]Table{
		"fixture.widgets":          {Schema: "fixture", Name: "widgets", HasScope: true, HasID: true, Walled: true, CanDelete: true},
		"kernel.organizations":     {Schema: "kernel", Name: "organizations", HasID: true, CanDelete: true},
		"kernel.schema_migrations": {Schema: "kernel", Name: "schema_migrations", HasID: true},
		// The tables that only ever grow: the application may not delete from them.
		"kernel.record_entries": {Schema: "kernel", Name: "record_entries", HasScope: true, HasID: true, Walled: true},
		"kernel.record_private": {Schema: "kernel", Name: "record_private", HasScope: true, HasID: true, Walled: true},
		"kernel.cell_entries":   {Schema: "kernel", Name: "cell_entries", HasID: true},
	}
	for name, tb := range want {
		if got[name] != tb {
			t.Errorf("%s is %+v, want %+v", name, got[name], tb)
		}
	}
	for name := range got {
		if strings.HasPrefix(name, "pg_") || strings.HasPrefix(name, "information_schema.") {
			t.Errorf("the catalogue's own table %s is listed", name)
		}
	}
	// Reading the catalogue changes nothing, so it leaves nothing in the trail.
	if n := len(eventsOf(t, w.cell)) - trail; n != 0 {
		t.Errorf("listing the tables left %d entries", n)
	}
}

// Row-level security and a missing right share a code; the answer tells them apart without reading the text.
func TestAWallRefusalIsNotTakenForAMissingRight(t *testing.T) {
	_, byLogin := logins(t)
	err := organizationsfix.New(byLogin["application"]).TouchLedger(t.Context())
	if kind, _, ok := data.Violation(err); !ok || kind != data.PermissionDenied || IsWallViolation(err) {
		t.Errorf("a write the login has no right to: %v", err)
	}
	w := newWorld(t)
	wall := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, tx Tx) error {
		_, e := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.b.ID(), ID: newID(t), Name: "planted"})
		return e
	})
	if !IsWallViolation(wall) {
		t.Errorf("a write for another Organization: %v", wall)
	}
}

func TestWhatAModuleMayAskAboutAnErrorIsAnsweredFromItsCodes(t *testing.T) {
	w := newWorld(t)
	widgetErr := func(org Organization, name string) error {
		return InOrg(t.Context(), OrgScope(org), Options{}, func(ctx context.Context, tx Tx) error {
			p := fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: name}
			if org == w.b {
				p.OrgID = w.a.ID() // B writes a row of A: the wall refuses
			}
			_, err := fixturedb.New(tx).CreateWidget(ctx, p)
			return err
		})
	}
	widget(t, w.a, "once")
	cases := []struct {
		name                     string
		err                      error
		duplicate, refused, wall bool
	}{
		{"a duplicate name", widgetErr(w.a, "once"), true, false, false},
		{"a value the CHECK refuses", widgetErr(w.a, strings.Repeat("x", 101)), false, true, false},
		{"another Organization's row", widgetErr(w.b, "elsewhere"), false, false, true},
		{"a plain error", errors.New("plain"), false, false, false},
	}
	for _, c := range cases {
		if IsDuplicate(c.err) != c.duplicate || IsRefusedValue(c.err) != c.refused || IsWallViolation(c.err) != c.wall || IsNoRows(c.err) {
			t.Errorf("%s: duplicate %v, refused %v, wall %v, no rows %v", c.name, IsDuplicate(c.err), IsRefusedValue(c.err), IsWallViolation(c.err), IsNoRows(c.err))
		}
	}
	err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.a.ID(), ID: newID(t)})
		return err
	})
	if !IsNoRows(err) || !data.IsNoRows(err) {
		t.Errorf("a missing row: %v", err)
	}
}
