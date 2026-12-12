# Job queue: architecture

<Status s="review" />

This page describes how the job queue is built: its components, the main flows, the state model, the invariants and where each is enforced, failure behavior, scale characteristics, and the design decisions behind them. The concept is in [Concepts](../concepts/job-queue.md); schemas, statements and constants are in [Internals](../internals/job-queue.md). All statements here were checked against the `jobs` branch. Tests named below are Go tests in `kernel/jobs/operate` that run against PostgreSQL.

## Components

| Component | Responsibility |
|---|---|
| `kernel/jobs` | The surface a module imports: `Register`, `RegisterLong`, `EveryOrganization`, `EveryOrganizationAt`, `Enqueue`, `EnqueueMany`, `Cancel`, `Retry`, `Stats`, `Stuck`, `Subscribe`, `Unsubscribe`, and the `Lease`. |
| `kernel/jobs/operate` | The operator side: the `Registry`, the `Queue` (`NewQueue`, `Start`, `Stop`), schedules (`Every`) and singletons (`Singleton`) of the whole installation, `SweepDeletions`, and the installation-wide counts (`OperatorView`). The rule `jobs-operate` refuses any import of it from module code. |
| `kernel/jobs/internal/jobsdb` | Generated queries that run inside an Organization-bound transaction and name `org_id` in every statement on the jobs table. |
| `kernel/jobs/internal/claimdb` | Generated queries that run bound to no Organization. They read and write only the global tables (the round, wakes, servers, schedules, singletons), never the jobs table. |
| Tables in schema `kernel` | `jobs` (walled), and global `job_orgs`, `job_wakes`, `job_servers`, `job_counts`, `job_count_changes`, `job_schedules`, `job_singletons`. |
| Server tasks | `Start` runs `Config.Concurrency` tasks named `jobs.worker`, up to eight `jobs.fold` tasks (two always, the rest while a backlog remains) and one `jobs.watch` task for schedules, singletons and server liveness. |

The queue relies on [multi-tenancy](tenancy.md) for the wall and for Organization state, and on the [data layer](data-layer.md) for pools, transactions and migrations.

## Flow: enqueue, claim, run, complete

```mermaid
%% alt: Sequence diagram. A request inserts a job and a wake row and commits. A worker finds the Organization in the round, takes its row of the round with skip-locked, expires old leases, promotes due jobs, claims a job under a lease and fence, and commits. It then runs the handler in an Organization transaction after checking the fence, deletes the job in the same commit, and a heartbeat extends the lease while it runs.
sequenceDiagram
  participant R as Request code
  participant DB as PostgreSQL
  participant W as Worker
  participant H as Handler
  R->>DB: "InsertJob + InsertWake (caller's transaction)"
  R->>DB: COMMIT
  W->>DB: "peek: HasDue, ListWoken, NextOrganizations (read only)"
  W->>DB: "per Organization: TakeWakes, ApplyWake, DeleteWakes"
  W->>DB: "visit (Organization transaction): LockOrganization SKIP LOCKED"
  W->>DB: "expire leases, promote due jobs, CountRunning"
  W->>DB: "ClaimJobs: state=running, fence+1, lease"
  W->>DB: "settle the row of the round and COMMIT"
  W->>DB: "run transaction: CheckFence (FOR KEY SHARE)"
  W->>H: "handler(ctx, tx, lease, payload)"
  loop "every Lease/3"
    W->>DB: "ExtendLease WHERE fence matches"
  end
  H-->>W: nil
  W->>DB: "CompleteJob (delete), wake if at limit, then COMMIT"
```

*Figure: The path of one job. The request side only inserts rows. The claim and the run are separate transactions of the job's Organization.*

Key properties of the flow:

