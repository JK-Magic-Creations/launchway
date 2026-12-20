package inventory_test

import (
	"cmp"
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
	// scaleRareProduct Projects are in a Product of their own, and scaleRareOwner of them have an owner nobody else is.
	scaleRareProduct = 12
	scaleRareOwner   = 5
)

// fillScale gives one Organization ten thousand Projects, all described, in one Product, all with the tag "bulk" and the word
// "common", and three of them the word "rare", twelve of them a Product of their own and five an owner of their own, and another
// Organization a Product of its own. The Projects are made in one statement
// by the fixture of the kernel's tests; their facts are written with the module's own statements, a few hundred Projects to a unit.
func fillScale(t *testing.T, w *world) (org uuid.UUID, product, rareProduct inventory.Product) {
	t.Helper()
	return fillScaleOf(t, w, scaleTops, scaleChildren)
}

// fillScaleOf is fillScale for a tree of tops and children to each top.
func fillScaleOf(t *testing.T, w *world, tops, children int) (org uuid.UUID, product, rareProduct inventory.Product) {
	t.Helper()
	product = w.mustProduct(t, w.a, "Everything")
	rareProduct = w.mustProduct(t, w.a, "Rare")
	w.mustProduct(t, w.b, "Other")
	org = fillWith(t, w, tops, children, func(n, total int) seeded {
		s := seeded{product: &product.ID, tags: []string{"bulk"}, terms: []string{"common"}}
		if n >= total-scaleRare {
			s.terms = append(s.terms, "rare")
		}
		if n >= total-scaleRareProduct {
			s.product = &rareProduct.ID
		}
		if n >= total-scaleRareOwner {
			s.owner = ptr(bob)
		}
		return s
	})
	return org, product, rareProduct
}

// seeded is what a Project of a filled Organization has: its Product and owner, and the tags and the words kept for it.
type seeded struct {
	product, owner *uuid.UUID
	tags, terms    []string
}

// fillWith makes a tree of Projects (tops, and children to each) in one Organization and writes their facts as plan says, for the
// Project at place n of total in the order of the paths. The Projects are made in one statement by the fixture of the kernel's tests;
// the facts are written with the module's own statements, a few hundred Projects to a unit.
func fillWith(t *testing.T, w *world, tops, children int, plan func(n, total int) seeded) uuid.UUID {
	t.Helper()
	org := w.a.Organization().ID()
	w.project(t, w.a, uuid.Nil, "made-first")
	projectsfix.WriteTree(t, w.appURL, org, projectsfix.Tree{Tops: tops, Children: children}, time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC))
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
				if err := seedOne(ctx, q, org, p, plan(from+n, len(all))); err != nil {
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
	return org
}

// seedOne writes the facts, the tags and the words of one Project.
func seedOne(ctx context.Context, q *inventorydb.Queries, org uuid.UUID, p projects.Project, s seeded) error {
	ids := make([]uuid.UUID, max(len(s.tags), len(s.terms)))
	for i := range ids {
		ids[i] = uuid.New()
	}
	_, err := q.InsertFacts(ctx, inventorydb.InsertFactsParams{OrgID: org, ID: p.ID, ProductID: s.product, OwnerID: s.owner, Links: []byte("[]"), Path: []byte(p.Path), Source: "manual"})
	return errors.Join(err,
		q.InsertTags(ctx, inventorydb.InsertTagsParams{OrgID: org, ProjectID: p.ID, Path: []byte(p.Path), Ids: ids[:len(s.tags)], Tags: s.tags}),
		q.InsertTerms(ctx, inventorydb.InsertTermsParams{OrgID: org, ProjectID: p.ID, Path: []byte(p.Path), Ids: ids[:len(s.terms)], Terms: s.terms}))
}

