package module

import (
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

// BlindColumn is a column of the module's own schema that holds blind indexes: it is declared in the manifest, so the kernel gives the
// module the form to make the index (Kit.Sealer's BlindIn) and the migration check holds the column to its classification (a column
// named *_bidx, bytea, enc=blind, with blind_of naming the sealed column it indexes).
type BlindColumn struct {
	// Table is the schema-qualified table: the module's name, a dot and the table's name.
	Table string
	// Column is the column's name, ending in _bidx.
	Column string
}

// blindColumns are the declared blind indexes as the key service names them. checkBlind has already refused any it cannot name.
func blindColumns(m Manifest) []crypt.Column {
	cols := make([]crypt.Column, 0, len(m.Blind))
	for _, b := range m.Blind {
		if c, err := crypt.BlindColumn(b.Table, b.Column); err == nil {
			cols = append(cols, c)
		}
	}
	return cols
}

// checkBlind holds the declared blind indexes to the module's own schema, once each, with the names the key service takes.
func checkBlind(m Manifest) error {
	cols := make([]declaredColumn, len(m.Blind))
	for i, b := range m.Blind {
		cols[i] = declaredColumn(b)
	}
	return checkColumns(m, cols, columnRules{as: "a blind index", form: "a blind index is named *_bidx", own: "a module indexes into its own schema only",
		valid: func(t, c string) error { _, err := crypt.BlindColumn(t, c); return err }})
}
