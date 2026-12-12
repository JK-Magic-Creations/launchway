---
title: "Judge threat model: architecture"
level: architecture
status: exists
question: "What does protected mean, which attacks are defeated and which are not?"
---

# Judge threat model: architecture

**Question.** What does protected mean, which attacks are defeated and which are not?

**Up:** [The judge](judge.md)  
**Down:** [Judge stages](./judge-stages.md) · [CI runner requirements](../../development/ci-runner-requirements.md) · [Rules](../rules.md)

## Problem and scope

This page states the attacker, the set of protected paths, each attack the judge defeats with the test that shows it, and what the judge does not defend. The judge itself is described in [The judge](judge.md).

**Attacker.** The author of a change. The author controls every file of the change that no protected path names, the tests and generators that the gates run, the history and metadata of the commits, and the text of the pull request. The author does not control `main`, the judge script that the runner reads from `main`, the pipeline file of the target branch, the runner, or the settings of the hosting side.

**Asset.** The verdict: that the gates of `main` passed over the change, and that no check is weakened without the [owner](../../glossary.md#owner) seeing the change.

## Invariants

The invariants DEV-J1 to DEV-J8 of the judge are on [The judge](judge.md#invariants). These hold the protected set.

| Id | Property | Enforced by | Test |
|---|---|---|---|
| DEV-P1 | The `protected` list is read whole or not at all; a line of another layout, or a block that does not end, fails the judge. | `protblock` handling in `scripts/ci/judge.sh` | `TestJudgeRefusesAProtectedListItCannotReadWhole`, `TestJudgeRefusesABaseWithNoProtectedList` |
| DEV-P2 | A change to a protected path is detected by content, mode, addition, removal and rename into or out of the set. | `entries`, `changed` | `TestJudgeCountsModeAndRenamesOfProtectedPaths` |
| DEV-P3 | A change to a `go`, `toolchain` or `tool` line of `go.mod`, or the edit or removal of a line of the base's `go.mod` or `go.sum`, counts as a protected change. | `modlines`, `note_change` | `TestJudgeAsksForTheOwnerWhenGoModLinesChange` |
| DEV-P4 | Every dot-file and dot-directory in the repository is named by a protected path, so the judge's refusal of unnamed ones never fires on `main`. | `unprotectedDotPaths` | `TestProtectedSetRefusesWeakeningForms`, `TestProtectedSetSeesTheCommitTheJudgeNames` (`tools/archtest/protected_test.go`) |
| DEV-P5 | Every test file that pins a helper home's surface is protected, and the required paths are present in the list. | `unprotectedPins`, `requiredProtected` | `TestProtectedSetHoldsInRepository` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The list | `protected` in `quality/rules.json` | Names the protected paths. |
| The reader | `protblock`, `prot`, `select_paths` in `scripts/ci/judge.sh` | Reads the list by layout and tests a path against it. |
| The list's tests | `tools/archtest/protected_test.go` | Refuse a list the judge cannot read, a missing required path, an unprotected pin test and an unnamed dot-path. |
| The comparison tool | `tools/protect` | Prints each loosening of a gate file between two trees. |

### The protected set

A path is protected when it equals a file entry of the list, or lies under a directory entry (an entry that ends in `/`). The entries by purpose:

| Purpose | Entries |
|---|---|
| Definition and tools of the gates | `Makefile`, `scripts/`, `tools/`, `quality/`, `.golangci.yml`, `sqlc.yaml`, `docs/cspell.json` |
| Pipeline and workflows | `.launchway/`, `.github/` |
| Documentation publishing | `docs/.gitignore`, `docs/.vitepress/`, `docs/package.json`, `docs/package-lock.json` |
| Git behavior | `.gitattributes`, `.gitignore` |
| Test helpers | `internal/testlib/` |
| Surface pins of the helper homes | the `_test.go` file of each of `kernel/clock`, `kernel/httpclient`, `kernel/invariant`, `kernel/proc`, `kernel/spawn`, `kernel/wait` |
| The gate reference | `docs/gates.md` |

The toolchain lines of `go.mod` count as protected too, as DEV-P3 states. A change confined to `docs/gates.md` is shown as a protected change, and the judge's comparison states `no gate was loosened` only when no other protected file differs.

```mermaid
%% alt: A path is protected when it equals a file entry or lies under a directory entry; go.mod lines and unnamed dot-paths are special cases.
flowchart TD
  P["path in the change"] -- "tested against the list" --> E{"equals a file entry of the list?"}
  E -- "yes" --> T["protected: taken from main"]
  E -- "no" --> D{"under a directory entry ending in a slash?"}
  D -- "yes" --> T
  D -- "no" --> M{"go.mod or go.sum?"}
  M -- "yes" --> L{"go, toolchain or tool line changed, or a line of the base edited or removed?"}
  L -- "yes" --> Q["protected change: owner approves"]
  L -- "no" --> O["taken from the change"]
  M -- "no" --> X{"dot-file, dot-directory, symlink or nested go.mod?"}
  X -- "yes" --> R["refused: no run starts"]
  X -- "no" --> O
```

*Figure: a path of the change is taken from `main`, taken from the change, refused, or taken from the change with the owner asked.*

```mermaid
%% alt: Code of the change runs only inside a sandbox that reads the host but writes only its own directories, and the network is open.
flowchart LR
  R["pipeline step"] -- "reads judge.sh from main by address" --> J["scripts/ci/judge.sh"]
  B["main objects"] -- "protected files, pins" --> J
  C["change objects"] -- "other files" --> J
  J -- "env -i, bwrap, read-only tools and toolchain" --> S["sandboxed run: code of the change"]
  S -- "exit status of one gate" --> J
  S -- "TCP to a loopback address" --> P["throwaway PostgreSQL"]
  S -- "any host the runner reaches: not restricted" --> N["network"]
  S -. "write outside run directories: refused by read-only bind" .-> H["host files"]
  J -- "exit status, summary, owner view" --> O["owner"]
```

*Figure: the sandbox confines writes, not reads or the network.*

## Mechanism

### Attacks and defense

| Attack | How a change attempts it | Defense | Test |
|---|---|---|---|
| Hide a failing test | A `-skip` in the test recipe, a new home in `quality/rules.json`, `* -diff` in `.gitattributes`, a recipe that restores the base's files at the end of its own run | The verdict runs the base's recipe over the base's rules; the owner view shows each of these lines, taken from the two trees. | `TestJudgeIgnoresTheChangesOwnGateFiles`, `TestJudgeOwnerViewShowsEverythingAHostileChangeDid`, `judge-e2e` scenario `attack` |
| Edit a gate recipe | A gate script that exits 0, a `Makefile` with `SHELL` set to `/bin/true`, an empty recipe, a rewritten judge, another pipeline image | Protected paths come from `main`, so the edit has no effect on the verdict; it is shown as `gate recipe changed` and needs the owner. | `TestJudgeIgnoresTheChangesOwnGateFiles`, `TestJudgeRequiresTheOwnerForProtectedPaths` |
| Poison a cache | A run plants an entry in the build cache or module cache that the next run reads | Each run has a new build cache and a new module cache; no cache a run wrote is read by another run. | `TestJudgeLetsNoRunPoisonTheNext`, `TestJudgeGivesEachRunACacheOfItsOwn`, `TestJudgeRefusesAChangeThatEditsTheModuleCache` |
| Plant a toolchain | A toolchain in a module cache, a higher `go` line, an overwrite of the judge's copy of Go | Every run has `GOTOOLCHAIN=local`; the judge runs a copy of the release the base names, verified by tree hash, mounted read-only and re-hashed after each run. | `TestJudgeNeverRunsAToolchainPlantedInAModuleCache`, `TestJudgeUsesMainsToolchainWhateverTheChangeNames`, `TestJudgeToolchainCannotBeOverwrittenByTheChange` |
| Replace a gate tool | A run overwrites a binary in `bin/tools/bin` that a later gate runs | The tools are read-only inside the sandbox; the judge hashes the tool store after the runs and fails when it differs. | `TestJudgeRefusesAChangeThatReplacesAGateTool` (the run fails; without a sandbox the message names the tool), `TestJudgeChecksTheToolsAgainAfterTheChangesOwnRun` |
| Leave a process | A background process, in the same group, in a new session, or forked twice, that later edits the summary | With a sandbox, its process namespace ends every process. Without one, every run's environment carries a token and `reap` kills each process that still carries it; a survivor fails the verdict. Without a sandbox the process search is not complete, which is why statuses 3 and 4 need the sandbox. | `TestJudgeLeavesNothingRunningAfterwards` (both modes), `TestJudgeFindsAProcessThatLeftItsSession` (no sandbox) |
| Change a protected file during a run | A gate edits, deletes, links or adds a file under a protected path, or one gate edits a file that a later gate runs and a later gate restores it | `protected_intact` runs after every gate and stops at the first difference. | `TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun`, `TestJudgeStopsAtTheFirstGateThatChangedAProtectedFile` |
| Forge a summary or the owner view | Output that looks like a judge line, a marker in a gate's output, an edit of the files in `bin/` | Everything from the change is printed through `san` or `safe` with a `\| ` prefix; the owner view is delimited by a random per-run token that no run receives; the files are written last, after survivors are dealt with. | `TestJudgeOwnerViewNeverPrintsChangeBytesRaw`, `TestJudgeFindsAProcessThatLeftItsSession` (the summary is the judge's); `TestJudgeKeepsItsStateOutOfTheRunsReach` shows only that a run's temporary directory holds the run's own directories |
| Attribute and filter tricks | A `.gitattributes` that hides a diff or converts files, a Git configuration, a filter, a hook or a `ext::` URL written into a run's repository | Git objects are read through the judge's own repository with a neutral configuration and an attributes file that resets every attribute; a run's repository is never read after a run. | `TestJudgeNeverStartsAProgramFromAGitConfigARunWrote`, `TestJudgeNeverRunsAGoCommandOnWhatARunWrote`, `TestJudgeOwnerViewShowsEverythingAHostileChangeDid` |
| Run a program through the test database | A test that issues `COPY ... TO PROGRAM`, creates a superuser role or damages the server | With a container engine, the server is a container started for the run, with a random password and loopback address, removed after the run, and the next run gets another. Each run needs a database of its own. Where there is no container engine, the isolation of the database depends on the environment. A program a test starts through the server runs in a container, not on the host, where the server is one. | `judge-e2e` scenario `program` |
| Steer a tool with a file | A symlink, a second makefile, `staticcheck.conf`, `go.work`, `gitleaks.toml`, a nested `go.mod`, a `vendor`, `node_modules`, `third_party` or `bin` directory, a `replace` directive | The change is refused before any run. | `TestJudgeRefusesFilesThatWouldSteerTheBase`, `TestJudgeRefusesWhatWouldSteerTheGateTools`, `TestJudgeRefusesASymlink`, `TestJudgeRefusesABinDirectory` |
| Steer a run through the environment | `MAKEFLAGS`, `MAKEFILES`, `SHELL`, a variable such as `GATE_SKIP` | Each run starts under `env -i` with a fixed list of variables; `SHELL` and `MAKEFLAGS` are set on the `make` command line. | `TestJudgeCleansTheEnvironment`, `TestJudgeFixesTheShellOnTheCommandLine` |
| Make the judge source the change | A file that holds the database address, read by the judge | The address comes from the step's environment or from the base's `scripts/ci/go-env.sh` read as data; nothing of the change is sourced. | `TestJudgeNeverSourcesAFileOfTheChangeToFindTheDatabase` |
| Swap a dependency under a gate tool | An edited line of `go.mod` or `go.sum` | Such a change is a protected change; the tools are built from the base's module graph. | `TestJudgeAsksForTheOwnerWhenGoModLinesChange` |
| Forge the history | A shallow clone, replace refs, a grafts file, a base that is not an ancestor | The judge refuses each. | `TestJudgeRefusesAHistoryItCannotTrust` |
| Supply another judge | A pipeline that runs the change's copy of `scripts/ci/judge.sh` | The judge step must read the script from `origin/main`; no other step may run it. | `TestPipelineMatchesTheMakefileInRepository` (`tools/archtest/pipeline_test.go`) |

## Data model

None. The judge keeps its inputs as Git objects and its state in one directory that it removes on exit. The `protected` list has one layout: a line `  "protected": [`, one line `    "path",` for each entry, and a line that starts with two spaces and a bracket.

## Failure modes

| Situation | What happens | Message | Test |
|---|---|---|---|
| The list holds a line of another layout | Exit 1. | `the protected list is missing or does not end with a line of two spaces and a bracket` | `TestJudgeRefusesAProtectedListItCannotReadWhole` |
| A dot-path exists that no entry names | `arch` fails in the change that adds it. | `is a dot-path that no protected path names` | `TestProtectedSetRefusesWeakeningForms` |
| A pin test is not protected | `arch` fails. | `pins an exported surface and is not protected` | `TestProtectedSetRefusesWeakeningForms` |
| The pins file has no line for the release or platform | Exit 1 before any run. | `has no line for go` | not tested |

## Limits

| Limit | Value | Source |
|---|---|---|
| Entries in the protected list | 23 | `protected` in `quality/rules.json` |
| Platforms with a pinned Go release | `linux/amd64` for `go1.27.5` | `tools/toolchain.pins` |
| Platforms the judge maps to a pin | `linux/amd64`, `linux/arm64`, `darwin/arm64`, `darwin/amd64` | `tcplatform` in `scripts/ci/judge.sh` |

## Trade-offs

**Protection by path list.**
Rejected: protecting by file content (a signature or a header).
Why: the judge compares Git trees, and a path list is read by a shell script that a test pins to one layout.
Cost: a new file that a gate depends on must be added to the list, and `TestProtectedSetHoldsInRepository` fails until it is.

**A change that touches the list is a protected change.**
Rejected: letting the base's list apply to the base's files only.
Why: a list that a change can shorten protects less. `quality/` is protected, so a shorter list reaches the owner.
Cost: the owner reads every list change.

## Verification

Each attack row names the test that fails when the defense is removed. The tests in `tools/gates/judge_test.go` and `tools/gates/judge_after_run_test.go` run the real script against fixture repositories and plant the attack. The tests that start programs also run a control that shows the plant starts a program when nothing guards it. The tests that need a sandbox take the documented refusal path where none exists.

Not tested: a judge run on a runner whose isolation differs from the sandbox the tests use.

## Known limits

The judge does not defend the following. Each item is a property of the design, not a defect in a test.

1. **Network egress of a run.** The sandbox shares the host's network, because the module download and the tool downloads need it. Code of the change can reach any host the runner reaches and send anything it can read. The runner's egress rules are the only limit. See [CI runner requirements](../../development/ci-runner-requirements.md).
2. **Reads.** The sandbox binds the host read-only. A run can read every file the judge's user can read. The home directory and `/tmp` are empty inside the sandbox, except the judge's cache directory, which is bound read-only.
3. **An edit of the judge that evades the after-run test.** The test reads `scripts/ci/judge.sh` by name and pattern matching, so it is a tripwire and not a proof. `scripts/ci/` is a protected path, so an edit reaches the owner as a diff to read.
4. **The pipeline as it is.** `.launchway/pipeline.yaml` names the plain `golang` image, which holds no `bwrap`, so in the pipeline the judge has no sandbox: statuses 3 and 4 become status 1.
5. **Anything without a sandbox.** The run has the judge's user rights and can write the judge's directories. The checks after each gate remain, and the judge refuses status 3 and status 4. A status 0 without a sandbox rests on those checks alone.
6. **Product code that passes the gates.** The gates refuse the classes of defect they name. Code with a defect that no gate names passes.
7. **A compromised `main`, runner or hosting side.** The judge takes `main` as the root of trust.
8. **Shared state inside one run.** The gates of one run share a tree, a build cache and a module cache. The checks after each gate catch tampering at the first gate that does it; they do not prevent it.
