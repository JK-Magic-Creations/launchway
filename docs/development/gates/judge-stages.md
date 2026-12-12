---
title: "Judge stages: internals"
level: internals
status: exists
question: "What does each stage of the judge do, and which stage defends which threat?"
---

# Judge stages: internals

**Question.** What does each stage of the judge do, and which stage defends which threat?

**Up:** [The judge](./judge.md)  
**Down:** [Gates reference](../../gates.md) · [Make targets](../make-targets.md)

`scripts/ci/judge.sh` is one POSIX shell script that runs under `sh`. A test runs it under `dash` where the machine has it. Terms are defined in [The judge](./judge.md#problem-and-scope); attacks are in [Judge threat model](./judge-threat-model.md#attacks-and-defense).

## Code map

| Stage | Function or section in `scripts/ci/judge.sh` | Defends |
|---|---|---|
| 1. History | section `1. history that can be trusted` | forged or rewritten history |
| 2. State | `cleanup`, `g`, `gn`, the state directory | a run reaching the judge's variables or repository |
| 3. Protected set | `select_paths`, `lstree`, `entries` | a shortened or misread list |
| 4. Changed paths | `note_change`, `modlines` | an unseen change to a gate file |
| 5. Owner view | `owner_view` | a change that hides itself from the [owner](../../glossary.md#owner) |
| 6. Toolchain | `tc_print`, `tc_check` | a planted or swapped Go |
| 7. Isolation | `isolate`, `holders`, `reap`, `clean_run` | processes and environment of a run |
| 8. Trusted step | `trusted_step`, `manifest` | a replaced gate tool, a poisoned cache |
| 9. Scratch tree | section `2. the scratch tree`, `checkout`, `index_of` | files that steer a tool |
| 10. Verdict run | `fresh_run`, `pg_up`, `run_gates`, `run_gates_in`, `protected_intact`, `modules_verify` | edits of protected files during a run, the database as a way out |
| 11. Outcome | section `4. a change to a protected path`, `show_comparison`, `need_sandbox`, `print_owner_view`, `finish` | a forged verdict or summary, an approval without isolation |

| Other file | Role |
|---|---|
| `scripts/ci/toolchain.sh` | `print` gives the toolchain name from `go.mod` (`local` when `LAUNCHWAY_JUDGE=1`); `check` verifies it. |
| `tools/toolchain.pins` | Per release and platform: archive SHA-256 and tree hash. |
| `scripts/ci/go-env.sh` | The Go environment of a pipeline step, including the default database address. |
| `scripts/ci/test-postgres.sh` | The database of a pipeline step. |
| `scripts/ci/judge-e2e.sh` | The six end-to-end scenarios. |
| `tools/protect` | The comparison tool. |

## Algorithm

```mermaid
%% alt: The judge passes through eleven stages; a refusal at the history, protected-set, toolchain or scratch-tree stage ends the run before any code of the change runs.
flowchart TD
  A["1 history"] -- "checked" --> B{"trustworthy?"}
  B -- "no" --> X1["exit 1"]
  B -- "yes" --> C["3 to 6: protected set, changes, owner view, toolchain"]
  C -- "list and toolchain read" --> D{"base has a judge? (decided in stage 1)"}
  D -- "no: bootstrap" --> E["8 trusted step from the change"]
  D -- "yes" --> F["9 scratch tree"]
  F -- "inputs checked" --> G{"refused input?"}
  G -- "yes" --> H["verdict fail, integrity"]
  G -- "no" --> I["8 trusted step, 10 verdict run"]
  I -- "statuses and checks" --> J["11 outcome"]
  H -- "no own run" --> J
  E -- "own run only" --> J
  J -- "finish" --> K["exit 0, 1, 3 or 4"]
```

*Figure: every refusal before the verdict run happens before any code of the change runs.*

Arguments: the single argument is the base reference. It must be `refs/heads/main` or match `refs/remotes/*/main`. The option `--protected-changed` runs the probe: it prints `changed` or `unchanged` for the protected paths against the merge base and exits 0.

### 1. History

1. Refuse a shallow repository, any `refs/replace`, and any grafts file.
2. Resolve the base and `HEAD`.
3. Refuse uncommitted changes to tracked files, and a base that is not an ancestor of `HEAD`.
4. If the base has no `scripts/ci/judge.sh`, set `bootstrap=yes` and print `BOOTSTRAP:`; the rules then come from `HEAD`.

### 2. State

1. Make the state directory under `${HOME}/.cache/launchway-judge` (the judge stops with a message when `HOME` is not set), and a trap that removes the directories of the judge and of the runs on exit and on a signal.
2. Create a bare repository in the state directory (`judge.git`) and fetch the base and head into it. Every Git command goes through `g` (neutral configuration, the judge's repository) or `gn` (no repository), and an attributes file resets every attribute.
3. Draw two random tokens: `judgetoken` for processes and `viewtoken` for the owner view.

### 3. Protected set

1. Read the `protected` block from the base's `quality/rules.json` by layout: the line `  "protected": [`, lines `    "path",`, and a closing line. Any other line fails the judge.
2. Refuse a path that holds a newline.
3. `entries` lists the base's files under the protected paths with mode and object name, sorted. `select_paths protected` and `select_paths other` split a tree listing in two.

### 4. Changed paths

1. Compare the sorted lists of the base and the head: any difference of mode, object, addition or removal is a changed protected path (`note_change`).
2. A `go`, `toolchain` or `tool` line difference in `go.mod`, and any edited or removed base line of `go.mod` or `go.sum`, is a change.
3. In probe mode the judge prints the result and stops here.

### 5. Owner view

Before anything of the change runs, compute from the two trees with `diff -M --raw --patch` the full diff of the protected paths, the number of its lines, and the line diff of `quality/rules.json`. Hold them in variables. They are printed by `print_owner_view` and written to `bin/judge-owner-view.diff`.

### 6. Toolchain

1. Read the release from the `go` line of the base's `go.mod`, and the pin line of `tools/toolchain.pins` for that release and platform: archive SHA-256 and tree hash.
2. Copy the host's Go tree to `goroot` in the state directory. If `tc_print`, which hashes every file and link of a tree, gives the pinned tree hash, use the copy. Otherwise fetch the archive from the Go release site into `toolchain-dl` of the judge's cache, which keys it by file name, check the archive hash, unpack it into `goroot`, and check the tree hash. A mismatch is a failure.
3. Run the copy once to check that it reports the release. Mount the copy read-only into every run.
4. `tc_check` hashes the copy again after every run.

### 7. Isolation

1. Probe the sandbox: `bwrap --ro-bind / / --unshare-pid --proc /proc --dev /dev true`. `JUDGE_SANDBOX=none` forces the other mode.
2. With the sandbox, `isolate` runs a command under `bwrap` with `--die-with-parent --new-session --unshare-pid --unshare-ipc --unshare-uts`, the host read-only, `/tmp` and the home directory empty, and only the run's directories writable.
3. Without it, run the command under `setsid` and kill its process group. Pause 0.3 second, wait up to 10 times 0.1 second for holders to leave, then call `reap`.
4. `clean_run` starts every command with `/usr/bin/env -i` and a fixed list. The list holds `PATH`, a home and a temporary directory of the run, `GOCACHE`, `GOMODCACHE` and `GOROOT`. It holds `GOTOOLCHAIN=local`, `GOENV=off`, `GOWORK=off` and `GOVCS=*:off`. It limits the Git protocols to `https`, and adds `file` inside the sandbox. It turns off the system and global Git configuration and sets `LAUNCHWAY_JUDGE=1`. Inside the sandbox it adds `JUDGE_COMMIT`, `JUDGE_RUN_TOKEN` (the judge's token and a random suffix) and the database address. The proxy and certificate variables of the judge's own environment pass through when set.
5. `reap` reads `/proc/*/environ` for the token, kills each holder, retries up to 5 times, and records survivors in the state directory.

### 8. Trusted step

Run once, from the base's tree (from `HEAD` in a bootstrap), before the first judged run.

1. Check out the rules revision into a directory made from Git objects.
2. If its `Makefile` has a `tools` target, build the gate tools into a store keyed by the toolchain, the hashes of `Makefile`, `scripts`, `tools` and `go.mod`. Build beside the store and move it into place whole, so two judges never share a half-built store.
3. Build `protect` from the base's source if the `Makefile` did not.
4. Read the gate list from `make gates`; each name must contain only letters, digits, underscore, hyphen and spaces.
5. Run `make warm` to fill a build cache keyed by `go.mod` and `go.sum`.
6. Record a manifest of the tool store: the SHA-256 of every file and link.

### 9. Scratch tree

1. List the head's files that no protected path names.
2. Refuse the first of these. A symlink or submodule. A second makefile. `staticcheck.conf`, `go.work`, `go.work.sum` or `gitleaks.toml`. A `go.mod` or `go.sum` below the root. A path with a component that starts with a dot. A directory named `node_modules`, `vendor`, `third_party` or `bin`. Then refuse a `go.mod` with `replace`, `exclude`, `retract` or `godebug`.
3. Build an index from the head's other files and the base's protected files (`update-index --index-info`) and check it out with `checkout-index`, with no filters and no attributes.

### 10. Verdict run

1. `fresh_run`: new run directory, new Go build cache copied from the warm one, new module cache copied from the judge's private one (`seed_modcache`).
2. `modules_ok` downloads and verifies modules against `go.sum` before the first run.
3. `pg_up` starts the database. With a container engine it starts a throwaway PostgreSQL container. The container has a random password and loopback address, `tmpfs` of 4 GiB, all capabilities dropped but five, `no-new-privileges`, 3 GiB memory, 1024 processes, `max_connections=500` and `fsync=off`. The judge waits up to 120 attempts. `JUDGE_ENGINE=none` says there is no engine, whatever the host has. Without an engine: the address in `LAUNCHWAY_TEST_POSTGRES`, or the default line of `scripts/ci/go-env.sh` read from Git.
4. For each gate in the list: run `make GATE` isolated, record the exit status, print the output through `san`. Then `protected_intact` and `modules_verify`. A difference stops the run and sets `gate_touched`. A failing gate does not stop the run; its name and the last 30 lines of its output are kept.
5. After the last gate: `protected_intact` again, the tool manifest again, survivors.
6. Set the verdict and, for a failure, `failkind`: `gates` when only gate statuses failed, `integrity` for everything else.

`protected_intact` lists the files of the checkout, and compares each protected file's mode and hash (`hash-object --no-filters` through the judge's repository) with the list held in memory, and refuses an addition under a protected directory. It reads plain files only.

### 11. Outcome

1. Take this step when a protected path changed or this is a bootstrap, and the failure is not an integrity failure. Make a fresh run, copy the tool store, check out `HEAD`, run its own `make check`, then verify the tool manifest again.
2. Run `protect` over two fresh checkouts of the two trees. The judge reads any non-zero status as a loosening, and `protect` exits 2 on an error in reading a tree, so a read error also shows as a loosening. The result is information.
3. `reap` again.
4. `despite=yes` only for the combination named in DEV-J7.
5. Choose the exit: 4 when `despite`; 1 when the verdict failed; 1 when the own run failed; 3 when approval is required; else 0. For 3 and 4, `need_sandbox` first requires the sandbox.
6. `finish` reaps once more, writes the owner view and the summary, and runs `cleanup`.

## State machine

The verdict states and their transitions are in [The judge](./judge.md#mechanism). The run states:

| Variable | Values | Set by |
|---|---|---|
| `verdict` | `pass`, `fail` | stage 10, stage 11 |
| `failkind` | `gates`, `integrity` | stage 9, 10, 11 |
| `bootstrap` | `yes`, `no` | stage 1 |
| `own` | `skipped`, `pass`, `fail` | stage 11 |
| `approval` | `yes`, `no` | stage 11 |
| `compared` | `yes`, `no` | stage 11 |
| `despite` | `yes`, `no` | stage 11 |

## Transactions and locks

None. There is no lock between two judges: the tool store and warm caches are built beside their place and moved whole (`mv -T`), so a second judge uses either a complete store or builds its own.

## Concurrent cases

| Case | Result |
|---|---|
| Two judges on one machine | Each has its own state directory. With a container engine each has its own database container. With a sandbox the tool store and warm cache are shared, and each is complete or absent (see the diagram). |
| A signal or an interrupt | `cleanup` removes the state, the run directories and the database container. |
| A process survives its run | `reap` finds it by token and kills it; with a survivor the verdict is a failure. |

```mermaid
%% alt: Two judges on one machine build the tool store beside its place and move it whole, so the second uses it complete or builds its own.
sequenceDiagram
  participant A as judge A
  participant S as tool store
  participant B as judge B
  A->>S: store has no .complete marker
  B->>S: store has no .complete marker
  A->>A: build tools in its own directory
  B->>B: build tools in its own directory
  A->>S: move whole into place
  B->>S: store is complete, drop own build
```

*Figure: the store is complete or absent, so two judges never share a half-built store.*

## Complexity and scale

The time is dominated by the gates, one `make` run for each, plus per-run setup: the copy of the warm build cache and the module cache, the database start, and the checks after each gate. The checks are linear in the number of protected files. The owner view is the whole protected diff and is not truncated; its size is the size of the change.

## Constants

| Constant | Value | File and identifier |
|---|---|---|
| Exit statuses | 0, 1, 3, 4 | `finish` calls in `scripts/ci/judge.sh` |
| Process search rounds | 5, 0.2 second apart | `rp_try` in `reap`, `scripts/ci/judge.sh` |
| Wait for survivors to leave (no sandbox) | 10 times 0.1 second | `settle_try` in `isolate`, `scripts/ci/judge.sh` |
| Database wait | 120 times one second | `pg_i` in `pg_up`, `scripts/ci/judge.sh` |
| Output of a failed gate kept | the last 30 lines; 40 for a base with no gate list | `tail -n` in `run_gates_in`, `scripts/ci/judge.sh` |
| Database memory, processes, data (container engine only) | 3 GiB, 1024, 4 GiB | `--memory`, `--pids-limit`, `--tmpfs` in `pg_up`, `scripts/ci/judge.sh` |

## Errors

Every message starts `judge: `. A message that quotes a path or a reason from the change passes through `safe` or `san`. Each message is listed with its exit status in [Gates reference](../../gates.md#judge-messages).

## Tests

| Stage | Tests |
|---|---|
| 1 | `TestJudgeRefusesAHistoryItCannotTrust`, `TestJudgeTreatsTheIntroductionOfTheJudgeAsABootstrap` |
| 2 | `TestJudgeKeepsItsStateOutOfTheRunsReach` |
| 3, 4 | `TestJudgeRefusesAProtectedListItCannotReadWhole`, `TestJudgeRefusesABaseWithNoProtectedList`, `TestJudgeRefusesAPathWithANewline`, `TestJudgeCountsModeAndRenamesOfProtectedPaths`, `TestJudgeAsksForTheOwnerWhenGoModLinesChange`, `TestJudgeProbeSaysWhetherAProtectedPathDiffersFromTheMergeBase`, `TestJudgeE2EGateSkipsOnlyWhenItIsSureNothingProtectedChanged` |
| 5 | `TestJudgeOwnerViewShowsEverythingAHostileChangeDid`, `TestJudgeOwnerViewNeverPrintsChangeBytesRaw` |
| 6 | `TestJudgeUsesMainsToolchainWhateverTheChangeNames`, `TestJudgeToolchainCannotBeOverwrittenByTheChange`, `TestJudgeNeverRunsAToolchainPlantedInAModuleCache` |
| 7 | `TestJudgeCleansTheEnvironment`, `TestJudgeFixesTheShellOnTheCommandLine`, `TestJudgeLeavesNothingRunningAfterwards`, `TestJudgeFindsAProcessThatLeftItsSession` |
| 8 | `TestJudgeRefusesAChangeThatReplacesAGateTool`, `TestJudgeRefusesWhatWouldSteerTheGateTools`, `TestJudgeChecksTheToolsAgainAfterTheChangesOwnRun` |
| 9 | `TestJudgeRefusesFilesThatWouldSteerTheBase`, `TestJudgeRefusesASymlink`, `TestJudgeRefusesABinDirectory` |
| 10 | `TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun`, `TestJudgeStopsAtTheFirstGateThatChangedAProtectedFile`, `TestJudgeRefusesAChangeThatEditsTheModuleCache`, `TestJudgeGivesEachRunACacheOfItsOwn`, `TestJudgeLetsNoRunPoisonTheNext`, `TestJudgeNeverSourcesAFileOfTheChangeToFindTheDatabase`, `judge-e2e` scenario `program` |
| 11 | `TestJudgeRequiresTheOwnerForProtectedPaths`, `TestJudgeAlsoRunsTheChangesOwnGates`, `TestJudgeStatusFourForAChangeThatNeedsItsOwnExtension`, `TestJudgeStatusFourHasNoOtherWayIn` |
| All | `TestJudgePassesAChangeThatKeepsTheGates`, `TestJudgeRefusesAChangeThatBreaksTheGates`, `TestJudgeIgnoresTheChangesOwnGateFiles`, `judge-e2e` (six scenarios) |

All tests are in `tools/gates/judge_test.go` and `tools/gates/judge_after_run_test.go`, except the `judge-e2e` scenarios (`scripts/ci/judge-e2e.sh`).
