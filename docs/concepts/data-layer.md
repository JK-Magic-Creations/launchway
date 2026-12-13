---
title: "Data layer"
level: concepts
status: exists
question: "How does the platform reach its database, and what does that layer guarantee?"
---

# Data layer

**Question.** How does the platform reach its database, and what does that layer guarantee?

**Up:** [Concepts](index.md)  
**Down:** [Data layer](../architecture/data/index.md)

The **data layer** owns the connections to PostgreSQL, the transactions, the schema migrations and the database logins. PostgreSQL is the only database. Every statement the platform runs is written as SQL and compiled into typed code ahead of time.

## What it is for

A feature that opens its own connection, writes its own SQL text or picks its own database login can bypass every protection the other features rely on, including [the wall between Organizations](tenancy.md). The data layer gives connections, SQL text and logins one owner, so that a protection placed there holds for every feature.

## The model

- Four database logins, each with one holder. The **owner login** owns the schemas and runs migrations; the runner refuses an owner that can bypass row-level security, and the server never holds it. The **application login** is what the server uses: it reads and writes rows and cannot change the schema. The **read login** can only read. The **erase login** removes the ledger of an Organization that is being deleted and can do nothing else; the database refuses its delete for any Organization that is not being deleted.
- Code runs a statement through one handle with three operations: execute, query and query one row. It cannot reach the connection, a batch or a bulk copy.
- Every transaction is bounded in time, and the outcome of every transaction is one of a closed set of errors a caller can tell apart.
- A migration is a numbered SQL file, applied once and recorded with its checksum.

```mermaid
%% alt: Feature code reaches PostgreSQL through one handle on the application login; the read login can only read; only the migration runner holds the owner login; only the deletion sweep holds the erase login.
flowchart LR
  C["feature code"] -- "handle: execute, query, query one row" --> P["transaction"]
  P -- "application login: rows, no schema changes" --> PG[("PostgreSQL")]
  R["read transaction"] -- "read login: select only" --> PG
  M["migration runner"] -- "owner login: schema changes and grants" --> PG
  S["deletion sweep"] -- "erase login: the ledger of an Organization being deleted" --> PG
```

*Figure: four logins, one holder each; feature code has no path to the database except a handle.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| One statement is sent per call, in the extended protocol. | None. | [Data layer invariants](../architecture/data/index.md#invariants) |
| A transaction sets a statement timeout of 30 seconds, a lock timeout of 5 seconds and an idle-in-transaction timeout of 30 seconds, and a caller waits at most 5 seconds for a connection. | These are the defaults; the pool's configuration can change them. | [Data layer invariants](../architecture/data/index.md#invariants) |
| A transaction runs once unless the caller states that rerunning is safe. A conflict is reported as a conflict. | None. | [Data layer invariants](../architecture/data/index.md#invariants) |
| A commit whose answer was lost is reported as an unknown outcome, never as a cancellation. | None. | [Data layer invariants](../architecture/data/index.md#invariants) |
| The pool refuses to open under a login that owns objects, can change the schema, is a superuser or bypasses row-level security. | The server must open its pool through the data layer. The server on the API branch does; the server on the main branch is a placeholder that opens nothing. | [Data layer invariants](../architecture/data/index.md#invariants) |
| A migration that changed after it was applied, went missing or sits behind the ledger stops the run. | Applies when migrations run through the platform's runner. | [Migration invariants](../architecture/data/migrations.md#invariants) |
| A function that returns while a statement is still running commits nothing. | None. | [Transaction invariants](../architecture/data/transactions.md#invariants) |

## What it does not do

- It does not know which Organization a transaction belongs to. It runs a check the caller supplies before commit. Binding belongs to [Organizations and isolation](tenancy.md).
- It is not a query builder or an object mapper. The queries are written and generated ahead of time, and the layer runs them.
- It does not retry on its own. Work that must be retried is a job; see [the job queue](job-queue.md).
- It does not choose a database product. PostgreSQL is fixed.

## Go deeper

- Architecture: [data layer](../architecture/data/index.md), [transactions](../architecture/data/transactions.md), [migrations](../architecture/data/migrations.md).
- Internals: [transaction handle](../internals/data/transaction-handle.md), [migration runner](../internals/data/migration-runner.md), [setup and login check](../internals/data/setup-and-login-check.md).
- Reference: [schema](../reference/schema.md), [configuration](../reference/configuration.md), [limits](../reference/limits.md).
