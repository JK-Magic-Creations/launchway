package projectsfix_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix/projectsfixdb"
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

	read(t, url, org, func(ctx context.Context, q *projectsfixdb.Queries) {
		if n, err := q.CountProjects(ctx, org); err != nil || n != 9 {
			t.Errorf("Projects: %d, %v, want 3 tops and 6 children", n, err)
		}
		if n, err := q.CountResources(ctx, org); err != nil || n != 5 {
			t.Errorf("resources: %d, %v, want 5 in batches of 2", n, err)
		}
		if n, err := q.CountAliases(ctx, org); err != nil || n != 4 {
			t.Errorf("old paths: %d, %v, want 4", n, err)
		}
		// The fourth child is c1 under the second top: at depth 2, with its parent's ancestors and its own id.
		if s, err := q.ProjectShape(ctx, projectsfixdb.ProjectShapeParams{OrgID: org, ID: projectsfix.IDOf(tree.Child, 3)}); err != nil || s.Depth != 2 || s.Ancestors != 2 {
			t.Errorf("a child: %+v, %v, want depth 2 and 2 ancestors", s, err)
		}
	})
}

// read runs fn as the owner, bound to the Organization org, the way the fixture's writers do.
func read(t *testing.T, url string, org uuid.UUID, fn func(context.Context, *projectsfixdb.Queries)) {
	t.Helper()
	testlib.AsOwner(t, url, func(ctx context.Context, tx data.DBTX) error {
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		fn(ctx, projectsfixdb.New(tx))
		return nil
	})
}
