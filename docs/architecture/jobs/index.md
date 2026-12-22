---
title: "Job queue"
level: architecture
status: exists
question: "How is background work stored, claimed and run?"
---

# Job queue

**Question.** How is background work stored, claimed and run?

**Up:** [Job queue](../../concepts/job-queue.md)  
**Down:** [Leases and fencing](leases-and-fencing.md) · [Fairness](fairness.md) · [Claim path](../../internals/jobs/claim-path.md) · [Jobs API](../../reference/jobs-api.md)

## Problem and scope

A module needs work done later, on a schedule or again after a failure. The work must survive a restart, must not take effect twice, and must not let one Organization delay the others. Workers are shared by all Organizations of a cell, so the queue is a shared resource inside a system whose data is walled by Organization.

The scope is `kernel/jobs` (the module surface) and `kernel/jobs/operate` (the operator surface: queue, server, schedules, singletons, counts). Leases and fencing are in [Leases and fencing](leases-and-fencing.md). The Round, parts and saturation are in [Fairness](fairness.md). The statements are in the [internals pages](../../internals/jobs/claim-path.md).

Three terms are used exactly. A **Round** is the table `kernel.job_orgs`: one row for each Organization that has work. A **Wake** is an inserted row in `kernel.job_wakes` that says an Organization changed. A **Fold** adds the rows of `kernel.job_count_changes` into `kernel.job_counts`.

## Invariants

Each invariant is a property a test can fail. The Enforced-by column names the mechanism, and the Test column names a test in `kernel/jobs/operate` that fails when the property does not hold.

