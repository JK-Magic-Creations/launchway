---
title: "Migration runner: internals"
level: internals
status: exists
question: "How do migrations run, and what stops two runners?"
---

# Migration runner: internals

**Question.** How do migrations run, and what stops two runners?

**Up:** [Migrations](../../architecture/data/migrations.md)  
**Down:** [Schema](../../reference/schema.md)

## Code map

| Symbol | File | Role |
|---|---|---|
| `Migrate`, `MigrateConfig` | `kernel/data/migrate.go` | The run |
| `lockMigrations` | `migrate.go` | Polls for the runner lock |
| `requireOwner` | `migrate.go` | Refuses a login that is not the owner or is a superuser |
| `readLedger` | `migrate.go` | Reads `kernel.schema_migrations` when it exists |
| `newScripts` | `migrate.go` | Renders the schema, grants and ledger scripts for each source |
| `applyMigration`, `applyInTransaction`, `applyOutsideTransaction`, `dropInvalid`, `record` | `migrate.go` | Apply one file |
| `applyPartitioned`, `parsePartitionedIndex`, `childIndexName` | `kernel/data/partitioned.go` | Build the index of a `.partitioned.sql` file partition by partition |
| `Apply`, `holdRemoving` | `migrate.go` | The run that reports what it applied, and holds the removing files before a rollout |
| `Pool.CheckSchema`, `judgeSchema` | `schema.go` | Start-up and readiness check against the ledger |
| `plan` | `kernel/data/plan.go` | Compares files and ledger |
| `Load`, `loadSource`, `readMigration`, `Fingerprint` | `kernel/data/source.go` | Read, validate and hash files |
| `dbq` queries | `kernel/data/queries/ledger.sql` | `LedgerExists`, `ListApplied`, `InsertApplied`, `TryLockMigrations`, `UnlockMigrations`, `SessionLogin`, `InvalidIndexes`, `TableKind`, `IndexDefinition`, `PartitionsOf`, `PartitionCount` |

## Algorithm

`Migrate(ctx, cfg, sources...)` returns the migrations it applied.

1. `Load` the kernel source and the given sources. The kernel comes first, the rest sorted by name; a source name must match `^[a-z][a-z0-9_]{0,39}$` and appear once.
2. `loadSource` reads the `migrations` directory (or `Source.Dir`) of each source. Each name must match `^(\d{4})_([a-z][a-z0-9_]*?)(\.notx|\.partitioned)?\.sql$`, no file may be empty, a `.partitioned.sql` file must be in the one form `parsePartitionedIndex` reads, and the numbers must run 1, 2, 3 without a gap or repeat. The checksum is the SHA-256 of the file, in hex.
3. Render the scripts for each source with `newScripts`. For the kernel source the ledger script is added to its grants script.
4. Return `ErrNoClock` when `Clock` is nil.
5. Connect with `statement_timeout = 0`, `idle_in_transaction_session_timeout = 0` and `lock_timeout` from `LockTimeout`.
6. `requireOwner` reads the session login with `SessionLogin`. A login other than `Logins.Owner` returns `ErrNotOwner`. An owner that is a superuser, has BYPASSRLS, can replicate, or is a member (directly or through any chain of roles, whether or not it inherits the role, because `SET ROLE` reaches it) of such a role or of a predefined role other than `pg_read_all_data`, `pg_write_all_data` and `pg_maintain` returns `ErrOwnerTooPowerful`. The predefined roles that stay refused include `pg_execute_server_program`, `pg_read_server_files` and `pg_write_server_files`, which read tables around row security, and any predefined role PostgreSQL adds later until it is listed. The three allowed roles stay allowed because row security still applies to them. The check runs before the lock is taken or anything changes. `CheckApplicationLogin` refuses any membership at all, so everything this check refuses is refused for the application login too; `TestMigrateRefusesAnOwnerThatCanBypassRowSecurity` runs each refused owner through both checks, with real roles made for each refusal, and `TestMigrateAcceptsAnOwnerThatCannotBypassRowSecurity` runs the owners that pass.
   Then `requireLogins` asks the server, with `MissingLogins`, whether each of the four logins of `Logins` exists, and returns `ErrMissingLogin`, naming the missing ones and what the administrator must run, before the lock is taken or anything changes (`TestMigrateRefusesALoginThatDoesNotExistBeforeChangingAnything`).
