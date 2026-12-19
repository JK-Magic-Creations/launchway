---
title: "Migration check: internals"
level: internals
status: exists
question: "Which rules does the migration check apply, and how?"
---

# Migration check: internals

**Question.** Which rules does the migration check apply, and how?

**Up:** [Migrations](../architecture/data/migrations.md)  
**Down:** [Add a migration](add-a-migration.md) · [Schema](../reference/schema.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `Check`, `CheckPool`, `Discover` | `tools/migcheck/check.go` | Runs both halves; reads the catalog through a read-only transaction; finds the sources |
| `CheckStatements` | `tools/migcheck/statements.go` | Parses every migration file with a PostgreSQL parser and applies the statement rules |
| `CheckCatalogue` | `tools/migcheck/catalog.go` | Reads the migrated database and applies the catalog rules |
| `CheckQueries` | `tools/migcheck/queries.go`, `layout.go` | Reads the query files and the sqlc layout |
| `expressionProblems` | `tools/migcheck/expressions.go` | Lists the functions, operators and expression kinds a statement may use |
| `Rules`, `LoadRules` | `tools/migcheck/rules.go` | The `migrations` object of `quality/rules.json` |
| `Finding` | `tools/migcheck/finding.go` | Rule id, place and message; rule ids are constants |

## Algorithm

The check has three parts. It has no command line; `make arch` runs it as a Go test.

1. **Statements.** For each file, in the order the runner uses, `CheckStatements` parses the SQL. A file that does not parse gives `invalid-sql`. Each statement is matched against the kinds a migration may hold; any other kind gives `unlisted-statement` with a hint. The rules of the kinds apply. The state of tables made by earlier files is kept per source: a table made by an earlier file counts as having rows, and a table made in the same file does not.
2. **Catalog.** `CheckCatalogue` runs against a database migrated as the owner login with exactly the sources under check. It reads each table's columns, keys, indexes, policies and constraints and applies the catalog rules. It also lists every object in the schemas and refuses what a migration may not make.
3. **Queries.** `CheckQueries` parses each `-- name:` query under the directories `sqlc.yaml` lists and applies the query rules.

`Discover` returns `kernel/data/migrations` and each `modules/*/migrations`. Any other `kernel/*/migrations` is refused: the kernel has one source and one numbering.

### Statement rules (37)

`invalid-sql`, `unlisted-statement`, `schema-qualified`, `own-schema`, `forbidden-type`, `column-default`, `persistence`, `partition`, `alter-action`, `drop`, `rename`, `alter-type`, `set-not-null`, `add-column-not-null`, `volatile-default`, `constraint-not-valid`, `unique-using-index`, `index-concurrently`, `concurrently-needs-notx`, `notx-shape`, `drop-index`, `index-method`, `wall-form`, `security-definer`, `comment-target`, `kernel-only`, `unlisted-function`, `unlisted-operator`, `unlisted-expression`, `index-option`, `index-only`, `identifier`, `expand-tightens`, `removing-shape`, `change-default`, `partitioned-shape`, `removing-checked`. The reason for each is in the table on [Migrations](../architecture/data/migrations.md#rules-for-a-migration).

Details that table does not give:

- A column type is one of 14: `uuid`, `text`, `bool`, `int2`, `int4`, `int8`, `numeric`, `float4`, `float8`, `date`, `timestamptz`, `jsonb`, `bytea`, `interval`.
- A default is a constant, a cast of a constant, `now()` or `transaction_timestamp()`. A generated or identity column is refused.
- A `.notx.sql` file holds one statement: `CREATE INDEX CONCURRENTLY IF NOT EXISTS` or `DROP INDEX CONCURRENTLY IF EXISTS`.
- A contract file is named `NNNN_contract_name.sql`. It is the only file that may drop a column or constraint or rename.
- A removing file of the kernel is held to what the start-up check reads of a migration not applied yet (`removing-checked`): a trigger it creates is a plain `CREATE TRIGGER` of a name no earlier file made, never `CREATE OR REPLACE TRIGGER`, and it writes none of the functions of the check at commit (`data.UnitFunctionNames`). The start-up check lets what such a file adds be missing until it is applied, and reads its trigger names and function bodies from the file; a replaced trigger or function would stay in the database with its older definition, and the build would be refused while the file waits.
- Every file is one of two kinds, and its name says which. An expanding file (any other name) leaves an older build's reads and writes as they were; a removing file (`NNNN_contract_name.sql`) removes, tightens or changes in place, and does nothing else (`removing-shape`). The rule for an expanding file is simple on purpose, and proves nothing about values:
  - On a table an earlier file made, and on a new partition of one (at any depth), no constraint of any kind is added, valid or not: no CHECK, `NOT NULL`, unique index, primary key or foreign key, on old columns or new ones, and no `DEFAULT` partition (`expand-tightens`). Those go in a removing file, after the rollout. Renames are followed, so a renamed table is still an older one.
  - One exception, a widening: a CHECK that only lists the words a column may hold (`col IN ('a', 'b')`, or the `col = ANY (ARRAY[...])` form PostgreSQL prints) may be replaced in an expanding file by a list of the same column that holds every word of the old one and at least one more. The file drops the old constraint, which the check knows by its name from the earlier files, and adds the new one `NOT VALID` on the same table; a list that is equal, shorter, of another column, with another predicate, a cast, a `NOT`, an `OR` or an `AND`, or one that is valid at once, is refused by the rules above. The check reads the parsed statements and nothing else. The added constraint is owed a `VALIDATE CONSTRAINT` in a later file, and the check fails at the end of the set if none comes (`constraint-not-valid`). What the tool cannot see is the other half of the duty: an older build must tolerate reading the new word, in its parsers, enums, exports and verifiers, before any entry that holds it is written.
  - A constraint added `NOT VALID` to a table an earlier file made is not validated in the same file: the scan would run under the lock the file holds until it commits (`constraint-not-valid`).
  - A column added to such a table is nullable. Its default, if it has one, is on a closed list for its type, with no cast: an integer literal in range on `int2`, `int4` or `int8`; `true` or `false` on `bool`; a string literal on `text`; `'{}'` or `'[]'` on `jsonb`; `now()`, `transaction_timestamp()` or `CURRENT_TIMESTAMP` on `timestamptz`. Anything else is refused (`column-default`). A default, once set, is not changed (`change-default`) or taken away (`drop`).
  - A new table may carry any constraint. A foreign key from it to a table whose rows an older build may delete or update (one an earlier file made, or a new one that cascades from one) references the primary key, `ON DELETE CASCADE ON UPDATE CASCADE`: no rule keeps a primary key from changing (`expand-tightens`).
  - An index that is not unique may be built, `CONCURRENTLY` on a table that has rows. On an older table it is a b-tree whose keys and included columns are plain columns of a small fixed-size type (`uuid`, `bool`, `int2`, `int4`, `int8`, `date`, `timestamptz`), and whose predicate is `col IS [NOT] NULL` or a column compared with a literal of its own type, joined by `AND` (`expand-tightens`). Text, `bytea`, `jsonb`, arrays and `numeric` are never keys there, whatever CHECK they carry. Every other index on an older table goes in a removing file.
  - A wall goes only on a table the same file makes. No trigger is made, and no function an earlier file made is replaced: both change what an older build's writes do (`expand-tightens`). `NOT NULL` is not taken away: an older build reads the column into a value that cannot be NULL (`drop`).
  - `IF NOT EXISTS` on `CREATE TABLE` or `ADD COLUMN` is refused, so an existing table or column is never taken for a new one (`alter-action`). On `CREATE INDEX` it is harmless: the check judges an index by its table, not by whether the index is new.
  - The cost is accepted: a few harmless changes, such as a constraint on a column the same release added, wait a release.
  - No default is taken away and no index is dropped (`drop`). No default is set on a column the same file does not add (`change-default`).
  - A boolean column must end `NOT NULL` and a status column needs its CHECK (catalog rules). On an older table, those come in removing files after the column is added.
- A removing file may do each of those as its tightening.
- These rules hold for kernel files numbered above the kernel's baseline, the last file of the foundation, and for every file of a module (`kernelBaseline` and `appliedThrough` in `tools/migcheck/kinds.go`, their one definition). The baseline spares an expanding file at or below it only these rules, which protect an older build during a rollout; every other rule, `IF NOT EXISTS` on a new table or column included, holds for it as for any file. A removing file exists only for a rollout, and is held to these rules at any number. Those files are never edited: the runner refuses an applied file whose checksum changed (`ErrChanged`).
- The check judges each file against the schema the file before it left; it cannot see releases. The operator applies one release at a time: its expanding files before its rollout, its removing files after it. The server enforces the outcome at start: it refuses a schema that lacks an expanding file of its build (`ErrBehind`), which is what a removing file held back before the rollout, and the files after it, leave behind, and one that holds a removing file it does not know (`ErrAhead`).
- An expression may call the 16 functions `now`, `transaction_timestamp`, `lower`, `upper`, `length`, `char_length`, `octet_length`, `btrim`, `ltrim`, `rtrim`, `abs`, `jsonb_typeof`, `jsonb_array_length`, `starts_with`, `position` and `substring`, the last only as `substring(text from n for m)` with whole numbers, and the operators in a closed list. A cast to `reg*`, `oid`, `xml`, `xid`, `cid` or `tid`, an XML expression and a collation are refused.
- An index method is `btree`, `gin` or `brin`.
- A name is lower-case letters, digits and underscores, starts with a letter and has at most 63 bytes.
- A function or trigger is allowed only in the kernel source and only as `quality/rules.json` lists it (`create-function`, `create-trig`). A function is `SECURITY INVOKER`. A trigger is a `BEFORE ROW` trigger on a kernel table that runs a kernel function. The kernel functions are `wall`, `bind_for_write`, `sweep_batch`, `organizations_guard` and `unit_written`; the kernel trigger is `organizations_guard`, and the triggers of the mark of a write are made only by `kernel.wall` (rule `wall-mark`).

### Catalog rules (21)

| Rule | What it requires |
|---|---|
| `primary-key-uuid` | Every table has a primary key made of `uuid` columns |
| `id-column-uuid` | A column named `id` is `uuid` |
| `walled-id` | A walled table has a `uuid` column `id`, and it is part of the primary key |
| `time-column` | An instant is `timestamptz` named `*_at`; a day is `date` named `*_on`; a duration is `bigint` named `*_ms` |
| `status-check` | A status column of type text has a `CHECK (col IN (...))` |
| `boolean-column` | A boolean is named `is_`, `has_` or `allow_` and is `NOT NULL` |
| `scope-column` | A table has `org_id uuid NOT NULL` as its first column, or is a listed global table |
| `row-security` | A walled table has row-level security enabled and forced |
| `policy-exact` | A walled table has exactly one policy, the one `kernel.wall` makes |
| `wall-mark` | A walled table, a partition included, has exactly the four enabled statement triggers `kernel.wall` makes (`unit_written_insert`, `_update`, `_delete`, `_truncate`), each calling `kernel.unit_written` with the name of the table's root; a global table has none |
| `scoped-foreign-key` | A reference to a walled table names `org_id` on both sides; a global table may not reference a walled one |
| `scoped-unique-index` | A unique index on a walled table starts with `org_id` |
| `scoped-index` | An index on a walled table starts with `org_id`; `unscoped_indexes` in `quality/rules.json` lists exceptions (none on `main`) |
| `foreign-key-index` | Some index starts with the columns of each foreign key |
| `naming` | Tables, columns, constraints and indexes are snake case; a constraint is `TABLE_..._suffix`; an index is `TABLE_COLUMNS_key` or `TABLE_COLUMNS_idx` |
| `unvalidated-constraint` | No constraint remains `NOT VALID` and no index remains invalid |
| `global-table-listed` | Every table the rules file lists as global exists in a migrated schema |
| `global-table-has-scope` | A listed global table has no `org_id` column |

The repository's rules list no global table outside the kernel's schema: every table of a module belongs to an Organization and is behind the wall (`TestNoTableOfAModuleIsGlobal`). The fixtures of the check list tables of their own source as global to prove the rules above.
| `relation-kind` | Every relation is a plain, logged table |
| `unlisted-object` | A migration makes no object kind the check does not read (for example a view or a type) |
| `schema-owner` | Every schema belongs to a source and is named after it |

### Query rules (6)

| Rule | What it requires |
|---|---|
| `query-shape` | Each file parses, and the number of statements equals the number of `-- name:` lines |
| `query-kind` | A statement is `SELECT`, `INSERT`, `UPDATE` or `DELETE`; `SELECT INTO` is refused |
| `query-call` | A query calls only the functions of its directory's kind; no query calls `set_config` on the mark of a unit's writes, `current_setting` of a `launchway.` setting is read only by the end check of units (the mark) and the policy, and `set_config` of a name given at run time only by the tenancy part |
| `query-operator` | Operators come from the closed list |
| `query-relation` | An application query does not read schema `kernel`, another module's schema, the catalog, `information_schema` or a `pg_*` relation, and a module's query names every table with its schema; no directory but the tenancy part's writes `kernel.module_settings` |
| `query-layout` | One root `sqlc.yaml`; output directories hold only `db.go`, `models.go` and `NAME.sql.go`; query and output directories are unique per entry |

The classification adds its own rules to the same run: the declaration rules, the query rules `sealed-query`, `sealed-override` and `operational-flow`, and the catalog rule `class-catalogue`. They are in [The classification checks](../internals/classification/checks.md).

Directory kinds, from `quality/rules.json` `query_dirs`: `system` (catalog reads and the migration lock), `tenancy` (the system's plus `pg_advisory_xact_lock`, `hashtextextended`, `set_config`, `kernel.sweep_batch`, `kernel.bind_for_write`) and `fixture` (the test fixture's own list). An application directory gets none of those. A directory of the `idempotency` kind (the API part's keys) or the `directory` kind (the identity part's global tables) lists the tables it may use and the statements it may run on each (`tables`), and a `system` directory may list them too and is then held to the list (the blob part's does): a query that names another table, or does more to one, is refused.

### The sole writer of a table, and what is outside it

The check names one table that a single directory writes: `kernel.module_settings` (the value an operator gives one Organization for a setting of a module). Only two queries of `kernel/tenancy/queries`, `SetModuleSetting` and `ClearModuleSetting`, may insert into, update, delete from or merge into it, anywhere in a statement (a `WITH` clause included); a query of another directory, or a third query of that one, is refused under `query-relation`. The names are in the check itself (`soleWriters` in `tools/migcheck`), so a new writer fails the gate until the owner adds it. The two acts that run them record each change in the installation's trail in the same transaction, which a test holds (`TestASettingAndItsEntryCommitTogether`), and a second test holds that no other function of the tenancy part runs them (`TestOnlyTheOperatorsActsRunTheStatementsThatWriteSettings`).

The rule reads the `.sql` files of the directories of queries. It does not see what is sent as raw text: the rule `statement-call` lets the code of `kernel/data` (the migration runner, the wall and the partitioned builds) and `internal/testlib` send hand-written statements, a trusted exception this rule does not change and does not cover. The deletion of an Organization's rows by `kernel.sweep_batch` (a function the tenancy part calls, which empties every walled table, this one among them) is outside the rule too. The database itself refuses an unrecorded change of the table only under the mark of housekeeping ([Modules, known limits](../architecture/modules/index.md#known-limits)).

## State machine

None. The check reads files and a database and holds no state between runs.

## Transactions and locks

`CheckPool` runs `Check` in one read-only `Unbound` transaction. The check takes no locks beyond the shared locks of catalog reads.

## Concurrent cases

None. The check reads a database that nothing else writes: the test creates it from a template for one test.

## Complexity and scale

The statement check is linear in the size of the files. The catalog check reads a fixed number of catalog queries and then works in memory per table. The check runs once per build, so no scale target applies and no test measures it.

## Constants

| Name | Value | File |
|---|---|---|
| Column types | 14, listed above | `statements.go` |
| Allowed migration functions | 14 | `expressions.go` (`migrationFunctions`) |
| Index methods | `btree`, `gin`, `brin` | `statements.go` |
| Identifier length | 63 bytes | `statements.go` |
| Scope column | `org_id` | `quality/rules.json` `migrations.scope_column` |
| Global tables | 20 | `quality/rules.json` `migrations.global_tables` |
| Coverage floor | 80 percent | `quality/rules.json` `coverage_floor` |

## Errors

The check returns findings, not errors, for what it refuses; an error means the check could not run (for example `data.ErrInvalidMigration` from `Load`, or a rules file with an unknown field, which `LoadRules` refuses). A finding prints as `where: [rule] message`, and the message says what to do instead.

## Tests

`tools/migcheck/check_test.go` holds the proof that each rule works.

- `TestEachStatementRuleRefusesItsFixtures`, `TestTheCatalogueRulesRefuseTheirFixturesAndPassTheControls` and `TestEachQueryRuleRefusesItsFixturesAndTheControlsPass` fail when a rule has no fixture that violates it.
- `TestNoFixtureIsForAnUnknownRule` fails when a fixture names a rule that does not exist.
- `TestTheClosedListsArePinned` and `TestTheExemptionListsAreExactlyThese` pin the function, operator, global-table, kernel-statement and index-exception lists, so a list grows only with a visible edit.
- `TestLoadRulesRefusesWhatItCannotUse` and `TestDiscoverFindsModuleMigrationsAndRefusesStrayKernelOnes` cover the rules file and the discovery.
- `TestTheRepositoryMigrationsFollowTheConventions` runs the whole check on the repository's migrations and queries, and fails when the catalog holds no table.
