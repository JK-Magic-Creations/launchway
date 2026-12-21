---
title: "Gates"
level: architecture
status: exists
question: "What are the gates, and how do laptop, pipeline and judge share them?"
---

# Gates

**Question.** What are the gates, and how do laptop, pipeline and judge share them?

**Up:** [Developing Launchway](../index.md)  
**Down:** [Architecture tests](./archtest.md) · [The judge](judge.md) · [Rules](../rules.md) · [Make targets](../make-targets.md)

## Problem and scope

A repository that states its checks in three places lets the places drift: the laptop passes a change that the pipeline refuses, or the pipeline skips a check the laptop runs. This page describes the definition that prevents it: one list of gates, run by three callers.

In scope: the gates of `main`, the files that define them, and the tests that hold the definition together. The verdict of the judge is in [The judge](judge.md). The gates for the web application are in [Web gates](web-gates.md). Every gate with its command and what it refuses is in [Gates reference](../../gates.md).

Callers: a person runs `make check`; each pipeline step runs one or more gate targets, and together the steps run every gate in `GATES`; the judge runs `make gates` and then each gate in turn.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| DEV-G1 | `make check`, `make gates` and the judge use one list, `GATES`; `make check` runs only `sh scripts/check.sh $(GATES)` and the judge reads its list from `make gates`. | gate `arch` | `TestTheJudgeAndMakeCheckRunTheSameListOfGates` (`tools/archtest/gatelist_test.go`) |
| DEV-G2 | The pipeline runs every gate and no other target; a step runs only `make` targets and the environment script; the `test` step waits for every gate step, which is every step but `judge`; no key lets a step fail quietly; every image is pinned by digest; every tool version is exact. | gate `arch` | `TestPipelineMatchesTheMakefileInRepository` (`tools/archtest/pipeline_test.go`) |
| DEV-G3 | Every ban in `quality/rules.json` has a fixture that it refuses. | gate `arch` | `TestEveryRuleHasAFixtureThatIsRefused` (`tools/archtest/bans_bite_test.go`) |
| DEV-G4 | No file, setting or command makes a finding tolerated: no baseline, allow-list, ignore or exemption file, no `\|\| true`, no `set +e`, no disabled shell check, no unknown key in the rules file or the lint configuration. | gate `arch` | `TestNoToleratedListsInRepository` (`tools/archtest/nolists_test.go`), `TestRulesFileRefusesTolerance` (`tools/archtest/rules_test.go`) |
| DEV-G5 | Each helper home pins its exported surface in a test, and each such test file is a protected path. | gate `arch`, gate `test` | `TestSurfaceIsPinned` in each of `kernel/clock`, `kernel/httpclient`, `kernel/invariant`, `kernel/proc`, `kernel/spawn`, `kernel/wait`; `TestProtectedSetHoldsInRepository` (`tools/archtest/protected_test.go`) |
| DEV-G6 | No package has statement coverage below `coverage_floor` of `quality/rules.json`; a package whose tests pass and print no coverage line fails. | gate `test`, gate `arch` | `TestCheck`, `TestRunRefusesBelowTheFloor` (`tools/covercheck`) |
| DEV-G7 | The committed query code equals what `sqlc` generates from the query files, and the call tables of the wall suite equal what `tools/walltable` writes. | gate `generated` | `TestGeneratedGateAcceptsCurrentCodeAndRefusesStaleCode` (`tools/gates/generated_test.go`) |
| DEV-G8 | The scan for secrets covers every branch of the history and honors no ignore file, baseline or allow comment. | gate `secrets` | `TestSecretGateScansEveryBranch`, `TestSecretGateIgnoresEverythingTheRepositoryMightSayAboutItself` (`tools/gates/security_test.go`) |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The list | `Makefile` (`GATES`) | Names each gate once, in run order. |
| The runner | `scripts/check.sh` | Runs each gate as `make GATE`, continues after a failure, prints a table of results and times. |
| The recipes | `scripts/quality/`, `scripts/security/` | One script per gate that needs more than one command. |
| The rules | `quality/rules.json` | Bans, protected paths, permitted licenses, layers, coverage floor, migration rules. |
| The architecture tests | `tools/archtest` | Go tests that read the repository and refuse a violation; run by `arch`. |
| The gate tools | `tools/covercheck`, `tools/doccheck`, `tools/lintfilter`, `tools/protect`, `tools/walltable` | Binaries built once into `bin/tools/bin`; a gate runs the binary. |
| The migration check | `tools/migcheck` | Runs inside `arch`; described in [Migration check](../migration-check.md). |
| The pipeline | `.launchway/pipeline.yaml` | One step per group of gates, and a first step that runs the judge. |
| The judge | `scripts/ci/judge.sh` | Runs the gates of `main` over a change; see [The judge](judge.md). |

