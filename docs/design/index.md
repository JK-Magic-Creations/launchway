---
title: "Design"
level: frame
status: exists
question: "How is Launchway designed, and in which order should I read the design pages?"
---

# Design

The design pages state how each part of Launchway works and what it guarantees. They are written for architects and engineers who want to judge the design, not only use the product. Every part is described at three depths, and each page links to the next one down.

| Depth | Answers | Holds | Start at |
|---|---|---|---|
| [Concepts](../concepts/index.md) | What is the part for, and what does it guarantee? | The model, the guarantees and the conditions they hold under, what the part does not do. One screen and one diagram. | [Organizations and isolation](../concepts/tenancy.md) |
| [Architecture](../architecture/index.md) | How does it work? | Invariants, each with the check that holds it and the test that fails it; components; mechanism; failure modes; limits; trade-offs. | [The wall](../architecture/tenancy/wall.md) |
| [Internals](../internals/index.md) | How does it work exactly? | The algorithm, state machine, locks, races, constants and tests. | [Binding](../internals/tenancy/binding.md) |

Exact values (limits, errors, configuration, schema) are in [Reference](../reference/index.md).

## Built and planned parts

A **Built** page describes code on the main branch; its invariants name the test that holds each one. A **Planned** page is the specification the code will be written against: its invariants name the test that must fail when the property breaks, and it is written in the future tense. Pipelines, Git hosting, the shared library, Stations, machines and images, and device management are planned; the kernel they run on is built. The status of each part is on [Concepts](../concepts/index.md#areas).

## Read in this order

1. [Design principles](../concepts/principles.md): the rules every part follows.
2. [Security model](../concepts/security-model.md) and [Security architecture](../architecture/security.md): the threats and where each is stopped.
3. [Scale model](../concepts/scale-model.md) and [Scale architecture](../architecture/scale.md): cells, bounds and the tested limits.
4. [Architecture](../architecture/index.md): the kernel, modules and commands, and how dependencies point.
5. The foundation, in dependency order: [The wall](../architecture/tenancy/wall.md), [Data layer](../architecture/data/index.md), [Job queue](../architecture/jobs/index.md), [Expression language](../architecture/expressions.md), [Encryption at rest](../architecture/crypt/index.md), [API framework](../architecture/api/index.md).
6. The product parts: [Pipelines](../architecture/pipelines/index.md), [Git hosting](../architecture/git/index.md), [Shared library](../architecture/library/index.md), [Machines and fleets](../architecture/machines/index.md), [Device management](../architecture/devices/index.md).

## How a design page is shaped

Each page opens with a summary and its status. It then states the problem and scope, the invariants, the components and the mechanism, the failure modes, the limits and trade-offs, and what is known not to be done. A page links to the pages above and below it, and to the [glossary](../glossary.md) for each term of record.
