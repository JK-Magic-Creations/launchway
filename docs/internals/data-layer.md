# Data layer internals

<Status s="built" />

This page lists the mechanisms of the data layer as they are in the code: tables, SQL, algorithms, limits, configuration and errors. Paths are relative to the repository root. For the structure see the [architecture page](../architecture/data-layer.md).

## Schema

Two sources exist on the main branch. `kernel` holds the migration ledger and the wall function; `fixture` is an example table used only by tests.

```mermaid
%% alt: Entity relationship diagram with two unrelated tables: kernel.schema_migrations, the ledger of applied migrations, and fixture.widgets, a test table that shows the conventions of a table owned by an Organization.
erDiagram
  SCHEMA_MIGRATIONS {
    uuid id PK
    text source
    integer version
    text name
    text checksum
    boolean is_transactional
    timestamptz applied_at
    bigint duration_ms
  }
  WIDGETS {
    uuid org_id PK
    uuid id PK
    text name
    text state
    timestamptz created_at
  }
```

*Figure: The tables on the main branch. `kernel.schema_migrations` is global (it describes the installation). `fixture.widgets` is a test-only table that follows the conventions; its key starts with `org_id`.*

`kernel.schema_migrations` (`kernel/data/migrations/0001_ledger_and_wall.sql`):

| Column | Constraint |
|---|---|
| `id` | primary key (UUIDv7, generated in Go by `record`) |
| `source`, `version` | `UNIQUE (source, version)`; `source ~ '^[a-z][a-z0-9_]{0,39}$'`; `version > 0` |
| `name` | `name ~ '^[a-z][a-z0-9_]*$'` |
| `checksum` | `checksum ~ '^[0-9a-f]{64}$'` (SHA-256 of the file, hex) |
| `is_transactional` | boolean |
| `applied_at` | `timestamptz NOT NULL DEFAULT now()` |
| `duration_ms` | `bigint`, `>= 0` |

The application login has `SELECT` on the ledger but its `INSERT`, `UPDATE` and `DELETE` are revoked by `kernel/data/setup/ledger.sql`, run after the kernel's grants.

## SQL patterns

### The wall function

`kernel.wall(target text)` is the only way a table receives row-level security. It is `SECURITY INVOKER` with `search_path = pg_catalog`.

```sql
-- inside kernel.wall, for table rel:
ALTER TABLE rel ENABLE ROW LEVEL SECURITY;
ALTER TABLE rel FORCE ROW LEVEL SECURITY;
CREATE POLICY org_wall ON rel AS PERMISSIVE FOR ALL TO PUBLIC
  USING      (org_id = nullif(current_setting('launchway.org', true), '')::uuid)
  WITH CHECK (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
```

The setting name is the constant `data.OrgSetting` (`"launchway.org"`); `TestTheWallReadsTheOneSettingName` ties the migration text to it. When the setting is unset or empty, the comparison is against NULL and no row matches. How a transaction gets bound is the job of the [tenancy part](../internals/tenancy.md), which is In review.

### Limits applied at the start of each transaction

```sql
SELECT set_config('statement_timeout', $1, true)
    || set_config('lock_timeout', $2, true)
    || set_config('idle_in_transaction_session_timeout', $3, true),
  coalesce(current_setting('launchway.org', true), '')
```

The third argument `true` makes each setting local to the transaction. The second column is scanned; a non-empty value yields `ErrStaleBinding`.

### Migration lock

```sql
-- name: TryLockMigrations :one
SELECT pg_try_advisory_lock(@key::bigint)::boolean AS locked;
```

The key is the constant `migrateLockKey` (`0x6c77_6d69_6772_6174`). The runner calls it every 200 ms (`lockPoll`, with jitter) until it returns true or the context ends. `UnlockMigrations` calls `pg_advisory_unlock` at the end.

### Invalid indexes

`InvalidIndexes` selects names from `pg_index` joined to `pg_class` and `pg_namespace` where `NOT indisvalid` for one schema. A failed `CREATE INDEX CONCURRENTLY` leaves such an index.

