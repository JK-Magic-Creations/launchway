# Architecture: multi-tenancy

<Status s="built" />

This page describes how the tenancy part is built: its components, the path of a request through the wall, the lifecycle of an Organization, the invariants and where each is enforced, failure modes, security considerations and the decisions behind the design. For the idea in short, read [the concept page](../concepts/tenancy.md). For schemas and SQL, see [the internals](../internals/tenancy.md).

## Components

| Component | Where | Responsibility |
|---|---|---|
| `kernel/tenancy` | public surface | What a module sees: `InOrg`, `Scope`, `Organization`, `Tx`, `Options`, `Limit`, the state constants and the error values. It has no function that names an arbitrary Organization. |
| `kernel/tenancy/admin` | restricted surface | Everything that can name any Organization: `New` (a cell), `OrgScope`, `Global`, creating, looking up, listing, stepping the lifecycle, setting limits, sweeping. |
| `kernel/tenancy/internal/core` | implementation | The door (`door.go`), the lifecycle (`lifecycle.go`), the sweep (`sweep.go`), limits (`limits.go`), global work and the audit outbox (`global.go`). |
| `kernel/data` | data layer | The pool and `InTx`, which refuse a transaction with neither a `Check` nor `Unbound`, assert that the connection carries no binding, and run the check before the commit. `Violation` classifies database refusals. |
| Migrations `0001` to `0004` of the `kernel` schema | database | `kernel.wall(table)`, `kernel.organizations` with its guard trigger, `kernel.organization_limits`, `kernel.bind_for_write`, `kernel.sweep_batch`. |
| `tools/migcheck` | gate | Compares the policies of every walled table with the one canonical policy, letter for letter. |
| `internal/testlib/wall` | test suite | The wall suite every module that owns tables must pass. |

A **cell** is one deployment unit of the installation: its name and its database pools (`core.Config` has `Name`, `Pool`, an optional `ReadPool` and a `Clock`). An Organization has a `home_cell` and a cell serves only its own; asking another cell returns `ErrNotHere` with the home cell's name.

```mermaid
%% alt: Layers of the tenancy part. Modules use the public tenancy package. The kernel request path and wiring use the admin package. Both sit on the core package, which uses the data layer and the kernel schema in PostgreSQL.
flowchart TB
  M["Modules<br/>(notes, jobs, ...)"] --> T["kernel/tenancy<br/>InOrg, Scope, Limit"]
  RP["Request path, wiring,<br/>deletion job, test helpers"] --> AD["kernel/tenancy/admin<br/>names any Organization"]
  T --> CO["tenancy/internal/core"]
  AD --> CO
  CO --> DL["kernel/data<br/>Pool.InTx"]
  DL --> PG[("PostgreSQL<br/>kernel schema, org_wall policies")]
```

*Figure: the dependency direction. A rule in `quality/rules.json` (`tenancy-admin`) keeps modules away from the admin package.*

## A request through the wall

The request path verifies the caller, resolves the Organization with `Cell.ForPrincipal` (the same lookup as `GetByID`, for the Organization a verified principal belongs to), turns it into a `Scope` with `admin.OrgScope` and hands the scope to the module. The module passes the scope to `InOrg` together with the function that does its queries.

```mermaid
%% alt: Sequence of a write through the door. InOrg starts a transaction, the data layer asserts no stale binding, the bind query reads the state under a shared advisory lock, the function runs under row-level security, the check before commit confirms the binding, then the transaction commits.
sequenceDiagram
  participant M as Module
  participant D as InOrg (core)
  participant L as Pool.InTx (data)
  participant P as PostgreSQL
  M->>D: InOrg(ctx, scope, opts, fn)
  D->>L: InTx(opts with Check)
  L->>P: BEGIN, set timeouts, read launchway.org
  P-->>L: empty, so no stale binding
  D->>P: kernel.bind_for_write(setting, org)
  P-->>D: state and home cell, binding set for this transaction
  D->>D: admit(state, readOnly)
  D->>M: fn(ctx, tx)
  M->>P: generated queries (policy filters rows)
  P-->>M: only this Organization's rows
  M-->>D: nil
  D->>P: Check reads launchway.org, compares with scope
  P-->>D: same Organization
  L->>P: COMMIT
```

