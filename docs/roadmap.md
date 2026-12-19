---
title: Roadmap
level: frame
status: exists
question: What exists, and what is scheduled for the next four weeks?
---

# Roadmap

**Question.** What exists, and what is scheduled for the next four weeks?

The status of a part is one of **Built** (on the main branch, covered by the checks), **Building** (partly on the main branch or being written) and **Planned** (not built, or built only in part as stated).

<!-- status:counts -->
Of 32 parts of the platform, 17 are built, 9 are being built and 6 are planned. Updated 2026-12-19.
<!-- /status:counts -->

<!-- status:window -->
The scope below covers the next four weeks, to 2027-01-11.
<!-- /status:window -->
It is set again every Friday: what was finished moves to **Now**, and the scope is extended to four weeks ahead.

## What changed this week

<!-- status:changes -->
| Date | What changed |
|---|---|
| 2026-12-19 | A request that carries an API token is served on the routes whose contract says they accept one; the kernel makes, checks and revokes tokens. No operation makes a token yet. |
| 2026-12-19 | Role servers, replicas and join codes exist as records with a service in the kernel; no route serves them yet. |
| 2026-12-19 | The Station resolves secret references at the moment of use, with typed failure causes that carry no text from the store. |
| 2026-12-19 | The Station's Git client binds a credential to one host and path prefix, applies an address policy and checks the Git minimum version. |
| 2026-12-18 | API tokens can be made, checked and revoked in the kernel. No route accepts one yet. |
| 2026-12-18 | The server's start-up checks no longer depend on the application's statement timeout, and a steady stream of writers cannot keep an Organization's deletion waiting. |
| 2026-12-15 | A Station claims, runs and finishes work in one loop. |
<!-- /status:changes -->

## Now

<!-- status:now -->
| Area | Status | What it provides |
|---|---|---|
| [Organizations and isolation](concepts/tenancy.md) | Built | Organizations isolated by a row-level policy, with a lifecycle and deletion. |
| [Data layer](concepts/data-layer.md) | Built | Bounded connections and transactions, four logins, checked migrations, generated queries. |
| [Expression language](concepts/expressions.md) | Built | One expression language, checked on save and metered when run. |
| [Job queue](concepts/job-queue.md) | Built | Background work in the database, fair between Organizations. |
| [Encryption at rest](concepts/encryption-at-rest.md) | Built | Secrets and customer content sealed under a key of each Organization. |
| [Data classification](concepts/data-classification.md) | Built | Every column declares its class; the build refuses a protected value in the clear. |
| [API](concepts/api.md) | Built | One contract, one error shape, idempotency and the ledger entry in the effect's transaction. |
| [Web application](concepts/web-app.md) | Built | The frame, the generated client and the pages that show the server's state and contract. |
| [Entry ledger](concepts/ledger.md) | Built | One entry for each change, written with it and insert only. |
| [Audit trail](concepts/audit-trail.md) | Built | An Organization reads its own entries, and the operator the installation's, and every read is itself recorded. |
| [Trail pages](concepts/trail-pages.md) | Built | The browser pages that search a trail by one filter and a window, newest first, and say why a search was not answered. |
| [Blob storage](concepts/blob.md) | Built | The bytes of each Organization, sealed, under its own prefix, kept for the time its policy says and gone with it. |
| [Operator access](concepts/operator-access.md) | Built | The installation's operators sign in with passkeys, starting from a one-time code the host prints. |
| [Organizations and their people](concepts/organization-people.md) | Built | An operator creates an Organization and invites its first Owner; people sign in to it with passkeys as members with roles. |
| [Modules](concepts/modules.md) | Built | One manifest for what a feature adds, checked at start, and a unit of work that refuses a change with no entry. |
| [Projects](concepts/projects.md) | Built | The folders of an Organization, nested, moved with their old paths still leading to them, frozen when archived, and the one place each resource of a module lives. |
| [API explorer](concepts/api-explorer.md) | Built | Every operation of the served contract, each at its own address, and a form that sends it with the browser's session. |
| [Stations](concepts/next/stations.md) | Building | The program on the customer's side, which connects outbound only. |
| [Storage placement](concepts/next/storage-placement.md) | Building | One interface for stored bytes, with a placement chosen per Organization. |
| [Records](concepts/next/records.md) | Building | One record store seen as a dependency graph, an inventory and a change ledger. |
| [Identity and access](concepts/next/identity-and-access.md) | Building | People, Stations and automated agents under one permission system. |
| [Pipelines](concepts/next/pipelines.md) | Building | Steps that are an image plus commands, run as Flights on Stations, with Clearances and Launches. |
| [Git hosting](concepts/next/git-hosting.md) | Building | Built-in repositories and pull requests, or a connection to an outside Git host. |
| [Device management](concepts/next/devices.md) | Building | Phones, tablets, laptops and desktops enrolled as assets, configured by profiles, checked for compliance, with setup profiles that teach. |
| [Vault and secrets](concepts/next/vault.md) | Building | Station-side secret resolution; entries, bindings and connectors planned. |
| [Command line, MCP server and skills](concepts/next/interfaces.md) | Building | Every operation will be reachable by the command line and the MCP server with the same permission check; the command line is on a branch. |
<!-- /status:now -->

