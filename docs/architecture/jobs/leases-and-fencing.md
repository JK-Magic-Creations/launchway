---
title: "Leases and fencing: architecture"
level: architecture
status: exists
question: "Why does the effect of a job commit exactly once?"
---

# Leases and fencing: architecture

**Question.** Why does the effect of a job commit exactly once?

**Up:** [Job queue](index.md)  
**Down:** [Fairness](fairness.md) · [Failure, schedules and singletons](../../internals/jobs/failure-schedules-singletons.md) · [Jobs API](../../reference/jobs-api.md)

## Problem and scope

A worker that claimed a job can pause past its lease: a stalled process, a lost network, a long garbage collection. Another server then claims the job. The first worker still believes it holds the job and may write. The queue must make that write fail, and must not run a second effect.

This page covers jobs, schedules and singletons. A **Lease** is the time until which a claim holds. A **Fence** is the number that grows with every claim of the same work and that every write must present. Claiming is in [Claim path](../../internals/jobs/claim-path.md).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| LEASE-1 | Every write of a running job matches the fence of its claim and the state `running`. | `CompleteJob`, `FailJob`, `ParkJob`, `ReleaseJob`, `DeferJob`, `ExtendLease` and `ExpireJob` all have `WHERE fence = @fence AND state = 'running'`. | `TestAWorkerPausedPastItsLeaseCannotWrite` |
| LEASE-2 | A handler that passed `Fenced` cannot be overtaken while it writes. | `CheckFence` takes the job row `FOR KEY SHARE`; `ClaimJobs` and `ListExpiredLeases` take candidates `FOR UPDATE SKIP LOCKED`, which a key-share lock refuses. | `TestATakeoverOfASingletonWaitsForTheWriterUnderTheOldFence` |
| LEASE-3 | The fence of a claim is larger than the fence of every earlier claim of the same job. | `ClaimJobs` sets `fence = fence + 1` in the claiming statement. | `TestAWorkerPausedPastItsLeaseCannotWrite` (fences 1 and 2) |
| LEASE-4 | A job whose worker died runs again once, after its lease ends. | `ExpireJob` on the next visit; the next claim has a larger fence. | `TestAClaimedJobWhoseWorkerDiedIsRunAgainOnceAfterItsLeaseEnds` |
| LEASE-5 | A schedule is not fired again for `max(scheduleRunLimit, 3 × period)` while its run has not finished, and a later firing raises the fence, so the old run's `CheckSchedule` fails. | `FireSchedules` sets `running_until_at = now + greatest(run_limit_ms, period_ms * 3)` and skips a row another server holds; `scheduleRunLimit` is 1 minute. | `TestAScheduleIsNotFiredAgainWhileTheOldRunHoldsItsFence` |
| LEASE-6 | One server runs a singleton, and another takes over when its lease ends. | `AcquireSingleton` grows the fence unless the same holder still has an unexpired lease. | `TestOneServerRunsASingletonAndAnotherTakesOverWhenItsLeaseEnds` |
| LEASE-7 | A run of a singleton whose lease cannot be renewed is canceled before the lease ends. | `expire` cancels the run after `2 × Lease / 3` without a renewal. | `TestARunWhoseLeaseCannotBeRenewedIsCancelledBeforeTheLeaseEnds` |
| LEASE-8 | A job claimed just before its Organization is suspended, whose handler had not begun, is held back: it stays marked `running` with no handler and its lease lapses, because a suspended Organization is never written. It is handed back at the first `payOwed` of the server that holds it after the resume, one `Tick` later, without using up an attempt. If that server stopped meanwhile, the first visit after the resume expires the lapsed lease, which counts the attempt, and the job runs as its next attempt or is failed when none is left. A handler starts at most once per claim; across claims the start is at least once, as for every job. | `finish` returns `held` and `owe` keeps the claim; `payOwed` runs `ReleaseJob`; `ExpireJob` on the next visit. | `TestAJobClaimedJustBeforeSuspensionIsHandedBackWithItsAttemptAndRunsOnce`, `TestAClaimHeldBackBySuspensionKeepsItsAttemptWhenHandedBackAtResume`, `TestAClaimHeldBackByAServerThatStoppedDuringTheSuspensionIsExpiredAfterTheResume`, `TestSuspendingAnOrganizationWinsAgainstAContinuousStreamOfJobs` |

## Components

