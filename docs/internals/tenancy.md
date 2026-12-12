# Internals: multi-tenancy

<Status s="review" />

The mechanisms of the tenancy part, as implemented on the branch where it is in review. Concepts are on [the concept page](../concepts/tenancy.md); the component view and decisions are in [the architecture](../architecture/tenancy.md). The API surface is also listed in [the tenancy API reference](../reference/tenancy.md).

## Schema

All tables below are in the `kernel` schema (migrations `kernel/data/migrations/0001_ledger_and_wall.sql` to `0004_sweep_batch.sql`). Only `organization_limits` is walled; the others are global by design, because the tenancy part reads them before it knows whose data to open.

```mermaid
%% alt: Entity-relationship diagram of the kernel tables of the tenancy part. Create keys and limits refer to an Organization by id without a foreign key. The audit outbox records events about an Organization.
erDiagram
  organizations {
    uuid id PK
    text slug UK
    text name
    text state
    text previous_state
    text home_cell
    timestamptz created_at
    timestamptz updated_at
  }
  reserved_slugs {
    uuid id PK
    text word UK
    text reason
    timestamptz added_at
  }
  organization_create_keys {
    uuid id PK
    text principal
    text idem_key
    uuid organization_id
    text slug
    text name
    timestamptz expires_at
  }
  organization_limits {
    uuid org_id PK
    uuid id PK
    text limit_key
    bigint amount
  }
  audit_outbox {
    uuid id PK
    timestamptz recorded_at
    text cell
    text reason
    uuid subject_id
  }
  organizations ||--o{ organization_create_keys : "by id, no foreign key"
  organizations ||--o{ organization_limits : "by org_id, walled"
  organizations ||--o{ audit_outbox : "subject_id, no foreign key"
```

*Figure: the tables of the tenancy part. Relationships are logical: no walled table has a foreign key to `kernel.organizations`, so deleting an Organization is never a cascade.*

### `kernel.organizations`

| Column | Rules |
|---|---|
| `id uuid` | Primary key. Generated as a UUIDv7 (`uuid.NewV7`), so ids are time-ordered. |
| `slug text` | Unique. Check `organizations_slug_check`: `^[a-z][a-z0-9]*(-[a-z0-9]+)*$`, length 3 to 40, not shaped like a UUID. |
| `name text` | Check `organizations_name_check`: 1 to 100 characters, equal to its own `btrim`. |
| `state text` | One of `active`, `suspended`, `deleting`, `deleted`. Default `active`. |
| `previous_state text` | Set by the guard trigger, never by the caller. |
| `home_cell text` | Same word grammar as a slug, at most 40 characters. |

`organizations_transition_check` accepts only these pairs of `(previous_state, state)`: `(NULL, active)`, `(active, suspended)`, `(active, deleting)`, `(suspended, active)`, `(suspended, deleting)`, `(deleting, deleted)`.

Indexes for listing, which is a keyset walk in id order per cell:

| Index | Serves |
|---|---|
| `organizations_home_cell_id_idx (home_cell, id)` | the walk over all states |
| `organizations_home_cell_active_id_idx (home_cell, id) WHERE state = 'active'` | the walk over active Organizations when most rows are deleted |
| `organizations_home_cell_state_id_idx (home_cell, state, id) WHERE state <> 'active'` | the walk over any other single state |

Each state has its own query (`ListActiveOrganizations`, `ListSuspendedOrganizations`, `ListDeletingOrganizations`, `ListDeletedOrganizations`) with the state written into the SQL, so the planner can choose the partial index even with a generic plan.

### The guard trigger

`kernel.organizations_guard()` is a `BEFORE INSERT OR UPDATE OR DELETE` row trigger. It applies to the owner login as well. Each refusal is a `check_violation` with a named constraint so callers can tell them apart through `data.Violation`:

| Constraint name | Refuses |
|---|---|
| `organizations_never_removed` | any `DELETE` |
| `organizations_slug_reserved` | an insert whose slug is in `kernel.reserved_slugs` |
| `organizations_new_active` | an insert that is not `active` or has a `previous_state` |
| `organizations_immutable` | a change to `id`, `slug`, `home_cell` or `created_at` |
| `organizations_step` | a state change that is not on the line, including reviving `deleted` |

On a legal state change the trigger sets `NEW.previous_state := OLD.state`; otherwise it keeps `OLD.previous_state`. A hand-written `previous_state` is replaced.

