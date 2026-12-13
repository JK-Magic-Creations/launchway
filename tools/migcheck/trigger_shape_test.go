package migcheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// trig is a trigger as the parser makes it, with the parts the check reads.
type trig struct {
	schema, table, fnSchema string
	row                     bool
	timing                  int32
	transition              bool
	deferrable              bool
	when                    bool
}

func (c trig) stmt() *pg.CreateTrigStmt {
	s := &pg.CreateTrigStmt{
		Relation: &pg.RangeVar{Schemaname: c.schema, Relname: c.table},
		Funcname: []*pg.Node{pg.MakeStrNode(c.fnSchema), pg.MakeStrNode("f")},
		Row:      c.row, Timing: c.timing, Deferrable: c.deferrable,
	}
	if c.transition {
		s.TransitionRels = []*pg.Node{{}}
	}
	if c.when {
		s.WhenClause = &pg.Node{}
	}
	return s
}

// The kernel may make a guard that runs for each row before a change, and a count that runs once after a statement on the table of
// jobs and reads the rows it changed; every other shape of trigger is refused, and so is any trigger with a condition (a condition
// is logic that the code reading the statements cannot see).
func TestOnlyTheTwoShapesOfTriggerAreOnesTheKernelMayMake(t *testing.T) {
	const before, after = triggerBefore, triggerAfter
	for _, c := range []struct {
		name string
		trig trig
		ok   bool
	}{
		{"a guard", trig{"kernel", "job_orgs", "kernel", true, before, false, false, false}, true},
		{"a count on the jobs", trig{"kernel", "jobs", "kernel", false, after, true, false, false}, true},
		{"a count on another table", trig{"kernel", "organizations", "kernel", false, after, true, false, false}, false},
		{"a guard with a condition", trig{"kernel", "job_orgs", "kernel", true, before, false, false, true}, false},
		{"a count with a condition", trig{"kernel", "jobs", "kernel", false, after, true, false, true}, false},
		{"after each row", trig{"kernel", "jobs", "kernel", true, after, false, false, false}, false},
		{"after each row, reading the rows", trig{"kernel", "jobs", "kernel", true, after, true, false, false}, false},
		{"after a statement that reads nothing", trig{"kernel", "jobs", "kernel", false, after, false, false, false}, false},
		{"before a statement", trig{"kernel", "jobs", "kernel", false, before, false, false, false}, false},
		{"before each row, reading the rows", trig{"kernel", "jobs", "kernel", true, before, true, false, false}, false},
		{"a deferred constraint", trig{"kernel", "jobs", "kernel", false, after, true, true, false}, false},
		{"another schema's table", trig{"other", "jobs", "kernel", true, before, false, false, false}, false},
		{"another schema's function", trig{"kernel", "jobs", "other", true, before, false, false, false}, false},
	} {
		if got := kernelTriggerShape(c.trig.stmt()); got != c.ok {
			t.Errorf("%s: allowed %v, want %v", c.name, got, c.ok)
		}
	}
	if kernelTriggerShape(&pg.CreateTrigStmt{}) {
		t.Error("a trigger with no table was allowed")
	}
}

// The mark of the ledger's record is one exact trigger: after each statement that inserts into kernel.record_entries, reading the
// new rows, running kernel.unit_recorded. Any other table, timing, event, function, transition or argument is refused: each file
// of testdata/record-mark is one trigger, allowed when its name starts with "allow-" and refused when it starts with "refuse-".
func TestTheMarkOfTheLedgersRecordIsOneExactTrigger(t *testing.T) {
	dir := os.DirFS(filepath.Join("testdata", "record-mark"))
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		t.Fatal(err)
	}
	allowed := 0
	for _, e := range entries {
		text, err := fs.ReadFile(dir, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		tree, err := pg.Parse(string(text))
		if err != nil {
			t.Fatal(err)
		}
		want := strings.HasPrefix(e.Name(), "allow-")
		if !want && !strings.HasPrefix(e.Name(), "refuse-") {
			t.Fatalf("%s says neither allow- nor refuse-", e.Name())
		}
		if want {
			allowed++
		}
		if got := kernelTriggerShape(tree.Stmts[0].Stmt.GetCreateTrigStmt()); got != want {
			t.Errorf("%s: allowed %v, want %v", e.Name(), got, want)
		}
	}
	if allowed != 1 || len(entries) < 2 {
		t.Errorf("the fixtures hold %d allowed triggers of %d, want one and the rest refused", allowed, len(entries))
	}
}
