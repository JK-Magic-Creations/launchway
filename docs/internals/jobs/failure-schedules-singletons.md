---
title: "Failure, schedules and singletons: internals"
level: internals
status: exists
question: "How do retries, schedules and singletons work, statement by statement?"
---

# Failure, schedules and singletons: internals

**Question.** How do retries, schedules and singletons work, statement by statement?

**Up:** [Job queue](../../architecture/jobs/index.md)  
**Down:** [Jobs API](../../reference/jobs-api.md)

## Code map

| Code | Holds |
|---|---|
| `kernel/jobs/operate/run.go` | `runOnce`, `finish`, `fail`, `unrunnable`, `park`, `enqueueNext`, `MaxHandBacks` |
| `kernel/jobs/operate/claim.go` | `retryDelay` |
| `kernel/jobs/operate/leak.go` | `DefaultMaxLeaked`, `runHandler` |
| `kernel/jobs/operate/schedule.go` | `parseDaily`, `dailyAt.next`, `dailyAt.onDay`, `nextRun`, `spread`, `maxJitter`, `dailyJitter` |
| `kernel/jobs/operate/server.go` | `fireSchedules`, `runCell`, `mind`, `takeSingleton`, `hang`, `lateGrace`, `scheduleRunLimit` |
| `kernel/jobs/operate/sweep.go` | `SweepDeletions`, `SweepName`, `sweepBatches` |
| `kernel/jobs/operate/revive.go` | `ReviveParked`, `ReviveName`, `DefaultReviveEvery`, `reviveBatch` |
| `kernel/jobs/claimqueries` | `FireSchedules`, `SchedulesDue`, `FinishSchedule`, `CheckSchedule`, `SingletonHeld`, `RenewSingleton`, `LockSingleton`, `AcquireSingleton`, `CheckSingleton`, `ReleaseSingleton` |

## Algorithm

### Failure of an attempt

`finish` classifies how a run ended.

| End of the run | Outcome | Statement | Counts the attempt |
|---|---|---|---|
| The handler returns nil, or `ErrStopSchedule` | `succeeded` | `CompleteJob` in the handler's transaction | yes |
| `ErrLeaseLost`, or the run was canceled with that cause | `lease_lost` | none | yes |
| `ErrSuspended` or `ErrGone` between claim and handler | `held` | `owe`, paid later by `payOwed` | no |
| The server is stopping | `released` | `ReleaseJob` | no |
| The kind or payload version is not known here | `released` or `parked` | `DeferJob`, then `ParkJob` after `MaxHandBacks` | no |
| Any other error or panic | `retried` or `failed` | `FailJob` | yes |
| Idle in transaction past the pool's limit | `retried` or `failed` | `FailJob` with delay `Retry.Limit` | yes |

`FailJob` records the error text cut to 2,000 characters, sealed under the Organization's key into `last_error_sealed` (the row is the job id). It sets `failed` when `attempts >= max_attempts` and `scheduled` otherwise, with `run_at = now + delay`. The delay after attempt `n` is `Backoff(n, Base, Limit)`: `Base` doubled for each earlier attempt and never above `Limit`, then `Jitter`, a random value between half of it and all of it. With the defaults (`Base` 2 s, `Limit` 10 minutes, 5 attempts) the delays before jitter are as follows.

| After attempt | Delay before jitter | State after |
|---|---|---|
| 1 | 2 s | `scheduled` |
| 2 | 4 s | `scheduled` |
| 3 | 8 s | `scheduled` |
| 4 | 16 s | `scheduled` |
| 5 | none | `failed` |