7. `lockMigrations` calls `pg_try_advisory_lock` with `migrateLockKey` until it returns true, waiting `lockPoll` (200 ms) with jitter between calls. The lock is released when the run ends.
8. `readLedger` returns no rows when `kernel.schema_migrations` does not exist.
9. `plan(files, rows, true)` returns the pending files.
10. For each pending file, `applyMigration`; the first error returns with the file's name and the list of files done so far.

`plan`:

1. For each ledger row, find the file with the same source and version. No file with `strict` gives `ErrMissing`. A different checksum or name gives `ErrChanged`.
2. Record the highest applied version of each source.
3. A file that is not in the ledger and has a version below that highest gives `ErrOutOfOrder`. The others are pending, in file order.

`applyInTransaction`:

1. `BEGIN`.
2. Run the schema script, the file and the grants script, each sent with `QueryExecModeSimpleProtocol`, which allows several statements.
3. Read the invalid indexes of the source's schema. Any gives `ErrInvalidIndex`, and the transaction rolls back.
4. `record` inserts the ledger row with a UUIDv7 `id` and the duration from the clock.
5. `COMMIT`.

`applyOutsideTransaction` (a `.notx.sql` file): drop every invalid index in the source's schema with `drop_index.sql`, run the file, read the invalid indexes again (any gives `ErrInvalidIndex`), then `record`. The ledger row therefore follows the file; a crash between them leaves the file applied and the row missing, and the next run repeats the file, which the migration check requires to be `IF NOT EXISTS`.

`applyPartitioned` (a `.partitioned.sql` file) builds one index on a partitioned table, which PostgreSQL cannot build `CONCURRENTLY` in one statement:

1. `parsePartitionedIndex` reads the file. It accepts exactly `CREATE INDEX name ON schema.table (column, ...)`: the keywords in any case, plain lower-case names that are never quoted, the source's own schema, plain columns, an optional semicolon and comments that start with `--`. Anything else, including `UNIQUE`, `CONCURRENTLY`, `IF NOT EXISTS`, `ONLY`, `USING`, `WHERE`, `INCLUDE`, an expression, a sort order, a quote or a block comment, is `ErrInvalidMigration` when the files are read. The runner never runs the file's text. It builds every statement from the parsed names and from the catalog, and the driver quotes each name (`pgx.Identifier.Sanitize`).
2. `TableKind` must say the table is partitioned (`ErrNotPartitioned` otherwise).
3. The index of the partitioned table: `IndexDefinition` looks it up by name. When it is missing, `CREATE INDEX name ON ONLY schema.table USING btree (columns)` makes it, invalid and empty. When it exists, it must be the file's index: on that table, an index of a partitioned table, not unique, no predicate, no expression, `btree`, every key ascending with the default operator class, no `INCLUDE` column, and the same key columns in the same order. Any difference is `ErrIndexMismatch`. An invalid one is kept and completed.
4. `PartitionsOf` lists the partitions, each with the name of its index attached to the parent index. A partition being detached (a `DETACH PARTITION ... CONCURRENTLY` that stopped half way) is left out: the parent index is valid without it, and no index can be attached to it. A partition that is itself partitioned is `ErrNotPartitioned`. For each partition with none attached, the runner names the partition's index with `childIndexName`, checks any index of that name the same way (on that partition, not an index of a partitioned table), drops it `CONCURRENTLY` when it is invalid, builds it with `CREATE INDEX CONCURRENTLY child ON schema.partition USING btree (columns)` when it is missing, and runs `ALTER INDEX schema.name ATTACH PARTITION schema.child`.
5. It lists the partitions again, and repeats step 4 until none is left without an attached index. A partition made after the parent index exists gets its own index from PostgreSQL. A partition found uncovered twice in one run is `ErrIndexMismatch`.
6. The parent index must then be valid, read from the catalog. PostgreSQL marks it valid when the last partition's index is attached. A partition detached while it had no index leaves the parent invalid with every remaining partition attached, so the runner attaches one partition's index again, which makes PostgreSQL check it once more. With no partition left at all (the parent was made with `ONLY` by an earlier run, and every partition went since), there is nothing to attach: `whole` takes `ACCESS EXCLUSIVE` on the table, counts its partitions again with `PartitionCount` (one being detached among them), and, still none, drops the parent index and makes it again without `ONLY`, valid at once, in one transaction. Still invalid after either is `ErrInvalidIndex`, and the file is not recorded. An index made with `ONLY` on a table that has no partition is valid from the start and needs neither.
7. `record`.

