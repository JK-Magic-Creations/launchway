package wall

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// Module is what the suite needs of a module. Q is the type the module's sqlc writes (Queries).
type Module[Q any] struct {
	// Name is the module's name: its migration source and its one database schema.
	Name string
	// Migrations is the module's migrations, as it hands them to the kernel.
	Migrations module.Migrations
	// New wraps a handle in the module's generated queries, usually
	//   func(tx tenancy.Tx) *notesdb.Queries { return notesdb.New(tx) }
	New func(tx tenancy.Tx) *Q
	// Seed writes a few rows for one Organization into every table of the module, through the module's own insert queries.
	// tag is a short text that differs for each Organization: put it in the names and other text so a row of one
	// Organization can be told from a row of the other. Ids must be fresh (uuid.NewV7). Seed is run bound to the
	// Organization, so org is the id to put in the org_id column.
	Seed func(ctx context.Context, q *Q, org uuid.UUID, tag string) error
	// Tune, when set, is called for each query that takes a struct of parameters, with the query's name and a pointer to
	// the struct the suite made, so a field that must have a particular value (a state from a list) can be set. Queries
	// that take plain values need nothing.
	Tune func(query string, params any)
}

// SourceOf is the migration source of a module, the form the data layer's runner takes.
func SourceOf(name string, m module.Migrations) data.Source {
	return data.Source{Name: name, FS: m.FS, Dir: m.Dir}
}

// Kind says what a Finding is about.
type Kind string

// The kinds of finding.
const (
	// NoScopeColumn: a table of the module has no org_id column.
	NoScopeColumn Kind = "no-scope-column"
	// NotWalled: a table of the module has no row-level security that is enabled and forced.
	NotWalled Kind = "not-walled"
	// EmptyTable: Seed left a table with no rows for an Organization.
	EmptyTable Kind = "empty-table"
	// UnboundSeesRows: a transaction bound to no Organization could see rows of a table.
	UnboundSeesRows Kind = "unbound-sees-rows"
	// ReadLeak: a query returned a value that belongs to the other Organization.
	ReadLeak Kind = "read-leak"
	// WriteLeak: a query changed the other Organization's rows.
	WriteLeak Kind = "write-leak"
	// CannotCall: the suite could not run a query with plain values, so it proved nothing about it.
	CannotCall Kind = "cannot-call"
)

// Finding is one thing the suite found wrong with a module.
type Finding struct {
	Kind Kind
	// Table is "schema.table" for a finding about a table.
	Table string
	// Query is the name of the query for a finding about a query.
	Query string
	// Detail says more.
	Detail string
}

func (f Finding) String() string {
	var about []string
	if f.Table != "" {
		about = append(about, "table "+f.Table)
	}
	if f.Query != "" {
		about = append(about, "query "+f.Query)
	}
	return fmt.Sprintf("%s: %s: %s", f.Kind, strings.Join(about, ", "), f.Detail)
}

// Result is what the suite saw and what it found.
type Result struct {
	// Tables are the tables of the module the suite found in the catalogue ("schema.table").
	Tables []string
	// Queries are the queries it found by reflection and ran.
	Queries []string
	// Findings are what is wrong. An empty list is a pass.
	Findings []Finding
}

// Run runs the suite on a module and fails the test for each finding.
func Run[Q any](t testing.TB, m Module[Q]) {
	t.Helper()
	res := Check(t, m)
	if len(res.Tables) == 0 || len(res.Queries) == 0 {
		t.Errorf("the suite saw %d tables and %d queries: a run that sees nothing proves nothing", len(res.Tables), len(res.Queries))
	}
	for _, f := range res.Findings {
		t.Errorf("%s", f)
	}
}

