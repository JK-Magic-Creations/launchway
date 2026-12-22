---
title: "Migrations: architecture"
level: architecture
status: exists
question: "How does the schema change under rules?"
---

# Migrations: architecture

**Question.** How does the schema change under rules?

**Up:** [Data layer](index.md)  
**Down:** [Migration runner](../../internals/data/migration-runner.md) · [Migration check](../../development/migration-check.md) · [Schema](../../reference/schema.md)

## Problem and scope

A schema change has to be applied once, in order, by a login that nothing else uses, while the previous build of the server may still be running. This page covers the sources and schemas, the ledger, a run, the rules a migration file follows, and the start-up check that a build has the schema it needs.

Out of scope: the SQL of the runner ([Migration runner](../../internals/data/migration-runner.md)), each rule of the check ([Migration check](../../development/migration-check.md)) and the steps for a contributor ([Add a migration](../../development/add-a-migration.md)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| MIG-1 | A migration that was applied and now has another checksum or name stops the run with `ErrChanged` | Code (`plan`); the ledger holds the SHA-256 | `TestMigrateRefusesAChangedPastMigration` |
| MIG-2 | A migration in the ledger with no file stops the run with `ErrMissing` | Code (`plan`, strict) | `TestMigrateRefusesAMissingPastMigration` |
| MIG-3 | A new migration numbered below an applied one of its source stops the run with `ErrOutOfOrder` | Code (`plan`) | `TestPlanRefusesAMigrationAddedBehindTheLedger` |
| MIG-4 | One runner at a time migrates a database | Database (advisory lock `migrateLockKey`) | `TestTwoRunnersMigrateOnceBetweenThem` |
| MIG-5 | Migrations run only as the owner login | Code (`requireOwner`, `ErrNotOwner`) | `TestMigrateRunsOnlyAsTheOwnerLogin` |
| MIG-12 | Before the lock is taken or anything is changed, the run refuses an owner login that is a superuser, bypasses row-level security or can replicate, or that is a member, directly or through any chain of roles and whether or not it inherits the role, of such a role or of a predefined role other than `pg_read_all_data`, `pg_write_all_data` and `pg_maintain` | Code (`requireOwner`, `ErrOwnerTooPowerful`) | `TestMigrateRefusesAnOwnerThatCanBypassRowSecurity`, `TestMigrateAcceptsAnOwnerThatCannotBypassRowSecurity` |
| MIG-6 | A transactional file, its schema creation, its rights and its ledger row commit together or not at all | Database (one transaction) | `TestAFailedMigrationLeavesNothingOfItselfBehind` |
| MIG-7 | No invalid index survives a migration | Code (`InvalidIndexes`, `ErrInvalidIndex`) | `TestAFailedConcurrentIndexIsFoundAndRefused`, `TestATransactionalFileThatLeavesAnInvalidIndexIsRolledBack`, `TestAnInvalidIndexIsFoundWhateverTheFileSaysAboutIt` |
| MIG-14 | A `.partitioned.sql` file is recorded only when the index of its partitioned table is valid, with an attached index of the same definition on every partition; a run stopped after any step is finished by the next; a step is skipped only when the index there is verified to be the same, never by its name | Code (`applyPartitioned`, `ErrIndexMismatch`, `ErrInvalidIndex`) | `TestAnIndexOnAPartitionedTableIsBuiltOnEveryPartitionAndAttached`, `TestARunStoppedAfterAnyStepIsFinishedByTheNextRun`, `TestAnIndexOfTheSameNameAndAnotherDefinitionIsRefused`, `TestAPartitionMadeDuringTheRunIsCovered` |
| MIG-8 | Each source holds files `NNNN_name.sql`, `NNNN_name.notx.sql` or `NNNN_name.partitioned.sql`, numbered from 1 without gaps or repeats, none empty | Code (`Load`, `ErrInvalidMigration`) | `TestMigrateRefusesFilesThatBreakTheRules` |
| MIG-9 | A migration holds only the statements the check lists, in their checked form | Gate `arch` (`tools/migcheck`) | `TestTheRepositoryMigrationsFollowTheConventions`, `TestEachStatementRuleRefusesItsFixtures` |
| MIG-10 | The rights on a schema come from one fixed script after each migration, and no migration grants anything | Code (`setup/grants.sql`); check rule `unlisted-statement` | `TestReadLoginReadsAndCannotWrite`, `TestEachStatementRuleRefusesItsFixtures` |
| MIG-11 | `CheckSchema` returns `ErrBehind` unless the ledger holds every expanding migration the build has, with the checksums the build has, and `ErrAhead` when it holds a removing migration the build does not know; expanding migrations ahead of the build, and removing ones of the build not yet applied (with nothing after them in their source), are accepted and named; a source the ledger holds and the build has no migration of (a module that left the build) is named as one whose schema is presumably left behind (`SchemaState.Left`: an inference from the ledger, not a look at the database's schemas), and nothing removes it. The server calls it at start, in its readiness check and in `-check` | Code (`CheckSchema`, `ErrBehind`, `ErrAhead`) | `TestCheckSchemaRefusesASchemaBehindOrChanged`, `TestCheckSchemaRefusesARemovingMigrationAheadOfTheBuild`, `TestCheckSchemaAcceptsExpandingMigrationsAheadAndNamesThem`, `TestCheckSchemaNamesASchemaLeftBehind`, `TestTheStartNamesASchemaLeftBehindAndServes`, `TestCheckSchemaLetsRemovingMigrationsWaitButNotWhatFollowsThem`, `TestTheServerRefusesASchemaBehindTheBuild`, `TestTheServerRefusesARemovingMigrationItDoesNotKnow` |
| MIG-13 | A run before a rollout (`HoldRemoving`, `server migrate` without `-removing`) applies no removing migration and nothing after one in its source; a database with no migration yet gets every file | Code (`holdRemoving`) | `TestTheRunBeforeARolloutHoldsRemovingMigrationsBack`, `TestMigrateAppliesTheBuildHoldsNothingNewAndIsIdempotent` |
| MIG-15 | A build starts, and the start-up check of units of work passes, on a database that holds back each removing migration of the build (the kernel's and every module's), as the run before a rollout leaves it. The check expects the triggers and functions of the migrations the ledger records as applied. What a held removing migration creates may be absent and, when present, must be exactly the kernel's, and nothing else is let through in either state. Only a removing migration may be missing from the ledger: an expanding one is `ErrBehind`. A removing migration followed by an expanding one in its source is refused as behind the build, by design: that is an upgrade that skips a release, and one removing run with every older server stopped applies all that is left. The trigger names are read from the files, so the migration check keeps a removing file to plain `CREATE TRIGGER` of a name no earlier file made and to no function of the check at commit (`removing-checked`). **What the check trusts:** during and after a rollout it trusts the migration ledger to say which removing migrations are held. Someone with the owner login who deleted both a removing migration's ledger row and its trigger would not be detected by this check. The owner login can already change the schema, so this is within the owner's trust; an independent rollout record is a possible later hardening | Code (`data.KernelSchema`, `work.NewChecker`), rule `removing-checked` | `TestTheBuildStartsWhileEachRemovingMigrationIsHeld`, `TestTheServerServesWhileTheSettingsTriggerIsHeld`, `TestTheCheckerStartsInTheContractedStateAndOnlyThen`, `TestTheCheckerRefusesWhatIsNotTheKernelsInEveryState`, `TestADatabaseThatHoldsARemovingMigrationBackMayLackWhatItAddsAndNothingElse`, `TestOnlyARemovingMigrationMayWaitForTheRunAfterARollout`, `TestTheTriggersAMigrationCreatesAreReadAsPostgreSQLReadsThem`, `TestTheBodyOfAFunctionIsThatOfItsLastDefinitionInTheFile`, `TestARemovingFileIsHeldToWhatTheStartUpCheckReadsOfItWhileItWaits`, `TestAnUpgradeThatSkipsAReleaseNeedsOneRemovingRun` |

A release whose migrations put an expanding one after a held removing one needs that removing run (`-removing -older-builds-stopped`) done before it starts: a database at the migrations before the removing one cannot start a build that carries the expanding one; for example a database at 0035 must complete 0036's removing run before running a build containing 0037.

## Components

| Component | Path | Responsibility |
|---|---|---|
| `Source`, `Load`, `Fingerprint` | `kernel/data/source.go` | Reads and validates the files of every source; orders the kernel first, then the others by name |
| `plan` | `kernel/data/plan.go` | Compares files with the ledger and returns what is pending, or the reason to stop |
| `Migrate`, `Apply` | `kernel/data/migrate.go` | Locks, plans, applies each pending file as the owner login, records it; `Apply` reports what it applied and held |
| `CheckSchema` | `kernel/data/schema.go` | Start-up and readiness check of the schema against the build |
| `setup` scripts | `kernel/data/setup/*.sql` | `schema.sql` makes a source's schema; `grants.sql` and `ledger.sql` set rights; `drop_index.sql` removes an invalid index |
| `module.Migrations` | `kernel/module/migrations.go` | What a module hands the kernel: its files, so it never imports the data layer |
| Migration check | `tools/migcheck` | Reads statements, the migrated catalog and the query files |

Each source owns one schema named after it. The kernel's source is `kernel` (`kernel/data/migrations`); a module's source is its name (`modules/<name>/migrations`) and its schema is the same name. A source name matches `^[a-z][a-z0-9_]{0,39}$`. The runner makes the schema; no migration does. The server's wiring turns each served module's `module.Migrations` into a source (`sourcesOf` in `cmd/server`), so `server migrate`, the start-up check, readiness and `-check` all see the kernel's source and every module's ([Modules](../modules/index.md#upgrade-and-rollback)).

## Mechanism

```mermaid
%% alt: Migrate refuses a wrong login or a ledger that disagrees with the files, and otherwise applies each pending file in a transaction with its ledger row.
stateDiagram-v2
  [*] --> Connected
  Connected --> Refused: login is not the owner, or can switch row-level security off (ErrNotOwner, ErrOwnerTooPowerful)
  Connected --> Waiting: lock held by another runner (TryLockMigrations)
  Waiting --> Locked: lock acquired
  Connected --> Locked: lock acquired
  Locked --> Planned: ledger read, plan
  Planned --> Refused: ErrChanged, ErrMissing or ErrOutOfOrder
  Planned --> Applying: pending files
  Planned --> Done: nothing pending
  Applying --> Applying: applyMigration, next file
  Applying --> Failed: lock retries used up or file error
  Applying --> Done: all recorded
  Failed --> [*]
  Refused --> [*]
  Done --> [*]
```

*Figure: a refused run changes nothing, and a failed file leaves nothing of itself behind.*

1. `Load` reads the kernel source and every registered source and checks names, numbers and content.
2. `Migrate` connects as the owner login with `statement_timeout` and `idle_in_transaction_session_timeout` at 0 and `lock_timeout` set to `MigrateConfig.LockTimeout`.
3. It takes the advisory lock, reads the ledger and calls `plan` in strict mode.
4. For each pending file it runs the schema script, the file and the grants script in one transaction, checks for invalid indexes, inserts the ledger row, and commits. A file named `.notx.sql` runs outside a transaction and its ledger row follows. A file named `.partitioned.sql` holds one `CREATE INDEX` on a partitioned table, which the runner builds as an index on the table made with `ONLY`, an index built `CONCURRENTLY` on each partition and attached to it, and its ledger row follows once the index is valid ([Migration runner](../../internals/data/migration-runner.md#algorithm)).
5. A statement that waits longer than the lock timeout fails with `55P03`; the file is tried again up to `LockRetries` times after a growing wait. So is a file whose transaction the database ended to break a deadlock (`40P01`). The concurrent steps of a `.partitioned.sql` file are the exception: they run with no lock timeout, because they wait for older transactions by design and block no one while they wait.

### Rules for a migration

A migration holds only the statements below, in the form shown. A table made by an earlier file counts as having rows; a table made in the same file does not. Everything else is refused by default, so a statement nobody considered is refused too (`unlisted-statement`). The rule ids are the constants of `tools/migcheck/finding.go`.

| Rule | Why | Check |
|---|---|---|
| Only `CREATE TABLE`, `ALTER TABLE`, `CREATE INDEX CONCURRENTLY`, `DROP INDEX CONCURRENTLY IF EXISTS`, `COMMENT`, `SELECT kernel.wall('schema.table')`; the kernel source may also hold `CREATE FUNCTION` and `CREATE TRIGGER` as listed in `quality/rules.json` | A new kind of statement needs a decision, not a default | `unlisted-statement`, `kernel-only` |
| Every name carries the schema of the source, and only that schema | The search path is not part of a migration | `schema-qualified`, `own-schema` |
| A column has one of 14 types: `uuid`, `text`, `bool`, `int2`, `int4`, `int8`, `numeric`, `float4`, `float8`, `date`, `timestamptz`, `jsonb`, `bytea`, `interval` | No domains, enums or extension types; a status is text with a CHECK | `forbidden-type` |
| A default is a constant, a cast of one, `now()` or `transaction_timestamp()` | A default worked out per row rewrites the table under a lock | `column-default`, `volatile-default` |
| A column added NOT NULL to a table with rows has a default | The statement fails when rows exist | `add-column-not-null` |
| `SET NOT NULL` follows a validated `CHECK (col IS NOT NULL)` | `SET NOT NULL` scans the table under a lock | `set-not-null` |
| A constraint added to a table with rows is `NOT VALID`, then `VALIDATE CONSTRAINT` in a later file, never in the file that adds it | Adding it validated scans the table under a lock, and validating it in the same transaction holds that lock through the scan | `constraint-not-valid`, `unvalidated-constraint` |
| A unique or primary key constraint on an existing table uses an index built `CONCURRENTLY` first (`USING INDEX`); the unique index and the constraint are in removing files | Building the index inside the constraint blocks writes; a unique index on columns an older build writes refuses its writes | `unique-using-index`, `expand-tightens` |
| An index on a table with rows is built `CONCURRENTLY`, alone, `IF NOT EXISTS`, in a `.notx.sql` file | A plain build blocks writes; a rerun after a crash must be safe | `index-concurrently`, `concurrently-needs-notx`, `notx-shape` |
| An index is dropped `CONCURRENTLY IF EXISTS`, alone, in a `.notx.sql` file; the index of a partitioned table, which cannot be dropped `CONCURRENTLY`, is dropped with plain `DROP INDEX schema.name`, without `IF EXISTS` or `CASCADE`, in a removing file that runs in a transaction | The wait for the lock blocks writes, and a rerun fails without `IF EXISTS`; the runner's lock timeout bounds the plain drop's wait | `drop-index`, `drop` |
| An index on a partitioned table an earlier file made is one `CREATE INDEX name ON schema.table (column, ...)` alone in a `NNNN_name.partitioned.sql` file: plain columns in the default order, not unique, no predicate, `btree`, no `CONCURRENTLY`, `IF NOT EXISTS` or `ONLY`. The file has a phase like any other: an index an older build's insert cannot fail on is expanding, any other (keys the check cannot bound) is a tightening in a removing file, `NNNN_contract_name.partitioned.sql`. Partitions made later carry it | PostgreSQL cannot build an index on a partitioned table `CONCURRENTLY`; the runner builds it partition by partition | The form is refused by `data.Load` as the files are read; the table by `partitioned-shape`; the phase by `expand-tightens` and `removing-shape` |
| A column or constraint is dropped, and a table or column renamed, only in a file named `NNNN_contract_name.sql` | The previous build still reads the old name during a rollout | `drop`, `rename` |
| An expanding file leaves an older build's reads and writes as they were: no constraint of any kind on an older table or a new partition of one, a new column nullable with a default from a closed list for its type, a foreign key from a new table to an older one on its primary key with `ON DELETE CASCADE ON UPDATE CASCADE`, an index on an older table only as a b-tree on plain columns of a small fixed-size type, no `NOT NULL` taken away, no trigger, no wall on an older table, no replaced function, no default or index taken away, no default changed on a column it writes; a removing file only removes, tightens or changes in place, and does at least one | An older build is still running during the rollout, and the removing run comes after it | `expand-tightens`, `drop`, `change-default`, `removing-shape` |
| A removing file of the kernel is read by the start-up check while it waits, so it creates a trigger with a plain `CREATE TRIGGER` of a name no earlier file made, and writes none of the functions of the check at commit | The start-up check lets what a held removing file adds be missing, taking its trigger names and function bodies from the file; a replaced trigger or function stays in the database in its older form until the file is applied, and the build would be refused while it waits | `removing-checked` |
| A change of column type is refused | It rewrites the table under a lock; add a column, fill it, switch, drop the old one | `alter-type` |
| A table is a plain, logged table; no `INHERITS`, no `LIKE`; a partition has a partitioned parent of the same source | An unlogged table is lost in a crash | `persistence`, `partition` |
| An index uses `btree`, `gin` or `brin`, with no options, tablespace, collation or operator class, and no `ONLY` on a partitioned table; no file attaches an index (`ALTER INDEX ... ATTACH PARTITION`) | Those are an operator's choices, and an `ONLY` index stays invalid; only the runner makes and attaches the indexes of a `.partitioned.sql` file | `index-method`, `index-option`, `index-only`, `alter-action` |
| Row-level security comes only from `SELECT kernel.wall('schema.table')` on a table the source has made | One policy, created in one place | `wall-form`; catalog `policy-exact`, `row-security` |
| A function is never `SECURITY DEFINER` | It would run with its owner's rights | `security-definer` |
| Expressions call only listed functions and operators | A function that runs text, reads the catalog or changes a setting is refused for being unlisted | `unlisted-function`, `unlisted-operator`, `unlisted-expression` |
| Every name is lower-case letters, digits and underscores, up to 63 bytes | PostgreSQL cuts a longer name without a word | `identifier` |

## Data model

```mermaid
%% alt: The ledger kernel.schema_migrations holds one row per applied migration, unique per source and version; it is global, not walled.
erDiagram
  SCHEMA_MIGRATIONS {
    uuid id PK
    text source "unique with version"
    integer version
    text name
    text checksum "SHA-256 hex"
    boolean is_transactional
    timestamptz applied_at
    bigint duration_ms
  }
```

*Figure: the ledger is one global table, `kernel.schema_migrations`; the application login can read it and cannot change it.*

The constraints on `kernel.schema_migrations` are `schema_migrations_source_version_key UNIQUE (source, version)`, `source ~ '^[a-z][a-z0-9_]{0,39}$'`, `version > 0`, `name ~ '^[a-z][a-z0-9_]*$'`, `checksum ~ '^[0-9a-f]{64}$'` and `duration_ms >= 0`. `setup/ledger.sql` revokes `INSERT`, `UPDATE` and `DELETE` on it from the application login.

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| Run as another login | Nothing changes | `ErrNotOwner` | `TestMigrateRunsOnlyAsTheOwnerLogin` |
| The owner login can switch row-level security off, itself or through a role | Nothing changes | `ErrOwnerTooPowerful` | `TestMigrateRefusesAnOwnerThatCanBypassRowSecurity` |
| An applied file changed | Nothing changes | `ErrChanged` | `TestMigrateRefusesAChangedPastMigration` |
| An applied file is gone | Nothing changes | `ErrMissing` | `TestMigrateRefusesAMissingPastMigration` |
| A file was added below the ledger's highest number | Nothing changes | `ErrOutOfOrder` | `TestPlanRefusesAMigrationAddedBehindTheLedger` |
| A file breaks the naming or numbering rules | Nothing changes | `ErrInvalidMigration` | `TestMigrateRefusesFilesThatBreakTheRules` |
| A statement waits for a lock past `LockTimeout` | The file is tried again with back-off | `ErrLockTimeout` after `LockRetries` | `TestAMigrationWaitsForALockAndTriesAgain`, `TestAMigrationGivesUpWhenTheLockIsNeverFree` |
| The database ends a file's transaction to break a deadlock | The file is tried again with back-off, within the same retries | The database's error after `LockRetries` | `TestAMigrationThatADeadlockEndedIsTriedAgain` |
| A concurrent index build fails and leaves an invalid index | The next run drops it and builds again; a file that leaves one behind fails | `ErrInvalidIndex` | `TestAFailedConcurrentIndexIsDroppedAndBuiltAgainOnTheNextRun` |
| A `.partitioned.sql` run stops after a step, or gives up on a lock | Nothing is recorded; the next run skips the steps done, after checking them, and drops and builds again a partition's invalid index | `ErrLockTimeout`, or the error that stopped it | `TestARunStoppedAfterAnyStepIsFinishedByTheNextRun`, `TestAStepGivesUpOnALockAndTheNextRunRebuildsWhatWasLeft` |
| An index of the name a `.partitioned.sql` file builds exists with another definition | Nothing more is built | `ErrIndexMismatch` | `TestAnIndexOfTheSameNameAndAnotherDefinitionIsRefused` |
| The context ends during a run | The run stops at once | `ErrCanceled` | `TestACancelledRunStopsAtOnce` |
| The schema lacks a migration the build has | The server does not start, and names both versions | `ErrBehind` | `TestCheckSchemaRefusesASchemaBehindOrChanged`, `TestTheServerRefusesASchemaBehindTheBuild` |
| The schema holds a removing migration the build does not know | The server does not start, and names it | `ErrAhead` | `TestCheckSchemaRefusesARemovingMigrationAheadOfTheBuild`, `TestTheServerRefusesARemovingMigrationItDoesNotKnow` |
| No clock given | The run does not start | `ErrNoClock` | none |

## Limits

| Limit | Value | Source |
|---|---|---|
| Lock timeout of one migration statement | 2 s | `DefaultMigrateLockTimeout` |
| Retries of a file that waited too long for a lock, or that a deadlock ended | 10 | `DefaultMigrateLockRetries` |
| Wait between retries | 100 ms doubling to 2 s, jittered | `applyMigration` |
| Poll for the runner lock | 200 ms | `lockPoll` |
| Source name | `^[a-z][a-z0-9_]{0,39}$` | `sourceName` in `kernel/data/source.go` |
| File name | `^(\d{4})_([a-z][a-z0-9_]*?)(\.notx\|\.partitioned)?\.sql$` | `fileName` |
| Name of any object | 63 bytes | rule `identifier` |

## Trade-offs

**Poll for the runner lock instead of waiting in one statement.** Rejected: `pg_advisory_lock`, which waits inside a statement. A waiting statement holds a snapshot, and a concurrent index build in the runner that has the lock waits for every older snapshot, so the two would wait for each other (comment on `TryLockMigrations`). Cost: a waiting runner asks every 200 ms.

**One schema per source, rights by one fixed script.** Rejected: let each migration create its schema and grant rights. No migration writes `GRANT`, `CREATE POLICY` or `CREATE SCHEMA`; `Migrate` makes the schema and runs `grants.sql` after each file. Cost: a right that differs for one table has no home.

**Migrate as a separate step under the owner login.** Rejected: let the server migrate itself. The application login runs no DDL, and `CheckSchema` fails when the schema is behind the build. Cost: the deployment must run the migrations before the server, and the removing ones after the rollout.

## Verification

`kernel/data/migrate_test.go`, `plan_test.go` and `source_test.go` run against a real PostgreSQL. `tools/migcheck/check_test.go` holds a fixture for every rule and fails when a rule has none (`TestNoFixtureIsForAnUnknownRule`, `TestEachStatementRuleRefusesItsFixtures`). The check runs inside the `arch` gate.

Each database test clones a template database named by a hash of the logins, the setup scripts and `Fingerprint` of the migrations, so a changed migration builds a new template.

## Known limits

- There are no down migrations. A mistake is corrected by a new migration.
- A history cannot be squashed into one baseline file. `Load` is the place such a file would replace the first files; it is not built.
- No test asserts the duration of a migration; `duration_ms` is recorded and not bounded.
