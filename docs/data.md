# The data layer

The kernel keeps its data in PostgreSQL. This page says how to add a table, a query and a migration, what the
conventions are, and what each check refuses and why. The code is in `kernel/data`.

## The three logins

| Login | What it can do |
| --- | --- |
| owner | Runs migrations and owns the tables. Used by the migration runner and nothing else. |
| application | Reads and writes rows (SELECT, INSERT, UPDATE, DELETE, never TRUNCATE). The server connects as this one. |
| read | Reads rows. Used for reports and tools. |

The names of the three logins are configuration (`setup.Logins`), not part of any script. The setup scripts in
`kernel/data/setup` are templates over those names.

The server refuses to start if its login:

- is a superuser, or can create roles, databases or run DDL, or bypasses row-level security, or can replicate;
- is a member of any role at all (a role it belongs to can carry rights the check cannot see, such as BYPASSRLS or a
  predefined `pg_` role, and `SET ROLE` can reach it), however the membership was granted;
- owns any object, or can create in any schema or in the database;
- holds TRUNCATE, TRIGGER or REFERENCES on any table.

A second lock sits behind the missing rights: an event trigger refuses any DDL from the application and read logins. It
lives in a schema that the database administrator owns, not the owner login, so the login that migrates cannot drop,
disable or replace it. A test tries each of those as the owner.

## One door

Code that runs queries gets its handle from `Pool.InTx` (in practice from the tenancy part, which wraps it). The handle
has three methods, Exec, Query and QueryRow, which are what generated queries need. It is not a `pgx.Tx`: there is no way
to reach the connection, the pool, a batch or a bulk copy through it, and the rows it returns do not give the connection
away. Because of that:

- the driver (`pgx`, `database/sql`) cannot be imported outside the data layer, the test helpers and the files sqlc
  writes (the exact output paths listed in `sqlc.yaml`; a hand-written file with a generated header is refused);
- only a short, closed list of packages may import the data layer at all (the tenancy part, the server's wiring, the
  migration check and the test helpers). Everything else gets its handle from the tenancy part;
- SQL text in Go is refused as a second layer, and so is an embedded `.sql` file outside a `migrations/` directory.

Every transaction sets its statement, lock and idle-in-transaction timeouts at its start, as well as the pool and the
login doing it, so a connection from a pooling proxy cannot lose them. A connection is wiped (`DISCARD ALL`) before it goes
back to the pool, so nothing a transaction changed outside itself reaches the next one.

A function is run again after a serialization failure or a deadlock only if the caller says it is safe to
(`TxOptions.RerunUpTo`). By default it runs once and the conflict comes back as `ErrConflict`. A commit that did not
answer (the context ended, the connection was lost) comes back as `ErrOutcomeUnknown`, never as a plain cancellation:
the transaction may have been applied, so read before you do the work again.

## Add a migration

1. Put a file in the `migrations/` directory of your source, named `NNNN_what_it_does.sql`. Numbers start at 1 and have
   no gaps. The kernel's own source is `kernel/data/migrations`; a module has `modules/<name>/migrations`.
2. Write plain PostgreSQL. Name every table `schema.table`, with your own schema: **a source owns exactly one schema,
   named after it** (the module `billing` owns the schema `billing`). The runner makes the schema; no migration does.
3. Run `make check`. The migration check reads the file and then runs it in a throwaway database.

Sources run in a fixed order whatever order they are registered in: the kernel first, then the others by name. A module
registers its files with `module.Migrations` (in `kernel/module`), and the server's wiring turns that into a data layer
source, so a module never imports the data layer.

Never edit a migration that has been merged. The ledger (`kernel.schema_migrations`) stores a checksum of each applied
file, and the runner refuses a changed, missing or out-of-order one. Fix a mistake with a new migration.

The rights on your tables are not written in a migration. After each migration the runner grants the application login
SELECT, INSERT, UPDATE and DELETE on the tables of the source's schema, and the read login SELECT, by one fixed rule.

