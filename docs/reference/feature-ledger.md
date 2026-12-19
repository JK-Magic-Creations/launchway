---
title: "Feature ledger"
level: reference
status: next
question: "Which capabilities does the platform specify, and where is each specified?"
---

# Feature ledger

**Question.** Which capabilities does the platform specify, and where is each specified?

The ledger lists what is built and what is scheduled for the next four weeks, and is updated as work lands. Later work is planned and is added here when it is scheduled. Each page below lists capabilities of one area, one row each, with the section that specifies it. A design note states what the design does beyond the plain capability; a dash means the row needs none.

Status is **Planned** (specified, not built), **Building** (on a branch or partly on `main`) or **Built** (on `main`, carried by the kernel part linked). A row that names a planned capability does not describe working software.

Decisions that affect a row, made on 2026-12-13, are on [decisions](../open-decisions.md); the order of work is on the [roadmap](../roadmap.md).

**Up:** [Reference](index.md) · [Roadmap](../roadmap.md)

## Areas

<!-- status:areas -->
| Area | Rows | Built | Building | Planned |
|---|---|---|---|---|
| [Delivery](features/delivery.md) | 1 | 1 | 0 | 0 |
| [Device management](features/devices.md) | 9 | 2 | 1 | 6 |
| [Git access and integration](features/git-access-and-integration.md) | 20 | 3 | 2 | 15 |
| [Git hosting](features/git-hosting.md) | 41 | 5 | 12 | 24 |
| [Kernel parts](features/kernel-parts.md) | 45 | 26 | 16 | 3 |
| [Pipeline definition](features/pipeline-definition.md) | 36 | 31 | 3 | 2 |
| [Pipeline execution](features/pipeline-execution.md) | 81 | 11 | 10 | 60 |
| [Pipelines](features/pipelines.md) | 21 | 1 | 1 | 19 |
| **All areas** | **254** | **80** | **45** | **129** |
<!-- /status:areas -->

There are no rows yet for the shared library, extensions, pull requests and review, or machines and images: nothing in them is built or scheduled in the next four weeks. Their design is on the [Architecture](../architecture/index.md) pages.

## What each area covers

- [Pipeline definition](features/pipeline-definition.md): Files and identity, Top-level keys, Steps, Order and conditions, Inputs and forms, Expressions.
- [Pipelines](features/pipelines.md): Planning, Flight lifecycle, Records, Interfaces.
- [Pipeline execution](features/pipeline-execution.md): Station protocol, Enrollment and identity, Claiming work, Step execution, Checkout, Workspace, Images, Logs, Artifacts, Secrets.
- [Kernel parts](features/kernel-parts.md): Encryption at rest, Audit trail, Organizations and isolation, Blob storage, Expression language, Job queue, Modules, Role servers.
- [Delivery](features/delivery.md): Clearances.
- [Git hosting](features/git-hosting.md): Repositories, Storage, Push path, Ref rules, Signed commits.
- [Git access and integration](features/git-access-and-integration.md): Clone protocols, Keys and tokens, Webhooks.
- [Device management](features/devices.md): Enrollment and inventory, Reaching devices.
