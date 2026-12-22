package module

import (
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
)

// SealedColumn is a column of the module's own schema that holds sealed values: it is declared in the manifest, so the kernel gives the
// module the forms to seal into it (Kit.Sealer) and the migration check holds the column to its classification (a column named
// *_sealed, bytea, class secret, personal or customer-content, with the envelope CHECK).
type SealedColumn struct {
	// Table is the schema-qualified table: the module's name, a dot and the table's name.
	Table string
	// Column is the column's name, ending in _sealed.
	Column string
}

// Sealed is a sealed value: what a module's generated code holds for a column named *_sealed. It is the kernel's own type under a name on
// the module surface (an alias, not a new type), so a module's queries and the kernel's key service hold the same type and a module names
// no kernel part off its surface.
type Sealed = crypt.Sealed

// ParseSealed makes a Sealed of the bytes the module's sealer (Kit.Sealer) returned, checking only the shape of the envelope; it is what a
// module writes into a column typed Sealed.
func ParseSealed(b []byte) (Sealed, error) { return crypt.ParseSealed(b) }

// Sealer is the module's way to seal the values it must use again (a webhook's signing key) into the columns it declared, and to open
// them, in its units of work. It is nil when the module declared no sealed column. See crypt.Units for what it guarantees of plaintext.
func (k *Kit) Sealer() *sealer.Units { return k.sealer }

// sealerFor makes the module's forms, or refuses a module that declared sealed columns when the kernel gave no key service.
func sealerFor(svc *crypt.Service, m Manifest) (*sealer.Units, error) {
	if len(m.Sealed) == 0 && len(m.Blind) == 0 {
		return nil, nil
	}
	if svc == nil {
		return nil, fmt.Errorf("%w: module %s declares sealed columns or blind indexes and the kernel gave no key service", ErrStart, m.Name)
	}
	cols := make([]crypt.Column, 0, len(m.Sealed))
	for _, s := range m.Sealed {
		c, err := crypt.SealedColumn(s.Table, s.Column)
		if err != nil {
			return nil, fmt.Errorf("%w: module %s: %s.%s is not a sealed column", ErrStart, m.Name, s.Table, s.Column)
		}
		cols = append(cols, c)
	}
	return sealer.For(svc, append(cols, blindColumns(m)...)...), nil
}

// declaredColumn is a column of a module's own schema that its manifest declares, as one of the kinds the key service takes.
type declaredColumn struct{ Table, Column string }

// columnRules are the words of the refusals of one kind of declared column.
type columnRules struct {
	// as is how the module declared it ("sealed"), form is what a name of the kind looks like, and own is what the module may do.
	as, form, own string
	valid         func(table, column string) error
}

// checkColumns holds the declared columns of one kind to the module's own schema, once each, with the names the key service takes.
func checkColumns(m Manifest, cols []declaredColumn, r columnRules) error {
	seen := map[declaredColumn]bool{}
	for _, c := range cols {
		switch err := r.valid(c.Table, c.Column); {
		case err != nil:
			return fmt.Errorf("%w: module %s declares %s.%s as %s: a table is schema.table and %s", ErrManifest, m.Name, c.Table, c.Column, r.as, r.form)
		case !strings.HasPrefix(c.Table, m.Name+"."):
			return fmt.Errorf("%w: module %s declares %s.%s as %s: %s", ErrManifest, m.Name, c.Table, c.Column, r.as, r.own)
		case seen[c]:
			return fmt.Errorf("%w: module %s declares %s.%s as %s twice", ErrManifest, m.Name, c.Table, c.Column, r.as)
		}
		seen[c] = true
	}
	return nil
}

// checkSealed holds the declared sealed columns to the module's own schema, once each, with the names the key service takes.
func checkSealed(m Manifest) error {
	cols := make([]declaredColumn, len(m.Sealed))
	for i, s := range m.Sealed {
		cols[i] = declaredColumn(s)
	}
	return checkColumns(m, cols, columnRules{as: "sealed", form: "a sealed column is named *_sealed", own: "a module seals into its own schema only",
		valid: func(t, c string) error { _, err := crypt.SealedColumn(t, c); return err }})
}
