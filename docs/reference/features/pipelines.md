---
title: "Feature ledger: Pipelines"
level: reference
status: next
question: "Which capabilities does the platform specify in pipelines, and where is each specified?"
---

# Feature ledger: Pipelines

**In short.** 28 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Planning

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Planning a Flight creates it, gives it a Flight number and admits it to a queue or lane in one transaction | The number comes from a counter per pipeline, so Flights of different pipelines never wait on one lock | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Start a Flight by hand and receive the created Flight | The Flight is queued and says it waits for a Station to read its definition; planning is next | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Building |
| Trigger record on the Flight: event, ref, branch, tag, commit, commit time, actor, message, author, pull request details, fork flag, target branch, inputs, schedule, webhook and changed files | Recorded in state rows with the trigger and its reason | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Source record: Git or directory source, outside-host credential, resolved addresses pinned by the egress check, and the libraries with their commits | Credentials resolved on the Station from a reference, never stored | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |

### Flight lifecycle

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Engine state as rows keyed by Organization with a snapshot per Flight and a notify channel | State in rows, partitioned history and an outbox for wake-ups | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight statuses: queued, running, succeeded, failed, canceled | One package holds every move between them and the finish rule | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Built |
| Step statuses: pending, queued, claimed, running, waiting, succeeded, failed, skipped, canceled | Eight statuses of a step attempt exist with the moves between them; the waiting status is not yet there | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Building |
| Flight created with all steps pending, moving to running on the first normal step claim; a deploy-kind claim does not start it | - | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Advance rules queue a step when its needs are met, condition matches, no hold applies, policy and gates pass, resources are available and secrets are allowed | - | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Finish rule: failed if any step not allowed to fail failed, canceled if any canceled, else succeeded | The rule is a function that knows an allowed failure; no engine applies it to a running Flight yet | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Building |
| Structured failure cause per step in a closed list: exit, timeout or infrastructure, with the exit code | - | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| One row per step attempt, so earlier attempts are never lost | The table and the list of a Flight's steps exist; nothing writes attempts yet | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Building |
| A step that never started shows no start or end time | No false times | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Lease per step attempt with expiry and loss detection | - | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Log ordering across servers by a per-lease sequence | - | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Live stream of Flight, step, log and deployment messages across servers over server-sent events, with keepalive, slow-client cutoff and re-authentication | - | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |

### Records

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Hash-chained audit log with export, verification and a stream to standard output | - | [Audit trail](../../concepts/audit-trail.md) | Building |

### Interfaces

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Start a Flight dialog with branch or tag picker, declared inputs drawn as a form with every input type, the server resolving again after each change, a what-will-run preview, variables in effect and library overrides | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page header with Project, pipeline, number, commit title, status including canceling and every wait kind, allowed-failure, draft and library-override badges, live dot, ref and commit chips, sentence line, estimate line and trace link | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Read one Flight by the number of its pipeline, as a link carries it | The same permission as reading a Flight by id; a number nobody has and another Organization's pipeline are the same not found | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| A Flight says who started it (kind and id) and what started it: a push or a person | Read from the Flight's own row, so a list costs no query for each Flight; the platform keeps no name for a person | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| A pipeline says whether the caller may start a Flight of it, so a page can hide or explain the action | Asked of the Authorizer as the start is; an archived pipeline says no | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Check the text of a pipeline file without running it, and see the problems with their lines and the graph a Flight would run | The same parser and planner a Flight uses; bounded in size and time; runs nothing and reads no repository | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Read the file of a pipeline wherever its repository is hosted: as a Station read it, from which commit and when, with its problems and its graph | Who may read the pipeline may read its file | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Have a Station read the file of a pipeline now, without a run, and say why when it cannot | For who may run the pipeline; one read of a ref at a time, given up after two minutes | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Follow the log of a step as text, waiting for new bytes, with the offset to ask for next and whether the log has ended | The same wait as the bytes form, shared | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| One API contract generating documentation, an API explorer and MCP tools | - | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Start a Flight through the API with ref, inputs, libraries and an idempotency key | A person session starts a Flight at a branch, tag or commit with an idempotency key; inputs and libraries are not accepted yet, and a token cannot start one | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Building |
