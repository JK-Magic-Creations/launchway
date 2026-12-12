# Job queue: internals

<Status s="review" />

This page documents the mechanisms: tables, statements, algorithms, constants and errors, as they are on the `jobs` branch. Paths are relative to the repository root. For the shape of the system, read [Architecture](../architecture/job-queue.md) first; for the idea, [Concepts](../concepts/job-queue.md). The public API is listed in the [jobs reference](../reference/jobs.md).

## Source map

| Path | Contents |
|---|---|
| `kernel/data/migrations/0005_jobs.sql` | All tables, indexes, triggers and storage settings. |
| `kernel/jobs/queries/jobs.sql` | Statements that run bound to one Organization (generated into `kernel/jobs/internal/jobsdb`). |
| `kernel/jobs/claimqueries/claim.sql` | Statements that run bound to none (generated into `kernel/jobs/internal/claimdb`). |
| `kernel/jobs/jobs.go` | The module-facing surface and its constants and errors, re-exported from `operate`. |
| `kernel/jobs/operate/queue.go` | `Config`, defaults, `NewQueue`, `Enqueue`, `EnqueueMany`, options. |
| `kernel/jobs/operate/claim.go` | The round (`takeTurns`), wakes, the visit (`claimIn`), lease expiry, promotion, settling. |
| `kernel/jobs/operate/run.go` | `Lease`, `Fenced`, the run, completion, failure, hand-back, parking, the heartbeat. |
| `kernel/jobs/operate/registry.go` | Kinds, versions, timeouts, schedules, singletons. |
| `kernel/jobs/operate/sweep.go` | `SweepDeletions` and the schedule `tenancy.sweep`. |
| `kernel/jobs/operate/errors.go` | The error catalog. |
| `kernel/wait/wait.go` | `Backoff` and `Jitter`. |

## Schema

```mermaid
%% alt: Entity relationship diagram of the job tables. The jobs table is keyed by organization and job id. The job_orgs, job_counts, job_wakes and job_count_changes tables are keyed by or refer to an Organization id by value. Schedules, singletons and servers are standalone tables keyed by name.
erDiagram
  ORGANIZATION ||--o{ JOBS : "org_id"
  ORGANIZATION ||--o| JOB_ORGS : "organization_id"
  ORGANIZATION ||--o| JOB_COUNTS : "organization_id"
  ORGANIZATION ||--o{ JOB_WAKES : "organization_id"
  ORGANIZATION ||--o{ JOB_COUNT_CHANGES : "organization_id"
  JOBS {
    uuid org_id PK
    uuid id PK
    text topic
    int4 payload_version
    bytea payload
    text state
    int4 priority
    timestamptz run_at
    text dedup_key
    int4 attempts
    int4 releases
    int4 max_attempts
    bigint timeout_ms
    bigint fence
    timestamptz lease_expires_at
    text leased_by
    text last_error
    text park_reason
  }
  JOB_ORGS {
    uuid organization_id PK
    bool is_ready
    bool is_full
    timestamptz due_at
    int4 weight
  }
  JOB_WAKES {
    uuid id PK
    uuid organization_id
    bool is_ready
    bool is_full_clear
    timestamptz due_at
  }
  JOB_COUNTS {
    uuid organization_id PK
    bigint scheduled
    bigint pending
    bigint running
    bigint failed
    bigint parked
    timestamptz oldest_ready_at
  }
  JOB_COUNT_CHANGES {
    uuid id PK
    uuid organization_id
    bigint pending
    timestamptz joined_oldest_at
    timestamptz left_oldest_at
    timestamptz changed_at
  }
  JOB_SERVERS {
    uuid id PK
    text name UK
    timestamptz seen_at
  }
  JOB_SCHEDULES {
    uuid id PK
    text name UK
    bigint period_ms
    timestamptz next_at
    bigint fence
    timestamptz running_until_at
    text late_reason
  }
  JOB_SINGLETONS {
    uuid id PK
    text name UK
    text holder
    bigint fence
    timestamptz lease_expires_at
  }
```

