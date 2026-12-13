package migcheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// kindsFile is a file of tools/migcheck/testdata/kinds.
func kindsFile(t *testing.T, name string) string {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS(filepath.Join("testdata", "kinds")), name+".sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// kernelFiles are migrations of the kernel source numbered from first: the base, then each change in turn.
func kernelFiles(t *testing.T, first int32, changes ...string) []data.Migration {
	t.Helper()
	files := []data.Migration{{Source: data.KernelName, Version: first, Name: "base", Transactional: true, SQL: kindsFile(t, "base")}}
	for i, sql := range changes {
		name := "change"
		if i == len(changes)-1 && sql[0] == '-' {
			name, sql = "contract_change", sql[1:]
		}
		files = append(files, data.Migration{Source: data.KernelName, Version: first + int32(i) + 1, Name: name, Transactional: true, SQL: sql})
	}
	return files
}

// A trigger on a table an earlier file made, and a function an earlier file made, replaced, change in place what an older build's
// writes do: above the files applied before the rule, an expanding file may do neither, and a removing file may, as its tightening.
func TestATriggerOnAnOlderTableAndAReplacedFunctionAreTightenings(t *testing.T) {
	rules := Rules{ScopeColumn: "org_id", KernelStatements: []KernelStatement{{Statement: "create-function"}, {Statement: "create-trig"}}}
	above := appliedThrough(data.KernelName) + 1
	for name, sql := range map[string]string{"a trigger": kindsFile(t, "trigger"), "a replaced function": kindsFile(t, "replace")} {
		if got := rulesOf(CheckStatements(kernelFiles(t, above, sql), rules)); !slices.Contains(got, RuleExpandTightens) {
			t.Errorf("%s in an expanding file was not refused: %v", name, got)
		}
		if got := rulesOf(CheckStatements(kernelFiles(t, above, "-"+sql), rules)); len(got) != 0 {
			t.Errorf("%s in a removing file was refused: %v", name, got)
		}
		// A file at or below the baseline was applied before the rule, and is judged as it was then.
		if got := rulesOf(CheckStatements(kernelFiles(t, appliedThrough(data.KernelName)-1, sql), rules)); slices.Contains(got, RuleExpandTightens) {
			t.Errorf("%s in an applied file was refused: %v", name, got)
		}
	}
	// A trigger on a table the same file makes, and a new function, are additions.
	if got := rulesOf(CheckStatements(kernelFiles(t, above, kindsFile(t, "fresh")), rules)); len(got) != 0 {
		t.Errorf("a new table with its trigger was refused: %v", got)
	}
}

// checks reads each statement of a file of testdata/kinds: its CHECK, and the defaults of the columns it adds.
func checks(t *testing.T, name string) (exprs []*pg.Node, rows []map[string]*pg.Node) {
	t.Helper()
	tree, err := pg.Parse(kindsFile(t, name))
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range tree.Stmts {
		row := map[string]*pg.Node{}
		var expr *pg.Node
		for _, cmd := range st.Stmt.GetAlterTableStmt().Cmds {
			def := cmd.GetAlterTableCmd().Def
			if c := def.GetConstraint(); c != nil {
				expr = c.RawExpr
			}
			col := def.GetColumnDef()
			for _, c := range col.GetConstraints() {
				if c.GetConstraint().Contype == pg.ConstrType_CONSTR_DEFAULT {
					row[col.Colname] = c.GetConstraint().RawExpr
				}
			}
		}
		exprs, rows = append(exprs, expr), append(rows, row)
	}
	return exprs, rows
}

// A CHECK passes the older build's row when it is true or NULL with each column's default or NULL; what cannot be proved fails.
func TestTheEvaluationOfACheckProvesOnlyWhatItCan(t *testing.T) {
	for name, want := range map[string]bool{"passes": true, "fails": false} {
		exprs, rows := checks(t, name)
		for i := range exprs {
			if got := passes(exprs[i], rows[i]); got != want {
				t.Errorf("%s, statement %d: passes %t", name, i+1, got)
			}
		}
	}
}
