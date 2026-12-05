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

If nothing limits a `grows`, `queue` or `rollup` table, its `Bound` begins with `store.NoBound` (`NONE TODAY: why`), for example `NoBound + ": append-only history, never removed"`. Such a table must also be named in `quality/growth-baseline.json`. That list can only shrink, and it is frozen to the tables that existed at the last shipped migration (93): `TestUnboundedListHoldsOnlyTablesThatHadShipped` in `internal/engine` fails if it names a table that no migration up to 93 creates. So a table created by a new migration can never be put on the list: every new table must have a real bound. Keeping a table on the list after it gained a bound also fails (lower it with `make growth-update`).

A bound counts only if it is on by default. A retention setting that is off until an administrator sets it (`history.retain` for `config_changes`) is not a bound: say `NONE TODAY` and name the setting in the text. A rule that removes rows only for some rows is described as it is: Flights that Launch (deploy), push an image, are rolled back to, release, keep an artifact, register a manifest, save infrastructure state or propose work are kept forever (`protectedBy` in `internal/store/history.go`), so the tables that hang on a Flight are listed as unbounded. Queues cleared only when the next consumer claims work (`work_claims`, `inspect_requests`, `inspect_chunks`) keep their rows if the consumer stops; the bound says so. A `small` table cannot say `NONE TODAY`: a table nothing limits is not small.

## How to add a table

1. Write the migration (see [Writing a migration](/development/migrations)). Create the indexes in the same migration: the table is empty then, so building them is free.
2. Add one line to `store.Tables` in `internal/store/tables.go`: the wall class (see [Every table has an owner](/development/the-wall)), then `Growth`, `Bound` and `BoundKey`.
3. If the table grows with activity, write the retention rule in the same change, and say in `Bound` where it lives. If you cannot, you must say `NONE TODAY` and you cannot add it to `quality/growth-baseline.json`, so the check fails: a table that grows needs a bound before it lands.
4. Run `go test ./internal/store/... ./internal/archtest/...` and `go test -run 'Registry|Lint' ./internal/engine/`.

The tests that hold this: `TestEveryTableDeclaresGrowth` (every table has a class, a bound and a key; the unbounded list only shrinks) in `internal/archtest`, and `TestRegistryMigrationsAndSchemaAgreeOnTheTables` and `TestEveryTableIsInTheRegistry` in `internal/engine` (a table that a migration creates but the registry lacks fails, on SQLite and on PostgreSQL).

## The migration lint

`TestRegisteredMigrationsPassTheLint` in `internal/engine` reads the SQL of every registered migration and refuses what the rules below forbid. Migrations that shipped before the lint (1 to 93) cannot be changed, so their findings are on `quality/migration-lint-baseline.json`, which also only shrinks (`make migration-lint-update`). A migration after 93 has no baseline entry: it must be clean, or carry a declared exemption (below). Each rule is shown on a sample under `internal/engine/testdata/migration_lint/`.

A table counts as one that can be large when its class is `grows`, `queue` or `rollup`. A table made by the same migration is empty, so anything may be done to it there.

