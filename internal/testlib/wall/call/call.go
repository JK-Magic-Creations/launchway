// Package call holds the types of the call tables the wall suite runs. A call table lists every query of a module's
// generated query package and says how to call it with values the suite makes, and what it returned; tools/walltable writes
// the table from the sqlc output, and `make generated` fails when it is stale. The suite itself never reflects: it runs the
// table.
package call

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

// Values makes the values of a call's arguments. The suite implements it.
type Values interface {
	// OrgID is the value of an argument that names the Organization.
	OrgID() uuid.UUID
	// ID is a value for any other identifier.
	ID() uuid.UUID
	// Text is a value for a text.
	Text() string
	// IDs and Texts are values for a list of identifiers and a list of texts.
	IDs() []uuid.UUID
	Texts() []string
}

// TuneFunc is a module's hook for a query the suite cannot call on its own: it gets the query's name and a pointer to an
// argument the suite made, and may change it.
type TuneFunc func(query string, params any)

// Outcome is what one run of a query gave.
type Outcome struct {
	// Err is the error the query returned.
	Err error
	// Number is what a query that returns one number returned.
	Number int64
	// HasNumber says the query returns one number.
	HasNumber bool
	// Given are the texts and identifiers the call was given: a query that hands one back has not leaked it.
	Given []string
	// Returned are the texts and identifiers in what the query returned.
	Returned []string
}

// Call is one query of a module.
type Call[Q any] struct {
	// Name is the method's name.
	Name string
	// Unsupported names the types of the arguments the table cannot make a value of.
	Unsupported []string
	// Run calls the query on q.
	Run func(ctx context.Context, q *Q, v Values, tune TuneFunc) Outcome
}

// Table is every query of a module's generated query package: Names lists the methods the generator found, Calls how to call
// each. The two are written together; the suite refuses a table in which they differ.
type Table[Q any] struct {
	// Names are the names of the package's queries.
	Names []string
	// Calls are the calls, one for each name.
	Calls []Call[Q]
}

// Problems says what is wrong with the table: no queries, a query with no call, a call of no query, a name twice.
func (t Table[Q]) Problems() []string {
	var out []string
	if len(t.Names) == 0 {
		out = append(out, "the table lists no query")
	}
	have := make(map[string]int, len(t.Calls))
	for _, c := range t.Calls {
		have[c.Name]++
	}
	seen := make(map[string]bool, len(t.Names))
	for _, name := range t.Names {
		switch {
		case seen[name]:
			out = append(out, "the query "+name+" is listed twice")
		case have[name] == 0:
			out = append(out, "the query "+name+" has no call in the table")
		case have[name] > 1:
			out = append(out, "the query "+name+" has more than one call in the table")
		}
		seen[name] = true
	}
	for _, c := range t.Calls {
		if !seen[c.Name] {
			out = append(out, "the call "+c.Name+" is of no query the table lists")
		}
	}
	return out
}

// Tune calls the hook, when there is one, for one argument.
func Tune[T any](f TuneFunc, query string, arg *T) {
	if f != nil {
		f(query, arg)
	}
}

// Sealed is a value of the shape of a sealed one, for a query that writes a sealed column without sealing: it opens under no key.
// Its shape is the one the column's own check holds a value to, so the write is not refused for the shape.
func Sealed() crypt.Sealed {
	b := make([]byte, crypt.MinSealedBytes)
	b[0], b[1], b[5] = 1, 1, 1
	s, err := crypt.ParseSealed(b)
	if err != nil {
		return crypt.Sealed{}
	}
	return s
}

// Ptr is a pointer to a copy of v.
func Ptr[T any](v T) *T { return &v }

// ID adds an identifier to dst.
func ID(dst *[]string, v uuid.UUID) { *dst = append(*dst, v.String()) }

// IDPtr adds an identifier that may be missing.
func IDPtr(dst *[]string, v *uuid.UUID) {
	if v != nil {
		ID(dst, *v)
	}
}

// IDs adds every identifier of a list.
func IDs(dst *[]string, v []uuid.UUID) {
	for _, id := range v {
		ID(dst, id)
	}
}

// Text adds a text.
func Text[T ~string](dst *[]string, v T) { *dst = append(*dst, string(v)) }

// TextPtr adds a text that may be missing.
func TextPtr[T ~string](dst *[]string, v *T) {
	if v != nil {
		Text(dst, *v)
	}
}

// Texts adds every text of a list.
func Texts[T ~string](dst *[]string, v []T) {
	for _, s := range v {
		Text(dst, s)
	}
}

// Bytes adds a byte string as a text.
func Bytes(dst *[]string, v []byte) { *dst = append(*dst, string(v)) }

// Each adds what collect adds for every element of a list.
func Each[T any](dst *[]string, items []T, collect func(*[]string, T)) {
	for _, item := range items {
		collect(dst, item)
	}
}

// Deref adds what collect adds for the value a pointer holds, when there is one.
func Deref[T any](dst *[]string, p *T, collect func(*[]string, T)) {
	if p != nil {
		collect(dst, *p)
	}
}
