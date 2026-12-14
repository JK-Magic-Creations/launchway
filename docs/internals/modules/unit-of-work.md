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
| `kernel/work/begin.go` | `Start`, `Begin`, `End.Close`, `End.Check`, `End.Committed` |
| `kernel/work/unit.go` | `Unit` and its methods; `Kernel` for the kernel parts a module calls with its unit; `AfterCommit` |
| `kernel/work/gate.go` | `gate`: what the unit's handle asks before each statement, and whose closing waits for a statement in flight |
| `kernel/work/check.go` | `Bookkeeping`, `Checker`, `NewChecker`, `Checker.check` |
| `kernel/work/queries/work.sql` | `Unmarked`, `WalledRoots`, `Written` |
| `kernel/work/ref.go`, `participant.go` | `Ref`; `Participant`, `Erasure`, `Participate` |
| `kernel/work/kernel.go` | `KernelBookkeeping` |
| `kernel/data/migrations/0032_unit_written.sql` | `kernel.unit_written` and the version of `kernel.wall` that gives every table behind the wall its four triggers |
| `kernel/records/entry/tally.go` | `Tally`, `NewTally`, `WithTally`, `TallyFrom`, `Tallied` |
| `kernel/data/guard.go`, `kernel/tenancy/bound.go` | `data.Gate`, `data.Guard`, `tenancy.Guarded` |
| `kernel/api/internal/door/door.go` | `door.Org`: begin, close, check, `EndCall` |
| `kernel/jobs/operate/run.go` | `inUnit`: the same for a job's run |

## Algorithm

