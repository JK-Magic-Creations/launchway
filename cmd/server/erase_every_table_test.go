package main

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// Every table that holds rows of Organizations, the kernel's and every module's, is filled from the catalogue for two Organizations;
// one is deleted: nothing of it is left in any table, and the other keeps all it had. A table added later is filled and checked
// without anyone naming it.
func TestADeletedOrganizationLeavesNoRowInAnyTable(t *testing.T) {
	cell, url := erasingCell(t)
	create := func(slug string) tenancy.Organization {
		t.Helper()
		o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	gone, kept := create("gone"), create("kept")
	// The third is left as a sweep that emptied the tables in the order of their names left one: everything before the Projects
	// gone, the Organization's keys with it, and the rest refused by a key.
	half := create("half")
	rows := testlib.NewOrgRows(t, url, "")
	if rows.Tables() < 80 {
		t.Fatalf("only %d tables of Organizations were found", rows.Tables())
	}
	for _, o := range []tenancy.Organization{gone, kept, half} {
		rows.Fill(t, o.ID())
	}
	before := rows.Count(t, kept.ID())
	expectFilled(t, rows, gone.ID(), kept.ID())
	for _, o := range []tenancy.Organization{gone, half} {
		if _, err := cell.BeginDeletion(t.Context(), o.ID()); err != nil {
			t.Fatal(err)
		}
	}
	rows.Delete(t, half.ID(), func(table string) bool {
		return strings.HasPrefix(table, "kernel.") && table < "kernel.projects" && !strings.HasPrefix(table, "kernel.record_")
	})
	for _, o := range []tenancy.Organization{gone, half} {
		sweepToTheEnd(t, cell, o.ID(), 10*rows.Tables())
	}
	expectNothing(t, rows, gone.ID(), half.ID())
	for name, n := range rows.Count(t, kept.ID()) {
		if n != before[name] {
			t.Errorf("%s holds %d rows of the other Organization, had %d", name, n, before[name])
		}
	}
}

// expectFilled checks that the Organizations have rows in every table.
func expectFilled(t *testing.T, rows *testlib.OrgRows, ids ...uuid.UUID) {
	t.Helper()
	for _, id := range ids {
		for name, n := range rows.Count(t, id) {
			if n == 0 {
				t.Errorf("%s was not filled", name)
			}
		}
	}
}

// expectNothing checks that no table holds a row of the Organizations.
func expectNothing(t *testing.T, rows *testlib.OrgRows, ids ...uuid.UUID) {
	t.Helper()
	for _, id := range ids {
		for name, n := range rows.Count(t, id) {
			if n != 0 {
				t.Errorf("%s still holds %d rows of the Organization %s", name, n, id)
			}
		}
	}
}

// erasingCell is a cell with every part of the server that erases, on a database with every module's tables.
func erasingCell(t *testing.T) (*admin.Cell, string) {
	t.Helper()
	url := testlib.DatabaseURL(t, moduleSources(t)...)
	pool, err := data.Open(t.Context(), data.Config{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	erase, err := data.OpenErase(t.Context(), data.Config{URL: testlib.EraseURL(t, url)}, testlib.EraseLogin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(erase.Close)
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		t.Fatal(err)
	}
	participants := append([]tenancy.Participant{crypttest.New(t).Participant(), access.Participant(clk)}, set.Participants(clk)...)
	cell, err := admin.New(admin.Config{Name: "c1", Pool: pool, ErasePool: erase, Clock: clk, Participants: participants, Settings: set})
	if err != nil {
		t.Fatal(err)
	}
	return cell, url
}

// sweepToTheEnd sweeps the Organization, a few batches to a call, so that each goes on from where the one before stopped.
func sweepToTheEnd(t *testing.T, cell *admin.Cell, id uuid.UUID, most int) {
	t.Helper()
	for range most {
		res, err := cell.Sweep(t.Context(), id, admin.SweepOptions{BatchSize: 1, MaxBatches: 7})
		if err != nil {
			t.Fatal(err)
		}
		if res.Done {
			return
		}
	}
	t.Fatalf("the deletion of %s does not end", id)
}
