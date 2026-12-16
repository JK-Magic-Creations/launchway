package projectsfix_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func TestIdsAreTheSeriesPrefixAndTwelveHexDigits(t *testing.T) {
	const prefix = "0a1b2c3d-1111-2222-3333-"
	if got, want := projectsfix.IDOf(prefix, 255), uuid.MustParse(prefix+"0000000000ff"); got != want {
		t.Errorf("IDOf(%q, 255) = %s, want %s", prefix, got, want)
	}
	if a, b := projectsfix.IDOf(prefix, 1), projectsfix.IDOf(prefix, 2); a.String() >= b.String() {
		t.Errorf("%s is not below %s", a, b)
	}
}

func TestTheBulkWritersWriteWhatTheyAreAskedFor(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "bulk")
	org := scope.Organization().ID()
	at := time.Date(2027, 5, 6, 0, 0, 0, 0, time.UTC)

	tree := projectsfix.WriteTree(t, url, org, projectsfix.Tree{Tops: 3, Children: 2}, at)
	projectsfix.WriteResources(t, url, org, "ping.thing", []uuid.UUID{projectsfix.IDOf(tree.Child, 0), projectsfix.IDOf(tree.Child, 1)}, 5, 2, at)
	projectsfix.WriteAliases(t, url, org, []uuid.UUID{projectsfix.IDOf(tree.Top, 0)}, 4, at)

	if got := count(t, url, org, "kernel.projects"); got != 9 {
		t.Errorf("Projects: %d, want 3 tops and 6 children", got)
	}
	if got := count(t, url, org, "kernel.resources"); got != 5 {
		t.Errorf("resources: %d, want 5 in batches of 2", got)
	}
	if got := count(t, url, org, "kernel.project_aliases"); got != 4 {
		t.Errorf("old paths: %d, want 4", got)
	}
	// The fourth child is c1 under the second top: at depth 2, with its parent's ancestors and its own id.
	var depth int32
	var ancestors int
	testlib.AsOwner(t, url, func(ctx context.Context, tx data.DBTX) error {
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT depth, cardinality(ancestors) FROM kernel.projects WHERE org_id = $1 AND id = $2", org, projectsfix.IDOf(tree.Child, 3)).Scan(&depth, &ancestors)
	})
	if depth != 2 || ancestors != 2 {
		t.Errorf("a child: depth %d, %d ancestors, want 2 and 2", depth, ancestors)
	}
}

func count(t *testing.T, url string, org uuid.UUID, table string) int {
	t.Helper()
	var n int
	testlib.AsOwner(t, url, func(ctx context.Context, tx data.DBTX) error {
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE org_id = $1", org).Scan(&n)
	})
	return n
}
