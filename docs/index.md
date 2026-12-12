---
layout: page
sidebar: false
aside: false
title: Launchway
titleTemplate: A build and delivery platform
level: frame
status: exists
question: What is this and where do I start?
---

<Landing />

<!-- On the repository host the component above is not shown; this part is. -->

<div class="lw-gh-fallback">

# Launchway

Launchway is a build and delivery platform: code hosting, pipelines and delivery, with Organizations isolated from each other. Keeping a record of every change as a side effect is a design principle; records are next. On the main branch are Organizations and their isolation, the data layer, the expression language and the job queue; the API and the web application are in development. Pipelines and Flights, Stations, storage placement, records, identity and access, modules (the migration part is built) and delivery are next.

## Levels

| Level | Answers | Example |
|---|---|---|
| [Concepts](concepts/index.md) | What a part is for, its model, what it guarantees and under which conditions. | [Organizations and isolation](concepts/tenancy.md) |
| [Architecture](architecture/index.md) | How it works: invariants, mechanism, failure modes, trade-offs. | [Leases and fencing](architecture/jobs/leases-and-fencing.md) |
| [Internals](internals/index.md) | The algorithm, the SQL, the locks and the tests. | [The claim path](internals/jobs/claim-path.md) |
| [Reference](reference/index.md) | Exact values, one row per identifier. | [Limits](reference/limits.md) |

[How to read these docs](how-to-read.md) explains the levels and how to move between them.

## Areas

The areas and their status are in the table on [Concepts](concepts/index.md#areas).

## Where to go

- Evaluate the design: [design principles](concepts/principles.md), [security model](concepts/security-model.md), [scale model](concepts/scale-model.md), [roadmap](roadmap.md).
- Understand a part in depth: [concepts](concepts/index.md), [architecture](architecture/index.md), [internals](internals/index.md), [glossary](glossary.md).
- Configure the parts that exist (no server runs on the main branch): [configuration](reference/configuration.md), [limits](reference/limits.md), [errors](reference/errors.md), [schema](reference/schema.md), [Organization lifecycle](architecture/tenancy/lifecycle.md).
- Each Organization defines its own pipelines and environment; the platform offers defaults ([your pipeline is yours](concepts/your-pipeline-is-yours.md)).
- Contribute to the code: [Developing Launchway](development/index.md).

## Now and next

The [roadmap](roadmap.md) lists each area with its status.

</div>

<style>
.lw-gh-fallback { display: none; }
</style>
