---
title: Roadmap
level: frame
status: exists
question: What exists, what is in development, what is done this week and what comes next?
---

# Roadmap

**Question.** What exists, what is in development, what is done this week and what comes next?

The status of a part is one of **Exists** (on the main branch, covered by the checks; shown on its page as **Built**), **In development** (on a branch or being written; shown as **Building**) and **Next** (not built, or built only in part as stated; shown as **Planned**). The short-term scope is one week. It is set again every Friday: what was finished moves to **Now**, and the next week's scope is chosen from **Next, in order**.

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

## This week (to Friday 2026-12-18)

The scope is chosen so that each item can be merged with its pages and its checks by Friday.

| Item | Done when |
|---|---|
| Module interface merged | Done: the manifest and the unit of work are on `main`; see [Modules](concepts/modules.md) and [the unit of work](internals/modules/unit-of-work.md). |
| API explorer | The web application shows every operation of the contract and can try one with the signed-in person's rights. |
| Growing blob objects | A blob object of unknown final size can be written in parts and read before it is committed; the base of [logs](architecture/pipelines/execution.md#logs). |
| Member operations | An Organization's Owner can list, invite, change the role of and remove members; see [Organizations and their people](concepts/organization-people.md). |
| Station claim and identity: start | The design of join codes, Station keys, signed requests and the remote claim on the job queue is written as the Architecture page of Stations, and the first branch is open. See [Pipeline execution](architecture/pipelines/execution.md#enrollment-and-identity). |
| Library worked example: design | The worked example on [Using the shared library](guide/library.md) is reviewed and its file formats fixed. |

## Next, in order

1. **Finish the core.** The remaining kernel parts, the software graph, the inventory, the MCP server and the API explorer, at the scale targets. Pages: [Records](concepts/next/records.md), [Identity and access](concepts/next/identity-and-access.md), [Storage placement](concepts/next/storage-placement.md).
2. **Stations.** Claim and identity, growing logs, secrets by reference, partition upkeep for module tables. Page: [Stations](concepts/next/stations.md), [Pipeline execution](architecture/pipelines/execution.md).
3. **Pipelines, slice one**, with the Git connection: run an image on a Station; the clone step; live logs; uploads to the platform's storage; push to a container registry; easy tool images. Pages: [Pipelines](concepts/next/pipelines.md), [Pipeline definition](architecture/pipelines/definition.md).
4. **Git hosting port**, in parallel once slice one runs: storage and the push path, browsing, pull requests, rules and the merge queue, search and rendering, large files, mirrors and import. Pages: [Git hosting](concepts/next/git-hosting.md).
5. **Native features into the library**, each replacing something people would otherwise script: checkout options, caches, test reports, scans, image builds, Clearances and Launches, triggers, the importer, the test debrief. Pages: [Shared library and extensions](concepts/next/library.md), [Delivery](architecture/pipelines/delivery.md).
6. **Machines and images**, after pipelines and the Git hosting port, as native steps and a module on the same kernel: fleets reached by Stations with SSH certificates, rollouts with batches, rings, draining and return; container images, machine images and image-based operating systems built once and promoted by digest; configuration-management and infrastructure-as-code runs with their content and state stored by the platform; adopting existing machines; air-gapped sites. Pages: [Machines and images](concepts/next/machines.md), [Machines and fleets](architecture/machines/index.md).
7. **Device management**, after pipelines and the Git hosting port, as a module on the same kernel: laptops and desktops through the device agent first, then phones and tablets through the operating systems' device management protocols and the device server; configuration profiles, compliance, lost-device actions with a second person, a hold and caps; setup profiles with overrides, teaching and evidence for audits, starting from a small office. Pages: [Device management](concepts/next/devices.md), [Setup profiles](architecture/devices/setup-profiles.md).

What the rebuild keeps from the original is listed row by row on the [feature ledger](reference/feature-ledger.md). The questions that were open are decided on 2026-12-13 and recorded on [decisions](open-decisions.md).

Related pages that state what is fixed about who controls a pipeline: [your pipeline is yours](concepts/your-pipeline-is-yours.md) and [protected pipeline definitions](concepts/protected-pipeline-definitions.md).

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md) · [Decisions](open-decisions.md)
