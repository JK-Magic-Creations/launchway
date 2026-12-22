package projects_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The data of the measurement: one Organization with a hundred top Projects of a hundred children each, a million resources
// spread over the children and nine thousand old paths, and a second Organization with a small tree and resources of its own, so every read must find the
// Organization's rows by the index that leads with it.
const (
	scaleTops      = 100
	scaleChildren  = 100
	scaleResources = 1_000_000
	scaleBatch     = 100_000
	scaleAliases   = 9_000 // old paths, below the default limit of ten thousand
	scaleQueries   = "kernel/projects/internal/projectsdb"
	scaleRounds    = 300
)

func bytesLit(s string) string { return fmt.Sprintf("'\\x%x'::bytea", s) }

func uuidLit(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }

func uuidsLit(ids ...uuid.UUID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = "'" + id.String() + "'"
	}
	return "ARRAY[" + strings.Join(parts, ", ") + "]::uuid[]"
}

// scaleData is what the statements of the measurement are run on: one Organization's Projects and resources.
type scaleData struct {
	org, top, one uuid.UUID
	private       uuid.UUID // a Project with many resources, all of them private
	kind          string
	children      []uuid.UUID
	subtree       []uuid.UUID // the top Project and its children
}

// planCase is a statement of the part, the arguments it is run with, and the most rows it may read.
type planCase struct {
	name, query string
	most        int64 // the most rows the statement may read
	args        []string
}

// TestEveryStatementOfProjectsReadsByIndexWithAMillionResources fills one Organization with ten thousand Projects and a million
// resources and holds every statement the part runs to its index: no table read from beginning to end, every scan of an index
// bound by the Organization, and no more rows read than the answer needs. It then measures the part's reads and placements a
// second. The test database is dropped when the test ends.
func TestEveryStatementOfProjectsReadsByIndexWithAMillionResources(t *testing.T) {
	w := newWorld(t, func(c *projects.Config) { c.ProjectLimit = 2 * scaleTops * scaleChildren })
	d := fillScale(t, w)
	holdToItsIndex(t, w, d.org, planCases(d))
	measureTheReads(t, w, d)
}

// fillScale writes the trees, resources and old paths of the measurement, and makes the planner know them.
func fillScale(t *testing.T, w *world) scaleData {
	t.Helper()
	kind := projects.FullKind(pingModule, thing)
	org, noise := w.a.Organization().ID(), w.b.Organization().ID()
	w.create(w.a, uuid.Nil, "made-first") // the default Project, made by the first structural write
	tree := projectsfix.WriteTree(t, w.cell.appURL, org, projectsfix.Tree{Tops: scaleTops, Children: scaleChildren}, start())
	small := projectsfix.WriteTree(t, w.cell.appURL, noise, projectsfix.Tree{Tops: 10, Children: 10}, start())
	children := make([]uuid.UUID, 0, scaleTops*scaleChildren)
	for n := range scaleTops * scaleChildren {
		children = append(children, projectsfix.IDOf(tree.Child, n))
	}
	projectsfix.WriteResources(t, w.cell.appURL, org, kind, children, scaleResources, scaleBatch, start())
	projectsfix.WriteResources(t, w.cell.appURL, noise, kind, []uuid.UUID{projectsfix.IDOf(small.Child, 0)}, 10_000, 10_000, start())
	private := projectsfix.IDOf(tree.Top, 3)
	projectsfix.WriteResources(t, w.cell.appURL, org, kind, []uuid.UUID{private}, 200_000, scaleBatch, start())
	projectsfix.WriteAliases(t, w.cell.appURL, org, children, scaleAliases, start())
	projectsfix.WriteAliases(t, w.cell.appURL, noise, []uuid.UUID{projectsfix.IDOf(small.Child, 0)}, 1000, start())
	top := projectsfix.IDOf(tree.Top, 7)
	moved := w.create(w.a, top, "renamed-once")
	if _, err := w.update(w.a, moved.ID, projects.Change{Name: ptr("renamed")}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"projects", "project_aliases", "project_settings", "resources"} {
		testlib.Analyze(t, w.cell.appURL, "kernel."+table)
	}
	var one uuid.UUID
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		rs, err := w.svc.Resources(ctx, tx, w.a, children[0], kind, uuid.Nil, 1)
		if err == nil && len(rs) == 1 {
			one = rs[0].ID
		}
		return err
	})
	subtree := []uuid.UUID{top}
	for n := 7 * scaleChildren; n < 8*scaleChildren; n++ {
		subtree = append(subtree, projectsfix.IDOf(tree.Child, n))
	}
	return scaleData{org: org, private: private, top: top, one: one, kind: kind, children: children, subtree: subtree}
}

