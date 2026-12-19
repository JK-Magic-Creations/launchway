package crypt

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ErrNotDeclared means a module asked to seal into, or open from, a column its manifest does not declare as sealed (or one of another
// module's schema). A module keeps values sealed only in the columns it declared, which the migration check holds to the classification.
const ErrNotDeclared Err = "crypt: the column is not one the module declared as sealed"

// Units is the key service as a module uses it: the forms that take the module's unit of work, for the sealed columns the module
// declared in its manifest (module.Manifest.Sealed), and nothing else. A module is handed Units, never the Service, whose forms take a
// Scope and a transaction and are the kernel's. It seals for the Organization of the unit and for the row and column named, so a value
// copied to another row, column or Organization does not open.
//
// What is guaranteed about plaintext, and what is not. Go lets a program clear a []byte it owns, and nothing more: OpenWith clears
// the plaintext it hands out when its function returns, and the caller clears what SealIn was given and what OpenIn returns (clear(b)).
// Not guaranteed: a copy made on the way (a string made from the bytes, an append that moved the array, a value passed to fmt or to a
// JSON encoder, a buffer of the database driver or of the HTTP server), nor a page the operating system swapped out. A module that
// keeps a secret as a string has not protected it by sealing the string's bytes.
type Units struct {
	svc  *Service
	cols map[Column]bool
}

// UnitsFor makes the forms for a module that declared these columns, which are made with SealedColumn.
func (s *Service) UnitsFor(cols ...Column) *Units {
	u := &Units{svc: s, cols: make(map[Column]bool, len(cols))}
	for _, c := range cols {
		u.cols[c] = true
	}
	return u
}

// column finds the declared column named, for the unit's module.
func (u *Units) column(wu *work.Unit, table, name string) (Column, error) {
	col, err := SealedColumn(table, name)
	if err != nil || !u.cols[col] || !inSchemaOf(table, wu.Module()) {
		return Column{}, ErrNotDeclared
	}
	return col, nil
}

// inSchemaOf says the table is in the schema of the module: the schema has the module's name.
func inSchemaOf(table, module string) bool {
	return len(table) > len(module) && table[:len(module)] == module && table[len(module)] == '.'
}

// SealIn seals plaintext for one column of the row (the id of the row it will be stored in), in the unit's transaction and for the
// unit's Organization. It does not change or keep plaintext: the caller owns it, and clears it when it is done with it.
func (u *Units) SealIn(ctx context.Context, wu *work.Unit, table, column string, row uuid.UUID, plaintext []byte) (Sealed, error) {
	col, err := u.column(wu, table, column)
	if err != nil {
		return Sealed{}, err
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return Sealed{}, err
	}
	return u.svc.Seal(ctx, k.Tx, k.Scope, col, row, plaintext)
}

// OpenIn returns the plaintext of a value sealed for this Organization, column and row. The caller owns the bytes and clears them
// when it is done (OpenWith does that for it).
func (u *Units) OpenIn(ctx context.Context, wu *work.Unit, table, column string, row uuid.UUID, sealed Sealed) ([]byte, error) {
	col, err := u.column(wu, table, column)
	if err != nil {
		return nil, err
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return nil, err
	}
	return u.svc.Open(ctx, k.Tx, k.Scope, col, row, sealed)
}

// OpenWith opens the value and gives its plaintext to fn, then clears the plaintext whatever fn returns (or panics with): the bytes are
// valid only while fn runs, and fn must not keep them or make a string of them that outlives it.
func (u *Units) OpenWith(ctx context.Context, wu *work.Unit, table, column string, row uuid.UUID, sealed Sealed, fn func(plaintext []byte) error) error {
	plain, err := u.OpenIn(ctx, wu, table, column, row, sealed)
	if err != nil {
		return err
	}
	defer clear(plain)
	return fn(plain)
}
