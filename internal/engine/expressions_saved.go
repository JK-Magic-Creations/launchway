package engine

import (
	"fmt"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// The expressions of saved definitions, for the one-time conversion from the old syntax (schema 71). The engine keeps
// the rows; internal/source does the converting, because the engine knows no expression language.

// Kinds of saved definitions that carry expressions.
const (
	SavedEventSource = store.SavedEventSource
	SavedRunTrigger  = store.SavedRunTrigger
)

// SavedExpressions is the filter, the dedupe key and the mapping of one saved definition.
type SavedExpressions = store.SavedExpressions

// exprVersionColumn is the column that says which language the expressions of a row are in; before schema 71 every
// row is in the old one.
func (e *Engine) exprVersionColumn() string {
	if e.knows(schemaExpressions) {
		return "expr_version"
	}
	return "2"
}

// LegacyExpressions lists the definitions whose expressions are still in the old syntax.
func (e *Engine) LegacyExpressions() ([]SavedExpressions, error) {
	if !e.knows(schemaExpressions) || !e.knows(schemaEvents) {
		return nil, nil
	}
	return store.LegacyExpressions(e.db)
}

// SetConvertedExpressions replaces the expressions of a definition with their conversion and keeps the old ones. It
// does nothing, and reports false, if another server converted the definition first or it was saved again since.
func (e *Engine) SetConvertedExpressions(old, converted SavedExpressions) (bool, error) {
	unlock := e.writeLock()
	defer unlock()
	ok, err := store.ConvertExpressions(e.db, old, converted)
	if err != nil {
		return false, fmt.Errorf("saving the converted expressions of %s: %w", old.Name, err)
	}
	return ok, nil
}
