---
title: "The wall: architecture"
level: architecture
status: exists
question: "How is an Organization isolated, and how is that proven?"
---

# The wall: architecture

**Question.** How is an Organization isolated, and how is that proven?

**Up:** [Multi-tenancy](../../concepts/tenancy.md)  
**Down:** [Binding](../../internals/tenancy/binding.md) · [Wall suite](../../internals/tenancy/wall-suite.md)

## Problem and scope

Every walled table holds rows of many Organizations. The wall is the database's refusal to show or accept a row of an Organization other than the one the transaction is bound to. This page covers the policy, the door `tenancy.InOrg` that binds a transaction, what a query can and cannot see, the failures, and the tables that are not walled. States and deletion are on [Organization lifecycle](lifecycle.md).

Out of scope: what a person may do inside an Organization (not built), and limits (see [lifecycle](lifecycle.md#limits)).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| TEN-1 | A transaction bound to Organization X reads and writes only rows with `org_id` equal to X | Database: policy `org_wall` | `TestTheDoorShowsAnOrganizationOnlyItsOwnRows` |
| TEN-2 | A transaction bound to no Organization sees no row of a walled table and cannot insert one | Database: policy compares `org_id` to NULL | `TestAGlobalTransactionSeesNoRowOfAWalledTable` |
| TEN-3 | Every table with an `org_id` column has row-level security enabled and forced, and exactly the policy `kernel.wall` creates | Gate: migration rules `wall-form`, `row-security`, `policy-exact`, `scope-column` | `TestTheCatalogueRulesRefuseTheirFixturesAndPassTheControls` |
| TEN-4 | The login passed to `data.Open` is not a superuser, does not bypass row-level security and owns nothing | Code: `CheckApplicationLogin` at `Open` | `TestOpenRefusesToStartUnderTheOwnerLogin`, `TestTheOwnerAndTheSuperuserFailTheCheck` |
| TEN-5 | Code outside the tenancy part reaches a handle only through `InOrg`, which needs a `Scope` | Types; rules `database-driver`, `unbound-transaction`, import rule on `kernel/data` | `TestTheDoorRefusesWhatIsNotAScope`, `TestTheDataLayerHasExactlyTheseImporters` |
| TEN-6 | A module cannot make a `Scope` for an Organization it was not given | Gate: rule `tenancy-admin` | `TestDataBansRefuseViolationsAndPassCompliantCode` |
| TEN-7 | A zero `Scope`, and an Organization the cell does not hold, are refused | Code (`ErrNoScope`, `ErrNotFound`) | `TestTheDoorRefusesAScopeMadeFromNothingAndAnOrganizationItDoesNotKnow` |
| TEN-8 | At the end of the function the transaction must still be bound to the Organization of its scope, else it rolls back | Code: `Check` passed to `InTx` | `TestACheckBeforeCommitCatchesATransactionThatRebindsItself` |
| TEN-9 | A connection that carries a binding is refused and closed | Code (`ErrStaleBinding`) | `TestAConnectionThatCarriesABindingIsRefusedAndClosed` |
| TEN-10 | After the start of a deletion returns, no write for that Organization commits, at `read committed`, `repeatable read` and `serializable`; after a suspension returns, the same holds at `read committed` only as far as tests show | Database locks, `bind_for_write` | `TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel` |
| TEN-11 | A row cannot be inserted with another Organization's id, and cannot be moved to another | Database: `WITH CHECK` of `org_wall` | `TestTheDatabaseRefusesARowWithTheWrongOrganizationAndAMoveToAnother` |
| TEN-12 | `InOrg` and global work cannot be nested | Code (`ErrNested`) | `TestInOrgInsideInOrgIsRefusedForTheSameAndForAnotherOrganization`, `TestGlobalWorkInsideInOrgAndInOrgInsideGlobalWorkAreRefused` |
| TEN-13 | Each module's tables hold the wall: no query of its generated set shows, changes or counts the other Organization's rows | Test: the wall suite | `TestTheSuitePassesTheExampleModuleAndSawEverythingInIt`, `TestTheSuiteCatchesEachClassOfLeak` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `kernel.wall(target)` | `kernel/data/migrations/0001_ledger_and_wall.sql`, redefined in `0032_unit_written.sql` | Enables and forces row-level security, creates `org_wall` on a table, and gives it the four statement triggers that mark a transaction that wrote it (see [The unit of work](../../internals/modules/unit-of-work.md#algorithm)) |
| `tenancy.InOrg`, `Scope` | `kernel/tenancy`, `internal/core/door.go` | The only way for a module to get a bound handle |
| `Cell` | `internal/core/cell.go` | One cell's pools and clock; checks that an Organization's `home_cell` is this cell |
| `kernel.bind_for_write` | `0004_sweep_batch.sql`, `0043_contract_bind_for_write_lock.sql` | Takes the lock that orders writers against state changes and sets the binding |
| `BindOrganization`, `BindOrganizationForWrite` (queries), `data.BoundOrganization` | `kernel/tenancy/queries/organizations.sql`, `kernel/data/pool.go` | Set and read the setting `launchway.org` |
| `admin` | `kernel/tenancy/admin` | Makes a `Scope` (`OrgScope`), runs global work, steps the lifecycle |
| Wall suite | `internal/testlib/wall` | Attacks a module's generated queries with two Organizations |

The policy, as created by `kernel.wall` for a table T:

```sql
ALTER TABLE T ENABLE ROW LEVEL SECURITY;
ALTER TABLE T FORCE ROW LEVEL SECURITY;
CREATE POLICY org_wall ON T AS PERMISSIVE FOR ALL TO PUBLIC
  USING      (org_id = nullif(current_setting('launchway.org', true), '')::uuid)
  WITH CHECK (org_id = nullif(current_setting('launchway.org', true), '')::uuid);
```

`kernel.wall` is `SECURITY INVOKER` with `search_path = pg_catalog`.

## What a query can and cannot see

| Session | Reads walled tables | Writes walled tables | Reads global tables | Basis |
|---|---|---|---|---|
| Application login, bound to X | Rows of X | Rows of X | Only through `kernel/tenancy`; application queries may not name schema `kernel` | TEN-1, rule `query-relation` |
| Application login, bound to none (global work) | None | None: `WITH CHECK` compares to NULL and refuses | `kernel.organizations`, the cell entries, reserved slugs and create keys, through the admin package | TEN-2 |
| Read login, bound to X | Rows of X | None: `SELECT` only, read-only by default | As above | `TestReadLoginReadsAndCannotWrite`, `TestReadOnlyWorkRunsOnTheReadLoginWhenTheCellHasOne` |
| Owner login | Not asserted by any test; the policy is forced for it, and a superuser or `BYPASSRLS` role would bypass it | Same | All | `FORCE`, rule `row-security`, `requireOwner` |
| Erase login, bound to X | The key (`org_id`, `id`, `txn_at`) of rows of X in the erased tables of the ledger | Deletes of rows of X in those tables, only while X is being deleted | The erased tables of the ledger, and the columns `id`, `state` and `home_cell` of `kernel.organizations` | `TestTheEraseLoginErasesOnlyTheBoundOrganizationBeingDeleted`, `TestTheEraseLoginTouchesNothingButTheLedger`, `TestTheEraseLoginReadsNothingOfTheLedgerButItsKey` |

- The binding is the session setting `launchway.org`. The database does not authenticate it: any statement that runs as the application login may set it. Only generated queries run, and the gates keep every other statement out (see Known limits).
- A bound transaction that reads another Organization's id from a column, a constant or a join finds no row, because the policy filters each table before the join.
- A walled table with a foreign key to another walled table keeps its `org_id` in the key (rule `scoped-foreign-key`), so a row cannot point across the wall.
- `COUNT`, `SUM` and a unique index see only the bound Organization's rows. A unique index on a walled table must start with `org_id` (rule `scoped-unique-index`); one that did not would answer "duplicate" for another Organization's value, which the wall suite reports as `unique-oracle`.

## Mechanism

```mermaid
%% alt: A write through InOrg: the door begins a transaction, the first statement tests for a stale binding, bind_for_write takes a shared lock and binds, the function runs, the check compares the binding, and the commit follows.
sequenceDiagram
  participant M as module function
  participant D as InOrg (door)
  participant P as InTx
  participant DB as PostgreSQL
  M->>D: InOrg(ctx, scope, opts, fn)
  D->>P: InTx(opts, Check: bound == id)
  P->>DB: BEGIN, limits, read launchway.org
  DB-->>P: empty (else ErrStaleBinding)
  D->>DB: kernel.bind_for_write(setting, id)
  DB->>DB: shared lock on the Organization, read state, set_config
  DB-->>D: state, home_cell
  D->>D: home cell, then admit(state)
  D->>M: fn(ctx, handle)
  M->>DB: generated queries, filtered by org_wall
  P->>DB: read launchway.org
  P->>P: Check: equals id, else ErrWrongOrganization
  P->>DB: COMMIT
```

*Figure: the binding is set after the first statement proves the connection clean, and read again before the commit.*

1. `InOrg` refuses a zero scope (`ErrNoScope`); `inOrg` then refuses a call made inside another `InOrg` or global work (`ErrNested`).
2. It picks the read pool when the options say read-only and the cell has one, else the main pool.
3. It calls `InTx` with a `Check` that reads `BoundOrganization` and compares it to the id, returning `ErrWrongOrganization`.
4. Inside the transaction a read-only call runs `set_config('launchway.org', id, true)` without a lock. A write call runs `kernel.bind_for_write`, which takes a shared advisory lock on the Organization at every isolation level and, above read committed, reads the row with `SELECT ... FOR SHARE`, reads the state, and sets the binding only when the row exists.
5. No row gives `ErrNotFound`. A `home_cell` that is not this cell gives `NotHereError` (`ErrNotHere`). Then `admit` decides on the state.
6. The function runs with a context that carries the Organization's id for logs and audit only (`TestTheContextOfTheFunctionCarriesTheOrganizationIDForLogsOnly`).
7. `Check` runs, then the commit.

### What `admit` decides

```mermaid
%% alt: The door's decision by Organization state and by whether the transaction is read-only: active is served; suspended is served read-only; deleting and deleted are refused; the sweep alone serves deleting.
flowchart TD
  S{"Organization state"} -- "active" --> OK["serve"]
  S -- "suspended" --> R{"read-only or operate mode?"}
  R -- "yes" --> OK
  R -- "no" --> E1["ErrSuspended"]
  S -- "deleting" --> W{"sweep mode?"}
  W -- "yes" --> OK
  W -- "no" --> E2["ErrGone"]
  S -- "deleted" --> E2
```

*Figure: a suspended Organization is read, never written; an Organization that is being deleted is refused except to the sweep.*

Sweep mode on any state other than `deleting` returns `ErrInvalidState`. Operate mode is used only by `SetLimit`, which writes the limits of a suspended Organization.

## Data model

```mermaid
%% alt: Global tables describe Organizations and the installation; the walled table organization_limits carries org_id and is filtered by org_wall.
erDiagram
  ORGANIZATIONS ||--o{ ORGANIZATION_LIMITS : "org_id"
  ORGANIZATIONS ||--o{ ORGANIZATION_CREATE_KEYS : "organization_id"
  ORGANIZATIONS {
    uuid id PK
    text slug
    text state
    text home_cell
  }
  ORGANIZATION_LIMITS {
    uuid org_id PK
    uuid id PK
    text limit_key
    bigint amount
  }
  ORGANIZATION_CREATE_KEYS {
    uuid id PK
    uuid organization_id
    text principal
    text idem_key
  }
```

*Figure: `organization_limits` is walled (its column is `org_id`); `organizations` and `organization_create_keys` are global.*

The global tables, a closed list in `quality/rules.json` (`migrations.global_tables`), are `kernel.organizations`, `kernel.reserved_slugs`, `kernel.organization_create_keys`, `kernel.audit_outbox` (retired: nothing writes or reads it and it holds nothing new), `kernel.cell_entries` and `kernel.schema_migrations`, the job queue's tables, and the identity part's seven tables of operators (see [Operator access](../access/index.md#data-model)). Every other table has an `org_id` column and the wall, or the migration check refuses it (`global-table-listed`, `global-table-has-scope`, `scope-column`). A table that spans Organizations is added to the list by changing that file; `quality/` is a protected path.

### Global tables carry no policy

The global tables have no row-level policy. At database level, a transaction bound to an Organization can read and write `kernel.organizations`, `kernel.audit_outbox` and the others: the application login holds `SELECT`, `INSERT`, `UPDATE` and `DELETE` on them (`grants.sql`), except the tables that only grow (`kernel.cell_entries`), where the grant is `SELECT` and an `INSERT` that leaves `txn_at` to the database; `SetLimit` itself inserts a cell entry from inside a bound transaction. The build-time rule `query-relation` is what prevents a module's query from naming schema `kernel`; the trigger `organizations_guard` limits what a write to `kernel.organizations` may do. No test attempts such a query from a bound transaction.

### Work across Organizations

Code that runs bound to no Organization takes one of five forms.

| Form | What runs | Event recorded |
|---|---|---|
| `admin.Global(ctx, cell, reason, fn)` | A change or listing of the global tables | One `kernel.cell_entries` row with the reason, in the same transaction, before `fn`; `ErrNoReason` for an empty reason |
| `admin.Housekeep(ctx, cell, fn)` | Repeated bookkeeping: heartbeats, turns of the round, schedules and singletons, the sweep's listing of the Organizations being deleted, expired keys, the table list of the catalog | None: it changes nothing an auditor asks about, and would fill the trail |
| `admin.ReadGlobal(ctx, cell, fn)` | A read-only look across Organizations by the jobs part | None |
| `Cell.unbound` (internal) | `GetByID`, `GetBySlug`, `ForPrincipal` and `Pending`, read-only | None: the lookup is on the path of every request |
| `data.TxOptions{Unbound: true}` | `CheckSchema` and the migration check, read-only; the migration runner uses its own connection | None |

The rule `global-work` limits who may call `admin.Global`, `admin.ReadGlobal` and `admin.Housekeep`, and the reasons in use are in [Tenancy API](../../reference/tenancy-api.md#global-work-reasons). The rule `unbound-transaction` limits who may pass `Unbound`. None of them sees a row of a walled table.
| TEN-14 | The owner login, which owns every table, is held by the wall too: bound to no Organization it reads no row, changes none and inserts none, and bound to Organization A it reads only A's rows and cannot insert a row of another Organization or move a row to one | Database: forced row-level security | `TestTheOwnerChecksEachFindTheirOwnLooseness`, `TestTheOwnerCannotSwitchRowSecurityOff` (the wall suite, `internal/testlib/wall`; `kernel/data/migrate_test.go`) |
| TEN-15 | The context `InOrg` gives its function says whether the transaction is at `read committed` (`ReadsCommitted`), where each statement sees everything committed before it began; any other context says no | Code (`withIsolation`) | `TestTheDoorSaysWhetherItsTransactionReadsWhatIsCommitted` |

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| A transaction is not bound and queries a walled table | Zero rows | None | `TestAGlobalTransactionSeesNoRowOfAWalledTable` |
| An insert carries another Organization's id, or an update moves a row | The database refuses | `data.PolicyViolation` (`tenancy.IsWallViolation`) | `TestTheDatabaseRefusesARowWithTheWrongOrganizationAndAMoveToAnother`, `TestAWallRefusalIsNotTakenForAMissingRight` |
| The function rebinds the transaction to another Organization | Rolled back before the commit | `ErrWrongOrganization` inside `ErrCheckFailed` | `TestACheckBeforeCommitCatchesATransactionThatRebindsItself` |
| The connection carries a binding at the start | Refused, connection closed | `ErrStaleBinding` | `TestAConnectionThatCarriesABindingIsRefusedAndClosed` |
| Organization is suspended and the call writes | Refused; a read-only call is served | `ErrSuspended` | `TestASuspendedOrganizationCanBeReadAndNotWritten` |
| Organization is deleting or deleted | Reads and writes refused | `ErrGone` | `TestADeletingOrganizationRefusesWritesAndReads` |
| Organization lives in another cell | Refused with the home cell's name | `ErrNotHere`, `NotHereError` | `TestAnOrganizationOfAnotherCellIsNotServedHere` |
| No such Organization, or a zero scope | Refused | `ErrNotFound`, `ErrNoScope` | `TestTheDoorRefusesAScopeMadeFromNothingAndAnOrganizationItDoesNotKnow` |
| A write in a read-only call | Refused by the database | `data.ErrReadOnly` | `TestAReadOnlyTransactionRefusesAWrite` |
| `InOrg` inside `InOrg` | Refused before a second connection is taken | `ErrNested` | `TestAPoolOfFourWithFourNestedCallersDoesNotHang` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Length of a cell name | 40 characters, the slug grammar | `core.New`, `organizations_home_cell_check` |
| Rows a delete batch removes | `data.BulkChunk`, 1000 by default | `SweepOptions.BatchSize` |
| Time a write waits for the Organization lock | 5 s (`DefaultLockTimeout`), then `ErrLockTimeout` | `kernel/data/pool.go` |
| Organizations in the plan test | 200 000, no sequential scan | `TestEveryListQueryUsesAnIndexAtTwoHundredThousandOrganizations` |
| Isolation levels tested for a suspension | `read committed` only; a deletion is tested at all three | `TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot`, `TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel` |

## Trade-offs

**A policy per table, not a filter per query.** Rejected: `WHERE org_id = $1` in each query. A forgotten filter is silent. Cost: every walled table needs the call to `kernel.wall` and its `org_id` in each key, and the cost of the policy is paid on every statement; `BenchmarkDoorInOrgReadOnly` and `BenchmarkDoorBareReadOnly` report it and assert nothing.

**A session setting, not a role per Organization.** Rejected: one database role per Organization. Roles grow with Organizations and cannot be pooled. Cost: the binding is an unauthenticated setting, so the guarantee depends on what statements can run (Known limits).

**Check before commit, not trust.** Rejected: rely on the policy alone. A function that rebinds could write rows of two Organizations. Cost: a rebinding transaction is rolled back, though what it read before the check is not unread.

**Read-only calls take no lock.** Rejected: lock on every call. A read of a suspended Organization needs no ordering against the state change. Cost: a reader may serve data for a moment after a suspension began; `TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot` pins this.

## Verification

`kernel/tenancy/internal/core` tests run against a real PostgreSQL with the fixture table `fixture.widgets` (walled). `internal/testlib/db_test.go` runs `TestRowLevelSecurityHidesOtherOrganizationsRows`. The [wall suite](../../internals/tenancy/wall-suite.md) runs against every module's generated queries and fails the build on a leak. `make arch` runs the migration check and the import rules.

## Known limits

- The binding is a setting that the application login may change; `set_config` and `kernel.bind_for_write` are granted to it. Generated queries only, the query rule `query-call`, the `sql-text` and `statement-call` bans and the handle's single statement are what prevent a hostile statement. A defect in one of those gates is a defect of the wall.
- The check before commit rolls a rebinding transaction back and does not hide what it read after rebinding.
- A PostgreSQL superuser or a role with `BYPASSRLS` sees every row. The application login is checked for this when the pool opens (TEN-4), and the owner login when migrations start (MIG-12).
- The owner check stops a migration from reading or writing across Organizations by accident. It is not a limit on schema changes: the owner owns the tables and could write `ALTER TABLE ... NO FORCE ROW LEVEL SECURITY` or `DROP POLICY`, and what refuses that is the migration check, which allows no policy statement and no change to row-level security in a migration and compares every table's policy with the wall's.
- A number computed from another Organization's rows that equals no stored value is not found by the wall suite.
- The request path of the API part imports the admin package (rule `tenancy-admin`), to find an Organization by its slug and to open the doors of a request.
