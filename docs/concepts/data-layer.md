# Data layer

<Status s="built" />

The data layer is the one component through which Launchway talks to its database. PostgreSQL is the only database. The layer owns connections, transactions, schema migrations and the conventions every table follows.

## Why it exists

A platform that stores code metadata, approvals and audit records for many customers cannot let each feature open its own connections, write its own SQL strings and decide for itself which database account to use. One flaw in any of those places would then reach every customer's data. The data layer concentrates these decisions in one reviewed place and lets the build refuse code that goes around it.

## Guarantees

- **One door.** Application code runs queries only through a transaction handle that `Pool.InTx` supplies. The handle exposes three methods and no access to the connection, the pool, batches or bulk copy.
- **Bounded work.** Every connection carries a statement timeout, a lock timeout and an idle-in-transaction timeout, and a transaction waits only a bounded time for a free connection.
- **Typed, reviewed SQL.** Every statement lives in a `.sql` file and is generated into typed Go code. SQL text written in Go is refused by a gate.
- **Least-privilege logins.** Three database logins separate owning the schema, reading and writing rows, and reading only. The server refuses to start under a login with more power than it needs.
- **Checked migrations.** Schema changes are numbered files, recorded in a ledger with a checksum. An edited, missing or out-of-order migration stops the run.
- **Honest outcomes.** A transaction runs once by default. A conflict is reported as a distinct error. A commit whose result is unknown is reported as such and is never mistaken for a cancellation.

## Overview

```mermaid
%% alt: The data layer sits between application code and PostgreSQL. Code gets a handle from Pool.InTx; the migration runner uses the owner login; the server uses the application login; reports use the read login.
flowchart LR
  APP["Application code<br/>(tenancy part, modules)"] -->|"handle: Exec, Query, QueryRow"| TX["Pool.InTx"]
  TX -->|"application login"| PG[("PostgreSQL")]
  MIG["Migration runner"] -->|"owner login"| PG
  RPT["Reports and tools"] -->|"read login"| PG
  GATES["Gates and migration check"] -.->|"refuse code that bypasses the door"| APP
```

*Figure: The data layer is the single path from code to the database. Each of the three logins has one user. The dashed arrow is the build-time enforcement.*

## Go deeper

- Architecture: [how the data layer is structured and why](../architecture/data-layer.md).
- Internals: [tables, SQL, the migration algorithm, limits and the error catalog](../internals/data-layer.md).
- Related areas: [multi-tenancy](../concepts/tenancy.md) builds on the data layer, and [quality gates](../concepts/quality-gates.md) enforce its rules.
- Conventions and checks as a how-to: [data conventions](../data.md).