### Other global tables

- `kernel.reserved_slugs (id, word, reason, added_at)`: words no slug may take. `ensureReserved` inserts the kernel's list (`reservedSlugs()` in `state.go`) the first time a cell creates an Organization. Adding a word blocks new Organizations and does not rename existing ones.
- `kernel.organization_create_keys (id, principal, idem_key, organization_id, slug, name, expires_at, created_at)`: unique on `(principal, idem_key)`; `idem_key` is 8 to 128 characters, `principal` 1 to 200. Indexed on `expires_at` and `organization_id`.
- `kernel.audit_outbox (id, recorded_at, cell, reason, subject_id)`: written in the same transaction as the work it records.
- `kernel.organization_limits (org_id, id, limit_key, amount, created_at, updated_at)`: primary key `(org_id, id)`, unique `(org_id, limit_key)`, `amount >= 0`. Walled with `SELECT kernel.wall('kernel.organization_limits');`.

## The wall: policy SQL

`kernel.wall(target text)` is the only way a table gets row-level security. It is `SECURITY INVOKER` with `search_path = pg_catalog`.

```sql
-- Effect of SELECT kernel.wall('schema.table'), as written in the function body:
ALTER TABLE schema.table ENABLE ROW LEVEL SECURITY;
ALTER TABLE schema.table FORCE ROW LEVEL SECURITY;      -- the table owner is subject too
CREATE POLICY org_wall ON schema.table
  AS PERMISSIVE FOR ALL TO PUBLIC                        -- every command, every role
  USING      (org_id = nullif(current_setting('launchway.org', true), '')::uuid)
  WITH CHECK (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
```

How it behaves:

- `current_setting('launchway.org', true)` returns `NULL` when the setting does not exist, and `nullif(..., '')` turns an empty string into `NULL`. `org_id = NULL` is never true, so an unbound transaction sees no rows and can write none.
- `USING` filters reads, updates and deletes. `WITH CHECK` refuses an insert with another `org_id` and an update that moves a row to another Organization. A refusal carries SQLSTATE `42501`; `data.Violation` reports it as `PolicyViolation` when the server routine is `ExecWithCheckOptions`, and as `PermissionDenied` otherwise.
- `tools/migcheck` compares each walled table's policies with exactly this definition (`canonicalPolicyName = "org_wall"`, rule `policy-exact`) and refuses `CREATE POLICY` and `ALTER TABLE ... ROW LEVEL SECURITY` in any migration.
- Every walled table must carry `org_id uuid NOT NULL` and `id uuid NOT NULL`, with primary key `(org_id, id)`. The sweep needs both columns; a table with `org_id` and no `id` makes the sweep fail with `ErrNoIDColumn`.

## How binding works

The setting name is the constant `data.OrgSetting = "launchway.org"` in `kernel/data/pool.go`. A test ties the migration text to it.

**Binding.** Two generated queries (`kernel/tenancy/queries/organizations.sql`) bind a transaction, and nothing else in the kernel does:

```sql
-- BindOrganization: read path, no lock
SELECT set_config(@setting::text, o.id::text, true)::text AS bound, o.state, o.home_cell
FROM kernel.organizations o WHERE o.id = @id;

-- BindOrganizationForWrite: write path, one round trip
SELECT kernel.bind_for_write(@setting::text, @id::uuid)::text AS state, o.home_cell
FROM kernel.organizations o WHERE o.id = @id::uuid;
```

The third argument `true` makes the setting local to the transaction. No row means no binding.

`kernel.bind_for_write(setting, org)` holds the Organization's state still while the transaction writes:

```sql
IF current_setting('transaction_isolation') = 'read committed' THEN
    -- shared advisory lock keyed by the Organization; each statement then sees committed data
    PERFORM pg_advisory_xact_lock_shared(hashtextextended('launchway.organization:' || org::text, 0));
    SELECT o.state INTO current_state FROM kernel.organizations o WHERE o.id = org;
ELSE
    -- the snapshot predates the lock and could be stale: lock the row instead
    SELECT o.state INTO current_state FROM kernel.organizations o WHERE o.id = org FOR SHARE;
END IF;
IF current_state IS NOT NULL THEN PERFORM set_config(setting, org::text, true); END IF;
```

