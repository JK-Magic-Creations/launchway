# The data layer

The kernel keeps its data in PostgreSQL. This page says how to add a table, a query and a migration, what the
conventions are, and what each check refuses and why. The code is in `kernel/data`.

## The three logins

| Login | What it can do |
| --- | --- |
| `lw_owner` | Runs migrations and owns the tables. Used by the migration runner and nothing else. |
| `lw_app` | Reads and writes rows. Cannot change the schema. The kernel uses this one. |
| `lw_read` | Reads rows. Used for reports and tools. |

The kernel refuses to start if the login it was given owns tables, is a superuser, or can run DDL. A bug in the
application can then never change the schema, and an owner password never sits in the application's settings.

## Add a migration

1. Put a file in the `migrations/` directory of your source, named `NNNN_what_it_does.sql`. Numbers start at 1 and have
   no gaps. The kernel's own source is `kernel/data/migrations`; a module has `modules/<name>/migrations`.
2. Write plain PostgreSQL. Name every table `schema.table`: a migration never depends on the search path.
3. Run `make check`. The migration check reads the file and then runs it in a throwaway database.

Never edit a migration that has been merged. The ledger (`kernel.schema_migrations`) stores a checksum of each applied
file, and the runner refuses a changed, missing or out-of-order one. Fix a mistake with a new migration.

A module hands its directory to the runner as a `data.Source`; the runner applies the kernel's source first.

### Changing a table that has rows

The older build keeps running while the new one starts, so every change is made in steps that are safe at each step.

- Add a column as nullable, or with a constant default. Fill it in batches from a job. Prove it NOT NULL by adding
  `CHECK (col IS NOT NULL) NOT VALID`, then `VALIDATE CONSTRAINT` in a later file, then `SET NOT NULL`.
- Add a CHECK or a foreign key `NOT VALID`, and validate it in a later file.
- Add a unique constraint by building a unique index `CONCURRENTLY` first, then `ADD CONSTRAINT ... USING INDEX`.
- Build an index on an existing table `CONCURRENTLY`, alone in a file named `NNNN_name.notx.sql`, with `IF NOT EXISTS`.
- Drop and rename only in a file named `NNNN_contract_name.sql`, after no running build uses the old name.

## Add a table

Every table of an Organization looks like this (the example in `internal/testlib/fixture/migrations` is a working one):

- `org_id uuid NOT NULL` is the first column, and the primary key is `(org_id, id)` with `id uuid`. Ids are UUIDv7 made
  in Go.
- `ALTER TABLE ... ENABLE ROW LEVEL SECURITY` and `FORCE ROW LEVEL SECURITY`, and a policy that compares `org_id`.
- Foreign keys to another such table carry `org_id` on both sides.
- Unique indexes start with `org_id`.

A table of the installation as a whole is listed in the `migrations.global_tables` list of `quality/rules.json`, with a
reason. Keep that list short: adding to it is a design decision, not a way to silence the check.

Setting the Organization for a transaction and the policies themselves belong to the tenancy part of the kernel, which
is built on top of this layer (see the note in `kernel/data/doc.go`).

## Add a query

Write the SQL in a `.sql` file beside the package, with a `-- name:` comment, and run `make generate`. sqlc turns it
into typed Go that is committed. Run queries through `data.DBTX`, normally inside `Pool.InTx`.

## The conventions

- Ids are `uuid`. Columns ending in `_id` are `uuid`.
- An instant is `timestamptz` named `*_at`. A day is `date` named `*_on`. A duration is `bigint` named `*_ms`.
- A status held as text has a CHECK that lists its values, or is an enum or a domain.
- Booleans are named `is_`, `has_` or `allow_` and are NOT NULL.
- Names are snake_case. A constraint is `table_columns_pkey|key|fkey|check`, an index is `table_columns_idx` (or
  `_key` when unique).
- Every foreign key has an index that starts with its columns.

## What the checks refuse

`tools/migcheck` runs inside `make arch`, and so in the pipeline. Statement rules use the PostgreSQL parser, so layout
does not matter and a file that is not PostgreSQL fails. Structure rules read the catalogue of a migrated throwaway
database, so they see the real result even when a function creates the tables. Each rule has a fixture under
`tools/migcheck/testdata` that it must refuse; a test fails if a rule has none.

Statements: no unqualified names; no `timestamp`, `time`, `json`, `serial`, `money` or `varchar`; no DROP or rename
outside a contract file; no change of column type; SET NOT NULL only after a validated proof; no NOT NULL column
without a default; no volatile default; constraints added NOT VALID; unique constraints using a prepared index; indexes
built CONCURRENTLY in a one-statement `.notx.sql` file; no session settings, bulk UPDATE or DELETE, LOCK, VACUUM,
CLUSTER, TRUNCATE, plain REINDEX, transaction statements or DO blocks.

Structure: primary key of uuid; id columns uuid; time columns; status checks; booleans; Organization column, row
security and policy; foreign keys carrying `org_id`; unique indexes leading with `org_id`; indexed foreign keys;
naming; constraints never validated; invalid indexes; stale or contradictory entries in the global list.

Why a parser and the catalogue, not one of them: the catalogue is exact about the result but cannot tell how a
statement was written (a lock taken while a table is rewritten leaves no trace); the parser sees the statement but
cannot follow a loop or a function. Each rule uses the one that can see its subject.
