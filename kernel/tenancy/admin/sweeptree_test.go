package admin_test

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// A table that refers to itself loses its rows a batch at a time, those nobody refers to first, so an Organization with more of
// them than one transaction could take is still emptied; rows that refer to each other in a circle go together at the end.
func TestTheSweepEmptiesATableThatRefersToItselfInBatches(t *testing.T) {
	c, url := wall.NewCellAt(t)
	gone, kept := wall.NewOrganization(t, c, "gone").Organization(), wall.NewOrganization(t, c, "kept").Organization()
	tree := projectsfix.Tree{Tops: 20, Children: 100}
	ids := projectsfix.WriteTree(t, url, gone.ID(), tree, time.Now())
	projectsfix.WriteTree(t, url, kept.ID(), tree, time.Now())
	// Two Projects that are each other's parent: nobody is ever free of them.
	projectsfix.Tie(t, url, gone.ID(), projectsfix.IDOf(ids.Top, 0), projectsfix.IDOf(ids.Top, 1))
	rows := testlib.NewOrgRows(t, url, "kernel.projects")
	held := rows.Count(t, kept.ID())["kernel.projects"]
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	if _, err := c.BeginDeletion(op, gone.ID()); err != nil {
		t.Fatal(err)
	}
	res, err := c.Sweep(op, gone.ID(), admin.SweepOptions{BatchSize: 100})
	if err != nil || !res.Done {
		t.Fatalf("the sweep: %+v, %v", res, err)
	}
	// 2020 Projects in batches of 100 is more than 20 transactions; in one statement it was one.
	if res.Batches < 20 {
		t.Errorf("the sweep ran %d batches, want the Projects a batch at a time", res.Batches)
	}
	if left := rows.Count(t, gone.ID())["kernel.projects"]; left != 0 {
		t.Errorf("%d Projects are left", left)
	}
	if after := rows.Count(t, kept.ID())["kernel.projects"]; after != held || held != 2020 {
		t.Errorf("the other Organization holds %d Projects, had %d", after, held)
	}
}

// Between a rollout and the migrations that remove, the batch is the one of the build before, which takes any rows: it is refused
// for a table that refers to itself, and the sweep goes on with one statement.
func TestTheSweepWorksUntilTheMigrationOfTheBatchHasRun(t *testing.T) {
	c, url := wall.NewCellAt(t)
	gone := wall.NewOrganization(t, c, "gone").Organization()
	projectsfix.WriteTree(t, url, gone.ID(), projectsfix.Tree{Tops: 20, Children: 100}, time.Now())
	before, err := fs.ReadFile(os.DirFS(testlib.Root(t)), "kernel/data/migrations/0004_sweep_batch.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, body, found := strings.Cut(string(before), "CREATE FUNCTION kernel.sweep_batch")
	if !found {
		t.Fatal("the migration of the batch does not make it")
	}
	old := "CREATE OR REPLACE FUNCTION kernel.sweep_batch" + body
	testlib.AsOwner(t, url, func(ctx context.Context, tx data.DBTX) error {
		_, xerr := tx.Exec(ctx, old)
		return xerr
	})
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	if _, err := c.BeginDeletion(op, gone.ID()); err != nil {
		t.Fatal(err)
	}
	if res, err := c.Sweep(op, gone.ID(), admin.SweepOptions{BatchSize: 100}); err != nil || !res.Done {
		t.Fatalf("the sweep: %+v, %v", res, err)
	}
	if left := testlib.NewOrgRows(t, url, "kernel.projects").Count(t, gone.ID())["kernel.projects"]; left != 0 {
		t.Errorf("%d Projects are left", left)
	}
}
