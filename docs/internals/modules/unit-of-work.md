---
title: "The unit of work: internals"
level: internals
status: in-development
branch: module1
question: "How is a unit of work begun, ended and checked, and what does each step cost?"
---

# The unit of work: internals

**Question.** How is a unit of work begun, ended and checked, and what does each step cost?

**Up:** [Modules](../../architecture/modules/index.md)  
**Down:** [Module API](../../reference/module-api.md)

A **unit of work** (`work.Unit`) is the one handle a module's handler gets for an Organization: it names the Organization, carries the transaction bound to it, records entries and ends with the work. The invariant of this page: a transaction that wrote a row of a checked table and recorded no entry does not commit.

## Code map

| Path | What it holds |
|---|---|
| `kernel/work/begin.go` | `Start`, `Begin`, `End.Close`, `End.Check` |
| `kernel/work/unit.go` | `Unit` and its methods; `Kernel` for the kernel parts a module calls with its unit |
| `kernel/work/check.go` | `Bookkeeping`, `Checker`, `NewChecker`, `Checker.check` |
| `kernel/work/queries/work.sql` | `CountsKept`, `WalledLeaves`, `Assigned`, `Written` |
| `kernel/work/ref.go`, `participant.go` | `Ref`; `Participant`, `Erasure`, `Participate` |
| `kernel/work/kernel.go` | `KernelBookkeeping` |
| `kernel/records/entry/tally.go` | `Tally`, `NewTally`, `WithTally`, `TallyFrom`, `Tallied` |
| `kernel/data/guard.go`, `kernel/tenancy/bound.go` | `data.Guard`, `tenancy.Guarded` |
| `kernel/data/pool.go` | `limits.apply`, which asks a writable transaction to hand its counts on |
| `kernel/api/internal/door/door.go` | `door.Org`: begin, close, check, `EndCall` |
| `kernel/jobs/operate/run.go` | `inUnit`: the same for a job's run |

## Algorithm

1. `NewChecker(ctx, tx, kept)` runs at start on the housekeeping door. `CountsKept` reads `track_counts` (`ErrNotCounted` when off). `WalledLeaves` returns every table with rows (`relkind = 'r'`) whose own table or partition root (`pg_partition_root`) has row security, with the root's schema and name. Each leaf goes, under its root's schema, to the kept list when its root is declared bookkeeping and to the checked list otherwise; a declaration that matches no root is `ErrBookkeeping`.
2. `Begin(ctx, Start)` refuses a start without a transaction, scope, module or clock, a writable start without a recorder or a checker read by `NewChecker`, and a context that already carries the tally of the same transaction (`ErrBadStart`). It reads the actor and the call from the context, makes the `Tally` of the recorder, the transaction and the Organization, wraps the transaction in `tenancy.Guarded` and returns the context with the tally.
3. The handler runs. `Unit.Record` adds no prefix to the kind: it refuses a kind that does not start with the module's name and a dot (`ErrNotYourKind`) and a read-only unit (`ErrReadOnly`), and calls the recorder with the context that carries the tally. The recorder calls `entry.Tallied` after the insert, which marks the tally only for the same recorder, transaction and Organization and a kind other than `api.call`.
4. `End.Close` sets the unit's `live` flag to false. From then on `Unit.alive` returns `ErrUnitEnded`, and `guarded.Exec`, `Query` and `QueryRow` return it without sending a statement. The same holds once the context the unit was begun with is done.
5. `End.Check` returns false for a read-only unit and true when the tally was marked. Otherwise `Assigned` runs `pg_current_xact_id_if_assigned() IS NOT NULL`: a transaction that wrote no row and locked none has no id, and the check returns false.
6. With an id, `Written` runs one statement over the leaves the unit can reach (`Checker.reach`: those of the module's own schema and of the kernel's): it returns every checked leaf whose `pg_stat_get_xact_tuples_inserted + _updated + _deleted` is above zero, and whether any kept leaf is. Checked leaves make an `*UnrecordedError` naming their roots, sorted; a kept one is a change.
7. The path rolls back on any error; otherwise it calls `EndCall` when something changed and the call was not a replay, and commits.

The counts are the server's own for the transaction, and they also hold those of earlier transactions on the connection that the server has not yet handed to the shared statistics (it hands them on when the connection is idle, at most once a second unless asked). `limits.apply` adds `pg_stat_force_next_flush()` to the statement every writable transaction already sends at its start, so the counts of that transaction are handed on before the connection serves the next one. A read-only transaction writes no row and leaves no count.

## State machine

```mermaid
%% alt: A unit is live from Begin until Close or the end of its context, and then ended for good.
stateDiagram-v2
  [*] --> live: work.Begin
  live --> ended: End.Close
  live --> ended: the context of the work is done
  ended --> [*]: End.Check, then commit or roll back
```

*Figure: A unit never returns to live: every use after Close or the end of its context is ErrUnitEnded.*

## Transactions and locks

