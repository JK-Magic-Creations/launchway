package module

import (
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
)

// SealedColumn is a column of the module's own schema that holds sealed values: it is declared in the manifest, so the kernel gives the
// module the forms to seal into it (Kit.Sealer) and the migration check holds the column to its classification (a column named
// *_sealed, bytea, class secret, with the envelope CHECK).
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
	if len(m.Sealed) == 0 {
		return nil, nil
	}
	if svc == nil {
		return nil, fmt.Errorf("%w: module %s declares sealed columns and the kernel gave no key service", ErrStart, m.Name)
	}
	cols := make([]crypt.Column, 0, len(m.Sealed))
	for _, s := range m.Sealed {
		c, err := crypt.SealedColumn(s.Table, s.Column)
		if err != nil {
			return nil, fmt.Errorf("%w: module %s: %s.%s is not a sealed column", ErrStart, m.Name, s.Table, s.Column)
		}
		cols = append(cols, c)
	}
	return sealer.For(svc, cols...), nil
}

// checkSealed holds the declared sealed columns to the module's own schema, once each, with the names the key service takes.
func checkSealed(m Manifest) error {
	seen := map[SealedColumn]bool{}
	for _, s := range m.Sealed {
		switch _, err := crypt.SealedColumn(s.Table, s.Column); {
		case err != nil:
			return fmt.Errorf("%w: module %s declares %s.%s as sealed: a table is schema.table and a sealed column is named *_sealed", ErrManifest, m.Name, s.Table, s.Column)
		case !strings.HasPrefix(s.Table, m.Name+"."):
			return fmt.Errorf("%w: module %s declares %s.%s as sealed: a module seals into its own schema only", ErrManifest, m.Name, s.Table, s.Column)
		case seen[s]:
			return fmt.Errorf("%w: module %s declares %s.%s as sealed twice", ErrManifest, m.Name, s.Table, s.Column)
		}
		seen[s] = true
	}
	return nil
}
