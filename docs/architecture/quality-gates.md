# Quality gates and the judge: architecture

<Status s="built" />

This page describes how the gates and the judge are put together, what each component is responsible for, which properties are enforced and where, and what happens when something goes wrong. For the one-screen summary see [the concept page](../concepts/quality-gates.md). For mechanisms, commands and messages see [the internals page](../internals/quality-gates.md).

## Components

```mermaid
%% alt: Components of the quality system. The Makefile defines the gates and calls scripts and gate tools. quality/rules.json holds the rules read by the architecture tests, the coverage check and the protect tool. The pipeline file runs the same targets. The judge script runs the gates of main over a scratch tree and compares the gate files.
flowchart TB
  subgraph Definition["Definition (protected)"]
    MK["Makefile<br/>GATES list and targets"]
    RU["quality/rules.json<br/>bans, layers, floor,<br/>licenses, protected list"]
    LC[".golangci.yml"]
    PL[".launchway/pipeline.yaml"]
  end
  subgraph Tools["Gate tools (tools/)"]
    AT["archtest<br/>architecture tests"]
    MC["migcheck"]
    CC["covercheck"]
    DC["doccheck"]
    LF["lintfilter"]
    PR["protect"]
  end
  subgraph Runners["Runners"]
    CK["scripts/check.sh<br/>make check"]
    JD["scripts/ci/judge.sh"]
    E2E["scripts/ci/judge-e2e.sh"]
  end
  MK --> CK
  MK --> JD
  PL -->|"same targets"| MK
  RU --> AT
  RU --> CC
  RU --> LF
  RU --> PR
  LC --> PR
  CK --> Tools
  JD --> Tools
  E2E --> JD
```

*Figure: The Makefile defines the gates once. The local runner (`make check`), the pipeline and the judge all use that definition. The rules file feeds the architecture tests, the coverage and lint filters, and the comparison tool.*

| Component | Responsibility |
|---|---|
| `Makefile` | The single list of gates (`GATES`), the pinned tool versions, and one target per gate. `make gates` prints the list so that the judge can run the same gates one at a time. |
| `scripts/check.sh` | Runs the named gates one after another, each as `make GATE`. Every gate runs even when an earlier one failed, so one run shows everything that is wrong. Prints a table with the result and duration of each gate. |
| `quality/rules.json` | Data for the gates: the coverage floor, permitted licenses, layers, the protected path list, the banned-thing rules (each with a reason and the replacement to use) and the migration rules. |
| `tools/archtest` | Go tests that scan the whole repository with the type checker and refuse violations of the rules, the import layers, tolerated-list files, the pipeline-versus-Makefile contract and the protected-list format. |
| `tools/migcheck` | Checks migrations and query files against the data conventions. Run inside the `arch` gate. See [the data layer](data-layer.md). |
| `tools/covercheck` | Reads a `go test -cover` report and refuses any package below the floor, and any package whose tests passed without printing a coverage line. |
| `tools/doccheck` | Refuses broken relative links and anchors in Markdown. |
| `tools/lintfilter` | Filters the JSON report of `golangci-lint` so that only the duplicate-code finding on a generated-file path is dropped. |
| `tools/protect` | Compares the gate files of two trees and prints every loosening. Its output is information for the maintainer, never the verdict. |
| `scripts/ci/judge.sh` | The judge. |
| `scripts/ci/judge-e2e.sh` | The judge tested end to end on a fresh clone. |
| `.launchway/pipeline.yaml` | The pipeline of the repository. Every step runs `make` targets and nothing else, and the judge step comes first. |

## How a change is judged

```mermaid
%% alt: Sequence of a change through the pipeline. The pipeline runs the judge first. The judge validates history, computes the protected set from main, builds the gate tools from main, assembles a scratch tree, runs each gate in isolation, re-checks the protected files, tools and module cache, and optionally runs the change's own gates and the comparison. It returns an exit status.
sequenceDiagram
  participant P as Pipeline
  participant J as Judge
  participant T as Trusted step
  participant R as Isolated run
  participant M as Maintainer
  P->>J: judge.sh origin/main
  J->>J: refuse untrusted history
  J->>J: read protected list from main
  J->>T: build gate tools from main
  T-->>J: tool store (hashed)
  J->>R: gates of main over scratch tree
  R-->>J: exit status of each gate
  J->>J: re-check protected files, tools, module cache, stray processes
  alt protected path changed
    J->>R: change's own gates
    J->>J: compare gate files (information only)
    J-->>M: owner view and status 3 or 4
  else nothing protected changed
    J-->>P: status 0 or 1
  end
```

*Figure: The judge refuses untrusted history, builds its tools from `main` before any code of the change runs, runs the gates one at a time in an isolated run, and then re-checks what it trusts. Only a change to a protected path involves the maintainer.*

Two properties make this sequence safe to rely on:

