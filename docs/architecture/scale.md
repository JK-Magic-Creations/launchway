---
title: "Scale"
level: architecture
status: exists
question: "What is per cell, what bounds are asserted and what is not?"
---

# Scale

**Question.** What is per cell, what bounds are asserted and what is not?

**Up:** [Scale model](../concepts/scale-model.md)  
**Down:** [Limits](../reference/limits.md)

A **bound** on this page is a property that a test fails when it is broken. A **recorded figure** is a number from a benchmark or a log line that no test compares with anything. The sections keep the two apart. The column "Where" names the branch that holds the test: `main` or `api`.

## The cell

A cell is made from `core.Config` in `kernel/tenancy/internal/core/cell.go`, which has four fields: `Name`, `Pool`, `ReadPool` and `Clock`. `New` refuses a configuration without a pool, a name in the grammar of a slug (at most 40 characters), or a clock.

| Per cell | Where it is defined |
|---|---|
| One PostgreSQL database, with the three logins | `data.Open`, `CheckApplicationLogin` |
| A write pool (application login) and an optional read pool (read login) | `core.Config.Pool`, `core.Config.ReadPool` |
| The rows of `kernel.organizations` whose `home_cell` is the cell's name | `0002_organizations.sql`, index `organizations_home_cell_id_idx` |
| The tables of the job queue and the servers that claim from them | `kernel.jobs` (walled), `kernel.job_orgs`, `kernel.job_servers` (global) |
| The in-memory state of each API server: rate-limit tables, streams in flight | `api.NewTokenBucket`, on `api` |

```mermaid
%% alt: A cell holds the Organizations of its home_cell, their walled job rows, and the global Round and server tables.
erDiagram
  ORGANIZATIONS ||--o{ JOBS : "org_id"
  ORGANIZATIONS ||--o| JOB_ORGS : "organization_id"
  ORGANIZATIONS {
    uuid id PK
    text slug
    text state
    text home_cell
  }
  JOBS {
    uuid org_id PK
    uuid id PK
    text state
    bigint fence
  }
  JOB_ORGS {
    uuid organization_id PK
    bool is_ready
    bool is_full
    int4 weight
  }
  JOB_SERVERS {
    uuid id PK
    text name
    bool is_saturated
  }
```

*Figure: Within one cell, `kernel.jobs` is walled by `org_id`, and `kernel.organizations`, `kernel.job_orgs` and `kernel.job_servers` are global tables.*

An Organization that lives in another cell is refused. The door compares `home_cell` with the cell's own name and returns `ErrNotHere`, and `NotHereError.HomeCell` carries the name of the cell that does serve it. `TestAnOrganizationOfAnotherCellIsNotServedHere` holds this.

```mermaid
%% alt: A cell serves an Organization only when its home_cell equals the cell's name, and otherwise refuses with the name of the home cell.
flowchart TB
  Q["tenancy.InOrg for an Organization"] -- "cell check" --> H{"home_cell equals the cell's Name?"}
  H -- "yes" --> S{"state allows the access?"}
  H -- "no" --> N["ErrNotHere with HomeCell"]
  S -- "yes" --> R["transaction bound, function runs"]
  S -- "no" --> G["ErrSuspended or ErrGone"]
```

*Figure: The cell check comes before the state check, so the state of an Organization of another cell never admits a call.*

## Asserted bounds

Each row is a test that fails when the value is exceeded. A value is the one in the test source.