```mermaid
%% alt: One Makefile list feeds the laptop, the judge and the pipeline, and tests refuse a second list or a different pipeline.
flowchart LR
  M["Makefile GATES"] -- "make check runs it" --> L["make check"]
  M -- "make gates prints it" --> J["scripts/ci/judge.sh"]
  M -- "steps run its targets" --> P[".launchway/pipeline.yaml"]
  A["tools/archtest"] -. "refuses a second list (DEV-G1)" .-> M
  A -. "refuses a pipeline that differs (DEV-G2)" .-> P
  R["quality/rules.json"] -- "bans, floor, layers" --> A
  R -- "protected list" --> J
```

*Figure: three callers share one list of gates, and a test in `tools/archtest` fails when a second list or a different pipeline appears.*

## Mechanism

```mermaid
%% alt: make check runs every gate even after a failure and then prints a table and one exit status.
sequenceDiagram
  participant D as person or step
  participant K as scripts/check.sh
  participant G as make GATE
  participant T as gate tool
  D->>K: make check (tools first)
  loop each name in GATES
    K->>G: make --no-print-directory GATE
    G->>T: recipe commands
    T-->>G: exit status
    G-->>K: exit status
  end
  K-->>D: table of results and times, status 1 if any gate failed
```

*Figure: a failed gate does not stop the run, so one run shows every failing gate.*

1. `make check` depends on `tools`, which installs the pinned tools into `bin/tools` and builds the gate tools (`GATE_TOOLS` in the `Makefile`).
2. The recipe is `sh scripts/check.sh $(GATES)`.
3. `scripts/check.sh` creates a result file and exports its path as `GATE_RESULT_FILE`.
4. For each gate it runs `make --no-print-directory GATE`, records the status and the seconds taken.
5. A gate may write `skipped` into `GATE_RESULT_FILE`; the table then shows `skipped` instead of `ok`. A gate that fails is never shown as skipped.
6. After the last gate the script prints one table and exits 1 when any gate failed, naming the failed gates on standard error.

The gates are, in run order: `fmt`, `vet`, `tidy`, `generated`, `arch`, `lint`, `lint-shell`, `docs`, `vulncheck`, `licenses`, `secrets`, the web gates, `test`. The daily gates `judge-e2e` and `real-store` are in their own list (`DAILY_GATES`) and run once a day on `main` through `make daily`, not on a change (`TestTheDailyGateIsNotInThePerChangeList`). Before `test` come the nine [web gates](web-gates.md) `web-format`, `web-lint`, `web-types`, `web-unused`, `web-design`, `web-test`, `web-build`, `web-dependencies` and `web-audit`. The browser gate `web-e2e` is in its own list (`BROWSER_GATES`): the pipeline runs it on every change in a step of its own image, and `make check-browser` runs it locally. In development, the `docs-current` gate follows `docs`.

| Gate in development | Branch | Refuses |
|---|---|---|
| `docs-current` | `docs-current` | A change to the code of an area that changes none of the area's pages in content; a maturity that differs between the status page, the other tables and the tree; an identifier in a code span of an internals page that does not occur in the repository; a roadmap row that differs from the status page. |

## Data model

None. The gates keep no state between runs. Their inputs are files in the repository:

| Input | Read by |
|---|---|
| `quality/rules.json` | `arch`, `test` (coverage floor), `licenses`, `lint` (generated-file list), the judge (protected list) |
| `.golangci.yml` | `lint`; its schema is closed (`ParseLint` in `tools/protect/check/lint.go`) |
| `sqlc.yaml` | `generated`; a key that names a plugin is refused |
| `quality/gitleaks.toml` | `secrets`; it may only extend the built-in rules |
| `tools/toolchain.pins` | the judge |

## Failure modes

