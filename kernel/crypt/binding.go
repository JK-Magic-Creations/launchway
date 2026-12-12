package crypt

import (
	"encoding/binary"
	"strings"

	"github.com/google/uuid"
)

// Column names one sealed column of a table: where a value lives. It is made with SealedColumn (a column named *_sealed) or
// BlindColumn (a blind index, named *_bidx), so a name that the migration check would refuse never gets this far.
type Column struct {
	table, name string
}

// identifier says whether s is a lower case word of at most 63 characters: a letter, then letters, digits and underscores. It is a
// scanner, not a regular expression, so a call costs nanoseconds and allocates nothing.
func identifier(s string) bool {
	if len(s) == 0 || len(s) > 63 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

func qualified(table string) bool {
	schema, name, ok := strings.Cut(table, ".")
	return ok && identifier(schema) && identifier(name)
}

// SealedColumn names a column that holds Sealed values: its name ends in _sealed.
func SealedColumn(table, column string) (Column, error) {
	if !qualified(table) || !identifier(column) || !strings.HasSuffix(column, "_sealed") {
		return Column{}, ErrInvalid
	}
	return Column{table: table, name: column}, nil
}

// BlindColumn names a column that holds blind-index values: its name ends in _bidx.
func BlindColumn(table, column string) (Column, error) {
	if !qualified(table) || !identifier(column) || !strings.HasSuffix(column, "_bidx") {
		return Column{}, ErrInvalid
	}
	return Column{table: table, name: column}, nil
}

// Table is the schema-qualified table of the column.
func (c Column) Table() string { return c.table }

// Name is the name of the column.
func (c Column) Name() string { return c.name }

// IsZero says the column was not made by SealedColumn or BlindColumn.
func (c Column) IsZero() bool { return c.table == "" }

// Binding is what a sealed value is tied to: the Organization, the column and the row. A value sealed for one binding does not
// open under another.
type Binding struct {
	Org    uuid.UUID
	Column Column
	Row    uuid.UUID
}

func (b Binding) valid() bool {
	return b.Org != uuid.Nil && b.Row != uuid.Nil && !b.Column.IsZero()
}

// associatedData is the encoding of the binding that the authentication tag covers. Every field is length-prefixed, so no two
// bindings give the same bytes.
func (b Binding) associatedData() []byte {
	out := []byte("launchway/crypt/v1/value\x00")
	for _, f := range [][]byte{b.Org[:], []byte(b.Column.table), []byte(b.Column.name), b.Row[:]} {
		out = binary.AppendUvarint(out, uint64(len(f)))
		out = append(out, f...)
	}
	return out
}

// wrapContext is what a wrapped data key is tied to: the Organization, the purpose and the version, so the wrapped bytes of
// one key do not unwrap as another.
func wrapContext(org uuid.UUID, purpose string, version uint32) []byte {
	out := []byte("launchway/crypt/v1/wrapped-key\x00")
	for _, f := range [][]byte{org[:], []byte(purpose), binary.BigEndian.AppendUint32(nil, version)} {
		out = binary.AppendUvarint(out, uint64(len(f)))
		out = append(out, f...)
	}
	return out
}