A state change takes the same advisory key exclusively (`LockOrganizationForChange`: `pg_advisory_xact_lock(hashtextextended('launchway.organization:' || id, 0))`), so it waits for writers already running, and every writer after it reads the new state. The race is covered by `TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel` (integration test against PostgreSQL) and `TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot`.

**Checks around the binding** (`Pool.InTx` in `kernel/data/tx.go`):

1. The first statement of each transaction sets the three timeouts locally and reads `launchway.org`. Non-empty means `ErrStaleBinding`; the connection is closed rather than returned to the pool (`release`).
2. After the function, `TxOptions.Check` runs `data.BoundOrganization` and compares it with the scope's id. A difference returns `ErrWrongOrganization` wrapped in `ErrCheckFailed`.
3. `InTx` returns `ErrNoCheck` unless `Check` is set or `Unbound` is true. A rule limits `Unbound` to the migration runner and checker, the test helpers and the tenancy core.
4. A connection string that sets a setting in the kernel's namespace for every connection is refused when the pool is configured (`refuseOrgSetting`).

**Options.** `tenancy.Options` has `ReadOnly`, `Isolation` (`ReadCommitted`, `RepeatableRead`, `Serializable`) and `RerunUpTo`. The zero value is a read-write transaction at read committed that runs once. `RerunUpTo` states that the function is safe to run again after a serialization failure or deadlock; without it the conflict returns as `data.ErrConflict`. With a read login configured (`Config.ReadPool`), read-only calls run on it, so the database holds a read-only call twice: by transaction mode and by login rights.

**Handle.** The function receives `Tx = data.DBTX`, three methods (`Exec`, `Query`, `QueryRow`) wrapped so that calls are always sent in the extended protocol with no query-mode arguments. Code with only this handle cannot reach the connection or issue session-level statements.

## The administrative surface

`kernel/tenancy/admin` re-exports the cell and its operations. `Global(ctx, cell, reason, fn)` runs `fn` in a transaction with `Unbound: true`, writes an event row first, then runs `fn`; both commit or neither does. `reason` must be a non-empty constant (`ErrNoReason` otherwise), such as `organization.create`. Reasons in use: `organization.create`, `organization.list`, `organization.rename`, `organization.suspend`, `organization.resume`, `organization.begin_deletion`, `organization.end_deletion`, `organization.reserve_slugs`, `organization.clear_create_keys`, `organization.set_limit`, `audit.trim_outbox`.

Rules in `quality/rules.json` that keep this surface closed:

| Rule | Bans | Reason in short |
|---|---|---|
| `tenancy-admin` | imports of `kernel/tenancy/admin` | a package that could import it could act on an Organization it was never given |
| `global-work` | references to `admin.Global` | global work reaches the Organizations table and the catalog |
| `scope-from-context` | `tenancy.OrganizationIDFromContext` | the id in a context is set by whoever called |
| `door-context` | a function given to `InOrg` or `Global` that uses a context declared outside it | a call inside it would take a second connection and is not seen as nested |
| `wall-tested` | registering module migrations without a test that calls `wall.Run` | tables nobody proved can be neither seen nor changed from another Organization |

At the time of writing the `home` lists of `tenancy-admin` and `global-work` name only the tenancy packages and the test helpers; the rule text names the request path, the jobs part and the server's wiring as the intended importers, which are added when those parts exist.

## Lifecycle operations

| Operation | Effect |
|---|---|
| `Create(CreateParams{Slug, Name, Key, By})` | Validates slug and name in code, then inserts as global work. With `Key`, a retry by the same principal with the same slug and name within `CreateKeyTTL` (24 hours) returns the first Organization; the same key with other values is `ErrConflict`; another principal's identical key is a different key. A race on the key retries the lookup once. |
| `Suspend`, `Resume`, `BeginDeletion` | One `TransitionOrganization` update after taking the exclusive advisory lock. `BeginDeletion` also clears the Organization's create keys in the same transaction. Repeating a step to the state already reached is not an error. |
| `Rename` | Allowed in `active` and `suspended`; the slug never changes. |
| `List` | Keyset by id after a cursor; `page_size` is clamped to `MaxPageSize`. |
| `SetLimit` | See below. |
| `ForPrincipal(Principal)` | The Organization a verified principal belongs to; the principal interface is `OrganizationID() uuid.UUID`. |

## The sweep algorithm

