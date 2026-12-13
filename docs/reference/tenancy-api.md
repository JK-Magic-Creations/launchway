---
title: "Tenancy API"
level: reference
status: exists
question: "Which identifiers do the tenancy packages export?"
---

# Tenancy API

**Question.** Which identifiers do the tenancy packages export?

**Up:** [The wall](../architecture/tenancy/wall.md)

## kernel/tenancy

The package a module imports. Match every error with `errors.Is`.

| Identifier | Kind | Meaning |
|---|---|---|
| `InOrg(ctx, scope, opts, fn)` | func | Runs `fn(ctx, tx)` in a transaction bound to the Scope's Organization |
| `Scope` | type | What a piece of work acts on; has `Organization()` and `IsZero()` |
| `Organization` | type | A verified Organization of one cell; has `ID()`, `Slug()`, `State()`, `CreatedAt()`, `IsZero()`; its display name is kept sealed by the profile part |
| `Tx` | type | The handle `fn` receives: `Exec`, `Query`, `QueryRow` |
| `Options` | type | `ReadOnly bool`, `Isolation Isolation`, `RerunUpTo int`; the zero value is a read-write transaction at `ReadCommitted` that runs once |
| `Isolation` | type | `ReadCommitted`, `RepeatableRead`, `Serializable` |
| `State` | type | `Active`, `Suspended`, `Deleting`, `Deleted`; has `Valid()` |
| `LimitKey` | type | `LimitRunningJobs`, `LimitStorageBytes`, `LimitRequestsPerMinute`; has `Default()` and `Valid()` |
| `LimitKeys()` | func | The three keys |
| `Limit(ctx, tx, scope, key)` | func | The Organization's amount, or the default; errors `ErrInvalidLimit`, `ErrNoScope` |
| `ReadsCommitted(ctx)` | func | Whether the context is the one `InOrg` gave a function whose transaction is at `ReadCommitted`, where each statement sees what was committed before it began |
| `First` | type | A `Participant` that must erase before every other; a cell refuses a list where it is not first |
| `FirstName` | const | `crypt`: the name of the participant that destroys an Organization's keys, held to the first place however it is wrapped |
| `Participants` | type | Interface with `Participates(name string) bool`: what a part that takes part in deletions is given of its cell, to refuse to start when the cell does not list it. `admin.Cell` has it |
| `WithScope(ctx, scope)` | func | A context that carries the Organization id, for logs and audit only |
| `OrganizationIDFromContext(ctx)` | func | The id a context carries, and whether it carries one |
| `IsDuplicate(err)` | func | A unique index or constraint refused the row |
| `IsNoRows(err)` | func | A query that must return one row returned none |
| `IsRefusedValue(err)` | func | A CHECK or NOT NULL refused the row; not a row no partition takes |
| `IsNoPartition(err)` | func | No partition of the table takes the row: the months ahead ran out, the server's fault |
| `IsViolation(err)` | func | The database refused the statement by one of its rules, as against a lost connection or a time-out |
| `AppendOnlyTables()` | func | The names of the tables that only grow, from the data layer's pinned list |
| `IsWallViolation(err)` | func | A row-level policy refused the write |
| `NotHereError` | type | `ErrNotHere` with the `HomeCell` name |

| Error | Returned when |
|---|---|
| `ErrNotFound` | No Organization has the id or slug |
| `ErrConflict` | The change clashes with what exists: slug taken, key in use |
| `ErrInvalidState` | The Organization's state does not allow the change |
| `ErrNoScope` | A zero `Scope` |
| `ErrSuspended` | A write to a suspended Organization |
| `ErrGone` | Any access to a deleting or deleted Organization |
| `ErrNotHere` | The Organization lives in another cell |
| `ErrWrongOrganization` | The transaction was bound to another Organization at the check before commit |
| `ErrInvalidLimit` | A limit key that is not one of the three, or a negative amount |
| `ErrNested` | `InOrg` or global work inside a function `InOrg` is running |

Default limits: `LimitRunningJobs` 20, `LimitStorageBytes` 10 GiB, `LimitRequestsPerMinute` 600.

## kernel/tenancy/admin

The package that can name any Organization. Only the tenancy part and the test helpers import it (rule `tenancy-admin`).