1. A migration walls a table with `kernel.wall`, which enables and forces row-level security, creates the policy, and creates or replaces four statement triggers and, on a table that holds rows (not a partitioned parent), one deferred constraint trigger, `unit_commit` (step 9). The statement triggers are `AFTER INSERT`, `UPDATE`, `DELETE` and `TRUNCATE`, `FOR EACH STATEMENT`, the first three with a transition table (`written`). Each calls `kernel.unit_written` with the name of the table's partition root (the table itself when it is no partition). A partition is walled on its own, so a statement on the parent and one on the partition both fire.
2. `kernel.unit_written` returns at once for an insert, update or delete whose transition table is empty. Otherwise it adds the root's name to the transaction-local setting `launchway.unit_written` (`set_config(..., true)`), a comma-separated list with each name once. In a unit's transaction (the binding set `launchway.unit` to `on`) it also adds the root to `launchway.unit_unrecorded`, unless the table is the ledger's, is named in the binding's `launchway.unit_kept`, or the statement is a delete while the bound Organization is being deleted (its erasure).
3. `NewChecker(ctx, tx, kept)` runs at start on the housekeeping door, and refuses with `ErrNotMarked` (a `*NotMarkedError` naming what differs) any of these. `WallState` reads every table and partition behind the wall with its triggers as the database prints them (`pg_get_triggerdef` and the enabled state) and its policies: each must be walled and have exactly the triggers `data.WallTriggers` gives it: the four marks to the letter (table, timing, events, transition table, function and argument), and the check at commit by the SHA-256 of its definition with the table and root written as placeholders (`data.UnitCommitDigest`, which a test reads from a freshly migrated database). A check that differs is named with the definition the database prints and both digests. Each table must also have exactly the one policy `tenancy.WallPolicy` gives it. `OtherTriggers` reads every other trigger of the database's own schemas, which must be exactly the kernel's (`tenancy.KernelTriggers`: its guards, the counters of the queue and the ledger's own, the record mark among them) that the migrations the database has applied made, and `OffTriggers` counts the triggers turned off, which must be none. Which migrations the database has applied is read first, from the ledger (`KernelMigrations`, then `data.KernelSchemaOf`): a trigger that a removing migration not applied yet creates (the check reads the `CREATE TRIGGER` of its file: comments, quoted texts and function bodies left out, identifiers folded as PostgreSQL folds them, the table with its schema) may be missing, which is the case of a removing migration held until after a rollout, and when it is there it must be exactly the kernel's; any other missing, changed or extra trigger is refused. An expanding migration the ledger lacks is not waiting, it is an error (`ErrBehind`). The migration check keeps a removing file to what this reads (`removing-checked`). `UnitFunctions` reads the three functions of the check: each must have the body the last applied migration that writes it wrote (`KernelSchema.UnitFunctions`; the last definition in a file counts; a removing migration writes none of them), be written in PL/pgSQL, take no argument, return a trigger, run as the caller with exactly the setting `search_path=pg_catalog`, and be owned by the owner of the kernel's schema. `WalledRoots` lists the roots behind the wall; each declaration of bookkeeping must name one, once, with a reason (`ErrBookkeeping`).
4. `Begin(ctx, Start)` refuses a start without a transaction, scope, module or clock, a writable start without a recorder or a checker read by `NewChecker`, a context that already carries the tally of the same transaction, and a transaction the tenancy door did not bind with the options of a unit (`Checker.Unit`, which sets `Options.Unit` and the bookkeeping; `tenancy.CheckedUnit`) (`ErrBadStart`). It reads the actor and the call from the context, makes the `Tally` of the recorder, the transaction and the Organization, opens the unit's gate, wraps the transaction in `tenancy.Guarded` with the gate and returns the context with the tally.
5. The handler runs. `Unit.Record` adds no prefix to the kind: it refuses a kind that does not start with the module's name and a dot (`ErrNotYourKind`) and a read-only unit (`ErrReadOnly`), and calls the recorder with the context that carries the tally. The recorder calls `entry.Tallied` after the insert, which marks the tally only for the same recorder, transaction and Organization and a kind other than `api.call`.
6. Each statement through the unit's handle enters the gate (a read lock, then the check that the unit is open and its context not done) and leaves it once the statement was sent. `End.Close` takes the gate's write lock, so it waits for a statement in flight, and shuts it. From then on `Unit.alive` returns `ErrUnitEnded`, and `guarded.Exec`, `Query` and `QueryRow` return it without sending a statement. The same holds once the context the unit was begun with is done.
7. `End.Check` returns false for a read-only unit (from its own copy of the start, not the unit's) and true when the tally was marked. Otherwise `Written` reads the setting in one statement. An empty mark is no change; a name not declared bookkeeping makes an `*UnrecordedError` naming the tables, sorted; names that are all bookkeeping are a change.
8. The path rolls back on any error; otherwise it calls `EndCall` when something changed and the call was not a replay, and commits.
   Once the commit has returned without an error, and never otherwise, the path calls `End.Committed`, which runs the unit's after-commit functions (step 11).
9. At `COMMIT` PostgreSQL runs the deferred triggers. `unit_commit` fires for a row written behind the wall only when its condition holds, `coalesce(pg_catalog.current_setting('launchway.unit_queued', true), '') <> pg_catalog.set_config('launchway.unit_queued', 'on', true)`: true when no check is queued, which the condition then marks queued, and false while one is. `kernel.unit_commit` takes the table's root as its argument. It first clears the queued mark, so the next row written queues a check again; then it decides from the marks as they are when it runs: it passes when `launchway.unit_recorded` is set or the transaction is bound for no unit, and otherwise raises SQLSTATE `LWU01`, with the tables in its detail, when `launchway.unit_unrecorded`, with its own row's table added unless that table needs no entry, is not empty. The commit fails and the transaction rolls back. `launchway.unit_recorded` is set by `unit_recorded`, a statement trigger on `kernel.record_entries`, when an inserted entry is neither a call's (`api.call`) nor a recorded read's (`api.read`): neither records a write, so a recorded read that wrote a row behind the wall is refused at `COMMIT` even with its entry, whatever marks it cleared. `work.AtCommit` turns the error into the end check's `*UnrecordedError`.
10. A check can also run before `COMMIT`: `SET CONSTRAINTS ALL IMMEDIATE`, or the trigger by name, runs the queued check at once and then after each statement until the checks are deferred again. No write escapes it. When the statement trigger marks a table, either a check is queued and has not yet run (the queued mark is set), and it runs later, by `COMMIT` at the latest, and reads the mark; or none is (a check queued by the statement's own rows already ran), and the statement trigger refuses at once unless the transaction has recorded. A check that runs before its statement's trigger counts its own row's table as well, so either guard alone closes that order; the tests hold them together. A save point rolled back takes its marks and its run checks with it alike.

11. A kernel part may give a unit functions to run after its commit: `work.AfterCommit(u, fn)`. It is for telling what waits in memory that a change is now visible, such as a Station waiting for work. The unit takes at most `Start.MaxAfterCommit` of them (default `DefaultMaxAfterCommit`, 8), and no nil one (`ErrTooManyHooks`). The path keeps the `End` of the attempt that ran last; an attempt the tenancy door tried again rolled back, and its functions with it. `End.Committed` shuts the unit first, so a function cannot use the unit or its transaction (`ErrUnitEnded`), and runs the functions in the order they were given, each to its end, each through `spawn.Go`, so a panic is caught and becomes an error. That error goes to `Start.Report` (the server's log for a call, the jobs observer for a job) and the next function still runs; the work's outcome is already the commit's, and nothing a function does changes it. A function never runs inside the transaction, never before the commit returns, never on a rollback, and never on a commit the check refused (step 9). A recorded read (`door.ReadUnit`) changes nothing, and runs none. It has no handle on the database; it must only signal, never write. Modules cannot register one: `AfterCommit` is a function of the package, not a method of the unit, and is not on the module surface (rule `module-surface`, with a fixture that refuses it in a module and allows it in a kernel part).

The setting is the transaction's own: it is gone at commit or rollback, so nothing carries over to the next transaction on the connection, and a write rolled back to a save point takes its mark with it. Any statement of the application login could set the marks by name (`set_config`, `SET LOCAL`); no statement the product sends does: the migration check refuses, in every query, a `set_config` or `current_setting` whose name is not a literal on the list of the query's kind (a module's queries have none; the tenancy part's binding may set the Organization, `launchway.unit`, `launchway.unit_kept` and the housekeeping mark; the end check reads only its own; only the test fixture may set a name given at run time), so a name built by concatenation or a function is refused; `SET` and `RESET` are no query kind the check allows; a trigger function cannot be called but as a trigger; and the application login owns no table, so it cannot turn a trigger off, and cannot set `session_replication_role`, which skips triggers. `COPY` into a table behind the wall is refused by row-level security for every login; a truncation needs the owner. Raw SQL on the application login is therefore outside the check, and the product sends none (see [the module interface](../../architecture/modules/index.md#what-the-fence-is-and-is-not)).

## State machine

```mermaid
%% alt: A unit is live from Begin until Close or the end of its context, and then ended for good.
stateDiagram-v2
  [*] --> live: work.Begin
  live --> ended: End.Close (after the statement in flight)
  live --> ended: the context of the work is done
  ended --> [*]: End.Check, then commit or roll back
```

*Figure: A unit never returns to live: every use after Close or the end of its context is ErrUnitEnded.*

## Transactions and locks

| Step | Transaction | Isolation | Lock taken | Who else can hold it | When held |
|---|---|---|---|---|---|
| `NewChecker` | Housekeeping, read of the catalog | Read committed | None | None | Not applicable |
| `Begin`, `Record` | The work's | The work's | None of its own | Not applicable | Not applicable |
| A statement through the unit's handle | The work's | The work's | The gate's read lock, in the process | `End.Close` (the write lock) | While the statement is sent |
| `End.Close` | None | Not applicable | The gate's write lock, in the process | The statements in flight | Until they were sent |
| The triggers, `Written` | The work's | The work's | None: the transaction's own setting | None | Not applicable |

## Concurrent cases

```mermaid
%% alt: A kept handle sends a statement while the path closes the unit: Close waits for it, so the end check sees its mark.
sequenceDiagram
  participant K as kept handle
  participant G as gate
  participant P as kernel path
  K->>G: Enter (open)
  P->>G: End.Close waits
  K->>K: the statement is sent and marks the transaction
  K->>G: Leave
  G-->>P: shut
  P->>P: End.Check reads the mark
  K->>G: Enter
  G-->>K: ErrUnitEnded
```

*Figure: Without the wait, a statement could pass the check before Close and reach the transaction after End.Check, unchecked.*

## Complexity and scale

| Operation | Cost | Assertion |
|---|---|---|
| `End.Check` of a read-only unit, or after an entry | No statement | `TestTheEndOfAUnitPassesWhatWasRecordedBookkeepingAndNothing` |
| `End.Check` otherwise | One statement that reads one setting, whatever the number of tables | `BenchmarkTheEndCheck` |
| A statement that writes a table behind the wall | One trigger call; its transition table holds the rows the statement wrote | `BenchmarkTheMarkOfAWrite` |
| The check at commit, per transaction | One queued trigger call, run at `COMMIT` (and again for a row written after a check run early): one write and up to five reads of settings | `BenchmarkTheCheckAtCommitOnTheServer`, `BenchmarkTheCheckAtCommit` |
| The check at commit, per row written | The trigger's condition: one read and one write of a setting | `BenchmarkTheCheckAtCommit` |
| A read | Nothing: no trigger fires on a read | Not applicable |
| `NewChecker` | Six reads of the catalog at start | None |

Measured in the test gate's database (PostgreSQL 17 in a container on a 20-thread laptop shared with other work, reached over the container's forwarded port), with the benchmarks named, `-benchtime` as shown, two runs each, the load average noted where it mattered.

The cost of the mark to a statement that writes (`BenchmarkTheMarkOfAWrite`, 100 iterations): a block of the server's own language runs the statements in a transaction of the owner that is rolled back, once with the table's four triggers and once with them turned off in that transaction, the two alternating, and only the block is timed, so the time is the server's and no round trip is in it.

| Statement | Without the mark | With it | The mark |
|---|---|---|---|
| One-row insert | 11.7 to 11.8 µs | 15.4 to 15.5 µs | 3.6 to 3.7 µs |
| One-row update | 42.0 to 42.7 µs | 45.3 to 46.2 µs | 3.3 to 3.5 µs |
| Insert of 1,000 rows | 5.4 ms | 5.6 to 5.8 ms | 0.13 to 0.41 ms (under 0.5 µs a row) |

The budget is 20 µs a statement that writes; a read fires no trigger and pays nothing, and a statement's rows cost a copy each in the transition table.

The cost of the check at commit, measured two ways.

On the server alone (`BenchmarkTheCheckAtCommitOnTheServer`, 50 iterations): a block of the server's own language runs 1,000 units one after the other in one transaction of the owner that is rolled back; each clears the marks of a unit, marks itself recorded, writes one row and runs its deferred check at once with `SET CONSTRAINTS ALL IMMEDIATE`, which is what `COMMIT` does (recorded first, because a write to the table without the check, with none queued and nothing recorded, is refused at once). The block runs on the walled table and on a copy of it with the deferred trigger dropped, alternating, and only the block is timed, so no round trip is in the figure.

| Unit | Without the check | With it | The check |
|---|---|---|---|
| One-row write, checked | 16.1 to 16.4 µs | 24.6 to 25.2 µs | 8.5 to 8.7 µs a transaction |

Through the client (`BenchmarkTheCheckAtCommit`, 100 iterations): one unit's whole transaction (bind, one entry, write, `COMMIT`), timed by the client, on the same two tables, alternating.

| Write | Without the check | With it | The check |
|---|---|---|---|
| One row in one statement | 457 to 591 µs a transaction | 549 to 665 µs | 74 to 92 µs, inside the spread of the round trips |
| 1,000 one-row statements in one block | 13.1 to 13.2 ms | 18.3 to 18.4 ms | 5.2 µs a row |
| 10,000 rows in one statement | 37.2 to 39.3 ms | 40.6 to 42.4 ms | 0.31 to 0.34 µs a row, 3.1 to 3.4 ms a transaction (under 10 %) |

The check is queued once for each transaction and runs once at `COMMIT`, whatever the number of rows; every later row pays only the trigger's condition. Both stay inside the budget of 20 µs a statement that writes, so no batched form of the check was needed. The difference through the client for one row is a few microseconds' work hidden in the spread of two round trips; the figure on the server is the one to read.

The end check (`BenchmarkTheReadOfTheMark`, `-benchtime=20000x`, so 20,000 transactions spread over the clients; `BenchmarkTheEndCheck`, `-benchtime=20000x`, 20,000 units on 32 connections at once): in the first, each client runs a transaction that writes one row behind the wall, then the statement of the check and a statement of the same shape that reads no setting, each timed by the client; in the second, only `End.Check` of a unit that wrote a row of bookkeeping and recorded nothing is timed. The percentiles are over every timed statement or unit. Load average 1.3 to 1.5 for the first, rising from 1.5 during the second.

| Clients | Bare statement p50 / p99 | Statement of the check p50 / p99 | `End.Check`, whole unit path, p50 / p99 |
|---|---|---|---|
| 1 | 25 / 85 to 88 µs | 26 / 87 to 91 µs | Not measured apart |
| 32 | 248 to 273 / 833 to 1,207 µs | 249 to 273 / 835 to 1,160 µs | 276 to 556 / 986 to 993 µs |

The check costs what any statement costs: the round trip, the same with and without the read of the setting to within a few microseconds and a few percent. Its budget of 50 µs at the 99th percentile with 32 units at once is below one bare round trip on this machine (85 µs at the 99th percentile with one client), so it is not met here, and cannot be by any design that reads the mark in a statement of its own; what the check adds to the round trip is within the noise, and the spread between runs at 32 clients is the machine's. A read-only unit and a unit that recorded an entry send no statement.

## Constants

| Constant | File | Value |
|---|---|---|
| `module.StartBudget` | `kernel/module/kit.go` | 5 seconds |
| `entry.CallKind` | `kernel/records/entry/entry.go` | `api.call`, never counted by the tally |
| `work.DefaultMaxAfterCommit` | `kernel/work/begin.go` | 8 after-commit functions a unit takes when its start sets no limit |

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| `ErrUnrecorded` (`*UnrecordedError`) | The transaction wrote a checked table and recorded nothing | Record the change with `Unit.Record`, or declare the table bookkeeping in the manifest |
| `ErrUnitEnded` | A unit, or its transaction, is used after its work | Do the work inside the handler |
| `ErrNotYourKind` | `Record` of a kind of another module | Record the module's own kinds |
| `ErrReadOnly` | `Record` in a read-only unit | Nothing: a read records nothing |
| `ErrBadStart` | `Begin` without what a unit needs, or in a unit's transaction | Fix the kernel path |
| `ErrTooManyHooks` | `AfterCommit` with a nil function, or past the unit's limit | Give fewer functions, or raise `Start.MaxAfterCommit` |
| `ErrBookkeeping` | A declaration names no walled table, twice, or with no reason | Fix the manifest |
| `ErrNotMarked` | A table behind the wall lacks a trigger of the mark, or a trigger or function the check holds the database to is missing, changed or extra | Wall it with `kernel.wall`, or restore what the migrations made. A trigger of a removing migration that is held is not asked for |

## Tests

| File | What it proves | Kind |
|---|---|---|
| `kernel/work/work_test.go` | The check refuses and passes; the unit ends; kinds and read-only; `Begin`; the checker and the kernel's list | Integration against PostgreSQL |
| `kernel/work/edges_test.go` | Cascades, partitions, statements that wrote a row, every schema, the unit's own entries, a table without its mark, every walled kernel table checked or kept | Integration against PostgreSQL |
| `kernel/work/aftercommit_test.go` | After-commit functions run after the commit in order, see the change and find the unit ended; none run on a rollback or a refused commit; a panic is contained and reported; the bound | Integration against PostgreSQL |
| `kernel/work/gate_internal_test.go` | `End.Close` waits for a statement in flight | Unit |
| `kernel/work/bench_test.go` | The end check with 32 units at once | Benchmark |
| `kernel/data/mark_test.go` | What marks a transaction and what does not, truncation, `COPY` refused, the mark ends with its transaction, the application login cannot silence it; the cost of the triggers | Integration against PostgreSQL; benchmark |
| `kernel/records/entry/tally_test.go` | Only the unit's own entries mark its tally | Unit |
| `kernel/api/internal/door/door_test.go` | When the call's entry is written | Integration against PostgreSQL |
| `kernel/jobs/operate/unit_test.go` | A job's unrecorded write fails its attempt | Integration against PostgreSQL |
