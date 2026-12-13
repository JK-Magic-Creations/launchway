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
| MOD-5 | A transaction that wrote a row of a table behind the wall that is not bookkeeping and recorded no entry does not commit, for a request, a stream and a job alike. The check reads the tables the unit can write: its module's own schema and the kernel's (a write of another module's table is refused at build time, MOD-11). | `work.End.Check` (`ErrUnrecorded`), run by `door.Org` and by the jobs server before each commit | `TestAUnitThatChangedARowAndRecordedNothingDoesNotCommit`, `TestAJobThatChangesARowAndRecordsNothingFails`, `TestTheExampleModulesOperationRecordsWhatItChanged`, `TestAUnitIsCheckedOnTheTablesOfItsOwnSchemaAndTheKernels` |
| MOD-6 | The end check reads what the database wrote, not what the code named: a row a cascade deleted, and a row of a partition, count as rows of their tables; an update that matched a row and changed no value counts as a write, and an update that matched no row does not. (A write rolled back to a save point would count too; a unit cannot open a save point: its transaction has no `Begin`, and the migration check refuses a query that is not a `SELECT`, `INSERT`, `UPDATE` or `DELETE`.) | The per-transaction counts of the server (`pg_stat_get_xact_tuples_*`), read by leaf and judged by the root of the partition tree | `TestTheEndCheckSeesCascadesAndPartitions`, `TestTheEndCheckCountsAttempts` |
| MOD-7 | Only an entry the unit's own recorder wrote, in the unit's own transaction, for the unit's own Organization, spares the unit the full check; a second unit cannot be begun in a unit's transaction. | `entry.Tally`, `entry.Tallied`, `work.Begin` | `TestATallyIsMarkedOnlyByItsOwnEntries`, `TestOnlyTheUnitsOwnEntriesSpareItTheCheck` |
| MOD-8 | A table is exempt from the check only when the kernel's own list or a module's manifest declares it bookkeeping, with a reason; a declaration must name a table behind the wall, once; every walled table of the kernel is either checked or on the kernel's list, and the list is exactly `kernel.jobs`, `kernel.idempotency_keys`, `kernel.org_keys`, `kernel.record_entries` and `kernel.record_private`. | `work.NewChecker` (`ErrBookkeeping`), `work.KernelBookkeeping` | `TestTheCheckerKnowsTheWalledTablesAndRefusesBadBookkeeping`, `TestEveryWalledTableOfTheKernelIsCheckedOrKept`, `TestTheKernelsBookkeepingIsExactlyThese` |
| MOD-9 | After its work returns, or once its context ends, a unit refuses every use, and every statement sent through the transaction it handed out; the zero `Unit` is ended from the start. | `Unit.alive`, `tenancy.Guarded` (`ErrUnitEnded`) | `TestAUnitCannotBeUsedAfterItsWork`, `TestAGuardedHandleSendsNothingOnceItsCheckFails` |
| MOD-10 | A unit records only the kinds of its own module, and a read-only unit records nothing. | `Unit.Record` (`ErrNotYourKind`, `ErrReadOnly`) | `TestAUnitRecordsOnlyItsOwnKindsAndOnlyWhenItMayWrite` |
| MOD-11 | A module's queries name only the tables of the schema the module owns. | Migration check rule `query-relation` | `TestMigrationCheckRefusesEachFixture` (fixture `another-modules-table`) |
| MOD-12 | A transaction counts only the rows it wrote itself, whatever the transaction before it on the same connection wrote. | `limits.apply` asks a writable transaction to hand its counts on (`pg_stat_force_next_flush`) | `TestTheNextTransactionOnAConnectionDoesNotCountTheRowsOfTheLastOne` |
| MOD-13 | A call that changed something (an entry of the work, or a row of bookkeeping) is ended with exactly one `api.call` entry in its transaction; a read, work that changed nothing, a replay, the server's own work and failed work leave none. | `door.Org` (`EndCall` when `End.Check` found a change) | `TestOrgEndsTheCallInItsTransactionAndOnlyThen` |
| MOD-14 | No module opens the raw door of an Organization, makes a unit or a job's reference, takes a unit's raw transaction, sets or marks a tally, or imports a kernel package off its surface. | Rules `org-door`, `work-mint`, `unit-kernel`, `entry-tally`, `entry-tallied`; the import rule of the module surface | `TestDataBansRefuseViolationsAndPassCompliantCode`, `TestImportRulesRefuseViolations`, `TestTheHomesOfTheDoorsOutOfTheWallArePinned`, `TestAModulesSurfaceIsExactlyThese` |
| MOD-15 | No code outside `kernel/work` and the API part keeps a unit in a struct field, a package variable or a channel, hands one to a goroutine or returns one. | Rule `unit-keep` | `TestDataBansRefuseViolationsAndPassCompliantCode` |
| MOD-16 | `work.Begin` refuses a start with no transaction, scope, module, clock, recorder or checker, and a checker that was not read from the catalogue. | `work.Begin` (`ErrBadStart`) | `TestBeginRefusesAStartWithoutWhatAUnitNeeds` |
| MOD-17 | The example module, which uses every field of the manifest, serves its operation, runs its job and erases a deleted Organization's rows through the kernel paths above. | `internal/testlib/examplemodule` | `TestTheExampleModulesOperationRecordsWhatItChanged`, `TestTheExampleModulesJobRunsInItsUnit`, `TestTheExampleModuleErasesWhatItKeepsOfADeletedOrganization`, `TestTheWallSuitePassesTheExampleModule` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Manifest | `kernel/module/manifest.go` | `Module`, `Manifest` and the types of its fields. |
| Load | `kernel/module/load.go` | `Load` checks every manifest and the set together and fixes the order (`Set`). |
| Start and kit | `kernel/module/kit.go` | `Set.Start` gives each module a `Kit`, under `StartBudget`, and checks what it bound; `Started` hands the server the API modules and the readiness checks. |
| Unit of work | `kernel/work/unit.go`, `begin.go` | `Unit`, `Begin`, `End.Close`, `End.Check`. |
| End check | `kernel/work/check.go`, `queries/work.sql` | `Checker`, read from the catalogue once at start; the statements of the check. |
| Job reference and erasure | `kernel/work/ref.go`, `participant.go` | `Ref` for the long form of a job; `Participant` and `Erasure` for a module's part in deletion. |
| Tally | `kernel/records/entry/tally.go` | Says whether the unit's own recorder wrote an entry in the unit's transaction. |
| Guarded transaction | `kernel/data/guard.go`, `kernel/tenancy/bound.go` | The handle that refuses statements once the unit has ended. |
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
6. `End.Check` returns at once when the unit's recorder wrote an entry (the tally); otherwise it asks whether the transaction has an id (`Assigned`), and only when it has one reads the counts of the checked and kept tables in one statement (`Written`). A checked table with a count refuses the unit with an `*UnrecordedError` that names the table.
7. When something changed and the call was not a replay, the door ends the call with `EndCall`; then the transaction commits. Any error rolls it back.

## Data model

The part owns no table. It reads the catalogue once at start (`pg_class`: every leaf table whose table or partition root is behind the wall) and, at the end of a unit, the server's counts of the rows the transaction wrote. The kernel's bookkeeping tables, and why each is exempt:

| Table | Why its rows change without an entry |
|---|---|
| `kernel.jobs` | An enqueue is recorded by the work that asked for it; the server's own changes of a job's state (a claim, a retry, an end) are the queue's operation, not an Organization's change. |
| `kernel.idempotency_keys` | The stored answer of a call is a copy of what the call returned; the call itself is recorded. |
| `kernel.org_keys` | The key of an Organization is made when first needed, inside whatever transaction needs it. |
| `kernel.record_entries` | It is the ledger: an entry is the record. |
| `kernel.record_private` | The private half of an entry. |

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
| The server keeps no counts (`track_counts` off) | The server does not start | `work.ErrNotCounted` | None: the test database keeps counts, and turning them off needs the server's configuration |
| A queue or API server with no end check | Refused at construction | `operate.ErrNoUnits`, `api.ErrConfig` | `TestTheServerRefusesAConfigItCannotServe` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Time a module's start may take | 5 seconds | `module.StartBudget` |
| Statements of an end check | 0 when the unit's recorder wrote an entry; 1 when the transaction has no id; 2 otherwise | `work.End.Check` |
| Rows the end check reads | None: it reads the catalogue at start and the counts of the transaction | `kernel/work/queries/work.sql` |
| Tables the full end check reads | The leaves of the module's own schema and of the kernel's | `Checker.reach` |
| Budget of the full end check | 1 ms at the 99th percentile; measured 0.05 to 0.07 ms for 100 leaves in a database of 3,000 tables | [The unit of work](../../internals/modules/unit-of-work.md#complexity-and-scale) |

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| How the end check sees writes | The server's per-transaction counts | A trigger on every walled table; a log of statements in the handle | The counts include cascades and partitions and cost no write; a trigger would add a write to every row | Counts are of attempts, so a write rolled back to a save point and an unchanged update count; neither is reachable from a module |
| Counts left by the transaction before | A writable transaction asks the server to hand its counts on (`pg_stat_force_next_flush`) | A reading of every table's counts at the start of each unit | One more function in a statement every transaction already sends, where a reading at start costs as much as the check itself on every unit | The shared statistics are written after every writable transaction instead of at most once a second |
| Which tables the end check reads | The module's own schema and the kernel's | Every table behind the wall | Every table cost 1.6 ms at 3,000 tables, over the budget; a unit can write no other table, as the migration check holds | A write of another module's table is caught at build time, not at the end of the unit |
| Who may change without an entry | A closed kernel list and declarations in manifests | A flag a handler returns | A handler's word was the gap the check closes | A new bookkeeping table of the kernel is a reviewed change of `KernelBookkeeping` |
| When `api.call` is written | When the end check found a change | When the handler said it changed something | The kernel decides from the database, not from the handler | A call that changed only bookkeeping, the answer stored under an idempotency key included, is ended with an entry |
| Keeping a unit | Refused statically where the type shows it, and at run time everywhere | A static proof alone | Go has no lifetimes; a closure or an interface can hide a unit from any analysis | A unit hidden in an `any` is caught only when it is used |

## Verification

The tests of `kernel/work`, `kernel/module`, `kernel/api/internal/door`, `kernel/jobs/operate`, `kernel/data` and `internal/testlib/examplemodule` run against PostgreSQL in the test gate; the tally test and the rule fixtures are unit tests. The rule fixtures (`tools/archtest/bans_work_bite_test.go`, `imports_test.go`) are refused and passed both ways. `BenchmarkTheEndCheck` measures the full check on the kernel's and the example module's tables. Not tested: a server with `track_counts` off, and the check in a database of thousands of tables inside the test gate (measured apart; see the internals page).

## Known limits

- The server does not apply a module's migrations or store its settings, and a module cannot be turned on or off.
- The manifest has no fields for permissions, items, links, subscriptions to events or web packages.
- The `Kit` has no queue: a module enqueues through `jobs.Queue.EnqueueFor` with its unit, which the server does not hand it yet.
- A job's unit acts as the system by way of the job; the person who asked for the job is not carried.
- The store of objects is not wired into `cmd/server`, so a module's kinds of object are checked and not served.
- Tables of an Organization that a trigger binds instead of the wall (`kernel.job_orgs`, `kernel.job_wakes`, `kernel.job_counts`, `kernel.job_count_changes`) are not checked; only the kernel writes them, and the migration check refuses a module's query that names a kernel table.
- The kernel's own transactions outside units (the store of objects' sessions and sweeps, key making, the housekeeping door, the erase login of the sweep) are not end-checked; they are kernel code under review, not module code.
- The identity part's tables (`kernel.operators`, `kernel.operator_passkeys`, `kernel.sessions`, `kernel.ceremonies`, `kernel.host_codes`, `kernel.directory_keys`, `kernel.access_feed`) are outside the end check by construction: they belong to the installation, have no `org_id` and are not behind the wall, so the checker never lists them, and they are written through the directory's door, which opens no unit. Its routes are global routes, which get no unit either.
- A write of another module's table in a unit is not seen by the end check: the migration check refuses the query that would make it when the module is built.
- The rule `unit-keep` sees only what the types show: a unit stored as `any` or in a closure kept by other code is refused only when it is used.