| Component | Path | Role |
|---|---|---|
| `kernel.jobs.fence`, `lease_expires_at`, `leased_by` | `kernel/jobs/queries` | The claim of a job. |
| `kernel.job_schedules.fence`, `kernel.job_singletons.fence`, `lease_expires_at`, `holder` | `kernel/jobs/claimqueries` | The claim of a schedule or a singleton. |
| `Lease` | `kernel/jobs/operate/run.go` | Handed to a handler: `Scope`, `Job`, `Name`, `Fence`, `Attempt`, and the methods `Fenced` and `Progress`. |
| Heartbeat task `jobs.heartbeat` | `kernel/jobs/operate/run.go` | One for each running job; extends the lease. |
| `CheckFence`, `CheckSchedule`, `CheckSingleton` | `kernel/jobs/queries` | Check the fence in the writing transaction. |
| Abandoned handle | `kernel/data/tx.go` | Seals a transaction function that was given up on. |

```mermaid
%% alt: Flowchart of dependencies. The operate package depends on the jobs package for its queries and on tenancy for the Organization transaction. Tenancy depends on the data layer, which owns the connection and the abandon rule. The jobs package has no dependency on operate.
flowchart LR
  OP["kernel/jobs/operate"] -->|"runs queries of"| JB["kernel/jobs"]
  OP -->|"opens the Organization transaction with"| TN["kernel/tenancy"]
  TN -->|"borrows and abandons connections from"| DT["kernel/data"]
  JB -->|"reads and writes rows through"| TN
```

*Figure: The fence logic lives in operate and the queries, and the abandon rule lives in the data layer under tenancy.*

## Mechanism

### Heartbeat and cancellation

Each running job has a heartbeat task. Every `max(Lease/3, 1 ms)` it takes the one shared beat slot and runs `ExtendLease` in a short transaction bound to the Organization. The slot is a channel of capacity one, so heartbeats cost the pool one connection however many jobs run. A beat that extends no row, or that meets `ErrGone`, cancels the run with the cause `ErrLeaseLost`. Any other error is retried at the next beat, because the lease is the judge: if it ends, the job is taken and the handler's transaction cannot complete. The heartbeat changes no key column, so it does not conflict with `CheckFence`.

### Takeover

```mermaid
%% alt: Sequence diagram. Server A claims a job with fence 1 and stalls. Server B visits after the lease ended, expires the job into scheduled, promotes and claims it with fence 2. When A resumes, its fence check finds no row and its transaction rolls back. B completes the job under fence 2.
sequenceDiagram
  participant A as Server A
  participant DB as PostgreSQL
  participant B as Server B
  A->>DB: "ClaimJobs: fence 1, lease to t + Lease"
  Note over A: "A stalls past its lease"
  B->>DB: "ListExpiredLeases SKIP LOCKED"
  B->>DB: "ExpireJob WHERE fence = 1: scheduled, back-off"
  B->>DB: "PromoteScheduled, ClaimJobs: fence 2"
  Note over A: "A resumes"
  A->>DB: "CheckFence fence = 1: no row"
  DB-->>A: "ErrLeaseLost, rollback"
  B->>DB: "CompleteJob WHERE fence = 2"
```

*Figure: A stalled worker cannot write after takeover, because the claim raised the fence and every write presents the old one.*

An expired lease counts as a failed attempt. `ExpireJob` sets the job `scheduled` after the back-off delay, or `failed` when `attempts >= max_attempts`; it keeps no error text, because the system, not the handler, ended the attempt. Suppose the handler of A is inside its transaction and holds the key-share lock of `CheckFence`. The expiry statement skips the row (LEASE-2). The job is taken only after A's transaction ends, and A's completion either committed under fence 1 or was never made.

`CheckFence` also requires `lease_expires_at > now()`. A worker whose lease ended fails its check, whether or not another server has claimed the job, and rolls back.

### Why completion checks the fence and not the time

`CompleteJob` is a delete with `WHERE fence = @fence AND state = 'running'`. It does not read `lease_expires_at`. A handler that passed `CheckFence` may therefore commit after its lease time has passed, and the commit is still correct. The key-share lock taken by `CheckFence` stays until the transaction ends, and `ClaimJobs` and `ListExpiredLeases` skip a locked row (LEASE-2). No other server can expire or claim the job while the writer holds the lock, so the fence it presented is still the newest when the delete runs. The time check in `CheckFence` only refuses a worker that starts to write after its lease has ended.

### A commit whose outcome is unknown

