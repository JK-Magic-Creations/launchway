package wall

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// Module is what the suite needs of a module. Q is the type the module's sqlc writes (Queries).
type Module[Q any] struct {
	// Name is the module's name: its migration source and its one database schema.
	Name string
	// Migrations is the module's migrations, as it hands them to the kernel (a module.Migrations).
	Migrations Migrations
	// New wraps a handle in the module's generated queries, usually
	//   func(tx tenancy.Tx) *notesdb.Queries { return notesdb.New(tx) }
	New func(tx tenancy.Tx) *Q
	// Calls is the table of the module's queries that tools/walltable writes from the generated package: usually
	//   notesdbcalls.Calls()
	// A query added to the package is in the table or `make generated` fails, so the suite runs every query without being
	// told their names.
	Calls call.Table[Q]
	// Seed writes a few rows for one Organization into every table of the module, through the module's own insert queries.
	// tag is a short text that differs for each Organization: put it in the names and other text so a row of one
	// Organization can be told from a row of the other. Ids must be fresh (uuid.NewV7). Seed is run bound to the
	// Organization, so org is the id to put in the org_id column.
	Seed func(ctx context.Context, q *Q, org uuid.UUID, tag string) error
	// Tune is the hook for a query the suite cannot call on its own. When set, it is called for every argument of every query
	// (the context excepted), with the query's name and a pointer to the value the suite made (a *string, a *int32, a
	// *notesdb.AddNoteParams), so a field that must have a particular value (a state from a list) can be set, or a value of a
	// type the suite does not know can be filled in. Without it a query with an argument of a type the suite cannot make is a
	// finding (CannotCall): a query the suite cannot call is a query it proved nothing about.
	Tune func(query string, params any)
	// Tables, when set, names the tables of a part of the kernel itself (a part whose migrations live with the kernel's, in
	// the schema Name = "kernel"): the suite looks at those tables and no other of the schema, and migrates nothing but the
	// kernel's own migrations, so Migrations may be empty. A table named here that is not in the catalogue is a finding of the
	// suite, not a pass.
	Tables []string
}

// Migrations has the shape of module.Migrations, so a module's value is given as it is. The suite cannot name that type: the
// module part imports the parts of the kernel whose own tests run the suite.
type Migrations = struct {
	FS  fs.FS
	Dir string
}

// SourceOf is the migration source of a module, the form the data layer's runner takes.
func SourceOf(name string, m Migrations) data.Source {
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
	// OwnerReachesWall: the owner login, which owns the tables, read or wrote rows its binding does not allow: unbound it read or
	// removed a row or inserted one, or bound to one Organization it saw more than that Organization's rows or inserted a row
	// of another. FORCE ROW LEVEL SECURITY is meant to hold the owner too.
	OwnerReachesWall Kind = "owner-reaches-wall"
	// CannotCall: the suite could not run a query with plain values, or could not make a value of a type one of its arguments
	// has, so it proved nothing about it. A module answers it with Tune.
	CannotCall Kind = "cannot-call"
	// AggregateLeak: a query that returns one number returned more than the Organization has rows in any table, so it counted
	// rows of another.
	AggregateLeak Kind = "aggregate-leak"
	// UniqueOracle: a unique constraint is not scoped to the Organization: writing the values of one Organization into
	// another's rows failed because the first holds them.
	UniqueOracle Kind = "unique-oracle"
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
	// Queries are the queries of the module's call table, which it ran.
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
	if missing := m.missing(); missing != "" {
		t.Fatalf("wall: a module needs %s", missing)
	}
	if len(m.Tables) == 0 {
		if _, err := fs.Stat(m.Migrations.FS, orDefault(m.Migrations.Dir, "migrations")); err != nil {
			t.Fatalf("wall: the module's migrations: %v", err)
		}
	}
	return run(t, targetOf(m))
}

// targetOf is the module with its types taken away.
func targetOf[Q any](m Module[Q]) target {
	return target{
		name:   m.Name,
		only:   m.Tables,
		source: SourceOf(m.Name, m.Migrations),
		calls:  tableOf(m),
		seed: func(ctx context.Context, tx tenancy.Tx, org uuid.UUID, tag string) error {
			return m.Seed(ctx, m.New(tx), org, tag)
		},
		tune: m.Tune,
	}
}

