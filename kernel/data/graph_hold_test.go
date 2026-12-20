package data_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// A module's read of the graph in its unit holds the planner to indexes for the read only: the module's own statements in the same unit
// after the read run with the settings they had before it (a scan of a table allowed, no statement timeout of the hold). The
// statements are raw SQL, which only this package may hold.
func TestAGraphReadInAUnitLeavesTheUnitsOwnStatementsUnheld(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	scope := wall.NewOrganization(t, cell, "acme")
	reg := graph.NewRegistry()
	if err := reg.Declare("notes", graph.Decl{Nodes: []graph.NodeKind{{Name: "notes.note", Explain: "A note."}}}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Seal(); err != nil {
		t.Fatal(err)
	}
	g, err := graph.New(reg, graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	kinds := entry.NewRegistry()
	if err = kinds.Declare("notes", entry.Spec{Kind: "notes.changed", Explain: "The notes changed."}); err != nil {
		t.Fatal(err)
	}
	door := recordtest.Memory()
	rec, err := records.New(t.Context(), kinds, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return door.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	units := worktest.Units{Module: "notes", Recorder: rec, Checker: wall.Checker(t, cell)}
	notes := g.UnitsFor("notes", nil)
	ref := graph.Ref{Kind: "notes.note", Key: "one"}
	const setting = "SELECT current_setting('enable_seqscan') || '/' || current_setting('statement_timeout')"
	err = units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		var before, after string
		if err := u.Tx().QueryRow(ctx, setting).Scan(&before); err != nil {
			return err
		}
		if _, err := notes.WriteIn(ctx, u, graph.Batch{Nodes: []graph.Node{{Ref: ref, How: graph.Observed}}}); err != nil {
			return err
		}
		if _, err := notes.NodeIn(ctx, u, ref, nil); err != nil {
			return err
		}
		if err := u.Tx().QueryRow(ctx, setting).Scan(&after); err != nil {
			return err
		}
		if after != before || before == "off/2s" {
			t.Errorf("after the read the unit's own statements run with %s, before it %s", after, before)
		}
		return u.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.note", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	if err != nil {
		t.Fatal(err)
	}
}