*Figure: the write path. A read-only call uses `kernel.organizations` through a `BindOrganization` query instead, with no lock, and may run on the read login's pool.*

Steps, as implemented in `kernel/tenancy/internal/core/door.go` and `kernel/data/tx.go`:

1. A zero `Scope` returns `ErrNoScope`. A call made from inside another door returns `ErrNested`.
2. `InTx` opens a transaction, sets the statement, lock and idle timeouts for that transaction, and in the same statement reads the setting `launchway.org`. A non-empty value means the connection carries a binding from outside a transaction: the call fails with `data.ErrStaleBinding` and the connection is closed instead of reused.
3. The bind statement sets `launchway.org` for the transaction only (`set_config(..., true)`) and returns the Organization's state and home cell. No row means no binding and `ErrNotFound`.
4. The state is judged by `admit`: a suspended Organization is served for read-only calls only (`ErrSuspended` otherwise); `deleting` and `deleted` are refused with `ErrGone`; a different home cell returns `ErrNotHere`.
5. The function runs. Every statement is filtered by the `org_wall` policy.
6. After the function returns and before the commit, `Check` reads the setting again and compares it with the scope's Organization. A mismatch rolls back with `ErrWrongOrganization`, wrapped in `data.ErrCheckFailed`.

## The state model

```mermaid
%% alt: State machine of an Organization. A new Organization is active. Active and suspended can move to each other. Both can move to deleting. Deleting moves to deleted, which is final.
stateDiagram-v2
  [*] --> active: Create
  active --> suspended: Suspend
  suspended --> active: Resume
  active --> deleting: BeginDeletion
  suspended --> deleting: BeginDeletion
  deleting --> deleted: Sweep completes
  deleted --> [*]
```

*Figure: the line of states. Any other step is refused by the database.*

| State | Read-only `InOrg` | Read-write `InOrg` |
|---|---|---|
| `active` | served | served |
| `suspended` | served | `ErrSuspended` |
| `deleting` | `ErrGone` | `ErrGone` |
| `deleted` | `ErrGone` | `ErrGone` |

Two exceptions are internal: the sweep is the only caller that works on a `deleting` Organization (mode `modeSweep`), and `SetLimit` works on a suspended Organization too (mode `modeOperate`) but not on one being deleted.

## Invariants and where each is enforced

| Invariant | Enforced in | How |
|---|---|---|
| A transaction sees and writes only rows of its bound Organization. | Database | `org_wall` policy on every table with `org_id`, `FORCE ROW LEVEL SECURITY`, `USING` and `WITH CHECK` on the same expression. |
| The application login cannot bypass the policy. | Data layer, at start | `CheckApplicationLogin` refuses a login that is a superuser, has `BYPASSRLS`, owns tables or schemas, and more. |
| Every walled table has exactly the canonical policy. | Gate | `tools/migcheck` rule `policy-exact`; migrations may not write `CREATE POLICY` themselves. |
| Code cannot run a statement without naming an Organization. | Type system | `InOrg` takes a `Scope`; `Scope` and `Organization` have unexported fields, so only `admin.OrgScope` and the kernel's lookups produce a usable value. A zero `Scope` is refused at run time with `ErrNoScope`. |
| Modules cannot name an arbitrary Organization. | Gate | Architecture rule `tenancy-admin` bans imports of `kernel/tenancy/admin`. |
| The Organization id in a context is never trusted. | Gate | Rule `scope-from-context` bans `OrganizationIDFromContext` outside a short list of packages. |
| The transaction is still bound to the right Organization at commit. | Data layer | `TxOptions.Check`; `InTx` returns `ErrNoCheck` if neither `Check` nor `Unbound` is set. |
| The lifecycle line is not skipped. | Database and code | A `CHECK` on `(previous_state, state)`, a `BEFORE` row trigger `organizations_guard`, and `CanStep` in code. |
| No write lands after deletion has begun. | Database | Writers hold a shared advisory lock per Organization (or `FOR SHARE` at higher isolation); state changes and the sweep take it exclusively. |
| Deleting leaves no row behind. | Sweep | Tables are found from the catalog; the Organization's own row moves to `deleted` only after a full pass removes nothing. |

## Failure modes

