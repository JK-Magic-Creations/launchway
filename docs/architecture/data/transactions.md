---
title: "Transactions: architecture"
level: architecture
status: exists
question: "What exactly happens in a transaction, on every exit path?"
---

# Transactions: architecture

**Question.** What exactly happens in a transaction, on every exit path?

**Up:** [Data layer](index.md)  
**Down:** [Transaction handle](../../internals/data/transaction-handle.md) · [Errors](../../reference/errors.md)

> The section [Abandoned statements](#abandoned-statements) and invariant TX-6 describe the part of the transaction handle that the job queue needs.

## Problem and scope

`Pool.InTx` runs a caller's function in one transaction and returns exactly one outcome: committed, rolled back with a named reason, or commit outcome unknown. This page lists every way one attempt can end, what happens to the connection, and which error the caller sees. The step order of an attempt is on [Data layer](index.md#mechanism); the code is on [Transaction handle](../../internals/data/transaction-handle.md).

Out of scope: which Organization the transaction is bound to ([The wall](../tenancy/wall.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| TX-1 | A commit is sent only after the function and the check before commit returned nil | Code (`attempt`) | `TestRebindingInsideATransactionIsRefusedBeforeTheCommit`, `TestInTxRollsBackAndReturnsTheFunctionsOwnError` |
| TX-2 | A panic in the function rolls the transaction back and then continues to the caller | Code (deferred `rollback`) | `TestInTxRollsBackAndRepanicsWhenTheFunctionPanics` |
| TX-3 | A read-only transaction refuses every write | Database (access mode), `ErrReadOnly` | `TestInTxReadOnlyRefusesWrites` |
| TX-4 | The function runs again only after SQLSTATE `40001` or `40P01`, at most `RerunUpTo` more times, each in a new transaction after a back-off that ends when the context ends | Code (`InTx`, `retryable`) | `TestInTxRunsAgainAfterASerializationFailure`, `TestInTxRetriesADeadlockToo`, `TestInTxRetriesAreBounded`, `TestCancellingDuringTheWaitBetweenRetriesStopsAtOnce` |
| TX-5 | A commit that returned no answer is `ErrOutcomeUnknown`, and its connection is closed, not reused | Code (`commitFailure`, `release`) | `TestACommitThatDidNotAnswerIsReportedAsUnknown` |
| TX-6 | A function that returns while a statement is still running commits nothing. | Code (`commitUnlessBusy`, `giveUp`) | `TestAFunctionThatReturnsWithAStatementGoingIsNotCommitted` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `InTx` | `kernel/data/tx.go` | Validates options, loops over attempts, decides rerun |
| `attempt` | `kernel/data/tx.go` | One transaction on one connection |
| `release` | `kernel/data/tx.go` | Returns the connection to the pool, or closes it |
| `rollback` | `kernel/data/tx.go` | Ends a transaction that did not commit, within `rollbackLimit` |
| `classify`, `retryable` | `kernel/data/errors.go` | Turn the end of an attempt into the error the caller sees |

## Mechanism

### Outcome matrix

Every return path of `attempt`, with the connection and the error the caller sees after `classify`.

| Exit | Committed | Connection | Error |
|---|---|---|---|
| Function and check return nil, commit succeeds | Yes | Reused | nil |
| No free connection within `AcquireTimeout` | No (never begun) | None taken | `ErrPoolExhausted` |
| Acquiring a connection fails for another reason (the database is down, a connection is refused) | No (never begun) | None taken | The driver error, unchanged unless the caller's context ended |
| Caller's context ends while waiting for a connection | No (never begun) | None taken | `ErrCanceled` or `ErrDeadline` |
| `BeginTx` fails | No | Reused | The driver error, classified |
| The first statement finds a binding | No, rolled back | Closed | `ErrStaleBinding` |
| The first statement fails otherwise | No, rolled back | Reused; closed if the rollback failed | The driver error, classified |
| The function returns an error | No, rolled back | Reused; closed if the rollback failed | The function's error, or the matching `ErrXxx` when it is a timeout, a cancellation or a read-only refusal |
| The function panics | No, rolled back | Reused; closed if the rollback failed | The panic continues to the caller |
| `Check` returns an error | No, rolled back | Reused; closed if the rollback failed | `ErrCheckFailed` wrapping the cause |
| Commit returns a server error | No | Reused | The server error; `40001` and `40P01` rerun while `RerunUpTo` allows, else `ErrConflict` |
| Commit returns `pgx.ErrTxCommitRollback` or `pgx.ErrTxClosed` | No | Reused | That error |
| Commit returns no answer (context ended, connection lost) | Unknown | Closed | `ErrOutcomeUnknown` |
| Rollback cannot be sent because the context ended | No (the server rolls back what a closed connection left open) | Closed | The original error joined with a rollback failure |

After the reruns are used up, `errors.Is(err, data.ErrConflict)` holds and the message states the number of runs. Tests: `TestInTxCommitsWhenTheFunctionSucceeds`, `TestInTxRollsBackAndReturnsTheFunctionsOwnError`, `TestCancellationAndDeadlineHaveTheirOwnErrors`, `TestACallerWaitingForAConnectionNobodyWillReleaseIsRefusedAfterTheBound`, `TestACancelledWaitForAConnectionIsTheCallersOwnError`.

```mermaid
%% alt: A connection leaves the pool for one attempt and returns to it, except after a stale binding, a failed rollback or an unknown commit outcome, when it is closed.
stateDiagram-v2
  [*] --> Pooled
  Pooled --> Acquired: acquireConn
  Acquired --> Running: BeginTx and limits.apply
  Acquired --> Closed: limits.apply finds a binding (release)
  Running --> Checking: fn returned nil
  Running --> RolledBack: fn failed or panicked (rollback)
  Checking --> Committing: Check passed
  Checking --> RolledBack: Check refused (rollback)
  Committing --> Pooled: commit answered (release)
  Committing --> Closed: commit gave no answer (release)
  RolledBack --> Pooled: rollback sent (release)
  RolledBack --> Closed: rollback failed (release)
  Closed --> [*]
```

*Figure: a connection returns to the pool after every outcome except three, and in each of those it is closed.*

### Reruns

`InTx` calls `attempt` in a loop. After an error, `retryable` tests the SQLSTATE: `40001` (serialization failure) or `40P01` (deadlock). With `RerunUpTo` of zero the first such error returns `ErrConflict`. Otherwise `InTx` waits `wait.Backoff(attempt+1, retryBase, retryLimit)` with jitter and runs the function again in a new transaction. A function given `RerunUpTo` must hold no state outside its transaction and do nothing but queries through its handle; the data layer cannot check that.

### Isolation and read-only

`TxOptions.Isolation` is `ReadCommitted` (default), `RepeatableRead` or `Serializable`. At `Serializable` a function can read, decide and write without locks, and the database fails one of two conflicting transactions with `40001`. `TxOptions.ReadOnly` sets the access mode of the transaction, so the database refuses a write with `25006`, reported as `ErrReadOnly`.

### Longest duration

Every transaction sets its own `transaction_timeout`, for the transaction only, in its first statement (the same one that sets the other limits): the limit stored on the login, read when the pool opened, or `TxOptions.MaxDuration` when that is shorter. So the database ends a transaction that lasts longer, whatever it waits for, and `InTx` reports it as `ErrTransactionTimeout` (`25P04`). Nothing of it is committed. The limit runs from the statement that sets it, not from `BEGIN`, and does not cover the wait for a commit to become visible, so it bounds the work of a transaction and is no promise about when its changes are seen; the directory's door asks for it (see [Operator access](../access/index.md)). A transaction opened with no `MaxDuration` gets the login's limit, which the setup stores as `LongestTransaction` (60 s); a `MaxDuration` above `LongestTransaction` is refused (`ErrPastLongestTransaction`), and the running limit is turned off before the transaction's is set, because the database keeps a running limit when a shorter one is set inside a transaction. A session setting left on a pooled connection (raw SQL that set `transaction_timeout` to 0 for the session) does not carry: the transaction's own setting wins, and the same statement puts the session's value back to the login's limit, at no cost of its own (no round trip is added). What holds: product code cannot send a setting (the settings rule of the architecture tests refuses `set_config`, `SET` and `RESET` outside the named helpers), so every transaction of the product runs under the limit it set for itself; raw SQL on the login can still lift its own limit inside its own transaction, which no check of the server can stop; the guarantee of `settled_before` is against the product's own transactions.

### Abandoned statements

The handle counts the statements that are running (`busy`). When a function returns, or its caller gives up, while `busy` is above zero, `giveUp` seals the handle (`seal`), so no later statement starts, and takes the connection out of the pool (`abandon`). Nothing is sent on that connection: a commit or rollback would race the running statement inside the driver. The connection is closed when the last running statement ends, or after `AbandonGrace` (default `abandonGrace`, 30 s) whatever is running, and the server rolls back what the closed connection left open. A function that returns nil with a statement running returns `ErrStatementRunning` and commits nothing.

```mermaid
%% alt: A function that is given up on while a statement is running leaves its connection to the statement; the connection is closed at the statement's end or after the grace, and the server rolls back.
sequenceDiagram
  participant F as function
  participant A as attempt
  participant H as handle
  participant D as PostgreSQL
  F->>H: Query (busy 1)
  Note over F: caller gives up, fn returns
  A->>H: seal (busy above 0)
  A->>H: abandon, hijack the connection
  Note over A: no commit and no rollback is sent
  H->>D: close the connection, at the end of the statement or after AbandonGrace
  D->>D: roll back the open transaction
```

*Figure: an abandoned transaction is never committed, and its connection never returns to the pool.*

| Exit | Committed | Connection | Error |
|---|---|---|---|
| Function returns nil with a statement running | No | Abandoned, closed at the statement's end or after `AbandonGrace` | `ErrStatementRunning` |
| Function returns an error while a statement runs | No | Abandoned as above | The function's error |
| Rows never scanned or closed | No | Closed after `AbandonGrace` | `ErrStatementRunning` when the function returned nil, else the function's error |

Tests on the branch: `TestAStatementStillGoingWhenTheFunctionIsGivenUpOnIsNotRolledBackOnItsConnection`, `TestAFunctionThatReturnsWithAStatementGoingIsNotCommitted`, `TestAFunctionThatEndedEveryStatementCommits`, `TestTheConnectionOfARowNeverScannedIsClosedAfterTheGrace`.

## Data model

None. A transaction attempt writes no table of its own.

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| Statement exceeds the statement timeout | The server cancels it; the transaction fails when the function returns that error | `ErrStatementTimeout` | `TestStatementTimeoutEndsALongStatement` |
| Wait for a lock exceeds the lock timeout | The server cancels the wait | `ErrLockTimeout` | `TestLockTimeoutEndsAWaitForALock` |
| Transaction idle past its limit | The server ends the transaction | `ErrIdleInTransaction` | `TestIdleInTransactionTimeoutEndsAForgottenTransaction` |
| Caller cancels during the wait between reruns | The wait ends at once | `ErrCanceled` | `TestCancellingDuringTheWaitBetweenRetriesStopsAtOnce` |
| Function returns after the context ended | The context explains every later error | `ErrCanceled` or `ErrDeadline` | `TestCancellationAndDeadlineHaveTheirOwnErrors` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Rollback and close wait | 5 s | `rollbackLimit`, `kernel/data/tx.go` |
| Rerun back-off | 10 ms doubling to 500 ms, jittered | `retryBase`, `retryLimit` |
| Reruns | No cap; the caller passes any number; `DefaultRerun` (5) is a value callers may use | `TxOptions.RerunUpTo`, `DefaultRerun` |
| Wait for a connection | 5 s | `DefaultAcquireTimeout` |

## Trade-offs

**Close a connection of doubtful state instead of resetting it.** Rejected: send a reset statement on every release. A closed connection costs a new connection later, and only the three outcomes in the matrix close one. Cost: a failed rollback or an unknown commit shrinks the pool until a new connection is opened.

**Report an unknown commit as its own error.** Rejected: map it to a cancellation. A cancellation says nothing was applied, and an unknown commit may have been applied. Cost: the caller must read the data before it repeats the work.

## Verification

`kernel/data/tx_test.go` and `door_test.go` run each exit of the matrix against a real PostgreSQL, except the rollback that cannot be sent: no test forces `errRollback`. The pool limits are asserted by `TestPoolCarriesTheDefaultLimits` and `TestPoolCarriesTheLimitsItWasGiven`.

## Known limits

- `ErrOutcomeUnknown` does not say whether the commit applied. Only a read can tell.
- A function that is given up on while a statement of its own is still running is not handled on `main`; see [Abandoned statements](#abandoned-statements).
