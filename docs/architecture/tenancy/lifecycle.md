---
title: "Organization lifecycle: architecture"
level: architecture
status: exists
question: "How does an Organization change state and get deleted?"
---

# Organization lifecycle: architecture

**Question.** How does an Organization change state and get deleted?

**Up:** [The wall](wall.md)  
**Down:** [Sweep](../../internals/tenancy/sweep.md)

## Problem and scope

An Organization has a state, and the state decides what the [door](wall.md#what-admit-decides) serves. This page covers the four states and who may step between them, how a step is ordered against running writers, creation with idempotency keys, the deletion sweep, stored limits and the installation's trail of global work (`kernel.cell_entries`).

Out of scope: who may ask for a step. The request path that will carry that decision is not built; on `main` the caller is the code that holds `admin.Cell`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| LIFE-1 | An Organization moves only along `active` to `suspended` or `deleting`, `suspended` to `active` or `deleting`, and `deleting` to `deleted`; the database refuses every other step whoever writes it | Database: CHECK `organizations_transition_check`, trigger `organizations_guard`; code `CanStep` agrees | `TestTheDatabaseRefusesEveryIllegalStepWhoeverWritesIt`, `TestTheTableAllowsOnlyTheStepsOnTheLineOfStates`, `TestTheLifecycleWalksTheLineAndRefusesTheRest` |
| LIFE-2 | A new row is `active` with no previous state | Trigger (`organizations_new_active`) | `TestANewOrganizationIsActiveWithNoPreviousStateWhoeverWritesIt` |
| LIFE-3 | The trigger records the state a row left, and a hand-written `previous_state` is replaced | Trigger (`organizations_step`) | `TestAStepRemembersTheStateItLeft`, `TestAHandWrittenPreviousStateIsReplacedByTheRealOne` |
| LIFE-4 | An Organization is never removed, and its `id`, `slug`, `home_cell` and `created_at` never change; a deleted Organization keeps its slug and cannot be revived | Trigger (`organizations_never_removed`, `organizations_immutable`) | `TestAnOrganizationKeepsItsAddressAndIsNeverRemovedWhoeverWrites`, `TestADeletedOrganizationKeepsItsSlugAndCannotBeRevived` |
| LIFE-5 | When `BeginDeletion` returns, no write for that Organization is running or can commit, at three isolation levels; for `Suspend` the tests cover `read committed` only | Locks: exclusive advisory lock of the step against the shared lock of `bind_for_write` | `TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel` (deletion), `TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot` (suspension), `TestAStreamOfWritersNeverKeepTheDeletionWaiting` (a steady stream of writers cannot keep a deletion waiting) |
| LIFE-6 | A sweep removes only the rows of the bound Organization and only while it is `deleting`, and its own row moves to `deleted` last | `kernel.sweep_batch`; code (`Sweep`) | `TestTheSweepStatementDeletesOnlyTheBoundOrganizationsRows`, `TestTheSweepStatementRefusesAnOrganizationThatIsNotBeingDeleted`, `TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast` |
| LIFE-7 | `Tables` reads the catalog at each `Sweep` call; a table needs no registration | Code (`Tables`) | `TestTheSweepFindsTheTablesFromTheCatalogue`, `TestTablesListsEveryTableWithWhatTheSweepNeedsToKnow` |
| LIFE-8 | A slug follows one grammar in code and in the table, and the words reserved for product addresses are refused for a new Organization only | Database: `organizations_slug_check`, trigger constraint `organizations_slug_reserved`; code `ValidateSlug` | `TestTheCodeAndTheTableAgreeOnTheGrammarOfASlug`, `TestEveryReservedWordIsRefusedByTheTableOnceTheCellHasSeededIt`, `TestAReservedWordCanBeAddedLaterAndBlocksOnlyNewOrganizations` |
| LIFE-9 | A create repeated with the same key by the same principal returns the first Organization; another principal never gets it | Database: `UNIQUE (principal_ref, idem_key)` | `TestACreateThatIsRetriedReturnsTheSameOrganization`, `TestAnotherPrincipalReplayingAKeyNeverGetsTheFirstOrganization` |
| LIFE-10 | Global work and its entry in the installation's trail commit together or not at all | Code (`global`), one transaction | `TestTheEventOfGlobalWorkCommitsWithTheWorkAndOnlyWithIt` |
| LIFE-11 | A participant that refuses stops the start of a deletion, and the Organization keeps its state, its rows and its writers | Code (`BeginDeletion`, `Participant.Refuse` under the exclusive lock, before the step commits) | `TestAParticipantRefusesTheDeletionAndNothingChanges`, `TestASuspendedOrganizationIsAskedTheSame`, `TestAParticipantThatPanicsLeavesTheOrganizationAsItWas` |
| LIFE-12 | A sweep deletes no row while a participant has not erased what it keeps, and asks the participants in the order of the configuration | Code (`Sweep`, `Participant.Erase`) | `TestTheSweepDeletesNoRowUntilEveryParticipantHasErased`, `TestAParticipantThatFailsStopsTheSweepWithItsRowsInPlace` |
| LIFE-13 | The door a participant erases through opens only on an Organization that is being deleted, and a zero `Erasure` opens on nothing | Code (`Erasure.InOrg`, sweep mode) | `TestTheErasureDoorServesOnlyTheOrganizationBeingDeleted`, `TestAZeroErasureOpensNoDoor` |
| LIFE-14 | Only an error made by `Refused` is a refusal; any other error from `Refuse` stops the start of the deletion as a failure that names the participant | Code (`refusal`) | `TestOnlyARealRefusalRefusesTheDeletion` |
| LIFE-15 | What `Refuse` reads runs on the write login, read-only, even when the cell has a read login, and sees every write committed before the lock | Code (`poolFor`, the context marker of `refusal`); locks of LIFE-5 | `TestRefuseReadsOnTheWriteLoginEvenWhenTheCellHasAReadLogin`, `TestAConcurrentWriterCommitsBeforeRefuseLooks` |
| LIFE-16 | Starts of deletions side by side in one process do not exhaust the pool: one at a time asks its participants | Code (`Cell.starting`, a semaphore of one) | `TestConcurrentStartsOfDeletionDoNotExhaustThePool` |
| LIFE-17 | The participants are cut short at two thirds of the pool's idle-in-transaction timeout, before the database ends the transaction that holds the lock | Code (`refusal`, `data.Pool.IdleInTxTimeout`) | `TestAParticipantThatTakesTooLongIsCutShortBeforeTheDatabaseEndsTheStep` |
| LIFE-18 | The names of the participants are written with the step to deleting and never change; a sweep by a server that lacks one deletes no row | Database: CHECK `organizations_erasers_check`, trigger constraint `organizations_erasers_fixed`; code (`Sweep`, `ErrParticipantMissing`) | `TestTheParticipantsOfADeletionAreWrittenOnlyWithTheStepToDeletingWhoeverWrites`, `TestAServerThatLacksARecordedParticipantDeletesNoRow`, `TestAnOrganizationThatBeganDeletingWithNoParticipantsSweepsAsBefore` |
| LIFE-19 | A row a participant adds when it is asked to erase is removed by the same sweep call: the participants are asked once, before the passes, and the last pass removes nothing | Code (`Sweep`) | `TestAParticipantThatAddsARowOnEveryEraseLeavesNoneBehindTheSweep` |
| LIFE-20 | Every `Finisher` is told, in order, once the Organization is deleted, and again by every later sweep of it; a failure comes back with `Done` true | Code (`Sweep`, `finished`) | `TestFinishersAreToldOnceTheOrganizationIsDeletedAndAgainUntilTheyAgree` |
| LIFE-21 | A participant that is a `First` (one that must erase before every other), or is named `FirstName` (a wrapper hides the marker but keeps the name every server records), is refused anywhere but first in the list, and two of them are refused: the cell is not made | Code (`New`, `checkParticipants`, `ErrBadParticipant`) | `TestNewRefusesAParticipantThatMustBeFirstAnywhereElse` |
| LIFE-22 | A deleted Organization holds no row in any table, its ledger included; the installation's trail keeps the entry that ends the deletion. The keys go first (LIFE-21) and the ledger last, and erasing the ledger needs no key | Code (`Sweep` deletes the ledger last on the erase login, `Config.ErasePool`); database: only the erase login may delete from the ledger, only the rows of the Organization it is bound to, and only while that Organization is being deleted | `TestADeletedOrganizationHoldsNoRow` |
| LIFE-23 | A deletion is never finished with rows left behind: a cell with no erase pool stops at ledger rows, and a table of Organizations the application cannot delete from that is not on the pinned list of the tables that only grow stops the deletion before it begins | Code (`sweptTables`, `ledgerEraser`; `ErrNoErasePool`, `ErrCannotSweep`) | `TestASweepWithNoEraseLoginLeavesTheDeletionUnfinished`, `TestATableTheSweepCannotEmptyStopsTheSweep`, `TestADeletedOrganizationLeavesNoRowInAnyTable` |
| LIFE-24 | Repeated bookkeeping leaves no entry in the trail: heartbeats, turns of the round, schedule firing, singleton holds, the listing of the Organizations being deleted, the read of the catalog and the clearing of expired keys | Code (`Housekeep`, `Deleting`, `Tables`); rule `global-work` keeps `Housekeep` to the same packages as `Global` | `TestTheServersBookkeepingLeavesNoEntryInTheTrail`, `TestTablesListsEveryTableWithWhatTheSweepNeedsToKnow` |
| LIFE-25 | Nothing but bookkeeping passes through `Housekeep`: a change to an Organization, its limits or the reserved words is refused in a transaction marked as housekeeping | Database (`Housekeep` sets the transaction-local `launchway.housekeep`; the trigger `kernel.refuse_unrecorded` on `kernel.organizations`, `kernel.organization_limits` and `kernel.reserved_slugs` refuses with 42501 under it) | `TestHousekeepRefusesEveryChangeThatMustBeRecorded` |
| LIFE-26 | An entry of the trail names who asked for the work: an operator by its id, or the system when no one did or a job did; when the context carries a call, its operation and request id are in the entry's facts. Global work asked for by any other kind of actor is refused and leaves no entry | Code (`cellEntryFor` reads the caller the records part put in the context); rule `cell-caller` keeps `tenancy.WithCellCaller` to `kernel/records/entry` | `TestTheTrailNamesTheCallerOfGlobalWork`, `TestOnlyTheSystemOrAnOperatorWorksOnTheInstallation`, `TestTheGlobalWorkOfAJobIsRecordedInTheJobsName` |
| LIFE-27 | A deletion deletes rows that refer before the rows they refer to; a schema no order can empty (a circle of keys no transaction gets through, a table it may not or cannot delete from) is refused before the deletion begins, and before a sweep destroys anything | Code (`sweepOrder`, `sweptTables` before `erased` and before the step to `deleting`); keys read from the catalog | `TestTheSweepEmptiesTablesInTheOrderOfTheirKeys`, `TestADeletionThatCannotFinishDestroysNothing`, `TestACircleWithARestrictingKeyIsRefused` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `Cell` | `kernel/tenancy/internal/core/cell.go` | `Create`, `GetByID`, `GetBySlug`, `List`, `Suspend`, `Resume`, `BeginDeletion`, `Sweep`, `SetLimit`, `Pending`, `Trim` |
| `organizations_guard` | `0002_organizations.sql` | Row trigger that makes LIFE-1 to LIFE-4 and LIFE-8 hold whoever writes |
| `kernel.bind_for_write`, `kernel.sweep_batch` | `0004_sweep_batch.sql`, `0043_contract_bind_for_write_lock.sql`, `0117_contract_sweep_batch_unreferenced.sql` | The ordering lock, and the batch delete |
| `Limit` | `internal/core/limits.go` | Reads one limit inside `InOrg` |

## Mechanism

### States

```mermaid
%% alt: Organization states: active moves to suspended or deleting; suspended returns to active or moves to deleting; deleting ends at deleted.
stateDiagram-v2
  [*] --> active: Create
  active --> suspended: Suspend
  suspended --> active: Resume
  active --> deleting: BeginDeletion
  suspended --> deleting: BeginDeletion
  deleting --> deleted: Sweep, finishDeletion
  deleted --> [*]
```

*Figure: `deleted` is final, and nothing moves out of `deleting` except to `deleted`.*

| State | Reads | Writes | Who may leave it |
|---|---|---|---|
| `active` | Served | Served | `Suspend`, `BeginDeletion` |
| `suspended` | Served | `ErrSuspended`, except `SetLimit` | `Resume`, `BeginDeletion` |
| `deleting` | `ErrGone`, except the sweep | `ErrGone`, except the sweep | `Sweep` |
| `deleted` | `ErrGone` | `ErrGone` | Nobody |

`Suspend` of a suspended Organization and `Resume` of an active one return it unchanged, with no error.

### A step against running writers

```mermaid
%% alt: A writer holds a shared lock on the Organization until it commits; a state step waits for the exclusive lock, then updates the state; a writer that begins afterward reads the new state and is refused.
sequenceDiagram
  participant W as writer (InOrg)
  participant DB as PostgreSQL
  participant S as Suspend or BeginDeletion
  W->>DB: bind_for_write: shared lock, read state active
  S->>DB: LockOrganizationForChange: exclusive lock
  Note over S,DB: waits for the writer
  W->>DB: writes, COMMIT, lock released
  DB-->>S: lock granted
  S->>DB: UPDATE state (guard trigger sets previous_state)
  S->>DB: COMMIT
  W->>DB: next writer: bind_for_write reads the new state
  DB-->>W: ErrSuspended or ErrGone
```

*Figure: the lock orders a step after every write that began before it, so no write commits after the step returns (tested at read committed, repeatable read and serializable for deletion; read committed for suspension).*

1. `stepWith` runs as global work with the reason of the step.
2. `LockOrganizationForChange` takes `pg_advisory_xact_lock` on the key `'launchway.organization:' || id`. The writers hold the shared form of the same lock, so the step waits for them.
3. `TransitionOrganization` updates the state; the trigger sets `previous_state`. The step to `deleting` also writes `erasers`, the names of the cell's participants in order; the trigger refuses them with any other change and any change to them afterwards (`organizations_erasers_fixed`).
4. Before anything, `BeginDeletion` reads the tables and their keys from the catalog as the sweep will (step 3 of the sweep), and refuses, changing nothing, a schema the sweep could not empty. `BeginDeletion` then asks each participant of the cell, in order, whether the Organization may go (`Participant.Refuse`). The step is made and not committed, and the lock is held, so a participant reads, through the door and read-only, an Organization no writer can change. Those reads run on the write pool even when the cell has a read pool, so a read login on a copy that lags cannot hide a row. A refusal (an error made by `Refused`) rolls the step back: the call returns `ErrDeletionRefused` with the participant's reason. Any other error rolls it back too and is returned named, not as a refusal. The participants share one deadline, two thirds of the pool's idle-in-transaction timeout; one that answers later gets an error that says it took too long, wrapping `context.DeadlineExceeded`. A panic in a participant rolls the step back and goes on. An Organization already `deleting` is not asked again. In one process one start of a deletion at a time asks its participants; another waits for it, or for its own context.
5. `BeginDeletion` also deletes the Organization's create keys in that transaction.
6. At `RepeatableRead` and `Serializable`, a writer's snapshot may predate the step. The writer takes the shared lock first, as at every level, so a step waits only for the writers already running, then reads the Organization row with `FOR SHARE`; a row the step changed since the snapshot makes the writer fail with a serialization failure (`ErrConflict`, or a rerun when `RerunUpTo` is set).

### Create

`Create` validates the slug and the key (the display name is not the tenancy part's: see [Encryption at rest](../crypt/index.md)), then seeds the reserved words once (`ensureReserved`). Inside one global transaction it looks up the key, inserts the Organization with `home_cell` set to this cell, and inserts the key with an expiry of `CreateKeyTTL`. Two creates with one key can race between the look and the insert: the loser's insert violates the unique key, and the look is repeated once. A key in use that still finds nothing gives `ErrConflict`.

A taken slug gives `ErrConflict`; a reserved slug gives `ErrReservedSlug`. `ClearExpiredCreateKeys(batch)` deletes expired keys in batches, through `Housekeep`, so it records nothing.

### Sweep

`Sweep(id, opts)` deletes an Organization's rows in batches, each in its own `InOrg` transaction in sweep mode.

1. A `deleted` Organization returns `Done` at once, after telling each `Finisher` again; any state other than `deleting` returns `ErrInvalidState`.
2. When `erasers` names a participant this cell does not have, the call deletes nothing, asks nobody and returns `ErrParticipantMissing` with the missing names. A participant the cell has and `erasers` does not name is asked like the others: a part added later can only erase more.
3. It reads the walled tables from the catalog. A table with `org_id` and no `id` returns `ErrNoIDColumn`. The tables the pinned list `data.AppendOnly` marks erased (the ledger) are set aside for step 7; any other table the application login cannot delete from returns `ErrCannotSweep` before a row is deleted. The order of the tables (step 5) is worked out here too, so every one of these refusals comes before anything is destroyed: neither a participant has erased nor a row is gone.
4. It asks each participant of the cell, in order, to erase what it keeps (`Participant.Erase`). While one has more to do, the call ends there with no row deleted and names it in `SweepResult.Waiting`. A participant that fails ends the call with its error.
5. It orders the tables by the foreign keys in the catalog, the rows that refer before the rows they refer to, and for each runs `kernel.sweep_batch` until a batch returns fewer than `BatchSize` rows. A table that refers to itself first loses, a batch at a time, the rows no other row of it refers to (`0117_contract_sweep_batch_unreferenced.sql`); rows that refer to each other in a circle are left, and go in one statement. Before anything is destroyed, a key that could reach beyond the Organization (from a table without `org_id` into one with it, or between two such tables without pairing `org_id`) is `ErrCannotSweep`, a second lock beside the migration check. Tables whose keys form a circle go in one transaction, which takes keys declared `DEFERRABLE INITIALLY DEFERRED` and not `ON DELETE RESTRICT` (PostgreSQL never puts that check off); a circle with any other key returns `ErrCannotSweep` before anything is destroyed.
6. It passes over those tables again until a whole pass removes nothing. The participants are not asked again in between, so a row one added in step 4 was removed by a pass.
7. It deletes the ledger the same way, last, on the erase pool (`Config.ErasePool`), bound to the Organization. A cell with no erase pool asks whether the ledger holds rows of the Organization and, when it does, returns `ErrNoErasePool`. Then it moves the Organization to `deleted`, which writes the entry that ends the deletion in the installation's trail.
8. It calls `Finished` on each participant that is a `Finisher`, in order. A failure is returned with `Done` true.

Calls for one Organization may run at the same time, from any server: a call that fails because another has ended the deletion under it reads the state again and returns `Done` (`TestASweepOvertakenByAnotherSaysDone`).

Each batch commits by itself, so a call that fails half way leaves what it removed removed, and the next one goes on from what is left. The scheduled job (`tenancy.sweep`) logs a run that failed with the Organization that is stuck and the reason, goes on to the other Organizations, and tries the stuck one again in the next period. A new table of a module is covered with nothing to register, and `TestADeletedOrganizationLeavesNoRowInAnyTable` fills every table of the server from the catalog and holds the deletion to leaving none.

### Participants

A participant (`tenancy.Participant`) is a part that keeps something of an Organization that is not a row: bytes in a store, a key. A cell is made with its participants (`Config.Participants`), and the order of that list is the order of erasure, so what must be destroyed first is listed first.

| Method | When | What it may do |
|---|---|---|
| `Refuse(ctx, scope)` | Inside `BeginDeletion`, under the Organization's lock | Read through the door, read-only, on the write login. `Refused(reason)` refuses the deletion; any other error is a failure to answer. Its context ends at two thirds of the pool's idle-in-transaction timeout. |
| `Erase(ctx, erasure)` | At the start of every `Sweep` call | A bounded amount of work per call, through `erasure.InOrg`, the door that opens only on an Organization being deleted. It returns whether nothing is left, and is called again after it has said so. It must add no row. |
| `Finished(ctx, id)` | After the Organization's row moved to `deleted`, on every `Sweep` call of it, for a participant that is also a `Finisher` | Remove what can go only once the Organization is gone. It must be idempotent. |

The rows are what a participant reads to know what it keeps, so they go last. Tenancy cannot know which participants a server should have: the list is made where the program is wired, and the start of a deletion records it in `erasers`, so a server wired without one cannot sweep.

A participant follows these rules:

- `Erase` may run at the same time as itself on another server, and after it has said it is done. Erasing what is already erased, or what another call is erasing, is not an error.
- The order of the list is the order of erasure, so a participant must not need what an earlier one destroys. Keys go first: a part that needs keys to find what to erase must not rely on them, and erases by what the rows and its store's prefix for the Organization say.
- A participant that must erase before every other implements `tenancy.First` (the key service's does, under the name `tenancy.FirstName`, which is held to the first place too, so a wrapper keeps the place). `New` refuses a list where it is not first, or where two are, with `ErrBadParticipant`, so a server wired in the wrong order does not start.
- A part erases by its store's prefix for the Organization as well as by the rows that name what it keeps, so bytes written before their row committed, or whose row never did, do not survive.
- A part is given its cell as `tenancy.Participants` and asks `Participates` for its own name when it is made: a program that forgot to list it does not start (the blob part does, BLOB-21). The tenancy part does not know which parts there are, so this is each part's check (`TestACellSaysWhichParticipantsItLists`).

`MaxBatches` ends a call early so a job can give the worker back; calling `Sweep` again resumes. The details are on [Sweep](../../internals/tenancy/sweep.md).

## Data model

```mermaid
%% alt: Four global tables hold Organization lifecycle data and one walled table, organization_limits, holds stored limits; no foreign key joins them.
erDiagram
  ORGANIZATIONS {
    uuid id PK
    text slug UK
    text state
    text previous_state
    text home_cell
  }
  RESERVED_SLUGS {
    uuid id PK
    text word UK
  }
  ORGANIZATION_CREATE_KEYS {
    uuid id PK
    uuid principal_ref
    text idem_key
    uuid organization_id
    timestamptz expires_at
  }
  CELL_ENTRIES {
    uuid id PK
    timestamptz txn_at PK
    text cell
    text topic
    uuid subject_org_id
  }
  ORGANIZATION_LIMITS {
    uuid org_id PK
    uuid id PK
    text limit_key
    bigint amount
  }
```

*Figure: only `organization_limits` is walled (column `org_id`); the migrations declare no foreign key between any of the five tables.*

The columns, constraints and indexes are in [Schema](../../reference/schema.md).

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| A step not on the line | Refused by the code, and by the database if code is bypassed | `ErrInvalidState` | `TestTheLifecycleWalksTheLineAndRefusesTheRest`, `TestTheDatabaseRefusesEveryIllegalStepWhoeverWritesIt` |
| Create with a bad slug or key | Refused before any write | `ErrInvalidSlug`, `ErrInvalidKey` | `TestCreateRefusesBadInputWithTypedErrors` |
| Slug taken | Refused | `ErrConflict` | `TestASlugTakenIsAConflict` |
| Sweep of an Organization that is not deleting | Nothing deleted | `ErrInvalidState` | `TestTheSweepDeletesAnOrganizationInBatchesAndItsRowLast` (asserts it), `TestTheSweepStatementRefusesAnOrganizationThatIsNotBeingDeleted` (the SQL function) |
| A step on an Organization of another cell | Refused with the home cell | `ErrNotHere` | `TestAnOrganizationOfAnotherCellIsNotServedHere` |
| Limit set for a deleting Organization | Refused | `ErrGone` | `TestSettingALimitWorksOnASuspendedOrganizationAndNotOnOneBeingDeleted` |
| A limit key outside the three, or a negative amount | Refused | `ErrInvalidLimit` | `TestALimitThatIsNotOneOrIsNegativeIsRefused` |
| Global work with no reason or no cell | Refused | `ErrNoReason`, `ErrNoCell` | `TestGlobalWorkNeedsAReasonAndACell` |
| Global work in a month the trail has no partition for | Refused, nothing changes | `ErrTrailHasNoMonth` | `TestATrailWithNoMonthIsTheServersFaultNotBadInput` |
| Sweep with ledger rows and no erase pool | No deletion is finished | `ErrNoErasePool` | `TestASweepWithNoEraseLoginLeavesTheDeletionUnfinished` |
| Deletion with a table of Organizations the application cannot delete from | Refused before it begins; one already begun destroys nothing | `ErrCannotSweep` | `TestATableTheSweepCannotEmptyStopsTheSweep` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Slug length | 3 to 40 characters | `organizations_slug_check`, `ValidateSlug` |
| Idempotency key length | 8 to 128 characters | `organization_create_keys_idem_key_check` |
| Key lifetime | 24 h | `CreateKeyTTL` |
| List page size | 100 default, 1000 at most | `DefaultPageSize`, `MaxPageSize` |
| Rows per sweep batch | `data.BulkChunk` (1000) unless `SweepOptions.BatchSize` says otherwise | `Sweep` |
| Default limits | `running_jobs` 20, `storage_bytes` 10 GiB (`10<<30`), `requests_per_minute` 600 | `LimitKey.Default` |

### Stored limits

An Organization's limits are rows of the walled table `kernel.organization_limits`, unique per `(org_id, limit_key)`, with `limit_key` one of `running_jobs`, `storage_bytes` and `requests_per_minute` and `amount` at least 0. `SetLimit` writes one in operate mode, which serves a suspended Organization, and records an audit event in the same transaction. `Limit(ctx, tx, scope, key)` reads one and returns the default when no row exists. Nothing in the tenancy part enforces a limit; the component that spends the resource decides.

### Cell entries

`SetLimit` is not global work: it writes its entry inside its own `InOrg` transaction. Each use of global work inserts one row into `kernel.cell_entries` with the cell, the reason as the kind, the caller (LIFE-26) and, when there is one, the Organization as `subject_org_id`. The caller comes from the context: `entry.WithActor` and `entry.WithCall` also name it for the trail through `tenancy.WithCellCaller`. An operator is `operator` with its id in `operator_ref`; work no one asked for, and a job's, is `system`; the operation and the request id (for a job, its kind and its id) are the facts `operation` and `request`. The trail has no other kinds of actor, so global work asked for by a person, a service or any other actor is refused with `ErrNotOperator`. The ids are UUIDv7, so `Trail(after, n)` returns the entries oldest first. The table is insert only for every login, the owner included, and is partitioned by month on `txn_at`, so there is nothing to trim; the sweep of a deleted Organization leaves its entries, which are the record that it was erased. Bookkeeping that runs over and over goes through `Housekeep`, which records nothing (LIFE-24). Entries are written through a `CellRecorder`, which the [entry ledger](../ledger/index.md) shares with the entries of Organizations. The first migration's `kernel.audit_outbox` is no longer written.

## Trade-offs

**A state with a deleting phase, not a cascade.** Rejected: `ON DELETE CASCADE` from the Organization. A cascade is one transaction with no bound and a lock on every table. Cost: deleting takes several calls, and a failed sweep leaves the Organization in `deleting` until it is called again.

**Trigger and CHECK as well as code.** Rejected: rely on `CanStep`. A statement run by hand, or a later code path, would skip it. Cost: three places state the line, and `TestTheTableAllowsOnlyTheStepsOnTheLineOfStates` keeps them equal.

**The Organization row stays after deletion.** Rejected: remove the row. A removed slug could be taken by another Organization, and an audit event would point nowhere. Cost: the table of Organizations only grows.

## Verification

The tests are in `kernel/tenancy/internal/core` and `kernel/tenancy/admin/admin_test.go` against a real PostgreSQL. `TestEveryListQueryUsesAnIndexAtTwoHundredThousandOrganizations` seeds 200 000 Organizations and fails on a sequential scan or on more discarded rows than ten times those returned plus 100. `BenchmarkDoorBareReadOnly`, `BenchmarkDoorInOrgReadOnly`, `BenchmarkDoorBareReadWrite` and `BenchmarkDoorInOrgReadWrite` report the cost of the door and assert nothing.

## Known limits

- The participants of a deletion read on a connection of the same pool as the writers, so a deletion can wait for a connection while writers are queued for the pool; running them on a reserved connection is not done yet.
- PROJ-7, the archive of a Project, takes the Project's row with `FOR UPDATE` while placements take it with `FOR SHARE`, the pattern the Organization's door had before the shared advisory lock; a steady stream of placements can keep an archive waiting.
- At thousands of concurrent writers at `repeatable read` or `serializable` on one Organization, the multi-transaction row locks of `FOR SHARE` cost more than the advisory lock does, and that cost shows first. The load at which it does is not measured.
- `kernel.cell_entries` is about the installation and keeps its rows about a deleted Organization: ids, times and kinds.
- `Sweep` removes rows by `(org_id, id)`; what a part keeps outside the database goes through its participant. A server wired without a participant its parts need leaves those things behind.
- `Refuse` runs while `BeginDeletion` holds one connection of `Pool` and a participant reads on a second connection of `Pool`: with or without a `ReadPool`, the start of a deletion with participants needs two connections of `Pool`, and one process runs one such start at a time. A cell with no participants needs one.
- The participants are asked once per `Sweep` call, before its passes. `Erase` on another server at the same moment, after this call's last pass, could add a row that the step to `deleted` leaves behind; a participant must add no row.
- The sweep cannot find a table that has `org_id` and no `id` column; it stops with `ErrNoIDColumn` and the migration check requires an `id` for a walled table (rule `walled-id`).
- `deleting` has no way back: `Resume` of a deleting Organization returns `ErrInvalidState`.
- LIFE-21 is checked by what a participant declares, its `First` marker and its name: a participant that must be first but calls itself by another name is not caught. A list with no such participant is accepted; whether a cell needs one (the key participant does) is for the composition of the server to require.
- LIFE-25 guards the tables of Organizations, their limits and the reserved words. The keys (`kernel.org_keys`) and the profiles (`kernel.organization_profiles`) carry no such trigger: they are behind the wall, and a `Housekeep` transaction is bound to no Organization, so writing them there would first need a binding that only the tenancy part's own queries make.
