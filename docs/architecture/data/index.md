---
title: "Data layer"
level: architecture
status: exists
question: "How does code reach PostgreSQL?"
---

# Data layer

**Question.** How does code reach PostgreSQL?

**Up:** [Data layer](../../concepts/data-layer.md)  
**Down:** [Transactions](transactions.md) · [Transaction handle](../../internals/data/transaction-handle.md)

## Problem and scope

In scope: the pool, the transaction function `Pool.InTx`, the handle it gives, the three timeouts, the check of the application login, and the bulk helper `InChunks`. Schema changes are on [Migrations](migrations.md), and the exit paths of one transaction are on [Transactions](transactions.md).

Out of scope: which Organization a transaction belongs to. The data layer knows one setting name, `data.OrgSetting` (`launchway.org`), and runs a function the caller passes as `TxOptions.Check` before the commit. [Binding](../../internals/tenancy/binding.md) sets the setting.

The packages allowed to import `kernel/data` are `kernel/tenancy`, `cmd/server`, `tools/migcheck` and `internal/testlib`. `TestTheDataLayerHasExactlyTheseImporters` pins the list; it names five packages because it includes `kernel/data` itself.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| DATA-1 | Code that is given a handle can run `Exec`, `Query` and `QueryRow` and nothing else: the handle is not a `pgx.Tx`, and its rows return no connection | Type; rules `database-driver`, `driver-paths`, `statement-call`, `reflection` | `TestTheHandleIsNotAPgxTransactionAndRowsGiveNoConnection` |
| DATA-2 | One call carries one statement in the extended protocol; a query mode, a rewriter and an empty text are refused | Code (`check`); the server refuses several statements in the extended protocol | `TestOneCallCarriesOneStatement` |
| DATA-3 | A transaction has a `Check` or `Unbound`, never both and never neither | Code (`ErrNoCheck`); rule `unbound-transaction` | `TestATransactionNeedsACheckOrTheUnboundOption` |
| DATA-4 | Every transaction sets its statement, lock and idle-in-transaction timeouts inside itself | Code (`limits.apply`); the logins store the same three values | `TestLimitsAreSetInsideEveryTransaction`, `TestPoolCarriesTheDefaultLimits` |
| DATA-5 | A connection that carries an Organization binding at the start of a transaction is not used and is closed | Code (`ErrStaleBinding`, `release`) | `TestAStaleBindingIsRefusedAndTheConnectionClosed` |
| DATA-6 | A function runs once unless the caller sets `RerunUpTo`, and reruns stop at that number | Code (`InTx`) | `TestNoRerunWithoutTheCallersWord`, `TestInTxRetriesAreBounded` |
| DATA-7 | A commit that did not answer is `ErrOutcomeUnknown`, never a cancellation, and its connection is closed | Code (`commitFailure`, `release`) | `TestACommitThatDidNotAnswerIsReportedAsUnknown` |
| DATA-8 | `data.Open` fails with `ErrLoginTooPowerful` (no server calls it on `main`) under a login that owns objects, can run DDL, is a superuser, bypasses row-level security or holds any other right the check lists | Code (`CheckApplicationLogin` in `Open`); database grants | `TestOpenRefusesToStartUnderTheOwnerLogin`, `TestTheCheckRefusesEveryWayToHoldMorePower` |
| DATA-9 | A transaction waits at most `AcquireTimeout` for a connection | Code (`acquireConn`) | `TestACallerWaitingForAConnectionNobodyWillReleaseIsRefusedAfterTheBound` |
| DATA-10 | A database address cannot set a setting of the `launchway.` namespace for every connection | Code (`refuseOrgSetting`) | `TestOpenRefusesAnOrganizationSettingInTheAddress` |
| DATA-11 | A session of the application, read or erase login runs no DDL, and the owner login cannot remove the guard | Database (event trigger `lw_refuse_ddl` in schema `lw_guard`, owned by the administrator) | `TestApplicationLoginRunsNoDDL`, `TestTheOwnerLoginCannotRemoveTheGuard` |
| DATA-12 | SQL text exists only in `.sql` files and generated code | Gates `sql-text`, `embedded-sql` | `TestDataBansRefuseViolationsAndPassCompliantCode` |
| DATA-13 | `data.OpenErase` opens a pool only on the erase login, refusing the owner, application and read logins and a superuser with `ErrNotErase`, holds it to the application login's check, and the pool says it is the erase login's | Code (`requireErase` in `OpenErase`, `Pool.Erase`) | `TestOpenEraseOpensOnlyTheEraseLogin`, `TestOpenEraseHoldsTheEraseLoginToTheCheck` |
| DATA-14 | The erase login may delete the rows of the erased tables of the ledger and their partitions, reading only their columns `org_id`, `id` and `txn_at`, read the columns `id`, `state` and `home_cell` of `kernel.organizations`, and run `kernel.sweep_batch`, and nothing else: no insert, update or truncate anywhere, no other table | Database (`setup/ledger.sql`, `setup/access.sql`) | `TestTheEraseLoginHoldsOnlyTheRightsOnTheLedger`, `TestTheEraseLoginTouchesNothingButTheLedger`, `TestTheEraseLoginReadsNothingOfTheLedgerButItsKey` |
| DATA-15 | A row of the ledger is deleted only while its Organization is being deleted, whatever Organization the session has bound itself to (the binding is a setting any session sets for itself) | Database (trigger `kernel.ledger_erasable` on each erased table; `org_wall` holds each statement to the one Organization it is bound to) | `TestTheEraseLoginCannotEraseTheLedgerOfAnOrganizationThatIsNotBeingDeleted`, `TestTheEraseLoginErasesOnlyTheBoundOrganizationBeingDeleted` |
| DATA-16 | Every transaction sets its own `transaction_timeout`, for the transaction only, by its first statement: the limit stored on the login, or its `TxOptions.MaxDuration` when shorter; one that lasts longer is ended by the database and reported as `ErrTransactionTimeout`, with nothing committed; a session setting left on a pooled connection does not carry into it; a `MaxDuration` above `LongestTransaction` is refused (`ErrPastLongestTransaction`) | Code (`limits.apply`); the database | `TestMaxDurationIsSetAsTheTransactionTimeout`, `TestATransactionLongerThanItsMaxDurationIsEnded`, `TestASessionsLimitLeftOnAPooledConnectionDoesNotCarry`, `TestTheLoginsLimitHoldsAfterASessionLiftedIt`, `TestAMaxDurationPastTheLongestTransactionIsRefused` |
| DATA-17 | A pool opens only on a login with `transaction_timeout` stored on it, above zero and at most `LongestTransaction` (60 s); the setup's `access.sql` stores it on the application, read and erase logins, the three the server connects as | Code (`checkLongestTransaction`); the database (`setup/access.sql`) | `TestAPoolOpensOnlyOnALoginHeldToTheLongestTransaction` |
| DATA-18 | A signal between the servers of a cell (`Pool.Signal`, `Pool.Listen`) is sent outside any transaction on a channel whose name is a plain lower-case name, carries at most `MaxSignalBytes` of text, and reaches every server listening on that channel at that moment, in the order sent; a listener whose connection is lost connects again, on a connection outside the pool, and says when it listens again, since what was sent meanwhile is lost | Code (`signal.go`) | `TestASignalReachesEveryListenerOfItsChannel`, `TestAListenerThatLosesItsConnectionListensAgain`, `TestABadChannelOrSignalIsRefused` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `Pool`, `Open`, `OpenErase`, `Config` | `kernel/data/pool.go` | Owns the connections, applies the timeouts, runs the login check at open on a connection of its own with its own statement budget |
| `AppendOnly` | `kernel/data/setup/appendonly.go` | The pinned list of the tables that only grow, and which of them a deletion erases |
| `Pool.InTx`, `TxOptions` | `kernel/data/tx.go` | Runs a function in one transaction, classifies the end, optionally reruns |
| handle | `kernel/data/tx.go` | The three methods and the rows type that gives no connection |
| `CheckApplicationLogin` | `kernel/data/logins.go`, `queries/logins.sql` | Reads the catalog facts of the session login and refuses excess rights |
| `Migrate`, `Apply`, `CheckSchema`, `Load` | `kernel/data/migrate.go`, `schema.go`, `plan.go`, `source.go` | Described on [Migrations](migrations.md) |
| `setup` | `kernel/data/setup/*.sql` | SQL templates that prepare a database for the four logins |
| `InChunks`, `BulkChunk` | `kernel/data/bulk.go` | Splits a bulk write into chunks of at most 1000 rows |
| `Pool.Signal`, `Pool.Listen`, `Listening` | `kernel/data/signal.go` | Small signals between the servers of a cell over the database's channels (`pg_notify`, `LISTEN`); the two statements are written in Go, as the timeouts are, because neither is a query the checked `.sql` files may hold |
| `Violation`, `IsNoRows` | `kernel/data/violation.go` | Classifies a database refusal from its code and fields, never its text |

