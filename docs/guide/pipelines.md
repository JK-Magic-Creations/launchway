---
title: "Using pipelines"
level: how-to
status: next
question: "How will a person create, run, watch and approve a pipeline?"
---

# Using pipelines

::: warning Planned
Pipelines are not built yet. This guide is the worked example the first pipeline slice is built to match. Every file and key below is the **planned format**, and every result is written as what you will see once the slice ships. Follow the [roadmap](../roadmap.md) for progress.
:::

## Goal

Add a pipeline to a repository that clones the code, runs a script in a container image, and uploads the result to the platform's storage. Then watch the [Flight](../glossary.md#flight), approve a step and re-run it.

## Before you start

- An Organization on a Launchway server, and a role that may create pipelines in it.
- A repository: one the platform hosts, or one on an outside Git host linked by a [connection](../glossary.md#connection).
- A place to run a [Station](../glossary.md#station): a Kubernetes namespace, or a machine with a container engine. The Station connects out to the server; nothing needs to reach it.
- A container image for your build, in a registry your Station can pull from, referenced by digest.

## How a Flight runs

```mermaid
%% alt: A push reaches the server, which plans the Flight from the pipeline file at that commit and queues its steps; the Station claims each step, clones, runs it and uploads files; the server records the result in the ledger.
sequenceDiagram
  participant D as Developer
  participant S as Launchway server
  participant T as Station (your side)
  participant O as Platform storage
  D->>S: git push to main
  S->>S: read .launchway/pipeline.yaml at the commit, plan, write the Flight and ledger entry
  T->>S: claim the next step (outbound connection)
  S-->>T: step, lease and fence
  T->>T: clone the commit, pull the image by digest, run the commands
  T->>O: upload logs and artifacts
  T->>S: finish with the fence
  S->>S: record the result in the same transaction as its ledger entry
  S-->>D: Flight page: graph, live logs, files
```

*Figure: the server plans and records; the Station does the work on your side and opens every connection.*

## Steps

1. **Connect a Station.** Open Settings, then Stations. Make a pool if the Organization has none, choose how many Stations may use the code and for how long, and press "Issue a join code". The page shows the code once, with the commands that use it: for one machine, `station join` and then `station run`; for Kubernetes, the `kubectl create secret` line and the chart values. The Station creates its own key pair and joins the pool.

   You should see the Station listed on the same page as Active, with its labels and when it was last seen. A Station revoked from that page shows as Revoked.

2. **Add the pipeline file.** Commit this file as `.launchway/pipeline.yaml` (planned format):

   ```yaml
   # .launchway/pipeline.yaml (planned format)
   pipeline: build
   on:
     push:
       branches: [main]
   steps:
     test:
       image: registry.example/tools/go@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
       run: |
         go test ./...
     package:
       needs: test
       image: registry.example/tools/go@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
       run: |
         mkdir -p out
         go build -o out/app ./cmd/app
         sha256sum out/app > out/app.sha256
       artifacts:
         - name: app
           paths: [out/app, out/app.sha256]
   ```

   There is no clone step to write: the `checkout` step runs first by default and appears in the plan. A pipeline whose image already holds its code sets `checkout: false`. The pipelines page can also offer a starter chosen from the repository's files and commit it for you.

3. **Check it before you push.** The command line checks a file offline with the same parser the server uses:

   ```sh
   launchway validate .launchway/pipeline.yaml
   ```

   You should see the planned steps in order: `checkout`, `test`, `package`.

4. **Start a Flight.** Push to `main`, or press Start on the pipeline page and fill in any inputs. Every way of starting checks the same inputs.

5. **Watch it.** The Flight page shows the step graph, each step's live log, the reason any step is waiting, test results and the files kept. Each log line has a permanent link.

   You should see three steps succeed, and `app` listed under the Flight's files for download.

6. **Push an image instead of a file (optional).** A step that pushes to a registry gets its credential by reference:

   ```yaml
       secrets:
         REGISTRY_TOKEN: { store: kube, key: registry-token }
   ```

   The Station resolves the reference from its own secret store. The value never leaves your side.

7. **Require an approval (optional).** A step with `kind: approval` waits for a [Clearance](../glossary.md#clearance). A solo developer may clear their own, and the record says so.

8. **Fix and re-run.** Re-run only the failed steps, or from a chosen step. Earlier steps keep their results, and the re-run uses the same commit, definition, library versions and image digests as the first run.

## What you should see

- The Flight page shows every step succeeded, with logs and files.
- The Flight records the commit, the definition hash, the library versions and every image digest it used.
- The Organization's ledger shows the start, the finish and any Clearance.

## What can go wrong

| Symptom | Cause | Fix |
|---|---|---|
| The push starts no Flight. | The event does not match `on`. Every event that starts nothing records a reason. | Read the reason on the pipeline's events list; adjust `on`. |
| A step waits and never starts. | No connected Station accepts the step's image class or repository. | The wait reason names the rule; check the Station's accept rules ([STN-3](../architecture/pipelines/execution.md#invariants)). |
| The file is refused when planned. | An unknown key, a cycle in `needs`, or a library pinned to a branch name. | Fix the line the problem names ([PIPE-20, PIPE-23, PIPE-24](../architecture/pipelines/definition.md#invariants)). |
| The file is refused for a secret. | A literal secret value in the file. | Use a reference under `secrets` ([PIPE-25](../architecture/pipelines/definition.md#invariants)). |
| A pull request's edit to the pipeline is ignored. | A pull-request Flight runs the target branch's definition. | Merge the change to the pipeline first ([PIPE-9](../architecture/pipelines/index.md#invariants)). |
| You cannot clear your own approval. | The Organization turned on separation of duties. | Ask another member ([DLV-4](../architecture/pipelines/delivery.md#invariants)). |

## What an enterprise adds

The same file, with layers on top: templates from the Organization's library with `uses` and `with` at an exact version; Organization rules such as protected definitions, required templates and separation of duties; environments with locks and windows, and Launches with `kind: deploy`; pools of Stations per team or network zone; delivery metrics and flaky-test reports.

## Next

- [Using the shared library](library.md): move the steps above into a template and pin it.
- [Pipelines](../concepts/next/pipelines.md): what a pipeline guarantees.
- [Pipeline definition](../architecture/pipelines/definition.md): every key of the file.
