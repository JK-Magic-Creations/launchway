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

A module adds tables, operations, kinds of entry, kinds of job and kinds of stored object to the kernel, and its handlers change an Organization's data. The kernel must check what a module adds before anything runs, bind exactly what it declared, and refuse a change that leaves no entry in the ledger. The scope is `kernel/module` (the manifest, `Load`, the start and the kit), `kernel/work` (the unit of work and its end check), the retrofit of the API part's door, the stream door and the jobs server to begin and end units, and the rules that keep the raw door of an Organization, the making of units and the keeping of a unit out of modules. The scope also takes in the server's part in a module's tables: `server migrate` applies each module's migrations, and the server checks them at start. Callers are `cmd/server`, which loads and starts the modules and applies and checks their migrations, and the kernel paths that run a module's handlers. Turning a module on or off, removing a module from a database, settings storage, permissions, items, links, subscriptions and web packages are out of scope and listed in [Known limits](#known-limits).

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| MOD-1 | A manifest the kernel cannot hold the module to is refused before anything runs: a bad or reserved name, no explanation, a name twice, a need that is not loaded or that makes a cycle, a kind of entry, job or object of another module or declared twice, a gap or a stray file in the migrations, objects or tables with no part in deletion, a setting with no class, bookkeeping outside the module's own schema, a health check twice, and a contract that collides with the core's or another module's. | `module.Load` (`ErrManifest`) | `TestLoadRefusesAManifestItCannotHoldTheModuleTo` |
| MOD-2 | The modules start in one order on every server, each after what it needs and otherwise by name, whatever the order of the list; their parts in deletion run in the reverse order. | `module.Load` (a sorted topological order), `Set.Participants` | `TestTheOrderOfStartIsFixedAndErasureIsItsReverse` |
| MOD-3 | After start, every kind of job and every health check a module declared has its handler, and nothing undeclared has one; a kind bound in the other form, a start that fails or runs past its budget, and a binding after the start stop the server. | `Set.Start`, `Kit` (`ErrStart`) | `TestStartRefusesWhatWasDeclaredAndNotBoundAndTheOtherWayRound` |
| MOD-4 | A module serves only the operations of its own part of the contract. | `api.RegistryFor`, `api.Adopt` (functions of the kernel's wiring, rule `registry-kernel`), the owner check of `verify` (`MismatchOwner`) | `TestAModuleCannotServeAnotherModulesOperation`, `TestTheServerDoesNotStartWhenTheContractAndTheHandlersDisagree` |
| MOD-5 | A unit's transaction that wrote a row of a table behind the wall that is not bookkeeping and recorded no entry does not commit, for a request (a module's or a kernel part's), a stream, a job and an erasure alike, whatever schema the table is in: the database refuses the `COMMIT` itself, whatever order the deferred check runs in (a `SET CONSTRAINTS` that runs it early queues it again). The check proves that an entry was written, not that the entry describes the write. | `kernel.unit_commit`, a deferred constraint trigger on every table behind the wall that holds rows, queued once per transaction and run at `COMMIT`; `work.End.Check` (`ErrUnrecorded`) refuses earlier with the same error when the unit's own code wrote; `work.AtCommit` maps the database's refusal to it | `TestTheDatabaseRefusesTheCommitOfAnUnrecordedWrite`, `TestAWriteThatGetsPastTheEndCheckDoesNotCommit`, `TestAKernelPartsChangeThatRecordsNothingIsNotCommitted`, `TestARoleChangeThatRecordsNothingIsNotCommitted`, `TestAnErasureThatWritesMoreThanDeletesDoesNotCommit`, `TestAUnitThatChangedARowAndRecordedNothingDoesNotCommit`, `TestAJobThatChangesARowAndRecordsNothingFails`, `TestTheExampleModulesOperationRecordsWhatItChanged`, `TestAUnitIsCheckedOnEveryTableBehindTheWall`, `TestAnEarlyCheckLetsNoUnrecordedWriteCommit`, `TestTheCheckHoldsOverEveryOrderOfStatements` |
| MOD-6 | The end check reads what the database wrote, not what the code named. Every statement that writes a row of a table behind the wall marks its transaction with the table: through a query, a cascade, a trigger, a partition's parent or the partition itself, and a truncation. An update that matched a row and changed no value marks it; a statement that matched no row, a read, and a write rolled back to a save point do not. | The four statement triggers `kernel.wall` gives every table behind the wall (`unit_written_insert`, `_update`, `_delete`, `_truncate`), which call `kernel.unit_written` with the name of the table's root | `TestAWriteBehindTheWallMarksItsTransaction`, `TestATruncationMarksItsTransaction`, `TestTheEndCheckSeesCascadesAndPartitions`, `TestTheEndCheckSeesEveryStatementThatWroteARow` |
| MOD-7 | Only an entry the unit's own recorder wrote, in the unit's own transaction, for the unit's own Organization, spares the unit the full check; a second unit cannot be begun in a unit's transaction. | `entry.Tally`, `entry.Tallied`, `work.Begin` | `TestATallyIsMarkedOnlyByItsOwnEntries`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |
| MOD-8 | A table is exempt from the check only when the kernel's own list or a module's manifest declares it bookkeeping, with a reason; a declaration must name a table behind the wall, once; every walled table of the kernel is either checked or on the kernel's list, and the list is exactly `kernel.jobs` and `kernel.idempotency_keys`, each with its reason, in `work.KernelBookkeeping` and nowhere else. | `work.NewChecker` (`ErrBookkeeping`), `work.KernelBookkeeping` | `TestTheCheckerKnowsTheWalledTablesAndRefusesBadBookkeeping`, `TestEveryWalledTableOfTheKernelIsCheckedOrKept`, `TestTheKernelsBookkeepingIsExactlyThese` |
| MOD-9 | After its work returns, or once its context ends, a unit refuses every use, and every statement sent through the transaction it handed out; the zero `Unit` is ended from the start. `End.Close` waits for a statement its handle already let through, so none reaches the transaction after the end check. | `Unit.alive`, the unit's gate, `tenancy.Guarded` (`ErrUnitEnded`) | `TestAUnitCannotBeUsedAfterItsWork`, `TestAGuardedHandleSendsNothingOnceItsCheckFails`, `TestAGuardedHandleSendsInsideItsGate`, `TestCloseWaitsForTheStatementInFlight` |
| MOD-10 | A unit records only the kinds of its own module, and a read-only unit records nothing. | `Unit.Record` (`ErrNotYourKind`, `ErrReadOnly`) | `TestAUnitRecordsOnlyItsOwnKindsAndOnlyWhenItMayWrite` |
| MOD-11 | A module's queries name only the tables of the schema the module owns, each with its schema. | Migration check rule `query-relation` | `TestEachQueryRuleRefusesItsFixturesAndTheControlsPass` (fixtures `another-modules-table`, `a-table-named-without-its-schema`) |
| MOD-12 | The marks live as long as their transaction, and no query sets them but through the kernel's triggers: every `set_config` and `current_setting` in a query names a literal setting on the list of the query's kind (a module's queries have none; the tenancy part's binding sets only the Organization, whether the transaction is a unit's, and the unit's bookkeeping), and `SET` is no query kind; the application login cannot turn a trigger off, drop it or run as a replica; every walled table and partition carries exactly the triggers `kernel.wall` gives it, and the server does not start while one differs in any part of its definition (table, events, condition, function and argument) or state, while a function of the mark or the check differs from the kernel's migration, or while the ledger's record trigger differs. | Migration check rules `query-call` and `wall-mark`, `kernelTriggerShape`; the logins (the application owns no table); `work.NewChecker` (`ErrNotMarked`) | `TestTheMarkEndsWithItsTransaction`, `TestTheApplicationLoginCannotSilenceTheMark`, `TestTheCheckerRefusesATableBehindTheWallWithoutItsMark`, `TestTheMarkOfTheLedgersRecordIsOneExactTrigger`, the fixtures of `query-call` and `wall-mark` |
| MOD-13 | A call that changed something (an entry of the work, or a row of bookkeeping) is ended with exactly one `api.call` entry in its transaction; a read, work that changed nothing, a replay, the server's own work and failed work leave none. | `door.Org` (`EndCall` when `End.Check` found a change) | `TestOrgEndsTheCallInItsTransactionAndOnlyThen` |
| MOD-14 | No module, and not the example module, opens the raw door of an Organization, makes a unit or a job's reference, takes a unit's raw transaction, sets or marks a tally, imports a kernel package off its surface, names a kernel identifier off the closed list of its surface, or holds an Organization's `Scope` in any expression. | Rules `org-door`, `work-mint`, `unit-kernel`, `call-platform`, `registry-kernel`, `part-call`, `entry-tally`, `entry-tallied`, `module-surface`, `scope-type`, `ref-scope`, `module-escape` (no `reflect` import, no `unsafe.Pointer`), and in the whole tree `unsafe` (no `unsafe`, `plugin` or cgo import), `linkname` and the check of native code (no file in another language); the import rules of the module surface; every type a module can name, through type parameters, embedded types and instances, exposes no exported method or field off the surface list | `TestDataBansRefuseViolationsAndPassCompliantCode`, `TestTheProbeOfAModuleThatOpensTheRawDoorIsRefusedOnEveryLine`, `TestEveryTypeAModuleCanNameExposesOnlyItsSurface`, `TestImportRulesRefuseViolations`, `TestTheHomesOfTheDoorsOutOfTheWallArePinned`, `TestAModulesSurfaceIsExactlyThese` |
| MOD-15 | No code outside `kernel/work` and the API part keeps a unit in a struct field, a package variable or a channel, hands one to a goroutine, closes over one in a task started with `spawn`, puts one in a value of type `any` or returns one; a module gives no unit as the type argument of a generic, and no module's task closes over a value of a type parameter; a module starts a task only with a function literal; and no module keeps the transaction handle of its unit, or the generated queries made on it, in any of those places but a result. | Rules `unit-keep`, `module-keeps-no-transaction` | `TestDataBansRefuseViolationsAndPassCompliantCode` |
| MOD-16 | `work.Begin` refuses a start with no transaction, scope, module, clock, recorder or checker, a checker that was not read from the catalog, and a transaction not bound with the options of a unit (`Checker.Unit`), which the database would not check at its commit. | `work.Begin` (`ErrBadStart`) | `TestBeginRefusesAStartWithoutWhatAUnitNeeds` |
| MOD-17 | The example module, which uses every field of the manifest, serves its operation, runs its job and erases a deleted Organization's rows through the kernel paths above. | `internal/testlib/examplemodule` | `TestTheExampleModulesOperationRecordsWhatItChanged`, `TestTheExampleModulesJobRunsInItsUnit`, `TestTheExampleModuleErasesWhatItKeepsOfADeletedOrganization`, `TestTheWallSuitePassesTheExampleModule` |
| MOD-18 | An erasure (a module's part in the deletion of an Organization) is no unit and is not end-checked, but its transaction is checked at its commit: a delete while the Organization is being deleted needs no entry, and any other write that recorded nothing does not commit. It is recorded by its own rule: the deletion it is part of is recorded in the installation's trail, by the step that begins it (`organization.begin_deletion`) and the step that ends it (`organization.end_deletion`), which the tenancy part writes whoever erases. | `Cell.BeginDeletion`, `Cell.Sweep` (`finishDeletion`), `work.Erasure.Do`, `kernel.unit_written` | `TestAModulesPartInDeletionIsAskedReadOnlyAndErasesThroughItsOwnDoor`, `TestAnErasureThatWritesMoreThanDeletesDoesNotCommit`, `TestTheErasureOfAnOrganizationCommitsUnrecorded` |
| MOD-19 | One entry of any kind of the module's own, written by the unit's own recorder in the unit's transaction, clears the whole unit: the end check then reads nothing, whatever else the transaction wrote. | `entry.Tally`, `work.End.Check` | `TestTheEndOfAUnitPassesWhatWasRecordedBookkeepingAndNothing`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |
| MOD-20 | `server migrate` applies the migrations of every module the build serves, each in the one schema named after its module, in the number order of its files, and records each in the ledger of migrations under the module's name; a run that finds an applied file of a module changed, missing or overtaken stops before it changes anything, as for the kernel's. | `sourcesOf` (one function for `migrate`, the start, readiness, `-check` and the host's code commands), `data.Apply` (MIG-1 to MIG-3, MIG-6) | `TestMigrateAppliesTheBuildHoldsNothingNewAndIsIdempotent` |
| MOD-21 | The server does not start, and is not ready, on a database that lacks an expanding migration of a module it serves (`ErrBehind`, naming `module/NNNN_name`), or that recorded a module's migration with another checksum or name than the module's file (`ErrChanged`). | `schemaWatch` with the modules' sources, `data.CheckSchema` (MIG-11) | `TestTheServerRefusesADatabaseWithoutAModulesMigration`, `TestTheServerRefusesAModuleWhoseRecordedMigrationsDifferFromItsFiles` |
| MOD-22 | The files a module hands the kernel are the files the migration check reads: the manifest's check and the runner take the same file names (`.sql`, `.notx.sql`, `.partitioned.sql`), and the files every served module embeds are, to the byte, those under `modules/<name>/migrations`. The check holds them to the kernel's rules and to their own schema: every object in it (rule `own-schema`, `schema-owner`), no function or trigger (`kernel-only`), no reference into the kernel or another module (`own-schema`), every table behind the wall with its marks (`scope-column`, `row-security`, `wall-mark`, `policy-exact`); and the repository's rules list no table of a module as global. | `module.Load`, `tools/migcheck` (`Discover`, the statement and catalog rules) | `TestTheManifestTakesTheFilesTheRunnerTakes`, `TestEveryModulesMigrationsAreTheFilesTheCheckReads`, `TestNoTableOfAModuleIsGlobal`, the fixtures of `own-schema`, `kernel-only` and `schema-owner` |
| MOD-23 | A setting is declared with a type (`int`, `bool`, `text`), bounds its type takes and a default inside them, and only of the operational or public class: a value is kept and shown in the clear. A module's limit is such a setting, never a constant in its code. | `module.Load` (`checkSetting`) | `TestASettingIsDeclaredWithItsTypeBoundsAndDefault` |
| MOD-24 | The cell's value of a setting is the server's configuration (`-setting module.name=value`), checked against the declarations before anything is opened: a module or a setting the server does not have, a value the declaration does not take, or a setting named twice refuses the start. A change takes a restart. | `module.Set.Configure`, `configuredModules` | `TestTheCellsValuesAreCheckedBeforeTheModulesStart`, `TestTheServerRefusesASettingOfAModuleItCannotTake` |
| MOD-25 | An Organization's own value, where the declaration allows one, is written only by the operator's act on the cell, only after the declaration takes it, only for that Organization, with an entry of the installation's trail in the same transaction; a refused value and a clear that changes nothing write no entry. The database holds one door of this: it refuses a change of the table under the mark of housekeeping (`kernel.module_settings_recorded`). On every other door the rule is held by the code and its tests, not by the database: no query outside the tenancy part's writes the table and only its two named queries do (`soleWriters` in the migration check, [the sole writer](../../development/migration-check.md#the-sole-writer-of-a-table-and-what-is-outside-it)), only the two acts run those statements, and each act commits its entry with the change or neither (see [Known limits](#known-limits)). The next unit of the Organization reads it, with no restart; the deletion of the Organization removes it. A value left for a setting the build no longer declares (a module that left the build, a setting it dropped) is read by nobody; the clear takes no declaration, so the operator clears it, and the start names such values in a warning and `-check` in a line (`admin.Cell.LeftoverSettings`). The table is behind the wall, so the search reads the trail of this cell's Organizations a page at a time to see which hold a value for a setting not declared, and reads the table only for those. It is advisory and has a time budget (`leftoverBudget`, 10 seconds, in `cmd/server`): a search that runs out of time or fails is reported as incomplete (a warning at the start, a line of `-check`), and neither stops the start nor fails the check. | `admin.Cell.SetModuleSetting`, `ClearModuleSetting`, `admin.SettingRule` (`module.Set`), the walled `kernel.module_settings` | `TestACellWritesOnlyASettingItsRuleTakes`, `TestHousekeepRefusesEveryChangeThatMustBeRecorded`, `TestAnOrganizationsSettingIsWrittenForItAloneAndRecorded`, `TestASettingAndItsEntryCommitTogether`, `TestAValueOfASettingTheBuildNoLongerDeclaresIsListed`, `TestAValueOfASettingTheBuildNoLongerDeclaresIsCleared`, `TestTheStartAndTheCheckNameTheValuesOfSettingsTheBuildNoLongerDeclares`, `TestTheSearchForLeftOverValuesReadsByPagesAndFollowsTheLastEntryOfEachSetting`, `TestTheSearchForLeftOverValuesIgnoresTheOrganizationsOfAnotherCell`, `TestAScanWhoseTimeIsUpIsNotComplete`, `TestASearchForLeftOverValuesThatRunsOutOfTimeIsReportedAndTheServerStarts`, `TestOnlyTheOperatorsActsRunTheStatementsThatWriteSettings`, the `query-relation` fixtures `a-second-writer-of-the-operators-settings`, `a-third-writer-of-the-operators-settings-in-the-tenancy-part`, `a-merge-in-a-with-clause-writes-the-operators-settings`, `TestAnOrganizationsValueIsReadByTheNextUnitAndNoOtherOrganizations`, `TestTheOperatorGivesOnlyAValueTheDeclarationTakes`, `TestTheModuleErasesTheEchoesOfADeletedOrganization` |
| MOD-26 | A module reads its own settings, typed and checked, in its own units only: the settings of one module read in a unit of another, a setting not declared and a read of the other type are refused, and a module names neither the kernel's read nor the tenancy part's nor another module's settings. | `module.Settings` (`Kit.Settings`), `work.OrganizationSetting` (the unit's module), rule `module-surface` | `TestAModuleReadsOnlyItsOwnSettingsInItsOwnUnits`, the fixtures of `module-surface` in `bans_surface_bite_test.go` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Manifest | `kernel/module/manifest.go` | `Module`, `Manifest` and the types of its fields. |
| Load | `kernel/module/load.go` | `Load` checks every manifest and the set together and fixes the order (`Set`). |
| Start and kit | `kernel/module/kit.go` | `Set.Start` gives each module a `Kit`, under `StartBudget`, and checks what it bound; `Started` hands the server the API modules and the readiness checks. |
| Modules' migrations | `cmd/server/serve.go` (`sourcesOf`), `command.go`, `parts.go` (`schemaWatch`) | Turn each manifest's `Migrations` into a source of the data layer; `server migrate` applies them; the start, readiness, `-check` and the host's code commands check them. |
| Settings | `kernel/module/settings.go`, `kernel/tenancy/internal/core/settings.go`, `kernel/data/migrations/0035_module_settings.sql` | The declaration's check, the cell's values (`Set.Configure`), the rule the cell asks (`Set.CheckSetting`), the typed reads (`Settings`); the operator's act and the read of an Organization's value. |
| Unit of work | `kernel/work/unit.go`, `begin.go` | `Unit`, `Begin`, `End.Close`, `End.Check`. |
| End check | `kernel/work/check.go`, `queries/work.sql` | `Checker`, read from the catalog once at start; the statement of the check. |
| The mark of a write | `kernel/data/migrations/0032_unit_written.sql` | `kernel.unit_written` and the triggers `kernel.wall` gives every table behind the wall. |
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
  D->>T: commit (the database runs its check here), or roll back on any error
```

*Figure: The end check runs in the transaction of the work, after the handler has returned and before the commit; the database checks the transaction again at its commit, so a refused change never commits.*

1. `server migrate`, run before the build is rolled out, loads the same modules and applies the kernel's migrations and then each module's (`sourcesOf`, `data.Apply`); see [Upgrade and rollback](#upgrade-and-rollback).
1. `cmd/server` calls `module.Load` with the modules; it refuses the set or returns it in order (`Set.Names`). It then checks the schema against the kernel's and the modules' migrations (`data.CheckSchema`) and does not start on a database that lacks one or recorded another file.
2. The server declares the kinds of entry (`Set.DeclareKinds`), reads the end check from the catalog through the housekeeping door (`work.NewChecker` with `Set.Bookkeeping`), and gives the cell the modules' parts in deletion (`Set.Participants`).
3. `Set.Start` calls each module's `Start` with a `Kit` and a context that ends after `StartBudget`; the module binds its operations (`Kit.API`), kinds of job (`Kit.Job`, `Kit.JobLong`) and health checks (`Kit.Health`); `Start` then refuses a module that left a declaration unbound.
4. For a request, `door.Org` opens the transaction, `work.Begin` makes the unit (the actor and call come from the context the door set), and the handler receives an `api.OrgCall` that carries the unit. A stream's `StreamCall.Work` does the same for each change. The jobs server does the same for each run (`inUnit`), with the system as the actor by way of the job.
5. When the handler returns, the path calls `End.Close` (the unit and its transaction refuse every further use) and then `End.Check`.
6. `End.Check` returns at once for a read-only unit, and when the unit's recorder wrote an entry (the tally); otherwise it reads, in one statement (`Written`), the mark the triggers left: the names of the tables behind the wall the transaction wrote. A table not declared bookkeeping refuses the unit with an `*UnrecordedError` that names it; a kept one is a change.
7. When something changed and the call was not a replay, the door ends the call with `EndCall`; then the transaction commits. At `COMMIT` the database runs `kernel.unit_commit` once, if the transaction wrote a row behind the wall: it raises (SQLSTATE `LWU01`, the tables in its detail) when a table that needs an entry was written and no entry of the ledger but a call's was, and the commit fails; `work.AtCommit` returns that as the same `*UnrecordedError`. Whether to write `EndCall` is decided before the commit, from the end check, never from the database's check: the call's own entry neither clears a unit nor trips the check. Any error rolls the transaction back.

## Data model

The part owns no table. It reads the catalog once at start (every table behind the wall and partition, and the full definition of each of its triggers) and, at the end of a unit, one transaction-local setting, `launchway.unit_written`: the comma-separated names of the tables behind the wall the transaction wrote, set by `kernel.unit_written`. The check at commit reads three more, all transaction-local: `launchway.unit_unrecorded` (the tables written that need an entry, set by `kernel.unit_written` in a unit's transaction), `launchway.unit_recorded` (set by the ledger's trigger when an entry other than a call's is written) and `launchway.unit_queued` (set by the first row the transaction writes, so the check is queued once). The binding sets `launchway.unit` (`on` for a unit's transaction) and `launchway.unit_kept` (the unit's bookkeeping). The kernel's bookkeeping tables, and why each is exempt (the list is `work.KernelBookkeeping`, and a test pins it):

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
| A database without a module's migration, or with another file recorded under the module's name and number | The server does not start and is not ready; `server migrate` refuses an edited, missing or overtaken file before it changes anything | `data.ErrBehind`, `data.ErrChanged`, `data.ErrMissing`, `data.ErrOutOfOrder` | `TestTheServerRefusesADatabaseWithoutAModulesMigration`, `TestTheServerRefusesAModuleWhoseRecordedMigrationsDifferFromItsFiles` |
| A module's start fails, overruns or leaves a declaration unbound | The server does not start | `module.ErrStart` | `TestStartRefusesWhatWasDeclaredAndNotBoundAndTheOtherWayRound` |
| A handler changes a row and records nothing | The transaction rolls back; a request fails with a server error, a job's attempt fails | `work.ErrUnrecorded` (`*UnrecordedError`) | `TestAUnitThatChangedARowAndRecordedNothingDoesNotCommit`, `TestAJobThatChangesARowAndRecordsNothingFails` |
| A unit used after its work | The use is refused | `work.ErrUnitEnded` | `TestAUnitCannotBeUsedAfterItsWork` |
| A unit records another module's kind, or records while read-only | Refused | `work.ErrNotYourKind`, `work.ErrReadOnly` | `TestAUnitRecordsOnlyItsOwnKindsAndOnlyWhenItMayWrite` |
| A start without what a unit needs, or a second unit in one transaction | Refused | `work.ErrBadStart` | `TestBeginRefusesAStartWithoutWhatAUnitNeeds`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |
| A declaration of bookkeeping that names no walled table, or one twice | The server does not start | `work.ErrBookkeeping` | `TestTheCheckerKnowsTheWalledTablesAndRefusesBadBookkeeping` |
| A write that got past the end check (after it, or with it skipped) | The database refuses the `COMMIT`; the transaction rolls back | `work.ErrUnrecorded` (`*UnrecordedError`, through `work.AtCommit`; SQLSTATE `LWU01`) | `TestAWriteThatGetsPastTheEndCheckDoesNotCommit`, `TestTheDatabaseRefusesTheCommitOfAnUnrecordedWrite` |
| A table behind the wall or a partition whose triggers or policies differ from what `kernel.wall` gives it; a trigger anywhere the kernel did not make, or one turned off; a function of the check with another body, `search_path`, owner or form | The server does not start, and names what differs; the migration check refuses the migration that made it | `work.ErrNotMarked` (`*work.NotMarkedError`); rule `wall-mark` | `TestTheCheckerRefusesATableBehindTheWallWithoutItsMark`, the fixtures of `wall-mark` |
| A queue or API server with no end check | Refused at construction | `operate.ErrNoUnits`, `api.ErrConfig` | `TestTheServerRefusesAConfigItCannotServe` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Time a module's start may take | 5 seconds | `module.StartBudget` |
| Statements of an end check | 0 for a read-only unit and when the unit's recorder wrote an entry; 1 otherwise | `work.End.Check` |
| Rows the end check reads | None: it reads the catalog at start and one setting of the transaction | `kernel/work/queries/work.sql` |
| Cost of the mark to a statement that writes | Budget 20 µs; measured 3.3 to 3.7 µs for a one-row insert or update | [The unit of work](../../internals/modules/unit-of-work.md#complexity-and-scale) |
| Cost of the check at commit | Budget 20 µs; measured 8.5 to 8.7 µs a transaction on the server, 5.2 µs for each later one-row statement, 0.31 to 0.34 µs a row of a 10,000-row insert (3.1 to 3.4 ms, under 10 % of the transaction) | [The unit of work](../../internals/modules/unit-of-work.md#complexity-and-scale) |
| Cost of the end check | One round trip: measured the same as a bare statement to within a few microseconds; the budget of 50 µs at the 99th percentile with 32 units at once is below one bare round trip on the measuring machine and is not met there | [The unit of work](../../internals/modules/unit-of-work.md#complexity-and-scale) |

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| How the end check sees writes | A statement trigger on every table behind the wall that sets a transaction-local setting | The server's per-transaction statistics counts; a trigger for each row; a log of statements in the handle | The mark is the transaction's own (nothing carries over from the transaction before on the connection, and it goes with a save point rolled back), covers every schema, cascades, partitions and truncation, and costs the check one read of a setting whatever the number of tables | Every statement that writes a table behind the wall runs one trigger, and its transition table holds the rows it wrote until the statement ends |
| Which statements mark | Those that wrote a row (the transition table holds one), and a truncation | Every statement that names the table | An update that matched nothing changed nothing; refusing it would refuse a module for a no-op | The transition table costs each written row a copy, measured with the bulk insert |
| Who may change without an entry | A closed kernel list and declarations in manifests | A flag a handler returns | A handler's word was the gap the check closes | A new bookkeeping table of the kernel is a reviewed change of `KernelBookkeeping` |
| When `api.call` is written | When the end check found a change | When the handler said it changed something | The kernel decides from the database, not from the handler | A call that changed only bookkeeping, the answer stored under an idempotency key included, is ended with an entry |
| Keeping a unit | Refused statically where the type shows it (a field, a variable, a channel, a goroutine, a task's closure, a value of type `any`, the type argument of a generic), and at run time everywhere | A static proof alone | Go has no lifetimes; an interface with methods, a function value handed to other code, or a generic instantiated in a package the rule does not see can hide a unit from any analysis | A unit hidden that way is caught only when it is used, and what it writes after its end check does not commit |
| Where the guarantee lives | In the database, at `COMMIT`: a deferred constraint trigger queued once per transaction by the first row it writes | The end check alone, in Go; the check and `COMMIT` sent in one pipelined batch | The end check depends on the unit's own state, which code in the same process can reach; a trigger at `COMMIT` does not, and it closes the gap between the check and the commit | Every row written behind the wall evaluates the trigger's condition; the first sets a setting (measured below) |
| What clears a unit | One entry of the module's own, by the unit's recorder, in the unit's transaction | An entry for each table written; an entry that names what changed | The ledger records the operation, not each row: one operation writes many rows of many tables, and the kernel cannot tell from a row which entry describes it | An entry that says less than the work did passes; see [What one entry clears](#what-one-entry-clears) |

## Settings

A value of a setting comes from one of three layers, read in this order:

| Layer | Where it is kept | Who changes it | Takes effect |
|---|---|---|---|
| The Organization's own value, only where the declaration says `Organization` | `kernel.module_settings`, behind the wall | The operator, `admin.Cell.SetModuleSetting` and `ClearModuleSetting`, with an entry of the installation's trail (`organization.set_module_setting`, `organization.clear_module_setting`) | At the next unit of work of the Organization: no restart |
| The cell's value | The server's command line, `-setting module.name=value` (the deployment's arguments) | The operator, by changing the configuration | At the next start: a restart |
| The default | The declaration in the manifest | The module's author | With a new build |

A read of a setting an Organization may be given is one statement on the unique index `(org_id, module, name)` of the Organization's rows, in the unit's transaction; a read of a setting that is the cell's alone sends no statement. A value is checked again when it is read: one a newer build no longer takes fails the read (`module.ErrSetting`) instead of being used.

## Upgrade and rollback

A module's migrations follow the kernel's rules for a rollout ([Migrations](../data/migrations.md)), source by source.

- **Upgrade.** `server migrate` (the job before the rollout) applies the expanding files of the kernel and of every module of the new build, and holds back each source's removing files and what follows them; `server migrate -removing -older-builds-stopped` (the job after it) applies the rest. A module new to the build is a new source: all its files are expanding, so they apply before the rollout. Servers of the new build start only once the database holds every expanding file of every module they serve (MOD-21).
- **Rollback.** A server of the previous build starts on the migrated database: the new files are ahead of it, reported and accepted, because an expanding file adds only what the older build does not read. A module the previous build does not have is the same case, its whole source ahead. A removing file the previous build does not know refuses the start (`ErrAhead`); that is why removing files wait for the job after the rollout, once going back is no longer wanted. The previous build's `server migrate` refuses to run on the newer ledger (`ErrMissing`): a rollback does not migrate.
- **Never edited.** An applied file of a module is never changed: the next run and the next start refuse it (`ErrChanged`). A correction is a new file.

## What one entry clears

One entry of any kind of the module's own, written through `Unit.Record` in the unit's transaction, clears the whole unit: the end check then reads nothing, whatever else the transaction wrote, in any table. The kernel holds that some entry describes the work; it cannot hold that the entry describes all of it, because an operation writes many rows of many tables and nothing in a row says which entry it belongs to. So a reviewer of a module checks, for each operation and each job handler:

- that its entry (or entries) name every change the operation makes that someone would ask about later, and say what it was done to (the `Target`);
- that no branch writes and returns before its entry is recorded, or records an entry for a change it then does not make;
- that a kind of entry is not recorded only to clear the unit (an entry that says nothing about the change);
- that the tables the manifest declares bookkeeping really change only as a side effect of other recorded work.

## What the fence is and is not

The fence is the set of rules that hold a module's code to its interface, and the check at commit that stands behind them.

- It holds reviewed, in-process module code to the interface: the closed list of what a module may name, the doors it may not open, the values it may not keep, and no `reflect`, `unsafe`, `plugin`, cgo, assembly or `//go:linkname` in a module's code, each a rule of the architecture check with a fixture it refuses.
- Code that reaches the database through the module interface, or through a kernel part's unit, cannot commit a write to a table behind the wall without a ledger entry in the same transaction: the database refuses the `COMMIT` of a unit's transaction that wrote a row needing an entry and recorded none, in whatever order its statements and its `SET CONSTRAINTS` ran.
- Raw SQL sent on the application login can. It can set the transaction's marks by name (`set_config`, `SET LOCAL`) and clear them, or bind itself to no unit at all. Nothing in the product sends it: a module's code sends no statement but through its generated queries (rules `statement-call` and `generated-header`), the migration check refuses a query that sets or reads a setting not on its kind's list (MOD-12), only the data layer and the test helpers import the driver (rule `database-driver`), and the kernel's own queries are generated and checked the same way.
- The check proves that an entry was written in the transaction, not that the entry describes what was written (see [What one entry clears](#what-one-entry-clears)).
- It is not a sandbox for hostile code. A module runs in the server's process, with its memory, and Go cannot isolate one package from another at run time. The rules are checks of source a reviewer reads, not a boundary that code built to get past them cannot cross: code that is not in the repository, or that hides from the checks in ways they do not model, is not seen by them. A module from someone the operator does not trust belongs in a process of its own.

## Verification

The tests of `kernel/work`, `kernel/module`, `kernel/api/internal/door`, `kernel/jobs/operate`, `kernel/data` and `internal/testlib/examplemodule` run against PostgreSQL in the test gate; the tally test and the rule fixtures are unit tests. The rule fixtures (`tools/archtest/bans_work_bite_test.go`, `bans_surface_bite_test.go`, `bans_keep_bite_test.go`, `imports_test.go`, and the migration check's `testdata`) are refused and passed both ways. `BenchmarkTheMarkOfAWrite` measures what the triggers cost a statement that writes, and `BenchmarkTheEndCheck` the end check with 32 units at once; the method and the numbers are on the internals page.

## Known limits

- The database refuses an unrecorded change of an Organization's own value of a setting (`kernel.module_settings`) only in a transaction marked as housekeeping. The plain door (`InOrg`) and the operator's door (`Operate`) are not checked by the database, and the commit check of units does not apply, because the operator's acts are not units: code of the tenancy part that wrote the table elsewhere would commit with no entry. The table is the kernel's own and `kernel/tenancy/internal/tenancydb` cannot be imported from outside it; what holds the rule there is the code and the tests of MOD-25, not the database. `kernel.organization_limits` has the same limit. One check by the database for every table an operator changes for an Organization (`module_settings` and `organization_limits` together) is planned as a kernel slice of its own.
- A module cannot be turned on or off. The operator's act on an Organization's settings has no route of the API or command of the server yet: it is a method of the cell. A module cannot be removed from a database: a build without a module whose migrations the database holds starts only if all of them are expanding ones: the module's files are reported ahead of the build, and its source is named as one the ledger of migrations records and the build lacks, its schema presumably left behind, at the start and by `-check`. That is read from the ledger, not from the database's schemas, and it is reported, never removed. If the ledger holds a removing migration (`contract_`) of the module, the start is refused with `ErrAhead`, as for any removing migration the build does not know. Its `server migrate` refuses either way (`ErrMissing`), so a module stays in every build once its migrations are applied, until a step that drops its schema and its rows in the ledger of migrations is built.
- The manifest has no fields for permissions, items, links, subscriptions to events or web packages.
- The `Kit` has no queue: a module enqueues through `jobs.Units.EnqueueFor` with its unit, which the server does not hand it yet.
- A job's unit acts as the system by way of the job; the person who asked for the job is not carried.
- The store of objects is not wired into `cmd/server`, so a module's kinds of object are checked and not served.
- Tables of an Organization that a trigger binds instead of the wall (`kernel.job_orgs`, `kernel.job_wakes`, `kernel.job_counts`, `kernel.job_count_changes`) are not checked; only the kernel writes them, and the migration check refuses a module's query that names a kernel table.
- The kernel's own transactions outside units are neither end-checked nor checked at commit: they are bound without `launchway.unit = 'on'`. A unit begins only on a transaction bound for a unit (`work.Begin`), and every transaction a module's code is handed is one. Each of these paths is recorded another way, or needs no record:
  - the store of objects (`kernel/blob`) records an entry of its own kinds (`blob.*`) for each change, in the transaction of the change, held by its own tests;
  - the keys of an Organization (`kernel/crypt`) are made when the Organization is created, whose entry the creation records, and destroyed by its erasure, which is logged; rotation and re-wrapping are not yet called by any operation, and record nothing when they are;
  - the jobs server's claims, counts and holds (`kernel/jobs/operate`) are the queue's own state, not a change anyone asked for; a job's run is a unit of its own, and is checked;
  - the identity part (`kernel/access`) writes an Organization's members, invitations and notices through its own door and records their entries itself (a notice becomes its entry when it is delivered); the count of failed tries of an invitation is bookkeeping;
  - the operator's housekeeping door (`admin.Operate`) sets the name an Organization is given when it is created, in a second transaction: the creation's entry records the creation, not that name;
  - the sweep erases an Organization's rows, its ledger included, once its deletion was recorded: there is nothing left to record them in.
- The marks are transaction-local settings, and any statement of the application login may set them. A store only the triggers' functions could write (an unlogged table behind a function run as its owner) was measured: about 7 µs a write against 1 µs for a setting, a cost every write behind the wall would pay, and it would still not stop raw SQL, which can bind itself to no unit. So the marks stay settings, and the limit is the one in [What the fence is and is not](#what-the-fence-is-and-is-not): raw SQL on the application login is outside the check; no query passes the migration check that sets them (MOD-12), and a module's code sends no statement but through its generated queries (rule `statement-call`, which sees a call on the handle through an interface, a type parameter or an embedding; a file is generated only when the generator's list in `quality/rules.json` names it, rule `generated-header`).
- The start-up check reads, once, every trigger and every policy of the database, and the settings and bodies of the check's functions: a table behind the wall with a trigger or policy other than kernel.wall's, a trigger outside the wall the kernel did not make, a trigger turned off, or a function of the check with another body, `search_path` or owner stops the server. A change the owner login makes while the server runs is seen at the next start; the application login can make none of them.
- The identity part's tables (`kernel.operators`, `kernel.operator_passkeys`, `kernel.sessions`, `kernel.ceremonies`, `kernel.host_codes`, `kernel.directory_keys`, `kernel.access_feed`) are outside the end check by construction: they belong to the installation, have no `org_id` and are not behind the wall, so the checker never lists them, and they are written through the directory's door, which opens no unit. Its routes are global routes, which get no unit either.
- The rules `unit-keep` and `module-keeps-no-transaction` see what the types show. A unit kept behind a field of an interface type, in a method value, or in a function sent on a channel is not seen by them; the run-time guard is the defense there: a unit used after it ended returns `ErrUnitEnded` without sending a statement, and what it wrote before does not commit unrecorded.
- One entry clears the whole unit (see [What one entry clears](#what-one-entry-clears)); that the entry describes all of the work is held by review.
