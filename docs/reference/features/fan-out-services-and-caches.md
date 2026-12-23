---
title: "Feature ledger: Fan-out, services and caches"
level: reference
status: next
question: "Which capabilities does the platform specify in fan-out, services and caches, and where is each specified?"
---

# Feature ledger: Fan-out, services and caches

**In short.** 17 capabilities in this area. Seven are built: a step that is divided into parts, and service containers beside a step. The others are planned, and the pipeline file refuses their keys until the planner reads them. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Matrix and for-each

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A matrix runs a step once for each combination of named axes, with include and exclude rules | - | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| For-each runs a step once for each item of a list taken from an input or from the output of an earlier step | - | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| A limit on parallel copies keeps a large fan-out from taking every Station | - | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| A failed copy is named by its values, and a pipeline can stop the rest at the first failure or let them finish | - | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |
| A fan-out is bounded by a limit set in the platform, so a list cannot start an unbounded number of attempts | - | [Pipeline definition: Matrices and loops](../../architecture/pipelines/definition.md#matrices-and-loops) | Planned |

### Divided steps

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A step is divided into parts that run at the same time on as many Stations as there are, each with its share of the items a command lists, for any tool that takes a list | - | [Pipeline file: split](../pipeline-file.md#split) | Built |
| The items are dealt by how long each took in earlier runs, from the test reports, and evenly by name while nothing was timed; a wished time decides how many parts there are | - | [Pipeline file: split](../pipeline-file.md#split) | Built |
| Every item is in exactly one part: the first list fixes the division, and a part that lists something else fails and names what differs | - | [Pipeline file: split](../pipeline-file.md#split) | Built |
| The parts are shown as one step with their tests added up, the slowest part and what it had to do, and one part can be run again alone | - | [Pipeline file: split](../pipeline-file.md#split) | Built |

### Service containers

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A step names service containers, such as a database or a queue, that start before it and stop after it | - | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Built |
| A service is reached by its name, and the step waits until its health check passes | - | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Built |
| A service image obeys the same image rules as a step image | - | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Built |

### Caches

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A cache is restored by a key built from file contents, with fallback keys, and saved after a step that passed | - | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Caches are scoped by trust: a Flight of a fork never writes a cache that a protected branch restores | - | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Caches are encrypted for the Organization and expire by age and by size | - | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| List and delete caches by hand, with each delete in the audit trail | - | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Image layers are cached between builds without giving a build the cache of another Organization | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