The connection can fail during `COMMIT`, so that neither the handler nor the data layer knows whether the database applied the transaction. The data layer returns an error that wraps the failure, marks the outcome unknown, and closes the connection instead of returning it to the pool (`release` in `kernel/data/tx.go`). The queue then records a failed run with `FailJob` by fence, in a transaction of its own. Two outcomes are possible, and both are correct. If the commit landed, the job row was deleted in it, so the statement finds no row under that fence, changes nothing, and the observer is told `record failure` with the outcome `LeaseLost`. If the commit did not land, the job is still `running`, the failure is recorded, and the job runs again after its back-off. A repeated run commits once, because the first run left nothing.

### How long a takeover can wait

A handler that is given up on, because its timeout passed, may leave a statement running on its connection. The connection stays hijacked, with its key-share lock, until the statement ends or `abandonGrace` (30 s) passes. A takeover therefore waits for the handler's timeout plus at most `abandonGrace`: 20 s (`MaxTxTimeout`) plus 30 s for a handler in a transaction. This is derived from the constants. The grace is asserted by `TestTheConnectionOfARowNeverScannedIsClosedAfterTheGrace`, and no test asserts the sum. Expiry and claim skip the row meanwhile and take it on a later visit.

### Handlers that run long

A handler registered with `Register` runs in the Organization's transaction and is limited to `MaxTxTimeout` (20 s), because the pool ends a transaction idle longer than `TxLimit` (30 s). It calls `CheckFence`, then the handler, then `CompleteJob`.

A handler registered with `RegisterLong` runs with no transaction, for up to `MaxLongTimeout` (1 hour). It returns a `Record`, which the server runs in a short transaction of at most `RecordTimeout` (10 s), after checking the fence again, in the transaction that deletes the job. An error or a panic is a failed attempt and nothing is written.

### An abandoned handler

A handler may ignore its context and keep a statement running after its attempt ended. The data layer handles the connection so that the later work cannot write.

```mermaid
%% alt: Sequence diagram. The run times out and the transaction function is given up on while a statement is still running. The data layer seals the handle so later statements are refused, takes the connection out of the pool, and returns ErrStatementRunning without committing. The connection is closed when the last statement ends or after the grace period, and the database rolls back.
sequenceDiagram
  participant H as Handler
  participant D as Data layer
  participant C as Connection
  participant S as PostgreSQL
  H->>C: "statement 1 (blocks)"
  D->>D: "giveUp: seal the handle"
  H-xC: "statement 2 refused"
  D->>C: "abandon: Hijack from the pool"
  D-->>H: "ErrStatementRunning, no commit"
  C->>S: "statement 1 ends or abandonGrace passes: close"
  S->>S: "roll back the transaction"
```

*Figure: A transaction function that is given up on while a statement runs commits nothing, and its connection leaves the pool.*

When the attempt ends while a statement is busy, `giveUp` seals the handle so later statements fail, and `abandon` takes the connection out of the pool with `Hijack`. The function that returns with a statement running gets `ErrStatementRunning` and commits nothing. The connection is closed when the last statement ends or by the task `data.abandoned-connection` after `abandonGrace` (30 s, `Config.AbandonGrace`), and the server rolls the transaction back. A connection that raised `ErrStaleBinding` or a rollback failure is closed and not reused, like one whose commit outcome is unknown. The tests are `TestARunEndedInTheMiddleOfAStatementDoesNotUseItsConnectionTwiceOrCommit` (jobs), and `TestAFunctionThatReturnsWithAStatementGoingIsNotCommitted` and `TestTheConnectionOfARowNeverScannedIsClosedAfterTheGrace` (data).

The queue also counts abandoned runs. A run that ignored its cancellation counts as leaked until its goroutine ends. When `MaxLeaked` (3) runs of one kind are leaked, the kind's next jobs are parked with a message. The test is `TestAKindWhoseHandlersIgnoreCancellationIsParkedAfterAFewLeakedRunsWithAMessage`.

### Singletons and schedules

A singleton is work that one server in the cell runs at a time, with a lease row in `kernel.job_singletons`. A server takes the row `FOR UPDATE` with `LockSingleton`, which waits for any writer holding `FOR KEY SHARE` under the old fence, and then `AcquireSingleton` grows the fence unless the same holder still has an unexpired lease. A run is canceled when renewals have failed for `2 × Lease / 3` (LEASE-7) and when it shows no `Lease.Progress` for `Hang` (5 minutes by default). A job's handler is not canceled at two thirds: its heartbeat retries each beat and the lease is the judge.

A schedule has a fence in `kernel.job_schedules`. `FireSchedules` advances `next_at` and raises the fence in one update that skips a row another server holds, and the run calls `Fenced` through `CheckSchedule`. The renewal, the schedule clock and the hang rule are in [Failure, schedules and singletons](../../internals/jobs/failure-schedules-singletons.md).