`Cell.Sweep(ctx, id, SweepOptions{BatchSize, MaxBatches})` deletes the rows of an Organization in `deleting` state.

1. Read the Organization. `deleted` returns `Done: true` at once; any state other than `deleting` returns `ErrInvalidState`.
2. List tables from the catalog (`Tables` runs `ListTables`, which returns every ordinary or partitioned table outside system schemas, not partitions, with `has_scope`, `has_id`, `is_walled`). A table with `org_id` and no `id` fails with `ErrNoIDColumn`.
3. For each such table, repeatedly run `InOrg` in `modeSweep` and call `kernel.sweep_batch(schema, table, batch)`; stop that table when a batch removes fewer rows than `batch`. `BatchSize` defaults to `data.BulkChunk`.
4. Pass over all tables again; repeat until a whole pass removes nothing. This covers rows another sweeper was deleting concurrently.
5. Only then `finishDeletion` moves the row to `deleted`. If `MaxBatches` is set and reached, the call returns with `Done: false` so a job can yield and call again.

`kernel.sweep_batch` runs with the caller's rights, so the policy applies. It refuses a session bound to no Organization, takes `pg_advisory_xact_lock` exclusively, requires the state to be `deleting`, requires `org_id` and `id` columns, then:

```sql
DELETE FROM <table> WHERE (org_id, id) IN
  (SELECT org_id, id FROM <table> WHERE org_id = $1 ORDER BY id LIMIT $2);
```

The application login is granted `EXECUTE` on exactly two kernel functions, `kernel.bind_for_write` and `kernel.sweep_batch`; `pinnedFunctions()` in `kernel/data/logins.go` lists them, and the login check refuses any other function with hand-set rights. Tests (integration against PostgreSQL): `TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast`, `TestTheSweepFindsTheTablesFromTheCatalog`, `TestTheSweepStatementDeletesOnlyTheBoundOrganizationsRows`, `TestTheSweepStatementRefusesAnOrganizationThatIsNotBeingDeleted`.

## Limits

`tenancy.Limit(ctx, tx, scope, key)` reads, inside the caller's transaction, the amount stored for the Organization or the default:

| Key (`LimitKey`) | Column value | Default |
|---|---|---|
| `LimitRunningJobs` | `running_jobs` | 20 |
| `LimitStorageBytes` | `storage_bytes` | 10 GiB (`10 << 30`) |
| `LimitRequestsPerMinute` | `requests_per_minute` | 600 |

The set is closed: a `CHECK` on `limit_key` lists the same names, and `TestTheTableAllowsExactlyTheLimitKeysOfTheCode` compares the two. A key that is not a limit, or a negative amount, is `ErrInvalidLimit`. `Cell.SetLimit` is an operator operation (mode `modeOperate`): it works on a suspended Organization, not on one being deleted, and writes an `organization.set_limit` event in the same transaction. Nothing enforces a limit in the tenancy part; a component that uses a resource asks and decides.

## Error catalog

| Error | Meaning | Typical source |
|---|---|---|
| `ErrNotFound` | no Organization with that id or slug | lookups, `InOrg` when no row binds |
| `ErrConflict` | slug taken, or idempotency key reused with other values | `Create` |
| `ErrInvalidState` | step not allowed from the current state, or sweep on a non-deleting Organization | lifecycle, `Sweep` |
| `ErrInvalidSlug`, `ErrReservedSlug`, `ErrInvalidName`, `ErrInvalidKey` | input refused | `Create`, `Rename` |
| `ErrNoScope` | zero `Scope` | `InOrg`, `Limit` |
| `ErrSuspended` | write to a suspended Organization | `InOrg` |
| `ErrGone` | any access to a `deleting` or `deleted` Organization | `InOrg` |
| `ErrNotHere` / `*NotHereError{HomeCell}` | the Organization belongs to another cell | lookups, `InOrg` |
| `ErrWrongOrganization` | binding differs from the scope at commit | check before commit |
| `ErrInvalidLimit` | unknown key or negative amount | `Limit`, `SetLimit` |
| `ErrNested` | `InOrg` or global work called inside the door's function | `InOrg`, `Global` |
| `ErrNoPool`, `ErrNoCell`, `ErrNoClock`, `ErrNoReason`, `ErrNoIDColumn` | configuration or table-shape problems | `New`, `Global`, `Sweep` |

