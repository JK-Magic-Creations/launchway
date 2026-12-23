---
title: "Using pipelines"
level: how-to
status: exists
question: "How does a person add a pipeline to a repository, run it and watch it?"
---

# Using pipelines

This page is what works today. Templates, approvals, deployments, pull-request Flights and checking a file from the command line are planned; see the [roadmap](../roadmap.md).

## Goal

Keep a repository on the platform, add a pipeline file to it, register the pipeline, start a [Flight](../glossary.md#flight) and watch it to its end.

## Before you start

- An Organization on a Launchway server whose Git transport has a public `https` address, and an [API token](command-line.md) whose role may create repositories and pipelines and run them.
- The `launchway` command line, signed in:

  ```sh
  launchway auth login --server https://launchway.example.com --org acme --token-stdin
  ```

- A [Station](../glossary.md#station) that has joined the Organization and runs work: see [Run a Station](run-a-station.md). A Station started with `--no-secrets` is enough for this page.
- A container image for your build, in a registry your Station can pull from, referenced by digest.

## How a Flight runs

```mermaid
%% alt: A Flight is started by a person or a push; the server queues the reading of the pipeline file; a Station claims it, reads the file at the commit with a credential made for that one item, and reports it; the server plans the steps; the Station claims each, clones with a credential made for it, runs it and reports; the server records the result in the ledger.
sequenceDiagram
  participant D as Developer
  participant S as Launchway server
  participant T as Station (your side)
  D->>S: start a Flight, or git push
  T->>S: claim the work (outbound connection)
  S-->>T: the repository, and a credential that reads it for this item only
  T->>T: read .launchway/pipeline.yaml at the commit
  T->>S: the file and its commit
  S->>S: plan the steps and queue those that are ready
  T->>S: claim a step
  S-->>T: the step, and a credential to clone it
  T->>T: clone the commit, pull the image, run the commands
  T->>S: log, files and the result
```

*Figure: the server plans and records; the Station does the work on your side and opens every connection.*

## Steps

1. **Make a repository.**

   ```sh
   launchway git create-repository --yes --name payments --visibility private
   ```

2. **Add the pipeline file.** Commit this file as `.launchway/pipeline.yaml` and push it to `main`, with a token as the password:

   ```yaml
   # .launchway/pipeline.yaml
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

   There is no clone step to write: every step starts with a checkout of the Flight's commit. A pipeline whose image already holds its code sets `checkout: false`.

   An image that several steps run in is named once under `containers`, and a step picks it with `container: name`. A database for the tests is a container with `service: true`: it runs beside the step, which reaches it at `localhost`. See [a container](../reference/pipeline-file.md#a-container-containersname).

3. **Register the pipeline.** Read the repository's id, then make the pipeline and link it to the repository. The address is the repository's own, as the server publishes it:

   ```sh
   launchway git get-repository payments --output json
   launchway pipelines create-pipeline --name build --repository-url https://git.example.com/acme/payments.git --repository-id <repository-id>
   ```

   With one pool of Stations in the Organization the pipeline runs on it; with more, add `--pool-id`. Registering starts no Flight, even though the branch already holds the file: start one, or push.

4. **Start a Flight.** Push to `main` again, or start one:

   ```sh
   launchway pipelines start-flight build --ref main
   ```

5. **Watch it.** The answer of the start names the Flight's id.

   ```sh
   launchway pipelines list-flights build
   launchway pipelines get-flight <flight-id>
   launchway pipelines list-flight-steps <flight-id>
   launchway pipelines read-step-log-text <flight-id> test
   ```

   To see the pipeline file as the Station read it, with the commit it was read at, wherever the repository is hosted:

   ```sh
   launchway pipelines get-pipeline-file build
   launchway pipelines get-pipeline-file build --flight 7
   ```

   To have it read now, without a run, for a pipeline that has not run yet or to check a change you pushed:

   ```sh
   launchway pipelines ask-file-read build --ref main
   launchway pipelines get-file-read build <read-id>
   ```

   The first command gives the id of the read. The second says when it is done, or why it could not be: no Station of the pool is connected, the credential was refused, or there is no file at that ref. Then `get-pipeline-file` shows the file with its problems.

   The file is shown as it is in the repository. A password typed into it is seen by everyone who may see the pipeline (`pipelines.read`), so name a secret there and never write one. The text stays until the pipeline is removed, also when its repository on this server was deleted. A file without `steps` is no pipeline file and is not kept. When the pipeline names a credential, another definition path takes `pipelines.credentials` and a passkey of the last five minutes, since the credential would read that file.

   After you change the repository, the file or the default branch of a pipeline, the file of before is not shown any more: start a Flight, or ask for a read, to see the new one. The same holds for a Flight that ran before the server kept where a file came from.

6. **Stop it, or run it again.** A cancel takes a reason, which everyone who opens the Flight can read. Steps with `when: always` still clean up, for at most 15 minutes; the answer says until when, and a second cancel stops them too. A Flight that ended runs again whole, from the steps that failed, or from the ones you name; `plan-rerun` says first what would run and what would be taken over. A [divided step](../reference/pipeline-file.md#split) runs again whole by its name (`test`) or one part of it (`test.3`), with the same items as before; `--divide-again` deals them anew. `list-flight-splits` shows its parts, with the slowest named, and `list-split-items` what one of them had to do.

   ```sh
   launchway pipelines cancel-flight <flight-id> --reason "The change was withdrawn"
   launchway pipelines plan-rerun <flight-id> --failed
   launchway pipelines rerun-flight <flight-id> --failed
   ```

   To have a newer push to a branch stop the runs of older ones, write `supersede: true` in the pipeline file.

### See which tests failed

Name the files your test tool writes, and the platform reads them when the step ends:

```yaml
  test:
    image: registry.example/tools/go@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
    run: go test -json ./... > tests.json
    reports: { tests: tests.json }
```

JUnit XML, which most tools can write, `go test -json` and a dozen other formats are read. The step still fails or succeeds by its commands. `launchway pipelines list-flight-test-failures <flight>` prints the tests that failed with their messages, and `launchway pipelines list-test-failures <pipeline> --flaky true` the ones that also passed at the same commit. The values of the step's secrets are hidden in what is kept.

## What you should see

- The Flight ends `succeeded`, with both steps `succeeded`.
- The Flight records the commit it ran and each step the digest of its image.
- The Organization's ledger shows the start, the finish and each credential given to a Station.

## How the Station reads your repository

For a repository the platform hosts, the pipeline is linked to it (`repository_id`; when you leave it out and give the repository's own HTTPS address, the server makes the link itself if you may read the repository, and refuses the pipeline if there is none you may read), and no credential of yours is needed. When a Station holds the reading of the file or a step, the server gives it a credential made for that one item: it reads that one repository, never pushes, works only while the Station holds the item, and is stored nowhere. Git on the Station gets it through the environment of the Git process, so it is not on a command line, not in the workspace's configuration and not in the step's environment or log.

It does not cover another repository. With submodules on, a submodule in another repository of this server fails the whole checkout, a public one too. A pipeline that names a credential of its own (a `credential` reference) is given that one instead, which needs a [grant](../architecture/pipelines/execution.md) and a secret store on the Station; that is also how a repository on another host is read.

## What can go wrong

| Symptom | Cause | Fix |
|---|---|---|
| The push starts no Flight. | The event does not match `on`, the pipeline is not linked to the repository, or it was linked after the push. | Adjust `on`; make the pipeline with `repository_id`; push again, or start the pipeline yourself. |
| The Flight waits with "The Git server did not answer". | The Git server restarts, or the Station cannot reach it. | Nothing: the file is read again after 10 seconds and then after longer pauses, for about 40 minutes. A Git server that stays away fails the Flight with the cause `git_unreachable`. |
| The Flight fails with "the Git server refused the credential". | The pipeline is linked to no hosted repository and names no credential that works. | Link it (`repository_id`), or name a credential and grant it. |
| The Flight fails with "the Git server could not be reached". | The Station cannot reach the repository's address, or does not trust its certificate. | Open the way from the Station, or pass its authority with `--git-ca-file`. |
| A step waits and never starts. | No Station of the pipeline's pool is connected. | Start a Station of the pool; the wait reason says so. |
| The file is refused when planned. | An unknown key, a cycle in `needs`, or a value that does not fit. | Fix the line the problem names; see the [file reference](../reference/pipeline-file.md). |

## What an enterprise adds

Planned: templates from the Organization's library, Organization rules such as protected definitions and separation of duties, environments with locks and Launches, and delivery metrics. Built: pools of Stations for each team or network zone.

## Next

- [Pipelines](../concepts/next/pipelines.md): what a pipeline guarantees.
- [Pipeline definition](../architecture/pipelines/definition.md): every key of the file.
