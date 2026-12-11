package migcheck

import (
	"testing"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// trig is a trigger as the parser makes it, with the parts the check reads.
type trig struct {
	schema, fnSchema string
	row              bool
	timing           int32
	transition       bool
	deferrable       bool
}

func (c trig) stmt() *pg.CreateTrigStmt {
	s := &pg.CreateTrigStmt{
		Relation: &pg.RangeVar{Schemaname: c.schema, Relname: "t"},
		Funcname: []*pg.Node{pg.MakeStrNode(c.fnSchema), pg.MakeStrNode("f")},
		Row:      c.row, Timing: c.timing, Deferrable: c.deferrable,
	}
	if c.transition {
		s.TransitionRels = []*pg.Node{{}}
	}
	return s
}

// The kernel may make a guard that runs for each row before a change and a count that runs once after a statement and reads the
// rows it changed; every other shape of trigger is refused.
func TestOnlyTheTwoShapesOfTriggerAreOnesTheKernelMayMake(t *testing.T) {
	const before, after = triggerBefore, triggerAfter
	for _, c := range []struct {
		name string
		trig trig
		ok   bool
	}{
		{"a guard", trig{"kernel", "kernel", true, before, false, false}, true},
		{"a count", trig{"kernel", "kernel", false, after, true, false}, true},
		{"after each row", trig{"kernel", "kernel", true, after, false, false}, false},
		{"after each row, reading the rows", trig{"kernel", "kernel", true, after, true, false}, false},
		{"after a statement that reads nothing", trig{"kernel", "kernel", false, after, false, false}, false},
		{"before a statement", trig{"kernel", "kernel", false, before, false, false}, false},
		{"before each row, reading the rows", trig{"kernel", "kernel", true, before, true, false}, false},
		{"a deferred constraint", trig{"kernel", "kernel", false, after, true, true}, false},
		{"another schema's table", trig{"other", "kernel", true, before, false, false}, false},
		{"another schema's function", trig{"kernel", "other", true, before, false, false}, false},
	} {
		if got := kernelTriggerShape(c.trig.stmt()); got != c.ok {
			t.Errorf("%s: allowed %v, want %v", c.name, got, c.ok)
		}
	}
	if kernelTriggerShape(&pg.CreateTrigStmt{}) {
		t.Error("a trigger with no table was allowed")
	}
}
