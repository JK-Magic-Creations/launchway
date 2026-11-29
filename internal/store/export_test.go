package store

import (
	"errors"
	"strings"
	"testing"
)

// LowerPathBaseCeilings lets a test of the path bases reach the ceilings without seeding thousands of rows.
func LowerPathBaseCeilings(t *testing.T, read, sweep int) {
	t.Helper()
	r, s := pathBasesReadCeiling, pathBasesSweepCeiling
	pathBasesReadCeiling, pathBasesSweepCeiling = read, sweep
	t.Cleanup(func() { pathBasesReadCeiling, pathBasesSweepCeiling = r, s })
}

type shortCopy struct{ Querier }

type fixedRow int64

func (r fixedRow) Scan(dest ...any) error { *(dest[0].(*int64)) = int64(r); return nil }

// QueryRow reports one row too few for the copy of a table, as a copy that lost a row would.
func (s shortCopy) QueryRow(q string, a ...any) Row {
	if strings.HasPrefix(q, "SELECT COUNT(*) FROM ") && strings.HasSuffix(q, "_old") {
		var n int64
		_ = s.Querier.QueryRow(q, a...).Scan(&n)
		return fixedRow(n - 1)
	}
	return s.Querier.QueryRow(q, a...)
}

// RebuildWithShortCopy rebuilds one work table the way the contraction does, with a copy that reports a row too few.
func RebuildWithShortCopy(env *Env, table string) error {
	for _, t := range contractWorkTables {
		if t.name == table {
			return env.doGlobal(true, func(q Querier) error { return t.rebuild(shortCopy{q}, env.PG) })
		}
	}
	return errors.New("no such table " + table)
}

// LowerWorkCeilings makes every read of the work tables that stops at a ceiling stop at n.
func LowerWorkCeilings(t *testing.T, n int) {
	t.Helper()
	old := ceilings
	ceilings.planning, ceilings.scopes, ceilings.watchers, ceilings.blockers, ceilings.decisions = n, n, n, n, n
	t.Cleanup(func() { ceilings = old })
}

// HoldRebuildAfterCopy makes the first table a contraction rebuilds wait, after its copy is checked and before it is dropped,
// until release is closed; reached is closed when it is waiting.
func HoldRebuildAfterCopy(t *testing.T, reached chan<- struct{}, release <-chan struct{}) {
	t.Helper()
	first := true
	rebuildHook = func(string) {
		if first {
			first = false
			close(reached)
			<-release
		}
	}
	t.Cleanup(func() { rebuildHook = nil })
}
