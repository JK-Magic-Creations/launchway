# Job queue

<Status s="review" />

The job queue runs background work. A module that needs something done later, on a schedule, or again after a failure does not start a timer or a thread of its own: it adds a **job**. A job is a row in the database, written in the same transaction as the change that asked for it, so it exists if and only if that change was committed.

## Why it exists

Background work has three recurring problems: it is lost when a process restarts, it runs twice when a process is slow, and one busy customer starves the others. The job queue addresses each in one place, so modules do not solve them separately.

## Guarantees

| Guarantee | What it means |
|---|---|
| Atomic with the request | If the transaction that enqueued a job rolls back, the job never existed. If it commits, the job will run. |
| At least once, effect exactly once | A handler may start more than once (after a crash, an error or a lost lease), but its database writes commit only once, in the same transaction that deletes the job. |
| Stale workers cannot write | Each claim carries a growing **fence** number, and the handler's transaction checks it. A worker that was paused past its lease fails with `ErrLeaseLost` and its writes roll back. |
| Fair between Organizations | The queue gives each Organization a turn in each pass. An Organization with 100,000 queued jobs does not delay one with ten. |
| Inside the wall | Jobs live in a table that belongs to an Organization and run in a transaction bound to it, like any other code. See [multi-tenancy](tenancy.md). |
| Requests never wait for workers | Enqueuing only inserts rows. It takes no lock that the claim path needs, so a slow request cannot hold up anyone's jobs. |
| Nothing is dropped silently | A job that fails every attempt, or that no server can run, stays in the table as `failed` or `parked` with a reason, until a person retries or cancels it. |

## Overview

```mermaid
%% alt: A module enqueues a job inside its own transaction. The job is stored in the database. Server workers take turns across Organizations, claim jobs under a lease, run the handler in an Organization-bound transaction and delete the job in the same commit.
flowchart LR
  M["Module code"] -->|"Enqueue in<br/>its transaction"| J[("Jobs table")]
  J --> R["Round of<br/>Organizations"]
  R -->|"one turn each"| W["Server workers"]
  W -->|"claim with<br/>lease and fence"| H["Handler in an<br/>Organization transaction"]
  H -->|"commit: write<br/>and delete job"| J
```

*Figure: A job is stored with the request that asked for it. Workers visit Organizations in turn, claim a job under a lease, and finish it in one transaction.*

## What a module sees

A module registers a handler for a named kind of job when the program starts, and calls `Enqueue` inside the transaction that decided the work was needed. Options set a delay or run time, a priority, a deduplication key, the number of attempts, a timeout and a payload version. Schedules, both for the whole installation and for each Organization, are jobs too. Modules cannot start or stop the queue or read across Organizations: that is the operator's side, kept behind an import rule.

## Maturity

The job queue is written and under review on a branch; it is not on the main branch yet. The engineering behind each claim above is described in [Architecture](../architecture/job-queue.md), and the tables, statements and constants are in [Internals](../internals/job-queue.md). The public API is listed in the [jobs reference](../reference/jobs.md). Terms are defined in the [glossary](../glossary.md).

## Go deeper

- [Architecture: components, flows, states, failure modes and decisions](../architecture/job-queue.md)
- [Internals: schema, claim statement, fairness, leases, back-off and errors](../internals/job-queue.md)
- Related: [data layer](data-layer.md), [multi-tenancy](tenancy.md), [expression language](expressions.md)