- **Enqueue** (`Queue.Enqueue`) runs in the caller's transaction. It inserts the job (`InsertJob`) and adds a row to `kernel.job_wakes` (`InsertWake`). It updates no row that the claim path reads. Job ids are version 7 UUIDs. With a deduplication key, a conflicting waiting job of the same kind makes `InsertJob` return no row and `FindPending` returns the holder's id.
- **The round.** A worker reads the table `kernel.job_orgs`, which has one row only for Organizations that have work, to decide whose turn it is. `takeTurns` does one read-only transaction (`HasDue`, `ListWoken`, `NextOrganizations`), and only writes when an Organization's waiting time is over (`PromoteDueOrganizations`).
- **The visit** (`claimIn`) first takes the Organization's row of the round with `FOR UPDATE SKIP LOCKED`. If another transaction holds it, the visit returns nothing and the Organization is left for the next pass. Only then does it read the Organization's limit, expire leases, promote scheduled jobs, count running jobs and claim up to `min(want, room, 32)` jobs.
- **The run** is a second transaction bound to the Organization. It checks the fence first. On success the handler's writes and the deletion of the job commit together.
- **The heartbeat** extends the lease every third of `Config.Lease` (default 30 s) with a statement that only matches the current fence.

## Flow: lease expiry and takeover

```mermaid
%% alt: Sequence diagram. Server A claims a job with fence 1 and stops responding. Server B visits the Organization after the lease ended, expires the job into scheduled with a back-off, later claims it with fence 2. When server A resumes, its fence check fails and its transaction rolls back.
sequenceDiagram
  participant A as Server A
  participant DB as PostgreSQL
  participant B as Server B
  A->>DB: "ClaimJobs (fence 1, lease to t+30s)"
  Note over A: "A pauses or loses the network"
  B->>DB: "visit: ListExpiredLeases (lease_expires_at <= now)"
  B->>DB: "ExpireJob WHERE fence=1: scheduled, run_at=now+back-off"
  B->>DB: "later: PromoteScheduled, ClaimJobs (fence 2)"
  Note over A: "A resumes"
  A->>DB: "CheckFence(fence 1) finds no row"
  DB-->>A: "ErrLeaseLost: transaction rolls back"
  B->>DB: "CompleteJob WHERE fence=2 (delete)"
```

*Figure: A paused worker cannot write after its lease has been taken over, because every write it could make is conditional on its fence.*

An expired lease counts as a failed attempt: `ExpireJob` moves the job to `scheduled` with a delay from the back-off, or to `failed` when `attempts >= max_attempts`, with `last_error` set to `the lease ended before the job finished`. The test `TestAClaimedJobWhoseWorkerDiedIsRunAgainOnceAfterItsLeaseEnds` covers the takeover and `TestAWorkerPausedPastItsLeaseCannotWrite` the paused worker. Singletons (`Singleton`) use the same idea with a lease row in `kernel.job_singletons`; a takeover first takes the row `FOR UPDATE`, which waits for any writer holding `FOR KEY SHARE` under the old fence, so two holders never write at the same time (`TestATakeoverOfASingletonWaitsForTheWriterUnderTheOldFence`). A run that cannot renew its lease for two thirds of its length cancels itself before the lease ends (`TestARunWhoseLeaseCannotBeRenewedIsCancelledBeforeTheLeaseEnds`).

## State model

```mermaid
%% alt: State diagram of a job. Scheduled becomes pending when its time comes. Pending becomes running when claimed. Running is deleted on success, becomes scheduled again after a failed attempt or an expired lease, failed after the last attempt, parked when the kind or payload version is not known, or pending again when released. Failed and parked return to pending by Retry. Scheduled and pending can be cancelled.
stateDiagram-v2
  [*] --> scheduled: "Enqueue with later run time"
  [*] --> pending: "Enqueue, due now"
  scheduled --> pending: "PromoteScheduled"
  pending --> running: "ClaimJobs"
  running --> [*]: "CompleteJob (deleted)"
  running --> scheduled: "FailJob or ExpireJob with back-off, DeferJob"
  running --> failed: "no attempts left"
  running --> parked: "ParkJob"
  running --> pending: "ReleaseJob (attempt not counted)"
  failed --> pending: "Retry"
  parked --> pending: "Retry"
  scheduled --> [*]: "Cancel"
  pending --> [*]: "Cancel"
```