## Migration algorithm

1. `Load` reads the kernel source and every registered source. Order is the kernel first, then the others sorted by name, each by number, regardless of the order passed in.
2. Source names match `^[a-z][a-z0-9_]{0,39}$`. File names match `^(\d{4})_([a-z][a-z0-9_]*?)(\.notx)?\.sql$`. Numbers run `1, 2, 3` without gaps or repeats. An empty file is invalid. The checksum is SHA-256 of the file body.
3. `Migrate` requires a `Clock` (`ErrNoClock`), connects with `statement_timeout = 0`, `idle_in_transaction_session_timeout = 0` and `lock_timeout` set to `LockTimeout`.
4. `requireOwner` reads the session login; anything other than `Logins.Owner`, or a superuser, gives `ErrNotOwner`.
5. `lockMigrations` takes the advisory lock (above).
6. `readLedger` reads rows ordered by `(source, version)` if `kernel.schema_migrations` exists.
7. `plan(files, rows, strict=true)`:
   - A ledger row with no file gives `ErrMissing`.
   - A checksum or name difference gives `ErrChanged`.
   - A pending file numbered below the highest applied number of its source gives `ErrOutOfOrder`.
8. For each pending file, `applyMigration`:
   - Transactional: in one transaction run the rendered `schema.sql` (`CREATE SCHEMA IF NOT EXISTS ... AUTHORIZATION owner`), the file, then `grants.sql` (plus `ledger.sql` for the kernel); check for invalid indexes in the source's schema; insert the ledger row; commit. A `lock_timeout` failure repeats the whole transaction after `wait.Backoff(attempt, 100ms, 2s)` with jitter, up to `retries` additional times.
   - `.notx.sql`: drop any invalid index of the schema (`DROP INDEX CONCURRENTLY IF EXISTS`), run the file in the simple protocol, fail with `ErrInvalidIndex` if one is left, then insert the ledger row. A failure to apply is therefore visible and a later run repeats the file.
9. The advisory lock is released and the applied list returned.

`VerifySchema` (a method of `Pool`) runs the same `plan` with `strict=false` in a read-only unbound transaction. Ledger rows the build does not know are ignored, which lets an older build run on a newer schema during a rollout. A file the ledger lacks gives `ErrBehind`.

`Fingerprint(ms)` hashes `source/version/name/checksum` lines of all migrations to one SHA-256 value; `TestFingerprintChangesWithAnyFile` asserts it changes with any file.

### Grants rule

`grants.sql`, run for each source's schema after each migration: `USAGE` on the schema for the application and read logins; `SELECT, INSERT, UPDATE, DELETE` on all tables and `USAGE, SELECT, UPDATE` on all sequences for the application login; `SELECT` on tables and sequences for the read login. `TRUNCATE`, `TRIGGER` and `REFERENCES` are never granted.

### Database preparation

`access.sql` revokes all database rights from `PUBLIC`, grants `CONNECT` to the three logins and `CREATE` to the owner, sets `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout` on the application and read logins (30 s, 5 s and 30 s) and `default_transaction_read_only = on` on the read login. It also revokes the large-object functions from `PUBLIC`. `database.sql` makes the owner the owner of `public`, revokes `ALL` on `public` from `PUBLIC`, revokes default function execute rights, and installs the event trigger:

```sql
CREATE SCHEMA lw_guard;
CREATE FUNCTION lw_guard.refuse_ddl() RETURNS event_trigger ...
  -- raises insufficient_privilege when session_user is the application or read login
CREATE EVENT TRIGGER lw_refuse_ddl ON ddl_command_start EXECUTE FUNCTION lw_guard.refuse_ddl();
```

Login names are configuration: `setup.Logins{Owner, App, Read}`, validated against `^[a-z][a-z0-9_]{0,39}$` and required to be three distinct names.

## Limits and defaults

