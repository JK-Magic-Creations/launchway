package testlib

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// explainSQL holds the few statements the plan helpers send, as files (SQL is written in files, not in Go): each takes the
// text that goes where its %s is.
//
//go:embed explainsql/*.sql
var explainSQL embed.FS

func explainStatement(t testing.TB, name string, args ...any) string {
	t.Helper()
	text, err := explainSQL.ReadFile("explainsql/" + name + ".sql")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(strings.TrimSpace(string(text)), args...)
}

// GeneratedQuery returns the text of one generated query, by the name of the constant sqlc wrote for it (the query's name
// with a lower-case first letter), from the Go files of dir (a directory under the repository's root). The plan tests use
// it to ask the database how it would run exactly the statement the program sends.
func GeneratedQuery(t testing.TB, dir, constName string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(Root(t), dir))
	if err != nil || len(entries) == 0 {
		t.Fatalf("read %s: %v", dir, err)
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(Root(t), dir, entry.Name())
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if perr != nil {
			t.Fatalf("read %s: %v", path, perr)
		}
		if text, ok := constText(f, constName); ok {
			return text
		}
	}
	t.Fatalf("no generated query %s in %s", constName, dir)
	return ""
}

// constText finds a string constant by name in a parsed file.
func constText(f *ast.File, name string) (string, bool) {
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || vs.Names[0].Name != name || len(vs.Values) != 1 {
				continue
			}
			if lit, ok := vs.Values[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if text, err := strconv.Unquote(lit.Value); err == nil {
					return text, true
				}
			}
		}
	}
	return "", false
}

// Plan is what the database says about the way it ran one statement.
type Plan struct {
	// SeqScans lists the tables read from beginning to end.
	SeqScans []string
	// Returned is the number of rows the plan's top node handed on.
	Returned int64
	// Indexes names the indexes the plan read, each once, in the order the plan walks them.
	Indexes []string
	// Discarded is the number of rows the scans read and threw away by a filter, summed over the plan.
	Discarded int64
	// IndexConds are the conditions of every scan of an index, as EXPLAIN writes them ("Index Cond"), one per scan node, in the
	// order the plan walks them: a test can hold every scan to a condition on a column (the Organization's, say).
	IndexConds []string
	// Read is the number of rows the scans of tables and indexes produced or threw away, summed over the plan: every row a scan
	// looked at that a node above could see, whether it kept it or not.
	Read int64
	// Sorted is the most rows any one Sort node of the plan was given to sort; zero when nothing is sorted.
	Sorted int64
	// Joins is the number of joins in the plan, of any kind.
	Joins int
	// Buffers is the number of shared buffers the statement hit or read, as the plan's top node counts them (its children's
	// included).
	Buffers int64
	// Touched names the tables (partitions) the scans that ran at least once read, each once.
	Touched []string
	// JIT says whether the statement was compiled to machine code before it ran, which costs more than a short read itself.
	JIT bool
}

// PlanMode is how the probe plans a statement: once for any value (generic), as a prepared statement may, or for the values given
// (custom), as one run with its values is.
type PlanMode string

// The modes of a plan.
const (
	Generic PlanMode = "generic"
	Custom  PlanMode = "custom"
)

// PartitionIndexName is the name the migration runner gives the copy of a partitioned table's index on one partition, for a
// plan test that names the index a statement must walk.
func PartitionIndexName(partition, index string) string {
	return data.PartitionIndexName(partition, index)
}

// Analyze refreshes the planner's statistics of a table, as the owner of the database of appURL, so a plan test sees the plan
// the table's real size would give.
func Analyze(t testing.TB, appURL, table string) {
	t.Helper()
	parts := strings.Split(table, ".")
	if len(parts) > 2 || slices.Contains(parts, "") {
		t.Fatalf("analyze: %q is not a table name", table)
	}
	asOwner(t, appURL, "analyze", parts)
}

