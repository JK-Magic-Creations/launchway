---
title: "Feature ledger"
level: reference
status: next
question: "Which capabilities does the platform specify, and where is each specified?"
---

# Feature ledger

**Question.** Which capabilities does the platform specify, and where is each specified?

The ledger lists what is built, what is being built and what is planned across the platform, and is updated as work lands. Which of it is scheduled for the next four weeks is on the roadmap, not here. Each page below lists capabilities of one area, one row each, with the section that specifies it. A design note states what the design does beyond the plain capability; a dash means the row needs none.

Status is **Planned** (specified, not built), **Building** (on a branch or partly on `main`) or **Built** (on `main`, carried by the kernel part linked). A row that names a planned capability does not describe working software.

Decisions that affect a row, made on 2026-12-13, are on [decisions](../open-decisions.md); the order of work is on the [roadmap](../roadmap.md).

**Up:** [Reference](index.md) · [Roadmap](../roadmap.md)

## Areas

<!-- status:areas -->
| Area | Rows | Built | Building | Planned |
|---|---|---|---|---|
| [Image build, scanning and signing](features/build-scan-and-sign.md) | 26 | 2 | 0 | 24 |
| [Command line, MCP server and skills](features/command-line-mcp-and-skills.md) | 23 | 9 | 0 | 14 |
| [Delivery](features/delivery.md) | 30 | 4 | 3 | 23 |
| [Device management](features/devices.md) | 19 | 3 | 0 | 16 |
| [Fan-out, services and caches](features/fan-out-services-and-caches.md) | 13 | 0 | 0 | 13 |
| [Git access and integration](features/git-access-and-integration.md) | 21 | 0 | 4 | 17 |
| [Git hosting](features/git-hosting.md) | 43 | 10 | 11 | 22 |
| [Git: SSH, mirrors, import and large files](features/git-ssh-mirrors-and-large-files.md) | 21 | 5 | 7 | 9 |
| [Kernel parts](features/kernel-parts.md) | 45 | 16 | 20 | 9 |
| [Install, operations and migration](features/operations-and-migration.md) | 12 | 3 | 1 | 8 |
| [Pipeline definition](features/pipeline-definition.md) | 36 | 15 | 5 | 16 |
| [Pipeline execution](features/pipeline-execution.md) | 91 | 22 | 12 | 57 |
| [Pipelines](features/pipelines.md) | 27 | 8 | 6 | 13 |
| [Pull requests and review](features/pull-requests.md) | 28 | 12 | 0 | 16 |
| [Graph reads, events and notifications](features/records-events-and-notifications.md) | 17 | 3 | 0 | 14 |
| [Registry, Helm and packages](features/registry-and-packages.md) | 38 | 6 | 10 | 22 |
| [Shared pipeline library](features/shared-library.md) | 16 | 0 | 0 | 16 |
| [Triggers and schedules](features/triggers-and-schedules.md) | 15 | 4 | 1 | 10 |
| [Vault and secret connectors](features/vault.md) | 15 | 2 | 5 | 8 |
| [Work tracking and dashboards](features/work-tracking-and-dashboards.md) | 16 | 0 | 0 | 16 |
| **All areas** | **552** | **124** | **85** | **343** |
<!-- /status:areas -->

There are no rows yet for extensions or for machines and images. Their design is on the [Architecture](../architecture/index.md) pages.

## What each area covers

- [Pipeline definition](features/pipeline-definition.md): Files and identity, Top-level keys, Steps, Order and conditions, Inputs and forms, Expressions.
- [Pipelines](features/pipelines.md): Planning, Flight lifecycle, Records, Interfaces.
- [Pipeline execution](features/pipeline-execution.md): Station protocol, Enrollment and identity, Claiming work, Step execution, Checkout, Workspace, Images, Logs, Artifacts, Secrets.
- [Kernel parts](features/kernel-parts.md): Encryption at rest, Audit trail, Organizations and isolation, Blob storage, Expression language, Job queue, Modules, Role servers.
- [Delivery](features/delivery.md): Clearances, Approvals and environments, Deployments, Change records and toggles.
- [Git hosting](features/git-hosting.md): Repositories, Storage, Push path, Ref rules, Signed commits.
- [Git access and integration](features/git-access-and-integration.md): Clone protocols, Keys and tokens, Webhooks.
- [Device management](features/devices.md): Enrollment and inventory, Reaching devices, Phones, tablets and actions.
