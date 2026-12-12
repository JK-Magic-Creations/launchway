---
title: "Design principles"
level: concepts
status: exists
question: "Which principles shape the platform, and which part carries each?"
---

# Design principles

**Question.** Which principles shape the platform, and which part carries each?

**Up:** [Concepts](index.md)  
**Down:** [Architecture](../architecture/index.md)

A **design principle** is a choice that holds across the parts of the platform. Each row names the part that carries it and the status of that part. A principle is listed only when a part carries it or the design states it; a principle whose part is not built says so.

## The principles

| Principle | What it means | Carried by | Status |
|---|---|---|---|
| Isolation is enforced in the database, not by convention. | The rule that keeps an Organization's data from another is a row-level policy, so no query can leave it out. | [Organizations and isolation](tenancy.md), [data layer](data-layer.md) | Exists |
| Every state change leaves records. | A change is recorded in the same transaction as the change, so the record exists if and only if the change does. Each Organization has an insert-only ledger and the installation has its own trail; the record store that reads them as a dependency graph, an inventory and a change ledger is not built. | [Entry ledger](ledger.md), [Records](next/records.md), [API](api.md) | In development: the ledger and the trail are on the `records` branch |
| Work is bounded. | Every transaction, expression, request, stream and job has a stated bound on time or work, and a test asserts the bounds that do not depend on the machine. | [Data layer](data-layer.md), [expression language](expressions.md), [API](api.md), [job queue](job-queue.md), [scale model](scale-model.md) | Exists for the data layer, expressions and the job queue; in development for the API |
| One expression language. | Every condition and computed value is written in one language, checked when saved and metered when run. | [Expression language](expressions.md) | Exists |
| Secret values stay with the customer. | The service holds references to secrets, and they are resolved on the customer's side by the [Station](next/stations.md). | [Stations](next/stations.md) | Next |
| Your pipeline is yours. | The platform offers defaults and suggestions and does not control what a person does in their own pipeline or environment. | [Your pipeline is yours](your-pipeline-is-yours.md), [protected pipeline definitions](protected-pipeline-definitions.md) | Next |
| Contract first. | One document describes every operation; a route that is not in it does not exist, and a change may add to it but not break it. | [API](api.md) | In development |

## What a principle is not

A principle is not a feature. It does not say a part is complete: the status column does. It also does not bind how anyone develops the platform's code; that is described in [Developing Launchway](../development/index.md) and binds no one who uses the platform.

## Go deeper

- [Security model](security-model.md): which threats these principles answer.
- [Architecture](../architecture/index.md): the invariants, with the check that holds each.
