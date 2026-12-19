package migcheck

import (
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// SealedDeclared is one column a module's manifest declares as sealed: the module, and the table (as schema.table) and column.
type SealedDeclared struct {
	Module, Table, Column string
}

// CheckSealedDeclarations holds the sealed columns that modules declare to the migrations. A module seals values through the kernel
// only in columns it declares, and a declared column that the migrations do not hold as class secret with enc=sealed is a value the
// kernel would seal into a column that the classification does not know is protected: it fails the gate. A column of another class
// that is sealed is no concern of this rule.
func CheckSealedDeclarations(files []data.Migration, declared []SealedDeclared) []Finding {
	m := BuildModel(files)
	var out []Finding
	for _, d := range declared {
		say := func(format string, args ...any) {
			out = append(out, Finding{Rule: RuleSealedDeclared, Where: d.Module, Message: fmt.Sprintf("%s.%s declared sealed: %s", d.Table, d.Column, fmt.Sprintf(format, args...))})
		}
		t := m.Table(d.Table)
		if t == nil {
			say("the migrations have no such table")
			continue
		}
		c := t.Column(d.Column)
		switch {
		case c == nil:
			say("the table has no such column")
		case c.Decl.Class != ClassSecret || c.Decl.Enc != EncSealed:
			say("the column is not declared class=secret; enc=sealed in the migrations")
		}
	}
	return out
}