```mermaid
%% alt: Code reaches PostgreSQL through one handle on the application login; the read login only reads; the owner login is held by the migration runner alone; the erase login is held by the sweep's deletes from the ledger.
flowchart LR
  T["kernel/tenancy"] -- "InTx with Check" --> P["Pool"]
  P -- "application login: rows, no DDL" --> PG[("PostgreSQL")]
  T -- "InTx, read-only work" --> R["Pool on the read login"]
  R -- "read login: SELECT only" --> PG
  M["Migrate"] -- "owner login: DDL, grants, ledger" --> PG
  T -- "sweep of the ledger of a deleted Organization" --> E["Pool on the erase login"]
  E -- "erase login: delete from the ledger, bound to one Organization being deleted" --> PG
  X["any other package"] -. "refused by import rule: only four packages import kernel/data" .-> P
```

*Figure: each login has one holder; only `Migrate` connects as the owner, and only the tenancy part's sweep of the ledger connects as the erase login; modules reach `Pool` only through `kernel/tenancy`.*

### The four logins

There are four logins so that no holder has a right its work does not need. The server's own login may not delete the ledger, which only grows; the owner, which may change the schema, is never held by the server; so the one piece of work that deletes from the ledger, the erasure of an Organization that is being deleted, has a login of its own that can do that and nothing more.