Errors are constants of type `core.Err`, matched with `errors.Is`; the text is never read. Helpers `IsNoRows`, `IsDuplicate`, `IsRefusedValue` and `IsWallViolation` classify database refusals by SQLSTATE and server fields.

## The wall suite

`internal/testlib/wall` (`wall.Run(t, wall.Module[...]{...})`) is the test every module that owns tables must contain; rule `wall-tested` enforces that a package registering migrations calls it. A module supplies its `Name` (migration source and schema), `Migrations`, `New` (its generated queries), `Calls` (the call table written by `tools/walltable` from the generated queries and checked by `make generated`, so a new query is covered automatically and nothing uses reflection), `Seed`, and optionally `Tune` for arguments that need a particular shape.

The suite is an integration test against PostgreSQL:

1. Find the module's tables in the catalog; report `no-scope-column` and `not-walled`.
2. Create Organizations A and B, run `Seed` for each, and report `empty-table` for a table left empty.
3. Show an unbound transaction sees no rows (`unbound-sees-rows`).
4. Read attack: run every query bound to A with B's ids and text, and with A's `org_id` plus B's row ids; report `read-leak` if a result holds a value of B. Reads roll back. Queries returning one number are compared with the most rows A holds (`aggregate-leak`).
5. Write attack: run the same calls in committing transactions and compare B's dumped rows before and after (`write-leak`).
6. Unique constraints: seed A with B's values; a duplicate refusal means a unique constraint leaves out `org_id` (`unique-oracle`).
7. A query it cannot call with generated values is `cannot-call`. A run that sees no tables or queries fails.

The package `internal/testlib/wall/leaky` is a deliberately broken module (an unwalled table, a unique index without `org_id`, a table without `org_id`) used to prove the suite finds each defect. `internal/testlib/wall/example` is the model module. Stated limit: a number computed from B's rows that does not equal any stored value is not seen in a result, which is why the check that every table is walled matters.

## Scale tests

`kernel/tenancy/internal/core/plan_test.go` seeds 200,000 Organizations (`seededOrganizations = 200_000`) with one in twenty suspended, then explains every list and find query with a generic plan. For each case it asserts no sequential scan (`plan.SeqScans` empty) and that discarded rows are at most `10*Returned + 100`. It covers first and deep pages of each state and lookups by id and slug. A second test repeats this after deleting nineteen in twenty. These tests assert plan shape, not elapsed time. `bench_test.go` holds benchmarks that are not part of those assertions.

## Tests by kind

| Kind | Examples |
|---|---|
| Integration against PostgreSQL | `door_test.go` (own rows only, wrong-Organization writes refused, rebind caught by the check, stale binding closed), `guard_test.go` (illegal steps refused whoever writes), `lifecycle_test.go`, `sweep_test.go`, `limits_test.go`, `race_test.go` (writers versus deletion at each isolation level), `nested_test.go` (a pool of four with four nested callers does not hang) |
| Plan assertions | `plan_test.go` as above |
| Gate and fixture tests | `tools/archtest` bite tests for the bans; `tools/migcheck` for `policy-exact` |
| Suite self-tests | `internal/testlib/wall/wall_test.go` against `leaky` and `example` |

## Source map

| Topic | Path |
|---|---|
| Public surface | `kernel/tenancy/tenancy.go` |
| Admin surface | `kernel/tenancy/admin/admin.go` |
| Door and options | `kernel/tenancy/internal/core/door.go` |
| States, slug grammar, reserved words | `kernel/tenancy/internal/core/state.go` |
| Lifecycle and create keys | `kernel/tenancy/internal/core/lifecycle.go` |
| Sweep and catalog | `kernel/tenancy/internal/core/sweep.go`, `tables.go` |
| Limits | `kernel/tenancy/internal/core/limits.go` |
| Global work and outbox | `kernel/tenancy/internal/core/global.go` |
| Queries | `kernel/tenancy/queries/*.sql` |
| Wall function, Organizations, guard | `kernel/data/migrations/0001` to `0004` |
| Binding, stale-binding check, `InTx` | `kernel/data/pool.go`, `kernel/data/tx.go`, `kernel/data/violation.go` |
| Login check | `kernel/data/logins.go` |
| Policy comparison | `tools/migcheck/catalog.go` |
| Wall suite | `internal/testlib/wall/` |
