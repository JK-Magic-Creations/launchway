---
title: Roadmap
level: frame
status: exists
question: What exists, what is in development and what is next?
---

# Roadmap

**Question.** What exists, what is in development and what is next?

The status of a part is one of **Exists** (on the main branch, covered by the checks), **In development** (on a branch or being written) and **Next** (not built, or built only in part as stated). The page carries no dates and orders nothing within a status.

## Now

| Area | Status | What it provides |
|---|---|---|
| [Organizations and isolation](concepts/tenancy.md) | Exists | Organizations isolated by a row-level policy, with a lifecycle and deletion. |
| [Data layer](concepts/data-layer.md) | Exists | Bounded connections and transactions, four logins, checked migrations, generated queries. |
| [Expression language](concepts/expressions.md) | Exists | One expression language, checked on save and metered when run. |
| [Job queue](concepts/job-queue.md) | Exists | Background work in the database, fair between Organizations. |
| [Encryption at rest](concepts/encryption-at-rest.md) | Exists | Secrets and customer content sealed under a key of each Organization. |
| [Data classification](concepts/data-classification.md) | Exists | Every column declares its class; the build refuses a protected value in the clear. |
| [API](concepts/api.md) | Exists | One contract, one error shape, idempotency and the ledger entry in the effect's transaction. |
| [Web application](concepts/web-app.md) | Exists | The frame, the generated client and the pages that show the server's state and contract. |
| [Modules](concepts/modules.md) | In development | One manifest for what a feature adds, checked at start, and a unit of work that refuses a change with no entry. |

## Next

Each item links to the page that states what is fixed.

- [Stations](concepts/next/stations.md): the program on the customer's side that connects outbound only.
- [Storage placement](concepts/next/storage-placement.md): one interface for stored bytes, with a placement chosen per Organization.
- [Records](concepts/next/records.md): one record store seen as a dependency graph, an inventory and a change ledger.
- [Identity and access](concepts/next/identity-and-access.md): people, Stations and automated agents under one permission system.
- Pipelines and Flights, and delivery (Launches and Clearances): named in the [product model](concepts/product-model.md#delivery); the two pages below state what is fixed about who controls a pipeline.
- [Your pipeline is yours](concepts/your-pipeline-is-yours.md) and [protected pipeline definitions](concepts/protected-pipeline-definitions.md): what the platform controls in a pipeline and what it leaves to the Organization.

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md)