1. **Order of trust.** The gate tools are built from `main` before any code of the change runs. The run sees the tool store read-only, and the judge hashes it before and after.
2. **The judge observes the gates.** The judge runs the gates one at a time and reads each exit status itself. Which gate failed never comes from text a run printed.

## Verdict model

```mermaid
%% alt: State diagram of a judged change. A change is first checked for trusted history, then for refused inputs, then the gates run. Outcomes are pass, fail, integrity failure, and the two approval outcomes when protected paths changed.
stateDiagram-v2
  [*] --> Refused: history or inputs cannot be trusted
  [*] --> GatesRun: inputs accepted
  Refused --> Exit1
  GatesRun --> Pass: every gate passes
  GatesRun --> GateFail: a gate fails
  GatesRun --> IntegrityFail: protected file, tool, module cache or process changed
  Pass --> Exit0: no protected path changed
  Pass --> OwnAfterPass: protected path changed
  GateFail --> Exit1: nothing protected changed
  GateFail --> OwnAfterFail: protected path changed
  OwnAfterPass --> Exit3: own gates pass
  OwnAfterPass --> Exit1: own gates fail
  OwnAfterFail --> Exit4: own gates pass and comparison ran
  OwnAfterFail --> Exit1: otherwise
  IntegrityFail --> Exit1
  Exit0 --> [*]
  Exit1 --> [*]
  Exit3 --> [*]
  Exit4 --> [*]
```

*Figure: Verdict states of the judge. Statuses 3 and 4 require a maintainer's approval and are only given when the run was isolated by a sandbox. `OwnAfterPass` and `OwnAfterFail` are the runs of the change's own gates, after a passing and a failing verdict.*

The four statuses are:

| Status | Meaning |
|---|---|
| `0` | The gates of `main` pass and no protected path changed. |
| `1` | The gates fail, or something could not be trusted. |
| `3` | The gates of `main` pass, a protected path changed, and the maintainer must approve. |
| `4` | The gates of `main` fail, a protected path changed, the change's own gates pass: the change may extend the rules it depends on. Only an explicit approval despite the failing verdict can accept it. |

Status 4 is reached only when all of these hold (checked in `judge.sh`): the failure kind is `gates` (not a refused input or a tampered run), a protected path changed, the change's own gates passed, and the comparison of gate files ran.

## Invariants and where each is enforced

| Invariant | Enforced by | Kind of check |
|---|---|---|
| Every gate is run by `make check`, the pipeline and the judge from one list | `archtest`: `TestTheJudgeAndMakeCheckRunTheSameListOfGates` | Go test over the repository files |
| The pipeline runs exactly the gates, its test step waits for all others, images are pinned by digest, tool versions are exact | `archtest`: `pipeline_test.go` | Go test over the repository files, with fixtures that must be refused |
| The pipeline's judge step is the first step and runs only the judge line | `archtest`: `judgeStepFindings` | Go test |
| Product code does not use dangerous calls outside one reviewed home | `quality/rules.json` bans, evaluated by `archtest` | Type-checker based analysis |
| Each home package pins its exported surface | `testlib.PinSurface` in the home's own test, and `archtest` requires those test files to be protected | Unit test plus protected-set test |
| Layers do not reach each other | `archtest`: `importViolations` over the whole in-repository import graph | Go test |
| No tolerated lists, baselines or failure-ignoring recipes | `archtest`: `nolists_test.go` | Go test with fixtures |
| The protected list is read whole or not at all | `judge.sh` (layout check) and `archtest`: `protected_test.go` | Shell code plus Go test |
| Committed generated code equals the generator's output | `generated` gate (`sqlc diff`) | Gate |
| Each package has at least 80% statement coverage | `covercheck` on the test report | Gate |
| No secret in any commit on any branch | `secrets` gate (`gitleaks`) | Gate |
| A test cannot pass without running | `archtest` bans (`skip`, `testmain-exit`, `test-assertion`, `empty-table`) | Type-checker based analysis |
| A change cannot alter the rules it is judged by | the judge: protected files taken from `main` | Judge, tested end to end |

Nothing here is enforced in the database. The data-layer-specific invariants (SQL only in generated queries, one driver import path, migration conventions) are enforced by the same gates and described in [the data layer architecture](data-layer.md).

## Failure modes

| Situation | What happens |
|---|---|
| A gate fails | `make check` reports it in the table and exits non-zero after running the remaining gates. The judge records the gate name from the exit status it observed and prints the end of that gate's output. Status `1`. |
| History cannot be trusted (shallow clone, replace refs, grafts, uncommitted changes, `main` not an ancestor) | The judge stops with a message and status `1`. |
| A change adds a symlink, a second makefile, a dot-file, a nested module or a `replace` directive | The judge refuses the input before running anything. Status `1`. |
| A test or generator in the change rewrites a protected file, replaces a gate tool, damages the module cache or leaves a process running | The post-run re-check turns the verdict into a failure with the reason. Status `1`, never `3` or `4`. |
| There is no sandbox (`bubblewrap`) | Status `0` and `1` still work. A request for approval (3 or 4) is refused with status `1`, because a surviving process could not be ruled out. |
| `main` has no judge yet (bootstrap) | The judge runs only the change's own gates and asks for approval. |
| The gates of `main` cannot run at all | `judge-e2e` fails first, because it runs the real judge on a fresh clone. |
| A hostile change tries to hide a failing test (a `-skip` in the Makefile, a new rule home, `* -diff` in `.gitattributes`, a recipe that restores the base files) | The end-to-end scenario `attack` expects status `4` and checks that each of those appears as an added line in the owner view. |