| Id | Property | Enforced by | Test |
|---|---|---|---|
| JOB-1 | A job exists if and only if the transaction that enqueued it committed. | `Queue.Enqueue` takes the caller's transaction and opens none. | `TestEnqueueRollsBackWithTheCallersTransaction` |
| JOB-2 | The effect of a committed job happens exactly once. | The handler's writes and `CompleteJob` commit in one transaction. A start that does not commit leaves no write. The argument is in [Leases and fencing](leases-and-fencing.md#why-completion-checks-the-fence-and-not-the-time). | `TestAJobRunsOnceAndLeavesItsEffectAndNothingElse`, `TestEightWorkersRunTenThousandJobsEachExactlyOnce` |
| JOB-3 | A stale holder's completion is rejected. | Every write of a running job has `fence = @fence AND state = 'running'`; `CheckFence` locks the row `FOR KEY SHARE`. | `TestAWorkerPausedPastItsLeaseCannotWrite` |
| JOB-4 | An Organization's limit is exact. | `CountRunning` and `ClaimJobs` run in the transaction that holds the Organization's row of the Round. | `TestAnOrganizationNeverRunsMoreJobsThanItsLimit` |
| JOB-5 | An enqueue only inserts. Cancel and retry lock only the job row they change, which the claim skips. | `InsertJob` and `InsertWake` add rows and lock none that the claim path reads. | `TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak` |
| JOB-6 | The claim, wake, fold, expiry and schedule-firing paths never wait on a lock. The one blocking lock is `LockSingleton`, which waits for the old holder's writer during a takeover. | Every lock on those paths is `SKIP LOCKED`. | `TestRequestsHoldingTransactionsOpenDoNotSlowAnotherOrganizationsJobs` asserts a bound on trips, not the absence of waits; the `SKIP LOCKED` form of each statement is held by review. |
| JOB-7 | Every wait is bounded. | The bounds in [Limits](#limits) and in the [revisit table](fairness.md#revisit-bounds). | `TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps`, `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` |
| JOB-8 | The counts are exact. | Statement triggers add change rows; a Fold adds them in one repeatable-read transaction. | `TestTheCountsEqualAFullCountAfterTenThousandMixedOperationsUnderEightWorkers` |
| JOB-9 | A bound transaction writes only its own Organization's row of the global tables. | Four triggers, `job_orgs_bound`, `job_wakes_bound`, `job_counts_bound` and `job_count_changes_bound`, share the function `kernel.job_orgs_bound()`. | `TestEveryStatementThatWritesTheRoundRefusesAnotherOrganizationsRowInABoundTransaction` |
| JOB-10 | One Organization cannot read or change another's jobs. | `kernel.jobs` is registered with `kernel.wall`. | `TestTheWallSuitePassesTheJobTable` |
| JOB-11 | No committed job is lost under random requests, killed servers, folds and suspension. | JOB-1 to JOB-8 together. | `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` |
| JOB-12 | A small Organization is served while a large one holds a backlog. | The visit claims one job when others wait. | `TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs` |

Two further properties are held at the start of a server. `NewQueue` refuses a `Concurrency` that does not satisfy `Concurrency + 1 <= Pool / 2`, so jobs cannot take the connections the program's requests need (`TestAServerWhoseWorkersCouldFillThePoolIsRefused`). It also refuses a kind that runs in a transaction with a `Timeout` that is not shorter than `TxLimit` (`TestAKindInATransactionIsRefusedATimeoutThePoolCouldNotHold`).

## Components

| Component | Home | Responsibility |
|---|---|---|
| Module surface | `kernel/jobs` | Registers handlers, enqueues, cancels, retries, subscribes. Re-exports the types of the operator package. |
| Registry | `operate.Registry` | Kinds, payload versions, schedules of the cell, singletons. Sealed by `NewQueue`. |
| Queue | `operate.Queue` | Enqueue, cancel, retry, stats, the operator view, folds. |
| Server | `operate.Running` | Workers, heartbeats, wake tasks, fold tasks, schedule and singleton tasks. |
| Claim path | `claim.go` | Takes turns over the Round and claims jobs in an Organization's transaction. |
| Wakes | `wakes.go` | Finds and applies wakes. |
| Counts | `counts.go` | Folds change rows into counts. |
| Peers | `peers.go` | Registers the server, learns the live servers, marks saturation. |
| Queries | `kernel/jobs/queries`, `kernel/jobs/claimqueries` | Two generated query sets: `jobsdb` is bound to an Organization, `claimdb` is global and never reads `kernel.jobs`. |

```mermaid
%% alt: Flowchart of the dependencies of the job queue. The module surface kernel/jobs re-exports types of operate. Operate runs its statements through tenancy, which borrows connections from the data layer. Global statements go through the admin entry points of tenancy.
flowchart LR
  MOD["Module code"] -->|"enqueues and registers through"| JOB["kernel/jobs"]
  JOB -->|"re-exports types of"| OP["kernel/jobs/operate"]
  OP -->|"runs Organization statements through"| TN["kernel/tenancy"]
  OP -->|"runs global statements through"| AD["admin.Global, admin.ReadGlobal and admin.Housekeep"]
  TN -->|"borrows connections from"| DT["kernel/data"]
  AD -->|"borrows connections from"| DT
```

*Figure: Module code reaches the queue only through `kernel/jobs`, and every statement of the operator reaches the database through tenancy or the three global entry points.*

The import rule `jobs-operate` limits `kernel/jobs/operate` to `kernel/jobs` and itself. The rules `tenancy-admin` and `global-work` limit the global transactions (`admin.Global`, `admin.ReadGlobal`, `admin.Housekeep`) to a few kernel parts, including `kernel/jobs/operate`. Only registering the schedules and singletons is recorded in the installation's trail; the heartbeats, the turns of the round, firing and finishing a schedule, holding and releasing a singleton and the sweep's listing of the Organizations being deleted run through `admin.Housekeep` and record nothing (`TestTheServersBookkeepingLeavesNoEntryInTheTrail`). A job's handler runs with the system as the actor, by way of the job: its kind is the operation and its id the request (`TestAJobsEntryIsTheSystemsByWayOfTheJob`).

## Mechanism

### Job lifecycle

```mermaid
%% alt: State diagram of a job. A job starts scheduled or pending, becomes running when claimed, and is deleted on success. A failed attempt makes it scheduled again or failed. A job of an unknown kind is parked. Failed and parked jobs return to pending by Retry.
stateDiagram-v2
  [*] --> scheduled: "Enqueue with a later run time"
  [*] --> pending: "Enqueue, due now"
  scheduled --> pending: "PromoteScheduled"
  pending --> running: "ClaimJobs"
  running --> [*]: "CompleteJob deletes the row"
  running --> scheduled: "FailJob, ExpireJob, DeferJob"
  running --> failed: "attempts reach max_attempts"
  running --> parked: "ParkJob"
  running --> pending: "ReleaseJob"
  failed --> pending: "Retry"
  parked --> pending: "Retry"
  scheduled --> [*]: "Cancel"
  pending --> [*]: "Cancel"
```

*Figure: A job is in one of the five states of `kernel.jobs.state`, and a finished job is deleted, so the table holds only work still to do and work that needs a person.*

The check constraint `jobs_state_check` limits the column to `scheduled`, `pending`, `running`, `failed` and `parked`. `Cancel` removes only `scheduled` and `pending` jobs. `Retry` sets a `failed` or `parked` job to `pending` with `attempts = 0`. `ReleaseJob` does not count the attempt.

### Enqueue, wake, claim, run, complete

```mermaid
%% alt: Sequence diagram. A request inserts a job and a wake row and commits. A wake task applies the wake to the Round. A worker visits the Organization, claims a job with a new fence in one transaction, then runs the handler in a second transaction that checks the fence, writes, deletes the job and commits.
sequenceDiagram
  participant R as Request
  participant DB as PostgreSQL
  participant K as Wake task
  participant W as Worker
  R->>DB: "InsertJob, InsertWake"
  R->>DB: "COMMIT"
  K->>DB: "TakeWakes, ApplyWake, DeleteWakes"
  W->>DB: "NextOrganizations (read only)"
  W->>DB: "LockOrganization SKIP LOCKED"
  W->>DB: "expire, promote, ClaimJobs: fence + 1"
  W->>DB: "SettleOrganization, COMMIT"
  W->>DB: "CheckFence FOR KEY SHARE"
  W->>DB: "handler writes, CompleteJob, COMMIT"
```

*Figure: A request inserts rows, a wake task puts the Organization in the Round, and a worker claims in one transaction and runs in another.*

The Organization's row of the Round is the lock of the claim. `claimIn` takes it `FOR UPDATE SKIP LOCKED`, reads the limit, expires leases, promotes due jobs, counts running jobs and claims at most `min(want, room, 32)` jobs. The run is a second transaction bound to the Organization. The heartbeat extends the lease in a separate short statement every `Lease/3`.

## Data model

```mermaid
%% alt: Entity relationship diagram of the eight job tables. kernel.jobs holds the jobs of an Organization. job_orgs is the Round. job_wakes and job_count_changes hold inserted signals per Organization. job_counts holds folded counts. job_servers, job_schedules and job_singletons are global.
erDiagram
  jobs {
    uuid org_id PK
    uuid id PK
    text topic
    text state
    int priority
    timestamptz run_at
    text dedup_key
    int needs
    int attempts
    bigint fence
    timestamptz lease_expires_at
  }
  job_orgs {
    uuid organization_id PK
    bool is_ready
    bool is_full
    int_array needs
    timestamptz due_at
    int weight
  }
  job_wakes {
    uuid id PK
    uuid organization_id
    bool is_ready
    bool is_full_clear
    timestamptz due_at
    int needs
  }
  job_counts {
    uuid organization_id PK
    bigint pending
    bigint running
    timestamptz oldest_ready_at
  }
  job_count_changes {
    uuid id PK
    uuid organization_id
    bigint pending
    timestamptz changed_at
  }
  job_servers {
    uuid id PK
    text name
    timestamptz seen_at
    bool is_saturated
    int_array has
  }
  job_schedules {
    uuid id PK
    text name
    bigint period_ms
    timestamptz next_at
    bigint fence
  }
  job_singletons {
    uuid id PK
    text name
    text holder
    bigint fence
  }
  jobs }o--|| job_orgs : "organization"
  job_wakes }o--|| job_orgs : "organization"
  job_count_changes }o--|| job_counts : "folded into"
```

*Figure: `kernel.jobs` is the only walled table; the other seven are global tables, and a trigger limits a bound transaction to the rows of its own Organization in the four that have an Organization column.*

The relationships in the figure are by value of the Organization id, not by foreign key. The columns of `kernel.jobs` and the other tables that the mechanism does not use, the indexes and the storage settings are in the [claim path](../../internals/jobs/claim-path.md#transactions-and-locks).

## Failure modes

| Failure | Error | What happens | Bound | Test |
|---|---|---|---|---|
| Handler returns an error or panics | The error text in `last_error_sealed`, at most 2,000 characters before sealing | The transaction rolls back. `FailJob` sets `scheduled` with a back-off, or `failed` after the last attempt. | `DefaultMaxAttempts` 5; delay from `Retry.Base` 2 s to `Retry.Limit` 10 min | `TestAHandlerThatPanicsFailsTheAttemptAndLeavesNoEffect` |
| Worker dies or stalls | `last_error_sealed` says the lease ended before the job finished; the job is `scheduled` or `failed` | The lease ends. The next visit expires the job. The next claim has a larger fence. | `Lease` 30 s, then the Organization's next visit | `TestAClaimedJobWhoseWorkerDiedIsRunAgainOnceAfterItsLeaseEnds` |
| Handler ignores its context | `ErrStatementRunning` when a statement is busy | The run is abandoned at its timeout and counted as leaked. | `MaxLeaked` 3 runs of one kind, then the kind's jobs are parked | `TestAKindWhoseHandlersIgnoreCancellationIsParkedAfterAFewLeakedRunsWithAMessage` |
| Kind or payload version unknown to the server | `park_reason` once parked | The job is deferred so another server can run it. | `Hold` 30 s per deferral, `MaxHandBacks` 20, then parked. The schedule `jobs.revive` puts a job of an unknown kind back once a server knows it, as after a rollback. | `TestAJobOfAnUnknownKindOrVersionIsHandedBackForAnotherServerAndParkedWithAReasonWhenNoneCanRunIt`, `TestAScheduleThatARollbackParkedGoesOnWhenTheNewerBuildIsBack` |
| A running job goes back to waiting (it failed, its lease ended, it was handed back or held, or a person put it back) while another job of its Organization, kind and `dedup_key` already waits | None | The returning job gives up its key (`dedup_key` becomes null, decided in the one statement by a probe of the index of waiting keys), so the index of waiting keys is never broken and the visit that meets it goes on; both jobs run. The waiting job keeps the key. The returning job is not dropped as a duplicate: it has begun, and its effects may be half done. | One probe of the index of waiting keys, in each of six statements | `TestARunningJobThatGoesBackToWaitingWhileAnotherHoldsItsKeyKeepsTheQueueMoving`, `TestAFailedJobPutBackWhileAnotherHoldsItsKeyGivesUpItsKey` |
| No live server has what the job's kind needs (the Git role is down) | A warning in the log that names it; `View.Unserved` | The job waits and uses no attempt ([What a server has](fairness.md#what-a-server-has)). | Until a server that has it is there | `TestJobsNoServerCanRunWaitAndAreToldByName` |
| Organization suspended | `tenancy.ErrSuspended` | Its jobs are not claimed. The visit parks the Organization in the Round. | `Hold` 30 s | `TestASuspendedOrganizationsJobsWaitAndRunAfterItResumes` |
| Organization being deleted | `tenancy.ErrGone` | Its jobs are not claimed. The schedule `tenancy.sweep` deletes its rows. | `sweepBatches` 20 batches per run | `TestADeletingOrganizationsJobsAreNotRunAndAreSweptAway` |
| Handler idle in its transaction past the pool's limit | A message that names `RegisterLong` | The attempt fails and the job waits the longest back-off. | `Retry.Limit` | `TestAHandlerIdleInItsTransactionPastThePoolsLimitFailsWithBackOffAndAttemptsBounded` |
| A request holds a transaction open | None | The claim path is not affected (JOB-5, JOB-6). | `6 × free + 100` trips in the test | `TestRequestsHoldingTransactionsOpenDoNotSlowAnotherOrganizationsJobs` |
| A server stops cleanly | Outcome `Released` | Claims stop. Running handlers finish until the context of `Stop` ends, then are canceled and released without counting the attempt. | The context given to `Stop` | `TestStopIsBoundedByItsDeadlineWhenAScheduleRunOrASingletonIgnoresItsContext` |
| A server is killed | None | Its leases run out. Its part of the Round is taken by the others. | Left out of the parts at most `4 × PeerEvery` after its last refresh (derived, not asserted in seconds). Its row is removed after `forgetServersAfter` (10) periods | `TestTheRowsOfKilledServersAreRemovedByTheServersThatLive` |
| A poison job | `failed` state with `last_error_sealed` | It fails its attempts and stops. Jobs beside it are claimed in their own order. | `max_attempts` | `TestAPoisonJobDoesNotBlockTheJobsBesideItAndItsErrorIsBounded` |
| A payload that will never open: none sealed, not for this row or changed, a key version the Organization never had, keys destroyed | `parked` state, `park_reason` naming the class of the failure only | Parked once, in the claim's own transaction, without a run; the claim goes on with the next job, so the Organization's other jobs run. | One park per job | `TestAJobWhosePayloadDoesNotOpenIsParkedAndTheOthersRun`, `TestTheQueuedJobsOfAShreddedOrganizationFailClosedOnce` |
| A payload this server cannot open now for a cause that is not the job's: the key service is down, does not know the reference, refuses or was revoked, or a key was rotated a moment ago on another server | The class is reported to the observer (`Error`), and the job counted `released`; the job's row keeps the cause (`Stuck.HeldBy`, a revoked key as `revoked`), the number of holds and the time of the first, and `Stuck` and `Stats.Held` show it | Held back in the claim's own transaction (`HoldJob`): `scheduled` again after a wait, the attempt it began not counted and no hand-back counted. The fault is the Organization's, so the first one ends the visit's opening: the rest of the batch is held back with it, unopened, and no more are claimed. When warming the keys before the claim already failed so, the claim holds back one batch without asking the key service at all. | The wait is `Hold`, doubled with each hold, at most `MaxHoldFactor` (16) times `Hold` (8 min by default). The key service is waited on at most once for an Organization in a visit: by `Warm`, outside the claim's transaction, or, when the keys were warm, inside it for at most `KeyWait` (10 s by default, the key service's own timeout) in all. It is never parked for this: it waits until the fault ends or a person acts (`Cancel`), and is visible all that time | `TestAJobSealedWithAKeyRotatedOnAnotherServerRunsHere`, `TestAKeyServiceThatFailsParksNothingAndTheJobsRunWhenItIsBack`, `TestAHangingKeyServiceCostsOneWaitAVisitAndNoneInsideTheClaim`, `TestHeldJobsAreListedWithTheFaultAndWaitLongerEachTime` |
| The error of a failed job cannot be opened any more (its keys destroyed or the key service failing) | `Stuck` shows the class of the failure as the reason | The listing goes on with the other jobs. | | `TestStuckListsEveryJobWhenAnErrorCannotBeOpened` |

A claim is held back, without using up an attempt and without being parked, for one of two reasons, and the two differ in where the job waits:

| Reason | When it is seen | Where the job waits | When it is handed back |
|---|---|---|---|
| Its Organization was suspended after the claim committed (LEASE-8) | When the handler is about to start | `running`, with no handler, its lease lapsing: a suspended Organization is never written | By `ReleaseJob` at the first `payOwed` after the resume, one `Tick` later |
| Its payload cannot be opened now for a cause that is not the job's (the key service, or a key rotated a moment ago on another server) | In the claim's own transaction, while the payload is opened, or before it when warming the keys failed | `scheduled`, by `HoldJob` in that transaction, with the cause, the holds and the time of the first on its row (`Stuck`, `Stats.Held`) | When its wait has passed (`Hold`, doubling with each hold to 16 times `Hold`), and claimed again until the cause passes |

The retry schedule is in [failure, schedules and singletons](../../internals/jobs/failure-schedules-singletons.md).

## Limits

The limit of each constant is stated once, in the Constants tables of the internals pages: [claim path](../../internals/jobs/claim-path.md#constants), [wakes and folds](../../internals/jobs/wakes-and-folds.md#constants), [servers](../../internals/jobs/servers-and-saturation.md#constants) and [failure](../../internals/jobs/failure-schedules-singletons.md#constants). The limits that a module author meets are these.

| Limit | Value | Constant |
|---|---|---|
| Payload | 65,536 bytes before sealing (62 bytes more are stored) | `MaxPayloadBytes` |
| Attempts | 5 | `DefaultMaxAttempts` |
| Running jobs of an Organization | 20 | tenancy limit `running_jobs` |
| Handler in a transaction | 15 s default, 20 s maximum | `DefaultTxTimeout`, `MaxTxTimeout` |
| Handler of the long form | 5 minutes default, 1 hour maximum | `DefaultLongTimeout`, `MaxLongTimeout` |
| Smallest period of a schedule | 1 s | `MinPeriod` |

The scale tests, which count trips to the database, are described once, in [claim path](../../internals/jobs/claim-path.md#complexity-and-scale). An idle cell writes no job rows (`TestAnIdleCellWritesNoJobRowsAndAHourCostsTheSameWithAThousandOrganizations`). The figures from `kernel/jobs/operate/testdata/bench-figures.txt` are recorded measurements and not promises, and `make bench-jobs` fails a figure below 30% of the recorded one. It is not part of `make check`.

| Case | Recorded jobs per second |
|---|---|
| `BusyOrganization` | 2,250 |
| `LimitOfOne` | 183 |
| `SmallOrganizationsServers1` | 2,084 |
| `SmallOrganizationsServers8` | 1,913 |

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| Enqueue | Insert the job and a wake row. | Update the Organization's row of the Round. | An update makes every open request a lock holder on a row the claim needs (JOB-5). | A wake task must apply the row before a worker sees the Organization. |
| Locks on the claim path | `SKIP LOCKED` on every path but a singleton takeover, with a stated revisit. | Blocking locks. | Workers are shared by all Organizations, so one waiting worker delays all of them (JOB-6). | A revisit rule makes up for rows a skip passes over. |
| A turn | Reads the Round and writes nothing. | A counter updated on each turn. | A transaction held open elsewhere keeps dead row versions in front of the scan, so a written turn costs more over time. | A turn learns of a change only through wakes and folds. |
| Counts | Insert change rows, fold them under a skip lock. | Update one counts row from each trigger. | Inserted rows wait for no lock, so workers of one busy Organization do not queue on one row. | Counts lag behind the rows by a fold. |
| Fence | A number on each claim, checked in the writing transaction. | The lease time alone. | A lease is a time; a worker paused past it still holds the old belief. Only a check in the writing transaction stops it. | One key-share lock for the length of the handler's transaction. |
| Slow work | `RegisterLong` runs with no transaction and writes in a short one. | A long transaction. | The pool ends a transaction idle longer than `TxLimit`. | One more short transaction for the record. |
| Time | The database's clock. | The server's clock. | Servers whose clocks disagree still agree on who holds a lease. `Config.StateClock` supplies it in tests. | One query to the database to read the time. |

## Verification

The tests are Go integration tests against PostgreSQL in the repository's test gate. They count trips, claims, visits and sweeps, and not seconds, so a loaded machine does not change a result. The wall suite runs on `kernel.jobs` (`TestTheWallSuitePassesTheJobTable`), and `TestTheCallTableNamesEveryQuery` fails when a query of the generated package is missing from the hand-written call table of the wall test. The rule `wall-tested` lists `kernel/jobs/operate` as a home because the table is kept by hand there.

`TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` runs random requests, 1, 2 and 4 servers with one more pinned, killed servers, folds, and suspension and resume. It asserts every committed job ran once, no job waited more than `maxClaimsAJobMayWait` (1,500) claims of the servers, a constant of this test and not a design bound, the counts are exact and the rows of killed servers are removed. While it waits for the last jobs, it fails when no job runs and no row changes state for four leases on the database's clock; a lease that is never reclaimed changes nothing, so it fails there.

## Known limits

- Resuming a suspended Organization is noticed within `Config.Hold` (30 s by default), because the tenancy part does not write the jobs' tables and so cannot put the Organization back in the Round.
- A job held back for a fault of the key service is never parked for it, whatever the fault and however long it lasts, a revoked key included (some key services can undo a revocation). It waits until the fault ends or a person cancels it; `Stuck` lists it with the cause, the number of holds and the time of the first, and `Stats.Held` counts it.
- `Stats` and the counts show a claim held back by a suspension (LEASE-8) as `running`: the rows do not say it is held, and the jobs part does not read the Organization's state. An operator who reads a suspended Organization's running jobs is reading claims held back, not handlers at work.
- Effects outside the database repeat when a job is run again. The job id is the idempotency key (see [Leases and fencing](leases-and-fencing.md#at-least-once-effect-exactly-once)).
- `EnqueueMany` does not accept `DedupKey`.
- The time from enqueue to claim has no bound in seconds. It is the sum of a wake sweep (`Poll`, 1 s), the turns of the Round before the Organization's turn, and the visit. The bounds are in batches, claims and sweeps, in the [revisit table](fairness.md#revisit-bounds).
- A kind that is registered on no running server is parked after `MaxHandBacks` hand-backs. A server that knows the kind puts the job back within `DefaultReviveEvery` (10 minutes) of the time the counts show it. A job parked for the version of its payload, or for any other reason, waits for a person.
