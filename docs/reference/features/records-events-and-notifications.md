---
title: "Feature ledger: Graph reads, events and notifications"
level: reference
status: next
question: "Which capabilities does the platform specify in graph reads, events and notifications, and where is each specified?"
---

# Feature ledger: Graph reads, events and notifications

**In short.** 10 capabilities in this area. Every row is planned: the graph has no writer and no reader yet. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Graph reads and inventory

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A module writes the nodes and edges of its records in the same unit of work that changes the record | - | [Software graph: Model](../../architecture/graph/index.md#model) | Planned |
| Read what a node depends on, what depends on it, and what held at a past time | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| Ask which running releases a vulnerability reaches, in one query | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| An inventory lists applications, services and their owners, with where each runs | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| Every repository has a code graph of its own, read by the same interfaces | - | [Software graph: Known limits](../../architecture/graph/index.md#known-limits) | Planned |
| A connector brings records from an outside configuration database into the graph | - | [Software graph: Known limits](../../architecture/graph/index.md#known-limits) | Planned |

### Events and notifications

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| An event stream of everything that is recorded, read by a cursor that survives restarts | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Signed webhooks for events of an Organization, with a delivery log and redelivery | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Notification channels for chat, e-mail and a generic webhook, sent when a Flight fails, an approval is requested or a Launch rolls back | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Each person sets what they watch and receive, and can take a digest instead of single notices | - | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