### What a migration may contain

Only these, each in its checked form. Everything else is refused by default, with a message.

- `CREATE TABLE`, plain or partitioned. A partitioned table and every one of its partitions are made in the same file, and
  each partition is checked like a table.
- `ALTER TABLE` with one of: add column, add constraint, validate constraint, set or drop NOT NULL, set or drop a default,
  and (in a contract file) drop column or constraint.
- `CREATE INDEX CONCURRENTLY` and `DROP INDEX CONCURRENTLY IF EXISTS`, each alone in a `NNNN_name.notx.sql` file. An index
  on a table made in the same file may be plain.
- `COMMENT ON TABLE` and `COMMENT ON COLUMN`.
- `SELECT kernel.wall('schema.table')`, the one way a table gets row-level security.

Not allowed, so no function, trigger, view, materialized view, domain, enum, extension, grant or revoke, SET or RESET or
`set_config`, COPY, INSERT, UPDATE or DELETE, `DO`, `UNLOGGED` or `TEMP` table, or anything that names another schema.
A status is a text column with a CHECK. The kernel's own migrations may also create a function, as listed with its reason
in `quality/rules.json`.

### Changing a table that has rows

The older build keeps running while the new one starts, so every change is made in steps that are safe at each step.

- Add a column as nullable, or with a constant default. Fill it in batches from a job. Prove it NOT NULL by adding
  `CHECK (col IS NOT NULL) NOT VALID`, then `VALIDATE CONSTRAINT` in a later file, then `SET NOT NULL`.
- Add a CHECK or a foreign key `NOT VALID`, and validate it in a later file.
- Add a unique constraint by building a unique index `CONCURRENTLY` first, then `ADD CONSTRAINT ... USING INDEX`.
- Build an index on an existing table `CONCURRENTLY`, alone in a `.notx.sql` file, with `IF NOT EXISTS`. If the build
  fails it leaves an invalid index; the next run of the file drops it (concurrently) and builds it again, and leaves
  other invalid indexes alone.
- Drop and rename only in a file named `NNNN_contract_name.sql`, after no running build uses the old name.

## Add a table

Every table of an Organization looks like this (the example in `internal/testlib/fixture/migrations` is a working one):

- `org_id uuid NOT NULL` is the first column, and the primary key is `(org_id, id)` with `id uuid`. Ids are UUIDv7 made
  in Go.
- `SELECT kernel.wall('schema.table')` after the table (and after each partition). It enables and forces row-level
  security and makes exactly one policy, for every command and every role. No migration writes a policy; the check
  compares the policies of every table with the one the wall makes, to the letter, so an extra permissive policy cannot
  widen what a session sees.
- Foreign keys to another such table carry `org_id` on both sides.
- Unique indexes start with `org_id`.

A table of the installation as a whole is listed in the `migrations.global_tables` list of `quality/rules.json`, with a
reason. Keep that list short: adding to it is a design decision, not a way to silence the check, and a test names every
entry so growth shows up in review.

Binding the Organization for a transaction belongs to the tenancy part of the kernel, which is built on top of this layer
(see the note in `kernel/data/doc.go`).

## Add a query

Write the SQL in a `.sql` file in the queries directory beside the package, one statement under each `-- name:` line,
and run `make generate`. sqlc turns it into typed Go that is committed. A query is a SELECT, INSERT, UPDATE or DELETE
and nothing else: no SET, DO, CALL, VACUUM, TRUNCATE, COPY or DDL, and no `set_config` outside the directories listed in
`quality/rules.json`. The check reads the query files too.

### Patterns for a list screen

Each of these is in `internal/testlib/fixture/queries/patterns.sql` and is run by a test in
`internal/testlib/fixture/fixturedb`, so the page cannot drift from what works.

**Optional filters.** A parameter written `sqlc.narg('state')` can be NULL, and a filter that was left out matches
everything. The generated parameter is a pointer.