| Login | Rights | Who connects | Held by |
|---|---|---|---|
| Owner | Owns every schema and table, creates objects, writes the ledger of migrations; may not update, delete from or empty the tables that only grow | `Migrate` only; it refuses a different login with `ErrNotOwner` and an owner that can bypass row-level security with `ErrOwnerTooPowerful` | `setup/access.sql` (CREATE on the database), `setup/ledger.sql`, `requireOwner` |
| Application | CONNECT, USAGE on schemas, `SELECT`, `INSERT`, `UPDATE`, `DELETE` on tables, `USAGE`, `SELECT`, `UPDATE` on sequences, `EXECUTE` on `kernel.bind_for_write` and `kernel.sweep_batch`; `SELECT` only on `kernel.schema_migrations` | The server | `setup/grants.sql`, `setup/ledger.sql`, `lw_refuse_ddl`, `CheckApplicationLogin` |
| Read | CONNECT, USAGE, `SELECT` on tables and sequences, the application login's four timeouts, `default_transaction_read_only = on` | Read-only work through `Config.ReadPool` of the tenancy part | `setup/grants.sql`, `setup/access.sql`, `CheckApplicationLogin` |
| Erase | CONNECT, the application login's four timeouts, USAGE on the kernel's schema, `DELETE` on the erased tables of the ledger (`setup.AppendOnly`) and each of their partitions and `SELECT` on their columns `org_id`, `id` and `txn_at` only, `SELECT` on the columns `id`, `state` and `home_cell` of `kernel.organizations` (binding reads them), `EXECUTE` on `kernel.sweep_batch` | The tenancy part's sweep, through `Config.ErasePool` (`data.OpenErase`) | `setup/access.sql`, `setup/ledger.sql`, `lw_refuse_ddl`, `kernel.ledger_erasable`, `CheckApplicationLogin`, `requireErase` |

