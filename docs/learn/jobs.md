# The job queue

<Status s="review" />

Background work is a job. A job is a row in the database, so it is saved with the change that asked for it, it survives a restart, and it runs behind the same [wall between Organizations](the-wall.md) as every other piece of code. A module never starts a timer, a sleep, a retry loop or a goroutine of its own.

## How a job travels

```mermaid
%% alt: A request enqueues a job and a wake row in its own transaction. A server's round notices the wake, claims the job with a lease, runs the handler in a transaction bound to the Organization, and deletes the job in the same commit.
sequenceDiagram
  participant R as Request
  participant DB as PostgreSQL
  participant S as A server
  R->>DB: insert the job and a wake row, in the request's transaction
  S->>DB: round: find Organizations with waiting jobs
  S->>DB: claim the job with a lease and a fence
  S->>S: run the handler in a bound transaction
  S->>DB: commit the work and delete the job together
```

If the request's transaction rolls back, the job was never made. If it commits, the job runs at least once. The effect in the database happens exactly once, because the handler's work and the job's deletion commit together.

## Fairness between Organizations

```mermaid
%% alt: Servers share the round. Each Organization has a limit of running jobs, which is also its weight. A busy Organization cannot take the workers of a small one.
flowchart LR
  subgraph servers["Servers share the round"]
    S1["Server 1<br/>its part of the round"]
    S2["Server 2<br/>its part of the round"]
  end
  O1["Organization A<br/>100,000 jobs, limit 20"] --> S1
  O2["Organization B<br/>3 jobs"] --> S2
  O3["Organization C<br/>suspended: waits"] -.-> S1
```

- Each Organization may run at most a set number of jobs at once (20 by default, changeable per Organization). The same number is its weight in the round.
- A suspended Organization's jobs wait and run soon after it is resumed. A deleting Organization's jobs are not claimed.
- A request only inserts rows. It takes no lock that a worker needs, so a busy Organization cannot stall another one, and one that holds transactions open cannot stall its own jobs.
- Servers split the round among themselves by Organization, and a server that dies is dropped and its part taken by the others.

## Failure

A failed attempt waits and tries again, with a delay that doubles up to a limit and a random spread so jobs that failed together do not return together. After the last attempt the job is `failed` and stays, with its error, until someone retries or cancels it. A job nobody can handle is parked with the reason written down, never dropped.

## The lease and the fence

A lease is the right to run a job. Each claim gives a bigger number, the fence. A worker that was paused past its lease and then wakes up fails its first check and its transaction rolls back, so it cannot write.

See [the jobs API](../reference/jobs.md).
