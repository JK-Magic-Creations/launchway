---
title: "Transaction handle: internals"
level: internals
status: exists
question: "How does one transaction attempt run, step by step?"
---

# Transaction handle: internals

**Question.** How does one transaction attempt run, step by step?

**Up:** [Transactions](../../architecture/data/transactions.md)  
**Down:** [Errors](../../reference/errors.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `Pool.InTx` | `kernel/data/tx.go` | Validates options, loops over attempts, decides rerun |
| `Pool.attempt` | `kernel/data/tx.go` | One transaction on one connection |
| `Pool.acquireConn` | `kernel/data/tx.go` | Takes a connection within `AcquireTimeout` |
| `limits.apply` | `kernel/data/pool.go` | Sets the three timeouts and reads the binding in one statement |
| `release`, `rollback` | `kernel/data/tx.go` | Return or close a connection; end a transaction that did not commit |
| `commitFailure`, `outcomeUnknown` | `kernel/data/tx.go` | Separate a known rollback from a commit that did not answer |
| `handle`, `rows`, `check` | `kernel/data/tx.go` | The three-method handle and its argument check |
| `classify`, `retryable`, `sqlState` | `kernel/data/errors.go` | Map the end of an attempt to the error the caller sees |
| `DBTX` | `kernel/data/tx.go` | The interface sqlc-generated code needs: `Exec`, `Query`, `QueryRow` |

## Algorithm

`InTx`:

1. Return `ErrNoCheck` unless exactly one of `Check` and `Unbound` is set, and `ErrPastLongestTransaction` for a `MaxDuration` above `LongestTransaction`.
2. `limit` is `max(RerunUpTo, 0)`. Loop with `attempt` counting from 0.
3. Call `attempt`. On nil, return nil. On an error that is not `retryable`, return `classify(ctx, err)`.
4. On a retryable error with `attempt >= limit`, return `ErrConflict` wrapping the error and the number of runs.
5. Otherwise wait `wait.Jitter(wait.Backoff(attempt+1, retryBase, retryLimit))`. A wait that ends because the context ended returns `classify` of that error.

`attempt`:

1. `acquireConn`: `Acquire` under a context bounded by `AcquireTimeout`. A deadline that is not the caller's own is `ErrPoolExhausted`.
2. Register `release` as a deferred function. It joins its own error to the result.
3. `BeginTx` with the isolation level and access mode.
4. Register the deferred rollback, which runs unless `done` is set.
5. `limits.apply`.
6. Call `fn` with a `handle`. A returned error returns from `attempt` and the deferred functions run.
7. Run `Check` when set; wrap a refusal in `ErrCheckFailed`.
8. Set `done` and call `Commit`. A failed commit goes through `commitFailure`.

`handle.check` runs before every call. It refuses a text that is empty after trimming and any argument of type `pgx.QueryExecMode` or `pgx.QueryRewriter`. `Exec` sends the statement with `tx.Query`, closes the rows at once and returns the command tag, so the driver never uses its simple-protocol `Exec` for a call without arguments. The server refuses a text with two statements in the extended protocol.

## State machine

The connection's lifecycle is on [Transactions](../../architecture/data/transactions.md#outcome-matrix). The handle holds the driver transaction and no state of its own; the state below is the driver's, seen through the handle's methods.

```mermaid
%% alt: The handle is ready, has a rows value open while a query's rows are read, and is ended by the commit or rollback; rows left open when the function returns are not handled on main.
stateDiagram-v2
  [*] --> Ready: BeginTx
  Ready --> Ready: Exec or QueryRow completes
  Ready --> RowsOpen: Query returns rows
  RowsOpen --> Ready: rows.Close, or Next returns false
  Ready --> Ended: Commit or rollback
  RowsOpen --> Ended: function returns with rows never closed
  Ended --> [*]
```

*Figure: a `Query` leaves the connection busy until its rows are closed; on `main` nothing detects rows left open when the function returns (see [Abandoned statements](../../architecture/data/transactions.md#abandoned-statements)).*

## Transactions and locks

- The transaction takes no lock of its own.
- The statement timeout, lock timeout and idle-in-transaction timeout are set with `set_config(..., true)`, so they end with the transaction and never touch the session.
- `rollback` and the close of a doubtful connection run under a context bounded by `rollbackLimit` (5 s), derived from the caller's context. When the caller's context has ended, the rollback cannot be sent, `errRollback` marks the failure, and `release` closes the connection; the server rolls back what a closed connection left open.
- The commit of an unknown outcome closes the connection through `release`, so the next user never shares a connection with a transaction in doubt.

## Concurrent cases

| Case | Behavior | Test |
|---|---|---|
| Pool of one connection, caller holds it and asks for a second | The second waits `AcquireTimeout`, then `ErrPoolExhausted` | `TestACallerWaitingForAConnectionNobodyWillReleaseIsRefusedAfterTheBound` |
| Caller cancels while waiting for a connection | Returns the caller's own cancellation | `TestACancelledWaitForAConnectionIsTheCallersOwnError` |
| Two transactions conflict at `Serializable` | One fails with `40001`; with `RerunUpTo` it runs again | `TestInTxRunsAgainAfterASerializationFailure` |
| Two transactions deadlock | One fails with `40P01` and is treated as a conflict | `TestInTxRetriesADeadlockToo` |
| Context ends during the wait between reruns | The wait returns at once | `TestCancellingDuringTheWaitBetweenRetriesStopsAtOnce` |
| A connection with a binding returns to the pool | The next attempt's first statement finds it and closes it | `TestAStaleBindingIsRefusedAndTheConnectionClosed` |

## Complexity and scale

Besides the function's statements, an attempt sends `BEGIN`, one statement for the limits and the binding, and `COMMIT`, plus a `Check` statement when the caller supplies one. The cost is constant per transaction and independent of table sizes. `BenchmarkSmallTransaction` in `cost_test.go` reports it and asserts nothing. The pool holds at most `MaxConns` connections (10 by default), so concurrent transactions beyond that wait up to `AcquireTimeout`.

## Constants

| Name | Value | File |
|---|---|---|
| `DefaultRerun` | 5; a value callers may pass, not a cap | `tx.go` |
| `retryBase`, `retryLimit` | 10 ms, 500 ms | `tx.go` |
| `rollbackLimit` | 5 s | `tx.go` |
| `DefaultStatementTimeout` | 30 s | `pool.go` |
| `DefaultLockTimeout` | 5 s | `pool.go` |
| `DefaultIdleInTxTimeout` | 30 s | `pool.go` |
| `DefaultMaxConns` | 10 | `pool.go` |
| `DefaultAcquireTimeout` | 5 s | `pool.go` |
| `OrgSetting` | `launchway.org` | `pool.go` |
| SQLSTATE `40001`, `40P01`, `57014`, `55P03`, `25P03`, `25006` | serialization, deadlock, query canceled, lock timeout, idle in transaction, read-only | `errors.go` |

## Errors

`classify` applies in this order and stops at the first match.

| Order | Condition | Result |
|---|---|---|
| 1 | The error is an `outcomeUnknown` | `ErrOutcomeUnknown` wrapping the cause |
| 2 | The caller's context passed its deadline | `ErrDeadline` wrapping the error |
| 3 | The caller's context was canceled | `ErrCanceled` wrapping the error |
| 4 | SQLSTATE `57014` | `ErrStatementTimeout` |
| 5 | SQLSTATE `55P03` | `ErrLockTimeout` |
| 6 | SQLSTATE `25P03` | `ErrIdleInTransaction` |
| 7 | SQLSTATE `25006` | `ErrReadOnly` |
| 8 | Anything else | Returned unchanged |

`ErrNoCheck`, `ErrCheckFailed`, `ErrStaleBinding`, `ErrPoolExhausted` and `ErrConflict` are returned where they arise, not by `classify`. See [Errors](../../reference/errors.md) for every exported value.

## Tests

`kernel/data/tx_test.go` runs each outcome against a real PostgreSQL through a widgets fixture. `door_test.go` covers the handle: `TestTheHandleIsNotAPgxTransactionAndRowsGiveNoConnection`, `TestOneCallCarriesOneStatement`, `TestLimitsAreSetInsideEveryTransaction`, `TestACommitThatDidNotAnswerIsReportedAsUnknown`, `TestNoRerunWithoutTheCallersWord` and `TestATransactionNeedsACheckOrTheUnboundOption`. No test forces a failed rollback, so the `errRollback` path has no test of its own.
