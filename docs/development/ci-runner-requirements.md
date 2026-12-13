---
title: "CI runner requirements"
level: how-to
status: exists
question: "What must a CI runner provide for this project's own pipeline?"
---

# CI runner requirements

**Question.** What must a CI runner provide for this project's own pipeline?

**Up:** [Judge threat model](gates/judge-threat-model.md)

These requirements apply to this project's own pipeline only; the platform places none on anyone's runner. This page lists what a CI runner must provide for the judge to protect the target branch. The reasons are in [Judge threat model](gates/judge-threat-model.md). The pipeline file is `.launchway/pipeline.yaml`.

## Requirements

| Requirement | Why | Source |
|---|---|---|
| The pipeline file and `scripts/ci/judge.sh` are read from the target branch, and the judge step runs first. | A change that edits either must not decide its own verdict. | `.launchway/pipeline.yaml` (`judge`) |
| The checkout holds the full history. | The judge refuses a shallow clone; the step fetches the rest. | `scripts/ci/judge.sh` |
| The project sets the variable `judge_origin` to the canonical address of the repository. The address is never written in the pipeline file. | The step fails when it is empty, and when `origin` is another address, so a fork cannot supply the rules. | `inputs` in the pipeline file |
| The step receives `LAUNCHWAY_COMMIT`, `LAUNCHWAY_EVENT` and `LAUNCHWAY_PULL_REQUEST_INTO`. | The step runs only when `HEAD` equals the commit the run started for, and a pull request goes into `main`. | the `judge` step |
| The step has credentials to read `main` from `judge_origin`. | The step fetches `main` by that address and never uses a ref the checkout holds. | the `judge` step |
| The runner reads the exit status of `sh /tmp/judge-of-main.sh` directly. | `make` reports a failed recipe as status 2; the script's statuses are 0, 1, 3 and 4. | [Gates reference](../gates.md#judge-exit-statuses) |
| Status 3 and status 4 stop the merge until the [owner](../glossary.md#owner) approves. Status 4 is never merged automatically. | The owner is the only approver of a change to a protected path. | [The judge](gates/judge.md#exit-statuses) |
| The runner computes the diff of the protected paths from the two commits itself. | The summary and the log are for people; they are not evidence. | `bin/judge-summary.json` |
| A cache written by a pull-request run is never restored into a judge run or a run of `main`. | A cache is an input that a change can write. The judge step has no cache, and the other steps use `fallback: none`. | the pipeline file |
| Egress from the step is limited to the module and tool sources the gates need. | The judge does not close the network of a run. | [Judge threat model](gates/judge-threat-model.md#known-limits) |
| The `pull_request` trigger is present in the pipeline file of the default branch. | The judge runs for a pull request only when the base's pipeline file asks for it. | `on` in the pipeline file |
| For the web gates (in development), the steps reach `https://registry.npmjs.org/`, and `https://nodejs.org/` for the pinned Node.js, unless `bin/tools/web` is restored from the step's cache. | `npm ci` installs from the lock file and `npm audit` asks the registry for advisories on every run. | [Web gates](gates/web-gates.md) |

## What the pipeline provides

| Item | State |
|---|---|
| Step image | `.launchway/pipeline.yaml` names `golang` at the release `go.mod` names, pinned by digest. That image holds no `bwrap`. |
| Sandbox | None in the pipeline. The probe below fails, so a change that would end in status 3 or 4 ends in status 1. |
| Database | Each run needs a database of its own. Where there is no container engine the step's `test-postgres` service is used, and the isolation of the database depends on the environment. On a developer's machine with `podman` or `docker`, each run has a container of its own with a random password. |
| Owner | The person or account that may approve a change to a protected path, through the owner-only bypass of the hosting side. |

## Sandbox

Status 3 and status 4 need a sandbox. The judge tests for one with `bwrap --ro-bind / / --unshare-pid --proc /proc --dev /dev true`. Where that command succeeds, the requirement is met. Where it fails, the judge prints the owner view and exits 1 with `approval outcomes (3 and 4) need the sandbox`.

| Prerequisite | Reason |
|---|---|
| A user namespace the step's user may create (`user.max_user_namespaces` above 0) | `bwrap` creates its namespaces without privilege. |
| An unmasked `/proc` | `--proc /proc` needs a procfs it may mount. |
| A `seccomp` profile that allows user namespaces and mounts | The same command. |
| A user that is not root | The image runs as user 10001. |

## Step image

`make kernel-ci-image` builds an image from `deploy/images/kernel-ci/Containerfile` that meets these prerequisites. The pipeline file does not name it. The image holds:

| Content | Detail |
|---|---|
| The Go image | `golang` at the release `go.mod` names, pinned by digest. |
| Packages | `xz-utils`, `bubblewrap`, `git`, `make`, each at an exact version. |
| Gate tools | Under `/opt/kernel-ci/tools`, each with a stamp for its version and toolchain; `make tools` verifies each against `SHA256SUMS` before it copies it. |
| User | `ci`, uid 10001, no root. |

The judge also needs `curl` where the Go release in the image is not the pinned one. It then fetches the archive and checks it against `tools/toolchain.pins`.

## Hosting settings

| Setting | Value |
|---|---|
| Protected branch | `main` |
| Required checks | Every step of the pipeline |
| Approvals | One, not the author's |
| Branch up to date | Required before merge |
| Stale approvals | Dismissed on a new commit |
| Bypass | Owner only; this is the path for status 3 and status 4 |

## Known limits

- The image of `deploy/images/kernel-ci/Containerfile` holds `bwrap`, and the pipeline file does not name it. Until a step runs in that image, the pipeline cannot give status 3 or status 4.
- Both runs of a pipeline judge use one database service, so what the verdict run leaves in it is visible to the own run.
- The judge does not close the network of a run. The runner's egress rules are the only limit.