`childIndexName(partition, index)` is the partition's name, `_`, the index's name, cut to 54 bytes on a character boundary, then `_` and eight hexadecimal digits of the SHA-256 of the two names. It is the same on every run, at most 63 bytes, and differs for different pairs even where the plain names joined or cut are the same (`TestTheNameOfAPartitionsIndexIsShortStableAndDistinct`).

The rule that drops every invalid index before a `.notx.sql` file and fails on any left after it does not apply to this kind: its end condition is a valid parent index.

`CheckSchema` loads the same files and reads the ledger in a read-only `Unbound` transaction. A ledger row with no file is ahead of the build: an expanding one is named in `SchemaState.Ahead` and accepted, so a build can run on a schema a newer build expanded; a removing one returns `ErrAhead`. It then calls `plan` with `strict` false for the rows it knows. A pending removing file is named in `SchemaState.Waiting` and accepted, because the run after the rollout applies it; a pending expanding file, or one that follows a waiting removing file in its source, returns `ErrBehind`. Every message names the source, the build's highest version and the database's.

## State machine

The run's states are on [Migrations](../../architecture/data/migrations.md#mechanism). A ledger row has no state: it exists or it does not.

## Transactions and locks

```mermaid
%% alt: Two runners start together; the first takes the advisory lock and applies; the second polls every 200 milliseconds, takes the lock after the first releases it, finds the ledger complete and applies nothing.
sequenceDiagram
  participant A as runner A
  participant DB as PostgreSQL
  participant B as runner B
  A->>DB: pg_try_advisory_lock
  DB-->>A: true
  B->>DB: pg_try_advisory_lock
  DB-->>B: false
  Note over B: waits lockPoll (200 ms) with jitter
  A->>DB: plan, apply pending files, record each
  A->>DB: pg_advisory_unlock
  B->>DB: pg_try_advisory_lock
  DB-->>B: true
  B->>DB: read ledger, plan finds nothing pending
```

*Figure: the runner lock serializes two runners, and the second applies nothing (`TestTwoRunnersMigrateOnceBetweenThem`).*