### At least once, effect exactly once

A handler may start more than once: after a crash, an error, a lost lease or a release. Its writes commit once, in the same transaction that deletes the job (JOB-2), because every attempt that does not commit leaves nothing and every attempt after takeover presents a newer fence.

The limit is the boundary of the database. A handler that calls another service, writes a file or sends a message before its transaction commits repeats that effect when the job runs again. The job id is stable across attempts and is the idempotency key to give to the other side. `Lease.Attempt` says which try this is. `Fenced` does not prevent a repeated outside effect: the lease can end between the check and the effect.

## Data model

The fence and the lease are three columns on three tables.

| Table | Fence | Lease end | Holder |
|---|---|---|---|
| `kernel.jobs` | `fence` | `lease_expires_at` | `leased_by` |
| `kernel.job_schedules` | `fence` | `running_until_at` | `fired_by` |
| `kernel.job_singletons` | `fence` | `lease_expires_at` | `holder` |

## Failure modes

| Failure | Error | Result | Bound | Test |
|---|---|---|---|---|
| Worker stalls past its lease and resumes | `ErrLeaseLost` | Its `CheckFence` or completion finds no row; the transaction rolls back. | `DefaultLease` 30 s | `TestAWorkerPausedPastItsLeaseCannotWrite` |
| Handler holds the key-share lock while its lease ends | None | Expiry and claim skip the row until the transaction ends. | The handler's timeout plus at most `abandonGrace` | `TestATakeoverOfASingletonWaitsForTheWriterUnderTheOldFence` |
| Heartbeat cannot reach the database | `heartbeat_error` observer round | The beat is retried each `Lease/3`; the lease ends if the outage outlasts it. | `DefaultLease` | None |
| Singleton cannot renew | `ErrLeaseLost` | The run is canceled at `2 × Lease / 3`. | `2 × Lease / 3` | `TestARunWhoseLeaseCannotBeRenewedIsCancelledBeforeTheLeaseEnds` |
| Singleton hangs | `ErrHung` through the observer | The run is canceled and not renewed. | `Hang`, 5 minutes | `TestASingletonThatShowsNoProgressIsCancelledAndNotRenewedAndAnotherServerTakesOver` |
| Handler ignores cancellation | `ErrStatementRunning` | The connection is abandoned; the kind is parked at `MaxLeaked`. | `abandonGrace` 30 s; 3 leaked runs | `TestAKindWhoseHandlersIgnoreCancellationIsParkedAfterAFewLeakedRunsWithAMessage` |
| Commit outcome unknown | Wrapped commit error | The connection is closed; the failure is recorded by fence. | None | None |

## Limits

The values are `DefaultLease`, `DefaultHang`, `MaxTxTimeout`, `MaxLongTimeout`, `RecordTimeout` and `abandonGrace`. The table with the value of each is in [Failure, schedules and singletons](../../internals/jobs/failure-schedules-singletons.md#constants). The heartbeat is `Lease / 3` and the singleton cancellation is `2 × Lease / 3`. The longest a takeover waits behind a writer is derived in "How long a takeover can wait".

## Trade-offs

| Decision | Rejected | Cost accepted |
|---|---|---|
| Check the fence in the writing transaction, with a key-share lock. | A lease time alone, because a paused worker does not see time pass. | One lock for the length of the handler's transaction, which delays expiry of that job and no other. |
| `CompleteJob` checks the fence and not the time. | A time check at completion, which would race with the lock. | A handler may commit after its lease time, with the lock held. |
| A long form with a separate record transaction. | Slow work inside the transaction. | One more short transaction for the record, and the record does not see the handler's reads. |

## Verification

The tests of the invariants are in the table above. `TestAWorkerPausedPastItsLeaseCannotWrite` shows fences 1 and 2, a stale `Fenced` returning `ErrLeaseLost`, a `runOnce` outcome of `lease_lost`, and one note and one run. `TestARunWhoseLeaseCannotBeRenewedIsCancelledBeforeTheLeaseEnds` shows no cancellation at 10 s of a 30 s lease and a cancellation at 21 s, past the 20 s two-thirds mark. `TestEightWorkersRunTenThousandJobsEachExactlyOnce` runs 10,000 jobs on eight workers, each exactly once.

## Known limits

- A job's handler is canceled by a failed extension, not at two thirds of its lease. A handler that never checks its context runs to its timeout.
- Effects outside the database are not made exactly once by the queue.
- A stalled worker's attempt is counted against `max_attempts` when its lease expires.
