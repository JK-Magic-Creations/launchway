---
title: "Layers and import rules"
level: architecture
status: exists
question: "Which package may import which, and how is that enforced?"
---

# Layers and import rules

**Question.** Which package may import which, and how is that enforced?

**Up:** [Developing Launchway](index.md) · [Principles](../concepts/principles.md)  
**Down:** [Rules](rules.md) · [Architecture tests](gates/archtest.md)

Two mechanisms hold the structure. The **import rules** in `tools/archtest/imports_test.go` decide which package may import which, through any chain of imports. The **bans** in `quality/rules.json` give each dangerous construct a home package and refuse it everywhere else. Both run in the `arch` gate and in the judge.

## Rules

Each rule is applied to the import graph of the repository, and a violation is reported with the chain of imports that causes it.

| Rule | Meaning | Test |
|---|---|---|
| Nothing imports a command. | `cmd/*` is the top of the graph. | `TestImportRulesHoldInRepository` |
| The kernel never imports a module. | Modules depend on the kernel, never the reverse. | `TestImportRulesHoldInRepository` |
| A module never imports another module. | Modules reach each other through the kernel. | `TestImportRulesHoldInRepository` |
| Product code never imports the tools. | `kernel`, `modules` and `cmd` do not reach `tools/*`. | `TestImportRulesHoldInRepository` |
| Test helpers are for test files only. | `internal/testlib` is imported only by test files, apart from its own packages. | `TestImportRulesHoldInRepository` |
| A module gets its transactions from the tenancy part. | A module package never imports `kernel/data` directly. | `TestImportRulesHoldInRepository` |
| Only a closed list imports the data layer. | See the next section. | `TestTheDataLayerHasExactlyTheseImporters` |
| Every package is in a known layer. | `kernel`, `modules`, `cmd`, `tools` or `internal/testlib`. | `TestImportRulesHoldInRepository` |
| A file has no build tag that hides it. | Only operating systems, architectures, `unix` and Go releases may constrain a file; a file that no platform builds is refused. | `TestImportRulesHoldInRepository` |

The fixtures that make each rule refuse are in `TestImportRulesRefuseViolations`.

```mermaid
%% alt: The import rules are applied in order to every import, and an import that passes all of them is allowed.
flowchart TB
  I["package A imports package B"] -- "first rule" --> C{"B is under cmd?"}
  C -- "yes" --> X["refused"]
  C -- "no" --> K{"A is kernel and B is a module?"}
  K -- "yes" --> X
  K -- "no" --> M{"A and B are different modules?"}
  M -- "yes" --> X
  M -- "no" --> T{"A is product code and B is under tools?"}
  T -- "yes" --> X
  T -- "no" --> L{"B is under kernel/data and A is not on the closed list?"}
  L -- "yes" --> X
  L -- "no" --> OK["allowed"]
```

*Figure: An import is refused by the first rule it breaks, and the data layer is guarded by a closed list instead of a layer rule.*

## Closed importer lists

A **closed list** names every package that may use a capability. A test or a rule pins the list, so growing it is a change to a protected file and shows in review.

| Capability | Members | Pinned by | Where |
|---|---|---|---|
| Import `kernel/data` | `kernel/data`, `kernel/tenancy`, `cmd/server`, `tools/migcheck`, `internal/testlib` | `TestTheDataLayerHasExactlyTheseImporters` | `main` |
| Import `kernel/tenancy/admin` (rule `tenancy-admin`) | `kernel/tenancy`, `kernel/tenancy/admin`, `internal/testlib`, `internal/testlib/wall`, `internal/testlib/wall/example`, `internal/testlib/worktest`; `kernel/jobs/operate`; `kernel/api`, `kernel/api/internal/door` and `cmd/server`; in tests, `kernel/blob`, `kernel/work` and `internal/testlib/examplemodule` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `module1` |
| Call `admin.Global`, `admin.ReadGlobal` or `admin.Housekeep` (rule `global-work`) | `kernel/tenancy`, `kernel/tenancy/admin`, `internal/testlib`, `internal/testlib/wall`, `internal/testlib/worktest` (the end check's catalog); `kernel/jobs/operate`; `kernel/api/internal/door` (a global route's change); `cmd/server` (the ledger's catalog and the end check's) | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `main` |
| Put the actor and the call in the context (rule `actor-context`) | `kernel/api/internal/door`, `kernel/jobs/operate`, the test helper `internal/testlib/actortest` (test files only); in tests, `kernel/records`, `kernel/records/entry`, `kernel/tenancy` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `records` |
| Make an `entry.Kind` from text that is not a constant (rule `records-kinds`) | `kernel/records` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `records` |
| Open a transaction bound to an Organization outside a unit of work (rule `org-door`) | `kernel/tenancy`, `kernel/api/internal/door`, `kernel/jobs/operate`, `kernel/work`, `kernel/blob`, `kernel/crypt`, `kernel/records/entry`, the test helpers `internal/testlib`, `internal/testlib/wall`, `internal/testlib/worktest`; in tests, the kernel parts named in the rule | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `module1` |
| Make a unit of work (rule `work-mint`) | `kernel/api/internal/door`, `kernel/jobs/operate`, `kernel/work`, `internal/testlib/worktest` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `module1` |
| Take a unit's raw transaction (rule `unit-kernel`) | `kernel/work`, `kernel/blob`, `kernel/jobs` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `module1` |
| Keep a unit past its work (rule `unit-keep`) | `kernel/work`, `kernel/api` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `module1` |
| Make or mark the tally of a unit (rules `entry-tally`, `entry-tallied`) | `kernel/work` makes it; `kernel/records`, `kernel/records/entry` mark it | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `module1` |
| Be imported by a module (the module surface) | `kernel/module`, `kernel/work`, `kernel/api`, `kernel/jobs`, `kernel/blob`, `kernel/records/entry`, `kernel/tenancy`, `kernel/clock`, `kernel/wait`, `kernel/spawn`, `kernel/invariant`, `kernel/httpclient`, `kernel/expression` | `TestAModulesSurfaceIsExactlyThese` | `module1` |
| Import `kernel/jobs/operate` (rule `jobs-operate`) | `kernel/jobs`, `kernel/jobs/operate`, `cmd/server`, `internal/testlib/moduletest`; in tests, `kernel/blob` and `internal/testlib/examplemodule` | `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | `main` |

```mermaid
%% alt: Only the listed packages reach the data layer and the admin part of tenancy, and a request reaches InOrg only through the door.
flowchart LR
  TEN["kernel/tenancy"]
  ADM["kernel/tenancy/admin"]
  DAT["kernel/data"]
  MIG["tools/migcheck"]
  SRV["cmd/server"]
  DOOR["kernel/api/internal/door"]
  OP["kernel/jobs/operate"]
  MOD["modules/*"]
  TEN -- "imports, closed list" --> DAT
  MIG -- "imports, closed list" --> DAT
  SRV -- "imports, closed list" --> DAT
  DOOR -- "calls InOrg and says who acts, rule actor-context" --> TEN
  DOOR -- "imports, rule tenancy-admin" --> ADM
  SRV -- "imports, rule tenancy-admin" --> ADM
  OP -- "imports, rule tenancy-admin" --> ADM
  MOD -. "refused by rule tenancy-admin" .-> ADM
  MOD -. "refused: a module gets its transactions from tenancy (import rule)" .-> DAT
