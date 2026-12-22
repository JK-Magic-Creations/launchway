package testlib

import (
	"embed"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
)

// orgRowsSQL holds the statements of OrgRows, as files: each takes the text that goes where its %s is.
//
//go:embed orgrows/*.sql
var orgRowsSQL embed.FS

// OrgRows fills, counts and removes the rows of Organizations in the tables of a test's own database that have an org_id column, as
// the owner login. The tables, their columns and their keys are read from the catalogue, so a table added later is covered with
// nothing to name here. Making one takes the checks off those tables, so that any row can be written; the keys stay.
type OrgRows struct {
	db     *pgx.Conn
	tables []orgTable
}

type orgColumn struct {
	name, kind, label   string
	needed              bool
	referTable, referTo string
}

type orgTable struct {
	name string
	// forced is true when the wall holds the table's owner too.
	forced  bool
	columns []orgColumn
}

// orgValue is an expression that makes a value of the type, empty for a type it does not know.
func orgValue(kind string) string {
	return map[string]string{
		"uuid": "gen_random_uuid()", "text": "'x' || md5(random()::text)", "varchar": "'x' || md5(random()::text)", "int2": "1", "int4": "1", "int8": "1",
		"bool": "false", "timestamptz": "now()", "timestamp": "now()", "date": "current_date", "numeric": "1", "float8": "1", "float4": "1",
		"bytea": "decode(md5(random()::text) || md5(random()::text) || md5(random()::text), 'hex')", "jsonb": "'{}'::jsonb", "json": "'{}'::json",
		"interval": "interval '1 second'", "inet": "'127.0.0.1'::inet", "tsvector": "''::tsvector",
		"_text": "'{}'::text[]", "_uuid": "'{}'::uuid[]", "_int2": "'{}'::int2[]", "_int4": "'{}'::int4[]", "_int8": "'{}'::int8[]", "_bytea": "'{}'::bytea[]",
	}[kind]
}

// lowID makes an id that sorts before the ids made at random or by time.
const lowID = "('00000000-0000' || substr(gen_random_uuid()::text, 14))::uuid"

// NewOrgRows reads the tables of the database of appURL whose names (schema.table) begin with prefix.
func NewOrgRows(t testing.TB, appURL, prefix string) *OrgRows {
	t.Helper()
	db, err := pgx.Connect(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := cleanup.Context()
		defer cancel()
		if cerr := db.Close(ctx); cerr != nil {
			t.Error(cerr)
		}
	})
	r := &OrgRows{db: db}
	var table string
	var forced bool
	var c orgColumn
	r.each(t, "columns", []any{&table, &c.name, &c.kind, &c.label, &c.needed, &forced}, func() {
		if !strings.HasPrefix(table, prefix) {
			return
		}
		if len(r.tables) == 0 || r.tables[len(r.tables)-1].name != table {
			r.tables = append(r.tables, orgTable{name: table, forced: forced})
		}
		r.tables[len(r.tables)-1].columns = append(r.tables[len(r.tables)-1].columns, c)
	})
	var parent, from, to string
	r.each(t, "keys", []any{&table, &parent, &from, &to}, func() {
		i := slices.IndexFunc(r.tables, func(o orgTable) bool { return o.name == table })
		if i < 0 || !slices.ContainsFunc(r.tables, func(o orgTable) bool { return o.name == parent }) {
			return
		}
		j := slices.IndexFunc(r.tables[i].columns, func(c orgColumn) bool { return c.name == from })
		r.tables[i].columns[j].referTable, r.tables[i].columns[j].referTo = parent, to
	})
	var name string
	var checks [][2]string
	r.each(t, "checks", []any{&table, &name}, func() { checks = append(checks, [2]string{table, name}) })
	for _, check := range checks {
		if slices.ContainsFunc(r.tables, func(o orgTable) bool { return o.name == check[0] }) {
			r.run(t, "dropcheck", nil, check[0], check[1])
		}
	}
	return r
}

// Tables is how many tables were found.
func (r *OrgRows) Tables() int { return len(r.tables) }

// emptied is a column left empty to get through a circle of keys, and what fills it once the row it names exists.
type emptied struct{ table, column, value string }

// Fill writes rows of the Organization until every table has one, a table after those it refers to, with a second row in a table
// whose rows may name each other: the row that is named has the lower id. The triggers are off while it writes.
func (r *OrgRows) Fill(t testing.TB, org uuid.UUID) {
	t.Helper()
	r.wall(t, "unforce")
	defer r.wall(t, "force")
	r.triggers(t, "triggersoff")
	defer r.triggers(t, "triggerson")
	done := map[string]bool{}
	var later []emptied
	for circle := false; len(done) < len(r.tables); {
		before := len(done)
		for _, table := range r.tables {
			if done[table.name] || table.waits(done, circle) {
				continue
			}
			later = append(later, r.fillTable(t, org, table, done)...)
			circle = false
		}
		if len(done) == before {
			if circle {
				t.Fatalf("the keys of the tables form a circle that cannot be filled: %d of %d filled", before, len(r.tables))
			}
			circle = true
		}
	}
	for _, l := range later {
		r.run(t, "update", []any{org}, l.table, pgx.Identifier{l.column}.Sanitize(), l.value)
	}
}

