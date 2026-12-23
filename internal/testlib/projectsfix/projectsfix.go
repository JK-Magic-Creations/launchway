// Package projectsfix fills the Projects of an Organization in bulk for the measurements of the Projects part and of the rights
// built on it: a tree of Projects and a million resources in a few statements, as the owner of the database bound to the
// Organization, which the part's own statements would take minutes to write one by one. Each call commits one transaction.
package projectsfix

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix/projectsfixdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// Tree is a tree of Projects of two levels: Tops at the top, named t<n>, each with Children below it, named c<m>.
type Tree struct {
	Tops, Children int
}

// Prefixes are the series the ids of a tree are drawn from: the n-th top Project's id is IDOf(Top, n), and the m-th child of
// all (in the order of their parents' ids, then their names) IDOf(Child, m).
type Prefixes struct {
	Top, Child string
}

// IDOf is the n-th id of a series.
func IDOf(prefix string, n int) uuid.UUID {
	return uuid.MustParse(prefix + hex12(n))
}

func hex12(n int) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 12)
	for i := 11; i >= 0; i-- {
		out[i] = digits[n&0xf]
		n >>= 4
	}
	return string(out)
}

// count32 is a test's count of rows, held to what an int32 carries.
func count32(n int) int32 { return int32(max(min(n, math.MaxInt32), 0)) }

// newPrefix draws a series: the first 24 characters of a new UUID's text, the hyphens included.
func newPrefix() string { return uuid.New().String()[:24] }

// WriteTree writes the tree of the Organization org and returns the prefixes of its ids.
func WriteTree(t testing.TB, appURL string, org uuid.UUID, tree Tree, at time.Time) Prefixes {
	t.Helper()
	p := Prefixes{Top: newPrefix(), Child: newPrefix()}
	testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		q := projectsfixdb.New(tx)
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		if err := q.SeedTopProjects(ctx, projectsfixdb.SeedTopProjectsParams{OrgID: org, IDPrefix: p.Top, Count: count32(tree.Tops), Now: at}); err != nil {
			return err
		}
		if tree.Children == 0 {
			return nil
		}
		if err := q.SeedChildProjects(ctx, projectsfixdb.SeedChildProjectsParams{OrgID: org, ChildPrefix: p.Child, ParentPrefix: p.Top, Count: count32(tree.Children), Now: at}); err != nil {
			return err
		}
		return q.FixChildAncestors(ctx, projectsfixdb.FixChildAncestorsParams{OrgID: org, Prefix: p.Child})
	})
	return p
}

// WriteResources writes count resources of the kind in the Organization org, spread over the Projects named in turn, in batches of
// at most batch rows (each its own transaction).
func WriteResources(t testing.TB, appURL string, org uuid.UUID, kind string, projects []uuid.UUID, count, batch int, at time.Time) {
	t.Helper()
	for done := 0; done < count; done += batch {
		n := min(batch, count-done)
		testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
			q := projectsfixdb.New(tx)
			if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
				return err
			}
			return q.SeedResources(ctx, projectsfixdb.SeedResourcesParams{OrgID: org, IDPrefix: newPrefix(), KindName: kind, ProjectIds: projects, Count: count32(n), Now: at})
		})
	}
}

// WriteAliases writes count old paths of the Organization org, old/<n>, leading to the Projects named in turn.
func WriteAliases(t testing.TB, appURL string, org uuid.UUID, projects []uuid.UUID, count int, at time.Time) {
	t.Helper()
	testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		q := projectsfixdb.New(tx)
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		return q.SeedAliases(ctx, projectsfixdb.SeedAliasesParams{OrgID: org, IDPrefix: newPrefix(), ProjectIds: projects, Count: count32(count), Now: at})
	})
}

// Tie makes two Projects of the Organization org each other's parent.
func Tie(t testing.TB, appURL string, org, first, second uuid.UUID) {
	t.Helper()
	testlib.AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); err != nil {
			return err
		}
		return projectsfixdb.New(tx).TieProjects(ctx, projectsfixdb.TieProjectsParams{OrgID: org, First: first, Second: second})
	})
}