## Security considerations

- **Trust root.** The judge cannot protect the file that runs it. The build platform must take the pipeline file and `scripts/ci/judge.sh` from the target branch, fetch the full history including `origin/main`, read the exit status of the script directly, and treat 3 and 4 as requiring approval. These requirements are written out in [the gates reference](../gates.md).
- **Isolation.** With `bubblewrap` the run is read-only except for its own directories and caches, `/tmp` is private, there is no home directory, and every process dies with the run. The test PostgreSQL of a run is a throwaway container with a random password on a random loopback port, because a superuser can start programs (`COPY ... TO PROGRAM`).
- **Caches.** The run's build cache is a copy of a warm cache that only the trusted step writes, and is discarded with the run.
- **Network.** The judge does not unshare the network: module and tool downloads need it, so egress limits belong to the platform.
- **What the maintainer sees.** The owner view is computed from the two Git trees before any code of the change runs, in a scratch bare repository whose attributes reset every filter and diff driver. Every line from the change is printed through a sanitizer that makes control characters visible and prefixes the line with `| `.
- **Known open point.** The pipeline's `go` cache is keyed by `go.sum` with `fallback: latest`, and the `format` step saves it. A cache written by a pull request run can therefore seed a run on `main` until the platform keeps pull request caches out of other runs' restore set. The judge itself reads no pipeline cache. This is stated in [the gates reference](../gates.md).

## Scale characteristics

Only numbers that a test or a configuration file asserts are given here.

- Coverage floor: 80% statements for every package (`quality/rules.json`, read by `covercheck`).
- Pipeline timeouts: judge 40 minutes, tests 30 minutes, lint 20 minutes (`.launchway/pipeline.yaml`).
- Maximum process-kill passes after a run: five, 0.2 seconds apart (`reap` in `judge.sh`).

The suite is run in one pod. A comment in the pipeline file notes that it will be dealt into shards when it outgrows one pod; no sharding exists today.

## Design decisions

### D1. The standard is taken from `main`, not from the change

**Decision.** The judge builds a scratch tree whose protected files are the base's, and runs the base's `make check` over it.
**Alternatives.** (a) Run the change's own gates and rely on review of changes to gate files. (b) Run the change's gates and the base's gates and require both. (c) Sign the gate files.
**Why this one.** With (a) a change can weaken a gate and pass on its own terms. With (b) the change's own run still executes code the change controls with no comparison point. Signing (c) moves the trust problem to key custody and does not cover the scripts that run the gates. Taking the files from `main` gives a verdict the change cannot influence, and a change to the files becomes an explicit, reviewed event.

### D2. Status 4 exists

**Decision.** A change that extends the protected set and depends on the extension may fail the gates of `main`, because `main` lacks the new rule home. The maintainer may approve it despite the failing verdict, with the failing gates shown.
**Alternatives.** Require two merges (extend the rules, then use them). Allow any failing change with approval.
**Why this one.** Two merges are circular for a rule and its first user. Allowing any failing change would make approval a bypass. Status 4 is reachable only through a gate failure (not a refused input or a tampered run) with the change's own gates passing.

### D3. Rules match objects found by the type checker

**Decision.** The architecture tests load every package under each platform a file builds for and match what a name stands for.
**Alternatives.** A text search (`grep`) for banned names, or an analyzer plugin to the linter.
**Why this one.** Text search is bypassed by aliases, function values and embedded types. Rules in a linter plugin would live outside `quality/rules.json` and outside the protected comparison. Tests in Go can also carry fixtures that prove each rule bites.

### D4. No tolerated findings

**Decision.** Baselines, allow-lists, ignore files, suppression comments and failure-ignoring recipes are themselves refused by a gate.
**Alternatives.** A baseline of known findings that may shrink but not grow.
**Why this one.** A baseline is a list that someone must maintain and that a change can edit. Fixing the rule for everyone keeps one standard.

### D5. One set of gates for laptop, pipeline and judge

**Decision.** `make check`, the pipeline and the judge take the gate list from `GATES` (the judge through `make gates`).
**Why this one.** A second list drifts. A test in `tools/archtest` fails when there is more than one.

## Related

- [Internals](../internals/quality-gates.md)
- [The gate reference](../gates.md)
- [Data layer architecture](data-layer.md), [tenancy architecture](tenancy.md)