| What | Lock | Held until |
|---|---|---|
| Runner lock | Session advisory lock `migrateLockKey` (`0x6c77_6d69_6772_6174`) through `pg_try_advisory_lock` | `pg_advisory_unlock` at the end of the run, or the connection's end |
| Each transactional file | The locks its statements take | `COMMIT` |
| Each statement of a file | Waits at most `lock_timeout` | `55P03` and a retry of the whole transaction |
| `.partitioned.sql`: `CREATE INDEX ... ON ONLY` | `SHARE` on the partitioned table (it waits for writes in progress and blocks new ones while it runs), `ACCESS EXCLUSIVE` on the new index | The statement's end; it reads no rows |
| `.partitioned.sql`: `CREATE INDEX CONCURRENTLY` on a partition | `SHARE UPDATE EXCLUSIVE` on that partition; reads and writes go on; it waits for transactions older than the build, with no lock timeout (`concurrently` sets `lock_timeout` to 0 for the statement and puts it back after; when it cannot, because the run's context ended, it closes the connection, so no statement runs on a session left without a lock timeout) | The statement's end |
| `.partitioned.sql`: `ALTER INDEX ... ATTACH PARTITION` | `SHARE UPDATE EXCLUSIVE` on the parent index, `ACCESS EXCLUSIVE` on the partition's index (a query of that partition waits), `ACCESS SHARE` on the two tables | The statement's end; it reads no rows |
| `.partitioned.sql`: `DROP INDEX CONCURRENTLY` of an invalid partition index | `SHARE UPDATE EXCLUSIVE` on that partition; it waits for transactions that use the table, with no lock timeout, as the build does | The statement's end |

The runner polls instead of calling `pg_advisory_lock`. A waiting statement holds a snapshot, and a concurrent index build in the runner that holds the lock waits for older snapshots, so the two would wait for each other (comment on `TryLockMigrations`).

A transactional file whose statement hits the lock timeout, or that the database ends to break a deadlock, is rolled back and tried again, up to `retries` more times (11 runs by default), waiting `wait.Backoff(attempt, 100 ms, 2 s)` with jitter. A `.notx.sql` file is not retried. A `.partitioned.sql` file that ends in either way is run again from step 2, with the same retries and waits: every step finished is skipped, and a partition's index left invalid by a build that was stopped is dropped and built again. Only `CREATE INDEX ... ON ONLY`, `ATTACH PARTITION` and the lock `whole` takes can hit the lock timeout. The two concurrent steps run without one: they wait for every older transaction in the database by design and block no other session while they wait, so under the lock timeout a long transaction elsewhere, such as a backup, would make each try give up and build the partition again from the start.

## Concurrent cases

| Case | Behavior | Test |
|---|---|---|
| Two runners start together | One takes the lock and applies; the other waits, finds the ledger complete and applies nothing | `TestTwoRunnersMigrateOnceBetweenThem` |
| A statement waits on another transaction's lock | Rolled back, tried again | `TestAMigrationWaitsForALockAndTriesAgain` |
| The file and another transaction wait for each other | The database ends one of them; when it is the file, it is rolled back and tried again. A file that blocks the writers of one busy table only cannot get here | `TestAMigrationThatADeadlockEndedIsTriedAgain`, `TestEachMigrationOfTheProvidersBlocksOneTableAtMost` |
| The lock is never free | Fails after the retries with `ErrLockTimeout` | `TestAMigrationGivesUpWhenTheLockIsNeverFree` |
| A transaction holds a write on the partitioned table while a `.partitioned.sql` file runs | `CREATE INDEX ... ON ONLY` gives up after `lock_timeout` and the run is tried again; after the retries, `ErrLockTimeout`, and the next run finishes | `TestAStepGivesUpOnALockAndTheNextRunRebuildsWhatWasLeft` |
| A long transaction anywhere in the database while a partition's index is built | The build waits for it past the lock timeout, then finishes; it is not given up and built again | `TestAConcurrentBuildWaitsForALongTransactionPastTheLockTimeout` |
| Every partition is detached after the parent index was made with `ONLY` | The parent is made again whole, and is valid | `TestAnIndexOnAPartitionedTableWithNoPartitionIsValid` |
| The run's context ends during a concurrent step | The lock timeout cannot be put back, so the connection is closed | `TestAConcurrentStepPutsTheLockTimeoutBackOrClosesTheSession` |
| A partition is detached while its index is built | The attachment fails; the partition is gone from the list, so the index built for it is dropped `CONCURRENTLY` and the run goes on | `TestAPartitionDetachedDuringItsBuildKeepsNoIndexOfTheRun` |
| A partition is being detached when the run starts | It is skipped; the parent index is valid without it | `TestAPartitionBeingDetachedIsSkipped` |
| A partition is made or attached while a `.partitioned.sql` file runs | It carries the index, and the runner's next reading finds it covered | `TestAPartitionMadeDuringTheRunIsCovered` |
| The context ends | The run stops at once | `TestACancelledRunStopsAtOnce` |
| `CheckSchema` runs while a rollout migrates | Expanding migrations ahead of the build pass and are named; a removing one ahead returns `ErrAhead`; a schema behind returns `ErrBehind` | `TestCheckSchemaAcceptsExpandingMigrationsAheadAndNamesThem`, `TestCheckSchemaRefusesARemovingMigrationAheadOfTheBuild`, `TestCheckSchemaRefusesASchemaBehindOrChanged` |

## Complexity and scale

`plan` is linear in the number of files and ledger rows, with a map lookup per row. The runner reads the whole ledger on every run and on every server start, so the cost grows with the number of migrations, not with the size of the data. No test measures it.

## Constants

| Name | Value | File |
|---|---|---|
| `migrateLockKey` | `0x6c77_6d69_6772_6174` | `migrate.go` |
| `lockPoll` | 200 ms | `migrate.go` |
| `DefaultMigrateLockTimeout` | 2 s | `migrate.go` |
| `DefaultMigrateLockRetries` | 10 | `migrate.go` |
| Back-off between retries | 100 ms to 2 s | `applyMigration` |
| Source name | `^[a-z][a-z0-9_]{0,39}$` | `source.go` |
| File name | `^(\d{4})_([a-z][a-z0-9_]*?)(\.notx\|\.partitioned)?\.sql$` | `source.go` |
| Name of a partition's index | partition and index names cut to 54 bytes, `_`, 8 hexadecimal digits | `childIndexName` |

## Errors

| Error | Cause |
|---|---|
| `ErrNotOwner` | The session login is not `Logins.Owner` |
| `ErrMissingLogin` | A login of `Logins` does not exist on the server (`requireLogins`); nothing was changed |
| `ErrOwnerTooPowerful` | The owner login can switch row-level security off, itself or through a role |
| `ErrChanged` | An applied file has another checksum or name |
| `ErrMissing` | The ledger has a row with no file (strict only) |
| `ErrOutOfOrder` | A new file is numbered below an applied one |
| `ErrBehind` | `CheckSchema` finds a pending expanding file |
| `ErrAhead` | `CheckSchema` finds a removing migration the build does not know |
| `ErrInvalidMigration` | A source or file breaks the naming, numbering or content rules, or a source is registered twice |
| `ErrInvalidIndex` | An invalid index remains after a file, or the parent index of a `.partitioned.sql` file is not valid at its end |
| `ErrIndexMismatch` | An index of the name a `.partitioned.sql` file builds, or of a partition's derived name, has another definition |
| `ErrNotPartitioned` | The table of a `.partitioned.sql` file is not partitioned, or a partition of it is |
| `ErrNoClock` | `MigrateConfig.Clock` is nil |
| `ErrLockTimeout`, `ErrCanceled`, `ErrDeadline` | From `classify`; see [Transaction handle](transaction-handle.md#errors) |

## Tests

`kernel/data/migrate_test.go` runs against a real PostgreSQL with fixture directories under `kernel/data/testdata`. The tests: `TestMigrateAppliesTheKernelFirstThenEachSourceInOrderAndOnlyOnce`, `TestMigrateRunsOnlyAsTheOwnerLogin`, `TestMigrateRefusesAChangedPastMigration`, `TestMigrateRefusesAMissingPastMigration`, `TestMigrateRefusesFilesThatBreakTheRules`, `TestAFailedMigrationLeavesNothingOfItselfBehind`, `TestAFailedConcurrentIndexIsFoundAndRefused`, `TestAFailedConcurrentIndexIsDroppedAndBuiltAgainOnTheNextRun`, `TestAnInvalidIndexIsFoundWhateverTheFileSaysAboutIt` and `TestATransactionalFileThatLeavesAnInvalidIndexIsRolledBack`. `plan_test.go` covers `plan` and `Fingerprint` without a database: `TestPlanReturnsWhatIsNotAppliedInOrder`, `TestPlanRefusesAMigrationAddedBehindTheLedger`, `TestPlanLetsALaterSchemaBeAheadOnlyWhenNotStrict`, `TestFingerprintChangesWithAnyFile`. `source_test.go` has `TestLoadOrdersSourcesByNameWithTheKernelFirst`. `partitioned_test.go` runs the `.partitioned.sql` kind against a real PostgreSQL: `TestAnIndexOnAPartitionedTableIsBuiltOnEveryPartitionAndAttached` (a partition with rows, a detached partition, a name that needs quoting, no default partition, a partition made later), `TestARunStoppedAfterAnyStepIsFinishedByTheNextRun` (a stop after each of the seven steps, then a run to a valid index), `TestPartitionsDetachedAfterAStoppedRunLeaveAValidIndex`, `TestAStepGivesUpOnALockAndTheNextRunRebuildsWhatWasLeft`, `TestAConcurrentBuildWaitsForALongTransactionPastTheLockTimeout`, `TestAnIndexOfTheSameNameAndAnotherDefinitionIsRefused`, `TestAPartitionMadeDuringTheRunIsCovered`, `TestAPartitionDetachedDuringItsBuildKeepsNoIndexOfTheRun`, `TestAPartitionBeingDetachedIsSkipped`, `TestAnIndexOnATableThatIsNotPartitionedIsRefused`, `TestAPartitionedFileHoldsOneIndexOfPlainColumns` and `TestTheNameOfAPartitionsIndexIsShortStableAndDistinct`.