| Bound | Value | Test | Where |
|---|---|---|---|
| Every query that lists or finds Organizations reads through an index at 200,000 Organizations (a twentieth suspended). | No sequential scan; discarded rows at most 10 times the rows returned plus 100. | `TestEveryListQueryUsesAnIndexAtTwoHundredThousandOrganizations` in `kernel/tenancy/internal/core/plan_test.go` | `main` |
| The same when 19 of 20 Organizations are deleted. | The same bounds. | `TestEveryListQueryStillUsesAnIndexWhenMostOrganizationsAreDeleted` | `main` |
| The claim path reads only indexes with 1,000,000 queued jobs in 10,000 Organizations (100 each). | No sequential scan; at most 200 discarded rows in each statement. | `TestTheClaimPathUsesOnlyIndexesWithAMillionQueuedJobs` in `kernel/jobs/operate/scale_test.go` | `main` |
| Organizations of 10 jobs finish while one Organization holds 100,000 jobs. | 99 Organizations of 10 jobs finish within 5,000 claims; the large Organization runs at most 20 jobs meanwhile. | `TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs` in `fairness_test.go` | `main` |
| Added servers add no visits for the same work. | With 1, 2, 4 and 8 servers sharing 32 workers, 999 Organizations of 10 jobs beside the 100,000-job Organization cost at most 1.25 times the single server's visits; at most 15% of visits find the Organization held; at most 15% find nothing. | `TestSmallOrganizationsFinishAsFastOnManyServersWhileOneHoldsAHundredThousandJobs` in `servers_test.go` | `main` |
| One busy Organization is served in few trips by 32 workers. | For 20,000 jobs: at most one claim per four jobs, at most one trip per two jobs, at most a quarter of the claims find the Organization held. | `TestOneBusyOrganizationIsServedWithFewTripsToTheDatabaseForEachJobByThirtyTwoWorkers` | `main` |
| A turn of the Round costs the same after 50,000 turns with a transaction held open. | The cheapest of the last five segments of 1,000 turns takes at most three times the cheapest of the first five, plus 50 ms; the Round's rows are written in at most 12 of 48 segments. | `TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen` in `bloat_test.go` | `main` |
| A saturated server's ready Organizations are served at the idle server's ordinary rate. | 10,000 ready Organizations are reached in at most 10,000 / 8 + 5 batches (8 Organizations to a batch). | `TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate` in `saturation_test.go` | `main` |
| An Organization ready in a busy server's part is visited by another server. | Within `stealEvery` (4) batches of the other server. | `TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches` in `wakes_test.go` | `main` |
| An old wake behind the walk of old wakes is applied. | Within `staleRestart` (4) sweeps. | `TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps` | `main` |
| The backlog of count changes stays bounded while 10,000 Organizations change jobs. | Fewer than one waiting change per Organization, not growing over the run. | `TestTenThousandOrganizationsChangingForThirtySecondsLeaveABoundedBacklogOfChanges` in `fold_test.go` | `main` |
| An idle cell writes no job rows, and an hour of idling costs the same with 1,000 more Organizations. | One peek and one look at the schedules each minute, no other Round. | `TestAnIdleCellWritesNoJobRowsAndAHourCostsTheSameWithAThousandOrganizations` in `server_test.go` | `main` |
| Reading the counts never touches `kernel.jobs`. | The count read uses `kernel.job_counts` only. | `TestReadingTheCountsNeverTouchesTheJobsTable` | `main` |
| Each of the limiter's five tables holds at most `MaxKeys` keys, rounded up to its 64 shards. | The test bounds one table of 64 keys. | `TestOnlyAKeyThatOwesNothingIsForgottenAndTheTableIsBounded` in `limiter_test.go` | `api` |
| A limiter call costs a bounded number of steps whatever the table holds. | At 20,000 and at 200,000 keys a call takes at most 32 steps, and the worst run is within 1.5 times the best. | `TestACallCostsABoundedNumberOfStepsHoweverManyKeysAreTracked` | `api` |
| The memory one evaluation allocates and holds is bounded by multiples of its ceiling. | At the default limits the ceiling is 18,612,224 bytes; the allocation of a worst run is at most three times it and the live heap at most `HeapFactor` (2) times it. | `TestARunAllocatesUnderTheCeiling`, `TestTheLiveHeapOfARunStaysUnderTheCeiling` in `bounds_time_test.go` | `main` |

The memory tests return early under the race detector, so the plain run of the package holds the bound and the race run does not check it.

## Per-operation cost

| Operation | Cost | What asserts it |
|---|---|---|
| `InOrg` | One transaction: bind, check before commit, one state lock. | `TestTheDoorShowsAnOrganizationOnlyItsOwnRows`; the cost against a bare transaction is a recorded figure. |
| List Organizations | A keyset walk on `(home_cell, id)` or `(home_cell, state, id)`, one page at a time. | The plan tests above. |
| Sweep of a deleting Organization | One indexed delete per batch of `data.BulkChunk` (1,000) rows, the Organization's own row last. | `TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast` |
| Claim of jobs | Reads through indexes only; a visit claims as many jobs as workers are free. | The claim-path plan test and the busy-Organization test above. |
| Rate-limit decision | One lookup, one insertion, at most `evictLooks` (8) keys looked at, in one of 64 shards. | The limiter step test above. |
| Expression evaluation | Priced in steps by the cost model; bounded by `CheckCost`, `RunCost` and `MemoryBytes`. | `TestCheckTimeLimitsRefuse`, `TestRunTimeLimitsStop` |

## What no test asserts

| Quantity | State |
|---|---|
| Latency of a request or of a transaction | Not asserted. `BenchmarkSmallTransaction` in `kernel/data/cost_test.go` and the `BenchmarkDoor...` functions in `kernel/tenancy/internal/core/bench_test.go` report it. |
| Jobs a second | Not asserted. `make bench-jobs` prints it; the recorded figures are in `kernel/jobs/operate/testdata/bench-figures.txt`. The tests count trips and visits instead. |
| Time of the limiter at a million keys | Not asserted. `BenchmarkTheLimiterAtAMillionKeys` reports the time per call for a first and a second million of keys; `make bench-api` runs it. |
| How long servers take to finish the work of the server test | Logged, not asserted. |
| The number of Organizations a cell holds | No code caps it. The plan tests cover 200,000 and the claim test 10,000 with queued jobs. |
| A deployment with more than one cell | No test runs two cells against two databases. |
| The size of the connection pool | A default of 10 (`DefaultMaxConns`); no test derives it from load. |

A recorded figure is true of one machine on one day. A bound that counts rows, claims, trips or bytes holds on every machine; the turn-cost bound compares times within one run.

## Next

More than one cell per installation is not built. The code keeps the seam: `home_cell` on each Organization, `ErrNotHere` and `NotHereError.HomeCell`. Nothing routes a request to the cell named. How an Organization is assigned to a cell and how a caller is sent there are undecided.
