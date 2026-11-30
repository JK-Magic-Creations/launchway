package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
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

// ContractionGroup is one contraction: its meta key, the tables it rebuilds and the function that runs it.
type ContractionGroup struct {
	Name   string
	Tables []string
	Run    func(*Env) error
}

// ContractionGroups are all of them, for the test that the contracted schema is the migrated one.
func ContractionGroups() []ContractionGroup {
	names := func(ts []rebuild) []string {
		var out []string
		for _, t := range ts {
			out = append(out, t.name)
		}
		return out
	}
	ctx := context.Background()
	return []ContractionGroup{
		{"identity", names(contractIdentityTables), func(e *Env) error { return e.ContractKeys(ctx, 1) }},
		{"settings", names(contractSettingsTables), func(e *Env) error { return e.ContractSettingsKeys(ctx, 1) }},
		{"git", names(contractGitTables), func(e *Env) error { return e.ContractGitKeys(ctx, 1) }},
		{"git rules", names(contractGitRulesTables), func(e *Env) error { return e.ContractGitRulesKeys(ctx, 1) }},
		{"pulls", names(contractPullsTables), func(e *Env) error { return e.ContractPullsKeys(ctx, 1) }},
		{"rest of git", names(contractGitRestTables), func(e *Env) error { return e.ContractGitRestKeys(ctx, 1) }},
		{"runners and caches", names(contractRunnersCachesTables), func(e *Env) error { return e.ContractRunnersCachesKeys(ctx, 1) }},
		{"work", names(contractWorkTables), func(e *Env) error { return e.ContractWorkKeys(ctx, 1) }},
	}
}

// DropConstraintsOf removes the constraints from a table's description, to show that the schema test notices.
func DropConstraintsOf(t *testing.T, table string) {
	t.Helper()
	for _, g := range [][]rebuild{contractIdentityTables, contractSettingsTables, contractGitTables, contractGitRulesTables, contractPullsTables, contractGitRestTables, contractRunnersCachesTables, contractWorkTables} {
		for i := range g {
			if g[i].name == table {
				old := g[i].constraints
				g[i].constraints = nil
				t.Cleanup(func() { g[i].constraints = old })
				return
			}
		}
	}
	t.Fatalf("no description of %s", table)
}

// LowerContractLocks makes a contraction give up waiting for locks quickly; hook (may be nil) runs before each try.
func LowerContractLocks(t *testing.T, timeout time.Duration, attempts int, hook func(attempt int)) {
	t.Helper()
	to, at, pa, hk := contractLockTimeout, contractAttempts, contractPause, contractAttemptHook
	contractLockTimeout, contractAttempts, contractPause, contractAttemptHook = timeout, attempts, time.Millisecond, hook
	t.Cleanup(func() { contractLockTimeout, contractAttempts, contractPause, contractAttemptHook = to, at, pa, hk })
}

// CheckColumnsOfAShortenedWorkList is the error the column check gives for a table whose description forgets a column.
func CheckColumnsOfAShortenedWorkList(env *Env) error {
	t := contractWorkTables[0]
	t.columns = t.columns[1:]
	return t.checkColumns(env.DB, env.PG, "contractWorkTables")
}

// LowerLedgerReads lets a test of the ledger snapshot reach its page size and totals without seeding thousands of rows.
func LowerLedgerReads(t *testing.T, page, maxRefs, maxPacks int) {
	t.Helper()
	p, r, k := ledgerPageRows, ledgerMaxRefs, ledgerMaxPacks
	ledgerPageRows, ledgerMaxRefs, ledgerMaxPacks = page, maxRefs, maxPacks
	t.Cleanup(func() { ledgerPageRows, ledgerMaxRefs, ledgerMaxPacks = p, r, k })
}

// LowerPagedReads lets a test of the paged reads reach the page size and the total without seeding thousands of rows.
func LowerPagedReads(t *testing.T, page, max int) {
	t.Helper()
	p, m := readPageRows, readMaxRows
	readPageRows, readMaxRows = page, max
	t.Cleanup(func() { readPageRows, readMaxRows = p, m })
}

// AfterReadPage runs f between the pages of every paged read, until the test ends.
func AfterReadPage(t *testing.T, f func()) {
	t.Helper()
	was := afterReadPage
	afterReadPage = f
	t.Cleanup(func() { afterReadPage = was })
}
