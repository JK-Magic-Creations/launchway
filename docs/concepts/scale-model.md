---
title: "Scale model"
level: concepts
status: exists
question: "What is a cell, and which bounds are tested?"
---

# Scale model

**Question.** What is a cell, and which bounds are tested?

**Up:** [Concepts](index.md)  
**Down:** [Scale](../architecture/scale.md)

A **cell** is one deployment unit of the platform with its own PostgreSQL database. Every Organization has one home cell, and a cell serves only its own Organizations. The cell is the unit of scale: capacity within a cell is added by adding job servers.

## What it is for

A query that is bounded at ten Organizations and unbounded at ten thousand fails at the first Organization with a large backlog. The platform holds its operations to bounds on the work they do, and a test asserts each bound. A bound stated as a count of rows read, claims made or trips to the database does not depend on the machine. A bound stated in seconds does, and the one such bound compares times within a single run.

## The model

- An Organization names its home cell. A cell that is asked for an Organization it does not hold refuses, and names the home cell.
- Each cell has its own database. Job servers belong to a cell and share its round.
- A bound is a statement of the form "this operation reads at most this much at this size". Each is tied to a test.

```mermaid
%% alt: Organizations are assigned to one home cell each, and each cell has one PostgreSQL database; a cell refuses an Organization of another cell and names its home cell.
flowchart LR
  O1["Organization A"] -- "home cell c1" --> C1["cell c1"]
  O2["Organization B"] -- "home cell c1" --> C1
  O3["Organization C"] -- "home cell c2" --> C2["cell c2"]
  C1 -- "stores in" --> P1[("PostgreSQL of c1")]
  C2 -- "stores in" --> P2[("PostgreSQL of c2")]
  C1 -. "refuses C, names c2" .-> O3
```

*Figure: a cell answers for its own Organizations and refuses the others with the name of their home cell.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| An Organization is served by exactly one cell. | None. | [The cell](../architecture/scale.md#the-cell) |
| Listing and finding Organizations reads an index at 200,000 Organizations. | Asserted by a plan test at that size. | [Asserted bounds](../architecture/scale.md#asserted-bounds) |
| The job claim path reads only indexes with 1,000,000 queued jobs in 10,000 Organizations. | A plan test refuses a sequential scan and more than 200 discarded rows. | [Asserted bounds](../architecture/scale.md#asserted-bounds) |
| One Organization's backlog does not delay the others. | 99 Organizations of 10 jobs finish within 5,000 claims while one holds 100,000. | [Fairness](../architecture/jobs/fairness.md) |
| Added job servers do not add work per job. | With 1, 2, 4 and 8 servers the same jobs cost at most 1.25 times the visits of one. | [Asserted bounds](../architecture/scale.md#asserted-bounds) |
| State kept per caller is bounded. | API, in development. Each of the limiter's five tables has a maximum number of keys, and a call takes at most 32 steps at 200,000 keys. | [Asserted bounds](../architecture/scale.md#asserted-bounds) |

## What it does not do

- A bound is not a throughput promise. A figure in jobs a second or milliseconds is a recorded benchmark, depends on the machine, and no test asserts it. [Scale](../architecture/scale.md#what-no-test-asserts) lists what is recorded and what is asserted.
- It does not route a request to the right cell. A cell refuses an Organization that lives elsewhere and names the home cell; nothing sends the caller there.
- It does not move an Organization between cells.

## Go deeper

- Architecture: [scale](../architecture/scale.md), [fairness](../architecture/jobs/fairness.md).
- Reference: [limits](../reference/limits.md).
- Related: [product model](product-model.md), [Organizations and isolation](tenancy.md).
