---
title: "Feature ledger: Work tracking and dashboards"
level: reference
status: next
question: "Which capabilities does the platform specify in work tracking and dashboards, and where is each specified?"
---

# Feature ledger: Work tracking and dashboards

**In short.** 12 capabilities in this area. Every row is planned: no work item, card or badge exists yet. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Work tracking

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Work items with a title, a description, a state, people assigned and labels | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Boards and milestones group work items by state and by target date | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A work item is linked to the commits, pull requests, Flights and Launches that name it, with no setup | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| An agent can take a work item under a lease and work on it, and its decisions go to a person | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| Connectors to outside trackers keep their items linked to ours | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |
| A release from a tag has notes and attached files, and its evidence is gathered as the work happens | - | [Pull requests and review: Work items and releases](../../architecture/git/review.md#work-items-and-releases) | Planned |

### Dashboards, cards and badges

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A home page of cards, with a default for each role and a layout of your own | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| A person or an Organization defines a card from a query or a measure, shown as a list, a number, a chart or a table | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| A module offers cards for its own records, and the same cards appear on the home, Project and repository pages | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery measures: how often changes reach production, how long they take, how often they fail and how fast they recover | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| A status badge for a pipeline or a release, readable without signing in where the owner allows it | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Every card is served by the API and the MCP server as well as the web application | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