*Figure: The five stored states of `kernel.jobs.state`. A finished job is deleted, so the table holds only work still to do and work that needs a person.*

`jobs_state_check` restricts the column to `scheduled`, `pending`, `running`, `failed` and `parked`. `Cancel` removes only jobs that have not started (`CancelJob`, states `scheduled` and `pending`). `Retry` puts a `failed` or `parked` job back with `attempts = 0`.

## Invariants and where each is enforced

| Invariant | Enforced in | Mechanism |
|---|---|---|
| A job exists if and only if the enqueuing transaction committed | Code | `Enqueue` takes the caller's `tenancy.Tx`; it opens none. Test: `TestEnqueueRollsBackWithTheCallersTransaction`. |
| Only the current claimant can finish, fail, park, release or extend a job | Database statements | Each of `CompleteJob`, `FailJob`, `ParkJob`, `ReleaseJob`, `DeferJob`, `ExtendLease` and `ExpireJob` has `WHERE ... fence = @fence AND state = 'running'`. A stale caller changes no row and gets `ErrLeaseLost`. |
| A worker that checked its fence cannot be overtaken while it writes | Database lock | `CheckFence` takes `FOR KEY SHARE` on the job row; `ClaimJobs` takes `FOR UPDATE` on candidates (skipping held rows). The heartbeat changes no key column, so it does not conflict. |
| A running job always has a lease end | Database | `jobs_lease_check`: `state <> 'running' OR lease_expires_at IS NOT NULL`. |
| A payload is at most 64 KiB, an error text at most 2,000 characters, a parked reason at most 500 | Database and code | `CHECK` constraints on `payload`, `last_error`, `park_reason`, plus `ErrPayloadTooLarge` in code. |
| An Organization never runs more jobs than its limit | Code | `claimIn` counts running jobs (`CountRunning`, capped at the limit) and claims at most the room. The limit is `tenancy.LimitRunningJobs`, default 20. Test: `TestAnOrganizationNeverRunsMoreJobsThanItsLimit`. |
| One Organization cannot read or change another's jobs | Database | The jobs table is registered with the wall (`SELECT kernel.wall('kernel.jobs')`); see [multi-tenancy](tenancy.md). |
| A bound transaction writes only its own Organization's row of the global tables | Database | Triggers `job_orgs_bound` (on `job_orgs`), `job_wakes_bound`, `job_counts_bound` and `job_count_changes_bound`, which all run the function `kernel.job_orgs_bound()`, raise `insufficient_privilege` otherwise. Test: `TestEveryStatementThatWritesTheRoundRefusesAnotherOrganizationsRowInABoundTransaction`. |
| Modules cannot start the queue, register work for the whole installation or read across Organizations | Gates | The import rule `jobs-operate` in `quality/rules.json` (kind `kernelimport`) refuses imports of `kernel/jobs/operate` outside the jobs packages and the wiring. See [quality gates](quality-gates.md). |
| The jobs cannot starve the program's own requests of connections | Code, at start | `NewQueue` refuses `Concurrency + 1 > Pool / 2`, and a transaction kind whose `Timeout` is not shorter than `TxLimit`. |
| Counts never go below zero | Database | `job_counts_counts_check`. Test: `TestTheCountsEqualAFullCountAfterTenThousandMixedOperationsUnderEightWorkers`. |

## Failure modes

