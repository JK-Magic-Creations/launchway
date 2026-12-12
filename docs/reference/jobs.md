# The jobs API

<Status s="review" />

This describes the job queue as written on its branch. It is not on the main branch yet. How it behaves is explained in [the job queue](../learn/the-job-queue.md).

## Two packages

| Package | Who uses it | What it holds |
|---|---|---|
| `kernel/jobs` | Modules | `Register`, `RegisterLong`, `EveryOrganization`, `Enqueue`, `EnqueueMany`, `Cancel`, `Retry`, `Stats`, `Stuck`, `Subscribe`, `Unsubscribe`, and the lease. |
| `kernel/jobs/operate` | The operator's wiring | Makes the registry and the queue, starts and stops the queue, registers the schedules of the whole cell, sweeps Organizations being deleted, reads counts across Organizations. A module may not import it, and a rule refuses it. |

## A handler

A handler is called inside a transaction bound to the job's Organization. It gets a context, the transaction, a lease and the JSON payload the job was enqueued with. When it returns nil, the transaction commits and the job is deleted in the same commit. When it returns an error, panics, times out or loses its lease, the transaction rolls back.

- `Register` takes a handler that works inside the transaction. It may run 20 seconds at most, 15 by default.
- `RegisterLong` takes a handler with no transaction, for slow work, up to an hour. It returns a record: the short transaction that writes what it found.
- What a handler does outside the database is not rolled back, so make it safe to repeat. The job id is the same for every try of one job and works as an idempotency key.

## Retries and states

A failed attempt waits with a doubling delay and jitter. After the last attempt the job is failed and stays until retried or canceled. A job whose kind is not registered on the server that claimed it is parked with the reason written down.

## Schedules and singletons

Schedules fire on a time, may run in a time zone, and are spread to avoid a herd. A singleton job allows at most one at a time. Both are registered by the operator.

## Limits per Organization

At most a set number of jobs run at once for one Organization, 20 by default.
