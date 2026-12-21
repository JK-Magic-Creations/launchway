package migcheck

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// SealedDeclared is one column a module's manifest declares as sealed: the module, and the table (as schema.table) and column.
type SealedDeclared struct {
	Module, Table, Column string
}

// CheckSealedDeclarations holds the sealed columns that modules declare to the migrations. A module seals values through the kernel
// only in columns it declares, and a declared column that the migrations do not hold as enc=sealed, in a class that may be sealed
// (secret, personal or customer_content), is a value the kernel would seal into a column that the classification does not know is
// protected: it fails the gate. The class rules (CheckClassification) hold the column to everything else its class needs.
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
		case !c.Declared || c.Decl.Enc != EncSealed || !slices.Contains(c.Decl.Class.allowed(), EncSealed):
			say("the column is not declared enc=sealed, in class secret, personal or customer_content, in the migrations")
		}
	}
	return out
}

// CheckSealedUndeclared reads the other direction: every column of a table outside the kernel's schema that is enc=sealed (of any
// class), or is named *_sealed, must be one a manifest declares. A module that kept sealed values in a column it did not declare
// would seal them without the forms the kernel gives, and the declaration is what the kernel's checks start from.
func CheckSealedUndeclared(files []data.Migration, declared []SealedDeclared) []Finding {
	m := BuildModel(files)
	known := map[SealedDeclared]bool{}
	for _, d := range declared {
		known[SealedDeclared{Table: d.Table, Column: d.Column}] = true
	}
	var out []Finding
	for _, t := range m.Tables {
		if t.Schema == data.KernelName {
			continue
		}
		for _, c := range t.Columns {
			sealed := strings.HasSuffix(c.Name, EncSealed.suffix()) || (c.Declared && c.Decl.Enc == EncSealed)
			if sealed && !known[SealedDeclared{Table: t.Key(), Column: c.Name}] {
				out = append(out, Finding{Rule: RuleSealedUndeclared, Where: t.Schema, Message: fmt.Sprintf("%s.%s holds sealed values and no module's manifest declares it in Sealed", t.Key(), c.Name)})
			}
		}
	}
	return out
}
