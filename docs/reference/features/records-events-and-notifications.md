---
title: "Feature ledger: Graph reads, events and notifications"
level: reference
status: next
question: "Which capabilities does the platform specify in graph reads, events and notifications, and where is each specified?"
---

# Feature ledger: Graph reads, events and notifications

**In short.** 17 capabilities in this area. The inventory of Projects is built; every other row is planned. Writing graph nodes and reading what depends on what, and the past-time reads, are rows of [Kernel parts](kernel-parts.md) and are not repeated here. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Graph questions and inventory

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| From a commit or a library version, list the Flights, images, Launches and environments that it reaches | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| List the running releases that contain a package named in a new advisory, from the stored bills of materials | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| An inventory lists each application and service with its owner, its repository, its environments and the Launch now running in each | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| Products group Projects, and each Project carries facts: purpose, owner, support group, importance, tags and links | A fact a person wrote is never replaced by an automatic fill | [Inventory](../../architecture/inventory/index.md) | Built |
| One searchable, filtered list of Projects, a page at a time, with stars a person keeps for themselves | A page costs the page, however much the Organization holds | [Inventory](../../architecture/inventory/index.md) | Built |
| An Organization defines identifier schemes and custom fields of its own, and names the levels as it likes | A scheme can require a value held by one record only | [Inventory](../../architecture/inventory/index.md) | Built |
| The owner of a node comes from an owners file or is set by hand, and the page shows which | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |
| Every repository has a code graph of files, symbols and callers, read through the same operations | - | [Software graph: Known limits](../../architecture/graph/index.md#known-limits) | Planned |
| A connector reads records from an outside configuration database into the graph, each marked with its source | - | [Software graph: Known limits](../../architecture/graph/index.md#known-limits) | Planned |
| Every graph read is an operation of the API, the command line and the MCP server, with the same permission check | - | [Software graph: Reads and their cost](../../architecture/graph/index.md#reads-and-their-cost) | Planned |

### Events

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| An event stream of everything the Organization records, read with a cursor that continues where it stopped after a restart | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| A webhook for an Organization or a repository names the event kinds it wants and signs each delivery | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| Each webhook has a delivery log with the response, and a delivery can be sent again | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |
| A failed delivery is retried with growing waits, and the webhook shows its recent failures | - | [Git access and integration: Webhooks](../../architecture/git/access.md#webhooks) | Planned |

### Notifications

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A channel sends to chat, to e-mail or to a generic webhook | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| A rule sends a notice when a Flight fails, an approval is requested, a Launch rolls back or an accepted finding expires | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| A person chooses what they watch, the channel for each kind, and whether to get a digest instead of single notices | - | [Pull requests and review: Inbox and notifications](../../architecture/git/review.md#inbox-and-notifications) | Planned |
