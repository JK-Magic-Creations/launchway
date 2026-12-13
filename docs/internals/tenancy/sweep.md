---
title: "Sweep: internals"
level: internals
status: exists
question: "How are the rows of a deleted Organization removed?"
---

# Sweep: internals

**Question.** How are the rows of a deleted Organization removed?

**Up:** [Organization lifecycle](../../architecture/tenancy/lifecycle.md)  
**Down:** [Tenancy API](../../reference/tenancy-api.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `Cell.Sweep`, `SweepOptions`, `SweepResult` | `kernel/tenancy/internal/core/sweep.go` | The sweep of one Organization |
| `sweptTables`, `Cell.Tables`, `Table` | `sweep.go`, `tables.go` | Walled tables from the catalog |
| `sweepTable` | `sweep.go` | Batches for one table |
| `kernel.sweep_batch` | `kernel/data/migrations/0004_sweep_batch.sql` | One batch delete |
| `finishDeletion`, `BeginDeletion` | `internal/core/lifecycle.go` | The two state steps around the sweep |

## Algorithm

`Sweep(ctx, id, opts)`:

1. `batch` is `opts.BatchSize`, or `data.BulkChunk` (1000) when that is not above zero.
2. `GetByID`. State `deleted` returns `Done` with nothing removed. A state other than `deleting` returns `ErrInvalidState`.
3. `sweptTables` calls `Tables`, which reads the catalog on the write login and records nothing. It keeps every table with `org_id`; one with no `id` returns `ErrNoIDColumn`. The tables the pinned list `data.AppendOnly` marks erased (the ledger) go to a second list for step 7. Any other table the application login cannot delete from, and a table on the list that is kept, returns `ErrCannotSweep` before a row is deleted.
4. Pass: for each table, `sweepTable` runs batches. Each batch is `inOrg` in sweep mode, running `kernel.sweep_batch(schema, table, batch)`. A batch that removes fewer than `batch` rows ends the table.
5. If `MaxBatches` is above zero and the call has run that many batches that deleted rows, return with `Done` false. A batch that finds the table empty is not counted: every call starts at the first table, so a bound that counted empty tables would, with more tables than the bound, never reach the last (`TestASweepBoundBelowTheNumberOfTablesStillFinishes`). A call therefore runs at most `MaxBatches` deleting batches and two empty probes for each table.
6. Repeat the pass until a whole pass removes nothing. The door refuses writers to a deleting Organization, so the repeat does not wait for writers. It catches rows that a concurrent sweeper had not yet committed when this pass read the table.
7. `ledgerEraser.erase` (`ledgererase.go`, the one place that says which login erases the ledger) deletes the ledger the same way, on `Config.ErasePool` (the erase login), through the same door in sweep mode, until a pass removes nothing. With no erase pool it runs `LedgerHoldsRows` and returns `ErrNoErasePool` when the Organization still has ledger rows. `newLedgerEraser` refuses, when the cell is made, a pool that was not opened by `data.OpenErase`. Changing the login that erases the ledger is a change to this file and the field of `Config` it reads.
8. `finishDeletion` moves the Organization to `deleted`; `Done` is true.

`kernel.sweep_batch(target_schema, target_table, batch_size)`:

1. The binding must be set, else it raises.
2. Take `pg_advisory_xact_lock` on the Organization's key, exclusively.
3. The Organization's state must be `deleting`, else it raises.
4. The table must exist (`to_regclass`), `batch_size` must be at least 1, and the table must have both `org_id` and `id`.
5. Run `DELETE FROM t WHERE (org_id, id) IN (SELECT org_id, id FROM t WHERE org_id = $1 ORDER BY id LIMIT $2)` with the bound id and the batch size, and return the row count.

The function is `SECURITY INVOKER`, so the policy `org_wall` applies to the delete.

## State machine

The Organization's states are on [Organization lifecycle](../../architecture/tenancy/lifecycle.md#states). The sweep begins at `deleting` and ends at `deleted`; a call that stops early leaves `deleting`.

## Transactions and locks

Each batch is one transaction of its own, so a sweep never holds a transaction open across batches. The exclusive advisory lock is held for one batch only. The sweep call is resumable: stopping it between batches loses nothing, and calling it again continues.

## Concurrent cases

```mermaid
%% alt: Two sweepers of one Organization: each batch takes the exclusive advisory lock, so the batches run one after the other; the second sweeper's first batch finds fewer rows, and the Organization ends deleted.
sequenceDiagram
  participant A as sweeper A
  participant B as sweeper B
  participant DB as PostgreSQL
  A->>DB: sweep_batch: exclusive lock, delete 1000 rows
  B->>DB: sweep_batch: exclusive lock (waits)
  A->>DB: commit, lock released
  DB-->>B: lock granted, delete the next rows
  B->>DB: commit
  A->>DB: pass finds nothing, move to deleted

  B->>DB: next batch: state is deleted, sweep mode refuses
```

*Figure: the lock orders the batches of two sweepers, and the one that finishes second can meet `ErrInvalidState`; no test runs two sweepers at once.*

| Case | Result | Test |
|---|---|---|
| Writers run when the deletion begins | The deletion waits for them; later writers get `ErrGone`; the sweep removes every row that was committed | `TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel` |
| `sweep_batch` for another Organization or an Organization that is not deleting | Refused | `TestTheSweepStatementDeletesOnlyTheBoundOrganizationsRows`, `TestTheSweepStatementRefusesAnOrganizationThatIsNotBeingDeleted`, `TestTheSweepStatementRefusesWhatItShould` |
| Two sweeps of the same Organization at once | Each batch takes the exclusive lock, so batches run one after the other; the sweeper that is behind can return `ErrInvalidState` once the other has moved the Organization to `deleted`, because sweep mode serves `deleting` only | none |
| A module adds a table | The next call finds it in the catalog | `TestTheSweepFindsTheTablesFromTheCatalogue` |

## Complexity and scale

A table with `n` rows of the Organization takes `floor(n / batch) + 1` batches in the first pass: the last returns fewer than `batch` rows, possibly none. A pass that removes nothing adds one statement per table, which `MaxBatches` does not count. The `ORDER BY id LIMIT` selects through the primary key, which starts with `org_id`. The batch size bounds the length of each transaction and the amount of redo log each writes. No test measures the time of a sweep over a large Organization; `TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast` runs with small batches to prove the order.

## Constants

| Name | Value | File |
|---|---|---|
| `data.BulkChunk` | 1000 | `kernel/data/bulk.go` |
| `SweepOptions.BatchSize` | 0 means `BulkChunk` | `sweep.go` |
| `SweepOptions.MaxBatches` | 0 means no limit | `sweep.go` |

## Errors

| Error | Cause |
|---|---|
| `ErrNotFound`, `ErrNotHere` | No such Organization, or it lives in another cell |
| `ErrInvalidState` | The Organization is not `deleting` |
| `ErrCannotSweep` | A table of Organizations the application cannot delete from is not one the list says the sweep erases |
| `ErrNoErasePool` | The Organization has ledger rows and the cell has no pool on the erase login; or, from `New`, the pool given is not on the erase login |
| `ErrNoIDColumn` | A table with `org_id` has no `id` |
| `data.ErrLockTimeout` | A batch waited longer than 5 s for the exclusive lock |

## Tests

`kernel/tenancy/internal/core/sweep_test.go`: `TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast`, `TestTheSweepFindsTheTablesFromTheCatalogue`, `TestTheSweepStatementDeletesOnlyTheBoundOrganizationsRows`, `TestTheSweepStatementRefusesAnOrganizationThatIsNotBeingDeleted`, `TestTheSweepStatementRefusesWhatItShould`. `tables_test.go`: `TestTablesListsEveryTableWithWhatTheSweepNeedsToKnow`. `race_test.go` covers the writers.