| Failure | What happens |
|---|---|
| A module forgets a filter in its SQL. | The policy still filters reads and refuses writes with another `org_id`; the wall suite would also report it. |
| A migration forgets `kernel.wall(...)`. | The migration check and the wall suite (`not-walled`) fail the change. |
| Code rebinds the transaction to another Organization. | The check before commit fails; the transaction rolls back with `ErrWrongOrganization`. |
| A connection returns to the pool with a binding. | The next transaction's first statement sees it; the connection is closed (`ErrStaleBinding`). |
| A writer races a suspension or deletion. | The writer holds the shared lock; the state change waits for it. After the change, every writer sees the new state and is refused. At repeatable read and serializable the writer takes `FOR SHARE` on the Organization's row, so a stale snapshot ends with a serialization failure. |
| `InOrg` is called inside `InOrg`. | `ErrNested`. Calls that use a context from outside the function are not seen; rule `door-context` bans that, and a pool wait ends with `data.ErrPoolExhausted` after `AcquireTimeout`. |
| The sweep is interrupted. | It can be called again from any process; it resumes from the rows that remain. |
| An Organization lives in another cell. | `ErrNotHere`, carrying the home cell's name. |

## Security considerations

- **Row-level security applies to the owner too.** `FORCE ROW LEVEL SECURITY` is set, and the policy is `TO PUBLIC`.
- **Binding is transaction-local.** The setting is written with `is_local = true`; it cannot leak to the next user of the connection, and a stale one is detected.
- **Global work sees no Organization data.** `Global` runs unbound, so the database shows it no walled rows. It reaches `kernel.organizations` and the catalog. Its use is limited by rule `global-work`, and each use writes an event to `kernel.audit_outbox` in the same transaction.
- **Global code is a short, pinned list.** The rules name the tenancy part, the jobs part and the server's wiring, plus test helpers.
- **Error classification does not read text.** `data.Violation` distinguishes a policy refusal from a missing right by the server routine name, and a test fails if a PostgreSQL version changes it.
- **Slugs are public addresses.** They have a grammar, a reserved-word table, and are never reassigned: a `deleted` row stays.

## Scale characteristics

The tests that assert scale are integration tests against PostgreSQL in `kernel/tenancy/internal/core/plan_test.go`. They are about the shape of the query plan, not elapsed time.

| Measure | Value asserted | Test |
|---|---|---|
| Organizations seeded | 200,000, one in twenty suspended | `TestEveryListQueryUsesAnIndexAtTwoHundredThousandOrganizations` |
| Sequential scans in a list or find query | none | same |
| Rows a list or find query reads and discards | at most 10 times the rows it returns plus 100, at any depth of the cursor | same |
| The same, when nineteen in twenty Organizations are deleted | same bounds | `TestEveryListQueryStillUsesAnIndexWhenMostOrganizationsAreDeleted` |

Listing is a keyset walk, so a deep page costs no more than the first. No latency or throughput figure is asserted.

## Decisions

**Row-level security in the database, not filters in code.**
Considered: a mandatory filter in a query builder; a schema per Organization; a database per Organization. A code filter is only as reliable as every author; schema or database per Organization multiplies migrations and connections with the number of Organizations. A single policy per table, generated by one function and compared by a gate, scales with the number of tables, not Organizations.

**One transaction-local setting, not a role per Organization.**
Considered: `SET ROLE` per Organization. Roles are global objects that would need creating and cleaning up per Organization, and switching roles inside a pooled connection is itself a privilege. A setting needs no privilege and disappears at commit.

**A single door, not a context value.**
Considered: reading the Organization from the context in the data layer. Whoever wrote the context would choose the Organization. The door takes a `Scope` as a parameter and the context carries the id only for logs.

**A separate administration package, not a flag.**
Considered: a role check inside shared functions. A package boundary enforced by an architecture rule is mechanical and visible in review.

**State change plus sweep, not `ON DELETE CASCADE`.**
No walled table has a foreign key to `kernel.organizations`. A cascade deletes in one transaction under locks with no way to stop or resume it; the sweep works in batches, each in its own transaction.

**Advisory locks for the state, not a lock on the row for readers.**
Writers take a shared advisory lock; readers take none, so reads are not blocked by a state change. Only writers need to be held still.

**Open items.** Limits are stored and readable, but no component enforces them. A narrower scope (a project inside an Organization) is allowed for by the shape of `Scope` and is not built.