| Failure | What happens |
|---|---|
| Handler returns an error | The transaction rolls back. `FailJob` (in a new transaction) records the error (cut to 2,000 characters) and sets the job `scheduled` with a back-off delay, or `failed` after the last attempt. |
| Handler panics | The panic is caught (`kernel/spawn`), counted as a failed attempt and rolled back like any error. Test: `TestAHandlerThatPanicsFailsTheAttemptAndLeavesNoEffect`. |
| Worker process dies or stalls | The lease ends; the next visit of the Organization expires the job into a retry. The new claim has a larger fence. |
| Handler ignores its context | The run is abandoned when its time ends. The goroutine is counted; at `Config.MaxLeaked` (3) runs of one kind still going, the kind's jobs are parked with a message for the operator. |
| Kind or payload version unknown on the claiming server | The job goes back for `Config.Hold` (default 30 s) with `releases` counted, since another server in a rolling deploy may know it. After `MaxHandBacks` (20) it is parked with the reason. Test: `TestAJobOfAnUnknownKindOrVersionIsHandedBackForAnotherServerAndParkedWithAReasonWhenNoneCanRunIt`. |
| Organization suspended | Its jobs are not claimed; the visit holds it out of the round for `Config.Hold`. A job claimed just before suspension is handed back without counting the attempt. |
| Organization being deleted | Its jobs are not claimed. The schedule `tenancy.sweep` (`SweepDeletions`) deletes its rows, jobs included, a bounded number of batches (20) at a time. |
| Handler idle in its transaction beyond the pool limit | The attempt fails with a message that names `RegisterLong`, and the job waits the longest back-off (`Retry.Limit`). |
| A request holds a transaction open | The claim path is unaffected; see the decisions below. Test: `TestRequestsHoldingTransactionsOpenDoNotSlowAnotherOrganizationsJobs`. |
| A poison job | It fails its attempts and stops at `failed`; other jobs are claimed in their own order. Test: `TestAPoisonJobDoesNotBlockTheJobsBesideItAndItsErrorIsBounded`. |
| A server stops cleanly | `Stop` stops claiming, lets running handlers finish until its context ends, then cancels the rest; interrupted jobs are released without counting the attempt, and singletons are released. |

## Scale characteristics

The tests below assert these properties; they run against PostgreSQL in the repository's test gate.

| Property | Test | Asserted |
|---|---|---|
| Fairness | `TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs` | With one Organization holding 100,000 jobs and 99 holding 10 each, the small ones finish within 5,000 claims and the large one runs at most 20 jobs in that time. |
| Index-only claim path | `TestTheClaimPathUsesOnlyIndexesWithAMillionQueuedJobs` | With 1,000,000 queued jobs in 10,000 Organizations (100 each), no claim-path statement scans a table from beginning to end and none reads more than 200 rows it discards; 8 workers claim at least 50 per second. |
| More servers are not slower | `TestSmallOrganizationsFinishAsFastOnManyServersWhileOneHoldsAHundredThousandJobs` | One 100,000-job Organization and 999 Organizations of 10 jobs, 32 workers spread over 1, 2, 4 and 8 servers: the small ones finish within 1.5 times one server's time plus 200 ms, and at most 15 percent of visits find nothing. |
| One busy Organization | `TestOneBusyOrganizationIsServedAtTwoThousandJobsASecondByThirtyTwoWorkers` | 20,000 jobs of one Organization through 32 workers at 2,000 jobs per second or more. |
| Limit of one | `TestAnOrganizationWithALimitOfOneRunsOneJobAfterAnotherAtTheHandlersPace` | At least 200 jobs per second with a 3 ms handler. |
| A turn costs the same over time | `TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen` | After 50,000 turns with a repeatable-read transaction held open, 1,000 turns take at most three times as long as at the start plus 50 ms. |
| Requests do not slow jobs | `TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak` | Four request transactions of a busy Organization open at every moment; its jobs run at close to their unobstructed rate. |
| Counts are exact | `TestTheCountsEqualAFullCountAfterTenThousandMixedOperationsUnderEightWorkers` | After 10,000 mixed operations under eight workers the folded counts equal a full count. |
| Randomized survival | `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` | Random requests, killed servers and folds, suspension and resume: every committed job ran once and the counts are exact. |

An idle installation costs one read-only probe (`HasWork`): an Organization with no job has no row in `job_orgs`, and an Organization that never subscribed to a schedule costs nothing.

