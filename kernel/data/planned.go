package data

import "context"

// holdToIndexes turns off, for the rest of the transaction, every way the planner has to answer a read of one table other than
// a walk of an index: reading the table whole, a bitmap of rows, and sorting (whole or by parts); and compiling the statement,
// which costs more than a short read. A disabled way is taken only when no other exists, so a statement for which an index
// holds every predicate and the order is always a walk of that index, whatever the planner's statistics say.
const holdToIndexes = `SELECT set_config('enable_seqscan', 'off', true), set_config('enable_bitmapscan', 'off', true), set_config('enable_sort', 'off', true), set_config('enable_incremental_sort', 'off', true), set_config('jit', 'off', true)`

// HoldToIndexes holds the planner of the transaction tx to walks of indexes for the statements that follow, to the end of the
// transaction (see holdToIndexes). It is for reads whose every statement has an index that holds all its predicates and its
// order, and whose bound rests on that walk: the reads of the trails. A statement with no such index is not refused by this;
// its plan becomes one the planner was told not to make, which the reads' start-up check of their indexes rules out.
func HoldToIndexes(ctx context.Context, tx DBTX) error {
	_, err := tx.Exec(ctx, holdToIndexes)
	return err
}

// PartitionIndexName is the name the migration runner gives the copy, on one partition, of an index of a partitioned table
// built by a .partitioned.sql file: the partition's name and the index's, cut to fit, and a short hash of both.
func PartitionIndexName(partition, index string) string { return childIndexName(partition, index) }
