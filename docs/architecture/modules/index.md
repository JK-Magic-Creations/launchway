---
title: "Modules"
level: architecture
status: in-development
branch: module1
question: "How does the kernel load a module, start it, and hold every change it makes to the rules?"
---

# Modules

**Question.** How does the kernel load a module, start it, and hold every change it makes to the rules?

**Up:** [Modules](../../concepts/modules.md)  
**Down:** [The unit of work](../../internals/modules/unit-of-work.md) · [Module API](../../reference/module-api.md)

## Problem and scope

A module adds tables, operations, kinds of entry, kinds of job and kinds of stored object to the kernel, and its handlers change an Organization's data. The kernel must check what a module adds before anything runs, bind exactly what it declared, and refuse a change that leaves no entry in the ledger. The scope is `kernel/module` (the manifest, `Load`, the start and the kit), `kernel/work` (the unit of work and its end check), the retrofit of the API part's door, the stream door and the jobs server to begin and end units, and the rules that keep the raw door of an Organization, the making of units and the keeping of a unit out of modules. Callers are `cmd/server`, which loads and starts the modules, and the kernel paths that run a module's handlers. Turning a module on or off, settings storage, the server applying a module's migrations, permissions, items, links, subscriptions and web packages are out of scope and listed in [Known limits](#known-limits).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| MOD-1 | A manifest the kernel cannot hold the module to is refused before anything runs: a bad or reserved name, no explanation, a name twice, a need that is not loaded or that makes a cycle, a kind of entry, job or object of another module or declared twice, a gap or a stray file in the migrations, objects or tables with no part in deletion, a setting with no class, bookkeeping outside the module's own schema, a health check twice, and a contract that collides with the core's or another module's. | `module.Load` (`ErrManifest`) | `TestLoadRefusesAManifestItCannotHoldTheModuleTo` |
| MOD-2 | The modules start in one order on every server, each after what it needs and otherwise by name, whatever the order of the list; their parts in deletion run in the reverse order. | `module.Load` (a sorted topological order), `Set.Participants` | `TestTheOrderOfStartIsFixedAndErasureIsItsReverse` |
| MOD-3 | After start, every kind of job and every health check a module declared has its handler, and nothing undeclared has one; a kind bound in the other form, a start that fails or runs past its budget, and a binding after the start stop the server. | `Set.Start`, `Kit` (`ErrStart`) | `TestStartRefusesWhatWasDeclaredAndNotBoundAndTheOtherWayRound` |
| MOD-4 | A module serves only the operations of its own part of the contract. | `api.Registry.For`, `Registry.Adopt`, the owner check of `verify` (`MismatchOwner`) | `TestAModuleCannotServeAnotherModulesOperation`, `TestTheServerDoesNotStartWhenTheContractAndTheHandlersDisagree` |
| MOD-5 | A transaction that wrote a row of a table behind the wall that is not bookkeeping and recorded no entry does not commit, for a request, a stream and a job alike, whatever schema the table is in. | `work.End.Check` (`ErrUnrecorded`), run by `door.Org` and by the jobs server before each commit | `TestAUnitThatChangedARowAndRecordedNothingDoesNotCommit`, `TestAJobThatChangesARowAndRecordsNothingFails`, `TestTheExampleModulesOperationRecordsWhatItChanged`, `TestAUnitIsCheckedOnEveryTableBehindTheWall` |
| MOD-6 | The end check reads what the database wrote, not what the code named. Every statement that writes a row of a table behind the wall marks its transaction with the table: through a query, a cascade, a trigger, a partition's parent or the partition itself, and a truncation. An update that matched a row and changed no value marks it; a statement that matched no row, a read, and a write rolled back to a save point do not. | The four statement triggers `kernel.wall` gives every table behind the wall (`unit_written_insert`, `_update`, `_delete`, `_truncate`), which call `kernel.unit_written` with the name of the table's root | `TestAWriteBehindTheWallMarksItsTransaction`, `TestATruncationMarksItsTransaction`, `TestTheEndCheckSeesCascadesAndPartitions`, `TestTheEndCheckSeesEveryStatementThatWroteARow` |
| MOD-7 | Only an entry the unit's own recorder wrote, in the unit's own transaction, for the unit's own Organization, spares the unit the full check; a second unit cannot be begun in a unit's transaction. | `entry.Tally`, `entry.Tallied`, `work.Begin` | `TestATallyIsMarkedOnlyByItsOwnEntries`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |
| MOD-8 | A table is exempt from the check only when the kernel's own list or a module's manifest declares it bookkeeping, with a reason; a declaration must name a table behind the wall, once; every walled table of the kernel is either checked or on the kernel's list, and the list is exactly `kernel.jobs` and `kernel.idempotency_keys`, each with its reason, in `work.KernelBookkeeping` and nowhere else. | `work.NewChecker` (`ErrBookkeeping`), `work.KernelBookkeeping` | `TestTheCheckerKnowsTheWalledTablesAndRefusesBadBookkeeping`, `TestEveryWalledTableOfTheKernelIsCheckedOrKept`, `TestTheKernelsBookkeepingIsExactlyThese` |
| MOD-9 | After its work returns, or once its context ends, a unit refuses every use, and every statement sent through the transaction it handed out; the zero `Unit` is ended from the start. `End.Close` waits for a statement its handle already let through, so none reaches the transaction after the end check. | `Unit.alive`, the unit's gate, `tenancy.Guarded` (`ErrUnitEnded`) | `TestAUnitCannotBeUsedAfterItsWork`, `TestAGuardedHandleSendsNothingOnceItsCheckFails`, `TestAGuardedHandleSendsInsideItsGate`, `TestCloseWaitsForTheStatementInFlight` |
| MOD-10 | A unit records only the kinds of its own module, and a read-only unit records nothing. | `Unit.Record` (`ErrNotYourKind`, `ErrReadOnly`) | `TestAUnitRecordsOnlyItsOwnKindsAndOnlyWhenItMayWrite` |
| MOD-11 | A module's queries name only the tables of the schema the module owns, each with its schema. | Migration check rule `query-relation` | `TestEachQueryRuleRefusesItsFixturesAndTheControlsPass` (fixtures `another-modules-table`, `a-table-named-without-its-schema`) |
| MOD-12 | The mark lives as long as its transaction, and no code but the kernel's trigger sets it: no query of the application, a module or a kernel part calls `set_config` on it, only the end check reads it, the application login cannot turn a trigger off, drop it or run as a replica, every walled table carries its four triggers, and the server does not start while one lacks them. | Migration check rules `query-call` and `wall-mark`; the logins (the application owns no table); `work.NewChecker` (`ErrNotMarked`) | `TestTheMarkEndsWithItsTransaction`, `TestTheApplicationLoginCannotSilenceTheMark`, `TestTheCheckerRefusesATableBehindTheWallWithoutItsMark`, `TestTheMarkOfAUnitsWritesIsTheOneSettingName`, the fixtures of `query-call` and `wall-mark` |
| MOD-13 | A call that changed something (an entry of the work, or a row of bookkeeping) is ended with exactly one `api.call` entry in its transaction; a read, work that changed nothing, a replay, the server's own work and failed work leave none. | `door.Org` (`EndCall` when `End.Check` found a change) | `TestOrgEndsTheCallInItsTransactionAndOnlyThen` |
| MOD-14 | No module, and not the example module, opens the raw door of an Organization, makes a unit or a job's reference, takes a unit's raw transaction, sets or marks a tally, imports a kernel package off its surface, names a kernel identifier off the closed list of its surface, or holds an Organization's `Scope` in any expression. | Rules `org-door`, `work-mint`, `unit-kernel`, `entry-tally`, `entry-tallied`, `module-surface`, `scope-type`, `ref-scope`; the import rules of the module surface | `TestDataBansRefuseViolationsAndPassCompliantCode`, `TestTheProbeOfAModuleThatOpensTheRawDoorIsRefusedOnEveryLine`, `TestImportRulesRefuseViolations`, `TestTheHomesOfTheDoorsOutOfTheWallArePinned`, `TestAModulesSurfaceIsExactlyThese` |
| MOD-15 | No code outside `kernel/work` and the API part keeps a unit in a struct field, a package variable or a channel, hands one to a goroutine, closes over one in a task started with `spawn`, puts one in a value of type `any` or returns one; a module starts a task only with a function literal; and no module keeps the transaction handle of its unit, or the generated queries made on it, in any of those places but a result. | Rules `unit-keep`, `module-keeps-no-transaction` | `TestDataBansRefuseViolationsAndPassCompliantCode` |
| MOD-16 | `work.Begin` refuses a start with no transaction, scope, module, clock, recorder or checker, and a checker that was not read from the catalogue. | `work.Begin` (`ErrBadStart`) | `TestBeginRefusesAStartWithoutWhatAUnitNeeds` |
| MOD-17 | The example module, which uses every field of the manifest, serves its operation, runs its job and erases a deleted Organization's rows through the kernel paths above. | `internal/testlib/examplemodule` | `TestTheExampleModulesOperationRecordsWhatItChanged`, `TestTheExampleModulesJobRunsInItsUnit`, `TestTheExampleModuleErasesWhatItKeepsOfADeletedOrganization`, `TestTheWallSuitePassesTheExampleModule` |
| MOD-18 | An erasure (a module's part in the deletion of an Organization) is no unit and is not end-checked; it is recorded by its own rule: the deletion it is part of is recorded in the installation's trail, by the step that begins it (`organization.begin_deletion`) and the step that ends it (`organization.end_deletion`), which the tenancy part writes whoever erases. | `Cell.BeginDeletion`, `Cell.Sweep` (`finishDeletion`) | `TestAModulesPartInDeletionIsAskedReadOnlyAndErasesThroughItsOwnDoor` |
| MOD-19 | One entry of any kind of the module's own, written by the unit's own recorder in the unit's transaction, clears the whole unit: the end check then reads nothing, whatever else the transaction wrote. | `entry.Tally`, `work.End.Check` | `TestTheEndOfAUnitPassesWhatWasRecordedBookkeepingAndNothing`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Manifest | `kernel/module/manifest.go` | `Module`, `Manifest` and the types of its fields. |
| Load | `kernel/module/load.go` | `Load` checks every manifest and the set together and fixes the order (`Set`). |
| Start and kit | `kernel/module/kit.go` | `Set.Start` gives each module a `Kit`, under `StartBudget`, and checks what it bound; `Started` hands the server the API modules and the readiness checks. |
| Unit of work | `kernel/work/unit.go`, `begin.go` | `Unit`, `Begin`, `End.Close`, `End.Check`. |
| End check | `kernel/work/check.go`, `queries/work.sql` | `Checker`, read from the catalogue once at start; the statement of the check. |
| The mark of a write | `kernel/data/migrations/0020_unit_written.sql` | `kernel.unit_written` and the triggers `kernel.wall` gives every table behind the wall. |
| Job reference and erasure | `kernel/work/ref.go`, `participant.go` | `Ref` for the long form of a job; `Participant` and `Erasure` for a module's part in deletion. |
| Tally | `kernel/records/entry/tally.go` | Says whether the unit's own recorder wrote an entry in the unit's transaction. |
| Guarded transaction | `kernel/data/guard.go`, `kernel/tenancy/bound.go`, `kernel/work/gate.go` | The handle that refuses statements once the unit has ended, and the gate whose closing waits for a statement in flight. |
| Kernel paths | `kernel/api/internal/door`, `kernel/api/stream.go`, `kernel/jobs/operate/run.go` | Begin a unit around each handler, close it, check it, end the call and commit. |
| Example module | `internal/testlib/examplemodule` | A module that uses every manifest field, with its tests. |

```mermaid
%% alt: The module part imports the API, jobs and blob parts to bind handlers; the kernel paths import the unit of work; the unit imports the entry package and tenancy.
flowchart LR
  MOD["kernel/module"]
  API["kernel/api"]
  DOOR["kernel/api/internal/door"]
  JOBS["kernel/jobs"]
  OP["kernel/jobs/operate"]
  WORK["kernel/work"]
  ENTRY["kernel/records/entry"]
  TEN["kernel/tenancy"]
  MOD -- "binds operations through" --> API
  MOD -- "binds kinds of job through" --> JOBS
  API -- "runs handlers through" --> DOOR
  DOOR -- "begins and checks units" --> WORK
  OP -- "begins and checks units" --> WORK
  JOBS -- "registers handlers with" --> OP
  WORK -- "records and counts entries with" --> ENTRY
  WORK -- "guards the transaction of" --> TEN
```

*Figure: Only the request door and the jobs server begin units, and the module part reaches them only through the API and jobs parts.*

## Mechanism

```mermaid
%% alt: The door opens the transaction, begins the unit, runs the handler, closes and checks the unit, writes the call's entry when something changed, and commits.
sequenceDiagram
  participant D as door.Org
  participant T as tenancy.InOrg
  participant W as work.Begin
  participant H as handler
  participant C as End.Check
  participant R as Recorder
  D->>T: open a transaction bound to the Organization
  T->>W: Start{Scope, Tx, Module, Recorder, Checker}
  W-->>H: the module's context and *Unit
  H->>R: Unit.Record (marks the tally)
  H-->>D: return
  D->>C: End.Close, then End.Check
  C-->>D: changed, or ErrUnrecorded
  D->>R: EndCall when changed
  D->>T: commit, or roll back on any error
```

*Figure: The check runs in the transaction of the work, after the handler has returned and before the commit, so a refused change never commits.*

1. `cmd/server` calls `module.Load` with the modules; it refuses the set or returns it in order (`Set.Names`).
2. The server declares the kinds of entry (`Set.DeclareKinds`), reads the end check from the catalogue through the housekeeping door (`work.NewChecker` with `Set.Bookkeeping`), and gives the cell the modules' parts in deletion (`Set.Participants`).
3. `Set.Start` calls each module's `Start` with a `Kit` and a context that ends after `StartBudget`; the module binds its operations (`Kit.API`), kinds of job (`Kit.Job`, `Kit.JobLong`) and health checks (`Kit.Health`); `Start` then refuses a module that left a declaration unbound.
4. For a request, `door.Org` opens the transaction, `work.Begin` makes the unit (the actor and call come from the context the door set), and the handler receives an `api.OrgCall` that carries the unit. A stream's `StreamCall.Work` does the same for each change. The jobs server does the same for each run (`inUnit`), with the system as the actor by way of the job.
5. When the handler returns, the path calls `End.Close` (the unit and its transaction refuse every further use) and then `End.Check`.
6. `End.Check` returns at once for a read-only unit, and when the unit's recorder wrote an entry (the tally); otherwise it reads, in one statement (`Written`), the mark the triggers left: the names of the tables behind the wall the transaction wrote. A table not declared bookkeeping refuses the unit with an `*UnrecordedError` that names it; a kept one is a change.
7. When something changed and the call was not a replay, the door ends the call with `EndCall`; then the transaction commits. Any error rolls it back.

## Data model

The part owns no table. It reads the catalogue once at start (every table behind the wall, and whether each carries its four triggers) and, at the end of a unit, one transaction-local setting, `launchway.unit_written`: the comma-separated names of the tables behind the wall the transaction wrote, set by `kernel.unit_written` and by nothing else. The kernel's bookkeeping tables, and why each is exempt (the list is `work.KernelBookkeeping`, and a test pins it):

| Table | Why its rows change without an entry |
|---|---|
| `kernel.jobs` | A job's own row: the server's changes of a job's state (a claim, a retry, the delete when a run ends) are the queue's operation, in the run's own unit, not an Organization's change; an enqueue is recorded by the work that asked for it. |
| `kernel.idempotency_keys` | The stored answer of a call is a copy of what the call returned; the call itself is recorded. |

The ledger (`kernel.record_entries`, `kernel.record_private`) and the keys of Organizations (`kernel.org_keys`) are not bookkeeping: an entry written through the unit marks the tally and spares the check, and an entry or a key written any other way in a unit that recorded nothing is refused.

A module's bookkeeping is declared in its manifest, in its own schema, with a reason (for the example module, `example.reads`, a count of reads).

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| A manifest the kernel cannot check | The server does not start | `module.ErrManifest` | `TestLoadRefusesAManifestItCannotHoldTheModuleTo` |
| A module's start fails, overruns or leaves a declaration unbound | The server does not start | `module.ErrStart` | `TestStartRefusesWhatWasDeclaredAndNotBoundAndTheOtherWayRound` |
| A handler changes a row and records nothing | The transaction rolls back; a request fails with a server error, a job's attempt fails | `work.ErrUnrecorded` (`*UnrecordedError`) | `TestAUnitThatChangedARowAndRecordedNothingDoesNotCommit`, `TestAJobThatChangesARowAndRecordsNothingFails` |
| A unit used after its work | The use is refused | `work.ErrUnitEnded` | `TestAUnitCannotBeUsedAfterItsWork` |
| A unit records another module's kind, or records while read-only | Refused | `work.ErrNotYourKind`, `work.ErrReadOnly` | `TestAUnitRecordsOnlyItsOwnKindsAndOnlyWhenItMayWrite` |
| A start without what a unit needs, or a second unit in one transaction | Refused | `work.ErrBadStart` | `TestBeginRefusesAStartWithoutWhatAUnitNeeds`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |
| A declaration of bookkeeping that names no walled table, or one twice | The server does not start | `work.ErrBookkeeping` | `TestTheCheckerKnowsTheWalledTablesAndRefusesBadBookkeeping` |
| A table behind the wall without its four triggers of the mark | The server does not start; the migration check refuses the migration that made it | `work.ErrNotMarked`; rule `wall-mark` | `TestTheCheckerRefusesATableBehindTheWallWithoutItsMark`, the fixtures of `wall-mark` |
| A queue or API server with no end check | Refused at construction | `operate.ErrNoUnits`, `api.ErrConfig` | `TestTheServerRefusesAConfigItCannotServe` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Time a module's start may take | 5 seconds | `module.StartBudget` |
| Statements of an end check | 0 for a read-only unit and when the unit's recorder wrote an entry; 1 otherwise | `work.End.Check` |
| Rows the end check reads | None: it reads the catalogue at start and one setting of the transaction | `kernel/work/queries/work.sql` |
| Cost of the mark to a statement that writes | Budget 20 µs; measured 2.8 to 4.0 µs for a one-row insert or update | [The unit of work](../../internals/modules/unit-of-work.md#complexity-and-scale) |
| Cost of the end check | One round trip: measured the same as a bare statement to within a few microseconds; the budget of 50 µs at the 99th percentile with 32 units at once is below one bare round trip on the measuring machine and is not met there | [The unit of work](../../internals/modules/unit-of-work.md#complexity-and-scale) |

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| How the end check sees writes | A statement trigger on every table behind the wall that sets a transaction-local setting | The server's per-transaction statistics counts; a trigger for each row; a log of statements in the handle | The mark is the transaction's own (nothing carries over from the transaction before on the connection, and it goes with a save point rolled back), covers every schema, cascades, partitions and truncation, and costs the check one read of a setting whatever the number of tables | Every statement that writes a table behind the wall runs one trigger, and its transition table holds the rows it wrote until the statement ends |
| Which statements mark | Those that wrote a row (the transition table holds one), and a truncation | Every statement that names the table | An update that matched nothing changed nothing; refusing it would refuse a module for a no-op | The transition table costs each written row a copy, measured with the bulk insert |
| Who may change without an entry | A closed kernel list and declarations in manifests | A flag a handler returns | A handler's word was the gap the check closes | A new bookkeeping table of the kernel is a reviewed change of `KernelBookkeeping` |
| When `api.call` is written | When the end check found a change | When the handler said it changed something | The kernel decides from the database, not from the handler | A call that changed only bookkeeping, the answer stored under an idempotency key included, is ended with an entry |
| Keeping a unit | Refused statically where the type shows it (a field, a variable, a channel, a goroutine, a task's closure, a value of type `any`), and at run time everywhere | A static proof alone | Go has no lifetimes; an interface with methods, or a function value handed to other code, can hide a unit from any analysis | A unit hidden that way is caught only when it is used |
| What clears a unit | One entry of the module's own, by the unit's recorder, in the unit's transaction | An entry for each table written; an entry that names what changed | The ledger records the operation, not each row: one operation writes many rows of many tables, and the kernel cannot tell from a row which entry describes it | An entry that says less than the work did passes; see [What one entry clears](#what-one-entry-clears) |

## What one entry clears

One entry of any kind of the module's own, written through `Unit.Record` in the unit's transaction, clears the whole unit: the end check then reads nothing, whatever else the transaction wrote, in any table. The kernel holds that some entry describes the work; it cannot hold that the entry describes all of it, because an operation writes many rows of many tables and nothing in a row says which entry it belongs to. So a reviewer of a module checks, for each operation and each job handler:

- that its entry (or entries) name every change the operation makes that someone would ask about later, and say what it was done to (the `Target`);
- that no branch writes and returns before its entry is recorded, or records an entry for a change it then does not make;
- that a kind of entry is not recorded only to clear the unit (an entry that says nothing about the change);
- that the tables the manifest declares bookkeeping really change only as a side effect of other recorded work.

## Verification

The tests of `kernel/work`, `kernel/module`, `kernel/api/internal/door`, `kernel/jobs/operate`, `kernel/data` and `internal/testlib/examplemodule` run against PostgreSQL in the test gate; the tally test and the rule fixtures are unit tests. The rule fixtures (`tools/archtest/bans_work_bite_test.go`, `bans_surface_bite_test.go`, `bans_keep_bite_test.go`, `imports_test.go`, and the migration check's `testdata`) are refused and passed both ways. `BenchmarkTheMarkOfAWrite` measures what the triggers cost a statement that writes, and `BenchmarkTheEndCheck` the end check with 32 units at once; the method and the numbers are on the internals page.

## Known limits

- The server does not apply a module's migrations or store its settings, and a module cannot be turned on or off.
- The manifest has no fields for permissions, items, links, subscriptions to events or web packages.
- The `Kit` has no queue: a module enqueues through `jobs.Queue.EnqueueFor` with its unit, which the server does not hand it yet.
- A job's unit acts as the system by way of the job; the person who asked for the job is not carried.
- The store of objects is not wired into `cmd/server`, so a module's kinds of object are checked and not served.
- Tables of an Organization that a trigger binds instead of the wall (`kernel.job_orgs`, `kernel.job_wakes`, `kernel.job_counts`, `kernel.job_count_changes`) are not checked; only the kernel writes them, and the migration check refuses a module's query that names a kernel table.
- The kernel's own transactions outside units (the store of objects' sessions and sweeps, key making, the housekeeping door, the erase login of the sweep) are not end-checked; they are kernel code under review, not module code.
- The identity part's tables (`kernel.operators`, `kernel.operator_passkeys`, `kernel.sessions`, `kernel.ceremonies`, `kernel.host_codes`, `kernel.directory_keys`, `kernel.access_feed`) are outside the end check by construction: they belong to the installation, have no `org_id` and are not behind the wall, so the checker never lists them, and they are written through the directory's door, which opens no unit. Its routes are global routes, which get no unit either.
- The rules `unit-keep` and `module-keeps-no-transaction` see what the types show: a unit hidden behind an interface with methods, or in a function value handed to other code, is refused only when it is used.
- One entry clears the whole unit (see [What one entry clears](#what-one-entry-clears)); that the entry describes all of the work is held by review.