## The next four weeks

<!-- status:fourweeks -->
| Area | Scope | State |
|---|---|---|
| Git hosting | Clone and push over HTTPS. Push rules that refuse a force push, the deletion of the default branch and the move of a tag by default. Basic repository pages. | Building. The repository record and its creation, reading, renaming, archiving, trash and restore are built, and so is the smart HTTP transport for clone and fetch of public repositories, with its limits, when the Git listener is turned on. A push is refused until the transport accepts a credential. The Station side of Git access is built: a credential bound to one host and path prefix, address rules, submodule scope and a checked Git minimum version. Push rules for force pushes and tags, repository pages and SSH are next. See [Git hosting](concepts/next/git-hosting.md) and [Git hosting design](architecture/git/index.md). |
| Pipelines | The first ability end to end: a Station runs a step in the user's image, clones a repository, shows logs, and uploads to platform storage or to an outside registry, started by hand. | Building. The pipeline file is read and checked, and the Station has a container executor. Planning a Flight and running a step end to end are next. See [Pipelines](concepts/next/pipelines.md) and [Pipeline definition](architecture/pipelines/definition.md). |
| Stations | Join with a code, claim work, run it. | Building. Joining with a code and a key proof, signed requests, revocation, leases with fencing, fair waking and the loop that claims, runs and finishes work are built. Listing join codes, the Station's kind, single use of every assertion across servers and handing back when a Station disconnects are not. Running a pipeline step through it is next. See [Stations](concepts/next/stations.md) and [Pipeline execution](architecture/pipelines/execution.md#enrollment-and-identity). |
| Device management | Device records (slice D0); the role-server foundation (slices R0 to R3), with the device server skeleton (D1) as its integration deliverable; desktop agent enrollment on Linux, macOS and Windows laptops (D2). | Building. The device records and the role-server records (servers, replicas and join codes, with a service and no route yet) are built; the rest is planned. See [Device management](concepts/next/devices.md), [Devices design](architecture/devices/index.md) and [Server roles and placement](architecture/server-roles.md). |
| Kernel | Fixes as the work above needs them. | Continuing. The module interface is on `main`; see [Modules](concepts/modules.md). |
<!-- /status:fourweeks -->

The [feature ledger](reference/feature-ledger.md) lists these capabilities row by row, with their status. The questions that were open are decided on 2026-12-13 and recorded on [decisions](open-decisions.md).

Later work is planned and appears here when it is scheduled.

Related pages that state what is fixed about who controls a pipeline: [your pipeline is yours](concepts/your-pipeline-is-yours.md) and [protected pipeline definitions](concepts/protected-pipeline-definitions.md).

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md) · [Decisions](open-decisions.md)