All four are subject to the row-level policy `org_wall`. The names of the logins are configuration (`setup.Logins`), not part of any script. The administrator creates the four logins, with no special attribute (the test helper makes the erase login `NOINHERIT` as well), and runs `access.sql` and `database.sql`. The migration runner keeps the rights on the tables after every migration (`grants.sql` and, for the kernel's schema, `ledger.sql`), so a table or a partition made later gets the erase login's rights, or none, the day it is made.

The erase login reads `kernel.organizations`, a table of the installation that is not walled, so it can read the id, state and cell of every Organization (not its name or slug). It sets its own binding, so `org_wall` holds each of its statements to one Organization but not to the right one: what holds its deletes to an Organization that is being deleted is the trigger `kernel.ledger_erasable`, which refuses a delete of a row whose Organization is not in the state `deleting`, whoever runs it. Bound to any Organization it reads only the key of a row of the ledger, never its content.

## Mechanism

```mermaid
%% alt: One attempt of InTx: acquire a connection, begin, set the limits and read the binding in one statement, run the function and the check, commit, then release or close the connection.
sequenceDiagram
  participant C as caller
  participant I as Pool.InTx
  participant D as PostgreSQL
  C->>I: InTx(ctx, opts, fn)
  I->>I: Check xor Unbound, else ErrNoCheck
  I->>D: acquire a connection, BEGIN
  I->>D: set_config timeouts, read launchway.org
  D-->>I: empty, or ErrStaleBinding
  I->>C: fn(ctx, handle)
  C->>D: generated queries through the handle
  I->>D: Check(ctx, handle)
  I->>D: COMMIT
  D-->>I: ok, conflict or no answer
  I->>I: release, or close the connection
```

*Figure: the limits and the stale-binding test share one statement, so a connection with a binding never runs the caller's function.*

1. `InTx` returns `ErrNoCheck` unless exactly one of `Check` and `Unbound` is set.
2. `attempt` takes a connection with `acquireConn` and begins a transaction at the requested isolation and access mode.
3. `limits.apply` runs one statement: `set_config` for the three timeouts with `is_local` true, and a read of `launchway.org`. A non-empty value returns `ErrStaleBinding`.
4. The function runs with the handle. A returned error or a panic rolls back with `rollback`.
5. `Check` runs in the same transaction. A refusal rolls back and returns `ErrCheckFailed` wrapping the cause.
6. `tx.Commit` runs. A serialization failure (`40001`) or deadlock (`40P01`) is retryable; `InTx` waits with jittered back-off and runs the function again only while `RerunUpTo` allows.
7. `release` returns the connection, or closes it after an unknown commit outcome, a stale binding or a failed rollback.

## Data model

The data layer owns one table, `kernel.schema_migrations`, which is global. [Migrations](migrations.md#data-model) shows its columns, and [Schema](../../reference/schema.md) lists every kernel table.

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| Context canceled or past its deadline | The transaction ends | `ErrCanceled`, `ErrDeadline` | `TestCancellationAndDeadlineHaveTheirOwnErrors` |
| Statement longer than the statement timeout | Server cancels it | `ErrStatementTimeout` | `TestStatementTimeoutEndsALongStatement` |
| The application's statement timeout is shorter than the start-up checks need | The checks run on one connection of their own, opened with a statement timeout of 30 seconds or the configured one, whichever is longer, so a short timeout meant for application statements cannot stop the server from starting. The pool's connections never carry the larger budget, and the connection is closed afterward; a failure to close it is reported. | The pool opens, and keeps the configured timeout | `TestAPoolWithAShortStatementTimeoutStartsAndKeepsTheTimeout` |
| Wait for a lock longer than the lock timeout | Server cancels the wait | `ErrLockTimeout` | `TestLockTimeoutEndsAWaitForALock` |
| Transaction idle past its limit | Server ends it | `ErrIdleInTransaction` | `TestIdleInTransactionTimeoutEndsAForgottenTransaction` |
| Serialization failure or deadlock, no rerun allowed | Function ran once | `ErrConflict` | `TestNoRerunWithoutTheCallersWord` |
| Reruns used up | Last error wrapped | `ErrConflict` | `TestInTxRetriesAreBounded` |
| Write in a read-only transaction | Server refuses | `ErrReadOnly` | `TestInTxReadOnlyRefusesWrites` |
| No free connection within `AcquireTimeout` | Function not run | `ErrPoolExhausted` | `TestACallerWaitingForAConnectionNobodyWillReleaseIsRefusedAfterTheBound` |
| Commit does not answer | Connection closed; the caller must read before repeating the work | `ErrOutcomeUnknown` | `TestACommitThatDidNotAnswerIsReportedAsUnknown` |
| `Check` refuses | Rolled back | `ErrCheckFailed` | `TestRebindingInsideATransactionIsRefusedBeforeTheCommit` |
| Connection carries a binding | Not used, closed | `ErrStaleBinding` | `TestAStaleBindingIsRefusedAndTheConnectionClosed` |
| Login has excess rights at start | Pool closed, `Open` fails | `ErrLoginTooPowerful` | `TestTheCheckRefusesEveryWayToHoldMorePower` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Statement timeout | 30 s | `DefaultStatementTimeout`, `kernel/data/pool.go` |
| Lock timeout | 5 s | `DefaultLockTimeout` |
| Idle-in-transaction timeout | 30 s | `DefaultIdleInTxTimeout` |
| Connections per pool | 10 | `DefaultMaxConns` |
| Wait for a connection | 5 s | `DefaultAcquireTimeout` |
| Reruns | No cap: the caller passes any number; the default of `RerunUpTo` is 0, and `DefaultRerun` (5) is a value callers may use | `DefaultRerun`, `kernel/data/tx.go` |
| Wait between reruns | 10 ms doubling to 500 ms, with jitter | `retryBase`, `retryLimit` |
| Rollback and close wait | 5 s | `rollbackLimit` |
| Rows per bulk statement | 1000 | `BulkChunk`, `kernel/data/bulk.go` |

## Trade-offs

**One handle of three methods.** Rejected: pass the driver's transaction and rely on review. The driver type reaches batches, bulk copy and the connection, so no gate can tell a permitted use from a forbidden one. Cost: a call the handle does not offer has no path, and a bulk load uses `InChunks` with a generated `unnest` insert.

**Run once by default.** Rejected: rerun every conflict. A function may hold state outside the transaction, and a rerun repeats its effect. Cost: every caller that can rerun must say so with `RerunUpTo`; the others handle `ErrConflict`.

**Check or Unbound, never neither.** Rejected: a default of no check. A transaction with no check before commit is a visible choice. Cost: one more field on every call, and the rule `unbound-transaction` limits who may choose `Unbound`.

**No connection reset on release.** Rejected: wipe session state when a connection returns. Every transaction asserts an empty binding as its first statement, and the handle cannot run a statement that changes session state. Cost: the guarantee rests on DATA-1 and DATA-5, and a connection of doubtful state is closed instead (DATA-7).

## Verification

The tests run against a real PostgreSQL: `kernel/data/door_test.go`, `tx_test.go`, `pool_test.go`, `logins_test.go`, `bulk_test.go` and `violation_test.go`. `internal/testlib/db_test.go` covers the guard and the read login. The gates `database-driver`, `sql-text`, `statement-call` and `unbound-transaction` are held by `TestDataBansRefuseViolationsAndPassCompliantCode` in `tools/archtest`.

`BenchmarkSmallTransaction` in `kernel/data/cost_test.go` reports the cost of a begin, the limits, one statement and a commit. No test asserts a value for it, so no throughput figure is published. No test connects as the owner login and reads a walled table.

## Known limits

- The handle does not parse the text it is given. That SQL text comes only from generated code is held by the gates `sql-text` and `statement-call` at build time, not at run time.
- A session of the application login can run `set_config('launchway.org', ...)` or call `kernel.bind_for_write`: the database grants both. Only generated queries run, and the query check refuses `set_config` outside the tenancy and test directories (rule `query-call`).
- `CheckApplicationLogin` runs once, when the pool opens. A right granted to the login later is not seen until the next start.
- A function that returns while a statement is still running is not handled on `main`; see [Transactions](transactions.md#abandoned-statements).