*Figure: The tables created by migration `0005_jobs.sql`, in schema `kernel`. The Organization relationships are by value: no foreign keys. `JOB_SERVERS`, `JOB_SCHEDULES` and `JOB_SINGLETONS` are standalone.*

| Table | Walled | Purpose |
|---|---|---|
| `kernel.jobs` | Yes, `SELECT kernel.wall('kernel.jobs')` | One row per waiting, running or stuck job. A finished job is deleted. |
| `kernel.job_orgs` | No (trigger `job_orgs_bound`, which runs the shared function `kernel.job_orgs_bound()`) | The round: one row per Organization that has work. `is_ready`, `is_full`, `due_at`, `weight` (check 1 to 1,000,000, default 20). |
| `kernel.job_wakes` | No (trigger `job_wakes_bound`) | Insert-only signals that an Organization has work or that a job at its limit ended. |
| `kernel.job_servers` | No | One row per live server: `name` (unique) and `seen_at`. |
| `kernel.job_counts` | No (trigger `job_counts_bound`) | Folded counts of jobs by state per Organization, and `oldest_ready_at`. |
| `kernel.job_count_changes` | No (trigger `job_count_changes_bound`) | Insert-only deltas of the counts, written by statement-level triggers on `kernel.jobs`. |
| `kernel.job_schedules` | No | One row per schedule of the installation: `period_ms >= 1000`, `next_at`, `fence`, lateness fields. |
| `kernel.job_singletons` | No | One row per singleton: `holder`, `fence`, `lease_expires_at`. |

Constraints on `kernel.jobs`: primary key `(org_id, id)`; `jobs_state_check` (the five states); `topic` 1 to 100 characters; `payload_version >= 1`; `octet_length(payload) <= 65536`; `max_attempts >= 1`; `attempts >= 0`; `timeout_ms > 0`; `dedup_key` 1 to 200 characters when set; `last_error` at most 2,000; `park_reason` at most 500; `jobs_lease_check` (a running job has `lease_expires_at`).

Indexes on `kernel.jobs` (all partial, all led by `org_id`):

| Index | Columns | Where | Serves |
|---|---|---|---|
| `jobs_org_id_priority_run_at_id_idx` | `(org_id, priority DESC, run_at, id)` | `state = 'pending'` | The claim: the first entries, with no filter and no sort. |
| `jobs_org_id_run_at_idx` | `(org_id, run_at)` | `state = 'scheduled'` | Promotion and the next due time. |
| `jobs_org_id_lease_expires_at_idx` | `(org_id, lease_expires_at)` | `state = 'running'` | Lease expiry and the running count. |
| `jobs_org_id_topic_dedup_key_key` (unique) | `(org_id, topic, dedup_key)` | `dedup_key IS NOT NULL AND state IN ('scheduled','pending')` | Deduplication. |
| `jobs_org_id_id_idx` | `(org_id, id)` | `state IN ('failed','parked')` | `Stuck`. |

Indexes on the round: `job_orgs_ready_organization_id_idx` on `(organization_id) WHERE is_ready`, and `job_orgs_due_at_idx` on `(due_at) WHERE NOT is_ready`. The tables that are written continuously set `fillfactor` (80 for `jobs`, 70 for `job_orgs`, `job_counts` and `job_count_changes`, 50 for servers, schedules and singletons, 100 for `job_wakes`) and an aggressive autovacuum threshold, so pages keep room for updates and dead rows are removed after a few hundred rather than a fraction of the table.

## The claim path in SQL

The claim path reads the round with no Organization bound, then works inside a transaction bound to one Organization.

**Choosing whose turn it is** (`NextOrganizations`, `claimdb`). Servers walk the Organizations that are ready in id order from where they stopped:

```sql
SELECT r.organization_id, r.weight FROM kernel.job_orgs r
WHERE r.is_ready
  AND r.organization_id > @after::uuid
  AND (position(substring(r.organization_id::text from 36 for 1)
       in '0123456789abcdef') - 1) % @parts::int = @part::int  -- this server's share
ORDER BY r.organization_id
LIMIT 8;                                                      -- batchSize
```

