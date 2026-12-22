---
title: "Fairness: architecture"
level: architecture
status: exists
question: "How are Organizations served fairly across workers and servers?"
---

# Fairness: architecture

**Question.** How are Organizations served fairly across workers and servers?

**Up:** [Job queue](index.md)  
**Down:** [Leases and fencing](leases-and-fencing.md) · [Servers and saturation](../../internals/jobs/servers-and-saturation.md) · [Wakes and folds](../../internals/jobs/wakes-and-folds.md) · [Jobs API](../../reference/jobs-api.md)

## Problem and scope

Workers are shared by every Organization of a cell, and several servers run workers on the same database. An Organization with 100,000 waiting jobs must not delay one with ten. A server whose workers are all busy must not leave its Organizations unserved. A request must not make the claim path wait.

This page covers the **Round** (`kernel.job_orgs`), turns, weights, wakes, the parts of the Round that servers share, saturation and the counts. A server is a **Saturated server** when every worker has been busy at two samples in a row.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| FAIR-1 | Small Organizations finish while one Organization holds 100,000 jobs. | A visit claims one job when other Organizations wait in the pass. | `TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs` |
| FAIR-2 | With 2, 4 or 8 servers the visits for the same jobs are at most 1.25 times those of one server. | Parts of the Round by bucket; a server with an empty part reads the whole Round. | `TestSmallOrganizationsFinishAsFastOnManyServersWhileOneHoldsAHundredThousandJobs` |
| FAIR-3 | The Organizations ready in a saturated server's part are served at the free server's ordinary rate. | Saturated servers are left out of the parts. | `TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate` |
| FAIR-4 | A request never blocks the claim path. | Enqueue inserts only (JOB-5); the lock table below. | `TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak` |
| FAIR-5 | A lost wake delays an Organization and never loses it. | Every wake is also found by an indexed scan, and each Organization has its own `due_at`. | `TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps` |
| FAIR-6 | A turn of the Round costs the same after 50,000 turns with a transaction held open. | A turn writes nothing. | `TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen` |
| FAIR-7 | An Organization with a limit of one runs one job after another at the handler's pace. | The end of a job wakes its Organization by the limit as it is then. | `TestAnOrganizationWithALimitOfOneRunsOneJobAfterAnotherAtTheHandlersPace` |
| FAIR-8 | A server claims no job that needs what it does not have, and is not brought back for it; a server that has it is woken at once. | The needs of the job, of the Round row and of the wake (see [What a server has](#what-a-server-has)). | `TestAServerClaimsOnlyTheJobsItCanRun`, `TestNoJobWaitsLongForTheOnlyServerThatCanRunIt` |

## Components

| Component | Home | Role |
|---|---|---|
| `kernel.job_orgs` | migration `0005_jobs.sql` | One row for each Organization that has work: `is_ready`, `is_full`, `due_at`, `weight`. |
| `kernel.job_wakes` | same | Inserted rows that say an Organization changed. |
| `kernel.job_servers` | same | One row for each server: `name`, `seen_at`, `is_saturated`. |
| `kernel.job_counts`, `kernel.job_count_changes` | same | The folded counts and the unfolded changes. |
| `claim.go` | `kernel/jobs/operate` | `takeTurns`, `claimIn`. |
| `wakes.go`, `counts.go`, `peers.go` | same | Wake sweeps, folds, peers. |

## Mechanism

### The Round

`is_ready` says the Organization has a pending job and room under its limit. `is_full` says it is at its limit. `due_at` is the time the Organization needs to be looked at again without a wake: the next scheduled job, the end of the next lease, or `FullRecheck` (5 s) when it is at its limit. `weight` is the Organization's running-job limit (1 to 1,000,000; written by `SettleOrganization`; 20 by default).

A **turn** reads the Round and writes nothing, except when an Organization's `due_at` has passed (`PromoteDueOrganizations`). `NextOrganizations` returns at most `batchSize` (8) ready Organizations after the server's cursor in id order, and `FirstOrganizations` fills the rest from the start of the Round. An Organization appears `min(max(weight / 20, 1), 8)` times in a batch (`turnsOf`), so an Organization with a larger limit gets more turns, and no Organization gets more than eight of the eight places.

### A visit

A visit takes the Organization's row of the Round `FOR UPDATE SKIP LOCKED`. If the row is held, the visit returns nothing and the pass moves on. When other Organizations wait in the pass, a visit claims one job. When the Organization is alone in the pass, the worker reserves the free workers and claims up to `maxClaimBatch` (32) jobs, bounded by the limit. Only one visit at a time works on one Organization on one server, and the workers that did not get it wait at most `handWait` (10 ms) for the jobs it hands over.

```mermaid
%% alt: Sequence diagram. Two servers each take their own part of the Round and visit different Organizations. A third batch of each is a steal read of the whole Round. When two visits meet on one Organization, the second finds the row held and moves on.
sequenceDiagram
  participant S1 as Server 1
  participant DB as PostgreSQL
  participant S2 as Server 2
  S1->>DB: "RegisterServer, LiveServers: rank 0 of 2"
  S2->>DB: "RegisterServer, LiveServers: rank 1 of 2"
  S1->>DB: "NextOrganizations: buckets of part 0"
  S2->>DB: "NextOrganizations: buckets of part 1"
  S1->>DB: "LockOrganization A SKIP LOCKED: claims"
  S2->>DB: "every 4th batch: steal read of the whole Round"
  S2->>DB: "LockOrganization A SKIP LOCKED: held, none"
  S2->>DB: "LockOrganization B SKIP LOCKED: claims"
```

*Figure: Two servers visit different parts of the Round, and a visit that meets a held row moves on without waiting.*

### Parts and the rank

Each server writes its row in `kernel.job_servers` every `PeerEvery` (5 s) and reads the servers seen within `3 × PeerEvery`. The saturated servers are left out unless every server is saturated. The server's rank is its index by name among the rest. The Organizations of part `k` of `n` are those whose bucket (the last hex digit of the Organization id, 16 buckets) modulo `n` is `k`. A server whose name is not in the list takes the whole Round as rank 0 of 1. A server whose part is empty reads the whole Round. One batch in `stealEvery` (4) is a read of the whole Round from a random place. An Organization ready in a busy server's part is therefore visited by another server within `stealEvery` batches for each `batchSize` (8) Organizations ready ahead of it. The test asserts four batches with two ready (`TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches`).

### Saturation

```mermaid
%% alt: State diagram of a server. A free server becomes saturated after two samples in a row with every worker busy. A saturated server becomes free after two samples in a row with a free worker. A single sample does not change the state.
stateDiagram-v2
  [*] --> free
  free --> saturated: "2 samples in a row, every worker busy"
  saturated --> free: "2 samples in a row, a worker free"
  free --> free: "any other sample"
  saturated --> saturated: "any other sample"
```

*Figure: A server changes state only after two samples in a row, so it does not flap.*

A sample is taken each `PeerEvery` and written in the same refresh as the server's row (`saturationSamples` = 2). The other servers read the flag at their next refresh. The parts move at most one `PeerEvery` after the second sample. A saturated server's part therefore reaches the others within three periods of every worker becoming busy: up to one for the first sample, one for the second and one for the others to read it.

```mermaid
%% alt: Sequence diagram. Server 1 has every worker in a long job. Two samples one period apart mark it saturated. Server 2 reads the flag at its next refresh, takes the whole Round as rank 0 of 1, and serves the Organizations that were in the part of server 1.
sequenceDiagram
  participant S1 as Server 1 (busy)
  participant DB as PostgreSQL
  participant S2 as Server 2
  S1->>DB: "refresh: sample 1, every worker busy"
  S1->>DB: "refresh: sample 2, is_saturated = true"
  S2->>DB: "refresh: LiveServers"
  DB-->>S2: "server 1 saturated"
  S2->>S2: "useShare(0, 1): the whole Round"
  S2->>DB: "NextOrganizations: ready Organizations of both parts"
```

*Figure: When a server marks itself saturated, the others take its part of the Round at their next refresh.*

### What a server has

The servers of a cell share one queue and need not be alike: the repositories of the platform's Git server are on the disk of the Git role alone. A kind names the one thing it **needs** of the server that runs it (`KindOptions.Needs`), and a server says what it **has** (`Config.Has`), asked anew at every claim, so a server whose disk is still being checked begins to claim when the check ends. A server claims only what it can run. It does not claim a job and hand it back, so a job uses no attempt and waits no back-off for having met the wrong server.

- The job row says what it needs, and the claim reads only what the server can run, through an index for each case. A backlog of a million jobs of another server costs a claim nothing.
- An Organization is before every server when a job any server can run is ready, and before the servers that have what the others need when such a job is. A server never visits an Organization for jobs it cannot run.
- The servers that have something look for new jobs that need it every `needPoll` (200 ms), whichever server's bucket the wake is in, and wake their idle workers.
- The live servers that have the same thing share the Organizations whose jobs need it by the same parts and steal batches as the Round.
- When no live server has what ready jobs need, they wait, with all their attempts. `View.Unserved` names what is missing, for how many Organizations and since when, and the server logs it as a warning after a minute and again every ten minutes.
- A server of an older build does not say what it has. It ignores needs, as it always did: it may claim a job it cannot run and retry it. While one is alive, an Organization whose jobs all need something is due for a look every second, so the older server finds it too. A job an older build made says nothing about its need: the first server that claims it and cannot run it writes the need into the row and gives it on at once, and the attempt does not count.

### Wakes

An Organization is put in the Round by a wake. A request inserts a wake with the job. A job that ends wakes its Organization by the limit as it is then, in its own transaction when the Round row is free, and by a wake row when it is held. Wake tasks, four to each server and none of which runs a handler, apply the wakes of the server's own buckets. A server whose workers are all in long jobs still applies the wakes of its part (`TestAServerWhoseOnlyWorkerIsInALongJobStillAppliesTheWakesOfItsPart`).

### Counts and folds

Statement triggers on `kernel.jobs` add one row to `kernel.job_count_changes` for each Organization and statement. Fold tasks add the rows into `kernel.job_counts` in one repeatable-read transaction under a skip lock on the counts row. A read of the operator view adds the folded counts and the unfolded changes, so the answer is exact at any moment and does not read the jobs (`TestReadingTheCountsNeverTouchesTheJobsTable`).

### Locks

A request inserts rows and locks only the job rows it changes with cancel and retry, which the claim skips. Every lock of the claim, wake, fold and schedule paths is `SKIP LOCKED`, so a held row is passed over and revisited within the bounds below. The lock of each statement, who else may hold it and what a caller finds when it is held are in the table of [Claim path](../../internals/jobs/claim-path.md#transactions-and-locks).

## Data model

The Round, the wakes and the counts are global tables keyed by Organization id. A trigger lets a bound transaction write only its own Organization's row (JOB-9). Their columns are in the [data model of the job queue](index.md#data-model).

## Failure modes

| Failure | Error | Result | Bound | Test |
|---|---|---|---|---|
| A server is killed | None | Its leases run out; the others take its part. | At most `4 × PeerEvery` after its last refresh, derived and not asserted in seconds, and the lease | `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` |
| A server saturates | None | The others take its part at their next refresh. | Two samples and one refresh, derived | `TestAServerIsSaturatedAfterTwoFullSamplesAndFreeAfterTwoFreeOnes` |
| A Round row is held by a request or a visit | None; the row is skipped | The visit moves on. | The revisit table | `TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches` |
| Many wakes for one held Organization | None | Each read is bounded; the walk passes the Organization at once. | 256 rows a read | `TestAHundredThousandHeldWakesDoNotKeepAnotherOrganizationsOldWakeFromBeingApplied` |
| No live server has what a job needs | None; `View.Unserved` and a warning in the log | The job waits and uses no attempt. | Until a server that has it is there; then `needPoll` | `TestJobsNoServerCanRunWaitAndAreToldByName`, `TestAServerThatGetsWhatItLackedClaimsThen` |
| A count backlog | None; the report is capped | Fold tasks grow from two to eight while behind. | `backlogCap` 100,000 for the report | `TestTenThousandOrganizationsChangingForThirtySecondsLeaveABoundedBacklogOfChanges` |

## Limits

The constants of the batches, wakes and folds are in the tables of [Claim path](../../internals/jobs/claim-path.md#constants) and [Wakes and folds](../../internals/jobs/wakes-and-folds.md#constants), and the scale tests are in [Claim path](../../internals/jobs/claim-path.md#complexity-and-scale).

### Revisit bounds

Every row skipped or unapplied signal is visited again within a bound. This table holds all of them.

| Signal | Applied by | Bound | Constant | Test |
|---|---|---|---|---|
| A wake whose Round row was held | The next sweep of the server that owns its bucket | One `Poll` (1 s) and `wakeBackoff` (10 ms) | `DefaultPoll`, `wakeBackoff` | `TestAnOrganizationWhoseOldWakesCannotBeAppliedDoesNotHideTheOthers` |
| A wake in the bucket of a busy or dead server | Any server, once the wake is older than four polls | Four polls plus one pass | `staleWakes` = 4 | `TestTheWakeOfAnOrganizationInThePartOfABusyServerIsAppliedByAnotherServerOnceItIsOld` |
| An old wake of one of the first 256 Organizations that have wakes | The walk of old wakes, restarted from the start every fourth sweep | Four sweeps | `staleRows` = 256, `staleRestart` = 4 | `TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps` |
| An old wake of another Organization | The walk, 256 Organizations a sweep from where it stopped | At most (Organizations with wakes) / 256 sweeps | `staleRows` = 256 | `TestAHundredThousandHeldWakesDoNotKeepAnotherOrganizationsOldWakeFromBeingApplied` (applied within 2 sweeps) |
| An Organization ready in a saturated server's part | Another server, after the parts move | Derived from two samples and one refresh; the test asserts batches and not seconds | `saturationSamples` = 2, `PeerEvery` = 5 s | `TestAServerIsSaturatedAfterTwoFullSamplesAndFreeAfterTwoFreeOnes`, `TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate` |
| An Organization ready in a busy server's part | A steal batch of another server | `stealEvery` batches for each `batchSize` Organizations ready ahead; four batches with two ready in the test | `stealEvery` = 4 | `TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches` |
| The part of a killed server | The others, once its row is older than the live window | At most `4 × PeerEvery` after its last refresh (the live window of `3 × PeerEvery` and the next refresh of the others), derived and not asserted in seconds; its wakes by the stale rule above | `PeerEvery` | `TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact` |
| The row of a killed server | Any live server | `10 × PeerEvery` (50 s) | `forgetServersAfter` = 10 | `TestTheRowsOfKilledServersAreRemovedByTheServersThatLive` |
| The wakes of a suspended Organization | Paid once; the Organization is parked | `Hold` (30 s) after resume | `Hold` | `TestTheWakesOfASuspendedOrganizationArePaidOnceAndResumingFindsItsJobs`, `TestAParkOfAnOrganizationThatHasResumedKeepsItsWakes` |
| A wake for a job that needs something | A server that has it, whichever bucket the wake is in | 200 ms and the time to apply it | `needPoll` | `TestNoJobWaitsLongForTheOnlyServerThatCanRunIt` |
| An Organization whose ready jobs all need something no live server has | Any server, when the row is due | A minute; a second while a server of an older build is alive | `lookAgainAlone`, `lookAgainSilent` | `TestAnOlderBuildFindsTheJobsThatNeedSomething` |
| The end of a job | The job's own transaction, by the limit as it is then | At once | `ended` in `run.go` | `TestAJobThatEndsOnAnotherServerThanTheOneHoldingTheOrganizationPutsItBackInTheRoundAtOnce`, `TestLoweringAnOrganizationsLimitDoesNotLoseTheWakeWhenTheJobsThatKeptItFullEnd` |
| An Organization with no wake | Its own `due_at`: the next scheduled job, the end of a lease, or the recheck | `FullRecheck` (5 s) at a limit | `FullRecheck` | `TestAnOrganizationWithALimitOfOneRunsOneJobAfterAnotherAtTheHandlersPace` |
| Unfolded count changes | The fold tasks | `FoldEvery` (1 s) after a pass that emptied the backlog, at once after one that did not | `DefaultFoldEvery` | `TestTenThousandOrganizationsChangingForThirtySecondsLeaveABoundedBacklogOfChanges` |

## Trade-offs

| Decision | Rejected | Cost accepted |
|---|---|---|
| Turns in proportion to the limit of an Organization. | Turns in proportion to the backlog, so a large backlog would take them all. | A visit claims one job when others wait, which costs one trip for each job in a mixed pass. A visit that is alone claims up to 32. |
| Parts of the Round by the last hex digit of the Organization id. | One shared read of the whole Round by every server. | With 16 buckets, a cell of more than 16 servers gives some servers an empty part, and those read the whole Round. |
| Needs in the job, the wake and the Round row. | A server that claims any job and hands back what it cannot run after a wait: with two servers every try is a coin toss, and the waits double. | Two partial indexes of ready jobs in place of one, and a claim that merges two reads. |
| A steal batch as a second route. | Relying on parts alone. | Its bound depends on how many Organizations are ready ahead, so the saturation bound does not rely on it. |

## Verification

The tests are listed in the invariants and in the revisit table. They count visits, claims, trips and sweeps and do not assert seconds, so a loaded machine does not change a result. The scale tests are described once, in [Claim path](../../internals/jobs/claim-path.md#complexity-and-scale).

## Known limits

- The time to serve a saturated server's part is derived from the sample and refresh intervals, and the test asserts batches and not seconds.
- With more servers than buckets (16) some servers always read the whole Round.
