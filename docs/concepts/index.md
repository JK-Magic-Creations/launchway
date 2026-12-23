---
title: Concepts
level: concepts
status: exists
question: What are the parts of the platform and how far is each built?
---

# Concepts

**In short.** Each part of the platform has one Concepts page: what it is for, what it guarantees and under which conditions, and what it does not do. The foundation is built; the product parts that run on it are being built or are planned. The table below gives the status of every part, and the same status is shown at the top of each page.

Each part of the platform has one Concepts page: what the part is for, its model, the guarantees it gives and the conditions under which each holds, what it does not do, and its status. [How to read these docs](../how-to-read.md) explains how the levels connect.

## Areas

The Status column says **Built** (on the main branch and covered by the checks), **Building** (partly built or being written) or **Planned** (specified, not built). The same word is shown at the top of each page.

<!-- status:counts -->
Of 34 parts of the platform, 16 are built, 15 are being built and 3 are planned. Updated 2026-12-21.
<!-- /status:counts -->

<!-- status:areas -->
### Built

| Area | Status | In one sentence |
|---|---|---|
| [Organizations and isolation](tenancy.md) | Built | A row-level policy in the database isolates Organizations from each other. |
| [Data layer](data-layer.md) | Built | All database access goes through one layer with bounded time, four logins, each with one holder, and checked migrations. |
| [Expression language](expressions.md) | Built | One language for conditions and values, checked when saved and metered when run. |
| [Job queue](job-queue.md) | Built | Background work is kept in the database and shared fairly between Organizations. |
| [Data classification](data-classification.md) | Built | Every table and column declares what it holds, and the build refuses a protected value in the clear. |
| [API](api.md) | Built | One contract describes every operation, and every Organization route runs in one bound transaction. |
| [Web application](web-app.md) | Built | The frame, the generated client, a home page for each signed-in person, the lists of repositories and pipelines, a repository's page with its files, branches, tags and commits, a pipeline's page with its runway and recent runs, a run's page with its steps, logs and artifacts, the pages for Stations, SSH keys and deploy keys, in-product lessons, and the pages that show the server's state and contract; the pages of one Project show sample data in development builds only. |
| [Entry ledger](ledger.md) | Built | One entry for each change, written with it and insert only. |
| [Audit trail](audit-trail.md) | Built | An Organization reads its own entries, and the operator the installation's, and every read is itself recorded. |
| [Trail pages](trail-pages.md) | Built | The browser pages that search a trail by one filter and a window, newest first, and say why a search was not answered. |
| [Blob storage](blob.md) | Built | The bytes of each Organization, sealed, under its own prefix, kept for the time its policy says and gone with it. |
| [Operator access](operator-access.md) | Built | The installation's operators sign in with passkeys, starting from a one-time code the host prints. |
| [Organizations and their people](organization-people.md) | Built | An operator creates an Organization and invites its first Owner; people sign in to it with passkeys as members with roles. |
| [Modules](modules.md) | Built | A feature declares what it adds in one manifest, and changes an Organization's data only through a unit of work that refuses a change with no entry. |
| [Projects](projects.md) | Built | The folders of an Organization, nested, moved with their old paths still leading to them, frozen when archived, and the one place each resource of a module lives. |
| [API explorer](api-explorer.md) | Built | Every operation of the served contract, each at its own address, and a form that sends it with the browser's session. |

### Building

