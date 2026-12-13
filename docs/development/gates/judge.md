---
title: "The judge: architecture"
level: architecture
status: exists
question: "How is a change judged by the rules of the main branch?"
---

# The judge: architecture

**Question.** How is a change judged by the rules of the main branch?

**Up:** [Gates](index.md)  
**Down:** [Judge stages](./judge-stages.md) · [Configuration](../../reference/configuration.md)

## Problem and scope

A change under test can edit the gates, the scripts that run them and the files that say what a gate is. A verdict from those files is the change's own opinion of itself. The judge (`scripts/ci/judge.sh`) produces a verdict that the change cannot write.

Terms used on this page. The **base** is the tip of `main`. The **scratch tree** is a directory made from Git objects that holds each protected path as the base has it and every other file as the change has it. The **verdict run** is the run of the base's gates over the scratch tree. The **own run** is the run of the change's own `make check`, made only when a protected path changed. The **owner** ([glossary](../../glossary.md#owner)) is the person or account that may approve a change to a protected path; on the hosting side, the owner-only bypass is the path for statuses 3 and 4. The **owner view** is what the judge prints for the owner to decide on.

In scope: the judge's inputs, its outputs and what it guarantees. Out of scope: which attacks it defeats and which it does not ([Judge threat model](judge-threat-model.md)), each stage in order ([Judge stages](./judge-stages.md)) and what the CI runner must supply ([CI runner requirements](../../development/ci-runner-requirements.md)).

Callers: the first step of the pipeline runs `sh /tmp/judge-of-main.sh refs/remotes/origin/main`, where the file is `scripts/ci/judge.sh` read from `origin/main`. A person runs `make judge`, which calls `sh scripts/ci/judge.sh refs/heads/main`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| DEV-J1 | The verdict is the result of the base's gates run over a scratch tree whose protected paths equal the base's; an edit of a gate, script, rule or pipeline file in the change does not change the verdict. | `entries`, `select_paths`, the index built before `checkout "$state/idx"` | `TestJudgeIgnoresTheChangesOwnGateFiles`, `TestJudgeRefusesAChangeThatBreaksTheGates` (`tools/gates/judge_test.go`) |
| DEV-J2 | The gate tools, the build cache and the Go toolchain are built or verified from the base before any code of the change runs, and the toolchain is the release the base names, verified by hash. | `trusted_step`, `tc_print`, `tc_check` | `TestJudgeRefusesAChangeThatReplacesAGateTool` (a tool replaced during a run is detected; no test asserts the build order, which the after-run rule `TestJudgeAfterARunTouchesNothingARunCouldHaveWritten` holds by pattern), `TestJudgeUsesMainsToolchainWhateverTheChangeNames`, `TestJudgeToolchainCannotBeOverwrittenByTheChange` |
| DEV-J3 | Which gate failed comes from the exit status of that gate, observed by the judge, and never from text a run printed. | `run_gates_in`, `make_gate` | `TestJudgeStatusFourForAChangeThatNeedsItsOwnExtension`, `TestJudgeOwnerViewShowsEverythingAHostileChangeDid` |
| DEV-J4 | After every gate, each protected file has the base's content and mode, nothing is added under a protected directory, and the module cache verifies against `go.sum`; the first difference ends the run as a failure. | `protected_intact`, `modules_verify`, `gate_touched` | `TestJudgeStopsAtTheFirstGateThatChangedAProtectedFile`, `TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun`, `TestJudgeRefusesAChangeThatRemovesTheExecuteBitOfAProtectedFile` |
| DEV-J5 | With a sandbox, no process that a run started outlives it. Without one, the judge finds and kills each process that still carries the run token, and a survivor makes the verdict a failure, never an approval. | `reap`, `holders`, `isolate`, the run token | `TestJudgeLeavesNothingRunningAfterwards` (both modes), `TestJudgeFindsAProcessThatLeftItsSession` (no sandbox: a new session, a double fork, a forged summary; exit 1, process gone, summary the judge's) |
| DEV-J6 | Statuses 3 and 4 are given only when a sandbox isolated the runs; without one, the judge prints the owner view and exits 1. | `need_sandbox` | `TestJudgeRequiresTheOwnerForProtectedPaths` (requires the refusal where no sandbox exists), `judge-e2e` scenario `protected` |
| DEV-J7 | Status 4 requires all of: a protected path changed, the base's gates ran and failed, the failure is not an integrity failure, the own run passed, and the comparison of gate files ran. | `despite` | `TestJudgeStatusFourForAChangeThatNeedsItsOwnExtension`, `TestJudgeStatusFourHasNoOtherWayIn` |
| DEV-J8 | The owner view is computed from Git objects before any code of the change runs, held in shell variables, and every line that comes from the change is made visible and prefixed with `\| `. | `owner_view`, `san`, `safe` | `TestJudgeOwnerViewShowsEverythingAHostileChangeDid`, `TestJudgeOwnerViewNeverPrintsChangeBytesRaw` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| The judge | `scripts/ci/judge.sh` | All stages; the only writer of the exit status. |
| The pins | `tools/toolchain.pins` | SHA-256 of the Go release archive and of the extracted release, per release and platform. |
| The toolchain reader | `scripts/ci/toolchain.sh` | Derives the toolchain name from the `go` line of `go.mod`; prints `local` under the judge. |
| The comparison tool | `tools/protect` | Compares `quality/rules.json`, `.golangci.yml`, the `Makefile`, the pipeline file, `scripts/` and `tools/protect/` of two trees and prints each loosening; information only. It exits 1 for a loosening and 2 for a read error, and the judge treats both as a loosening. |
| The pipeline step | `.launchway/pipeline.yaml` (`judge`) | Fetches `main`, reads the judge from it, runs it. |
| The end-to-end gate | `scripts/ci/judge-e2e.sh` | Runs the real judge on a fresh clone for six changes; gate `judge-e2e`. |
| The judge's tests | `tools/gates/judge_test.go`, `tools/gates/judge_after_run_test.go`, `tools/archtest/judgerule_test.go`, `tools/archtest/shellportable_test.go` | Each attack and each rule of the judge. |

```mermaid
%% alt: The judge reads protected files from main and other files from the change, runs the gates in a sandbox, and reports one status.
flowchart LR
  B["main (Git objects)"] -- "protected files, pins, gate list" --> J["scripts/ci/judge.sh"]
  H["change (Git objects)"] -- "all other files" --> J
  J -- "make tools, make warm" --> T["gate tools, build cache"]
  T -- "read-only bind" --> R["run of one gate"]
  J -- "env -i, bwrap" --> R
  R -- "exit status of the gate" --> J
  J -- "exit status, summary, owner view" --> O["pipeline step, owner"]
```

*Figure: the judge is the only component that reads both trees, and a run reaches the judge only through an exit status.*

## Mechanism

```mermaid
%% alt: A judged change moves from fetch to verdict through trusted setup, one run per gate with a check after each, and an own run only for a protected change.
sequenceDiagram
  participant S as pipeline step
  participant J as judge.sh
  participant G as judge.git
  participant R as sandboxed run
  participant P as throwaway PostgreSQL
  S->>S: fetch main by address, read judge.sh from main
  S->>J: sh judge.sh refs/remotes/origin/main
  J->>J: refuse shallow, replace refs, grafts, uncommitted, base not an ancestor
  J->>G: fetch base and head into a bare repository
  J->>G: read protected list and pins of main
  J->>J: copy the Go toolchain and check its hashes
  J->>J: refuse inputs that steer tools
  J->>J: trusted step: make tools, gate list from make gates, make warm
  J->>P: start a container server, or use the step's service
  loop each gate of make gates
    J->>R: make GATE under env -i
    R-->>J: exit status
    J->>J: protected_intact, modules_verify
  end
  J->>P: remove the container server
  opt a protected path changed
    J->>R: the change's own make check
    J->>J: protect comparison of the two trees
  end
  J-->>S: exit status 0, 1, 3 or 4, bin/judge-summary.json
```

*Figure: nothing of the change runs before the tools and the toolchain are fixed, and every gate is followed by a check made outside the run.*

1. The step fetches `main` from the address in the `judge_origin` input and reads `scripts/ci/judge.sh` from that fetch; the change's copy is not used.
2. The judge refuses a history it cannot trust, copies the base and the head into its own bare repository (`judge.git`), and from then on every Git command goes through `g` or `gn`.
3. It reads the `protected` list of the base by layout and lists the protected files of the base with their modes and hashes (`entries`).
4. It computes the owner view from the two trees, when a protected path differs.
5. It copies a Go toolchain into its own state directory and refuses it unless the hash of its files equals the pin of the base.
6. It refuses inputs that steer tools: symlinks, a second makefile, dot-files that no protected path names, nested modules, `replace` in `go.mod`. A refusal ends the run before any tool is built.
7. It builds the gate tools, reads the gate list from `make gates` and warms the build cache, all from the base's tree (`trusted_step`). It then builds the scratch tree.
8. It runs each gate on its own, in a sandbox with a clean environment, observes the exit status, then runs `protected_intact` and `modules_verify`.
9. When a protected path changed, it runs the own run and the comparison.
10. It kills any process that carries the run token, writes `bin/judge-summary.json`, and exits.

```mermaid
%% alt: The verdict of a judged change ends in status 0, 1, 3 or 4, and status 4 is reached only from a failed base verdict.
stateDiagram-v2
  [*] --> Checking: sh judge.sh BASE_REF
  Checking --> S1: die on history, list, toolchain
  Checking --> Integrity: refused input, verdict=fail
  Checking --> OwnAfterPass: bootstrap, base has no judge
  Checking --> VerdictRun: scratch tree built, modules_ok
  VerdictRun --> PassedBase: run_gates returns 0
  VerdictRun --> FailedBase: a gate exits non-zero
  VerdictRun --> Integrity: protected_intact, manifest, reap, gate_touched
  PassedBase --> S0: finish 0, no protected path changed
  PassedBase --> OwnAfterPass: protected path changed
  FailedBase --> OwnAfterFail: protected path changed
  FailedBase --> S1: fail FAIL
  Integrity --> S1: fail FAIL
  OwnAfterPass --> S3: finish 3, own pass, sandbox
  OwnAfterPass --> S1: own gates fail, no sandbox
  OwnAfterFail --> S4: finish 4, own pass, comparison ran, sandbox
  OwnAfterFail --> S1: own gates fail, no comparison, no sandbox
```

*Figure: statuses 3 and 4 are reached only after an own run, and only a failed gate of the base, not an integrity failure, leads to status 4.*

### The database of a run

The tests need a PostgreSQL whose login is a superuser. Where the machine has `podman` or `docker`, as on a developer's machine, the judge starts a container for the verdict run and another for the own run, each with a random password and a random loopback port, and removes it when its run ends. Where there is neither, the step's `test-postgres` service is used. Each run needs a database of its own; where no container engine is present, the isolation of the database depends on the environment. A program that a test starts through the container's server runs in the container.

### Exit statuses

| Status | Meaning |
|---|---|
| 0 | The verdict is pass and no protected path changed. |
| 1 | The verdict is fail, the judge refused an input, the history cannot be trusted, or an approval outcome could not be given. |
| 3 | The verdict is pass, a protected path changed, the own run passed, the owner must approve. |
| 4 | The base's gates failed, a protected path changed, the own run passed, the owner must approve despite the failure. Never merged automatically. |

The full list of messages is in [Gates reference](../../gates.md#judge-messages).

## Data model

None persistent beyond one directory. The judge keeps its state in a directory made with `mktemp -d` under `${HOME}/.cache/launchway-judge` and removes it on exit (`cleanup`). With a sandbox the cache directory also holds the tool stores and the warm build caches, keyed by hashes of the files they are built from, and the downloaded toolchain archives, keyed by file name. Without a sandbox the tool store and the warm cache live in the state directory and are removed with it.

Outputs, written as the last action (`finish`):

| File | Content |
|---|---|
| `bin/judge-summary.json` | `verdict`, `own_check`, `bootstrap`, `approval_required`, `approve_despite_failing_base`, `base`, `head`, `protected_changed`. For people; not evidence. |
| `bin/judge-owner-view.diff` | The full diff of every protected path between base and head, not truncated. |

## Failure modes

| Situation | What happens | Message | Test |
|---|---|---|---|
| Shallow clone, replace refs, grafts, uncommitted changes, base not an ancestor | Exit 1 before any run. | `this checkout is shallow; fetch the full history` and the like | `TestJudgeRefusesAHistoryItCannotTrust` |
| The `protected` list cannot be read whole | Exit 1. | `a line of the protected list is not of the form` | `TestJudgeRefusesAProtectedListItCannotReadWhole`, `TestJudgeRefusesABaseWithNoProtectedList` |
| A path holds a newline | Exit 1. | `a path contains a newline` | `TestJudgeRefusesAPathWithANewline` |
| A symlink, second makefile, dot-path or nested module in the change | The verdict is fail; no run starts. | `refused:` and the reason | `TestJudgeRefusesASymlink`, `TestJudgeRefusesFilesThatWouldSteerTheBase` |
| A gate of the base fails | Exit 1 (or 4 for an extension of the protected set). | `FAIL: the gates of the base failed` | `TestJudgeRefusesAChangeThatBreaksTheGates` |
| A run changes a protected file | The run stops at that gate; exit 1. | `the gates changed a protected path while they ran` | `TestJudgeRefusesAChangeThatRewritesProtectedFilesWhileTheGatesRun` |
| A run swaps a gate tool | Exit 1. | `a gate tool changed while the gates ran` | `TestJudgeRefusesAChangeThatReplacesAGateTool` |
| A run leaves a process | The process is killed; exit 1. | `the change left a process running` | `TestJudgeFindsAProcessThatLeftItsSession` |
| An approval outcome with no sandbox | The owner view is printed; exit 1. | `approval outcomes (3 and 4) need the sandbox` | `TestJudgeRequiresTheOwnerForProtectedPaths` |
| The base has no judge | The own run is made; the owner must approve. | `BOOTSTRAP:` | `TestJudgeTreatsTheIntroductionOfTheJudgeAsABootstrap` |
| Without a sandbox, a run changes the Go toolchain copy (with a sandbox the copy is read-only and the write fails) | Exit 1. | `a run changed the Go toolchain the judge runs with` | `TestJudgeToolchainCannotBeOverwrittenByTheChange` |
| The change names a higher `go` release | The judge runs the release of the base; the change does not build and fails. | `FAIL: the gates of the base failed` | `TestJudgeUsesMainsToolchainWhateverTheChangeNames` |
| A write of the judge's own state fails | Exit 1; a failed write is never read as a pass. | `the survivors of a run could not be recorded`, `the summary could not be written` | not tested |

## Limits

| Limit | Value | Source |
|---|---|---|
| Throwaway PostgreSQL memory (container engine only) | 3 GiB | `--memory 3g` in `pg_up` |
| Throwaway PostgreSQL process count | 1024 | `--pids-limit 1024` in `pg_up` |
| Throwaway PostgreSQL data directory | 4 GiB, in memory | `--tmpfs ...:rw,size=4g` in `pg_up` |
| Wait for the server to accept a login | 120 attempts, one second apart | `pg_i` in `pg_up` |
| Rounds of the process search | 5, 0.2 seconds apart | `rp_try` in `reap` |
| Wait for a killed process group to leave | 10 attempts, 0.1 second apart | `settle_try` in `isolate` |
| Step timeout of the judge | 40 minutes | `timeout` of step `judge` in `.launchway/pipeline.yaml` |
| Owner view | not truncated | `owner_view` |

## Trade-offs

**The verdict is an exit status plus a re-check.**
Rejected: reading the run's output for a pass marker.
Why: the run is code of the change and can print anything. The judge observes each gate's status and recomputes the protected files from Git objects.
Cost: one `protected_intact` and one `go mod verify` after every gate.

**Approval statuses need a sandbox.**
Rejected: giving status 3 with only a process-group kill.
Why: without a sandbox the process search is not complete. A sandbox's process namespace ends every process of the run.
Cost: a runner with no sandbox shows the judge step as failed on every protected change, and the owner runs the judge on a machine that has one.

**One run per gate.**
Rejected: one `make check` followed by one check.
Why: a gate can change a protected file that a later gate runs and put it back before the end; a check made once sees nothing.
Cost: a run per gate repeats start-up work; the warm build cache is copied into each run (`cp -a --reflink=auto`).

**Fresh caches for every run.**
Rejected: one build cache and one module cache for all runs of a judge.
Why: what a run writes to a cache is then the input of the next run.
Cost: a copy of the warm cache and of the private module cache for each run.

**The change's own run and the comparison are information.**
Rejected: letting the change's own gates decide.
Why: a change that adds a rule home that it depends on fails the base's gates only because the base lacks the home. Two merges would be circular. Status 4 hands that case to the owner with the failing gates, the protected diff and the comparison.
Cost: the owner reads the diff.

**The toolchain is pinned by hash, not by version name.**
Rejected: running whichever Go the host has.
Why: a Go that the change or the host chose can differ from the one reviewed. `tools/toolchain.pins` holds the archive hash and the tree hash.
Cost: a new release is a new line in a protected file.

## Verification

| Held by | Kind | What it proves |
|---|---|---|
| `tools/gates/judge_test.go` | integration; runs the real script on fixture repositories | each outcome and each refusal |
| `tools/gates/judge_after_run_test.go` | integration | no program outside the sandbox starts from anything a run wrote |
| `tools/archtest/judgerule_test.go` | static text rules over `judge.sh` | the after-run rule |
| `scripts/ci/judge-e2e.sh` (gate `judge-e2e`) | end to end on a fresh clone | six changes: README (0), protected page (3), failing test (1), hidden failing test (4), test that asks the server to run a program (0), README again (0) |

The tests that need a sandbox take the refusal path where none exists; they are not skipped. Not tested: a runner's own isolation of the judge step.

## The judge in Go (in development)

`tools/judge` is a second implementation of the judge, in Go. It keeps the contract of `scripts/ci/judge.sh`: the exit statuses 0, 1, 3 and 4, the verdict rules, the protected list read by layout, and the comparison of `tools/protect/check`, which it calls as a library. The pipeline does not run it yet.

The judging binary is built from the base commit, never from the change: `make judge-go` exports `tools/judge` and everything it links from `main` into a new directory and builds there, and the pipeline step will do the same from the target branch. Every package of this module that the judge links is under a protected path, and an architecture test (`TestTheJudgeLinksOnlyProtectedCode`) fails when an import would link one that is not.

| Property | How |
|---|---|
| Sandbox | Every gate runs in a fresh `bwrap` sandbox over a fresh export of the tree from Git, with its own home, temporary directory and caches, a clean environment, and its own process namespace. The source and the gate tools are read-only, so a run cannot rewrite them, except `web/`: every web gate generates code and links its packages there, so each gate and trusted step gets a fresh copy of it over the export, and after each gate of the verdict run anything it wrote, removed or made there at a protected path ends the run as an integrity failure. The web packages of the tool store are also a fresh writable copy for each gate, since vite writes its temporary files beside them; the rest of the store stays read-only. Every directory a sandbox may write (its writable mounts and the upper and work directories of its overlays) is on a tmpfs, under the judge's scratch directory (`-scratch`, by default `/dev/shm`); the sandbox refuses to start on any other. Nothing a gate may write is shared with another gate or outlives it: the run's database socket directory is read-only to the gates. Inside the sandbox no command can make a user namespace (`--disable-userns`), so none can gain the capabilities to mount, and a filter of system calls (`tools/judge/sandbox/filter.go`, loaded with `--seccomp`) fails mounts, namespaces, tracing another process, the kernel's key stores, programs loaded into the kernel and its modules as not permitted, as it does any call of another architecture. The judge takes `git` and `bwrap` from the system's directories by absolute path, never from the caller's `PATH`, and refuses to run without them. Without the sandbox the judge fails closed and names what the image must hold. |
| Network | None, except for the gates named in one table in `tools/judge/gate` (`test`, `vulncheck` and `web-audit`) and the trusted steps that fetch tools and modules (`make tools` installs the pinned Node.js and the locked web packages; the tool store is keyed by the web lock too, and every other web gate runs offline from it). A test pins the table. This is narrower than the shell judge, whose gates all share the host's network. A gate in the table, and a trusted step, shares the host's network namespace: it reaches what the host reaches, not only the outside. `bwrap` alone gives a namespace with no interface but the loopback one; a namespace with outbound access only needs a user-mode network program (such as `pasta`), which the judge does not use and the pipeline's image does not hold. The proxy and certificate variables given with `-network-env NAME=VALUE` (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`, `SSL_CERT_DIR`) reach only the steps that have the network. |
| Limits | Every gate, check and trusted step runs in a cgroup of its own with 8 GiB of memory (no swap), 8192 tasks and 1,048,576 entries (files, directories and links) of the scratch tmpfs; the run's database server and its programs with 4 GiB and 1024 tasks, its entries counted against the gate that runs beside it (the entries in use are read from the file system's own count, which covers every file however it was made, every 250 ms; a reading that fails counts as past the limit, and a sandbox does not start where fewer are free). The memory limit bounds what a sandbox writes too: everything it may write is on a tmpfs, whose pages are charged to the cgroup of the process that writes them, so a file written, unlinked, hidden under a directory it cannot read, linked or sparse counts against the limit like any other memory; the database server's 4 GiB holds its data directory. A gate past a limit is ended and fails, with its output naming the limit; a database server past a limit ends, and its run fails. The cgroups are made under the cgroup v2 directory given with `-cgroup` (one delegated to the judge's user, with the `memory` and `pids` controllers), or with `-cgroup self` under the judge's own, which the judge must hold alone: it moves itself into a child, and a cgroup that still holds another process (the shell of a pipeline step that started the judge, for one) cannot give controllers to its children, so the judge stops with the cgroup named busy. `make judge-go` starts the judge alone in a delegated scope of the user's systemd; in a pipeline step it works when the step `exec`s the judge as the only process of a cgroup the container may write, or with `-cgroup DIR` naming a directory the runner delegates. |
| Caches | Nothing that code of the change can write is trusted by a later verdict. In a bootstrap the tools and the warm build cache are built in the run's own directory and removed with it. Otherwise the tool store and the warm cache are kept per repository and trust domain (the repository known by the root commits of the base's history; the domain given with `-trust-domain`, one per pipeline of a repository and never a fork's, or else the checkout's own directory; nothing is shared across domains), keyed by exactly what they are built from (for the tool store: the `Makefile`, `scripts/`, `tools/`, the kernel packages the gate tools import, `go.mod`, `go.sum` and the web lock; an architecture test holds the kernel list to the tools' imports), and the hash of each is recorded when it is made and checked before every use; the tools' module cache is the run's own. A trusted step builds on the scratch tmpfs and the judge copies the result into the kept cache on disk. A change that builds its tools from other files (another pin, another web lock) gets, for its own run only, a tool store built by its own `make tools` with the network, checked against its pins and lock as main's is; that store is never kept and never mixed with main's, the output names each pin that differs (a `Makefile` version, a package of a lock, a requirement of `go.mod`, a line of a pins file), and a lock whose packages do not match it fails the own run. Each judge prunes the cache when it starts: a store unused for 14 days goes; past 32 GiB in all, the least lately used go first, never one used in the last day; a state directory a killed judge left goes after a day. |
| Database | Each run of gates that has database tests gets a PostgreSQL server of its own: a process of the judge, run in a sandbox on the files of the pinned PostgreSQL image (given with `-postgres`). `tools/postgres.pins` pins the image by digest and the hash of its files; the judge refuses files whose hash differs, and programs that report another release. It is made with `initdb` in a directory of the run, listens on a Unix socket only (no TCP), takes scram authentication with a 256-bit password the judge generates for that run, and is removed when the run ends. Its process namespace dies with the judge, so a judge that is killed leaves no server behind. |
| Programs of the server | The gates' login is a superuser, which the tests need (they create roles with every attribute), so a test can ask the server to run a program (`COPY ... TO PROGRAM`). Such a program runs in the server's sandbox: no network, the image's files read-only, only the server's data and socket directories writable, the server's limits. The server is the run's own and is never used by another run, and the verdict is read from the gates' exit statuses and the judge's own checks, never from the database. A program there can do nothing that the change's code in the same gate cannot already do. A test (`TestDatabaseAProgramRunsInTheServersSandbox`) holds that nothing starts on the machine and that the next server holds nothing of the last. |
| Toolchain | The Go release that the rules revision's `go.mod` names, checked against `tools/toolchain.pins`. The judge never downloads it: it uses a matching installation or a cached archive with the pinned hash. |
| Module cache | Filled from `go.mod` and `go.sum` of the change, and verified after every gate against the two files read from Git. |
| Processes | No process of a gate outlives it: the sandbox's process namespace ends with the gate, and the command's process group is killed when it exits or its deadline passes. The run's database server, and any program it starts, lives until the end of the run, the gates of the run included; it is bounded by its sandbox, its limits and the end of the run, and it dies with the judge. |
| Output | The output the judge holds of a gate is bounded: past 32 MiB on its standard output or its error output, the gate runs on to its end while the judge keeps only the last 32 MiB of each; the run then fails with status 1, the error naming the bound, and the gate's output is not shown. |
| Deadlines | A gate: 2 hours (`proc.LongMaxTimeout`, allowed only to the judge by the rule `process-long`). The sandbox probe: 1 minute. Output still held after a kill: 1 minute. A database server's `initdb` and its wait for connections: 10 minutes each; the server itself: the long deadline of a gate. |
| Owner view | Also written to `bin/judge-owner-view.diff`: the diff of the protected paths only. |

It differs from `judge.sh` in two stated ways:

| Difference | Reason | Why it is safe |
|---|---|---|
| A gate that writes into the source outside `web/` fails on the write, where `judge.sh` lets the write happen and then fails the run as an integrity failure (status 1). | The source of a gate is read-only, so a run cannot change a protected file at all, rather than being caught after it did. | A failed write is a failed command: a gate whose work needs the write fails by its own exit status, and the base's gates judge the tree exactly as it was exported. A test (`source-write-fails-the-gate`) holds this. |
| A change that fails the base's gates only because it extends the protected set reaches the owner (status 4) even when the base cannot build `tools/protect`, where `judge.sh` then says 1. | The comparison of the protected files runs inside the judge, so it always runs. | Status 4 is never merged automatically. A test of every outcome in which the base's gates failed holds that the status is then 1 or 4, never 0 or 3. |

It needs `bwrap` 0.8 or later with unprivileged user namespaces and overlay mounts, a tmpfs for its scratch directory, a cgroup v2 directory delegated to its user and, for a tree with database tests, the root file system of the pinned PostgreSQL image (no container engine). [CI runner requirements](../ci-runner-requirements.md#the-judge-in-go) lists each with its figures.

### What the pipeline image must hold

The judge runs where the gates run, in the pipeline's Go image, and starts nothing outside it. The image must hold:

| What | Why | How the image gets it |
|---|---|---|
| `bubblewrap` 0.8 or later | Every gate and the database server run in a `bwrap` sandbox; without it the judge fails closed. | The distribution's package, installed in the image build (`apt-get install bubblewrap` on the Debian-based Go image). |
| The root file system of the PostgreSQL image that `tools/postgres.pins` pins (the image `.launchway/pipeline.yaml` names), at a fixed path, readable by the judge's user | The judge runs that image's own `initdb`, `postgres` and their libraries, on that image's files, in a sandbox; it checks the hash of the files and that `postgres --version` reports the pinned release, and refuses any other. It downloads nothing. | A stage of the image build that copies the whole file system of the pinned image, named by the same digest: `COPY --from=docker.io/library/postgres:<release>-alpine<version>@sha256:<digest> / /opt/judge-postgres/`. The files keep their own C library (musl), so they need nothing from the Go image. |
| A cgroup v2 directory delegated to the judge's user, with the `memory` and `pids` controllers | Each sandbox gets a cgroup with its limits under it. | Not from the image: the runner delegates one (`-cgroup DIR`), or the step `exec`s the judge as the only process of a cgroup the container may write (`-cgroup self`). |
| A tmpfs the judge's user may write, at the scratch path | Everything a sandbox writes is there, so that it counts against the sandbox's memory limit. | Not from the image: the runner mounts one (a memory-backed volume) at `/dev/shm` or at the path given with `-scratch`, large enough for the figures in [CI runner requirements](../ci-runner-requirements.md#the-judge-in-go). |
| The pinned Go release | The judge copies it as the toolchain of the gates (or reads the official archive from its cache). | The Go image itself. |
| `git` and `make` | The judge reads the trees from Git; the gates are `make` targets. | Already in the Go image (`git`), or installed with `bubblewrap` (`make`). |

The judge is then run with `-bwrap bwrap -postgres /opt/judge-postgres -cgroup self`; the daily gate `judge-go-e2e` reads the same path from `LAUNCHWAY_JUDGE_POSTGRES`. The runner must allow unprivileged user namespaces. A change of the pinned PostgreSQL release changes the pipeline file and the image together: the judge refuses a server whose release differs from the pin of the tree it judges. The unit tests of `tools/judge`, with a fake sandbox and a fake server, are in the `test` gate. The daily gate `judge-go-e2e` runs `tools/judge/e2e` with the real `bwrap` and the real server (`LAUNCHWAY_JUDGE_POSTGRES` names the image's files; the tests fail where it is not set): the sandbox's own tests, the server's, a judge killed outright, the real binary on fixture repositories with its exit status compared to the shell judge's on the same fixtures, and the full gate list of this repository.

## Known limits

Most of these are limits of `judge.sh`, the judge the pipeline runs; the last are those of the judge in Go.

- `judge.sh` does not restrict the network of a run, and a run can read any file that the judge's user can read. See [Judge threat model](judge-threat-model.md).
- The after-run rule is held by name and pattern matching over one shell script. It is a tripwire, not a proof.
- The gates of one run share a tree, a build cache and a module cache. The checks after each gate catch tampering at the earliest gate; they do not prevent it.
- Without a sandbox the run is the same user as the judge and can write the judge's directories. The checks remain, and the approval outcomes are refused.
- A protected change is therefore judged with `make judge` on a machine that has the sandbox, and merged through the owner's bypass.
- `.launchway/pipeline.yaml` names the plain `golang` image, which holds no `bwrap`. In the pipeline the sandbox probe fails, so a change that would end in status 3 or 4 ends in status 1. The image of `deploy/images/kernel-ci/Containerfile` holds `bwrap`; the pipeline file does not name it.
- Where no container engine is available, the isolation of the test database depends on the environment: each run needs a database of its own.
- The judge does not run `judge-e2e`, which is a daily gate and not in the list the judge runs. It tests the judge once a day on `main`; the judge itself runs on every change.
- Neither judge runs `web-e2e`, which needs a browser that the judge's image does not have. It is in `BROWSER_GATES`, not `GATES`; the pipeline runs it on every change in the step `web-browser`, and the step `test` waits for it (`TestPipelineMatchesTheMakefileInRepository`).
- The judge cannot protect the file that runs it. The runner must take the pipeline file and the script from the target branch.
- In the judge in Go, the gates of the network table and the trusted steps share the host's network namespace, so they reach the host's own services as well as the outside; the sandbox cannot give them outbound access alone without a user-mode network program.
- In the judge in Go, the memory a gate's tmpfs pages take is the gate's: a gate that writes 6 GiB has 2 GiB left to run in. The judge's own exports of the trees, and the stores it copies, are on the same tmpfs and count against the memory of the judge's own cgroup, not a gate's.