| Constant | Value | Where |
|---|---|---|
| `DefaultStatementTimeout` | 30 s | `kernel/data/pool.go` |
| `DefaultLockTimeout` | 5 s | same |
| `DefaultIdleInTxTimeout` | 30 s | same |
| `DefaultMaxConns` | 10 | same |
| `DefaultAcquireTimeout` | 5 s | same |
| `DefaultRerun` | 5 (a value a caller may pass; the default of `RerunUpTo` is 0) | `kernel/data/tx.go` |
| rerun back-off | base 10 ms, cap 500 ms, jittered | `retryBase`, `retryLimit` |
| `rollbackLimit` | 5 s | `kernel/data/tx.go` |
| `DefaultMigrateLockTimeout` | 2 s | `kernel/data/migrate.go` |
| `DefaultMigrateLockRetries` | 10 | same |
| `BulkChunk` | 1000 rows | `kernel/data/bulk.go` |

Back-off is `wait.Backoff(attempt, base, limit)`: `base` doubled per attempt up to `limit`; `wait.Jitter` then picks a value between half and all of it (`kernel/wait/wait.go`).

## Configuration

`data.Config`: `URL`, `MaxConns`, `StatementTimeout`, `LockTimeout`, `IdleInTxTimeout`, `Name` (the `application_name`), `AcquireTimeout`. Zero values take the defaults. `data.MigrateConfig`: `URL` (owner login), `Logins`, `LockTimeout`, `LockRetries`, `Clock`.

`TxOptions`: `Isolation` (`ReadCommitted` default, `RepeatableRead`, `Serializable`), `ReadOnly`, `RerunUpTo`, `Check`, `Unbound`.

## Error catalog

Errors are sentinel values; each wraps the driver's error, so `errors.Is` and `errors.As` still reach it.

| Error | Meaning | SQLSTATE or source |
|---|---|---|
| `ErrCanceled`, `ErrDeadline` | The caller's context ended | context |
| `ErrStatementTimeout` | Statement exceeded the timeout | `57014` |
| `ErrLockTimeout` | Waited too long for a lock | `55P03` |
| `ErrIdleInTransaction` | Idle transaction ended | `25P03` |
| `ErrReadOnly` | Write in a read-only transaction | `25006` |
| `ErrConflict` | Serialization failure or deadlock, reruns used up | `40001`, `40P01` |
| `ErrOutcomeUnknown` | Commit did not answer | connection or context |
| `ErrCheckFailed` | `TxOptions.Check` refused | |
| `ErrNoCheck` | Neither `Check` nor `Unbound`, or both | |
| `ErrStaleBinding` | Connection carries an Organization setting at start | |
| `ErrPoolExhausted` | No connection within `AcquireTimeout` | |
| `ErrNoURL`, `ErrNoClock` | Missing configuration | |
| `ErrLoginTooPowerful` | Application login has rights it must not have | |
| `ErrNotOwner` | Migrations started under another login | |
| `ErrInvalidMigration` | A source breaks the file rules | |
| `ErrChanged`, `ErrMissing`, `ErrOutOfOrder`, `ErrBehind` | Ledger and files disagree | `kernel/data/plan.go`, `migrate.go` |
| `ErrInvalidIndex` | A concurrent build left an invalid index | |

## Login check

`CheckApplicationLogin` runs the `LoginFacts` query (`kernel/data/queries/logins.sql`) for `session_user`. It fails with `ErrLoginTooPowerful` listing every condition that holds: superuser, `BYPASSRLS`, create roles, create databases, replication, owning relations, schemas or functions, `CREATE` on any non-system schema or on the database, any role membership, owning any object in the current database (via `pg_shdepend`), `EXECUTE` on a function with a non-default ACL (the allowed list `pinnedFunctions` is empty), rights on a server setting (`pg_parameter_acl`), named in default privileges, stored settings other than the timeouts and `default_transaction_read_only`, and `TRUNCATE`, `TRIGGER` or `REFERENCES` on any table. `TestTheCheckRefusesEveryWayToHoldMorePower` exercises these against a real database using probe scripts in `internal/testlib/probe/`.

## Generated queries

`sqlc.yaml` has three entries, each a schema, a queries directory and an output package:

