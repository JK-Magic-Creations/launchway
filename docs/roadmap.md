---
title: Roadmap
level: frame
status: exists
question: What exists, and what is scheduled for the next four weeks?
---

# Roadmap

**Question.** What exists, and what is scheduled for the next four weeks?

The status of a part is one of **Exists** (on the main branch, covered by the checks; shown on its page as **Built**), **In development** (on a branch or being written; shown as **Building**) and **Next** (not built, or built only in part as stated; shown as **Planned**). The scope below covers the next four weeks, to about 2027-01-11. It is set again every Friday: what was finished moves to **Now**, and the scope is extended to four weeks ahead.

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

## The next four weeks (to about 2027-01-11)

| Area | Scope | State |
|---|---|---|
| Git hosting | Clone and push over HTTPS. Push rules that refuse a force push, the deletion of the default branch and the move of a tag by default. Basic repository pages. | In development. The repository record, its creation, reading, renaming, archiving and trash, and the push commit with its ref log are specified and partly built; the Git server role is next. See [Git hosting](concepts/next/git-hosting.md) and [Git hosting design](architecture/git/index.md). |
| Pipelines | The first ability end to end: a Station runs a step in the user's image, clones a repository, shows logs, and uploads to platform storage or to an outside registry, started by hand. | Planned. See [Pipelines](concepts/next/pipelines.md) and [Pipeline definition](architecture/pipelines/definition.md). |
| Stations | Join with a code, claim work, run it. | The design is written and the first branch is open. See [Stations](concepts/next/stations.md) and [Pipeline execution](architecture/pipelines/execution.md#enrollment-and-identity). |
| Device management | Device records (slice D0); the role-server foundation (slices R0 to R3), with the device server skeleton (D1) as its integration deliverable; desktop agent enrollment on Linux, macOS and Windows laptops (D2). | Planned. See [Device management](concepts/next/devices.md), [Devices design](architecture/devices/index.md) and [Server roles and placement](architecture/server-roles.md). |
| Kernel | Fixes as the work above needs them. | Continuing. The module interface is on `main`; see [Modules](concepts/modules.md). |

The [feature ledger](reference/feature-ledger.md) lists these capabilities row by row, with their status. The questions that were open are decided on 2026-12-13 and recorded on [decisions](open-decisions.md).

Later work is planned and appears here when it is scheduled.

Related pages that state what is fixed about who controls a pipeline: [your pipeline is yours](concepts/your-pipeline-is-yours.md) and [protected pipeline definitions](concepts/protected-pipeline-definitions.md).

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md) · [Decisions](open-decisions.md)