| Situation | What happens | Message | Test |
|---|---|---|---|
| A gate fails | The other gates still run; the run exits 1. | `make check: FAILED:` and the gate names | `TestCheckRunsEveryGateAndFailsIfOneFails` (`tools/gates/check_test.go`) |
| A gate has nothing to check (no Go file, no Markdown file, no script) | The gate fails; it does not pass by seeing nothing. | `go-hygiene: no Go files found`, `spell: no Markdown files found`, `lint-shell: no scripts found` | `TestFormatGateRefusesAnEmptyTree`, `TestSpellingGateRefusesMisspellings` |
| `sqlc.yaml` names a plugin | `generated` fails before `sqlc` runs. | `generated: sqlc.yaml names a plugin` | `TestGeneratedGateRefusesAConfigurationThatNamesAPlugin` |
| The checkout is shallow | `secrets` fails. | `secrets: this checkout is shallow; fetch the full history` | `TestSecretGateRefusesAShallowCheckout` |
| A file that could silence the scan exists | `secrets` fails. | `secrets: these files could silence the scan` | `TestSecretGateIgnoresEverythingTheRepositoryMightSayAboutItself` |
| The lint tool is absent | `lint` fails. | `lint: lintfilter (the gate tool built by make tools) is needed` | `TestLintGateRefusesAnAbsentTool` |
| Tests pass and print no coverage line | `test` fails for that package. | `its tests passed but printed no coverage line` | `TestCheck` |
| A second list of gates, or a pipeline that differs | `arch` fails. | the finding names the line | `TestGateListCheckRefusesASecondList`, `TestPipelineCheckRefusesDrift` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Statement coverage floor, every package | 80 percent | `coverage_floor` in `quality/rules.json` |
| Permitted licenses | `Apache-2.0`, `BSD-2-Clause`, `BSD-3-Clause`, `MIT`, `ISC`, `MPL-2.0`, `Unlicense`, `0BSD` | `licenses` in `quality/rules.json` |
| Cyclomatic complexity of a function | 15 | `gocyclo.min-complexity` in `.golangci.yml` |
| Function length | 70 lines and 45 statements | `funlen` in `.golangci.yml` |
| Duplicate-code threshold | 100 tokens | `dupl.threshold` in `.golangci.yml` |
| Memory limit of `govulncheck` | 3 GiB | `scripts/security/vulncheck.sh` |
| Step timeouts | `judge` 40m, `format` 10m, `generated` 10m, `architecture` 10m, `lint` 20m, `shell` 10m, `docs` 10m, `dependencies` 20m, `secrets` 15m, `test` 30m | `timeout` of each step in `.launchway/pipeline.yaml` |

## Trade-offs

**One list for three callers.**
Rejected: a pipeline defined apart from the `Makefile`.
Why: two definitions drift, and the drift is found when a change passes on one and fails on the other.
Cost: a pipeline step can run only `make` targets and the environment script, so a check that needs another command becomes a target first.

**No tolerated findings.**
Rejected: a baseline of existing findings that the gates ignore.
Why: a list that the gate reads is a list the change under test can extend (DEV-G4).
Cost: a rule that is wrong blocks every change until the rule or its tool is fixed.

**Exact tool versions.**
Rejected: tools installed at a moving version.
Why: a gate that changes when a tool releases gives a different verdict for the same change.
Cost: raising a version is a change to the `Makefile`, which is a protected path.

**Gate tools built once, run as binaries.**
Rejected: `go run` of a repository tool at each gate.
Why: a binary compiled from a build cache that the tests of the same run could have written is not the tool that the review covered.
Cost: the tool stamp is keyed by the hash of `tools/` and by the toolchain, so any edit under `tools/` rebuilds all gate tools.

**Architecture rules as Go tests over typed syntax.**
Rejected: text search over source files.
Why: a rule matches the object a name stands for, so an alias, a method value or an embedded field is refused like a call. See [Architecture tests](./archtest.md).
Cost: `arch` loads every package under each platform a file needs, needs a C compiler for the migration check and a throwaway PostgreSQL, and takes minutes.

## Verification

| Held by | Kind | What it proves |
|---|---|---|
| `tools/archtest` | tests on the repository and on fixture trees | the rules hold on the tree; each rule refuses its fixture |
| `tools/gates` | integration tests that run the real scripts on fixture repositories | each gate refuses a violation and accepts compliant input |
| `tools/covercheck`, `tools/doccheck`, `tools/lintfilter`, `tools/protect` | unit tests | each tool refuses what it names |

Not tested: the pipeline file on a real runner. The tests compare the file with the `Makefile`; they do not start a pipeline.

## Known limits

- A defect that no rule names passes every gate. A rule is added by [adding a rule or a gate](../../development/add-a-rule-or-gate.md).
- The `environment` rule's only home is `internal/testlib`. There is no configuration package yet, so no product code may read the environment.
- `lint` does not apply the duplicate-code linter to a file on the generated-files list of `quality/rules.json`, matched by exact path. Every other linter still judges those files.
- A package whose every `.go` file is on the generated-files list is exempt from the coverage floor. One hand-written file, a test file included, brings the floor back.
- The gates do not restrict the network of a run. See [Judge threat model](judge-threat-model.md).
