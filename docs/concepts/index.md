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

The Status column uses the words of the [roadmap](../roadmap.md): **Exists** is shown at the top of a page as Built, **In development** as Building, and **Next** as Planned.

<!-- status:counts -->
Of 26 parts of the platform, 17 are built, 7 are being built and 2 are planned. Updated 2026-12-19.
<!-- /status:counts -->

<!-- status:areas -->
### Foundations that exist

| Area | Status | In one sentence |
|---|---|---|
| [Organizations and isolation](tenancy.md) | Exists | A row-level policy in the database isolates Organizations from each other. |
| [Data layer](data-layer.md) | Exists | All database access goes through one layer with bounded time, four logins, each with one holder, and checked migrations. |
| [Expression language](expressions.md) | Exists | One language for conditions and values, checked when saved and metered when run. |
| [Job queue](job-queue.md) | Exists | Background work is kept in the database and shared fairly between Organizations. |
| [Encryption at rest](encryption-at-rest.md) | Exists | Stored secrets and customer content are sealed under a key of each Organization. |
| [Data classification](data-classification.md) | Exists | Every table and column declares what it holds, and the build refuses a protected value in the clear. |
| [API](api.md) | Exists | One contract describes every operation, and every Organization route runs in one bound transaction. |
| [Web application](web-app.md) | Exists | The frame, the generated client and the pages that show the server's state and contract. |
| [Entry ledger](ledger.md) | Exists | One entry for each change, written with it and insert only. |
| [Audit trail](audit-trail.md) | Exists | An Organization reads its own entries, and the operator the installation's, and every read is itself recorded. |
| [Trail pages](trail-pages.md) | Exists | The browser pages that search a trail by one filter and a window, newest first, and say why a search was not answered. |
| [Blob storage](blob.md) | Exists | The bytes of each Organization, sealed, under its own prefix, kept for the time its policy says and gone with it. |
| [Operator access](operator-access.md) | Exists | The installation's operators sign in with passkeys, starting from a one-time code the host prints. |
| [Organizations and their people](organization-people.md) | Exists | An operator creates an Organization and invites its first Owner; people sign in to it with passkeys as members with roles. |
| [Modules](modules.md) | Exists | A feature declares what it adds in one manifest, and changes an Organization's data only through a unit of work that refuses a change with no entry. |
| [Projects](projects.md) | Exists | The folders of an Organization, nested, moved with their old paths still leading to them, frozen when archived, and the one place each resource of a module lives. |
| [API explorer](api-explorer.md) | Exists | Every operation of the served contract, each at its own address, and a form that sends it with the browser's session. |

### In development

| Area | Status | In one sentence |
|---|---|---|
| [Stations](next/stations.md) | In development | The program on the customer's side, which connects outbound only. |
| [Storage placement](next/storage-placement.md) | In development | One interface for stored bytes, with a placement chosen per Organization. |
| [Records](next/records.md) | In development | One record store seen as a dependency graph, an inventory and a change ledger. |
| [Identity and access](next/identity-and-access.md) | In development | People, Stations and automated agents under one permission system. |
| [Pipelines](next/pipelines.md) | In development | Steps that are an image plus commands, run as Flights on Stations, with Clearances and Launches. |
| [Git hosting](next/git-hosting.md) | In development | Built-in repositories and pull requests, or a connection to an outside Git host. |
| [Device management](next/devices.md) | In development | Phones, tablets, laptops and desktops enrolled as assets, configured by profiles, checked for compliance, with setup profiles that teach. |

### Next

| Area | Status | In one sentence |
|---|---|---|
| [Shared library and extensions](next/library.md) | Next | Steps and templates published by Git tag and pinned exactly; three ways to extend the platform. |
| [Machines and images](next/machines.md) | Next | Delivery to virtual machines and servers in fleets, and images of every kind built once and rolled out by digest. |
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
