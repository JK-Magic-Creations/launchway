# What the pipeline needs that the platform does not express yet

`.launchway/pipeline.yaml` is written in the syntax the platform accepts today, and `launchway validate` reports nothing on it. These are the things the kernel's pipeline needs that the platform cannot say yet, and what the pipeline uses meanwhile. None of them makes a gate optional: every gate is a blocking step.

| What the pipeline needs | What it uses meanwhile |
|---|---|
| A service for the steps that need it (the throwaway database), and none for the others | The platform starts every service in every step's pod, so every step has the database and pays its cpu and memory. A step cannot say which services it wants. |
| A cache entry that expires, keyed by the tool versions in the Makefile | The `go` cache is keyed by `go.sum` with `fallback: none` (an exact key, no older entry is ever reused, so nothing stale is built on); the `tools` cache is keyed by the whole `Makefile`, so any edit of it reinstalls the tools. Entries age out under the platform's own policy. |
| One default image for every step | Every step names the container `go`, which is the pinned Go image. |
| An approval step that runs only when the judge exits with status 3 or 4 | A step that fails is the approval gate: see "The judge's approval outcomes" below. The approval step kind cannot be a required check of a branch rule once a condition has skipped it, and a step cannot read the exit status of another. |
| A sandbox for the judge (bubblewrap with user namespaces) in the step's pod | None. The pinned Go image has no bubblewrap, and a pod's restricted profile normally forbids the user namespaces it needs, so the judge runs without a sandbox and refuses every outcome that asks for approval (exit status 1, "approval outcomes (3 and 4) need the sandbox"). |
| A checkout with the whole history and the target branch | The platform checks out one commit. The judge step fetches the missing history and `origin/main` first, with two lines of the pipeline file, and needs a remote called `origin` that the step may read. |
| The judge script taken from the target branch | The platform runs the files of the change's checkout. The judge step copies `scripts/ci/judge.sh` out of `origin/main` into `/tmp` and runs that copy; the pipeline file itself is the target branch's, because a pull request's run reads the default branch's pipeline. |
| A step image that can unpack the shellcheck archive (`xz`) | None. The pinned Go image has no `xz`, so installing the pinned shellcheck fails, and the `shell` step and every step that runs `make tools` (the `test` step among them) fail with it; no gate is weakened. A runner image with `xz-utils` (and `bubblewrap`, below) fixes both. |
| A step image with the tools of the judge's own tests (bubblewrap, a working user namespace) | None. The `judge-test` step and the tests of `tools/gates` run the judge with its sandbox, so they cannot pass in a pod that has none; they fail there, loudly, and are not made optional. Until the runner image provides it, `make check` on a laptop is where they pass. |

## The judge's approval outcomes

The judge exits with status 3 when a protected path changed and the change passes (the owner must approve), and with status 4 when the base's gates fail only because of the extension the change brings (the owner must approve despite that). Status 4 is never to be merged automatically.

On today's platform the judge step simply fails on every non-zero status, so the required check `kernel/judge` is red and the pull request cannot merge by the usual rules. In a pod without a sandbox the judge refuses these outcomes anyway, so a protected change always shows a red judge check there, with the judge's own sentence in the step log. The way past is a human act on the hosting side that the platform records:

- the target branch is protected, with the merge rules below (required checks, one approval that is not the author's, no self-approval);
- the owner reads the change's diff of the protected paths on the pull request page, and merges with the **administrator bypass**, giving a reason, which the platform keeps on the pull request and in its audit log. For status 4 the reason must say that the gates of the base were seen to fail and why.

When the platform can run a step in a sandbox, the step can pass on status 3 and 4 with an output, and an approval step guarded by that output can replace the bypass; the archtest that ties the pipeline to the Makefile then needs one more allowed line.

## What the hosting side must be set to

See "Hosting-side settings" in [the gates page](gates.md).
