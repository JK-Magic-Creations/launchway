---
title: "Using pipelines"
level: how-to
status: next
question: "How will a person create, run, watch and approve a pipeline?"
---

# Using pipelines

**Question.** How will a person create, run, watch and approve a pipeline?

Nothing on this page is built. It describes what a person will do once the first pipeline slices exist, so that the pages and operations are built to match it. Names in code spans are the planned spelling.

**Up:** [Pipelines](../concepts/next/pipelines.md)  
**Down:** [Pipeline definition](../architecture/pipelines/definition.md) · [Using the shared library](library.md)

## Steps for one developer

1. Connect a Station. On the Stations page, make a join code for the default pool, then run the Station with it in a Kubernetes namespace or beside a local container engine. The page shows the Station connected.
2. Choose a repository: one the platform hosts, or one on an outside Git host through a connection.
3. Create the pipeline. The pipelines page offers starters chosen from the repository's files. Picking one commits `.launchway/pipeline.yaml`. A minimal file:

   ```yaml
   pipeline: build
   on:
     push:
       branches: [main]
   steps:
     test:
       image: registry.example/tools/go@sha256:0123abcd
       run: |
         go test ./...
     package:
       needs: test
       image: registry.example/tools/go@sha256:0123abcd
       run: |
         go build -o out/app ./cmd/app
       artifacts:
         - name: app
           paths: [out/app]
   ```

   The clone step `checkout` runs first by default and appears in the plan. A pipeline whose image already holds its code sets `checkout: false`.
4. Run it. Push to `main`, or press Start and fill in any inputs. Every way of starting checks the same inputs.
5. Watch the Flight. The Flight page shows the step graph, each step's live log, the reason any step waits, the files kept, test results and findings. A line of the log has a permalink.
6. Keep files. `artifacts` uploads to the platform's storage; the Flight page lists them for download. To push an image, a step runs the image builder from the native library with a registry credential reference:

   ```yaml
       secrets:
         REGISTRY_TOKEN: { store: kube, key: registry-token }
   ```

   The Station resolves the reference from its own secret store; the value never leaves the customer's side.
7. Approve. A step with `kind: approval` waits for a Clearance. A solo developer may clear their own, and the record says so.
8. Fix and re-run. Re-run failed steps only, or from a chosen step; earlier steps keep their results.

## What an enterprise adds

1. Use templates from the Organization's library with `uses` and `with` at an exact version (see [Using the shared library](library.md)).
2. Set Organization rules: protected definitions, required templates, standing checks, separation of duties on Clearances.
3. Create environments with locks, windows and checks, and Launch with `kind: deploy`.
4. Run pools of Stations per team or network zone, with accept rules and autoscaling.
5. Read delivery metrics, flaky tests and the attention list.

## What the platform refuses

| Refusal | Planned invariant |
|---|---|
| An unknown key, a cycle in `needs`, a library at a branch name | [PIPE-20, PIPE-23, PIPE-24](../architecture/pipelines/definition.md#invariants) |
| A literal secret value in the file | [PIPE-25](../architecture/pipelines/definition.md#invariants) |
| A pull request that edits its own definition runs the target branch's | [PIPE-9](../architecture/pipelines/index.md#invariants) |
| A step outside a Station's accept rules | [STN-3](../architecture/pipelines/execution.md#invariants) |
| Self-approval where separation of duties is on | [DLV-4](../architecture/pipelines/delivery.md#invariants) |

## Done when

- The Flight page shows every step succeeded, with logs and files.
- The Flight records the commit, the definition hash, the library versions and every image digest.
- The ledger shows the start, the finish and any Clearance.
