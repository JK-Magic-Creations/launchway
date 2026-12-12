# What the pipeline needs that the platform does not express yet

`.launchway/pipeline.yaml` is written in the syntax the platform accepts today, and `launchway validate` reports nothing on it. These are the things the kernel's pipeline needs that the platform cannot say yet, and what the pipeline uses meanwhile. None of them makes a gate optional: every gate is a blocking step.

| What the pipeline needs | What it uses meanwhile |
|---|---|
| A service for the steps that need it (the throwaway database), and none for the others | The platform starts every service in every step's pod, so every step has the database and pays its cpu and memory. A step cannot say which services it wants. |
| A cache entry that expires, keyed by the tool versions in the Makefile | The `go` cache is keyed by `go.sum` with `fallback: none` (an exact key, no older entry is ever reused, so nothing stale is built on); the `tools` cache is keyed by the whole `Makefile`, so any edit of it reinstalls the tools. Entries age out under the platform's own policy. |
| One default image for every step | Every step names the container `go`, which is the pinned Go image. |
| An approval step that runs only when the judge exits with status 3 or 4 | A step that fails is the approval gate: see "The judge's approval outcomes" below. The approval step kind cannot be a required check of a branch rule once a condition has skipped it, and a step cannot read the exit status of another. |
| A pod in which the judge can build its sandbox (bubblewrap: user namespaces and a fresh `/proc`) | The kernel's image carries bubblewrap as a non-root user. Under rootless Podman with the platform's default container settings it creates user namespaces but cannot mount a new `/proc` (the container's `/proc` is masked: "Can't mount proc on /proc: Operation not permitted"), and it fails the same with every capability dropped or seccomp unconfined; only a privileged container worked. A Kubernetes pod would need a user-namespace pod (`hostUsers: false`), `procMount: Unmasked` and a seccomp profile that allows user namespaces. Without that the judge finds no working sandbox and refuses every outcome that asks for approval (exit status 1, "approval outcomes (3 and 4) need the sandbox"), which keeps the `judge` check red on a protected change. The 17 tests of `tools/gates` that run the judge with its sandbox fail in such a pod too (the rest of the `test` step passes); they are not skipped. |
| A checkout with the whole history and the target branch | The platform checks out one commit. The judge step fetches the missing history and `origin/main` first, with two lines of the pipeline file, and needs a remote called `origin` that the step may read. |
| The judge script taken from the target branch | The platform runs the files of the change's checkout. The judge step copies `scripts/ci/judge.sh` out of `origin/main` into `/tmp` and runs that copy; the pipeline file itself is the target branch's, because a pull request's run reads the default branch's pipeline. |
| A step image with `xz`, `bubblewrap`, `git`, `make`, the pinned gate tools and a non-root user | The kernel's own image, `deploy/images/kernel-ci/Containerfile` (see below). Until it is pushed, `.launchway/pipeline.yaml` names the pinned Go image, in which the `shell` step and every step that runs `make tools` fail (no `xz`) and the judge has no sandbox. |

## The step image

`make kernel-ci-image` builds `deploy/images/kernel-ci/Containerfile`: the pinned Go image (the release `go.mod` names, by digest) plus exactly `xz-utils`, `bubblewrap`, `git` and `make` at pinned package versions, the pinned gate tools (built from the versions in the Makefile, checked against the Go checksum database, and shellcheck against its pinned SHA-256) in `/opt/kernel-ci/tools`, and a non-root user (uid 10001). `make tools` copies a tool from there when its version and toolchain match, so a step downloads nothing. The image is to be built, scanned and stored in the installation's own registry, and `.launchway/pipeline.yaml` names it by digest in the `go` container; until it is pushed the file still names the plain Go image. The workspace must be writable by uid 10001 (the runner's file-system group setting); a pod that runs steps as another user needs the image's user changed, not the tools.

## The judge's approval outcomes

The judge exits with status 3 when a protected path changed and the change passes (the owner must approve), and with status 4 when the base's gates fail only because of the extension the change brings (the owner must approve despite that). Status 4 is never to be merged automatically.

On today's platform the judge step simply fails on every non-zero status, so the required check `kernel/judge` is red and the pull request cannot merge by the usual rules. In a pod without a sandbox the judge refuses these outcomes anyway, so a protected change always shows a red judge check there, with the judge's own sentence in the step log. The way past is a human act on the hosting side that the platform records:

- the target branch is protected, with the merge rules below (required checks, one approval that is not the author's, no self-approval);
- the owner reads the change's diff of the protected paths on the pull request page, and merges with the **administrator bypass**, giving a reason, which the platform keeps on the pull request and in its audit log. For status 4 the reason must say that the gates of the base were seen to fail and why.

When the platform can run a step in a sandbox, the step can pass on status 3 and 4 with an output, and an approval step guarded by that output can replace the bypass; the archtest that ties the pipeline to the Makefile then needs one more allowed line.

## What the hosting side must be set to

See "Hosting-side settings" in [the gates page](gates.md).