| Identifier | Kind | Meaning |
|---|---|---|
| `New(Config)` | func | Makes a `Cell`; errors `ErrNoPool`, `ErrNoCell`, `ErrNoClock`, `ErrNoErasePool` (an erase pool that is not on the erase login) |
| `Config` | type | `Name`, `Pool`, `ReadPool`, `ErasePool`, `Clock`, `Participants`, `CellRecorder` |
| `Cell` | type | One cell: its name, pools and trail; `Participates(name)` says whether it lists a participant of deletion of that name (a nil cell lists none) |
| `OrgScope(o)` | func | The `Scope` of an Organization |
| `Global(ctx, cell, reason, fn)` | func | Runs `fn` bound to no Organization and records the reason |
| `ReadGlobal(ctx, cell, fn)` | func | Runs `fn` read-only, bound to no Organization, and records nothing |
| `Housekeep(ctx, cell, fn)` | func | Runs `fn` bound to no Organization and records nothing: repeated bookkeeping only. The database refuses, in its transaction, any change to an Organization, its limits or the reserved words |
| `ValidateSlug` | func | Says why a slug is refused |
| `CanStep(from, to)` | func | Whether the line of states allows the step |
| `States()` | func | The four states |
| `CreateKeyTTL` | const | 24 hours |
| `DefaultPageSize`, `MaxPageSize` | const | 100 and 1000 |
| `CreateParams` | type | `Slug`, `Key`, `By` (a uuid, the principal that asks) |
| `ListParams`, `Page` | type | `After`, `State`, `PageSize`; `Items`, `Next` |
| `Principal` | type | Interface with `OrganizationID() uuid.UUID` |
| `Table` | type | `Schema`, `Name`, `HasScope`, `HasID`, `Walled`, `CanDelete` |
| `SweepOptions`, `SweepResult` | type | `BatchSize`, `MaxBatches`; `Removed`, `Batches`, `Done` |
| `TrailEntry` | type | `ID`, `TxnAt`, `At`, `Cell`, `Kind`, `ActorKind`, `OperatorRef`, `SubjectOrg`, `Facts`, `Sum`; read by `Cell.Trail`, `Cell.ReadTrail` and `Cell.TrailEntryByID` |
| `TrailQuery`, `TrailPage`, `TrailMonth`, `TrailPosition`, `InstallationTrail` | type | `Kind`, `Organization`, `Operator` (at most one filters), `Months` (1 to `MaxTrailMonths`, newest first, not overlapping: each `From`, `Until`, `CursorAt`, `CursorID`), `Limit` (1 to `MaxPageSize`); `Entries`, `Next` (a `TrailPosition`, nil on the last page); the interface of the two reads, which `*admin.Cell` implements |
| `TrailKind`, `TrailKinds()` | type, func | The kinds the tenancy part writes to the trail, each with a sentence that explains it |
| `MaxTrailMonths` | const | 14: the most months one read walks, one statement each |
| `CellEntry`, `CellRecorder` | type | One entry of the trail and the interface that writes it: `RecordCell(ctx, tx, CellEntry)` |

### Cell methods

| Method | Reason recorded | Errors |
|---|---|---|
| `Name()` | | |
| `Create(ctx, CreateParams)` | `organization.create` | `ErrInvalidSlug`, `ErrReservedSlug`, `ErrInvalidKey`, `ErrConflict` |
| `GetByID`, `GetBySlug`, `ForPrincipal` | | `ErrNotFound`, `ErrNotHere` |
| `List(ctx, ListParams)` | `organization.list` | |
| `Deleting(ctx, after)` | None: the sweep's listing of the Organizations being deleted | |
| `Suspend`, `Resume` | `organization.suspend`, `organization.resume` | `ErrInvalidState`, `ErrNotFound`, `ErrNotHere` |
| `BeginDeletion` | `organization.begin_deletion` | `ErrDeletionRefused`, `ErrInvalidState`, `ErrNotFound`, `ErrNotHere` |
| `Sweep(ctx, id, SweepOptions)` | `organization.end_deletion` at the end | `ErrInvalidState`, `ErrNoIDColumn`, `ErrCannotSweep`, `ErrNoErasePool`, `ErrNotFound`, `ErrNotHere`, `ErrParticipantMissing` |
| `SetLimit(ctx, org, key, amount)` | None: runs inside `InOrg` in operate mode and writes the event `organization.set_limit` itself | `ErrInvalidLimit`, `ErrGone`, `ErrNotFound` |
| `ReserveSlug(ctx, word, reason)` | `organization.reserve_slugs` | `ErrInvalidSlug` |
| `ClearExpiredCreateKeys(ctx, batch)` | None: bookkeeping (`Housekeep`) | |
| `Tables(ctx)` | None: a read of the catalog on the write login | |
| `Trail(ctx, after, n)` | None: a read of `kernel.cell_entries` | |
| `ReadTrail(ctx, TrailQuery)`, `TrailEntryByID(ctx, id, months)` | `trail.read`, in the operator's name, in the transaction of the read | `ErrNotOperator` for any caller that is not an operator, `ErrInvalidTrailQuery`, `ErrNotFound` |

### Global work reasons

Every use of global work records one of these reasons as the kind of an entry of `kernel.cell_entries`: `organization.create`, `organization.list`, `organization.suspend`, `organization.resume`, `organization.begin_deletion`, `organization.end_deletion`, `organization.reserve_slugs` and `trail.read`; the jobs part adds `jobs.register_schedules`. `organization.set_limit` is also an event reason, but `SetLimit` writes it inside `InOrg`, not through global work. The wall suite adds `wall.unbound_look` in its own test database.

| Error | Returned when |
|---|---|
| `ErrNoPool`, `ErrNoCell`, `ErrNoClock` | `New` lacks a part |
| `ErrNoIDColumn` | A table with `org_id` has no `id` |
| `ErrParticipantMissing` | `Sweep` of an Organization whose deletion recorded a participant this cell lacks |
| `ErrCannotSweep` | `Sweep` found a table of Organizations the application cannot delete from that the pinned list does not say the sweep erases |
| `ErrNoErasePool` | `Sweep` found ledger rows of the Organization and the cell has no pool on the erase login, or `New` was given a pool for it that is not on the erase login |
| `ErrTrailHasNoMonth` | Global work in a month no partition of the installation's trail takes |
| `ErrInvalidSlug`, `ErrReservedSlug`, `ErrInvalidKey` | Create input refused |
| `ErrNoReason` | Global work with an empty reason |