// planCases are the statements the part runs, with arguments that make each read what it reads at most.
func planCases(d scaleData) []planCase {
	orgArg, top, children, subtree, one, kind := uuidLit(d.org), d.top, d.children, d.subtree, d.one, d.kind
	from, to := bytesLit("t7/"), bytesLit("t70")
	return []planCase{
		{"read a Project", "getProject", 1, []string{orgArg, uuidLit(top)}},
		{"lock a Project", "lockProject", 1, []string{orgArg, uuidLit(top)}},
		{"read a Project by its path", "getProjectByPath", 1, []string{orgArg, bytesLit("t7/c3")}},
		{"read the old paths of a path", "findAliases", 4, []string{orgArg, "ARRAY[" + bytesLit("t7/renamed-once") + ", " + bytesLit("t7") + "]"}},
		{"list the top Projects", "listTopProjects", 102, []string{orgArg, bytesLit(""), "100"}},
		{"list the children of a Project", "listChildProjects", 101, []string{orgArg, uuidLit(top), bytesLit(""), "100"}},
		{"search by a prefix of the path", "listProjectRange", 101, []string{orgArg, from, to, bytesLit(""), "100"}},
		{"list every Project by path, a page", "listProjectsFiltered", 101, []string{orgArg, bytesLit(""), bytesLit(""), bytesLit("\xff"), "''", "100"}},
		{"list the Projects under a prefix, a page", "listProjectsFiltered", 101, []string{orgArg, bytesLit(""), from, to, "'active'", "100"}},
		{"list the Projects among ids", "listProjectsAmong", int64(len(subtree)), []string{orgArg, uuidsLit(subtree...), bytesLit(""), "''", "100"}},
		{"count the Projects, to a bound", "countProjects", 10_001, []string{orgArg, "10001"}},
		{"measure a subtree", "subtreeSize", 1001, []string{orgArg, from, to, "1001"}},
		{"list a subtree, deepest first", "subtreeIDs", 1001, []string{orgArg, from, to, "1001"}},
		{"lock the ancestors of a Project", "lockAncestors", 2, []string{orgArg, uuidsLit(top, subtree[1])}},
		{"find the archived among ancestors", "archivedIn", 2, []string{orgArg, uuidsLit(top, subtree[1])}},
		{"whether a Project has a child", "anyChildOf", 1, []string{orgArg, uuidLit(top)}},
		{"whether a subtree holds a resource", "anyResourceIn", int64(len(subtree)), []string{orgArg, uuidsLit(subtree...)}},
		{"read a resource", "getResource", 1, []string{orgArg, uuidLit(one)}},
		{"list the resources of a Project", "listResources", 101, []string{orgArg, uuidLit(children[0]), "'" + kind + "'", uuidLit(uuid.Nil), "100"}},
		{"list the resources of every kind in a Project", "listProjectResources", 101, []string{orgArg, uuidLit(children[0]), "''", uuidLit(uuid.Nil), "true", "100"}},
		{"list the resources of a Project that are not private", "listVisibleResources", 101, []string{orgArg, uuidLit(children[0]), "'" + kind + "'", uuidLit(uuid.Nil), "100"}},
		{"list the resources that are not private among 200,000 private ones", "listVisibleResources", 1, []string{orgArg, uuidLit(d.private), "'" + kind + "'", uuidLit(uuid.Nil), "100"}},
		{"list the resources of every kind that are not private", "listProjectResources", 101, []string{orgArg, uuidLit(children[0]), "''", uuidLit(uuid.Nil), "false", "100"}},
		{"lock a resource", "lockResource", 1, []string{orgArg, uuidLit(one)}},
		{"list the Projects by id", "listProjectsAfterID", 101, []string{orgArg, uuidLit(uuid.Nil), "100"}},
		{"count the old paths, to a bound", "countAliases", 10_001, []string{orgArg, "10001"}},
		{"drop the oldest old paths", "dropOldestAliases", 2, []string{orgArg, "1"}},
		{"drop the old paths below a path", "deleteAliasesIn", 2, []string{orgArg, from, to}},
		{"move a subtree", "moveDescendants", 2 * 100, []string{uuidsLit(top), "2", "0", "now()", orgArg, uuidsLit(subtree[1:]...), movedPaths()}},
	}
}

