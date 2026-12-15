---
title: "Add a migration"
level: how-to
status: exists
question: "How do I change the schema?"
---

# Add a migration

**Question.** How do I change the schema?

**Up:** [Migrations](../architecture/data/migrations.md)

## Steps

1. Find the source: `kernel/data/migrations` for the kernel, `modules/<name>/migrations` for a module. Take the next number, written with four digits, with no gap: `0005_add_color.sql` after `0004_...`. Never edit a migration that has been applied; the runner refuses it (`ErrChanged`).
2. Write only statements the check lists, each in the checked form: `CREATE TABLE`, `ALTER TABLE`, `CREATE INDEX CONCURRENTLY`, `DROP INDEX CONCURRENTLY IF EXISTS`, `COMMENT` and `SELECT kernel.wall('schema.table')`. Name the schema in every object, and use only the schema of the source.
3. Choose the file kind:
   - A change that runs in a transaction: `NNNN_name.sql`.
   - An index on a table made by an earlier file: its own file `NNNN_name.notx.sql` holding the one statement, `CREATE INDEX CONCURRENTLY IF NOT EXISTS`.
   - An index on a partitioned table made by an earlier file: its own file `NNNN_name.partitioned.sql` holding `CREATE INDEX name ON schema.table (column, ...)`, nothing more; an index an older build's insert could fail on goes in a removing file of the same kind, `NNNN_contract_name.partitioned.sql`. The runner builds it on each partition and attaches it. To remove one later, plain `DROP INDEX schema.name`, without `IF EXISTS` or `CASCADE`, in a removing file `NNNN_contract_name.sql`.
   - Removing a column, constraint, index or default, renaming, or adding any constraint to a table an earlier file made (a CHECK, `NOT NULL`, unique index, primary key or foreign key, valid or not, on old or new columns; a wall, trigger or replaced function; `VALIDATE CONSTRAINT`, `SET NOT NULL`, `DROP NOT NULL`; an index on it other than a b-tree on plain columns of a small fixed-size type with a predicate that cannot raise): `NNNN_contract_name.sql`, in a release after no running build reads the old name or writes what the constraint refuses. A unique index built `CONCURRENTLY` on a table an earlier file made is `NNNN_contract_name.notx.sql`. Such a file adds nothing, and an expanding file removes and tightens nothing; neither changes the default of a column an older build writes.
4. Add in steps when the table already has rows. A new column is nullable; its default, if any, is a literal of its own type, or the time on a `timestamptz` (the list is in [Migration check](migration-check.md)). A constraint on the table is `NOT VALID` in a removing file and `VALIDATE CONSTRAINT` in a later one. A foreign key from a new table to an older one references its primary key, `ON DELETE CASCADE ON UPDATE CASCADE`. A `NOT NULL` is a validated `CHECK (col IS NOT NULL)` and then `SET NOT NULL`. A change of type is a new column, a fill, a switch and a contract file. No migration statement writes rows, so the fill runs as application code in batches inside `InOrg`, not as a migration.
5. Do not write `GRANT`, `CREATE SCHEMA`, `CREATE POLICY` or `CREATE FUNCTION` (the kernel source may hold the last as `quality/rules.json` lists it). The runner makes the schema and sets the rights after each file.
6. Run the checks: `make arch`. A finding names the rule and the change to make.
7. Run the tests that migrate: `make test`. The test template database is rebuilt when any migration changes.
8. Deploy the migration before the build that needs it: `server migrate` before the rollout applies the expanding files, and `server migrate -removing -older-builds-stopped` after it, once no server of the older build is left, applies the removing ones. The server checks the schema at start (`Pool.CheckSchema`): it refuses a schema that lacks an expanding migration the build has (`ErrBehind`) or holds a removing one the build does not know (`ErrAhead`), and accepts, with a warning naming them, expanding migrations ahead of it and removing ones still waiting for the run after the rollout. A new build starts while its removing migrations wait, because that run needs the older builds stopped, so nothing the build needs at start may be in a removing file: the start-up check of units of work expects the triggers and the functions of the migrations the database has applied, and so lets a trigger that a held removing file creates be missing until then (it reads the `CREATE TRIGGER` of the file, so no list of exceptions is kept). A removing file may not replace a trigger or write a function of the check at commit (`removing-checked`): the older definition would stay in the database until the file is applied. One that drops a trigger the check expects is not covered by the rule; the test below fails it. `TestTheBuildStartsWhileEachRemovingMigrationIsHeld` starts the build on a database made before each removing migration of the kernel and of every module, so a file that breaks the start fails it.

## What the gates check

| Gate | Rule or test | What it refuses |
|---|---|---|
| `arch` | Statement rules (37), such as `unlisted-statement`, `schema-qualified`, `own-schema`, `forbidden-type`, `column-default`, `volatile-default`, `add-column-not-null`, `set-not-null`, `constraint-not-valid`, `unique-using-index`, `index-concurrently`, `notx-shape`, `drop`, `rename`, `alter-type`, `security-definer`, `identifier`, `expand-tightens`, `removing-shape`, `change-default`, `partitioned-shape`, `removing-checked` | A statement or form outside the list, with the safe form in the message |
| `arch` | Catalog rules (20), such as `primary-key-uuid`, `time-column`, `status-check`, `boolean-column`, `scope-column`, `naming`, `unvalidated-constraint`, `foreign-key-index` | A migrated database that breaks the conventions |
| `test` | `TestMigrateRefusesFilesThatBreakTheRules` | A gap, repeat or bad name in the numbers, an empty file, a source registered twice |
| `test` | `TestMigrateRefusesAChangedPastMigration`, `TestMigrateRefusesAMissingPastMigration`, `TestPlanRefusesAMigrationAddedBehindTheLedger` | A changed, missing or out-of-order migration |
| `test` | `TestAFailedConcurrentIndexIsFoundAndRefused` | An invalid index left by a file |

[Migrations](../architecture/data/migrations.md#rules-for-a-migration) gives the reason for each rule.

## Done when

- `make arch` reports no finding and the migration tests pass.
- The file is numbered one above the source's highest and has not changed since it was committed.
- Every table made is walled (see [Add a walled table](add-a-walled-table.md)) or listed as global in `quality/rules.json` with a reason.
