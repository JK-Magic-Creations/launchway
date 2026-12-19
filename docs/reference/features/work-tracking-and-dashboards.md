---
title: "Feature ledger: Work tracking and dashboards"
level: reference
status: next
question: "Which capabilities does the platform specify in work tracking and dashboards, and where is each specified?"
---

# Feature ledger: Work tracking and dashboards

**In short.** 16 capabilities in this area. Every row is planned: no work item, card or badge exists yet. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Work items

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A work item has a title, a description, a state, people assigned, labels and a repository | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A Project defines the states a work item moves through | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A board shows work items as columns by state, and moving one changes its state and records the change | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A milestone has a name and a due date and shows how many of its work items are closed | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A commit message or pull request that names a work item links to it, and a merge can close it | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A work item lists the commits, pull requests, Flights and Launches linked to it | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| An agent takes a work item under a lease that expires, its changes arrive as a pull request, and a person decides | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A work item is linked to an item of an outside tracker by its key, and shows that item's state | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A release is made from a tag with notes drawn from the merged pull requests and closed work items, attached files, and the Flights, scans and Clearances behind it | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |

### Cards and measures

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| The home page is a set of cards, with a default set for each role and an order each person can change | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| A card is defined from a query over records or from a measure, and is shown as a list, a number, a chart or a table | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| A module declares the cards for its own records, and the same definitions serve the home, Project and repository pages | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Four delivery measures computed from Launch records: how often changes reach production, how long a change takes, how many fail, and how long recovery takes | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Every card has an operation that returns its data, so the API and the MCP server read what the page shows | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |

### Badges

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A badge image shows the state of a pipeline or the latest release | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| A badge can be read without signing in only if the owner allows it for that repository, and the owner can turn it off | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