// Check runs the suite on a module and returns what it found, for a test that expects findings.
func Check[Q any](t testing.TB, m Module[Q]) Result {
	t.Helper()
	if m.Name == "" || m.New == nil || m.Seed == nil {
		t.Fatal("wall: a module needs a name, a New and a Seed")
	}
	if _, err := fs.Stat(m.Migrations.FS, orDefault(m.Migrations.Dir, "migrations")); err != nil {
		t.Fatalf("wall: the module's migrations: %v", err)
	}
	return run(t, target{
		name:       m.Name,
		source:     SourceOf(m.Name, m.Migrations),
		newQueries: func(tx tenancy.Tx) any { return m.New(tx) },
		seed: func(ctx context.Context, tx tenancy.Tx, org uuid.UUID, tag string) error {
			return m.Seed(ctx, m.New(tx), org, tag)
		},
		tune: m.Tune,
	})
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// target is a module with its types taken away: the suite below works on this.
type target struct {
	name       string
	source     data.Source
	newQueries func(tx tenancy.Tx) any
	seed       func(ctx context.Context, tx tenancy.Tx, org uuid.UUID, tag string) error
	tune       func(query string, params any)
}

// side is one of the two Organizations and what the suite learned about its rows.
type side struct {
	label string
	org   tenancy.Organization
	tag   string
	// before is the dump of each table, bound to the Organization, right after Seed.
	before map[string]string
	// tokens are the values of the Organization's rows: ids and text.
	tokens tokenSet
}

func run(t testing.TB, tg target) Result {
	t.Helper()
	ctx := t.Context()
	cell := NewCell(t, tg.source)
	var res Result
	tables := moduleTables(ctx, t, cell, tg, &res)
	if len(tables) == 0 {
		return res
	}
	a := newSide(t, cell, "A", "alpha", "wall-a")
	b := newSide(t, cell, "B", "bravo", "wall-b")
	for _, s := range []*side{a, b} {
		if err := tenancy.InOrg(ctx, admin.OrgScope(s.org), tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return tg.seed(ctx, tx, s.org.ID(), s.tag)
		}); err != nil {
			t.Fatalf("wall: Seed for Organization %s: %v", s.label, err)
		}
		s.before = dumpAll(ctx, t, s.org, tables)
		for _, table := range tables {
			if s.before[table] == "[]" {
				res.Findings = append(res.Findings, Finding{Kind: EmptyTable, Table: table, Detail: "Seed wrote no row of this table for Organization " + s.label})
			}
		}
		s.tokens = tokensOf(t, s.before)
	}
	res.Findings = append(res.Findings, unboundFindings(ctx, t, cell, tables)...)
	pairs := [][2]*side{{a, b}, {b, a}}
	for _, pair := range pairs {
		attackReads(ctx, t, tg, pair[0], pair[1], &res)
	}
	for _, pair := range pairs {
		attackWrites(ctx, t, tg, tables, pair[0], pair[1], &res)
	}
	slices.SortFunc(res.Findings, func(x, y Finding) int { return compareFindings(x, y) })
	return res
}

func compareFindings(x, y Finding) int {
	if c := compareStrings(string(x.Kind), string(y.Kind)); c != 0 {
		return c
	}
	if c := compareStrings(x.Table, y.Table); c != 0 {
		return c
	}
	return compareStrings(x.Query+x.Detail, y.Query+y.Detail)
}

func compareStrings(x, y string) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// moduleTables finds the module's tables in the catalogue, records them in res and reports the ones that break the rules.
func moduleTables(ctx context.Context, t testing.TB, cell *admin.Cell, tg target, res *Result) []string {
	t.Helper()
	all, err := cell.Tables(ctx)
	if err != nil {
		t.Fatalf("wall: read the catalogue: %v", err)
	}
	var out []string
	for _, tb := range all {
		if tb.Schema != tg.name {
			continue
		}
		name := tb.Schema + "." + tb.Name
		res.Tables = append(res.Tables, name)
		switch {
		case !tb.HasScope:
			res.Findings = append(res.Findings, Finding{Kind: NoScopeColumn, Table: name, Detail: "every table of a module has the org_id column"})
		case !tb.Walled:
			res.Findings = append(res.Findings, Finding{Kind: NotWalled, Table: name, Detail: "the migration does not call SELECT kernel.wall for it"})
			out = append(out, name)
		default:
			out = append(out, name)
		}
	}
	return out
}

func newSide(t testing.TB, cell *admin.Cell, label, tag, slug string) *side {
	t.Helper()
	o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug, Name: "Wall suite " + label})
	if err != nil {
		t.Fatalf("wall: make Organization %s: %v", label, err)
	}
	return &side{label: label, org: o, tag: tag}
}