// A Product, a tag or a word that selects more than ten thousand Projects is listed in full, a page at a time, in the order of the
// paths, none twice and none missed; a rare word is found at once.
func TestAListSelectedByFactsPagesPastTenThousandProjects(t *testing.T) {
	w := newWorld(t)
	_, product, _ := fillScale(t, w)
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

// The statement of the lists reads by index, and a page costs the page, never the number of Projects it selects: a rare word, a rare
// Product and a rare owner read a handful of rows, and a word, a tag or a Product that selects every Project reads the rows of the page
// and one probe of each other filter for each of them (the most is written beside each case).
func TestTheStatementsOfTheListsReadAPageAndNoMore(t *testing.T) {
	w := newWorld(t)
	org, product, rare := fillScale(t, w)
	none := "NULL::uuid"
	// has product, has owner, org, product, owner, tag, driver, starred, member, has identifier, scheme, identifier value, has field,
	// definition, field value, term1, term2, term3, after path, after id, scan limit, row limit
	args := func(driver, product, owner string, hasProduct, hasOwner bool, tag, term string) []string {
		return listByArgs(org, listByLiterals{driver: driver, product: product, owner: owner, hasProduct: hasProduct, hasOwner: hasOwner, tag: tag, term1: term})
	}
	for _, c := range []struct {
		name string
		args []string
		most int64
	}{
		{"a rare word", args("term", none, none, false, false, "", "rare"), 10},
		{"a common word", args("term", none, none, false, false, "", "common"), 200},
		{"a tag every Project has", args("tag", none, none, false, false, "bulk", ""), 200},
		{"a Product every Project is part of", args("product", uuidArg(product.ID), none, false, false, "", ""), 110},
		{"a Product and a tag, walking the Product", args("product", uuidArg(product.ID), none, false, false, "bulk", ""), 210},
		{"a rare Product", args("product", uuidArg(rare.ID), none, false, false, "", ""), scaleRareProduct + 3},
		{"a rare Product and the tag every Project has, walking the Product", args("product", uuidArg(rare.ID), none, false, false, "bulk", ""), 3 * scaleRareProduct},
		{"a rare owner", args("owner", none, uuidArg(bob), false, false, "", ""), scaleRareOwner + 3},
		{"a rare owner and the tag every Project has, walking the owner", args("owner", none, uuidArg(bob), false, false, "bulk", ""), 3 * scaleRareOwner},
		{"a common Product and a rare owner, walking the owner", args("owner", uuidArg(product.ID), uuidArg(bob), true, false, "", ""), 3 * scaleRareOwner},
	} {
		plan := testlib.ExplainGenericBound(t, w.appURL, org.String(), scaleQueries, "listBy", c.args...)
		t.Logf("%-66s indexes %v, rows read %d, thrown away %d", c.name, plan.Indexes, plan.Read, plan.Discarded)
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

// The index a list walks is the one of the filter that selects the fewest Projects, whatever the order the filters are listed in: a
// rare Product with a tag every Project has walks the Product, a rare owner the owner, a rare word the word, and filters that all
// select many go by the order star, identifier, field, Product, owner, tag, word. The words are read rarest first.
func TestTheListWalksTheIndexOfTheFilterThatSelectsTheFewest(t *testing.T) {
	w := newWorld(t)
	_, product, rare := fillScale(t, w)
	for _, c := range []struct {
		name      string
		query     inventory.ProjectQuery
		kind      string
		firstWord string
		found     int
	}{
		{"a rare Product and a common tag", inventory.ProjectQuery{Product: rare.ID, Tag: "bulk"}, "product", "", scaleRareProduct},
		{"a rare owner and a common tag", inventory.ProjectQuery{Owner: bob, Tag: "bulk"}, "owner", "", scaleRareOwner},
		{"a common Product and a rare owner", inventory.ProjectQuery{Product: product.ID, Owner: bob}, "owner", "", 0},
		{"a rare Product and a rare owner", inventory.ProjectQuery{Product: rare.ID, Owner: bob}, "owner", "", scaleRareOwner},
		{"a common tag and a rare word", inventory.ProjectQuery{Tag: "bulk", Q: "rare"}, "term", "rare", scaleRare},
		{"a rare Product and two words", inventory.ProjectQuery{Product: rare.ID, Q: "common rare"}, "term", "rare", scaleRare},
		{"a common Product and a common tag go by the order of the kinds", inventory.ProjectQuery{Product: product.ID, Tag: "bulk"}, "product", "", -1},
		{"a Product alone", inventory.ProjectQuery{Product: rare.ID}, "product", "", scaleRareProduct},
		{"two words alone put the rarer first", inventory.ProjectQuery{Q: "common rare"}, "", "rare", scaleRare},
		{"a word alone", inventory.ProjectQuery{Q: "common"}, "", "common", -1},
	} {
		var kind string
		var words []string
		if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			kind, words, err = w.r.ChosenIndex(ctx, u, c.query)
			return err
		}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if kind != c.kind || (c.firstWord != "" && words[0] != c.firstWord) {
			t.Errorf("%s walks %q, words %v; want %q first word %q", c.name, kind, words, c.kind, c.firstWord)
		}
		if c.found >= 0 {
			q := c.query
			q.Limit = 101
			if got := w.walk(t, q); len(got) != c.found {
				t.Errorf("%s lists %d Projects, want %d", c.name, len(got), c.found)
			}
		}
	}
}

// listByLiterals are the values of the statement of the lists, as text a plan probe reads; what is left empty is switched off.
type listByLiterals struct {
	driver, product, owner   string
	hasProduct, hasOwner     bool
	tag, term1, term2, term3 string
	scanLimit, rowLimit      int
}

// listByArgs are the literals of the statement of the lists in the order the generated statement numbers them.
func listByArgs(org uuid.UUID, v listByLiterals) []string {
	zero := uuidArg(uuid.Nil)
	if v.product == "" {
		v.product = "NULL::uuid"
	}
	if v.owner == "" {
		v.owner = "NULL::uuid"
	}
	v.scanLimit, v.rowLimit = cmp.Or(v.scanLimit, 2000), cmp.Or(v.rowLimit, 100)
	quote := func(s string) string { return "'" + s + "'" }
	return []string{fmt.Sprint(v.hasProduct), fmt.Sprint(v.hasOwner), uuidArg(org), v.product, v.owner, quote(v.tag), quote(v.driver), "false", zero, "false", zero, "''",
		"false", zero, "''", quote(v.term1), quote(v.term2), quote(v.term3), "''", zero, fmt.Sprint(v.scanLimit), fmt.Sprint(v.rowLimit)}
}