// DropIndex drops an index of the test's database, as its owner: for a test of what the program does while an index the step
// after rollout builds is not there yet.
func DropIndex(t testing.TB, appURL, index string) {
	t.Helper()
	parts := strings.Split(index, ".")
	if len(parts) != 2 || slices.Contains(parts, "") {
		t.Fatalf("drop index: %q is not a schema and an index", index)
	}
	asOwner(t, appURL, "dropindex", parts)
}

// asOwner runs the named statement of explainsql on the name given, quoted, as the owner of the database of appURL.
func asOwner(t testing.TB, appURL, statement string, name []string) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	if _, err = pool.Exec(t.Context(), explainStatement(t, statement, pgx.Identifier(name).Sanitize())); err != nil {
		t.Fatalf("%s %s: %v", statement, strings.Join(name, "."), err)
	}
}

// ExplainGeneric runs one generated query as the application login with a generic plan (the plan a prepared statement
// settles on once it has been used a few times, one that cannot look at the values it is run with), and returns what the
// executor did. The query is named, never given as text: queryDir is the directory of the generated code and constName the
// constant sqlc wrote for the query, so what runs is exactly a statement the program sends. literals are the arguments
// written as SQL literals ('c1', '0000...'::uuid, 101), in the order of the statement's placeholders. The statement runs
// inside a transaction that is rolled back.
func ExplainGeneric(t testing.TB, appURL, queryDir, constName string, literals ...string) Plan {
	t.Helper()
	return explainGeneric(t, appURL, "", GeneratedQuery(t, queryDir, constName), literals)
}

// ExplainGenericBound is ExplainGeneric run bound to the Organization org (its id), the way a transaction of the door is, so a
// statement on a walled table sees that Organization's rows and the plan is the one the program gets. An unbound plan on a
// walled table sees no rows and proves nothing.
func ExplainGenericBound(t testing.TB, appURL, org, queryDir, constName string, literals ...string) Plan {
	t.Helper()
	return explainGeneric(t, appURL, org, GeneratedQuery(t, queryDir, constName), literals)
}

// ExplainBound is ExplainGenericBound in the mode given (the plan the database makes for the values, or for any value), after the
// statement setup has run in the same transaction ("" runs none): the generated statement the code runs before the query to set
// how its transaction plans (see GeneratedQuery), so the probe plans as the code does.
func ExplainBound(t testing.TB, appURL, org string, mode PlanMode, setup, queryDir, constName string, literals ...string) Plan {
	t.Helper()
	return explainIn(t, appURL, org, mode, setup, GeneratedQuery(t, queryDir, constName), literals)
}

func explainGeneric(t testing.TB, appURL, org, statement string, literals []string) Plan {
	t.Helper()
	return explainIn(t, appURL, org, Generic, "", statement, literals)
}

