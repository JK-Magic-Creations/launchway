---
title: "Add a walled table"
level: how-to
status: exists
question: "How do I add a table that belongs to an Organization?"
---

# Add a walled table

**Question.** How do I add a table that belongs to an Organization?

**Up:** [Wall suite](../internals/tenancy/wall-suite.md) · [The wall](../architecture/tenancy/wall.md) · [Schema](../reference/schema.md)

## Steps

The steps use a module named `notes` with a table `notes.notes`. The module `example` in `internal/testlib/wall/example` is the working copy of each step.

1. Make the module's migration directory `modules/notes/migrations`. The module name is its migration source and its one schema. It matches `^[a-z][a-z0-9_]{0,39}$`. Do not write `CREATE SCHEMA`: the runner makes the schema.
2. Write `0001_notes.sql`. Name the schema in every object, put `org_id uuid NOT NULL` first, make the primary key `(org_id, id)`, and call the wall in the same file:

   ```sql
   CREATE TABLE notes.notes (
       org_id uuid NOT NULL,
       id uuid NOT NULL,
       body text NOT NULL,
       created_at timestamptz NOT NULL DEFAULT now(),
       CONSTRAINT notes_pkey PRIMARY KEY (org_id, id),
       CONSTRAINT notes_body_check CHECK (length(body) BETWEEN 1 AND 1000)
   );

   SELECT kernel.wall('notes.notes');
   ```

3. Start every index and unique index on a walled table with `org_id`. A reference to another walled table names `org_id` on both sides.
4. State the schema for sqlc: add `CREATE SCHEMA notes;` to `sqlc/schemas.sql`.
5. Write the queries in `modules/notes/queries/notes.sql`, one statement under each `-- name:` line. Every query takes `org_id` from its caller and filters by it. Add an entry for the directory to `sqlc.yaml`, with `schema: [sqlc/schemas.sql, modules/notes/migrations]`.
6. Run `make generate`. It runs sqlc and then `tools/walltable`, which writes the module's call table (`notesdbcalls`) from the generated queries. A module's table is written under the test helpers, to `internal/testlib/modulecalls/notes/notesdbcalls`, so only the module's tests can import it; the `wall-tested` rule accepts only that table in the module's wall test. Add the generated files of the queries package and the table to the `generated-header` rule in `quality/rules.json`.
7. Hand the migrations to the kernel through `module.Migrations{FS: migrations}` from an embedded directory.
8. Write the functions of the module so each takes a `tenancy.Scope` as its second parameter and does its work inside `tenancy.InOrg(ctx, scope, opts, fn)`. Import `kernel/tenancy` and `kernel/module`; do not import `kernel/data` or a database driver.
9. Run the wall suite on the module in a test:

   ```go
   wall.Run(t, wall.Module[notesdb.Queries]{
       Name: "notes", Migrations: notes.Migrations(),
       New:   func(tx tenancy.Tx) *notesdb.Queries { return notesdb.New(tx) },
       Calls: notesdbcalls.Calls(),
       Seed:  seedTwoNotes,
   })
   ```

   `Seed` writes a few rows into every table of the module through the module's own insert queries and puts `tag` in the text, so the suite can tell one Organization's rows from the other's. Add `Tune` only for a query the suite reports as `cannot-call`.

## What the gates check

| Gate | Rule or test | What it refuses |
|---|---|---|
| `arch` | `scope-column` | A table without `org_id uuid NOT NULL` as its first column that is not a listed global table |
| `arch` | `row-security`, `policy-exact`, `wall-form`, `wall-mark` | A walled table without enabled and forced row-level security, with another policy, without the four triggers of the mark `kernel.wall` gives it, or a call to `kernel.wall` that is not `SELECT kernel.wall('schema.table')` |
| `arch` | `walled-id` | A walled table without a `uuid` column `id` in its primary key |
| `arch` | `scoped-index`, `scoped-unique-index`, `scoped-foreign-key` | An index or unique index not starting with `org_id`; a reference that omits it |
| `arch` | `query-relation`, `query-call`, `query-kind` | A query that reads schema `kernel`, calls `current_setting`, `set_config` or a function outside the application list, or is not a `SELECT`, `INSERT`, `UPDATE` or `DELETE` |
| `arch` | `database-driver`, `sql-text`, `statement-call`, import rules | A module that imports a driver or `kernel/data`, holds SQL text or calls `Exec`, `Query` or `QueryRow` itself |
| `arch` | `tenancy-admin`, `global-work`, `scope-from-context` | A module that imports the admin package, runs global work or reads the Organization from a context |
| `generated` | `sqlc` output and `walltable -check` | Generated queries or a call table that differ from what the sources produce |
| `test` | The wall suite | A table without the wall, an empty seeded table, a query that returns or changes the other Organization's rows, a count that includes them, a unique constraint that spans Organizations |

The suite's findings are `no-scope-column`, `not-walled`, `empty-table`, `unbound-sees-rows`, `read-leak`, `write-leak`, `cannot-call`, `aggregate-leak` and `unique-oracle`; [Wall suite](../internals/tenancy/wall-suite.md) explains each.

## Done when

- `make generated`, `make arch` and the module's tests pass.
- The wall suite reports no finding and saw at least one table and one query.
- Every table of the module is walled and appears in the suite's table list; the deletion sweep finds the table by its `org_id` and `id` columns without registration.
