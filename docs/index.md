---
layout: page
sidebar: false
aside: false
title: Launchway
titleTemplate: Git hosting, pipelines and delivery
level: frame
status: exists
question: What is Launchway, how is it different, and where do I start?
---

<Landing />

<!-- On the repository host the component above is not shown; this part is. -->

<div class="lw-gh-fallback">

# Launchway

**Git hosting, pipelines and delivery in one platform, with every Organization walled off and every action on the record.**

One developer starts with no setup. An enterprise adds rules, Clearances and audits. Both write the same pipeline: an enterprise adds layers on top, never a different format. Run it yourself or use the hosted service; the product is the same.

## What makes it different

| Difference | What it means | Status |
|---|---|---|
| [Every Organization is walled off](concepts/tenancy.md) | A row-level policy in the database keeps each Organization's rows from every other, and a test proves it for every table. | Built |
| [Every action is on the record](concepts/ledger.md) | A change writes its ledger entry in the same transaction as the change. | Building |
| [Pipelines and libraries live in Git](concepts/next/library.md) | A pipeline is a file at a commit; a shared library is used at an exact, immutable tag. | Planned |
| [Secrets stay with you](concepts/next/stations.md) | The platform holds references; your Station resolves the values on your side. | Planned |
| [Nothing fetched from third parties at run time](architecture/library/extensions.md) | Library versions and extensions are pulled in, scanned, approved and stored before they run. | Planned |
| [Checks a change cannot edit](concepts/protected-pipeline-definitions.md) | A change to a protected pipeline or policy file is judged by the target branch's definitions and needs a Clearance. | Planned |
| [Every feature free, self-hosted or hosted](open-decisions.md) | No tiers; the hosted service charges for usage only. | Decided |

## How it fits together

```mermaid
%% alt: People, agents and Git events reach the Launchway server, where each Organization is walled off; a Station on the customer's side connects outbound, claims work and reaches the customer's secrets, registries and environments.
flowchart LR
  subgraph who["Who acts"]
    P["people: web, API, command line"]
    A["AI agents: MCP"]
    E["Git pushes and triggers"]
  end
  subgraph lw["Launchway server: self-hosted or hosted"]
    G["Git hosting"]
    PL["pipelines and delivery"]
    LB["shared library"]
    R["records: ledger and audit trail"]
    W["each Organization walled off"]
  end
  subgraph cust["Customer side"]
    S["Station"]
    X["secrets, registries, environments"]
  end
  P --> G
  A --> PL
  E --> PL
  S -- "outbound only: claims steps, returns logs and results" --> PL
  S -- "resolves secrets, pushes images, deploys" --> X
```

*Figure: the server plans, stores and records; only the Station touches the customer's systems.*

## Where it stands

The status of every part is on [Concepts](concepts/index.md#areas) and the order of work on the [roadmap](roadmap.md).

## Start here

- **Understand it:** [Concepts](concepts/index.md)
- **Use it:** [Using pipelines](guide/pipelines.md)
- **Read the design:** [Architecture](architecture/index.md)
- **Contribute:** [Developing Launchway](development/index.md)

</div>

<style>
.lw-gh-fallback { display: none; }
</style>