| Step | Transaction | Isolation | Lock taken | Who else can hold it | When held |
|---|---|---|---|---|---|
| `NewChecker` | Housekeeping, read of the catalogue | Read committed | None | None | Not applicable |
| `Begin`, `Record`, `Close` | The work's | The work's | None of its own | Not applicable | Not applicable |
| `Assigned`, `Written` | The work's | The work's | None: functions of the transaction's own state | None | Not applicable |
| The hand-on of the counts | After the work's commit, on the idle connection | None | The shared statistics entry of each table written, briefly | Every server that writes the same table | The hand-on waits for the entry |

## Concurrent cases

```mermaid
%% alt: Two transactions on one connection: the first writes and asks for its counts to be handed on, so the second reads zero for that table.
sequenceDiagram
  participant A as transaction 1
  participant S as server
  participant B as transaction 2
  A->>S: apply (asks for the hand-on), INSERT into a checked table
  A->>S: COMMIT
  S->>S: idle: hands the counts of transaction 1 on
  B->>S: apply, the work, Assigned, Written
  S-->>B: zero for that table
```

*Figure: Without the hand-on, transaction 2 would read the insert of transaction 1 as its own and refuse a unit that wrote nothing.*

## Complexity and scale

| Operation | Cost | Assertion |
|---|---|---|
| `End.Check` after an entry | No statement | `TestTheEndOfAUnitPassesWhatWasRecordedBookkeepingAndNothing` |
| `End.Check` with no transaction id | One statement, no table read | `TestTheEndOfAUnitPassesWhatWasRecordedBookkeepingAndNothing` |
| `End.Check` with an id | Two statements; the second calls three counting functions for each walled leaf of the module's own schema and of the kernel's, a lookup in the backend's own hash of pending counts | `BenchmarkTheEndCheck` |
| `NewChecker` | One read of `pg_class` at start | None |

The full check runs for every unit whose transaction has an id and recorded no entry: a job always has one (it locks its own row to hold its lease), so every job that records nothing pays it, and so does a call that changed only bookkeeping. Its budget is 1 ms at the 99th percentile with a few thousand tables in the database.

The check reads only the leaves a unit can write: those of its module's own schema and of the kernel's. A module's queries name only its own schema, its foreign keys stay in it, only the kernel's migrations hold triggers, and a module reaches the kernel's tables only through the kernel's functions that take its unit, so no other table can change in its transaction. The cost is so set by one module's tables, not by the number of modules.

Measured apart from the test gate, on PostgreSQL 17 on a 20-thread laptop, with 3,000 walled tables in the database, prepared statements, six seconds a run, two runs each:

| Leaves read by the check | Clients | `Written`, mean | Transaction p99, without the check | Transaction p99, with it |
|---|---|---|---|---|
| All 3,000 | 1 | 1.61 to 1.64 ms | 0.07 to 0.08 ms | 2.1 to 3.4 ms |
| All 3,000 | 8 | 2.14 to 2.16 ms | 0.17 to 0.30 ms | 3.5 to 3.6 ms |
| 100 (one module and the kernel) | 1 | 0.05 ms | 0.15 to 0.17 ms | 0.30 to 0.32 ms |
| 100 (one module and the kernel) | 8 | 0.07 ms | 0.17 to 0.28 ms | 0.34 ms |

A leaf costs about half a microsecond, so reading every table of a database of 3,000 would be over the budget, and reading one module's and the kernel's is well inside it: a module would need about a thousand tables of its own to reach it. `BenchmarkTheEndCheck` runs the check in the test database on the kernel's and the example module's tables.

## Constants

| Constant | File | Value |
|---|---|---|
| `module.StartBudget` | `kernel/module/kit.go` | 5 seconds |
| `entry.CallKind` | `kernel/records/entry/entry.go` | `api.call`, never counted by the tally |

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| `ErrUnrecorded` (`*UnrecordedError`) | The transaction wrote a checked table and recorded nothing | Record the change with `Unit.Record`, or declare the table bookkeeping in the manifest |
| `ErrUnitEnded` | A unit, or its transaction, is used after its work | Do the work inside the handler |
| `ErrNotYourKind` | `Record` of a kind of another module | Record the module's own kinds |
| `ErrReadOnly` | `Record` in a read-only unit | Nothing: a read records nothing |
| `ErrBadStart` | `Begin` without what a unit needs, or in a unit's transaction | Fix the kernel path |
| `ErrBookkeeping` | A declaration names no walled table, twice, or with no reason | Fix the manifest |
| `ErrNotCounted` | `track_counts` is off | Turn it on in the database's configuration |

## Tests

| File | What it proves | Kind |
|---|---|---|
| `kernel/work/work_test.go` | The check refuses and passes; the unit ends; kinds and read-only; `Begin`; the checker and the kernel's list | Integration against PostgreSQL |
| `kernel/work/edges_test.go` | Cascades, partitions, attempts, the unit's own entries, every walled kernel table checked or kept | Integration against PostgreSQL |
| `kernel/work/bench_test.go` | The cost of the full check on the kernel's catalogue | Benchmark |
| `kernel/records/entry/tally_test.go` | Only the unit's own entries mark its tally | Unit |
| `kernel/data/tx_test.go` | A transaction counts only its own rows | Integration against PostgreSQL |
| `kernel/api/internal/door/door_test.go` | When the call's entry is written | Integration against PostgreSQL |
| `kernel/jobs/operate/unit_test.go` | A job's unrecorded write fails its attempt | Integration against PostgreSQL |
