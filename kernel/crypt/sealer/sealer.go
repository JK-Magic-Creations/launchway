// Package sealer is the key service as a module uses it: the forms that seal into, and open from, the sealed columns a module declared in
// its manifest, in the module's unit of work. It is apart from kernel/crypt so that the migration check, which reads the key service's
// column names, does not depend on the unit of work.
package sealer

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Err is an error of this package, a constant a module compares with errors.Is.
type Err string

// Error is the error text.
func (e Err) Error() string { return string(e) }

const (
	// ErrNotDeclared means a module asked to seal into, or open from, a column its manifest does not declare as sealed (or one of another
	// module's schema). A module keeps values sealed only in the columns it declared, which the migration check holds to the classification.
	ErrNotDeclared Err = "sealer: the column is not one the module declared as sealed"
	// ErrCannotOpen means a stored value that does not open: it was changed, it is not a sealed value, or it belongs to another
	// Organization, table, column or row. It says no more than that.
	ErrCannotOpen Err = "sealer: the stored value does not open for this Organization, table, column and row"
	// ErrKeyUnavailable means the key service could not be reached or refused for now: the same call may work later, so a job retries it.
	ErrKeyUnavailable Err = "sealer: the key service is unavailable"
	// ErrInvalid means an argument the key service refuses: a nil row, an empty value or an Organization that is not bound.
	ErrInvalid Err = "sealer: invalid argument"
	// ErrTooLarge means a value longer than a column may hold: bytes of that size belong in an object store.
	ErrTooLarge Err = "sealer: the value is too large to seal in a column"
)

// mapped turns an error of the key service into one of this package's, which a module tests with errors.Is. A value of an Organization
// whose keys were destroyed (crypto-shred), or that has no key, can never be read: ErrCannotOpen. Anything else passes as it is.
func mapped(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, crypt.ErrCannotOpen), errors.Is(err, crypt.ErrDestroyed), errors.Is(err, crypt.ErrNoKey):
		return ErrCannotOpen
	case errors.Is(err, crypt.ErrKeyUnavailable):
		return ErrKeyUnavailable
	case errors.Is(err, crypt.ErrInvalid):
		return ErrInvalid
	case errors.Is(err, crypt.ErrTooLarge):
		return ErrTooLarge
	}
	return err
}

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
	svc   *crypt.Service
	cols  map[crypt.Column]bool
	blind map[crypt.Column]bool
}

// For makes the forms for a module that declared these columns: the sealed ones are made with crypt.SealedColumn, and the blind
// indexes (named *_bidx, BlindIn) with crypt.BlindColumn.
func For(svc *crypt.Service, cols ...crypt.Column) *Units {
	u := &Units{svc: svc, cols: make(map[crypt.Column]bool, len(cols)), blind: map[crypt.Column]bool{}}
	for _, c := range cols {
		if strings.HasSuffix(c.Name(), "_bidx") {
			u.blind[c] = true
			continue
		}
		u.cols[c] = true
	}
	return u
}

// column finds the declared column named, for the unit's module.
func (u *Units) column(wu *work.Unit, table, name string) (crypt.Column, error) {
	if u == nil || wu == nil {
		return crypt.Column{}, ErrNotDeclared
	}
	col, err := crypt.SealedColumn(table, name)
	if err != nil || !u.cols[col] || !inSchemaOf(table, wu.Module()) {
		return crypt.Column{}, ErrNotDeclared
	}
	return col, nil
}

// inSchemaOf says the table is in the schema of the module: the schema has the module's name.
func inSchemaOf(table, module string) bool {
	return len(table) > len(module) && table[:len(module)] == module && table[len(module)] == '.'
}

// SealIn seals plaintext for one column of the row (the id of the row it will be stored in) and returns the bytes to store in the column, in the unit's transaction and for the
// unit's Organization. It does not change or keep plaintext: the caller owns it, and clears it when it is done with it.
func (u *Units) SealIn(ctx context.Context, wu *work.Unit, table, column string, row uuid.UUID, plaintext []byte) ([]byte, error) {
	col, err := u.column(wu, table, column)
	if err != nil {
		return nil, err
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return nil, err
	}
	sealed, err := u.svc.Seal(ctx, k.Tx, k.Scope, col, row, plaintext)
	if err != nil {
		return nil, mapped(err)
	}
	return sealed.Bytes(), nil
}