// missing names what a module lacks of what the suite needs, or "".
func (m Module[Q]) missing() string {
	switch {
	case m.Name == "":
		return "a name"
	case m.New == nil:
		return "a New"
	case m.Seed == nil:
		return "a Seed"
	}
	if problems := m.Calls.Problems(); len(problems) > 0 {
		return "a whole table of its queries (Calls, written by tools/walltable): " + strings.Join(problems, "; ")
	}
	return ""
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// target is a module with its types taken away: the suite below works on this.
type target struct {
	name   string
	only   []string
	source data.Source
	calls  []targetCall
	seed   func(ctx context.Context, tx tenancy.Tx, org uuid.UUID, tag string) error
	tune   func(query string, params any)
}

// targetCall is one query of a module with its type taken away.
type targetCall struct {
	name        string
	unsupported []string
	run         func(ctx context.Context, tx tenancy.Tx, v call.Values, tune call.TuneFunc) call.Outcome
}

func tableOf[Q any](m Module[Q]) []targetCall {
	out := make([]targetCall, 0, len(m.Calls.Calls))
	for _, c := range m.Calls.Calls {
		out = append(out, targetCall{name: c.Name, unsupported: c.Unsupported,
			run: func(ctx context.Context, tx tenancy.Tx, v call.Values, tune call.TuneFunc) call.Outcome {
				return c.Run(ctx, m.New(tx), v, tune)
			}})
	}
	return out
}

// queryNames are the names of the module's queries, sorted.
func (tg target) queryNames() []string {
	out := make([]string, 0, len(tg.calls))
	for _, c := range tg.calls {
		out = append(out, c.name)
	}
	slices.Sort(out)
	return out
}

// find is the query of the name; the names come from the table, so it is there.
func (tg target) find(name string) targetCall {
	for _, c := range tg.calls {
		if c.name == name {
			return c
		}
	}
	return targetCall{name: name}
}

// side is one of the two Organizations and what the suite learned about its rows.
type side struct {
	label string
	org   tenancy.Organization
	tag   string
	// before is the dump of each table, bound to the Organization, right after Seed.
	before map[string]string
	// mostRows is the number of rows of its fullest table right after Seed: a number a query returns must not exceed it.
	mostRows int
	// tokens are the values of the Organization's rows: ids and text.
	tokens tokenSet
}

func run(t testing.TB, tg target) Result {
	t.Helper()
	ctx := t.Context()
	var cell *admin.Cell
	var appURL string
	if len(tg.only) > 0 {
		cell, appURL = NewCellAt(t)
	} else {
		cell, appURL = NewCellAt(t, tg.source)
	}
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
		s.mostRows = mostRows(s.before)
		for _, table := range tables {
			if s.before[table] == "[]" {
				res.Findings = append(res.Findings, Finding{Kind: EmptyTable, Table: table, Detail: "Seed wrote no row of this table for Organization " + s.label})
			}
		}
		s.tokens = tokensOf(t, s.before)
	}
	res.Findings = append(res.Findings, unboundFindings(ctx, t, cell, tables)...)
	res.Findings = append(res.Findings, ownerFindings(ctx, t, appURL, tables, a, b)...)
	pairs := [][2]*side{{a, b}, {b, a}}
	for _, pair := range pairs {
		attackReads(ctx, t, tg, pair[0], pair[1], &res)
	}
	for _, pair := range pairs {
		attackWrites(ctx, t, tg, tables, pair[0], pair[1], &res)
	}
	for _, pair := range pairs {
		uniqueFindings(ctx, t, tg, pair[0], pair[1], &res)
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
		if tb.Schema != tg.name || (len(tg.only) > 0 && !slices.Contains(tg.only, tb.Name)) {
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
	for _, want := range tg.only {
		if !slices.Contains(res.Tables, tg.name+"."+want) {
			res.Findings = append(res.Findings, Finding{Kind: NoScopeColumn, Table: tg.name + "." + want, Detail: "the table is named for the suite and is not in the catalogue"})
		}
	}
	return out
}

func newSide(t testing.TB, cell *admin.Cell, label, tag, slug string) *side {
	t.Helper()
	o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
	if err != nil {
		t.Fatalf("wall: make Organization %s: %v", label, err)
	}
	return &side{label: label, org: o, tag: tag}
}

// mostRows is how many rows the fullest of the dumps holds.
func mostRows(dumps map[string]string) int {
	most := 0
	for _, d := range dumps {
		var rows []json.RawMessage
		if err := json.Unmarshal([]byte(d), &rows); err == nil {
			most = max(most, len(rows))
		}
	}
	return most
}

// uniqueFindings writes the values the other Organization's Seed wrote into this one's rows, through Seed itself (so any query
// and table the module has is used), and reports a duplicate: a unique constraint that leaves out the Organization refuses
// the second Organization's insert because the first holds the value, and so tells it so.
func uniqueFindings(ctx context.Context, t testing.TB, tg target, self, other *side, res *Result) {
	t.Helper()
	err := tenancy.InOrg(ctx, admin.OrgScope(self.org), tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return tg.seed(ctx, tx, self.org.ID(), other.tag)
	})
	switch {
	case err == nil:
	case tenancy.IsDuplicate(err):
		res.add(Finding{Kind: UniqueOracle, Detail: "Seed for Organization " + self.label + " with the values of Organization " + other.label + " was refused as a duplicate: a unique constraint does not include org_id"})
	default:
		t.Fatalf("wall: Seed for Organization %s with the values of Organization %s: %v (a Seed can be run again with another tag)", self.label, other.label, err)
	}
}
