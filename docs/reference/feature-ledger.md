---
title: "Feature ledger"
level: reference
status: next
question: "Which capabilities does the platform specify, and where is each specified?"
---

# Feature ledger

**Question.** Which capabilities does the platform specify, and where is each specified?

The pages below list the capabilities of pipelines, delivery, Stations, the shared library, extensions, Git hosting, machines and devices, one row each, with the section that specifies it. A design note states what the design does beyond the plain capability; a dash means the row needs none. Nothing agreed in the design goes unlisted.

Status is **Planned** (specified, not built), **Building** (on a branch or partly on `main`) or **Built** (on `main`, carried by the kernel part linked). A row that names a planned capability does not describe working software.

Decisions that affect a row, made on 2026-12-13, are on [decisions](../open-decisions.md); the order of work is on the [roadmap](../roadmap.md).

**Up:** [Reference](index.md) · [Roadmap](../roadmap.md)

## Areas

| Area | Rows | Built | Building | Planned |
|---|---|---|---|---|
| [Pipeline definition](features/pipeline-definition.md) | 301 | 23 | 0 | 278 |
| [Pipelines](features/pipelines.md) | 319 | 1 | 1 | 317 |
| [Pipeline execution](features/pipeline-execution.md) | 381 | 2 | 1 | 378 |
| [Shared library](features/shared-library.md) | 85 | 0 | 0 | 85 |
| [Extensions](features/extensions.md) | 21 | 0 | 0 | 21 |
| [Kernel parts](features/kernel-parts.md) | 99 | 21 | 18 | 60 |
| [Delivery](features/delivery.md) | 859 | 1 | 0 | 858 |
| [Git hosting](features/git-hosting.md) | 113 | 1 | 12 | 100 |
| [Pull requests and review](features/pull-requests-and-review.md) | 79 | 0 | 0 | 79 |
| [Git access and integration](features/git-access-and-integration.md) | 136 | 3 | 2 | 131 |
| [Machines and images](features/machines-and-images.md) | 52 | 0 | 0 | 52 |
| [Device management](features/devices.md) | 46 | 0 | 0 | 46 |
| **All areas** | **2491** | **52** | **34** | **2405** |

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