// WarmIn reads the keys of the unit's Organization into memory, in the unit's transaction, with at least half the life of a key left: after
// it, SealIn and OpenIn of the unit make no call to the key service for that long. A unit that seals or opens while it holds a lock (the
// payload of a job it queues, the answer kept for a retry, a description) calls it before it takes the lock, so the key service is
// asked there and never while the lock is held.
func (u *Units) WarmIn(ctx context.Context, wu *work.Unit) error {
	if u == nil || wu == nil {
		return ErrNotDeclared
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return err
	}
	return mapped(u.svc.WarmIn(ctx, k.Tx, k.Scope))
}

// OpenIn returns the plaintext of a value sealed for this Organization, column and row. The caller owns the bytes and clears them
// when it is done (OpenWith does that for it).
func (u *Units) OpenIn(ctx context.Context, wu *work.Unit, table, column string, row uuid.UUID, stored []byte) ([]byte, error) {
	col, err := u.column(wu, table, column)
	if err != nil {
		return nil, err
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return nil, err
	}
	sealed, err := crypt.ParseSealed(stored)
	if err != nil {
		return nil, ErrCannotOpen
	}
	plain, err := u.svc.Open(ctx, k.Tx, k.Scope, col, row, sealed)
	return plain, mapped(err)
}

// OpenWith opens the value and gives its plaintext to fn, then clears the plaintext whatever fn returns (or panics with): the bytes are
// valid only while fn runs, and fn must not keep them or make a string of them that outlives it.
func (u *Units) OpenWith(ctx context.Context, wu *work.Unit, table, column string, row uuid.UUID, stored []byte, fn func(plaintext []byte) error) error {
	plain, err := u.OpenIn(ctx, wu, table, column, row, stored)
	if err != nil {
		return err
	}
	defer clear(plain)
	return fn(plain)
}

// blindColumn finds the declared blind index named, for the unit's module.
func (u *Units) blindColumn(wu *work.Unit, table, name string) (crypt.Column, error) {
	if u == nil || wu == nil {
		return crypt.Column{}, ErrNotDeclared
	}
	col, err := crypt.BlindColumn(table, name)
	if err != nil || !u.blind[col] || !inSchemaOf(table, wu.Module()) {
		return crypt.Column{}, ErrNotDeclared
	}
	return col, nil
}

// BlindIn is the blind index of value for a column the module declared as one (Manifest.Blind), in the unit's transaction and for the
// unit's Organization: the bytes to store in the column, and to find a row by equality with a lookup (BlindCandidatesIn is the form for
// the lookup, which still finds a row indexed under an index key that has since been rotated). Equal values of the same column of the same
// Organization give equal indexes and nothing else does; the database never holds the value. The caller normalises the value (case,
// spaces) the same way when it stores and when it looks up, and clears it when it is done with it. An empty value is ErrInvalid.
func (u *Units) BlindIn(ctx context.Context, wu *work.Unit, table, column string, value []byte) ([]byte, error) {
	col, err := u.blindColumn(wu, table, column)
	if err != nil {
		return nil, err
	}
	if len(value) == 0 {
		return nil, ErrInvalid
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return nil, err
	}
	index, err := u.svc.Blind(ctx, k.Tx, k.Scope, col, value)
	return index, mapped(err)
}

// BlindCandidatesIn is BlindIn for a lookup: one index for every version of the Organization's index key that can have made one, newest
// first, to be matched with `= ANY($1)`. Normally that is one.
func (u *Units) BlindCandidatesIn(ctx context.Context, wu *work.Unit, table, column string, value []byte) ([][]byte, error) {
	col, err := u.blindColumn(wu, table, column)
	if err != nil {
		return nil, err
	}
	if len(value) == 0 {
		return nil, ErrInvalid
	}
	ctx, k, err := work.KernelOf(ctx, wu)
	if err != nil {
		return nil, err
	}
	indexes, err := u.svc.BlindCandidates(ctx, k.Tx, k.Scope, col, value)
	return indexes, mapped(err)
}
