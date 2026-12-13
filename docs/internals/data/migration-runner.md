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
| `Apply`, `holdRemoving` | `migrate.go` | The run that reports what it applied, and holds the removing files before a rollout |
| `Pool.CheckSchema`, `judgeSchema` | `schema.go` | Start-up and readiness check against the ledger |
| `plan` | `kernel/data/plan.go` | Compares files and ledger |
| `Load`, `loadSource`, `readMigration`, `Fingerprint` | `kernel/data/source.go` | Read, validate and hash files |
| `dbq` queries | `kernel/data/queries/ledger.sql` | `LedgerExists`, `ListApplied`, `InsertApplied`, `TryLockMigrations`, `UnlockMigrations`, `SessionLogin`, `InvalidIndexes` |

## Algorithm

`Migrate(ctx, cfg, sources...)` returns the migrations it applied.

1. `Load` the kernel source and the given sources. The kernel comes first, the rest sorted by name; a source name must match `^[a-z][a-z0-9_]{0,39}$` and appear once.
2. `loadSource` reads the `migrations` directory (or `Source.Dir`) of each source. Each name must match `^(\d{4})_([a-z][a-z0-9_]*?)(\.notx)?\.sql$`, no file may be empty, and the numbers must run 1, 2, 3 without a gap or repeat. The checksum is the SHA-256 of the file, in hex.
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

The runner polls instead of calling `pg_advisory_lock`. A waiting statement holds a snapshot, and a concurrent index build in the runner that holds the lock waits for older snapshots, so the two would wait for each other (comment on `TryLockMigrations`).

A transactional file whose statement hits the lock timeout is rolled back and tried again, up to `retries` more times (11 runs by default), waiting `wait.Backoff(attempt, 100 ms, 2 s)` with jitter. A `.notx.sql` file is not retried.

## Concurrent cases

| Case | Behavior | Test |
|---|---|---|
| Two runners start together | One takes the lock and applies; the other waits, finds the ledger complete and applies nothing | `TestTwoRunnersMigrateOnceBetweenThem` |
| A statement waits on another transaction's lock | Rolled back, tried again | `TestAMigrationWaitsForALockAndTriesAgain` |
| The lock is never free | Fails after the retries with `ErrLockTimeout` | `TestAMigrationGivesUpWhenTheLockIsNeverFree` |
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
| File name | `^(\d{4})_([a-z][a-z0-9_]*?)(\.notx)?\.sql$` | `source.go` |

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
| `ErrInvalidIndex` | An invalid index remains after a file |
| `ErrNoClock` | `MigrateConfig.Clock` is nil |
| `ErrLockTimeout`, `ErrCanceled`, `ErrDeadline` | From `classify`; see [Transaction handle](transaction-handle.md#errors) |

## Tests

`kernel/data/migrate_test.go` runs against a real PostgreSQL with fixture directories under `kernel/data/testdata`. The tests: `TestMigrateAppliesTheKernelFirstThenEachSourceInOrderAndOnlyOnce`, `TestMigrateRunsOnlyAsTheOwnerLogin`, `TestMigrateRefusesAChangedPastMigration`, `TestMigrateRefusesAMissingPastMigration`, `TestMigrateRefusesFilesThatBreakTheRules`, `TestAFailedMigrationLeavesNothingOfItselfBehind`, `TestAFailedConcurrentIndexIsFoundAndRefused`, `TestAFailedConcurrentIndexIsDroppedAndBuiltAgainOnTheNextRun`, `TestAnInvalidIndexIsFoundWhateverTheFileSaysAboutIt` and `TestATransactionalFileThatLeavesAnInvalidIndexIsRolledBack`. `plan_test.go` covers `plan` and `Fingerprint` without a database: `TestPlanReturnsWhatIsNotAppliedInOrder`, `TestPlanRefusesAMigrationAddedBehindTheLedger`, `TestPlanLetsALaterSchemaBeAheadOnlyWhenNotStrict`, `TestFingerprintChangesWithAnyFile`. `source_test.go` has `TestLoadOrdersSourcesByNameWithTheKernelFirst`.