// waits says whether the table names one that has no row yet; in a circle only a column that must be filled holds it back.
func (o orgTable) waits(done map[string]bool, circle bool) bool {
	return slices.ContainsFunc(o.columns, func(c orgColumn) bool {
		return c.referTable != "" && c.referTable != o.name && !done[c.referTable] && (c.needed || !circle)
	})
}

// fillTable writes the rows of one table, and says which columns it had to leave empty.
func (r *OrgRows) fillTable(t testing.TB, org uuid.UUID, table orgTable, done map[string]bool) []emptied {
	t.Helper()
	self := slices.ContainsFunc(table.columns, func(c orgColumn) bool { return c.referTable == table.name })
	if r.count(t, org, table.name) == 0 {
		r.insert(t, org, table, done, self, false)
	}
	if self {
		r.insert(t, org, table, done, false, true)
	}
	done[table.name] = true
	var later []emptied
	for _, c := range table.columns {
		if c.referTable != "" && !done[c.referTable] {
			later = append(later, emptied{table.name, c.name, orgStatement(t, "referred", pgx.Identifier{c.referTo}.Sanitize(), c.referTable, org)})
		}
	}
	return later
}

func (r *OrgRows) insert(t testing.TB, org uuid.UUID, table orgTable, done map[string]bool, low, names bool) {
	t.Helper()
	var columns, values []string
	for _, c := range table.columns {
		value := ""
		switch {
		case c.name == "org_id":
			value = "'" + org.String() + "'::uuid"
		case c.name == "id" && c.kind == "uuid" && low:
			value = lowID
		case c.referTable != "":
			// A key to a table with no row yet, or to the table itself from its first row, is left empty.
			if c.referTable == table.name && names || c.referTable != table.name && done[c.referTable] {
				value = orgStatement(t, "referred", pgx.Identifier{c.referTo}.Sanitize(), c.referTable, org)
			}
		case c.needed:
			value = madeValue(t, table.name, c)
		}
		if value != "" {
			columns, values = append(columns, pgx.Identifier{c.name}.Sanitize()), append(values, value)
		}
	}
	r.run(t, "insert", nil, table.name, strings.Join(columns, ", "), strings.Join(values, ", "))
}

// madeValue is an expression for a column that must be filled and names no other row.
func madeValue(t testing.TB, table string, c orgColumn) string {
	t.Helper()
	if c.label != "" {
		return "'" + c.label + "'::" + c.kind
	}
	value := orgValue(c.kind)
	if value == "" {
		t.Fatalf("%s.%s is of the type %s, which OrgRows does not know how to make", table, c.name, c.kind)
	}
	return value
}

// Count is the number of the Organization's rows in each table.
func (r *OrgRows) Count(t testing.TB, org uuid.UUID) map[string]int {
	t.Helper()
	r.wall(t, "unforce")
	defer r.wall(t, "force")
	out := map[string]int{}
	for _, table := range r.tables {
		out[table.name] = r.count(t, org, table.name)
	}
	return out
}

func (r *OrgRows) count(t testing.TB, org uuid.UUID, table string) int {
	t.Helper()
	var n int
	if err := r.db.QueryRow(t.Context(), orgStatement(t, "count", table), org).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// wall lifts the wall for the owner on the tables it holds the owner to, or puts it back: the owner then sees every Organization's
// rows, and each statement names the one it means.
func (r *OrgRows) wall(t testing.TB, which string) {
	t.Helper()
	for _, table := range r.tables {
		if !table.forced {
			continue
		}
		if _, err := r.db.Exec(t.Context(), explainStatement(t, which, table.name)); err != nil {
			t.Fatalf("%s the wall of %s: %v", which, table.name, err)
		}
	}
}

// Delete removes the Organization's rows from the tables whose names it picks, in the order of the names, with their triggers off.
func (r *OrgRows) Delete(t testing.TB, org uuid.UUID, pick func(table string) bool) {
	t.Helper()
	r.wall(t, "unforce")
	defer r.wall(t, "force")
	for _, table := range r.tables {
		if pick(table.name) {
			r.run(t, "triggersoff", nil, table.name)
			r.run(t, "delete", []any{org}, table.name)
			r.run(t, "triggerson", nil, table.name)
		}
	}
}

func (r *OrgRows) triggers(t testing.TB, which string) {
	t.Helper()
	for _, table := range r.tables {
		r.run(t, which, nil, table.name)
	}
}

func orgStatement(t testing.TB, name string, args ...any) string {
	t.Helper()
	text, err := orgRowsSQL.ReadFile("orgrows/" + name + ".sql")
	if err != nil {
		t.Fatal(err)
	}
	statement := strings.TrimSpace(string(text))
	if len(args) == 0 {
		return statement
	}
	return fmt.Sprintf(statement, args...)
}

func (r *OrgRows) run(t testing.TB, name string, params []any, args ...any) {
	t.Helper()
	statement := orgStatement(t, name, args...)
	if _, err := r.db.Exec(t.Context(), statement, params...); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func (r *OrgRows) each(t testing.TB, name string, into []any, row func()) {
	t.Helper()
	rows, err := r.db.Query(t.Context(), orgStatement(t, name))
	if err != nil {
		t.Fatalf("read the catalogue (%s): %v", name, err)
	}
	if _, err = pgx.ForEachRow(rows, into, func() error { row(); return nil }); err != nil {
		t.Fatalf("read the catalogue (%s): %v", name, err)
	}
}
