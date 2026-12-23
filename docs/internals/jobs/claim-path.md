---
title: "Claim path: internals"
level: internals
status: exists
question: "How does a worker claim a job, statement by statement?"
---

# Claim path: internals

**Question.** How does a worker claim a job, statement by statement?

**Up:** [Job queue](../../architecture/jobs/index.md)  
**Down:** [Jobs API](../../reference/jobs-api.md)

## Code map

| File in `kernel/jobs/operate` | Holds |
|---|---|
| `server.go` | `Running`, `worker`, `turn`, `visit`, `remember`, `saturated`, `Stop` |
| `claim.go` | `takeTurns`, `nextBatch`, `claimIn`, `visitOrg`, `expireLeases`, `promote`, `settle`, `turnsOf` |
| `needs.go` | `needCode`, `has`, `nextNeeding`, `needs`, `sayNeed`, `unservedNow` |
| `run.go` | `runOnce`, `runInTransaction`, `runLong`, `heartbeat`, `finish`, `ended` |
| `queue.go` | `Config`, `NewQueue`, `Enqueue`, `EnqueueMany`, `Cancel`, `Retry` |
| `kernel/jobs/queries/*.sql` | Statements bound to an Organization (package `jobsdb`) |
| `kernel/jobs/claimqueries/*.sql` | Global statements that never read `kernel.jobs` (package `claimdb`) |

## Algorithm

A worker repeats a turn until the server stops.

1. `nextOrg` reserves a free slot, then takes the next Organization of the server's batch. `nextBatch` reads in a read-only global transaction: `HasDue` says whether an Organization's `due_at` has passed, and `PromoteDueOrganizations` runs, in a global transaction, only when it has. Every fourth batch (`stealEvery`) is a steal read from a random cursor of the whole Round when the server has more than one part. Otherwise the batch is `NextOrganizations` after the server's cursor, filled by `FirstOrganizations`, each Organization repeated `turnsOf(weight)` times. A server that has something kinds need also reads `NextNeeding`, the Organizations with ready jobs that need it, after a cursor of its own, and takes them in turn with the others.
2. `begin` marks the Organization as visited by this server. If another worker of the server has it, the worker puts it back and waits at most `handWait` (10 ms) for the jobs that worker hands over.
3. The worker asks for one job. When the Organization is alone in the batch, it reserves up to 31 more free slots and asks for up to `maxClaimBatch` (32).
4. `visit` opens the Organization's transaction (`claimIn`):
   1. `LockOrganization` takes the Round row `FOR UPDATE SKIP LOCKED`. With no row, `OrganizationRowExists` says whether the row is held (observed as `claim_locked`) or absent. Either way the visit returns no job.
   2. `tenancy.Limit` reads the running-job limit of the Organization.
   3. Unless this visit follows an earlier visit at once (`again`), `expireLeases` and `promote` run. `expireLeases` lists up to `expiredBatch` (100) running jobs whose lease ended, `FOR UPDATE SKIP LOCKED`, and runs `ExpireJob` on each. `promote` runs `PromoteScheduled` for up to `promoteBatch` (1,000) scheduled jobs that are due.
   4. `CountRunning` counts running jobs, capped at the limit.
   5. `ClaimJobs` claims `min(want, limit - running, 32)` jobs: `state = 'running'`, `attempts + 1`, `fence + 1`, lease end. Candidates are the first rows of `jobs_org_id_priority_run_at_id_any_idx`, `FOR UPDATE SKIP LOCKED`, of the jobs any server can run; those that need something the server has are read through `jobs_org_id_needs_priority_run_at_id_idx`, one probe for each need, and the two are merged by priority.
   6. `settle` runs `OrganizationNeeds` (index probes), then `DropIdleOrganization` when no job is pending, scheduled or running, and otherwise `SettleOrganization`, which writes only when a value changes and sets `weight` to the limit.
5. The transaction commits. `dispatch` hands the claimed jobs to free workers. `remember` records the result: an Organization at its limit is revisited by the worker that runs its job, and one with nothing to claim is skipped for the rest of the pass.

### The two forms of time

Each statement that compares with the clock has two forms: one that uses `now()` and one with a time parameter (`ListExpiredLeasesAt`, `PromoteScheduledAt`). The wall's policy hides rows before the planner can use `coalesce(...)` in an index condition, so one statement with `coalesce(@now, now())` would not use the index. The server uses the `now()` form unless `Config.StateClock` is set, which tests do to hold time still.