Nothing is written, so a turn adds no row version. `FirstOrganizations` wraps around at the end. `turnsOf` adds an Organization to the batch `min(max(weight / 20, 1), 8)` times.

**Taking the Organization** (`LockOrganization`, `jobsdb`):

```sql
SELECT weight FROM kernel.job_orgs
WHERE organization_id = @org_id FOR UPDATE SKIP LOCKED;  -- no row: held or absent, leave it
```

**Claiming** (`ClaimJobs`, abbreviated). The batch is found first as a list, so the update reads those rows by key and never the Organization's whole set of waiting jobs:

```sql
UPDATE kernel.jobs SET
  state = 'running', attempts = attempts + 1, fence = fence + 1,
  lease_expires_at = now + @lease_ms, leased_by = @leased_by
WHERE org_id = @org_id AND id = ANY (ARRAY(
  SELECT c.id FROM kernel.jobs c
  WHERE c.org_id = @org_id AND c.state = 'pending'
  ORDER BY c.priority DESC, c.run_at, c.id     -- the pending index order
  LIMIT @batch
  FOR UPDATE SKIP LOCKED                       -- held by a cancel, handler or another claim: skipped
))
RETURNING id, topic, payload_version, payload, attempts, releases, max_attempts,
          timeout_ms, fence, lease_expires_at, run_at, dedup_key, priority, waited_ms;
```

**Expiring leases** (`ListExpiredLeases`, then `ExpireJob` per row). It lists up to 100 (`expiredBatch`) running jobs with `lease_expires_at <= now()` oldest first, skipping held rows. `ExpireJob` matches `fence = @fence AND state = 'running'`, so a job that was renewed or finished in between is not touched. Promotion of due scheduled jobs (`PromoteScheduled`) takes up to 1,000 (`promoteBatch`). Under the wall, a comparison such as `run_at <= coalesce($1, now())` cannot use an index, so every time-driven statement exists in two forms: one with plain `now()` and one with a plain parameter (`...At`, used when a test holds time still).

**Settling.** `OrganizationNeeds` probes three indexes (a pending job, the next scheduled time, the next lease end). `SettleOrganization` then updates the row of the round only if something changed, setting `is_ready = has_pending AND running < limit` and `is_full = has_pending AND running >= limit`. `DropIdleOrganization` deletes the row when there is no pending, scheduled or running job.

## Fairness

The algorithm has three parts.

