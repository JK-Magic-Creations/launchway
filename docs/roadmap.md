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
Of 32 parts of the platform, 17 are built, 10 are being built and 5 are planned. Updated 2026-12-19.
<!-- /status:counts -->

<!-- status:window -->
The scope below covers the next four weeks, to 2027-01-11.
<!-- /status:window -->
It is set again every Friday: what was finished moves to **Now**, and the scope is extended to four weeks ahead.

## What changed this week

<!-- status:changes -->
| Date | What changed |
|---|---|
| 2026-12-19 | The `launchway` command line makes a command of each operation a token can reach, and a tools endpoint serves the same operations to agents; a decision is never a tool. |
| 2026-12-19 | A Helm chart installs the server, the Git role, a Station and the migrations, with network policies and no secret as a value. |
| 2026-12-19 | The Git transport answers at the address of the Organization and the repository, and a repository has an operation that sets its visibility. |
| 2026-12-19 | The Station's masker hides a secret in multi-line, base64, hex and percent forms, and a Flight can be started by hand, read and listed. |
| 2026-12-19 | A request that carries an API token is served on the routes whose contract says they accept one; the kernel makes, checks and revokes tokens. No operation makes a token yet. |
| 2026-12-19 | Role servers, replicas and join codes have a service in the kernel and routes that register a server, issue a code and confirm each replica by the fingerprint of its key. |
| 2026-12-19 | A Station secret resolver is on the main branch, with typed failure causes that carry no text from the store. |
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
| [Pipelines](concepts/next/pipelines.md) | Building | Pipeline records, a checked pipeline file, and Flights that are started by hand, read and listed. |
| [Git hosting](concepts/next/git-hosting.md) | Building | Repository records, visibility, trash and restore, and the smart HTTP transport for clone and fetch of public repositories. |
| [Device management](concepts/next/devices.md) | Building | Phones, tablets, laptops and desktops enrolled as assets, configured by profiles, checked for compliance, with setup profiles that teach. |
| [Vault and secrets](concepts/next/vault.md) | Building | Station-side secret resolution with store files and a ceiling, and a masker for multi-line, base64, hex and percent forms; entries, bindings and connectors planned. |
| [Install and operations](concepts/next/operations.md) | Building | A Helm chart with network policies, a migrate job and readiness with draining; backup, upgrade and offline bundles planned. |
| [Command line, MCP server and skills](concepts/next/interfaces.md) | Building | The launchway command and a tools endpoint, both made from the served contract and held to the same permission check; skills, streams and file transfer planned. |
<!-- /status:now -->

## The next four weeks

<!-- status:fourweeks -->
| Area | Scope | State |
|---|---|---|
| Git hosting | Headless access first: clone and push over HTTPS at the address of each repository, with a credential. Push rules that refuse a force push, the deletion of the default branch and the move of a tag by default. SSH is built beside it; basic repository pages follow. | Building. Building. The repository record, its visibility, renaming, archiving, trash and restore are built, with the repository kept on the platform's Git server and a removed one kept for a retention. The smart HTTP transport answers at the address of the Organization and the repository and serves clone and fetch of public repositories, with its limits, when the Git listener is turned on. A push is refused until the transport accepts a credential. The Station side of Git access is built: a credential bound to one host and path prefix, address rules, submodule scope and a checked Git minimum version. Push rules, repository pages and SSH are next. See [Git hosting](concepts/next/git-hosting.md) and [Git hosting design](architecture/git/index.md). |
| Pipelines | Next: a Flight started by a push. The first ability end to end: a Station runs a step in the user's image, clones a repository, shows logs, and uploads to platform storage or to an outside registry. | Building. Building. The pipeline file is read and checked, a pipeline is a record that is made, changed, archived and restored through the API, and a person can start a Flight by hand, read it and list its steps; the steps of a manual start are planned. The Station has a container executor and a masker for secrets, which `station run` does not yet start. Running a step end to end and starting a Flight from a push are next. See [Pipelines](concepts/next/pipelines.md) and [Pipeline definition](architecture/pipelines/definition.md). |
| Stations | Join with a code, claim work, run it. | Building. Joining with a code and a key proof, signed requests, revocation, leases with fencing, fair waking and the loop that claims, runs and finishes work are built. Listing join codes, the Station's kind, single use of every assertion across servers and handing back when a Station disconnects are not. Running a pipeline step through it is next. See [Stations](concepts/next/stations.md) and [Pipeline execution](architecture/pipelines/execution.md#enrollment-and-identity). |
| Command line and agents | Every operation reachable by a command and by a tool, with decisions kept with people. | Building. Building. The `launchway` command, its sign-in, paging, idempotency keys, ETags and confirmation are built, and so is the tools endpoint that serves the contract's operations to an agent that holds a token. Making a token by an operation, streams that follow, skills and the standard-input server are next. See [Using the command line](guide/command-line.md) and [Tools endpoint](reference/mcp.md). |
| Device management | Device records (slice D0); the role-server foundation (slices R0 to R3), with the device server skeleton (D1) as its integration deliverable; desktop agent enrollment on Linux, macOS and Windows laptops (D2). | Building. The device records and the role-server records (servers, replicas and join codes, with a service and the routes that enroll a replica) are built; the rest is planned. See [Device management](concepts/next/devices.md), [Devices design](architecture/devices/index.md) and [Server roles and placement](architecture/server-roles.md). |
| Kernel | Fixes as the work above needs them. | Continuing. The module interface is on `main`; see [Modules](concepts/modules.md). |
<!-- /status:fourweeks -->

The [feature ledger](reference/feature-ledger.md) lists these capabilities row by row, with their status. The questions that were open are decided on 2026-12-13 and recorded on [decisions](open-decisions.md).

## The order of the work

<!-- The order is a plan, not a promise of dates. Each item moves to Now when it is on the main branch and covered by the checks. -->

| When | What | Why it comes here |
|---|---|---|
| **Now** | Git hosting and headless access: repositories, clone and fetch, the command line and the tools endpoint for agents. | A developer or an agent can already create a repository and read the platform's state without a browser. |
| **Next** | Pipelines from a push, SSH for Git, and the move of a running installation onto the platform. | A push that starts a Flight, a key that works for Git, and a path for an existing installation to arrive with its repositories and its trail are what make the platform usable for real work every day. |
| **After** | The registry and packages, delivery to environments, the software graph, device management for people's phones and laptops, AI help, compliance evidence, service mesh support and delivery to several clouds. | These build on pipelines and records that run end to end. |

Of the last two rows only the device records are built, and the pipeline file is read and checked. Later work appears in the tables above when it is scheduled.

Related pages that state what is fixed about who controls a pipeline: [your pipeline is yours](concepts/your-pipeline-is-yours.md) and [protected pipeline definitions](concepts/protected-pipeline-definitions.md).

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md) · [Decisions](open-decisions.md)