```sql
WHERE org_id = @org_id
  AND (sqlc.narg('state')::text IS NULL OR state = sqlc.narg('state')::text)
```

**An IN list.** Send the ids as one array, never build the list into the text.

```sql
WHERE org_id = @org_id AND id = ANY(@ids::uuid[])
```

**Sorting by a closed set of columns.** The caller picks a name; the query maps it to a column. The column is never taken
from the caller as text, and any other name sorts by the default.

```sql
ORDER BY CASE WHEN @sort::text = 'created' THEN created_at END,
         CASE WHEN @sort::text = 'state' THEN state END,
         name, id
```

**Keyset paging.** Ask for the rows after the last one seen, in a total order that ends in the id, and take one page.
It stays fast on the last page, and no row is skipped or repeated when rows are added while the user pages.

```sql
WHERE org_id = @org_id AND (name, id) > (@after_name::text, @after_id::uuid)
ORDER BY name, id
LIMIT @page_size
```

**Bulk insert.** Pass each column as an array and let the database zip them into rows, in one statement.

```sql
INSERT INTO fixture.widgets (org_id, id, name)
SELECT @org_id::uuid, unnest(@ids::uuid[]), unnest(@names::text[])
RETURNING *;
```

If you need something these do not cover (a very large load, say), ask for one reviewed helper in the data layer; do not
reach for the driver.

## The conventions

- Ids are `uuid`. Columns ending in `_id` are `uuid`.
- An instant is `timestamptz` named `*_at`. A day is `date` named `*_on`. A duration is `bigint` named `*_ms`. (The only
  non-uuid parts of a primary key are the time columns a table is partitioned by.)
- A status held as text has a CHECK that lists its values.
- Booleans are named `is_`, `has_` or `allow_` and are NOT NULL.
- Names are snake_case. A constraint is `table_columns_pkey|key|fkey|check`, an index is `table_columns_idx` (or
  `_key` when unique).
- Every foreign key has an index that starts with its columns.
- A column has one of these types: uuid, text, bool, int2, int4, int8, numeric, float4, float8, date, timestamptz, jsonb,
  bytea, interval (or an array of one).

## What the checks refuse

`tools/migcheck` runs inside `make arch`, and so in the pipeline. It reads the statements with the PostgreSQL parser
itself (so layout does not matter and a file that is not PostgreSQL fails), and reads the catalogue of a migrated
throwaway database (so it sees the real result, even for a partitioned table). Each rule has a fixture under
`tools/migcheck/testdata` that it must refuse; a test fails if a rule has none.

Statements: anything not listed above; a name without its schema, or in a schema that is not the source's own; a column
type outside the list, a default that is more than a constant or `now()`, an identity or generated column; a table that is
unlogged or temporary, made with INHERITS or LIKE, or a partition whose parent is not made in the same file; an ALTER
action outside the closed set; a DROP, rename or change of type outside the rules above; SET NOT NULL without a validated
proof; a NOT NULL column without a default; a volatile default; a constraint that is not NOT VALID; a unique constraint
not built from an index; an index not built concurrently, or concurrently inside a transaction; a `.notx.sql` file of
anything but one index statement; an index method other than btree, gin or brin; a `kernel.wall` call that is not exactly
`SELECT kernel.wall('schema.table')` on a table of the source; a function outside the kernel, or one with SECURITY DEFINER.

Structure: primary key of uuid; id columns uuid; time columns; status checks; booleans; Organization column; row-level
security enabled and forced; exactly the one canonical policy; foreign keys carrying `org_id`; unique indexes leading with
`org_id`; indexed foreign keys; naming; constraints never validated; invalid indexes; tables in a schema no source owns;
any relation that is not a plain table or its index; any function, trigger, type or extension; stale or contradictory
entries in the global list. Domains and arrays are read as the type they come to, so wrapping a type does not hide it.

The check parses with PostgreSQL's own parser, as a C library (cgo), so building the checks needs a C compiler. The
pipeline image has one. Each of `make check`'s gates runs the architecture and migration checks once.
