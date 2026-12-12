# What the pipeline needs that the platform does not express yet

`.launchway/pipeline.yaml` is written in the syntax the platform accepts today, and `launchway validate` reports nothing on it. These are the things the kernel's pipeline needs that the platform cannot say yet, and what the pipeline uses meanwhile. None of them makes a gate optional: every gate is a blocking step.

| What the pipeline needs | What it uses meanwhile |
|---|---|
| A service for the steps that need it (the throwaway database), and none for the others | The platform starts every service in every step's pod, so every step has the database and pays its cpu and memory. A step cannot say which services it wants. |
| A cache entry that expires, keyed by the tool versions in the Makefile | The `go` cache is keyed by `go.sum` with `fallback: none` (an exact key, no older entry is ever reused, so nothing stale is built on); the `tools` cache is keyed by the whole `Makefile`, so any edit of it reinstalls the tools. Entries age out under the platform's own policy. |
| One default image for every step | Every step names the container `go`, which is the pinned Go image. |
| An approval step that runs only when the judge exits with status 3 or 4 | A step that fails is the approval gate: see "The judge's approval outcomes" below. The approval step kind cannot be a required check of a branch rule once a condition has skipped it, and a step cannot read the exit status of another. |
| A pod in which the judge can build its sandbox (bubblewrap: user namespaces and a fresh `/proc`) | The kernel's image carries bubblewrap as a non-root user. Under rootless Podman with the platform's default container settings it creates user namespaces but cannot mount a new `/proc` (the container's `/proc` is masked: "Can't mount proc on /proc: Operation not permitted"), and it fails the same with every capability dropped or seccomp unconfined; only a privileged container worked. A Kubernetes pod would need a user-namespace pod (`hostUsers: false`), `procMount: Unmasked` and a seccomp profile that allows user namespaces. Without that the judge finds no working sandbox and refuses every outcome that asks for approval (exit status 1, "approval outcomes (3 and 4) need the sandbox"), which keeps the `judge` check red on a protected change. The exact settings are under "Runner requirements for the judge's sandbox". |
| A checkout with the whole history and the target branch | The platform checks out one commit. The judge step fetches the missing history and `origin/main` first, with two lines of the pipeline file, and needs a remote called `origin` that the step may read. |
| The judge script taken from the target branch | The platform runs the files of the change's checkout. The judge step copies `scripts/ci/judge.sh` out of `origin/main` into `/tmp` and runs that copy; the pipeline file itself is the target branch's, because a pull request's run reads the default branch's pipeline. |
| A step image with `xz`, `bubblewrap`, `git`, `make`, the pinned gate tools and a non-root user | The kernel's own image, `deploy/images/kernel-ci/Containerfile` (see below). Until it is pushed, `.launchway/pipeline.yaml` names the pinned Go image, in which the `shell` step and every step that runs `make tools` fail (no `xz`) and the judge has no sandbox. |

## Runner requirements for the judge's sandbox

The judge builds its sandbox with bubblewrap: a user namespace, a fresh `/proc` and `/dev`, read-only mounts of everything but the run's own directories. Its probe is that same invocation (`bwrap --ro-bind / / --unshare-pid --proc /proc --dev /dev true`). A Runner that is to give the judge a sandbox must run the step container with:

- a user namespace of its own for the pod (`hostUsers: false` on Kubernetes), so the container's `/proc` can be mounted afresh;
- an unmasked procfs (`securityContext.procMount: Unmasked` on Kubernetes, which needs `hostUsers: false`; `--security-opt unmask=ALL` or `systempaths=unconfined` with Podman);
- a seccomp profile that allows creating user namespaces and mounting (the runtime default profile does not; `Unconfined` or a `Localhost` profile that allows `unshare`, `clone` with `CLONE_NEWUSER` and `mount`) and no profile of another kind (AppArmor, SELinux) that refuses the same;
- nodes with `user.max_user_namespaces` above zero;
- the step as a non-root user (the image's uid 10001) with `allowPrivilegeEscalation: false` and all capabilities dropped, which bubblewrap does not need.

What was observed: under rootless Podman with the platform's default container settings a non-root step creates user namespaces but fails to mount `/proc` ("Can't mount proc on /proc"); the same with all capabilities dropped, with `systempaths=unconfined`, and with seccomp unconfined; only a privileged container mounted it. The Kubernetes settings above are what the documentation of those fields requires and have not been run here.

What the pipeline does without them, which is the case today: the judge step runs, finds no working sandbox and says so; every outcome that would ask the maintainer for approval (a protected path changed, status 3 or 4) is refused with exit status 1 and "approval outcomes (3 and 4) need the sandbox", so the `judge` check is red and the change does not merge on the pipeline's say. A change to a protected path is judged by the maintainer running `sh scripts/ci/judge.sh refs/heads/main` on a machine that has the sandbox, and merged by the recorded administrator bypass. The tests of `tools/gates` that run the judge detect the sandbox with the judge's own probe: with it they require the real outcome, without it they require this refusal, and neither case is skipped.

## What the first run on the platform found

The first run of this pipeline on a development installation (the commit that introduced it, about 6 minutes in all) gave these results. Each entry says what was seen, what was done in this repository, and what the platform lacks.

| Step | Seen | Cause and action |
|---|---|---|
| `format`, `generated`, `lint`, `docs`, `dependencies` | succeeded | none |
| `architecture` | `make: *** [arch] Error 127` (command not found) | The `arch` target did not depend on the gate tools, so a step with an empty `bin/tools` could not find `covercheck`. Fixed: `arch` now depends on them like every other gate. |
| `shell` | the shellcheck stamp rule failed | The plain Go image has no `xz`, which unpacking the pinned shellcheck needs. Cure: the step image (below), which carries the tool. |
| `secrets` | exit 1 after 1 minute 50 | Not yet explained: the log of the step is needed (a shallow checkout fails the gate with a message, so a checkout that has the history but a different owner than the step's user is the next suspect). |
| `judge-test` | exit 2 after the module download, 2.8 Gi of a 4 Gi reservation | The end-to-end judge gate builds and tests the repository six times in one pod. Memory or the time limit is the suspected cause; the log is needed. |
| `judge` | "cannot fetch main from origin" | The step's checkout has no credentials for the remote. The judge step always fetches main from `origin` and never falls back to a ref the checkout already holds (a stale ref, or the main of a fork that the platform makes `origin`, could supply the rules); it also fails unless `HEAD` is `LAUNCHWAY_COMMIT` and, for a pull request, `LAUNCHWAY_PULL_REQUEST_INTO` is `main`. **The platform lacks** a way to say that a step's checkout must include the target branch (a fetch refs setting), or a variable that names the target branch's commit, so the fetched tip of main could be compared with it, and the repository's canonical address, so `origin` could be told from a fork (the platform gives `LAUNCHWAY_BRANCH`, `LAUNCHWAY_COMMIT`, `LAUNCHWAY_PULL_REQUEST_INTO` and no target commit; evidence: its pipeline reference lists the step environment). Until one exists the judge step fails with a clear message on a checkout without `main`. |
| `test` | skipped | It waits for every other step, so one failure skips it. |

## The step image

`make kernel-ci-image` builds `deploy/images/kernel-ci/Containerfile`: the pinned Go image (the release `go.mod` names, by digest) plus exactly `xz-utils`, `bubblewrap`, `git` and `make` at pinned package versions, the pinned gate tools (built from the versions in the Makefile, checked against the Go checksum database, and shellcheck against its pinned SHA-256) in `/opt/kernel-ci/tools`, and a non-root user (uid 10001). `make tools` copies a tool from there when its version and toolchain match, so a step downloads nothing. The image is to be built, scanned and stored in the installation's own registry, and `.launchway/pipeline.yaml` names it by digest in the `go` container; until it is pushed the file still names the plain Go image, which has none of the tools, `bubblewrap`, `git` or `make`: **no required check may be switched on for the pipeline until the image is pushed, scanned and named by digest in the `go` container**, because every step but the judge would fail. `make tools` verifies each baked tool against `SHA256SUMS`, recorded when the image was built, before it copies it. Publishing, by hand, with a reviewed result: `make kernel-ci-image`, then `podman tag localhost/kernel-ci:go1.27.5 REGISTRY/kernel-ci:go1.27.5`, `podman push --digestfile /tmp/kernel-ci.digest REGISTRY/kernel-ci:go1.27.5`, scan the pushed image with the installation's scanner, and put `image: REGISTRY/kernel-ci@$(cat /tmp/kernel-ci.digest)` on the `go` container of `.launchway/pipeline.yaml` (a protected change). The packages in the image are pinned to exact versions, not to an archive snapshot: see the comment in the Containerfile. The workspace must be writable by uid 10001 (the runner's file-system group setting); a pod that runs steps as another user needs the image's user changed, not the tools.

## The judge's approval outcomes

The judge exits with status 3 when a protected path changed and the change passes (the owner must approve), and with status 4 when the base's gates fail only because of the extension the change brings (the owner must approve despite that). Status 4 is never to be merged automatically.

On today's platform the judge step simply fails on every non-zero status, so the required check `kernel/judge` is red and the pull request cannot merge by the usual rules. In a pod without a sandbox the judge refuses these outcomes anyway, so a protected change always shows a red judge check there, with the judge's own sentence in the step log. The way past is a human act on the hosting side that the platform records:

- the target branch is protected, with the merge rules below (required checks, one approval that is not the author's, no self-approval);
- the owner reads the change's diff of the protected paths on the pull request page, and merges with the **administrator bypass**, giving a reason, which the platform keeps on the pull request and in its audit log. For status 4 the reason must say that the gates of the base were seen to fail and why.

When the platform can run a step in a sandbox, the step can pass on status 3 and 4 with an output, and an approval step guarded by that output can replace the bypass; the archtest that ties the pipeline to the Makefile then needs one more allowed line.

## What the hosting side must be set to

See "Hosting-side settings" in [the gates page](gates.md).

## The judge step cannot tell which repository it is in

The step compares the `origin` remote of its checkout with the repository address the project sets as the variable `judge_origin` (the pipeline takes it in through an input of that name, and fails the step when it is empty or unset; the address is not written in the pipeline file because the file is public), fetches `main` from that address by URL and never by remote name, and fails when they differ. The platform gives the step `LAUNCHWAY_COMMIT` (the commit the run was started for), `LAUNCHWAY_EVENT`, `LAUNCHWAY_BRANCH` and, for a pull request, `LAUNCHWAY_PULL_REQUEST_INTO`, but neither the repository the run belongs to nor the target branch's commit at the time the run started, so the judge cannot check that the `main` it fetches is the target commit the platform means, nor that `origin` is the repository the platform means rather than a fork it made `origin`. What the platform should supply to the step itself: the target repository's canonical address and the target commit. Until it does, the project must set the variable `judge_origin` (at the Repository, Project or Organization level) and the judge step fails until it is set.
