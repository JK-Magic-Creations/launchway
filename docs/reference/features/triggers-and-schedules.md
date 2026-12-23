---
title: "Feature ledger: Triggers and schedules"
level: reference
status: next
question: "Which capabilities does the platform specify in triggers and schedules, and where is each specified?"
---

# Feature ledger: Triggers and schedules

**In short.** 15 capabilities in this area. A push starts a Flight today, and so do a pull request and a person; schedules and webhooks are not built. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Starting on a change

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A push starts a Flight, filtered by branch, tag and changed paths | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Built |
| Every trigger decision records in words why a Flight started or did not | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Building |
| Filter on paths changed since the last successful Flight of the same pipeline | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A pull request opened, updated or reopened starts a Flight, and a Flight for a fork gets no secrets | Built for branches of one repository, and no such Flight gets a secret; forks are planned | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Built |
| The state of a Flight is posted back to the commit and to the pull request | To the pull request of a repository the platform hosts; other hosts are planned | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Building |

### Starting by other means

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A named webhook starts a Flight, with body fields mapped to inputs and authentication set in the platform, never in the repository | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A schedule starts a Flight from a cron expression in a named time zone, with jitter and a rule for missed runs | - | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A Flight finishing in one pipeline can start another, filtered by outcome and outputs | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Event sources let an outside event stream start a Flight, such as a new image or a changed ticket | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| An event delivered twice starts one Flight, and a recorded event can be replayed | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |

### Order and re-runs

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Lanes: a newer push supersedes the waiting and running Flights of the same lane | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A concurrency group queues Flights fairly, by Organization and then by Project | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Re-run a whole Flight, only its failed steps, or steps by name, against the same commit; a plan says first what would run | A Flight of its own; the rest is taken over with its logs and files; secrets only while the commit is on its ref | [Pipelines: Running a Flight again](../../architecture/pipelines/index.md#running-a-flight-again) | Built |
| Cancel a Flight with a reason, and see who canceled it and why | The Station stops what runs within its renewal time and sends the log there is | [Pipelines: Canceling a Flight](../../architecture/pipelines/index.md#canceling-a-flight) | Built |
| A newer push to a branch replaces the Flights of older pushes, when the file says `supersede` | Off by default; the default branch only when named; Flights a person started are left alone | [Pipelines: Replacing older Flights](../../architecture/pipelines/index.md#replacing-older-flights) | Built |
