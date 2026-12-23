---
title: "Wakes and folds: internals"
level: internals
status: exists
question: "How do wakes put Organizations in the Round, and how are counts folded?"
---

# Wakes and folds: internals

**Question.** How do wakes put Organizations in the Round, and how are counts folded?

**Up:** [Job queue](../../architecture/jobs/index.md)  
**Down:** [Servers and saturation](servers-and-saturation.md) · [Jobs API](../../reference/jobs-api.md)

## Code map

| Code | Holds |
|---|---|
| `kernel/jobs/operate/wakes.go` | `staleWakes`, `wakeWorkers`, `staleRows`, `staleRestart`, `wakeBackoff`, `Running.wakes`, `sweepWakes` |
| `kernel/jobs/operate/claim.go` | `applyWakes`, `applyWakesOf`, `applyOrgWakes`, `parkOrganization`, `wakeBatch`, `wakeRows`, `wakeTake`, `bucketCount` |
| `kernel/jobs/operate/counts.go` | `FoldCounts`, `FoldUntil`, `foldBatchOf`, `foldOrganization`, `reportBacklog` |
| `kernel/jobs/operate/buckets.go` | The cursors that read one bucket after another |
| `kernel/jobs/claimqueries` | `ListWoken`, `StaleWoken`, `TakeWakes`, `ApplyWake`, `DeleteWakes`, `ParkOrganization`, `ChangedOrganizations`, `LockCountsRow`, `SumChanges`, `DeleteChanges`, `ApplyCounts` |

## Algorithm

### Wakes