// holdToItsIndex runs the plan of each statement and holds it to its index.
func holdToItsIndex(t *testing.T, w *world, org uuid.UUID, cases []planCase) {
	t.Helper()
	for _, c := range cases {
		plan := testlib.ExplainGenericBound(t, w.cell.appURL, org.String(), scaleQueries, c.query, c.args...)
		t.Logf("%-36s indexes %v, rows read %d, thrown away %d, buffers %d", c.name, plan.Indexes, plan.Read, plan.Discarded, plan.Buffers)
		if len(plan.SeqScans) != 0 {
			t.Errorf("%s reads %v from beginning to end", c.name, plan.SeqScans)
		}
		if len(plan.Indexes) == 0 {
			t.Errorf("%s reads no index", c.name)
		}
		for _, cond := range plan.IndexConds {
			if !strings.Contains(cond, "org_id") {
				t.Errorf("%s scans an index without the Organization: %s", c.name, cond)
			}
		}
		if plan.Read > c.most {
			t.Errorf("%s reads %d rows, more than the %d its answer needs", c.name, plan.Read, c.most)
		}
	}
}

// measureTheReads measures the part's reads and placements a second.
func measureTheReads(t *testing.T, w *world, d scaleData) {
	t.Helper()
	children, kind := d.children, d.kind
	measure(t, w, "resolve a path", func(ctx context.Context, tx tenancy.Tx, i int) error {
		_, err := w.svc.Resolve(ctx, tx, w.a, fmt.Sprintf("t%d/c%d", i%scaleTops, i%scaleChildren))
		return err
	})
	measure(t, w, "list a page of resources", func(ctx context.Context, tx tenancy.Tx, i int) error {
		_, err := w.svc.Resources(ctx, tx, w.a, children[i%len(children)], kind, uuid.Nil, 100)
		return err
	})
	measure(t, w, "place a resource", func(ctx context.Context, tx tenancy.Tx, i int) error {
		_, err := w.svc.Place(ctx, tx, w.a, pingModule, thing, uuid.New(), children[i%len(children)], projects.VisibilityPrivate)
		return err
	})
}

// movedPaths are new paths for the hundred children of the seventh top Project.
func movedPaths() string {
	parts := make([]string, scaleChildren)
	for i := range parts {
		parts[i] = bytesLit(fmt.Sprintf("moved/c%d", i))
	}
	return "ARRAY[" + strings.Join(parts, ", ") + "]"
}

// measure runs fn scaleRounds times, each in a transaction of its own, and reports how many a second one caller runs.
func measure(t *testing.T, w *world, name string, fn func(ctx context.Context, tx tenancy.Tx, i int) error) {
	t.Helper()
	began := time.Now()
	for i := range scaleRounds {
		w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error { return fn(ctx, tx, i) })
	}
	t.Logf("%s: %.0f a second with one caller, a million resources in the Organization", name, float64(scaleRounds)/time.Since(began).Seconds())
}