func explainIn(t testing.TB, appURL, org string, mode PlanMode, setup, statement string, literals []string) Plan {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), appURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if rerr := tx.Rollback(t.Context()); rerr != nil && !errors.Is(rerr, pgx.ErrTxClosed) {
			t.Errorf("roll back the plan probe: %v", rerr)
		}
	}()
	if mode != Generic && mode != Custom {
		t.Fatalf("explain: %q is not a mode of a plan", mode)
	}
	stmts := []string{explainStatement(t, string(mode)), explainStatement(t, "prepare", statement)}
	if org != "" {
		stmts = append([]string{explainStatement(t, "bind", data.OrgSetting, org)}, stmts...)
	}
	if setup != "" {
		stmts = append([]string{setup}, stmts...)
	}
	for _, stmt := range stmts {
		if _, err = tx.Exec(t.Context(), stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	var doc []byte
	args := ""
	if len(literals) > 0 {
		args = "(" + strings.Join(literals, ", ") + ")"
	}
	run := explainStatement(t, "execute", args)
	if err = tx.QueryRow(t.Context(), run, pgx.QueryExecModeSimpleProtocol).Scan(&doc); err != nil {
		t.Fatalf("%s: %v", run, err)
	}
	return readPlan(t, doc)
}

// planNode is the part of one node of EXPLAIN's JSON the tests read.
type planNode struct {
	NodeType     string     `json:"Node Type"`
	Relation     string     `json:"Relation Name"`
	Index        string     `json:"Index Name"`
	IndexCond    string     `json:"Index Cond"`
	ActualRows   float64    `json:"Actual Rows"`
	Loops        float64    `json:"Actual Loops"`
	RemovedByFlt float64    `json:"Rows Removed by Filter"`
	RemovedByRe  float64    `json:"Rows Removed by Index Recheck"`
	SharedHit    int64      `json:"Shared Hit Blocks"`
	SharedRead   int64      `json:"Shared Read Blocks"`
	Plans        []planNode `json:"Plans"`
}

// joinsOf counts the joins of a plan from the node down.
func joinsOf(n planNode) int {
	joins := 0
	switch n.NodeType {
	case "Nested Loop", "Hash Join", "Merge Join":
		joins = 1
	}
	for _, c := range n.Plans {
		joins += joinsOf(c)
	}
	return joins
}

// isScan says whether a node of a plan reads a table or an index.
func isScan(nodeType string) bool {
	switch nodeType {
	case "Seq Scan", "Index Scan", "Index Only Scan", "Bitmap Heap Scan", "Tid Scan", "Tid Range Scan":
		return true
	}
	return false
}

// HoldAnalyze stops autovacuum from analyzing the partitions of a partitioned table of the test's database, so a test can plan
// against tables the database has no statistics of, for as long as it does not call Analyze itself.
func HoldAnalyze(t testing.TB, appURL, table string) {
	t.Helper()
	parts := strings.Split(table, ".")
	if len(parts) > 2 || slices.Contains(parts, "") {
		t.Fatalf("hold analyze: %q is not a table name", table)
	}
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	rows, err := pool.Query(t.Context(), explainStatement(t, "partitions", pgx.Identifier(parts).Sanitize()))
	if err != nil {
		t.Fatalf("the partitions of %s: %v", table, err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(names) == 0 {
		t.Fatalf("the partitions of %s: %d, %v", table, len(names), err)
	}
	for _, name := range names {
		if _, err = pool.Exec(t.Context(), explainStatement(t, "noautovacuum", name)); err != nil {
			t.Fatalf("hold analyze of %s: %v", name, err)
		}
	}
}

func readPlan(t testing.TB, doc []byte) Plan {
	t.Helper()
	var top []struct {
		Plan planNode       `json:"Plan"`
		JIT  map[string]any `json:"JIT"`
	}
	if err := json.Unmarshal(doc, &top); err != nil || len(top) != 1 {
		t.Fatalf("read the plan: %v", err)
	}
	p := Plan{Returned: int64(top[0].Plan.ActualRows * max(top[0].Plan.Loops, 1)), Buffers: top[0].Plan.SharedHit + top[0].Plan.SharedRead, JIT: top[0].JIT != nil}
	var walk func(n planNode)
	walk = func(n planNode) {
		if n.Index != "" && !slices.Contains(p.Indexes, n.Index) {
			p.Indexes = append(p.Indexes, n.Index)
		}
		if n.Index != "" {
			p.IndexConds = append(p.IndexConds, n.IndexCond)
		}
		if n.NodeType == "Seq Scan" {
			p.SeqScans = append(p.SeqScans, n.Relation)
		}
		p.Discarded += int64((n.RemovedByFlt + n.RemovedByRe) * max(n.Loops, 1))
		if isScan(n.NodeType) && n.Loops > 0 && n.Relation != "" && !slices.Contains(p.Touched, n.Relation) {
			p.Touched = append(p.Touched, n.Relation)
		}
		if isScan(n.NodeType) {
			p.Read += int64((n.ActualRows + n.RemovedByFlt + n.RemovedByRe) * max(n.Loops, 1))
		}
		if n.NodeType == "Sort" {
			for _, c := range n.Plans {
				p.Sorted = max(p.Sorted, int64(c.ActualRows*max(c.Loops, 1)))
			}
		}
		for _, c := range n.Plans {
			walk(c)
		}
	}
	walk(top[0].Plan)
	p.Joins = joinsOf(top[0].Plan)
	return p
}