1. **Equal turns.** In each pass over the round, every ready Organization is visited once per `weight / 20` turns (at least one, at most eight in a batch), regardless of its backlog. A visit claims one job when other Organizations are waiting, and as many as the server has free workers (up to 32, `maxClaimBatch`, bounded by the Organization's limit) only when the Organization is alone in the pass.
2. **Weights.** The weight is the Organization's `running_jobs` limit (`tenancy.LimitRunningJobs`, default 20, stored in `job_orgs.weight`). An Organization with a limit that is a multiple of the default gets that many turns per batch, up to eight.
3. **Priority is local.** `priority` orders jobs within an Organization (`ORDER BY priority DESC, run_at, id`). It never lets one Organization pass another.

An Organization at its limit is marked `is_full`. It returns to the round when one of its jobs ends (a wake with `is_full_clear`) or after `Config.FullRecheck` (default 5 s).

Wakes are applied per Organization in that Organization's transaction (`applyOrgWakes`): up to 256 wakes (`wakeTake`) are read `FOR UPDATE SKIP LOCKED`, merged (ready if any is ready, earliest `due_at`), written by `ApplyWake`, and deleted in the same transaction. `ApplyWake` itself reads the row of the round `FOR NO KEY UPDATE SKIP LOCKED` and reports `applied = false` when another transaction holds it; the wakes then stay for a later pass. The test `TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs` asserts the outcome.

## Leases and fencing

A **lease** is the right to run one job until `lease_expires_at`. The **fence** is `kernel.jobs.fence`, increased by one in `ClaimJobs` on every claim. The `Lease` value given to a handler carries `Scope`, `Job`, `Fence` and `Attempt`.

| Operation | Statement | Fence rule |
|---|---|---|
| Check before running and in `Lease.Fenced` | `CheckFence` | Row matches `fence`, `state = 'running'`, `lease_expires_at > now`; locked `FOR KEY SHARE`. No row returns `ErrLeaseLost`. |
| Heartbeat | `ExtendLease` | `WHERE fence = @fence AND state = 'running'`; zero rows cancels the run with cause `ErrLeaseLost`. |
| Complete | `CompleteJob` | `DELETE ... WHERE fence = @fence AND state = 'running'`; zero rows is `ErrLeaseLost`. |
| Fail, park, release, defer, expire | `FailJob`, `ParkJob`, `ReleaseJob`, `DeferJob`, `ExpireJob` | Same predicate. |

The heartbeat runs every `Lease / 3` (default lease 30 s, so every 10 s) on a task named `jobs.heartbeat` and takes the one slot (`takeBeatSlot`) that all heartbeats of a server share, so heartbeats cost the pool one connection however many jobs run. The handler's context ends on the job's timeout, on loss of the lease, or when the server stops waiting. A handler of the long form (`RegisterLong`) runs with no transaction, then a short transaction (`RecordTimeout`, 10 s) rechecks the fence, runs the returned `Record` and deletes the job.

Schedules and singletons use the same idea at installation scope. `FireSchedules` is one `UPDATE` on the database clock, taking due rows `FOR UPDATE SKIP LOCKED`; it increments `fence`, sets `running_until_at` to `now + greatest(run_limit, 3 * period)`, and sets `next_at` to the first whole period after now, so a missed period is recorded (`late_ms`, `missed_periods`, `late_reason` of `server_down` or `queue_backed_up`) and never made up. `AcquireSingleton` upserts the holder row and increments `fence` whenever the holder changes or a lease had ended, even for the same holder. `LockSingleton` (`FOR UPDATE`) before a takeover waits for writers holding `CheckSingleton` (`FOR KEY SHARE`).

## Retry and back-off

`retryDelay(attempts)` is `wait.Jitter(wait.Backoff(attempts, Retry.Base, Retry.Limit))`. `Backoff` starts at `Base` and doubles for each earlier attempt, never above `Limit`. `Jitter` returns a uniform value between half of the delay and all of it (using `crypto/rand`; if reading random bytes fails the delay is unchanged).

Defaults: `Retry.Base` 2 s, `Retry.Limit` 10 minutes, `DefaultMaxAttempts` 5.

| Failed attempt number | Delay before jitter | Range after jitter |
|---|---|---|
| 1 | 2 s | 1 s to 2 s |
| 2 | 4 s | 2 s to 4 s |
| 3 | 8 s | 4 s to 8 s |
| 4 | 16 s | 8 s to 16 s |
| 5 | 32 s | (default last attempt: the job becomes `failed`) |
| 10 and later | 10 minutes (the limit) | 5 to 10 minutes |

A failure calls `FailJob`, which sets `scheduled`, `run_at = now + delay` and the error text (truncated to 2,000 characters), or `failed` when `attempts >= max_attempts`. An attempt that failed because the handler held its transaction idle past the pool's limit waits `Retry.Limit` at once. A hand-back for an unknown kind or version (`DeferJob`) waits `Config.Hold` and does not count the attempt. A release on a clean stop (`ReleaseJob`) puts the job back to `pending` without counting the attempt. After `MaxHandBacks` (20) the job is parked.

## Configuration and limits

`operate.Config` (zero values take the default):

| Field | Default | Meaning |
|---|---|---|
| `Concurrency` | 4 | Jobs this server runs at once. |
| `Lease` | 30 s | Claim length; renewed every third. |
| `Poll` | 1 s | Idle worker wait. |
| `Tick` | 1 s | How often schedules and singletons are looked at. |
| `Retry.Base`, `Retry.Limit` | 2 s, 10 min | Back-off. |
| `Hold` | 30 s | Wait for a suspended Organization, or for a hand-back. |
| `FullRecheck` | 5 s | Longest an Organization at its limit waits when nothing wakes it. |
| `MaxLeaked` | 3 | Runs of one kind that ignored cancellation before the kind is parked. |
| `Hang` | 5 min | Longest a singleton may go without `Lease.Progress`. |
| `Pool`, `TxLimit` | 10, 30 s | The pool size and idle-transaction limit the queue is checked against. |
| `ViewEvery` | 10 s | How often counts are read for the Observer. |
| `PeerEvery` | 5 s | How often a server writes its `job_servers` row; a server unseen for three times this is dropped. |
| `FoldEvery` | 1 s | Wait between folds when nothing is left to fold. |

Constants: `MaxPayloadBytes` 64 KiB; `DefaultTxTimeout` 15 s and `MaxTxTimeout` 20 s for in-transaction handlers; `DefaultLongTimeout` 5 min and `MaxLongTimeout` 1 hour for the long form; `RecordTimeout` 10 s; `MinPeriod` 1 s for schedules; `MaxHandBacks` 20; `bulkChunk` 1,000 jobs per statement in `EnqueueMany`; `sweepBatches` 20; `maxScopes` 50,000 remembered scopes per server; `foldWorkers` 8 with `baseFoldWorkers` 2. Per-Organization limit `running_jobs` defaults to 20.

`NewQueue` refuses (with `ErrInvalid`) a `Concurrency` for which `Concurrency + 1 > Pool / 2`, and a transaction-form kind whose `Timeout` is not less than `TxLimit`. It then seals the registry: registrations after start return `ErrSealed`.

## Error catalog

Errors are values of type `operate.Err`, matched with `errors.Is`.

| Error | Meaning |
|---|---|
| `ErrWrongOrganization` | A scope was given for an Organization other than the transaction's. |
| `ErrInvalid` | An argument is refused: bad name, non-JSON payload, period under `MinPeriod`, configuration that does not fit the pool. |
| `ErrPayloadTooLarge` | Payload over 64 KiB. |
| `ErrLeaseLost` | The lease of a job, schedule or singleton is no longer the caller's; the transaction rolls back. |
| `ErrUnknownKind` | The kind is not registered. |
| `ErrSealed` | Registration after the registry was given to a queue. |
| `ErrDuplicateName` | A name was registered twice. |
| `ErrNoCell`, `ErrNoRegistry`, `ErrNoClock` | `NewQueue` was missing a required field. |
| `ErrNotPeriodic` | `Subscribe` for a kind without a per-Organization schedule. |
| `ErrStopSchedule` | Returned by a handler to end its per-Organization schedule; the job counts as done and no next run is made. |
| `ErrStarted` | `Start` called twice. |
| `ErrHung` | Reported to the Observer when a singleton's run showed no progress for `Hang`. |
| `ErrIgnoredStop` | Reported to the Observer when cell work ignored the stop. |

A zero scope returns `tenancy.ErrNoScope`. Failures that are not these (a handler's own error, an idle-in-transaction cut-off) are stored in `last_error`, truncated to 2,000 characters.

## Tests

The package `kernel/jobs/operate` carries integration tests against PostgreSQL for each claim above, including `fence_test.go` (singletons and schedules under a fence), `counts_test.go` and `fold_test.go` (exact counts), `wall_test.go` and `bound_test.go` (isolation), `scale_test.go`, `starve_test.go`, `stall_test.go` and `servers_test.go` (scale and non-blocking behavior), `soak_test.go` (randomized runs, with the seed in the log), and `bloat_test.go` (the cost of a turn). `calltable_test.go` holds the call table the wall suite uses; the rule `wall-tested` requires it to name every query.

## Related

[Concepts](../concepts/job-queue.md), [Architecture](../architecture/job-queue.md), [multi-tenancy internals](tenancy.md), [data layer internals](data-layer.md), [glossary](../glossary.md).
