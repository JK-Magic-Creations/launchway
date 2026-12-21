package migcheck

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// BlindDeclared is one column a module's manifest declares as a blind index: the module, and the table (as schema.table) and column.
type BlindDeclared struct {
	Module, Table, Column string
}

// CheckBlindDeclarations holds the blind indexes that modules declare to the migrations. A module makes a blind index through the
// kernel only in a column it declares, and a declared column that the migrations do not hold as enc=blind, over a sealed column the
// module also declares, is an index the kernel would make into a column the classification does not know is one: it fails the gate.
// A blind index is of class personal or customer_content and never secret (a secret is found by its reference, and an index of one
// would let a guess be tried against it), and it is of the class of the column it indexes. A blind index finds a value by equality, so
// it must never be made of a value with few possibilities (a flag, a state, a short number): anyone who holds the index can try them all.
// The shape of a blind column itself (bytea, the class of its source) is the class rules' (RuleBlindShape); this one reads the manifest.
func CheckBlindDeclarations(files []data.Migration, blind []BlindDeclared, sealed []SealedDeclared) []Finding {
	m := BuildModel(files)
	declaredSealed := map[SealedDeclared]bool{}
	for _, d := range sealed {
		declaredSealed[SealedDeclared{Table: d.Table, Column: d.Column}] = true
	}
	var out []Finding
	for _, d := range blind {
		say := func(format string, args ...any) {
			out = append(out, Finding{Rule: RuleBlindDeclared, Where: d.Module, Message: fmt.Sprintf("%s.%s declared as a blind index: %s", d.Table, d.Column, fmt.Sprintf(format, args...))})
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
		case c.Decl.Enc != EncBlind:
			say("the column is not declared enc=blind in the migrations")
		case !slices.Contains(c.Decl.Class.allowed(), EncBlind):
			say("the column is class %s, and a blind index is of class personal or customer_content, never secret", c.Decl.Class)
		case !declaredSealed[SealedDeclared{Table: d.Table, Column: c.Decl.BlindOf}]:
			say("the sealed column it indexes (%q) is not one the manifest declares in Sealed", c.Decl.BlindOf)
		case t.Column(c.Decl.BlindOf) == nil || t.Column(c.Decl.BlindOf).Decl.Class != c.Decl.Class:
			say("a blind index is the class of the column it indexes, and %q is not class %s", c.Decl.BlindOf, c.Decl.Class)
		}
	}
	return out
}

// CheckBlindUndeclared reads the other direction: every column of a table outside the kernel's schema that is enc=blind, or is named
// *_bidx, must be one a manifest declares in Blind. A module that kept blind indexes in a column it did not declare would make them
// without the form the kernel gives, and the declaration is what the kernel's checks start from.
func CheckBlindUndeclared(files []data.Migration, blind []BlindDeclared) []Finding {
	m := BuildModel(files)
	known := map[BlindDeclared]bool{}
	for _, d := range blind {
		known[BlindDeclared{Table: d.Table, Column: d.Column}] = true
	}
	var out []Finding
	for _, t := range m.Tables {
		if t.Schema == data.KernelName {
			continue
		}
		for _, c := range t.Columns {
			indexed := strings.HasSuffix(c.Name, EncBlind.suffix()) || (c.Declared && c.Decl.Enc == EncBlind)
			if indexed && !known[BlindDeclared{Table: t.Key(), Column: c.Name}] {
				out = append(out, Finding{Rule: RuleBlindUndeclared, Where: t.Schema, Message: fmt.Sprintf("%s.%s holds blind indexes and no module's manifest declares it in Blind", t.Key(), c.Name)})
			}
		}
	}
	return out
}
