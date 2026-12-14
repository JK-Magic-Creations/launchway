---
title: "Write a module"
level: how-to
status: in-development
branch: module1
question: "How do I write a module, declare what it adds and change an Organization's data through a unit of work?"
---

# Write a module

**Question.** How do I write a module, declare what it adds and change an Organization's data through a unit of work?

**Up:** [Modules](../architecture/modules/index.md)

A module is a package under `modules/` whose type implements `module.Module`: a `Manifest` that declares everything the module adds, and a `Start` that binds a handler for each declaration. The identifiers are in the [module API](../reference/module-api.md); the example that uses every field is `internal/testlib/examplemodule`.

## Steps

1. Create `modules/<name>/` and choose the name: two to 31 lower-case letters and digits, starting with a letter. It is the name of the module's one database schema and the prefix of every kind it declares.
2. Write the migrations in `modules/<name>/migrations/`, numbered from `0001_` with no gap, each table walled with `kernel.wall` ([add a walled table](add-a-walled-table.md)), and embed exactly that directory (`//go:embed migrations/*.sql`): the server applies what the module embeds, the migration check reads that directory, and a test holds the two to the same files. Add `CREATE SCHEMA <name>;` to `sqlc/schemas.sql` and an entry to `sqlc.yaml`. Write the queries in `modules/<name>/queries/` and generate them (`make generate`); a query names only the module's own schema.
3. Write the contract fragment of the module's operations ([add an API operation](add-an-api-operation.md)).
4. Write the `Manifest`: `Name`, a one-sentence `Explain`, `Needs` (the modules it starts after), `Migrations`, `Contract`, `Records` (kinds `<name>.<event>`), `Jobs` (kinds `<name>.<job>`), `Blobs` (kinds `<name>-<object>`), `Settings` (each with its `Type`, `Default`, `Min` and `Max`, and `Organization` when one Organization may be given its own value; every limit of the module is one, read with `kit.Settings()` in the unit), `Bookkeeping` (tables of its schema whose rows change with no entry, each with its reason), `Participant` (required with tables or objects) and `Health`.
5. Write `Start`: bind each operation with `api.HandleOrg(kit.API(), id, handler)`, each kind of job with `kit.Job` or `kit.JobLong`, and each health check with `kit.Health`. Return within `module.StartBudget` (5 s); do no work for an Organization in `Start`.
6. In each handler, change data only through the unit of work: an operation's handler takes it from `call.Unit`, a stream's from `StreamCall.Work`, a job's handler receives it. Pass `u.Tx()` to the generated queries and `u.Organization()` as the `org_id`.
7. Record every change with `u.Record(ctx, entry.Entry{Kind: ..., Target: ...})` in the same handler. A change of a table that is not declared bookkeeping and is not recorded fails the request or the job's attempt, and nothing of it commits.
8. Write the part in deletion: `Erase` deletes a batch of the module's rows through `Erasure.Do` and says whether it is done; `Refuse` returns an error to stop the deletion of an Organization the module cannot let go yet.
9. Add the module to `modules()` in `cmd/server/serve.go`. From then on `server migrate` applies its migrations and the server does not start on a database that lacks them; the server's tests migrate their databases with every served module's migrations.
10. Write the tests with `internal/testlib/worktest` (a unit for a test) and `internal/testlib/moduletest` (the module loaded and started), and a test of the wall with `wall.Run`.

## What the gates check

| Rule id | What it refuses |
|---|---|
| `org-door` | `tenancy.InOrg` in a module: the module works through its unit. |
| `work-mint` | `work.Begin` or `work.NewRef` in a module: only the kernel paths make units. |
| `unit-kernel` | `work.KernelOf` in a module: the raw transaction is for kernel parts. |
| `unit-keep` | A unit in a struct field, a package variable or a channel, handed to a goroutine, or returned. |
| `entry-tally`, `entry-tallied` | Making, setting or marking the tally of a unit. |
| `actor-context` | Setting who acts or which call is served. |
| `query-relation` (migration check) | A query that names a table of another schema or of the kernel. |
| The module surface (import rules) | An import of a kernel package a module may not use, such as `kernel/records`, `kernel/jobs/operate` or `kernel/tenancy/admin`. |
| `wall-tested` | A module with tables and no test of the wall. |

## Done when

- `module.Load` and `Set.Start` accept the module in its test, and every declared kind of job and health check is bound.
- Each handler's test shows its change and its entry committed together, and a change of the module's tables with no entry refused.
- The wall suite passes the module's tables, and the gates in the table pass in `make check`.