```

*Figure: Modules reach rows only with the `Scope` the kernel gives them, because the packages that can name any Organization or open the database have closed lists.*

## Homes

A **home** is the one package allowed to use a banned construct. The table lists, for each home package on `main`, the rules for which it is a home. The rules `retry-loop` (homes `kernel/wait`, `kernel/jobs/operate` and `kernel/data`) and `jobs-operate` are not in the table below.

| Home package | Rules it is the home of |
|---|---|
| `kernel/clock` | `clock`, `clock-real` |
| `kernel/data` | `sql-text`, `database-driver`, `driver-paths`, `statement-call`, `unbound-transaction`, `embedded-sql` |
| `kernel/data/setup` | `embedded-sql` |
| `kernel/expression` | `expression-library` |
| `kernel/httpclient` | `http-default`, `http-client`, `http-proxy`, `http-transport`, `http-roundtripper` |
| `kernel/invariant` | `panic`, `recover` |
| `kernel/proc` | `process`, `process-long`, `process-stream`, `script-conversion` |
| `kernel/spawn` | `goroutine`, `waitgroup-go`, `errgroup`, `recover`, `spawn-result` |
| `kernel/tenancy`, `kernel/tenancy/admin` | `tenancy-admin`, `global-work`; `kernel/tenancy` also `scope-from-context` |
| `kernel/tenancy/internal/core` | `unbound-transaction` |
| `kernel/api` | `tenancy-admin`, `wall-tested` (its call table is kept by hand in a test file) |
| `kernel/api/internal/door` | `tenancy-admin`, `global-work`, `actor-context`, `org-door`, `work-mint` |
| `kernel/work` | `org-door`, `work-mint`, `unit-kernel`, `unit-keep`, `entry-tally` |
| `kernel/blob`, `kernel/jobs` | `unit-kernel`; `kernel/blob` also `org-door` |
| `cmd/server` | `tenancy-admin`, `global-work`, `jobs-operate` |
| `kernel/wait` | `sleep`, `timers` |
| `tools/migcheck` | `unbound-transaction` |
| `tools/judge/sandbox` | `process-long` |
| `tools/internal/report` | `error-text` |
| `internal/testlib` and its packages | the test-helper side of `process`, `environment`, `error-text`, the data and tenancy rules, `embedded-sql`, `recover`; `root-context` in `internal/testlib/cleanup`; `wall-tested` in `internal/testlib/wall/leaky` |

A rule with an empty home has no package that may use its construct. Examples are `random`, `unsafe`, `reflection`, `init` and `package-var`. [Rules](rules.md) lists every ban with its replacement.

## Verification

| Gate or test | What it holds |
|---|---|
| `arch` gate | Runs `tools/archtest` and `tools/migcheck`: the import rules, every ban, the layers. |
| `TestImportRulesHoldInRepository` | The repository obeys the import rules and sees at least ten packages, so the rule cannot pass by seeing nothing. |
| `TestImportRulesRefuseViolations` | Each import rule refuses a fixture tree that breaks it. |
| `TestEveryRuleHasAFixtureThatIsRefused` | Each entry of `bans` refuses a fixture. |
| `TestTheReflectionHomesArePinned`, `TestTheHomesOfTheDoorsOutOfTheWallArePinned` | The homes of the reflection and door rules are exactly the listed ones. |

Not tested: that a closed list is the right list. A change to a list is a design decision, and review is the only check on it.