A claim whose handler is refused because the Organization was suspended after the claim committed is held back, as LEASE-8 in [leases and fencing](../../architecture/jobs/leases-and-fencing.md) states: it stays `running` with no handler while the suspension lasts, and `payOwed` hands it back with `ReleaseJob` one `Tick` (1 s) after the resume. A server that stops while it holds a claim back forgets it, and the first visit after the resume expires the lapsed lease, which counts the attempt. A claim refused because the Organization is being deleted stays `running` until the sweep deletes its row. A claim is also held back, in another way, when its payload cannot be opened for a cause that is not the job's: the claim's own transaction makes it `scheduled` again with `HoldJob`; the [jobs page](../../architecture/jobs/index.md#failure-modes) sets the two side by side.

`ParkJob` sets `parked` with `park_reason` cut to 500 characters. `DeferJob` sets `scheduled` after `Hold` (30 s), decrements `attempts`, and increments `releases`. When `releases` reaches `MaxHandBacks` (20) the job is parked with a reason that states the number of servers that refused it. `ReleaseJob` sets `pending` and decrements `attempts`. `Retry` sets `pending` with `attempts = 0`.

A kind whose handlers ignore their cancellation leaks goroutines. `runHandler` counts each run that was given up on and has not ended. When `MaxLeaked` (3) runs of one kind are leaked, `runOnce` parks the job with a reason that says the handlers ignored their cancellation (`TestAKindWhoseHandlersIgnoreCancellationIsParkedAfterAFewLeakedRunsWithAMessage`).

### Schedules of the cell

`Registry.Every(name, period, run)` registers a schedule with one row in `kernel.job_schedules`. `period_ms` is at least 1,000 (`MinPeriod`). `Registry.Prefer(name, need)` leaves the schedule to a live server that has the need, as the last refresh of the servers read them. A server without it passes the schedule by (`leftToOthers`) while there is one, and runs it when there is none.

1. Each `Tick`, `fireSchedules` runs `SchedulesDue`, a read of `next_at <= now`.
2. If one is due, `FireSchedules` is one `UPDATE` over up to 100 schedules whose `next_at` has passed and whose `running_until_at` is empty or in the past, selected `FOR UPDATE SKIP LOCKED`. It raises the fence, sets `fired_by`, sets `running_until_at = now + max(scheduleRunLimit, 3 × period)` with `scheduleRunLimit` 1 minute, and sets `next_at` to the first whole period after now: `next_at + (floor(late / period) + 1) × period`.
3. It records `late_ms` and `missed_periods = floor(late / period)`. When the lateness exceeds `lateGrace` (`3 × Tick + 1 s`), `late_reason` is `queue_backed_up` if `last_finished_at >= next_at` (the previous run ended after this one was due), and `server_down` otherwise. The observer's `Late` is called.
4. The server that fired runs the work as a task, with a `Lease` of kind schedule, and calls `FinishSchedule`, which clears `running_until_at` and sets `last_finished_at` for that fence.

A missed period is not run again; it is recorded. Three servers firing the same schedule fire it once per period (`TestThreeSchedulersFireAScheduleOncePerPeriodAndAMissedPeriodSaysWhy`). A run that outlasts its period holds the next firing back, and the next firing says the queue was backed up (`TestARunThatOutlastsItsPeriodHoldsTheNextBackAndTheNextOneSaysTheQueueWasBackedUp`).

### Schedules of each Organization

`Registry.EveryOrganization(kind, period)` and `EveryOrganizationAt(kind, at, zone)` register a kind with a recurring job. `Queue.Subscribe` enqueues the first job with `DedupKey("every")` so an Organization has one waiting job of the kind, and `Unsubscribe` cancels it. When a run ends (succeeded, or failed for good), `enqueueNext` enqueues the next one in the same transaction, unless the handler returned `ErrStopSchedule`.

`nextRun` is the next whole period counted from the epoch, plus a fixed spread for the Organization: `binary.BigEndian.Uint64(org[8:]) % window`, where the window is `min(period / 10, maxJitter)` with `maxJitter` 5 minutes. The spread is the same for one Organization every time, so its runs stay one period apart, and it differs between Organizations, so they do not all run together (`TestEachOrganizationsRunIsMovedByItsOwnFixedSpread`).

A daily schedule `EveryOrganizationAt("HH:MM", zone)` takes the zone from the zone database. Each local calendar day has one run.

| Case | Run |
|---|---|
| The time exists | The first instant of the day whose wall clock reaches the time |
| The clock goes forward past the time | The first instant after the gap |
| The clock goes back over the time | The first of the two |
| The gap reaches the end of the day | The last minute of the day |
| The zone skips the day | No run that day |

The spread of a daily schedule is `dailyJitter`, 1 minute. The zone must be named; `"Local"` and the empty name are refused with `ErrInvalid`. The tests are `TestADailySchedule...` in `schedule_test.go`.

### Singletons

`Registry.Singleton(name, run)` registers work that one server runs at a time. `mind` runs each `Tick` for each singleton:

1. If this server holds it, it renews when `tick % renewEvery == 0`, with `renewEvery = max(Lease / (3 × Tick), 1)`: `RenewSingleton` extends the lease only for the same holder with an unexpired lease.
2. If nobody holds it, `SingletonHeld` reads whether another holder has an unexpired lease. If not, `takeSingleton` runs `LockSingleton` (`FOR UPDATE`, which waits for writers holding `FOR KEY SHARE` under the old fence) and `AcquireSingleton`. The fence grows unless the same holder still has an unexpired lease.
3. The run gets a `Lease` of kind singleton. It must call `Lease.Progress` at least once each `Hang` (5 minutes). A run that does not is canceled and its lease is left to lapse.
4. A run is canceled when renewals fail for `2 × Lease / 3`.
5. `ReleaseSingleton` runs when the run ends.

## State machine

```mermaid
%% alt: State diagram of a singleton lease. It is free, then held by a server with a fence. The holder renews it. If the holder stops renewing, the lease expires and another server acquires it with a larger fence. The holder releases it when its run ends.
stateDiagram-v2
  [*] --> free
  free --> held: "AcquireSingleton: fence + 1"
  held --> held: "RenewSingleton by the holder"
  held --> expired: "no renewal until lease_expires_at"
  expired --> held: "AcquireSingleton by another server: fence + 1"
  held --> free: "ReleaseSingleton"
```

*Figure: A singleton lease is acquired with a larger fence unless the same holder still has an unexpired lease.*

## Transactions and locks

| Statement | Transaction | Lock | Index |
|---|---|---|---|
| `SchedulesDue` | global, read only | none | `job_schedules_next_at_idx` |
| `FireSchedules` | global | `FOR UPDATE SKIP LOCKED` on schedule rows | `job_schedules_next_at_idx` |
| `FinishSchedule` | global | the schedule row | `job_schedules_name_key` |
| `CheckSchedule` | the run's | `FOR KEY SHARE` | `job_schedules_name_key` |
| `SingletonHeld` | global, read only | none | `job_singletons_name_key` |
| `RenewSingleton` | global | the singleton row | `job_singletons_name_key` |
| `LockSingleton`, `AcquireSingleton` | global | `FOR UPDATE` | `job_singletons_name_key` |
| `CheckSingleton` | the run's | `FOR KEY SHARE` | `job_singletons_name_key` |
| `FailJob`, `ParkJob`, `DeferJob`, `ReleaseJob` | the Organization's | the job row, by fence | `jobs_pkey` |

## Concurrent cases

```mermaid
%% alt: Sequence diagram. Server A holds a singleton and its run writes under fence 1 while holding a key-share lock. Server B finds the lease expired and runs LockSingleton, which waits for A's transaction to end. A's transaction ends. B acquires the singleton with fence 2. A's later writes fail the check.
sequenceDiagram
  participant A as Server A (fence 1)
  participant DB as PostgreSQL
  participant B as Server B
  A->>DB: "CheckSingleton FOR KEY SHARE, write"
  B->>DB: "SingletonHeld: lease expired"
  B->>DB: "LockSingleton FOR UPDATE: waits"
  A->>DB: "COMMIT"
  B->>DB: "AcquireSingleton: fence 2"
  A->>DB: "CheckSingleton fence 1: no row"
```

*Figure: A takeover of a singleton waits for the old holder's writer and then raises the fence.*

- `TestATakeoverOfASingletonWaitsForTheWriterUnderTheOldFence` proves the waiting of `LockSingleton`.
- `TestAScheduleIsNotFiredAgainWhileTheOldRunHoldsItsFence` proves a schedule is not fired while the old run holds its fence.
- A deleting Organization's jobs are not claimed. The schedule `tenancy.sweep` (`SweepName`) runs `SweepDeletions` and deletes the rows of an Organization in batches of `sweepBatches` (20) a run (`TestTheSweepScheduleTakesADeletingOrganizationToDeletedWithAllItsJobsGone`).
- A job parked because no server knew its kind is put back by the schedule `jobs.revive` (`ReviveName`), which reads the Organizations whose counts show a parked job and retries up to `reviveBatch` (100) jobs of each a run (`TestAScheduleThatARollbackParkedGoesOnWhenTheNewerBuildIsBack`).

## Complexity and scale

| Quantity | Bound | Constant |
|---|---|---|
| Schedules fired by one statement | 100 | batch in `fireSchedules` |
| Idle cost of an Organization with no job | 0 rows written | `TestAnIdleCellWritesNoJobRowsAndAHourCostsTheSameWithAThousandOrganizations` |
| Statements of an idle singleton | 1 read each `Tick` when held elsewhere | `SingletonHeld` |

## Constants

| Constant | Value | Unit | File |
|---|---|---|---|
| `DefaultMaxAttempts` | 5 | attempts | `queue.go` |
| `Retry.Base` | 2 | s | `queue.go` (`withDefaults`) |
| `Retry.Limit` | 10 | minutes | `queue.go` (`withDefaults`) |
| `Hold` | 30 | s | `queue.go` (`withDefaults`) |
| `MaxHandBacks` | 20 | hand-backs | `run.go` |
| `DefaultMaxLeaked` | 3 | runs | `leak.go` |
| `MinPeriod` | 1 | s | `registry.go` |
| `scheduleRunLimit` | 1 | minute | `server.go` |
| `maxJitter` | 5 | minutes | `schedule.go` |
| `dailyJitter` | 1 | minute | `schedule.go` |
| `DefaultHang` | 5 | minutes | `queue.go` |
| `sweepBatches` | 20 | batches | `sweep.go` |
| `DefaultLease` | 30 | s | `queue.go` |
| `MaxTxTimeout` | 20 | s | `registry.go` |
| `MaxLongTimeout` | 1 | hour | `registry.go` |
| `RecordTimeout` | 10 | s | `registry.go` |
| `abandonGrace` | 30 | s | `kernel/data/tx.go` |

## Errors

| Error | Meaning | Caller action |
|---|---|---|
| `ErrStopSchedule` | A handler returns it to end the schedule of its Organization. | Return it only to end the schedule. |
| `ErrNotPeriodic` | `Subscribe` names a kind that has no schedule of its own for each Organization. | Register the kind with a period. |
| `ErrHung` | Reported to the `Observer` when a singleton's run showed no progress for `Hang`. | Call `Lease.Progress` in the run, or raise `Hang`. |
| `ErrIgnoredStop` | Reported to the `Observer` by `Stop` when work of the cell did not end when told to. | Make the work honor its context. |
| `ErrDuplicateName` | A schedule, singleton or kind name was registered twice. | Use a unique name. |
| `ErrInvalid` | A name is empty or too long, a payload is not JSON, a period is below `MinPeriod`, or a time of day or zone is not valid. | Correct the argument. |

## Tests

| Test | Proves |
|---|---|
| `TestAFailedJobWaitsForItsBackOffAndIsFailedForGoodAfterItsLastAttempt` | The delay table and the final state. |
| `TestAPoisonJobDoesNotBlockTheJobsBesideItAndItsErrorIsBounded` | A failing job does not block others, and its error is cut. |
| `TestAJobOfAnUnknownKindOrVersionIsHandedBackForAnotherServerAndParkedWithAReasonWhenNoneCanRunIt` | Hand-backs and parking. |
| `TestADedupKeyHoldsOneWaitingJobPerOrganizationAndKind` | One waiting job for a key. |
| `TestOneServerRunsASingletonAndAnotherTakesOverWhenItsLeaseEnds` | Takeover. |
| `TestASingletonThatShowsNoProgressIsCancelledAndNotRenewedAndAnotherServerTakesOver` | `Hang`. |
| `TestThreeSchedulersFireAScheduleOncePerPeriodAndAMissedPeriodSaysWhy` | One firing a period, with the late reason. |