## Security considerations

- **Isolation.** The jobs table is walled; handlers run in `tenancy.InOrg` transactions bound to the job's Organization. Every call that takes a scope compares it with the transaction's Organization and returns `ErrWrongOrganization` on a mismatch.
- **Global tables.** The tables the claim path reads without an Organization carry no payload and no names. A trigger stops a bound transaction from writing another Organization's row.
- **Privilege.** Work that is bound to no Organization (`admin.Global`, `admin.ReadGlobal`) is limited by the `global-work` rule to a few kernel parts, including this one.
- **Payloads** are JSON of at most 64 KiB and carry a version. A job whose version the server does not read is parked, not run.
- **Time** comes from the database clock, unless a test supplies a clock (`Config.StateClock`), so a server with a wrong clock cannot move a job or hold a lease longer.

## Design decisions

### Enqueue only inserts

*Decision.* A request inserts the job and one wake row. It never updates a row of the round.
*Alternatives.* Update the Organization's row of the round at enqueue. That makes every open request transaction a lock holder on a row the claim path needs.
*Why.* The claim path must never wait for a lock that a request holds. The test `TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak` holds four request transactions open and asserts the rate does not drop.

### The claim skips, never waits

*Decision.* Every lock on the claim path is `FOR UPDATE SKIP LOCKED` or a skip-locked upsert. A skipped row is revisited within a bound: the next pass, a wake row, or the Organization's own `due_at`.
*Alternatives.* Blocking locks, which are simpler but let one slow transaction stall workers shared by all Organizations.
*Why.* Workers are shared by every Organization. A lost signal delays an Organization and never loses it, because wakes are also found by an indexed scan.

### A turn writes nothing

*Decision.* The round is walked by Organization id order from where a server stopped. The row of `job_orgs` changes only when an Organization's state changes.
*Alternatives.* Increment a counter on each turn.
*Why.* A long transaction held open elsewhere would keep a pile of dead row versions in front of the scan, so the cost of a turn would grow. `TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen` guards it.

### Counts by insert-only change rows

*Decision.* Statement-level triggers on `kernel.jobs` add a row to `kernel.job_count_changes`; fold tasks add them into `kernel.job_counts` under a skip-locked lock.
*Alternatives.* Update one counts row from each trigger.
*Why.* Adding a row waits for no lock, so many workers of one busy Organization do not take turns on one row.

### A fence on every claim

*Decision.* Each claim increments `fence`, and every write is conditional on it. `CheckFence` also locks the row against a new claim until the transaction ends.
*Alternatives.* Rely on the lease time alone.
*Why.* A lease is a time. A worker paused past it still believes it holds the job. Only a check made in the same transaction as the write can stop it.

### Slow work leaves the transaction

*Decision.* `Register` handlers run inside a transaction and are limited to `MaxTxTimeout` (20 s, default 15 s). `RegisterLong` handlers get no transaction, run up to an hour, and return a `Record` that a short transaction (`RecordTimeout`, 10 s) applies together with the job's deletion.
*Alternatives.* Long transactions.
*Why.* The pool ends transactions idle beyond `TxLimit` (30 s by default), so a handler that waits inside one would be killed on every attempt.

### The database decides time

*Decision.* Run times, leases and schedules use the database clock.
*Why.* Servers whose clocks disagree still agree on who holds a lease.

### The round is shared by server

*Decision.* Each live server takes the Organizations whose id, by its last hex digit, equals its place among live servers modulo the number of servers. A server with an empty share reads the whole round. A server not heard of for three times `PeerEvery` is dropped.
*Alternatives.* Every server visits every ready Organization.
*Why.* Servers then rarely hold the same Organization. The test above for multiple servers asserts that at most 15 percent of visits find nothing.

## Related

[Concepts](../concepts/job-queue.md), [Internals](../internals/job-queue.md), [jobs reference](../reference/jobs.md), [glossary](../glossary.md).