A **Wake** is a row in `kernel.job_wakes` with `is_ready`, `is_full_clear` and `due_at`. A request inserts one with the job. A job that ends inserts one when the Round row is held (see [Concurrent cases](#concurrent-cases)).

A bucket is the last hex digit of the Organization id. The bucket index is on `position(substring(organization_id::text from 36 for 1) in '0123456789abcdef') - 1` and the Organization id.

Each server runs `wakeWorkers` (4) wake tasks. Each task repeats `sweepWakes` and then waits one `Poll`, or `wakeBackoff` (10 ms) when the sweep found something.

1. `sweepWakes` reads the server's own buckets. For each bucket `ListWoken` reads at most `wakeRows` (256) rows after the cursor of the bucket, in Organization order, with no lock. A sweep takes at most `wakeBatch` (64) Organizations from them.
2. In the same read-only global transaction `StaleWoken` walks the Organizations that have wakes in any bucket: a recursive statement that probes the wake index once for each Organization, 256 Organizations at a time (`staleRows`), after the cursor `staleAfter`. A row is stale when its oldest wake is older than `staleWakes × Poll` (4 polls).
3. The walk restarts from the start on every `staleRestart`-th sweep (4), and when it returns fewer than 256 rows its cursor resets.
4. `applyWakes` applies the own and stale Organizations. For each, `applyWakesOf` opens the Organization's transaction and `applyOrgWakes` runs `TakeWakes` for up to `wakeTake` (256) rows `FOR UPDATE SKIP LOCKED`, then `ApplyWake` for each, then `DeleteWakes` for the applied ones only.
5. `ApplyWake` reads the current Round row `FOR NO KEY UPDATE SKIP LOCKED`. It inserts or updates the row to say the Organization is ready, or `due_at = least(old, new)`, and writes nothing when the row already says so. It returns `applied = false` when a visit holds the row. A wake that was not applied stays and is taken at the next sweep.
6. A wake for a ready job that needs something has `needs`. `ApplyNeeds` adds it to the needs of the Round row, and leaves `is_ready` as it is. A server that has something runs one more task, `jobs.needs`: every `needPoll` (200 ms, or a `Poll` when that is less) `ListNeedWakes` reads the wakes that need what it has in every bucket, applies them, and wakes the workers that wait for a poll.
7. `ErrSuspended` from the Organization's transaction calls `parkOrganization`: `ParkOrganization` checks `state = 'suspended'`, upserts the Round row with `is_ready = false` and `due_at = now + Hold` (30 s), and deletes the Organization's wakes, in one statement. An Organization that has resumed keeps its wakes. `ErrGone` does nothing. A scope that is not found or not here is forgotten.

### Folds

A statement on `kernel.jobs` adds one row to `kernel.job_count_changes` for each Organization, by three `AFTER STATEMENT` triggers with transition tables (`job_counts_inserted`, `job_counts_updated`, `job_counts_deleted`). Each row holds the change in each state and `joined_oldest_at` and `left_oldest_at` when the oldest ready job may have changed.

A **Fold** adds the rows of an Organization into `job_counts`.

1. `foldBatchOf` reads `ChangedOrganizations` for the server's buckets, at most `changeRows` (512) rows a bucket and `foldBatch` (64) Organizations a call.
2. `foldOrganization` opens the Organization's transaction at repeatable read, rerun up to 5 times (`RerunUpTo`). `LockCountsRow` takes the counts row `FOR UPDATE SKIP LOCKED`. If it is held, the fold leaves the work to the holder. If the row is absent, `EnsureCounts` creates it and the fold retries.
3. `SumChanges` adds the change rows. `foldOldest` runs `OldestPending`, one index pass, only when a job that may have been the oldest ready job left. `DeleteChanges` removes the rows summed. `ApplyCounts` writes the counts. `DropEmptyCounts` removes a row whose counts are all zero.
4. `FoldUntil(budget)` repeats `foldBatchOf` until no change is left or the budget (`foldBudget`, 2 s) is spent.
5. A server runs `baseFoldWorkers` (2) fold tasks, and up to `foldWorkers` (8) while changes are behind. After a pass that emptied the backlog a task waits `FoldEvery` (1 s). After a pass that did not, it continues at once.
6. `reportBacklog` runs each `ViewEvery` (10 s) and reports the changes and wakes counted up to `backlogCap` (100,000).

`OperatorView` adds `job_counts` and `job_count_changes`, so the view is exact at any moment and does not read `kernel.jobs`.

## State machine

```mermaid
%% alt: State diagram of a wake row. A wake is inserted. It is applied and deleted when the Round row is free. It stays when the Round row is held and is read again. It is deleted by ParkOrganization when the Organization is suspended. A stale wake is applied by any server.
stateDiagram-v2
  [*] --> waiting: "InsertWake"
  waiting --> applied: "ApplyWake applied, DeleteWakes"
  waiting --> waiting: "Round row held: kept"
  waiting --> applied: "stale: any server applies it"
  waiting --> parked: "ParkOrganization: suspended"
  applied --> [*]
  parked --> [*]
```

*Figure: A wake is deleted only when its effect is in the Round row, or when the Organization is parked.*

## Transactions and locks

| Statement | Transaction | Lock | Index |
|---|---|---|---|
| `ListWoken` | global, read only | none | `job_wakes_bucket_idx` |
| `StaleWoken` | global, read only | none | `job_wakes_organization_id_due_at_idx` |
| `TakeWakes` | the Organization's | `FOR UPDATE SKIP LOCKED` on its wake rows | `job_wakes_organization_id_id_idx` |
| `ApplyWake` | the Organization's | `FOR NO KEY UPDATE SKIP LOCKED` on its Round row | `job_orgs_pkey` |
| `ListNeedWakes` | global, read only | none | `job_wakes_needs_organization_id_idx` |
| `ApplyNeeds` | the Organization's | `FOR NO KEY UPDATE SKIP LOCKED` on its Round row | `job_orgs_pkey` |
| `DeleteWakes` | the Organization's | the rows taken | `job_wakes_pkey` |
| `ParkOrganization` | global | the Round row and wake rows it writes | `job_orgs_pkey` |
| `ChangedOrganizations` | global, read only | none | `job_count_changes_bucket_idx` |
| `LockCountsRow` | the Organization's, repeatable read | `FOR UPDATE SKIP LOCKED` | `job_counts_pkey` |
| `SumChanges`, `DeleteChanges` | the Organization's, repeatable read | the change rows | `job_count_changes_organization_id_idx` |

## Concurrent cases

```mermaid
%% alt: Sequence diagram. A visit holds the Round row of an Organization. A job of that Organization ends on another worker and tries ApplyWake, which finds the row held and is not applied, so it inserts a wake. The visit commits and releases the row. The wake task applies the wake at its next sweep and the Organization is in the Round.
sequenceDiagram
  participant V as Visit
  participant DB as PostgreSQL
  participant E as Ending job
  participant K as Wake task
  V->>DB: "LockOrganization: row held"
  E->>DB: "ApplyWake SKIP LOCKED: not applied"
  E->>DB: "InsertWake (insert only)"
  V->>DB: "SettleOrganization, COMMIT"
  K->>DB: "ListWoken: the Organization"
  K->>DB: "TakeWakes, ApplyWake: applied"
  K->>DB: "DeleteWakes"
```

*Figure: A wake that meets a held Round row waits in the table and is applied at the next sweep, without waiting for the lock.*

- An ending job that finds a count below the limit (`running + 1 < limit` when the limit is above one) returns without a wake, because the Organization is already ready. Otherwise it calls `ApplyWake` in its own transaction and inserts a wake only when the row was held (`ended` in `run.go`).
- A limit lowered while jobs run is the limit the end of a job goes by, so the last job that kept the Organization over its new limit wakes it (`TestLoweringAnOrganizationsLimitDoesNotLoseTheWakeWhenTheJobsThatKeptItFullEnd`).
- A job that ends on another server than the one holding the Organization puts it back in the Round at once (`TestAJobThatEndsOnAnotherServerThanTheOneHoldingTheOrganizationPutsItBackInTheRoundAtOnce`).
- An Organization with 100,000 held wakes costs one probe in the walk and does not keep another Organization's old wake from being applied within two sweeps (`TestAHundredThousandHeldWakesDoNotKeepAnotherOrganizationsOldWakeFromBeingApplied`).
- An Organization whose old wakes cannot be applied does not hide the others (`TestAnOrganizationWhoseOldWakesCannotBeAppliedDoesNotHideTheOthers`).
- A park of an Organization that resumed keeps its wakes (`TestAParkOfAnOrganizationThatHasResumedKeepsItsWakes`).

## Complexity and scale

Every read of wakes and changes is bounded by a constant in the table under [Constants](#constants): `wakeRows`, `wakeBatch`, `staleRows`, `wakeTake`, `staleRestart`, `changeRows`, `foldBatch` and `foldBudget`.

The wake rows of one Organization are not merged when they are written, because a request only inserts. Each read is bounded instead. Four producers change 10,000 Organizations for 30 seconds (12 seconds under the race detector). The backlog of changes stays at most 10,000, the last-third maximum is at most twice the middle-third maximum plus 5,000, and a final `FoldUntil` drains it to zero (`TestTenThousandOrganizationsChangingForThirtySecondsLeaveABoundedBacklogOfChanges`). The reads of wakes and changes use their indexes at 10,000 Organizations in the plan test.

## Constants

| Constant | Value | Unit | File |
|---|---|---|---|
| `staleWakes` | 4 | polls | `wakes.go` |
| `wakeWorkers` | 4 | tasks | `wakes.go` |
| `staleRows` | 256 | Organizations | `wakes.go` |
| `staleRestart` | 4 | sweeps | `wakes.go` |
| `wakeBackoff` | 10 | ms | `wakes.go` |
| `needPoll` | 200 | ms | `needs.go` |
| `wakeBatch` | 64 | Organizations | `claim.go` |
| `wakeRows` | 256 | rows | `claim.go` |
| `wakeTake` | 256 | rows | `claim.go` |
| `bucketCount` | 16 | buckets | `claim.go` |
| `foldWorkers` | 8 | tasks | `server.go` |
| `baseFoldWorkers` | 2 | tasks | `server.go` |
| `changeRows` | 512 | rows | `counts.go` |
| `foldBatch` | 64 | Organizations | `counts.go` |
| `foldBudget` | 2 | s | `counts.go` |
| `backlogCap` | 100,000 | rows | `counts.go` |
| `DefaultFoldEvery` | 1 | s | `queue.go` |
| `DefaultViewEvery` | 10 | s | `queue.go` |

## Errors

| Error | Handling |
|---|---|
| `tenancy.ErrSuspended` | The Organization is parked for `Hold`; its wakes and changes wait. |
| `tenancy.ErrGone` | Nothing is applied; its changes go with it. |
| `tenancy.ErrNotFound`, `tenancy.ErrNotHere` | The Organization is forgotten by this server. |
| Any other error in a fold | Joined and returned from the batch; the observer's `Error` is called. |

## Tests

| Test | Proves |
|---|---|
| `TestTheWakesOfASuspendedOrganizationArePaidOnceAndResumingFindsItsJobs` | A suspended Organization's wakes are applied once, and 5 later sweeps look at none. |
| `TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps` | At most `staleRestart` sweeps. |
| `TestTheWakeOfAnOrganizationInThePartOfABusyServerIsAppliedByAnotherServerOnceItIsOld` | Not before `staleWakes × Poll`, then by another server. |
| `TestAServerWhoseOnlyWorkerIsInALongJobStillAppliesTheWakesOfItsPart` | Wake tasks run no handler. |
| `TestTheCountsAreExactForEachKindOfChangeOfAJob` | The counts before and after a fold equal a full count for each kind of change. |
| `TestTheCountsEqualAFullCountAfterTenThousandMixedOperationsUnderEightWorkers` | Exact counts under 8 workers. |
| `TestReadingTheCountsNeverTouchesTheJobsTable` | The operator view does not read `kernel.jobs`. |