## State machine

The row of the Round has four states.

```mermaid
%% alt: State diagram of a row of the Round. Absent becomes ready when a wake applies and a job is pending, or waiting when the wake says the work is due later. Ready becomes full at the limit, or waiting when only scheduled jobs or leases remain, and returns to absent when nothing is left. Full returns to ready by a wake or by due_at, and waiting returns to ready by due_at.
stateDiagram-v2
  [*] --> absent
  absent --> ready: "ApplyWake: a job is ready"
  absent --> waiting: "ApplyWake: due later"
  ready --> full: "SettleOrganization: running >= limit"
  ready --> waiting: "SettleOrganization: only scheduled jobs or leases"
  full --> ready: "ApplyWake with is_full_clear"
  waiting --> ready: "PromoteDueOrganizations at due_at"
  full --> ready: "PromoteDueOrganizations at due_at (FullRecheck)"
  ready --> absent: "DropIdleOrganization"
  waiting --> absent: "DropIdleOrganization"
  full --> waiting: "ParkOrganization: suspended"
  ready --> waiting: "ParkOrganization: suspended"
```

*Figure: A Round row changes state only through the statements named on the edges.*

The job states are in the [job lifecycle](../../architecture/jobs/index.md#job-lifecycle).

## Transactions and locks

Each statement runs in one transaction at the isolation read committed. The Index column is the index the statement walks, or the primary key. "When held" says what a caller finds when another holds the lock.

| Statement | Transaction | Isolation | Lock | Who else may hold it | When held | Index |
|---|---|---|---|---|---|---|
| `HasDue` | global, read only | read committed | none | None | Not applicable | `job_orgs_due_at_idx` |
| `PromoteDueOrganizations` | global | read committed | `FOR UPDATE SKIP LOCKED` on the Round rows it selects | Another server, a visit | The row is skipped | `job_orgs_due_at_idx` |
| `NextOrganizations`, `FirstOrganizations` | global, read only | read committed | none | None | Not applicable | `job_orgs_ready_organization_id_idx` |
| `LockOrganization` | Organization | read committed | `FOR UPDATE SKIP LOCKED` on its Round row | Another visit, a wake apply | No row returns and the visit moves on | `job_orgs_pkey` |
| `NextNeeding`, `AnyNeeding` | global, read only | read committed | none | None | Not applicable | `job_orgs_needs_organization_id_idx` |
| `NeedJob` | Organization | read committed | the job row, by fence | None; only the holder of the fence writes | Not applicable | `jobs_pkey` |
| `OrganizationRowExists` | Organization | read committed | none | None | Not applicable | `job_orgs_pkey` |
| `ListExpiredLeases`, `ListExpiredLeasesAt` | Organization | read committed | `FOR UPDATE SKIP LOCKED` on job rows | A handler holding `CheckFence` | The job is skipped until a later visit | `jobs_org_id_lease_expires_at_idx` |
| `ExpireJob` | Organization | read committed | the row already locked; `WHERE fence AND state = 'running'` | None | Not applicable | `jobs_pkey` |
| `PromoteScheduled`, `PromoteScheduledAt` | Organization | read committed | `FOR UPDATE SKIP LOCKED` on the selected rows | A request that cancels | The job is skipped | `jobs_org_id_run_at_idx` |
| `CountRunning` | Organization | read committed | none | None | Not applicable | the partial indexes of running jobs |
| `ClaimJobs` | Organization | read committed | `FOR UPDATE SKIP LOCKED` on candidates | A request that cancels or that was given the job by its key; a handler holding `CheckFence` | The job is skipped | `jobs_org_id_priority_run_at_id_any_idx`, `jobs_org_id_needs_priority_run_at_id_idx` |
| `OrganizationNeeds` | Organization | read committed | none | None | Not applicable | the three partial indexes above |
| `SettleOrganization`, `DropIdleOrganization` | Organization | read committed | the Round row the visit holds | None | Already held | `job_orgs_pkey` |
| `CheckFence` | Organization | read committed | `FOR KEY SHARE` on the job row | A claim or expiry, which skip the row | The claim or expiry skips until the writer ends | `jobs_pkey` |
| `ExtendLease` | Organization | read committed | row update, key columns unchanged | None | Does not conflict with `CheckFence` | `jobs_pkey` |
| `CompleteJob`, `FailJob`, `ParkJob`, `ReleaseJob`, `DeferJob` | Organization | read committed | the job row, by fence | None; only the holder of the fence writes | Not applicable | `jobs_pkey` |
| `InsertJob`, `InsertJobs`, `InsertWake` | the caller's | read committed | none beyond the new rows; the unique index on the deduplication key | Another insert with the same key | The unique index decides which insert wins | `jobs_org_id_topic_dedup_key_key` for a key |
| `FindPending` | the caller's | read committed | `FOR KEY SHARE` on the job row that holds the key, until the caller commits | A claim or a promotion, which skip the row; a cancel, which waits | A claim in progress is waited for; the job is then not waiting and the insert is tried again | `jobs_org_id_topic_dedup_key_key` |
| `CancelJob`, `RetryJob` | the caller's | read committed | the job row | The claim and the promotion, which skip it | Not applicable; cancel matches only scheduled or pending rows and retry only failed or parked rows | `jobs_pkey` |

A job found by its key is not claimed while any enqueuing transaction of that key is open: the holders of `FOR KEY SHARE` do not queue behind the claim, so transactions that overlap without a gap keep the job waiting. One Organization that keeps about 10 such transactions open all the time (an estimate, not measured) delays `blob.fold`, `blob.verify` and also `blob.sweep`, the hourly fallback that folds, until the first gap. Nothing is lost: what waited is done then. A later change bounds the wait.

## Concurrent cases

Two workers can reach the same Organization at the same time. The Round row decides which of them claims, and the other leaves without waiting.

```mermaid
%% alt: Two workers visit one Organization. The first locks its Round row and claims. The second finds the row locked, learns that it is held and returns with no job, so no job is claimed twice.
sequenceDiagram
  participant A as worker A
  participant B as worker B
  participant P as PostgreSQL
  A->>P: LockOrganization (FOR UPDATE SKIP LOCKED)
  P-->>A: the Round row
  B->>P: LockOrganization (FOR UPDATE SKIP LOCKED)
  P-->>B: no row
  B->>P: OrganizationRowExists
  P-->>B: the row exists, so it is held (claim_locked)
  B->>B: returns no job and visits another Organization
  A->>P: ClaimJobs (FOR UPDATE SKIP LOCKED), settle
  A->>P: commit
```

*Figure: the second worker does not wait for the first, and a job is claimed by the visit that holds the Round row.*

| Case | Result | Test |
|---|---|---|
| Two workers visit one Organization | One holds the Round row and claims; the other returns no job. | `TestEightWorkersRunTenThousandJobsEachExactlyOnce` |

## Complexity and scale

Each visit reads a constant number of rows apart from the claim, the expiry and the promotion, which have the batch bounds in [Constants](#constants): `batchSize`, `maxClaimBatch`, `expiredBatch`, `promoteBatch` and `dueBatch`. A turn that changes nothing writes no row, because `SettleOrganization` writes only on change.

The tests that hold these are the only description of the scale of the claim path. Other pages link here.

- `TestTheClaimPathUsesOnlyIndexesWithAMillionQueuedJobs`: `scaleOrgs` 10,000 Organizations with `scalePerOrg` 100 jobs, 70 ready and 30 waiting, seeded by 8 workers. The 18 statements use no sequential scan and discard at most 200 rows. Several of the 18 are wake and change reads.
- `TestOneBusyOrganizationIsServedWithFewTripsToTheDatabaseForEachJobByThirtyTwoWorkers`: 20,000 jobs and 32 workers; claims at most `jobs/4`, trips at most `jobs/2`, and `claim_locked` at most `claims/4`.
- `TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen`: 50 segments of 1,000 turns while the owner login holds a snapshot taken at the start (`testlib.HoldSnapshotAsOwner`: what a backup, a migration or a replication slot can hold; no transaction of the server's logins outlasts its 60 s limit); the Round's rows are written in at most 12 of the 48 measured segments, and the last five segments take at most `3 × first + 50 ms`.
- `TestAnOrganizationWithALimitOfOneRunsOneJobAfterAnotherAtTheHandlersPace`: 300 jobs, a 3 ms handler, `Poll` of 100 ms and one worker; the worker waits for a poll at most `jobs/20` times and claims at most `jobs + jobs/2` times.
- `TestPromotingDueOrganizationsReadsThroughAnIndexWithAndWithoutStatistics`.

## Constants

| Constant | Value | Unit | Where |
|---|---|---|---|
| `batchSize` | 8 | Organizations | `claim.go` |
| `defaultWeight` | 20 | limit per turn | `claim.go` |
| `expiredBatch` | 100 | jobs | `claim.go` |
| `promoteBatch` | 1,000 | jobs | `claim.go` |
| `dueBatch` | 100 | Organizations | `claim.go` |
| `maxClaimBatch` | 32 | jobs | `server.go` |
| `handWait` | 10 | ms | `server.go` |
| `stealEvery` | 4 | batches | `claim.go` |
| `DefaultConcurrency` | 4 | workers | `queue.go` |
| `DefaultPool` | 10 | connections | `queue.go` |
| `FullRecheck` | 5 | s | `Config` |

`NewQueue` refuses `Concurrency + 1 > Pool / 2`.

### Storage settings

The values come from the migration `0005_jobs.sql`.

| Table | `fillfactor` | Vacuum scale factor | Vacuum threshold | Analyze |
|---|---|---|---|---|
| `kernel.jobs` | 80 | 0.01 | 1,000 | scale factor 0.02 |
| `job_orgs` | 70 | 0 | 200 | scale factor 0, threshold 500 |
| `job_wakes` | 100 | 0 | 200 | scale factor 0, threshold 500 |
| `job_counts` | 70 | 0 | 200 | scale factor 0, threshold 500 |
| `job_count_changes` | 70 | 0 | 200 | scale factor 0, threshold 500 |
| `job_servers`, `job_schedules`, `job_singletons` | 50 | 0 | 20 | default |

## Errors

| Error | Type | Raised when | Caller action |
|---|---|---|---|
| `ErrWrongOrganization` | `operate.Err` | A scope is not the Organization of the transaction. | Pass the scope of the transaction in use. |
| `ErrLeaseLost` | `operate.Err` | A fence check or a completion finds no row. | Stop. The job runs again elsewhere, and the transaction has rolled back. |
| `ErrUnknownKind` | `operate.Err` | A kind is not registered where it is needed. | Register the kind before `NewQueue`. |
| `ErrInvalid` | `operate.Err` | An option or a name is out of range. | Correct the argument. |
| `ErrPayloadTooLarge` | `operate.Err` | A payload exceeds `MaxPayloadBytes`. | Store the data elsewhere and enqueue its id. |
| `ErrSealed` | `operate.Err` | A registration comes after `NewQueue`. | Register before the queue is made. |
| `ErrStatementRunning` | `kernel/data` | A transaction function returned with a statement running. | Make the handler honor its context. Nothing was committed. |

The outcome of a run, passed to the `Observer`, is one of `succeeded`, `retried`, `failed`, `parked`, `lease_lost`, `held` or `released`. The reference lists every error in the [jobs API](../../reference/jobs-api.md).

## Tests

| Test | Kind | Proves |
|---|---|---|
| `TestAnOrganizationNeverRunsMoreJobsThanItsLimit` | Integration | A limit of 2 with 5 jobs claims 2, and finishing one frees exactly one. |
| `TestTheClaimPathUsesOnlyIndexesWithAMillionQueuedJobs` | Scale | No sequential scan, bounded discards. |
| `TestOneBusyOrganizationIsServedWithFewTripsToTheDatabaseForEachJobByThirtyTwoWorkers` | Scale | Few trips for one busy Organization. |
| `TestEightWorkersRunTenThousandJobsEachExactlyOnce` | Concurrency | Exactly once under concurrency. |
| `TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak` | Concurrency | 500 jobs and 8 workers with 4 request transactions always open; trips at most `3 × free + 100`, no claim errors, a 40 s stall deadline. |
| `TestRequestsHoldingTransactionsOpenDoNotSlowAnotherOrganizationsJobs` | Concurrency | 8 holders and 50 jobs; the blocked run uses at most `6 × free + 100` trips with no claim errors. |
| `TestTheWallSuitePassesTheJobTable`, `TestTheCallTableNamesEveryQuery` | Wall | The wall holds on `kernel.jobs`. |
| `TestAServerWhoseWorkersCouldFillThePoolIsRefused`, `TestARequestFindsAConnectionWhileEveryWorkerHoldsATransaction` | Integration | Jobs leave connections for requests. |
