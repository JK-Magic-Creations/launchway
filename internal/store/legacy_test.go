package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestDropBaseTakesTheColumnAndItsArgumentOut(t *testing.T) {
	for _, c := range []struct {
		in    string
		args  []any
		want  string
		wantA []any
	}{
		{`SELECT x FROM caches WHERE base_id = ? AND id = ?`, []any{"b", "i"}, `SELECT x FROM caches WHERE id = ?`, []any{"i"}},
		{`SELECT x FROM runners WHERE base_id = ? ORDER BY last_seen DESC`, []any{"b"}, `SELECT x FROM runners WHERE 1 = 1 ORDER BY last_seen DESC`, []any{}},
		{`INSERT INTO caches(base_id, id, project) VALUES(?,?,?)`, []any{"b", "i", "p"}, `INSERT INTO caches(id, project) VALUES(?,?)`, []any{"i", "p"}},
		{`INSERT INTO cache_usage(base_id, project, bytes) VALUES(?, ?, 0) ON CONFLICT(base_id, project) DO NOTHING`, []any{"b", "p"},
			`INSERT INTO cache_usage(project, bytes) VALUES(?, 0) ON CONFLICT(project) DO NOTHING`, []any{"p"}},
		{`UPDATE caches SET a = ? WHERE base_id = ? AND id = ? AND status = ?`, []any{1, "b", "i", "s"}, `UPDATE caches SET a = ? WHERE id = ? AND status = ?`, []any{1, "i", "s"}},
		{`SELECT c.id FROM caches c WHERE c.base_id = ? AND c.status = ? AND (c.last_used_at < ?)`, []any{"b", "s", 5},
			`SELECT c.id FROM caches c WHERE c.status = ? AND (c.last_used_at < ?)`, []any{"s", 5}},
		{`SELECT 1 FROM leases l LEFT JOIN runners ru ON ru.id = l.runner AND ru.base_id = ? GROUP BY 1`, []any{"b"},
			`SELECT 1 FROM leases l LEFT JOIN runners ru ON ru.id = l.runner AND 1 = 1 GROUP BY 1`, []any{}},
		{`SELECT 1 FROM steps`, []any{1}, `SELECT 1 FROM steps`, []any{1}},
	} {
		got, a := dropBase(c.in, c.args)
		if got != c.want || len(a) != len(c.wantA) {
			t.Errorf("dropBase(%q)\n got %q %v\nwant %q %v", c.in, got, a, c.want, c.wantA)
			continue
		}
		for i := range a {
			if a[i] != c.wantA[i] {
				t.Errorf("dropBase(%q): argument %d is %v, want %v", c.in, i, a[i], c.wantA[i])
			}
		}
	}
}

// Every statement of the roster and of the caches comes out of dropBase without a base_id and with its placeholders and
// arguments in step, so that a statement of a shape the rewriter does not know cannot be added unnoticed.
func TestEveryRosterAndCacheStatementFitsADatabaseWithoutBaseID(t *testing.T) {
	fset := token.NewFileSet()
	checked := 0
	for _, name := range []string{"roster.go", "caches.go"} {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			l, ok := n.(*ast.BasicLit)
			if !ok || l.Kind != token.STRING {
				return true
			}
			text, _ := strconv.Unquote(l.Value)
			if !regexp.MustCompile(`^\s*(SELECT|INSERT|UPDATE|DELETE)\b`).MatchString(text) || !strings.Contains(text, "base_id") {
				return true
			}
			args := make([]any, strings.Count(text, "?"))
			got, a := dropBase(text, args)
			checked++
			if strings.Contains(got, "base_id") {
				t.Errorf("%s: base_id is still in %q", fset.Position(l.Pos()), got)
			}
			if strings.Count(got, "?") != len(a) {
				t.Errorf("%s: %d placeholders and %d arguments after the rewrite of %q", fset.Position(l.Pos()), strings.Count(got, "?"), len(a), got)
			}
			if strings.Contains(got, "WHERE AND") || strings.Contains(got, "AND AND") || strings.Contains(got, "AND )") || strings.Contains(got, "WHERE ORDER") {
				t.Errorf("%s: a broken condition in %q", fset.Position(l.Pos()), got)
			}
			return true
		})
	}
	if checked < 40 {
		t.Errorf("only %d statements were checked", checked)
	}
}
