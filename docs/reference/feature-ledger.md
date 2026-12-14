---
title: "Feature ledger"
level: reference
status: next
question: "Which capabilities of the original Launchway does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger

**Question.** Which capabilities of the original Launchway does the rebuild keep, improve or replace, and where is each specified?

The rebuild loses no capability of the original. The pages below list every capability of the original's pipelines, delivery, Stations, shared library, extensions and Git hosting, one row each, with what the rebuild does with it and the section that specifies it. Each Outcome is one of:

- **Kept**: the rebuild does the same.
- **Improved**: the rebuild does it with a change stated in the row.
- **Replaced by**: another capability covers the need, named in the row.
- **New**: a capability the original did not have, agreed in the design of the rebuild. Areas made only of new capabilities list them so that nothing agreed is forgotten.

Status is **Planned** (specified, not built), **Building** (on a branch or partly on `main`) or **Built** (on `main`, carried by the kernel part linked). A row that names a planned capability does not describe working software.

Capabilities the original promised but never finished are listed with the outcome the rebuild gives them. Decisions that affect a row, made on 2026-12-13, are on [decisions](../open-decisions.md); the order of work is on the [roadmap](../roadmap.md).

**Up:** [Reference](index.md) · [Roadmap](../roadmap.md)

## Areas

| Area | Rows | Kept | Improved | Replaced | New | Built | Building | Planned |
|---|---|---|---|---|---|---|---|---|
| [Pipeline definition](features/pipeline-definition.md) | 303 | 199 | 78 | 26 | 0 | 25 | 0 | 278 |
| [Pipelines](features/pipelines.md) | 319 | 252 | 65 | 2 | 0 | 1 | 1 | 317 |
| [Pipeline execution](features/pipeline-execution.md) | 381 | 277 | 100 | 4 | 0 | 2 | 1 | 378 |
| [Shared library](features/shared-library.md) | 85 | 68 | 17 | 0 | 0 | 0 | 0 | 85 |
| [Extensions](features/extensions.md) | 22 | 14 | 2 | 6 | 0 | 0 | 0 | 22 |
| [Kernel parts](features/kernel-parts.md) | 101 | 81 | 17 | 3 | 0 | 23 | 18 | 60 |
| [Delivery](features/delivery.md) | 860 | 693 | 156 | 11 | 0 | 2 | 0 | 858 |
| [Git hosting](features/git-hosting.md) | 115 | 59 | 53 | 3 | 0 | 1 | 12 | 102 |
| [Pull requests and review](features/pull-requests-and-review.md) | 79 | 46 | 33 | 0 | 0 | 0 | 0 | 79 |
| [Git access and integration](features/git-access-and-integration.md) | 136 | 80 | 53 | 3 | 0 | 3 | 2 | 131 |
| [Machines and images](features/machines-and-images.md) | 52 | 0 | 0 | 0 | 52 | 0 | 0 | 52 |
| [Device management](features/devices.md) | 46 | 0 | 0 | 0 | 46 | 0 | 0 | 46 |
| **All areas** | **2499** | **1769** | **574** | **58** | **98** | **57** | **34** | **2408** |

## What each area covers

- [Pipeline definition](features/pipeline-definition.md): Files and identity, Top-level keys, Steps, Order and conditions, Matrices and loops, Inputs and forms, Variables and outputs, Step kinds, Resources and placement, Validation and limits, Expressions, Import from other systems.
- [Pipelines](features/pipelines.md): Planning, Flight lifecycle, Waits and reasons, Retries, timeouts, cancel and re-run, Lanes and queues, History and retention, Records, Interfaces.
- [Pipeline execution](features/pipeline-execution.md): Station protocol, Enrollment and identity, Claiming work, Step execution, Checkout, Workspace, Images, Services, Logs, Artifacts, Caches, Secrets, Isolation and egress, Capacity and autoscaling, Local runs and CLI.
- [Shared library](features/shared-library.md): Library repository, Publishing by tag, Pinning, Upgrades, Templates as contracts, Custom steps, Native library, Fetching.
- [Extensions](features/extensions.md): Compiled modules, Out-of-process extensions, Extension points, What is not offered.
- [Kernel parts](features/kernel-parts.md): Encryption at rest, Audit trail, Records, Scale model, Organizations and isolation, Identity and access, Blob storage, Expression language, Job queue, Storage placement, Modules.
- [Delivery](features/delivery.md): Triggers, Event sources, Schedules, Status back to Git hosts, Clearances, Environments, Launches, Verification and rollback, Releases and change, Infrastructure as code, Test reports, Security scans and findings, Policies and standing checks, Notifications, Insights and metrics, AI assistance.
- [Git hosting](features/git-hosting.md): Repositories, Storage, Push path, Ref rules, Branch and tag protection, Signed commits, Forks.
- [Pull requests and review](features/pull-requests-and-review.md): Pull requests, Review, Owners files, Required checks, Merging, Merge queue, Stacked pull requests, Inbox and notifications, Work items and releases.
- [Git access and integration](features/git-access-and-integration.md): Clone protocols, Keys and tokens, Service accounts and agents, Webhooks, Mirroring, Connecting outside hosts, Large files and locking, Browsing and rendering, Search, Import and export, Secret scanning at push, API compatibility.
- [Machines and images](features/machines-and-images.md): Fleets and inventory, Reaching machines, Rollout, Traffic and draining, Images, Signing and provenance, Configuration management and infrastructure as code, Adopt and convert, Sites and placement.
- [Device management](features/devices.md): Enrollment and inventory, Reaching devices, Profiles and rollout, Compliance, Actions and safety, Setup profiles, teaching and audits.
