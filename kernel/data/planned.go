package data

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// holdToIndexes turns off, for the rest of the transaction, every way the planner has to answer a read of one table other than
// a walk of an index: reading the table whole, a bitmap of rows, and sorting (whole or by parts); and compiling the statement,
// which costs more than a short read. It also bounds each statement that follows (HeldStatementTimeout, which a test ties to the text), and reads the database's
// time, the start of the transaction. The text is one literal, so the tests that plan the reads run it as it is. A disabled way is taken only when no other exists, so a statement for which an index
// holds every predicate and the order is always a walk of that index, whatever the planner's statistics say.
const holdToIndexes = `SELECT set_config('enable_seqscan', 'off', true), set_config('enable_bitmapscan', 'off', true), set_config('enable_sort', 'off', true), set_config('enable_incremental_sort', 'off', true), set_config('jit', 'off', true), set_config('statement_timeout', '2s', true), now()`

// HeldStatementTimeout is the longest any statement after the hold may run: a page of a trail reads tens of rows of a few
// pages of an index, so a statement that runs this long is one whose plan went wrong, and it is ended rather than let run.
const HeldStatementTimeout = 2 * time.Second

// LongestTransaction is the longest a transaction of a login the server connects as may last: the setup stores it on the logins
// (transaction_timeout), a pool does not open on a login without it, and no transaction is given longer. An entry is stamped
// with the start of its transaction, so an entry stamped before a reader's time less this (and a margin) has been visible to it.
const LongestTransaction = setup.LongestTransaction

// SettleMargin is added to LongestTransaction for the time a commit takes to be seen, and the time between the start of a
// transaction and the statement that sets its limit.
const SettleMargin = 5 * time.Second

// SettleAfter is how long after its time an entry is settled: LongestTransaction and SettleMargin. A transaction that writes an
// entry stamps it with its start and lasts at most LongestTransaction, so once SettleAfter has passed since a time, every entry
// stamped before it has been committed or will never be: none can still appear among them.
const SettleAfter = LongestTransaction + SettleMargin

// HoldToIndexes holds the planner of the transaction tx to walks of indexes for the statements that follow, to the end of the
// transaction (see holdToIndexes). It is for reads whose every statement has an index that holds all its predicates and its
// order, and whose bound rests on that walk: the reads of the trails. A statement with no such index is not refused by this;
// its plan becomes one the planner was told not to make, which the reads' start-up check of their indexes rules out.
//
// It returns the time before which the entries are settled: the database's time (the start of tx) less SettleAfter. Entries
// stamped before it are final in order and membership; at or after it, an entry of a transaction still open may yet appear.
func HoldToIndexes(ctx context.Context, tx DBTX) (time.Time, error) {
	var a, b, c, d, e, f string
	var now time.Time
	err := tx.QueryRow(ctx, holdToIndexes).Scan(&a, &b, &c, &d, &e, &f, &now)
	return now.UTC().Add(-SettleAfter), err
}

// PartitionIndexName is the name the migration runner gives the copy, on one partition, of an index of a partitioned table
// built by a .partitioned.sql file: the partition's name and the index's, cut to fit, and a short hash of both.
func PartitionIndexName(partition, index string) string { return childIndexName(partition, index) }

// planSettings reads the six settings the hold changes, as the transaction has them, so a short hold can put them back.
const planSettings = `SELECT current_setting('enable_seqscan'), current_setting('enable_bitmapscan'), current_setting('enable_sort'), current_setting('enable_incremental_sort'), current_setting('jit'), current_setting('statement_timeout')`

// restorePlan puts the six settings back to the values planSettings read.
const restorePlan = `SELECT set_config('enable_seqscan', $1, true), set_config('enable_bitmapscan', $2, true), set_config('enable_sort', $3, true), set_config('enable_incremental_sort', $4, true), set_config('jit', $5, true), set_config('statement_timeout', $6, true)`

// HoldToIndexesBriefly is HoldToIndexes for a transaction that is not the reader's alone: a module's unit of work, whose own
// statements follow the reads and must not be held to indexes or to the hold's statement timeout. It returns the settled time and a
// function that puts the transaction's planner settings back as they were; the caller calls it when its reads are done.
func HoldToIndexesBriefly(ctx context.Context, tx DBTX) (time.Time, func(context.Context) error, error) {
	var was [6]string
	if err := tx.QueryRow(ctx, planSettings).Scan(&was[0], &was[1], &was[2], &was[3], &was[4], &was[5]); err != nil {
		return time.Time{}, nil, err
	}
	settled, err := HoldToIndexes(ctx, tx)
	if err != nil {
		return time.Time{}, nil, err
	}
	release := func(ctx context.Context) error {
		var a, b, c, d, e, f string
		return tx.QueryRow(ctx, restorePlan, was[0], was[1], was[2], was[3], was[4], was[5]).Scan(&a, &b, &c, &d, &e, &f)
	}
	return settled, release, nil
}
