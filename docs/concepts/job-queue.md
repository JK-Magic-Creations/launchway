---
title: "Job queue"
level: concepts
status: exists
question: "How is background work stored and shared fairly?"
---

# Job queue

**Question.** How is background work stored and shared fairly?

**Up:** [Concepts](index.md)  
**Down:** [Job queue](../architecture/jobs/index.md)

A **job** is a row in the database that asks for one piece of background work. The queue stores jobs, hands each to one server at a time and shares the servers fairly between Organizations.

## What it is for

Background work started from a request fails in three ways. It is lost when the process restarts before the work runs. It runs twice when a slow process is taken over by another and both finish. It lets one Organization with a large backlog delay every other Organization, because the servers are shared. The queue stores the work with the request, lets only the current holder of a job write, and gives every Organization with ready work a turn.

## The model

- A job belongs to one Organization and is written in the transaction that decided the work was needed.
- A server of a cell **claims** a job under a **lease** and runs it in a transaction bound to its Organization. Each claim raises the job's **fence**, and every write of a running job must carry the current fence.
- The queue walks the Organizations that have work in a fixed order, the **round**, and gives each a turn.
- A job ends deleted, **failed** (out of attempts) or **parked** (no server can run it). Failed and parked jobs stay with a reason until a person retries or cancels them.
- Several servers share one round. A saturated server's part is taken by the others.

```mermaid
%% alt: A request writes a job in its own transaction; a server claims it under a lease and fence, runs it in a transaction bound to its Organization, and the completion deletes the job in the same transaction as the handler's writes.
flowchart LR
  R["request transaction"] -- "writes job" --> J[("jobs of the cell")]
  J -- "claim: lease, fence" --> S["server"]
  S -- "handler writes + completion, one transaction" --> J
  S -. "lease lost: write refused" .-> J
```

*Figure: a job is written with the request, claimed under a lease and fence, and completed in the same transaction as its effect.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| A job exists if and only if the transaction that enqueued it committed. | The caller passes its own transaction. | [Queue invariants](../architecture/jobs/index.md#invariants) |
| The database effect of a committed job happens exactly once. | Effects outside the database repeat; a handler that calls another service gives it an idempotency key made from the job. | [Queue invariants](../architecture/jobs/index.md#invariants) |
| A holder whose lease has passed cannot complete or change a job. | Every write of a running job matches the fence. | [Leases and fencing](../architecture/jobs/leases-and-fencing.md) |
| An Organization never runs more jobs than its limit. | The limit is 20 running jobs by default and can be set per Organization. | [Queue invariants](../architecture/jobs/index.md#invariants) |
| An enqueue only inserts rows. Cancel and retry lock only the job row they change. | None. | [Queue invariants](../architecture/jobs/index.md#invariants) |
| The claim path never waits for a lock, except one lock taken when a singleton changes hands. Every wait it has is bounded. | None. | [Queue invariants](../architecture/jobs/index.md#invariants) |
| An Organization with ready work gets a turn in each pass. A backlog of 100,000 jobs does not delay an Organization with ten. | Asserted by a test at that size, not a benchmark. | [Fairness](../architecture/jobs/fairness.md) |
| Several servers share one round, and a saturated server's part is taken by the others within a bounded time. | Servers of one cell. | [Fairness](../architecture/jobs/fairness.md) |
| The counts of jobs are exact. | They are read without reading the jobs. | [Queue invariants](../architecture/jobs/index.md#invariants) |
| One Organization cannot read or change another's jobs. | The job table is under [the wall](tenancy.md). | [Queue invariants](../architecture/jobs/index.md#invariants) |
| No job is dropped silently. | A job out of attempts or with no server able to run it is kept with a reason. | [Failure modes](../architecture/jobs/index.md#failure-modes) |

## What it does not do

- It is not a message bus between Organizations. A job belongs to one Organization, and no query counts across the wall.
- It does not run work outside a cell's database.
- It does not make an external effect happen once.
- Work on the customer's side belongs to the [Station](next/stations.md), which is not built.

## Go deeper

- Architecture: [invariants, lifecycle, failure modes and limits](../architecture/jobs/index.md), [leases and fencing](../architecture/jobs/leases-and-fencing.md), [fairness](../architecture/jobs/fairness.md).
- Internals: [claim path](../internals/jobs/claim-path.md), [wakes and folds](../internals/jobs/wakes-and-folds.md), [servers and saturation](../internals/jobs/servers-and-saturation.md).
- Reference: [jobs API](../reference/jobs-api.md).
- Related: [data layer](data-layer.md), [Organizations and isolation](tenancy.md).
