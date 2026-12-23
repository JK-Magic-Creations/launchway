---
title: "Add a job kind"
level: how-to
status: exists
question: "How do I add a kind of background job?"
---

# Add a job kind

**Question.** How do I add a kind of background job?

**Up:** [Job queue](../architecture/jobs/index.md)

A **kind** is the name of one sort of job and the handler that runs it. The steps below add a kind to a module. The identifiers are in the [jobs API](../reference/jobs-api.md), and the guarantees a handler relies on are in [leases and fencing](../architecture/jobs/leases-and-fencing.md).

## Steps

1. Choose the form of the handler.
   - `Register` for work that is database work only. The handler runs in a unit of work (`work.Unit`) of the module, in the Organization's transaction, limited to `MaxTxTimeout` (20 s; `DefaultTxTimeout` is 15 s), and returning nil deletes the job in that transaction once the end of the unit passed.
   - `RegisterLong` for work that waits on a slow call, a file or a computation. The handler runs with no transaction, given the job's `work.Ref`, for up to `MaxLongTimeout` (1 hour; `DefaultLongTimeout` is 5 minutes), and returns a `Record` that writes the result in a unit of work of at most `RecordTimeout` (10 s).
   A handler that waits inside a transaction is ended when the transaction is idle longer than the pool's limit, and the attempt fails with a message that names `RegisterLong`.
2. Name the kind with the module's name and a dot first (`notes.tidy`), declare it in the module's manifest (`Manifest.Jobs`), and set `KindOptions`. Set `Version` to the newest payload version the handler reads, `MinVersion` to the oldest, and `Timeout` when the default does not fit. A kind that runs in a transaction must have a `Timeout` below the pool's `TxLimit` (30 s), or `NewQueue` refuses it.
   Set `Needs` when a job of the kind can run only on a server that has something the others lack. A kind that reads or writes a repository of the platform's Git server needs `git.NeedsRepositories`. The server's program says what a server has (`Config.Has` in `cmd/server`), and a need it does not name stops the start.
3. Bind the handler in the module's `Start` with `Kit.Job` or `Kit.JobLong`. A kind declared and not bound, or bound and not declared, stops the server (`module.ErrStart`); a registration after `NewQueue` returns `ErrSealed`, and a repeated name returns `ErrDuplicateName`.
4. Write the payload as JSON of at most `MaxPayloadBytes` (65,536 bytes) and give it a version. The queue seals the payload under the Organization's key before it is stored (the Organization must have its keys, `crypt.Service.Provision`), so a payload may hold customer content; it is opened only inside the claim transaction. It still should not hold a secret: keep a secret in its own sealed column and enqueue its id. When the payload changes shape, raise `Version` and keep reading the old version until no job of it remains. A server that does not read a job's version hands the job back for another server and parks it after `MaxHandBacks` (20) hand-backs.
5. Enqueue in the unit of work of the request that decided the work was needed, with `Kit.Jobs().EnqueueFor(ctx, u, kind, payload, opts...)`. `Kit.Jobs()` returns the module's enqueuer: it enqueues only the kinds the manifest declares in `Manifest.Jobs` (any other kind, another module's, a kernel part's or an undeclared one of the module's own, is `jobs.ErrInvalid`), and only for the Organization of the unit, in the unit's transaction. It works once the server has made its queue (before that it returns `jobs.ErrNoQueue`), so enqueue from a handler, never from `Start`. The job exists if and only if that transaction commits. Use `DedupKey` to hold one waiting job for an Organization, kind and key; a waiting job that is found for your unit does not start before your unit commits, so its run sees your change. Use `EnqueueMany` for many jobs; it does not accept `DedupKey`.
6. Make an effect outside the database safe to repeat. A handler may start more than once, and only its database writes commit once. Give the other side the job id as the idempotency key: `Ref.Job` in the long form, the request of `Unit.Call` in a unit. The server checks the lease before a unit runs and again before a `Record` runs.
7. For a recurring job, use `EveryOrganization(kind, period)` or `EveryOrganizationAt(kind, "HH:MM", zone)` and call `Queue.Subscribe` for each Organization. A handler returns `ErrStopSchedule` to end the schedule of its Organization.
8. Return an error for a failed attempt. The queue retries after the back-off, up to `MaxAttempts` (5 by default), and the job is `failed` after the last attempt. Do not retry inside the handler. Set `MaxAttempts` with `jobs.MaxAttempts` when a kind needs a different number.
9. Write the tests. A test enqueues, runs a server against a database, and asserts the effect once.

## What the gates check

| Rule id | What it refuses |
|---|---|
| `jobs-operate` | An import of `kernel/jobs/operate` from a module. A module uses `kernel/jobs`. |
| `goroutine` | A `go` statement. Background work is a job, or `spawn.Go` in `kernel/spawn`. |
| `sleep`, `timers` | `time.Sleep`, `time.After`, tickers and timers. `wait.For` in `kernel/wait` waits. |
| `retry-loop` | A hand-written retry loop built from `wait.For`, `wait.Backoff` or `wait.Jitter`. Retrying is the queue's job. |
| `clock` | `time.Now` and `time.Since`. A handler takes a `clock.Clock`. |
| `root-context`, `context-detach` | `context.Background`, `context.TODO` and `context.WithoutCancel`. A handler uses the context it is given. |
| `scope-from-context` | Reading the Organization from the context. A handler takes the Organization from its unit or its `work.Ref`. |
| `org-door`, `work-mint`, `unit-keep` | Opening a transaction of an Organization, making a unit, or keeping one past the run. A handler uses the unit it is given. |
| `spawn-result` | A task whose result is dropped. |
| `sql-text`, `statement-call` | SQL in Go. Queries are `.sql` files generated by sqlc. |
| `wall-tested` | A module that registers tables without a test of the wall. |

## Done when

- The kind is registered, and its test shows the effect once after a run, after a failed attempt and after a takeover.
- Every effect outside the database carries the job id as an idempotency key.
- The payload has a version, and the handler reads every version still in the queue.
- The gates in the table pass in `make check`.
