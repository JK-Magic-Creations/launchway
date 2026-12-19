---
title: "Binding: internals"
level: internals
status: exists
question: "How does a transaction get bound to one Organization?"
---

# Binding: internals

**Question.** How does a transaction get bound to one Organization?

**Up:** [The wall](../../architecture/tenancy/wall.md)  
**Down:** [Tenancy API](../../reference/tenancy-api.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `InOrg`, `Cell.inOrg`, `admit`, `mode` | `kernel/tenancy/internal/core/door.go` | The door and its rule |
| `Scope`, `OrgScope`, `Organization` | `kernel/tenancy/internal/core` | A `Scope` holds a cell and an Organization id; only `admin.OrgScope` makes one |
| `markInside`, `inside`, `withOrganization` | `internal/core/context.go` | Nesting guard and the id carried for logs |
| `BindOrganization`, `BindOrganizationForWrite`, `LockOrganizationForChange` | `kernel/tenancy/queries/organizations.sql` | The statements that bind and lock |
| `kernel.bind_for_write` | `kernel/data/migrations/0043_contract_bind_for_write_lock.sql` (first `0004_sweep_batch.sql`) | Takes the shared lock, reads the state, sets the binding |
| `data.BoundOrganization`, `data.OrgSetting` | `kernel/data/pool.go` | Read the setting; its name |
| `Cell.poolFor` | `internal/core/cell.go` | Chooses the read pool for read-only work when the cell has one |

## Algorithm

`inOrg(ctx, id, opts, mode, fn)`:

1. If `ctx` is marked inside a door call, return `ErrNested`.
2. Build `TxOptions` from `opts` with a `Check` that reads `BoundOrganization` and returns `ErrWrongOrganization` unless it equals `id`.
3. Run `InTx` on `poolFor(opts.ReadOnly)`.
4. In the transaction, choose the bind statement. A read-only call, and the sweep, run `BindOrganization`: `SELECT set_config(setting, o.id::text, true), o.state, o.home_cell FROM kernel.organizations o WHERE o.id = $id`. Every other call runs `BindOrganizationForWrite`, which calls `kernel.bind_for_write`.
5. No row, or an empty state, returns `ErrNotFound`. The binding is set only when the row exists, so an unknown id binds nothing.
6. A `home_cell` other than the cell's name returns `NotHereError`.
7. `admit(state, readOnly, mode)` decides; see [The wall](../../architecture/tenancy/wall.md#what-admit-decides).
8. Call `fn` with a context that is marked inside and carries the id.

`kernel.bind_for_write(setting, org)`:

1. At every isolation level, take `pg_advisory_xact_lock_shared(hashtextextended('launchway.organization:' || org, 0))`. A state change takes the same key exclusively, and a request for it is queued ahead of any later shared request, so a steady stream of writers cannot keep it waiting. The function is the one `0043_contract_bind_for_write_lock.sql` defines; `0004_sweep_batch.sql` first took the lock at `read committed` only, and a row lock alone does not queue new share lockers behind a waiting update.
2. At `read committed`, read the state. Each statement sees what is committed when it starts, so the state is read after the lock is held.
3. At `repeatable read` and `serializable`, read the state with `SELECT ... FOR SHARE` on the row. The transaction's snapshot may predate a state change that committed while it waited for the lock, and a row changed since the snapshot ends the transaction with a serialization failure; a writer that may run again sees the new state on its next run. A writer that waits longer than the lock timeout for the lock is refused with `ErrLockTimeout` (busy) and commits nothing: `InTx` does not run it again.
4. If the row exists, `set_config(setting, org, true)`. Return the state.

The function is `SECURITY INVOKER` with `search_path = pg_catalog`.

## State machine

A transaction through the door goes unbound, bound, then ended.

```mermaid
%% alt: A transaction starts unbound, becomes bound to one Organization, and ends; a rebinding or a stale binding is refused or rolled back.
stateDiagram-v2
  [*] --> Unbound: "begins; the data layer refuses a stale binding (ErrStaleBinding)"
  Unbound --> Bound: "the door binds one Organization"
  Bound --> Ended: "Check passes, commit"
  Bound --> RolledBack: "Check finds another binding"
  Ended --> [*]
  RolledBack --> [*]
```

*Figure: the three states of a transaction through the door, and the two ways it can end.*

The data layer proves the unbound start (`ErrStaleBinding`) and the door proves the bound end (`Check`). Two rules keep any other statement from rebinding: `query-call` refuses `set_config`, `current_setting` and the `kernel.*` functions in application queries, and `statement-call` keeps hand-written statements out of modules. A transaction that rebinds anyway is rolled back by `Check`.

## Transactions and locks

| Caller | Lock on the Organization | Held until | Waits for |
|---|---|---|---|
| Read-only call | None | | Nothing |
| Writer at any level | Shared advisory lock | End of transaction | A state change in progress |
| Writer at `repeatable read` or `serializable` | Also `FOR SHARE` on the row | End of transaction | Nothing more; a row changed since the snapshot is a serialization failure |
| State change (`stepWith`) | Exclusive advisory lock, then a row update | End of transaction | Every writer holding the shared lock |
| `kernel.sweep_batch` | Exclusive advisory lock | End of batch | Writers (none are admitted for a deleting Organization) |

A wait beyond `lock_timeout` (5 s) returns `ErrLockTimeout`. A writer at a higher isolation whose snapshot predates a committed state change fails with a serialization failure (`40001`), which is `ErrConflict` unless `RerunUpTo` is set.

## Concurrent cases

```mermaid
%% alt: A writer holds the shared lock; a suspension waits for it. At read committed a writer that begins after the suspension reads the new state. At repeatable read the writer's snapshot predates the step, so the row read ends the transaction with a serialization failure.
sequenceDiagram
  participant W1 as writer, read committed
  participant S as Suspend
  participant W2 as writer, repeatable read
  participant DB as PostgreSQL
  W1->>DB: bind_for_write: shared advisory lock, read state active
  S->>DB: exclusive advisory lock (waits)
  W1->>DB: commit, lock released
  DB-->>S: lock granted, UPDATE state to suspended, commit
  W1->>DB: next write: lock, read state suspended
  DB-->>W1: ErrSuspended
  Note over W2: snapshot taken before the step
  W2->>DB: bind_for_write: shared lock, then SELECT ... FOR SHARE on the row
  DB-->>W2: serialization failure (40001), ErrConflict or a rerun
```

*Figure: only the `read committed` branch has a test for suspension (`TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot`); the `repeatable read` branch is tested for deletion only.*

| Case | Result | Test |
|---|---|---|
| A writer holds the lock and a suspension arrives | The suspension waits for the writer's commit; a reader does not wait | `TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot` |
| Eight writers run while a deletion begins, at each isolation level | Every committed write precedes the start of the deletion; the row count at `BeginDeletion` equals the count after, and the sweep removes exactly that many | `TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel` |
| `InOrg` inside `InOrg`, same or other Organization | Refused before a second connection is taken | `TestInOrgInsideInOrgIsRefusedForTheSameAndForAnotherOrganization` |
| Four nested callers on a pool of four | None hangs | `TestAPoolOfFourWithFourNestedCallersDoesNotHang`, `TestAPoolOfFourWithFourCallersUsingTheOuterContextFailsFastNotForEver` |
| A call that follows a finished call | Allowed; the mark of the finished call is gone | `TestSequentialCallsAndTheContextMarkOfAFinishedCallAreFine` |

## Complexity and scale

A bound call adds one statement to the transaction: the bind. A writer adds an advisory lock acquisition in the same statement. `BenchmarkDoorBareReadOnly`, `BenchmarkDoorInOrgReadOnly`, `BenchmarkDoorBareReadWrite` and `BenchmarkDoorInOrgReadWrite` report the cost against a bare data-layer call and assert nothing. The listing queries use an index with 200 000 Organizations (`TestEveryListQueryUsesAnIndexAtTwoHundredThousandOrganizations`).

## Constants

| Name | Value | Where |
|---|---|---|
| `OrgSetting` | `launchway.org` | `kernel/data/pool.go` |
| Advisory lock key | `hashtextextended('launchway.organization:' || id, 0)` | `0004_sweep_batch.sql`, `LockOrganizationForChange` |
| `DefaultLockTimeout` | 5 s | `kernel/data/pool.go` |
| Isolation levels | `ReadCommitted` (zero value), `RepeatableRead`, `Serializable` | `internal/core/door.go` |

## Errors

| Error | Where it arises |
|---|---|
| `ErrNoScope` | Zero `Scope` |
| `ErrNested` | Door or global work called inside the door |
| `ErrNotFound` | Bind returned no row |
| `ErrNotHere`, `NotHereError` | `home_cell` is another cell |
| `ErrSuspended`, `ErrGone`, `ErrInvalidState` | `admit` |
| `ErrWrongOrganization` | The `Check` before commit, wrapped in `data.ErrCheckFailed` |
| `data.ErrStaleBinding` | The data layer's first statement |

## Tests

`kernel/tenancy/internal/core/door_test.go`, `race_test.go`, `nested_test.go` and `plan_test.go`, and `kernel/tenancy/tenancy_test.go` (`TestTheDoorRefusesWhatIsNotAScope`, `TestTheDoorAndTheAnswersAboutErrorsWorkThroughThePackageAModuleImports`), run against a real PostgreSQL with the fixture table `fixture.widgets`. The tests that prove the binding are `TestTheDoorShowsAnOrganizationOnlyItsOwnRows`, `TestACheckBeforeCommitCatchesATransactionThatRebindsItself`, `TestAConnectionThatCarriesABindingIsRefusedAndClosed`, `TestTheContextOfTheFunctionCarriesTheOrganizationIDForLogsOnly` and `TestReadOnlyWorkRunsOnTheReadLoginWhenTheCellHasOne`.
