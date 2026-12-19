---
title: "Work tracking and dashboards"
level: concepts
status: next
question: "How will the platform track work, and show what is happening, without a second system?"
---

# Work tracking and dashboards

**In short.** Work items, boards and milestones will be records in the same graph as commits, pull requests, Flights and Launches, so a work item lists what was done for it. Cards on the home page and the Project pages will show queries and measures, and every card will have an operation that returns its data.

::: warning Planned
Nothing on this page is built. It states the design that the code is written against.
:::

**Up:** [Product model](../product-model.md)  
**Down:** [Pull requests and review architecture](../../architecture/git/review.md) · [Feature ledger: Work tracking and dashboards](../../reference/features/work-tracking-and-dashboards.md)

A **work item** has a title, a state, people assigned and links. A **card** is a small view of a query or a measure. A **badge** is an image that shows the state of a pipeline or a release.

## The problem it solves

Work kept in one tool and code in another drift apart: no one can say which commit finished an item or which release carried it. The design links them as they happen, from a reference in a commit message or pull request.

## What a person does

| Step | One developer | An enterprise |
|---|---|---|
| Plan | Work items and a board. | States per Project, milestones, links to an outside tracker by key. |
| Link | A commit that names an item links to it. | Items list their commits, pull requests, Flights and Launches. |
| Watch | The home page cards. | Role defaults, cards from queries, measures from Launch records. |

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Same records | A card reads what the pages read, through an operation of the API. | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) |
| Agents under a lease | An agent takes an item under a lease; a person decides. | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) |

## How it fits

```mermaid
%% alt: A work item is linked to the commits, pull requests, Flights and Launches that name it, and cards on the home page read the same records.
flowchart LR
  W["work item"]
  G["commits and pull requests"]
  X["Flights and Launches"]
  H["cards and badges"]
  W --- G
  G --- X
  W --> H
  X --> H
```

*Figure: links are made from references as work happens, so a card reads what the pages read.*

## What it is not

It is not a project-management suite with its own data. Items are records of the same platform.

## Go deeper

- [Pull requests and review architecture](../../architecture/git/review.md#work-items-and-releases) and the [work ledger](../../reference/features/work-tracking-and-dashboards.md).
