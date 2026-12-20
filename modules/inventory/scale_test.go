package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory/inventorydb"
)

const (
	scaleTops     = 100
	scaleChildren = 100
	scaleQueries  = "modules/inventory/inventorydb"
	scaleRare     = 3
)

// fillScale gives one Organization ten thousand Projects, all described, in one Product, all with the tag "bulk" and the word
// "common", and three of them the word "rare", and another Organization a Product of its own. The Projects are made in one statement
// by the fixture of the kernel's tests; their facts are written with the module's own statements, a few hundred Projects to a unit.
func fillScale(t *testing.T, w *world) (org uuid.UUID, product inventory.Product) {
	t.Helper()
	org = w.a.Organization().ID()
	w.project(t, w.a, uuid.Nil, "made-first")
	projectsfix.WriteTree(t, w.appURL, org, projectsfix.Tree{Tops: scaleTops, Children: scaleChildren}, time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC))
	product = w.mustProduct(t, w.a, "Everything")
	w.mustProduct(t, w.b, "Other")
	var all []projects.Project
	for after := ""; ; {
		var page []projects.Project
		if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			page, err = w.svc.Units().ListIn(ctx, u, projects.Filter{After: after, Limit: 1000})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		all = append(all, page...)
		if len(page) < 1000 {
			break
		}
		after = page[len(page)-1].Path
	}
	for from := 0; from < len(all); from += 500 {
		batch := all[from:min(from+500, len(all))]
		if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error {
			q := inventorydb.New(u.Tx())
			for n, p := range batch {
				terms := []string{"common"}
				if from+n >= len(all)-scaleRare {
					terms = append(terms, "rare")
				}
				ids := []uuid.UUID{uuid.New(), uuid.New()}
				if err := errors.Join(
					func() error {
						_, err := q.InsertFacts(ctx, inventorydb.InsertFactsParams{OrgID: org, ID: p.ID, ProductID: &product.ID, Links: []byte("[]"), Path: p.Path, Source: "manual"})
						return err
					}(),
					q.InsertTags(ctx, inventorydb.InsertTagsParams{OrgID: org, ProjectID: p.ID, Path: p.Path, Ids: ids[:1], Tags: []string{"bulk"}}),
					q.InsertTerms(ctx, inventorydb.InsertTermsParams{OrgID: org, ProjectID: p.ID, Path: p.Path, Ids: ids[:len(terms)], Terms: terms}),
				); err != nil {
					return err
				}
			}
			return u.Record(ctx, entry.Entry{Kind: inventory.KindProjectUpdated, Target: entry.Ref{Kind: inventory.TargetProject, ID: batch[0].ID}, Facts: map[string]any{"fields": "seed"}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"project_facts", "project_tags", "search_terms"} {
		testlib.Analyze(t, w.appURL, "inventory."+table)
	}
	return org, product
}

// A Product, a tag or a word that selects more than ten thousand Projects is listed in full, a page at a time, in the order of the
// paths, none twice and none missed; a rare word is found at once.
func TestAListSelectedByFactsPagesPastTenThousandProjects(t *testing.T) {
	w := newWorld(t)
	_, product := fillScale(t, w)
	for name, q := range map[string]inventory.ProjectQuery{
		"a Product": {Product: product.ID, Limit: 998},
		"a tag":     {Tag: "bulk", Limit: 998},
		"a word":    {Q: "common", Limit: 998},
	} {
		all := w.walk(t, q)
		if len(all) < 10_000 || !slices.IsSorted(all) || len(slices.Compact(slices.Clone(all))) != len(all) {
			t.Errorf("%s lists %d Projects, sorted %v", name, len(all), slices.IsSorted(all))
		}
	}
	rare, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: "rare", Limit: 100})
	if err != nil || len(rare) != scaleRare {
		t.Errorf("a rare word: %d %v", len(rare), err)
	}
	// A Project made between two pages sorts where its path sorts and moves none of the others.
	first, err := w.list(t, alice, w.a, inventory.ProjectQuery{Tag: "bulk", Limit: 501})
	if err != nil || len(first) != 501 {
		t.Fatal(len(first), err)
	}
	last := first[499].Cursor
	w.project(t, w.a, uuid.Nil, "aaa-late")
	rest, err := w.list(t, alice, w.a, inventory.ProjectQuery{Tag: "bulk", Limit: 500, AfterPath: last[0], AfterID: uuid.MustParse(last[1])})
	if err != nil || len(rest) == 0 || rest[0].Cursor[0] <= last[0] {
		t.Errorf("the page after: %v", err)
	}
}

func uuidArg(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }

// The statement of the lists reads by index, and a page costs the page, never the number of Projects it selects: a rare word reads a
// handful of rows, and a word, a tag or a Product that selects every Project reads the rows of the page and one probe of each filter
// for each of them (the most is written beside each case).
func TestTheStatementsOfTheListsReadAPageAndNoMore(t *testing.T) {
	w := newWorld(t)
	org, product := fillScale(t, w)
	zero, none := uuidArg(uuid.Nil), "NULL::uuid"
	// org, after path, after id, driver, has product, has owner, product, owner, tag, starred, member, has identifier, scheme,
	// identifier value, has field, definition, field value, term1, term2, term3, limit
	args := func(driver, product string, hasProduct bool, tag, term string) []string {
		return []string{uuidArg(org), "''", zero, "'" + driver + "'", fmt.Sprint(hasProduct), "false", product, none, "'" + tag + "'", "false", zero, "false", zero, "''",
			"false", zero, "''", "'" + term + "'", "''", "''", "100"}
	}
	for _, c := range []struct {
		name string
		args []string
		most int64
	}{
		{"a rare word", args("term", none, false, "", "rare"), 10},
		{"a common word", args("term", none, false, "", "common"), 200},
		{"a tag every Project has", args("tag", none, false, "bulk", ""), 200},
		{"a Product every Project is part of", args("facts", uuidArg(product.ID), true, "", ""), 200},
		{"a Product and a tag", args("tag", uuidArg(product.ID), true, "bulk", ""), 300},
	} {
		plan := testlib.ExplainGenericBound(t, w.appURL, org.String(), scaleQueries, "listBy", c.args...)
		t.Logf("%-36s indexes %v, rows read %d, thrown away %d", c.name, plan.Indexes, plan.Read, plan.Discarded)
		if len(plan.SeqScans) != 0 || len(plan.Indexes) == 0 {
			t.Errorf("%s reads %v from beginning to end, indexes %v", c.name, plan.SeqScans, plan.Indexes)
		}
		for _, cond := range plan.IndexConds {
			if !strings.Contains(cond, "org_id") {
				t.Errorf("%s scans an index without the Organization: %s", c.name, cond)
			}
		}
		if plan.Read > c.most || plan.Sorted != 0 {
			t.Errorf("%s reads %d rows and sorts %d, more than the %d its page needs", c.name, plan.Read, plan.Sorted, c.most)
		}
	}
}
