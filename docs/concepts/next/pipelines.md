---
title: "Pipelines"
level: concepts
status: in-development
question: "What is a pipeline, what does a person do with one, and what will the platform guarantee about it?"
---

# Pipelines

**In short.** A pipeline will be a file in the repository that lists steps, each a container image plus commands. A Flight, one run of it, will be planned and recorded by the server and carried out by a Station on the customer's side, so secrets and network access never leave the customer. Every Flight will pin what it used, so a re-run runs the same thing, and every wait or skipped start will record its reason.

::: warning Building
What is built: a pipeline is a record of a Project, made, read, changed, archived, trashed and restored through the API; its file is read and checked; a push, or a person, starts a Flight at a branch, tag or commit; a Station reads the file at that commit, runs each step in a container or a Kubernetes pod, resolves the step's secrets and hides them in its output, and reports how each step ended; an administrator grants secret references to pipelines; a step's log is read through the API while the step runs, and its artifacts are stored, listed and downloaded. What is not built: pages that show logs and artifacts, Clearances and Launches, and the guarantees below are the design the code is written against.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Pipelines architecture](../../architecture/pipelines/index.md) · [Using pipelines](../../guide/pipelines.md) · [Stations](stations.md)

A **pipeline** is the set of steps a person defines to build, test and deliver the code of a repository. A **step** is a container image plus the commands run in it. A **Flight** is one run of a pipeline, carried out by a [Station](stations.md) on the customer's side. The first ability is a pipeline that clones a repository, runs any code in any language, and uploads files to the platform's storage or an image to a container registry.

## The problem it solves

A build that runs on a vendor's machines needs the customer's secrets sent to them, and a build that runs on the customer's machines usually needs an inbound path opened to them. A pipeline that floats with the latest version of a shared step can change behavior with no commit. A pipeline that silently does not start leaves a team waiting with no reason. The design keeps work and secrets on the customer's side, pins everything a Flight uses, and records a reason for every start and every wait.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Create | Pick a starter; it is committed as `.launchway/pipeline.yaml`. | The same, from the Organization's library templates. |
| Run | Push, or start by hand with typed inputs. | Triggers, schedules, merge queue, Organization rules. |
| Watch | Live logs, graph, tests, files on the Flight page. | The same, plus standing checks and policies. |
| Approve | Self-approval on by default, recorded. | Separation of duties, quorum, Clearances in chat. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Same input, same Flight | A Flight runs the definition, library versions and image digests it recorded, and a re-run uses them again. | [PIPE-1, PIPE-8](../../architecture/pipelines/index.md#invariants) |
| Definitions live in Git | A browser edit is a commit; nothing outside Git starts a Flight. | [PIPE-2](../../architecture/pipelines/index.md#invariants) |
| A reason for everything that did not happen | Every event that started nothing and every wait carries a reason. | [PIPE-5](../../architecture/pipelines/index.md#invariants), [DLV-1](../../architecture/pipelines/delivery.md#invariants) |
| Secrets stay with the customer | Values are resolved on the Station and never reach the platform. | [STN-5, STN-6](../../architecture/pipelines/execution.md#invariants) |
| Outbound only | The Station opens every connection. | [STN-1](../../architecture/pipelines/execution.md#invariants) |
| Rollback is never blocked | No policy, lock or freeze stops a rollback. | [DLV-6](../../architecture/pipelines/delivery.md#invariants) |
| Records as a side effect | Starts, finishes, Clearances, secret use and Launches are entries written with the change. | [PIPE-10](../../architecture/pipelines/index.md#invariants) |

## How it fits

```mermaid
%% alt: A person or a trigger starts a Flight on the server; the server records it and queues steps; a Station claims them and reaches the customer's Git, secrets and registry.
flowchart LR
  P["person, trigger or agent"]
  S["Launchway server"]
  T["Station (customer side)"]
  C["customer Git, secrets, registry"]
  O["platform storage"]
  P -- "start Flight" --> S
  T -- "claims steps, sends logs and results" --> S
  T -- "clone, resolve secrets, push images" --> C
  T -- "log parts and files" --> O
```

*Figure: the server plans and records, and only the Station touches the customer's systems.*

## What it is not

It is not a hosted build farm that holds the customer's secrets; Stations run on the customer's side. It is not the Git host; see [Git hosting](git-hosting.md). It does not judge what a step's commands do; see [your pipeline is yours](../your-pipeline-is-yours.md).

## Go deeper

- [Pipelines architecture](../../architecture/pipelines/index.md), [Pipeline definition](../../architecture/pipelines/definition.md), [Pipeline execution](../../architecture/pipelines/execution.md), [Delivery](../../architecture/pipelines/delivery.md).
- [Using pipelines](../../guide/pipelines.md).
- [Feature ledger](../../reference/feature-ledger.md) and [roadmap](../../roadmap.md).
