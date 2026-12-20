package testlib

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FillQuotaTables writes the rows of orgs other Organizations into the tables that hold a few rows for each Organization of the blob
// part (the slices and totals of its quota, its placements), with slices slices each, as the owner of the database of appURL, so a
// plan test sees them at the size a cell has them and not at the three pages of the test's own Organizations. The owner is held to
// one Organization by the wall, so the wall is lifted for the writing and put back (the database is the test's own and is dropped
// with it). The statements are the files of explainsql.
func FillQuotaTables(t testing.TB, appURL string, orgs, slices int) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	tables := []string{"kernel.blob_quota_slices", "kernel.blob_quota_totals", "kernel.blob_placements"}
	run := func(what, statement string) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), statement); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	for _, table := range tables {
		run("lift the wall of "+table, explainStatement(t, "unforce", pgx.Identifier{"kernel", table[len("kernel."):]}.Sanitize()))
	}
	run("fill the slices", explainStatement(t, "fillslices", orgs, slices))
	run("fill the totals", explainStatement(t, "filltotals", orgs))
	run("fill the placements", explainStatement(t, "fillplacements", orgs))
	for _, table := range tables {
		run("put back the wall of "+table, explainStatement(t, "force", pgx.Identifier{"kernel", table[len("kernel."):]}.Sanitize()))
	}
}
