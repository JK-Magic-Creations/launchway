---
title: "Overview"
level: frame
status: exists
question: "What is Launchway, who is it for, what makes it different, and how far is it built?"
---

# Overview

Launchway is one platform for Git hosting, pipelines and delivery. Every Organization on it is walled off from every other in the database, and every action leaves a record written with the change itself. It runs self-hosted or as a hosted service, and every feature is free in both.

## Who it is for

Launchway is built for the whole range, from one developer to an enterprise, with one pipeline format for both.

| Who | What they get |
|---|---|
| One developer | A starter pipeline chosen from the repository's files, a [Station](../glossary.md#station) started with one command, self-approval on by default, every limit visible at a default value. No setup is required before the first [Flight](../glossary.md#flight). |
| A team or an enterprise | The same pipeline file, plus templates from the Organization's shared library, Organization rules, protected definitions, separation of duties on [Clearances](../glossary.md#clearance), pools of Stations per team or network zone, and audits read from the ledger. |

An enterprise rule is a layer on top of the developer's pipeline, never a second format. Moving from one to the other does not mean rewriting anything.

## What makes it different

| Difference | How it works | Status |
|---|---|---|
| Every Organization is walled off. | A row-level policy on every table keeps each Organization's rows from every other; a test suite proves it table by table. See [Organizations and isolation](../concepts/tenancy.md). | Built |
| Every action is on the record. | A change writes its ledger entry in the same transaction, so the record exists exactly when the change does. See [Entry ledger](../concepts/ledger.md). | Building |
| Pipelines and libraries live in Git. | A pipeline is a file read at the commit a Flight runs for. A shared library is used at an exact tag, stored once and never moved. See [Shared library](../concepts/next/library.md). | Planned |
| Secrets stay with the customer. | The platform holds references. The Station, on the customer's side, resolves each value, and the value never reaches the platform. See [Stations](../concepts/next/stations.md). | Planned |
| Nothing is fetched from third parties at run time. | Library versions and extensions are pulled in, scanned, approved and stored before they run. See [Extensions](../architecture/library/extensions.md). | Planned |
| Checks a change cannot edit. | A change that touches a protected pipeline or policy file is checked by the target branch's definitions and needs a Clearance. This matters most when code is written by AI agents. See [Protected pipeline definitions](../concepts/protected-pipeline-definitions.md). | Planned |
| Every feature is free. | No tiers and no license keys. The hosted service charges for usage only: storage and Flight minutes. See [decision 11](../open-decisions.md). | Decided |

## The platform in one picture

```mermaid
%% alt: People, AI agents and Git events reach the Launchway server, which holds Git hosting, pipelines, the shared library and records; a Station on the customer's side connects out to it, claims steps and reaches the customer's secrets, registries and environments.
flowchart LR
  P["people, AI agents,<br/>Git pushes and triggers"]
  S["<b>Launchway server</b><br/>Git hosting, pipelines and delivery,<br/>shared library, records<br/><i>every Organization walled off</i>"]
  T["<b>Station</b><br/>on the customer side"]
  X["customer secrets,<br/>registries, environments"]
  P -- "web, API,<br/>command line, MCP" --> S
  S --- |"Station connects out,<br/>claims steps, returns<br/>logs and results"| T
  T -- "resolves secrets,<br/>pushes images, deploys" --> X
```

*Figure: the server plans, stores and records; only the Station touches the customer's systems, and it opens every connection itself.*

The server is one program over PostgreSQL. It is split into **cells**: each cell has its own database and serves its own Organizations, so the platform grows by adding cells. A **Station** is the program on the customer's side. It connects out to the server, claims the steps of a Flight, runs each step as a container image plus commands, and sends back logs and results.

## Where it stands

Launchway is being rebuilt in the open, foundation first. Every page shows its status at the top:

- **Built**: on the main branch and covered by the checks.
- **Building**: on a branch or partly merged; details can change.
- **Planned**: specified, not built. The page states the design the code will be written against, in the future tense.

| Built today | Being built | Planned next |
|---|---|---|
| Organizations and isolation, the data layer, the expression language, the job queue, encryption at rest, data classification, the API framework, the web application frame. | The entry ledger and audit trail, blob storage, operator access, Organizations and their people, modules. | Stations, pipelines, Git hosting, the shared library and extensions, records, identity and access, storage placement; then machines and images, and device management. |

The live table of areas is on [Concepts](../concepts/index.md#areas). The order of work, and this week's scope, are on the [roadmap](../roadmap.md).

## Read in this order

1. [Product model](../concepts/product-model.md): the objects (Organization, Project, repository, Flight, Launch, Clearance, Station, cell).
2. [Design principles](../concepts/principles.md): the rules every part follows, and which part carries each.
3. [Security model](../concepts/security-model.md) and [scale model](../concepts/scale-model.md): what the platform defends against, and how far it is built to grow.
4. [Your pipeline is yours](../concepts/your-pipeline-is-yours.md): what the platform controls in a pipeline, and what it leaves to you.
5. [Roadmap](../roadmap.md) and [decisions](../open-decisions.md): what comes next and the choices already made.

Then go to [Guides](../guide/index.md) to see how it is used, or to [Design](../design/index.md) to study how it works.