| Area | Status | In one sentence |
|---|---|---|
| [Encryption at rest](encryption-at-rest.md) | Building | Stored secrets and customer content are sealed under a key of each Organization. |
| [Inventory](next/inventory.md) | Building | Products that group Projects, the facts each Project carries, identifiers and custom fields an Organization defines, and one searchable list of Projects; health, components and security results are not in it yet. |
| [Stations](next/stations.md) | Building | The program on the customer's side, which connects outbound only: it joins with a code, claims work, runs a Flight's steps in a container or a Kubernetes pod, pushes mirrors, and ships as an image with a Helm chart; a page in the web application connects and revokes Stations. |
| [Storage placement](next/storage-placement.md) | Building | The bytes of each Organization are stored through one interface; choosing where each kind of content is held, per Organization, is not built. |
| [Records](next/records.md) | Building | A change ledger written with every change, and the software graph's write path; reading what depends on what, and the inventory of what runs, are not built. |
| [Identity and access](next/identity-and-access.md) | Building | People with passkeys, SSH keys and deploy keys, API tokens, service accounts and Stations are principals under one permission check; members can sign in through an outside identity provider (OpenID Connect); groups are planned. |
| [Pipelines](next/pipelines.md) | Building | A pipeline is a record of a Project; a push or a person starts a Flight, a Station plans it from the pipeline file and runs its steps, grants decide which pipelines may use a secret, and a step's log is read while it runs and its artifacts are kept and downloaded; Clearances and Launches are not built. |
| [Git hosting](next/git-hosting.md) | Building | Built-in repositories with clone, fetch and push over HTTPS and SSH, deploy keys, push mirrors to outside hosts, rules that protect branches and tags at every push, reading branches, commits and files through the API, and pull requests that can be opened, read, listed, edited, closed and reopened, with their revisions, files and diffs; reviews and merging are not built. |
| [Device management](next/devices.md) | Building | Phones, tablets, laptops and desktops will be enrolled as assets, configured by profiles and checked for compliance; the device records and the role-server records are built, the rest is planned. |
| [Vault and secrets](next/vault.md) | Building | A Station resolves a secret reference at the moment of use from its own files, a secret manager or Kubernetes Secrets and hides the value, in several encodings, from everything it writes; the vault module keeps entries; naming an entry in a pipeline, bindings and the platform store are planned. |
| [Registry and packages](next/registry.md) | Building | A first slice of the container registry is built: push and pull of images and Helm charts with standard clients, inside one Organization, signed in with an access token, with rights held in the whole Organization. Not built: the other package formats, the bearer token flow, referrers, anonymous pull, retention, scanning and taking in outside images. |
| [Delivery](next/delivery.md) | Building | Tiers, environments in promotion order with their protection, windows and freezes, and the check of whether a launch may go are built; Launches, Clearances, promotion and rollback are not. |
| [Feature toggles](../architecture/toggles/index.md) | Building | The evaluator is built; the toggles module keeps boolean toggles of a Project and their state in each environment by its id, and answers an evaluation through it; the state of a toggle is kept in the clear, not sealed (an exception, noted on the page); segments, other value types, SDKs and a web page are not built. |
| [Install and operations](next/operations.md) | Building | A Helm chart installs the server, the Git role and a Station that runs steps on the Kubernetes executor, from images built in the repository, and checks the server's public Git address; a nightly backup of the database, the blob store and the Git repositories is proven by a weekly restore drill; upgrades and support bundles are planned. |
| [Command line, MCP server and skills](next/interfaces.md) | Building | One command for each operation of the contract, a tools endpoint for agents, and a safety mark that keeps decisions with people; skills and streams are planned. |

### Planned

| Area | Status | In one sentence |
|---|---|---|
| [Shared library and extensions](next/library.md) | Planned | Steps and templates published by Git tag and pinned exactly; three ways to extend the platform. |
| [Machines and images](next/machines.md) | Planned | Delivery to virtual machines and servers in fleets, and images of every kind built once and rolled out by digest. |
| [Work tracking and dashboards](next/work-tracking.md) | Planned | Work items, boards and milestones will be records linked to commits, Flights and Launches, shown on cards of the home page. |
<!-- /status:areas -->

Every capability of the areas still being built or planned is listed on the [feature ledger](../reference/feature-ledger.md); the design questions that were open are decided, and recorded on [decisions](../open-decisions.md).

## Your pipeline

Two pages state what the platform does and does not control in a pipeline: [your pipeline is yours](your-pipeline-is-yours.md) and [protected pipeline definitions](protected-pipeline-definitions.md).

## Cross-cutting pages

| Page | Answers |
|---|---|
| [Product model](product-model.md) | What are Organization, Project, repository, pull request, Flight, Launch, Clearance, Station and cell? |
| [Design principles](principles.md) | Which principles shape the platform, and which part carries each? |
| [Security model](security-model.md) | What does the platform defend against, and where? |
| [Scale model](scale-model.md) | What is a cell, and which bounds are tested? |

## The levels

| Level | Section | Answers |
|---|---|---|
| 1 | Concepts (this section) | What is it, and what does it guarantee? |
| 2 | [Architecture](../architecture/index.md) | How does it work? Invariants, components, mechanism, failure modes, limits, trade-offs. |
| 3 | [Internals](../internals/index.md) | How does it work exactly? Algorithm, state, locks, races, constants, tests. |
| R | [Reference](../reference/index.md) | Which value? Tables, one row per identifier. |

**Up:** [How to read these docs](../how-to-read.md)  
**Down:** [Architecture](../architecture/index.md)