| Rule | It refuses | Do this instead |
|---|---|---|
| `additive-breaks-old-code` | A migration marked additive that drops or renames a column or table, changes a column's type, sets NOT NULL, or adds a NOT NULL column without a DEFAULT to a table that already exists. | Mark the migration breaking (it raises the minimum code schema), or split it: add the new column with a default now and remove the old one in a later breaking migration. |
| `large-index-not-concurrent` | `CREATE INDEX` on an existing table that can be large. On PostgreSQL the build blocks writes for as long as it takes. | Create the index in the migration that creates the table, or make the migration an online one and build it in an `indexStep` (`CREATE INDEX CONCURRENTLY`, outside the transaction): [how](/development/migrations#online-migrations-changing-a-big-table-without-a-lock). |
| `large-table-rewrite` | On an existing large table: a column type change, SET NOT NULL, a column added with a volatile default (a function, `{{RAND}}`), a table-wide `UPDATE` or `DELETE`, `INSERT ... SELECT` copies, `DROP TABLE`, or a rename (copy-drop-recreate). | Add the column with a constant default and backfill in batches in a `backfillStep`, or make a new table and fill it in batches. A small table may be rebuilt by copy. |
| `large-constraint-one-step` | A foreign key, check or unique constraint, or a column with `REFERENCES` or `UNIQUE`, added to an existing large table in one step. | Add a foreign key or check `NOT VALID` and validate it later (`addConstraintStep`, `validateStep`); build a unique index first and attach it with `USING INDEX` (`swapKeyStep`). |
| `new-table-has-no-class` | A table that a migration creates and the registry does not list. | Add its line to `internal/store/tables.go` with `Growth`, `Bound` and `BoundKey`. |
| `dialect-raw-sql` | SQL that differs between SQLite and PostgreSQL written out raw: `AUTOINCREMENT`, `BIGSERIAL`, `BYTEA`, `BLOB` or `SERIAL` as a type, `PRAGMA`, `::` casts, `JSONB`, `ILIKE`, `INSTR`, `STRPOS`, `RANDOMBLOB`, `MD5`, `DATE_TRUNC` and the like. | Use the placeholders `{{ID}}`, `{{BIG}}`, `{{BYTES}}`, `{{RAND}}`, `{{INSTR}}`, `{{RLSOFF}}`, or add a placeholder to `store.Render`. |
| `concurrently-in-migration` | `CREATE INDEX CONCURRENTLY`. It is PostgreSQL only and cannot run inside the migration's transaction. | Build the index in an `indexStep` of an online migration, which runs outside the transaction. |
| `online-backfill-unbounded` | In a step: an `UPDATE`, `DELETE` or `INSERT ... SELECT` on a table that can be large that is not a declared backfill, or a backfill with no batch bound, a bound above 10,000 rows, or a statement that does not carry the batch's bounds. | Use `backfillStep`, which walks the table by its key in batches, each its own short transaction. |
| `contract-without-conditions` | A `contract` migration that is not breaking or that names no online migration it needs. | Declare it breaking and list the online migrations whose steps must be complete first (`needs`). |
| `online-without-steps` | An `online` or `contract` migration with no steps. | An ordinary migration is a startup one: list it with the others. |

A startup migration runs in one transaction, and the lint reads its SQL as written, before the placeholders are filled in. For an online or contract migration it reads the migration's own SQL the same way and then each step, with the rules that make sense outside the transaction: a concurrent index build is allowed, a constraint added `NOT VALID` or attached `USING INDEX` is allowed, `SET NOT NULL` is allowed after a `VALIDATE CONSTRAINT`, and a plain index, a one-step constraint or a rewrite is still refused. A step runs after the transaction, so a table the migration made is not empty by then.

### What the lint reads

The lint reads each statement with comments (`--` and `/* */`) removed, string literals emptied, quoted identifiers unquoted and schema names (`public.items`) ignored, split at every `;` that is outside a literal. It reads each action of an `ALTER TABLE` that has several, separated by commas; `CREATE TABLE ... AS SELECT`, `INSERT` or `REPLACE INTO ... SELECT`, and `UPDATE` or `DELETE` also behind a `WITH`; an unnamed `CREATE INDEX ON t`; and a `CHECK`, `UNIQUE` or `REFERENCES` on an added column. A column called `serial` or `blob`, the word `md5` or `concurrently` in a name or a string, and a parenthesised constant default such as `DEFAULT ('a')` are not findings. An `UPDATE` or `DELETE` is a finding only on a table that can be large.

## Declared exemptions

Online steps now exist: an index, a key change, a `NOT VALID` constraint and a batched backfill on a large table are steps, not exemptions, and `quality/migration-lint-exemptions.json` is empty and stays empty for them. An exemption is only for what a step cannot do, a rewrite of a whole large table (a column type change, say). Before online steps existed, a migration that had to add an Organization column and unique indexes to a table that can be large (as migration 93 did) could not meet three of the rules: `large-index-not-concurrent`, `large-table-rewrite` and `large-constraint-one-step`. Such a migration may still carry a declared exemption in `quality/migration-lint-exemptions.json`: the migration number, the rule, the table and a written cost note. The note says which tables, why the change cannot wait for online steps, the expected lock time at the largest realistic table size, and how that was estimated. The lint fails when:

- an exemption has no note, or a note that does not give a lock time and how it was estimated;
- it names a rule other than those three (`additive-breaks-old-code`, `new-table-has-no-class` and `dialect-raw-sql` can never be exempted);
- it names a migration that is not a new one (the migrations up to 93 use the baseline);
- it names a table the migration does not touch;
- it is unused, because the migration has no such finding.

Exemptions are temporary. They are listed for the project owner to read at each release. The migrations that shipped with such findings are on the baseline above, not here; once nothing needs an exemption, delete the file, the exemption code in `migrations_lint_run_test.go`, and this section.

The lint baseline cannot be raised by `make migration-lint-update`: the update compares with the committed file (`git show HEAD:quality/migration-lint-baseline.json`) and refuses a finding that file does not have, so emptying the file first does not help.
