# Growth classes, bounds and the migration lint {#growth-classes}

Every table in the registry (`internal/store/tables.go`) says how it grows and what limits it. A table that nothing limits is not forbidden, because the code has some today, but it is counted, listed and cannot be added to. The same classes tell the migration lint which tables a migration must treat with care.

## The classes

| Class (`Growth`) | What it holds | What bounds it |
|---|---|---|
| `small` (`GrowthSmall`) | Rows that people decide: settings, identity, one row per Repository or Organization, counters, keys, inventory. Pipeline throughput does not add rows. | Its own meaning: "one per person", "one per Repository". |
| `grows` (`GrowthGrows`) | Rows that activity adds: Flights and what hangs on them, events, comments, history, evidence, notices. | A retention rule that exists in the code, a cap, removal with a parent that is itself bounded, or, honestly, nothing today. |
| `queue` (`GrowthQueue`) | Work or leases in progress, sessions, tokens, deliveries. Rows leave when the work does, so the table stays small. | The rule that removes finished or expired rows. |
| `rollup` (`GrowthRollup`) | One row per key and period (a day, a week). It grows with time, not with volume. | A retention period on the period column. |

Choose by what writes to the table, not by its name. Find each `INSERT` into it: if a Flight, a push, a comment, a request or a timer adds rows, it is `grows`; if only a person editing settings does, it is `small`.

## What a table declares

```go
{Name: "events", Class: Pending, Stage: "S2", Growth: GrowthGrows, Bound: "removed with its Flight after the history retention (90 days by default; off on an upgraded installation until turned on)", BoundKey: "run_id"},
```

- `Growth`: one of the four classes. Required.
- `Bound`: plain words saying what limits the table **as the code is today**: the rule, with its default, and where it is off. Required for every table.
- `BoundKey`: the column the bound (or a later partition) keys on: a time column, or the parent's id when the parent's removal takes the rows. Required unless the table is `small`. The architecture test checks on SQLite and PostgreSQL that it is a real column.

If nothing limits a `grows`, `queue` or `rollup` table, its `Bound` begins with `store.NoBound` (`NONE TODAY: why`), for example `NoBound + ": append-only history, never removed"`. Such a table must also be named in `quality/growth-baseline.json`. That list can only shrink: adding a table to it fails the check, and so does keeping a table on it after it gained a bound (lower it with `make growth-update`). A `small` table cannot say `NONE TODAY`: a table nothing limits is not small.

## How to add a table

1. Write the migration (see [Writing a migration](/development/migrations)). Create the indexes in the same migration: the table is empty then, so building them is free.
2. Add one line to `store.Tables` in `internal/store/tables.go`: the wall class (see [Every table has an owner](/development/the-wall)), then `Growth`, `Bound` and `BoundKey`.
3. If the table grows with activity, write the retention rule in the same change, and say in `Bound` where it lives. If you cannot, you must say `NONE TODAY` and you cannot add it to `quality/growth-baseline.json`, so the check fails: a table that grows needs a bound before it lands.
4. Run `go test ./internal/store/... ./internal/archtest/...` and `go test -run 'Registry|Lint' ./internal/engine/`.

The tests that hold this: `TestEveryTableDeclaresGrowth` (every table has a class, a bound and a key; the unbounded list only shrinks) in `internal/archtest`, and `TestRegistryMigrationsAndSchemaAgreeOnTheTables` and `TestEveryTableIsInTheRegistry` in `internal/engine` (a table that a migration creates but the registry lacks fails, on SQLite and on PostgreSQL).

## The migration lint

`TestRegisteredMigrationsPassTheLint` in `internal/engine` reads the SQL of every registered migration and refuses what the rules below forbid. Migrations that shipped before the lint (1 to 93) cannot be changed, so their findings are on `quality/migration-lint-baseline.json`, which also only shrinks (`make migration-lint-update`). A migration after 93 has no baseline entry and no exemption: it must be clean. Each rule is shown on a sample under `internal/engine/testdata/migration_lint/`.

A table counts as one that can be large when its class is `grows`, `queue` or `rollup`. A table made by the same migration is empty, so anything may be done to it there.

| Rule | It refuses | Do this instead |
|---|---|---|
| `additive-breaks-old-code` | A migration marked additive that drops or renames a column or table, changes a column's type, sets NOT NULL, or adds a NOT NULL column without a DEFAULT to a table that already exists. | Mark the migration breaking (it raises the minimum code schema), or split it: add the new column with a default now and remove the old one in a later breaking migration. |
| `large-index-not-concurrent` | `CREATE INDEX` on an existing table that can be large. On PostgreSQL the build blocks writes for as long as it takes. | Create the index in the migration that creates the table. Online steps (building it concurrently outside the migration transaction) are planned; until then leave the index out and ask. |
| `large-table-rewrite` | On an existing large table: a column type change, SET NOT NULL, a column added with a volatile default (a function, `{{RAND}}`), a table-wide `UPDATE` or `DELETE`, `INSERT ... SELECT` copies, `DROP TABLE`, or a rename (copy-drop-recreate). | Add the column with a constant default and backfill in batches outside the migration, or make a new table and fill it in batches. A small table may be rebuilt by copy. |
| `large-constraint-one-step` | A foreign key, check or unique constraint, or a column with `REFERENCES` or `UNIQUE`, added to an existing large table in one step. | Add a foreign key or check `NOT VALID` and validate it later; build a unique index first and attach it with `USING INDEX`. |
| `new-table-has-no-class` | A table that a migration creates and the registry does not list. | Add its line to `internal/store/tables.go` with `Growth`, `Bound` and `BoundKey`. |
| `dialect-raw-sql` | SQL that differs between SQLite and PostgreSQL written out raw: `AUTOINCREMENT`, `BIGSERIAL`, `BYTEA`, `BLOB` or `SERIAL` as a type, `PRAGMA`, `::` casts, `JSONB`, `ILIKE`, `INSTR`, `STRPOS`, `RANDOMBLOB`, `MD5`, `DATE_TRUNC` and the like. | Use the placeholders `{{ID}}`, `{{BIG}}`, `{{BYTES}}`, `{{RAND}}`, `{{INSTR}}`, `{{RLSOFF}}`, or add a placeholder to `store.Render`. |
| `concurrently-in-migration` | `CREATE INDEX CONCURRENTLY`. It is PostgreSQL only and cannot run inside the migration's transaction. | Online steps will own it; a migration cannot use it. |

Every migration runs in one transaction, and the lint reads its SQL as written, before the placeholders are filled in.
