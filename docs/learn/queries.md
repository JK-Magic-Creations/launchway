# How a query reaches the database

<Status s="built" />

A statement does not reach PostgreSQL from just anywhere. It goes through one door, and the door has rules. The data layer is built. The step that binds an Organization belongs to tenancy, which is in review.

```mermaid
%% alt: A module calls a generated query with a transaction handle. The handle comes from the tenancy part, which asks the data layer for a transaction and binds the Organization as the first statement. PostgreSQL then shows only that Organization's rows.
sequenceDiagram
  participant M as Module code
  participant T as tenancy (in review)
  participant D as data layer
  participant P as PostgreSQL
  M->>T: InOrg(scope, function)
  T->>D: begin a transaction
  D->>P: begin, with timeouts
  T->>P: bind the Organization
  T->>M: call function with the bound handle
  M->>P: generated query
  P-->>M: only that Organization's rows
  T->>P: check the binding, then commit
```

## Rules at each step

- **Queries are SQL files.** A query lives in a `.sql` file beside its package, and `sqlc` turns it into typed Go that is committed. A check fails when the committed code differs from what the queries produce.
- **One handle.** Generated code takes a small interface with three methods (`Exec`, `Query`, `QueryRow`). Only generated code may run a statement, and only the data layer may hold a database driver.
- **Timeouts.** A statement timeout, a lock timeout and an idle-in-transaction timeout end anything that would hold a connection for ever.
- **Retries.** A serialization failure or a deadlock is retried a bounded number of times, so the function you pass must be safe to run again.
- **Typed errors.** The reasons a transaction can end are errors a caller can tell apart: canceled, deadline, statement timeout, lock timeout, idle in transaction, conflict and read only.
- **Three logins.** The owner runs migrations and owns the tables. The application login reads and writes rows. The read login only reads. The data layer refuses to open under a login with more rights than it needs.

See [data conventions](../data.md) for the exact rules, and [the wall](the-wall.md) for the Organization binding.