| Queries | Output package |
|---|---|
| `internal/testlib/fixture/queries` | `fixturedb` |
| `kernel/data/queries` | `kernel/data/internal/dbq` |
| `tools/migcheck/queries` | `tools/migcheck/internal/catq` |

All three use `pgx/v5` and `emit_empty_slices`. `sqlc/schemas.sql` creates the schemas for sqlc only, because the runner creates real schemas. A query file must have one statement per `-- name:` line. The generated files are committed; `make generate` rewrites them and the `generated` gate fails when they are stale.

### Bulk writes

A bulk write is a generated query taking parallel arrays (`INSERT ... SELECT unnest($1::uuid[]), unnest($2::text[])`). `InChunks(ctx, items, size, fn)` calls `fn` with consecutive slices (default `BulkChunk`), checks `ctx.Err()` before each, and stops at the first error. `TestInChunksSplitsInOrderAndStopsAtTheFirstError` and `TestBulkInsertInChunksThroughAGeneratedQuery` cover it.

## Migration check rules

`tools/migcheck` parses each file with PostgreSQL's parser (`pg_query_go`), migrates a throwaway database and reads its catalog. It is run by the `arch` gate through `TestTheRepositoryMigrationsFollowTheConventions` and its fixtures. Rule names (constants in `tools/migcheck/finding.go`) fall into three groups.

- **Statements** (32 rules): `invalid-sql`, `unlisted-statement` (anything not allowed is refused), `schema-qualified`, `own-schema`, `forbidden-type`, `column-default`, `persistence`, `partition`, `alter-action`, `drop`, `rename`, `alter-type`, `set-not-null`, `add-column-not-null`, `volatile-default`, `constraint-not-valid`, `unique-using-index`, `index-concurrently`, `concurrently-needs-notx`, `notx-shape`, `drop-index`, `index-method`, `wall-form`, `security-definer`, `comment-target`, `kernel-only`, `unlisted-function`, `unlisted-operator`, `unlisted-expression`, `index-option`, `index-only`, `identifier`. Allowed column types are `uuid`, `text`, `bool`, `int2`, `int4`, `int8`, `numeric`, `float4`, `float8`, `date`, `timestamptz`, `jsonb`, `bytea`, `interval`. Column defaults may call only `now` and `transaction_timestamp`. A file whose name starts `contract_` may drop columns and constraints.
- **Catalog** (19 rules): `primary-key-uuid`, `id-column-uuid`, `time-column`, `status-check`, `boolean-column` (names `is_`, `has_` or `allow_` prefix), `scope-column`, `row-security`, `policy-exact`, `scoped-foreign-key`, `scoped-unique-index`, `scoped-index`, `foreign-key-index`, `naming`, `unvalidated-constraint`, `global-table-listed`, `global-table-has-scope`, `relation-kind`, `unlisted-object`, `schema-owner`. `policy-exact` compares each policy with the one `kernel.wall` writes.
- **Queries** (6 rules): `query-shape`, `query-kind` (only `SELECT`, `INSERT`, `UPDATE`, `DELETE`), `query-call` (`current_setting` is for the policy only), `query-operator`, `query-relation` (no catalog or information schema in an application query), `query-layout` (one `sqlc.yaml`, exact generated file names).

`Discover` finds sources: the kernel's own, plus `modules/<name>/migrations`. A `migrations/` directory elsewhere under `kernel/` is refused. Modules register their files through `module.Migrations` (`kernel/module/migrations.go`: `FS` and `Dir`), so a module never imports the data layer.

## Source files

- `kernel/data/pool.go`, `tx.go`, `errors.go`, `logins.go`, `migrate.go`, `plan.go`, `source.go`, `bulk.go`
- `kernel/data/migrations/0001_ledger_and_wall.sql`, `kernel/data/queries/*.sql`, `kernel/data/setup/*.sql`
- `tools/migcheck/*.go`, `sqlc.yaml`, `sqlc/schemas.sql`, `quality/rules.json`

Related: [gates internals](../internals/quality-gates.md), [job queue internals](../internals/job-queue.md) (In review).
