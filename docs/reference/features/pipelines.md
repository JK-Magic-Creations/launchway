---
title: "Feature ledger: Pipelines"
level: reference
status: next
question: "Which capabilities of the original Launchway in pipelines does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Pipelines

**In short.** 319 capabilities of the original in this area: 252 kept, 65 improved, 2 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Planning

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Planning a Flight creates it, gives it a Flight number and admits it to a queue or lane in one transaction | Improved: the number comes from a counter per pipeline, so Flights of different pipelines never wait on one lock | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Plan-only start that shows what a Flight would run, using the same planner as the server and the offline check | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Definition and per-step fingerprints recorded for path plans and re-run reuse | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Pipeline text stored once per content hash, with the exact text a Flight ran shown on the Flight | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Pipeline parsed once per content digest so hundreds of pipelines can start at once | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Start a Flight by hand and receive the created Flight | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Station asks the server to start a Flight | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Draft Flight from unsaved pipeline text with a library override and a hash, secrets only by opt-in; it never deploys, joins a lane, supersedes or satisfies a required check | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Draft Flight badge and notice on the Flight | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Library override badge and callout on a Flight | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Replay of a Flight with edited text | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Server-set marker on Flights started with overrides, replays and result triggers | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Lookup runs that build option lists for forms, with no secrets, never part of a Flight | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Trigger event kinds: push, manual, draft, pull request, schedule, webhook, rollback and lookup | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Trigger record on the Flight: event, ref, branch, tag, commit, commit time, actor, message, author, pull request details, fork flag, target branch, inputs, schedule, webhook and changed files | Improved: recorded in state rows with the trigger and its reason | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Source record: Git or directory source, outside-host credential, resolved addresses pinned by the egress check, and the libraries with their commits | Improved: credentials resolved on the Station from a reference, never stored | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Each step attempt records what it was given, with where each value came from, a truncated flag, and secret references never values | Improved: values are never stored, only references resolved on the Station | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Exactly-once push claim per commit, with older mirrors unable to move refs back | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Per-pipeline push claims when several pipelines match one push | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |
| Push decision history of started, ignored, error and skipped-by-path outcomes per ref | Kept | [Pipelines: Planning](../../architecture/pipelines/index.md#planning) | Planned |

### Flight lifecycle

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Flight state as a deterministic fold of an append-only event log | Replaced by state in rows, not an event log | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Engine state as rows keyed by Organization with a snapshot per Flight and a notify channel | Improved: state in rows, partitioned history, an outbox replaces the notify channel | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| History of a Flight's state changes listed in order with type, time and data, with an event log tab and timeline | Replaced by history rows and entry-ledger entries shown on the Flight | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight and step events: created, cancel requested, resumed, finished, reviewed, queued, skipped, leased, started, lost, canceled and reset | Improved: kept as state and history rows | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Approval events: waiting, approved, rejected and each approval recorded for multi-approver Clearances | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Reuse record when a re-run takes an earlier outcome | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Deploy, rollout command and verify events: waiting for lock, waiting for change, opened, action done, observing, phase, closed, command, taken, interval, verdict and override | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Queue and lane events: held, admitted, bumped, trusted, waiting, started, replaced and skipped | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Policy evaluated record, with policy and verification decisions written in the same transaction as what they allow so the record alone reproduces them | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Facts carried with Flight records: project, number, trigger, source, step, attempt, lease, Station, outcome, exit code, outputs, skip kind, deadline, cause, lane, queue, inputs, re-run link, reuse, approvals, tests, findings, bill of materials, artifacts, caches, image, coverage, policy, verify and AI | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight statuses: queued, running, succeeded, failed, canceled | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step statuses: pending, queued, claimed, running, waiting, succeeded, failed, skipped, canceled | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight states shown beside status: cancel requested with reason, superseded-by, lane state, queue hold, restriction, review of an emergency rollback | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Flight created with all steps pending, moving to running on the first normal step claim; a deploy-kind claim does not start it | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Advance rules queue a step when its needs are met, condition matches, no hold applies, policy and gates pass, resources are available and secrets are allowed | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step skipped when upstream is blocked or its condition, path or restriction does not match | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step fails when a policy gate blocks, secrets are refused in a draft or pull request Flight, or an image or resources are refused | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Step canceled by a Flight cancel or by a failed stop-on-first-failure member | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Finish rule: failed if any step not allowed to fail failed, canceled if any canceled, else succeeded | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Skip kind recorded for each skipped step: condition, upstream, not needed, superseded, paths or restricted | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Structured failure cause per step in a closed list: exit, timeout or infrastructure, with the exit code | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| One row per step attempt, so earlier attempts are never lost | Improved: attempts are kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| A step that never started shows no start or end time | Improved: no false times | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Newer push or pull request Flight cancels older Flights of the same ref and pipeline, on by default for pull requests | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Superseded Flight records the newer Flight that replaced it, with the cancel reason and a notice | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Learned sizing recorded at hand-out so a lost attempt keeps its sizing | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Lease per step attempt with expiry and loss detection | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Log ordering across servers by a per-lease sequence | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Deployment phases and verification verdicts shown on the Flight | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Time-remaining estimate learned from typical step times, from median and percentile ranges of earlier Flights, ignoring outliers and saying when samples are too few | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Live stream of Flight, step, log and deployment messages across servers over server-sent events, with keepalive, slow-client cutoff and re-authentication | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Version-skew guard: a Flight with features this server does not understand is shown but never acted on | Improved: cells upgrade one at a time, and an older server never acts on a newer Flight | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Compare a Flight side by side with the system it replaces | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Pull request Flights record the target branch and link to the pull request | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Commit page lists the Flights for that commit; repository and branch lists show the last Flight | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |
| Failed-but-allowed steps shown distinctly from failures | Kept | [Pipelines: Flight lifecycle](../../architecture/pipelines/index.md#flight-lifecycle) | Planned |

### Waits and reasons

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Every wait names its reason in words, who or what releases it, a countdown where one exists and the time it first waited | Improved: every wait shows its reason and who or what releases it | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Wait kinds with reasons: quota full, cluster full, no Station, Stations busy, retry pause, Flight limit, held and behind priority | Improved: each reason is named and shown in words | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Waits on people and environments: person, lock, observe, change Clearance and paused verification, each recording what it waits for | Improved: the reason is named | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Held or lane-waiting Flight stays queued with no step queued and shows why | Improved: the reason is shown | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Why a Flight did not run recorded for event-started Flights, with the filter, rule or limit that refused it | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Capacity wait: a Station reports quota or cluster full and the step is queued again with a growing pause up to a cap, with the reason displayed | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Capacity wait with a maximum, or none when turned off | Improved: visible setting | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| A step asking for more than the namespace or quota allows fails naming the limit; a quota wait names its real cause | Improved: the real cause is named | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Launch pickup wait with its own limit and failure cause when no Station takes it | Improved: visible setting | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Queue wait measured per cause from when needs are met | Improved: measured per cause | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Early warnings and queue-wait time shown to the person waiting | Improved: every wait shows its reason | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Silent waits get phase lines and a quiet heartbeat naming the cause, and a live-but-quiet indicator with time since last output | Improved: it says why it is quiet | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Time-and-capacity breakdown page showing where each Flight's time went, reserved versus used | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Approval wait with quorum from approvers and the environment minimum, self-approval rule recorded at creation, and a protected environment asking again | Improved: a solo developer approves own work by default | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Verify paused for a person: approve means passed, reject means failed, with override | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy lock wait with queue of newest or all, free locks handed on | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy wait for change Clearance | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy window and freeze waits, with an emergency Launch going through with a reason and holds holding no lock | Improved: rollback never blocked by a window, lock or freeze | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Deploy observe wait while deployment Stations watch the outcome | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Suspend and resume of input and approval steps, with a durable wait that holds no lease | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Restricted Flight for forks, first-time contributors and automation accounts: no secrets, Launch, cache save or push until a person grants run with secrets | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| Secrets in a draft or pull request Flight fail before the claim unless allowed | Kept | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| The record says why a Flight was held or superseded | Improved: shown from state rows | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |
| A waiting Flight is announced once per change to assistive technology | Improved: announced once | [Pipelines: Waits and reasons](../../architecture/pipelines/index.md#waits-and-reasons) | Planned |

### Retries, timeouts, cancel and re-run

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Retry delay computed as wait multiplied by a back-off factor raised to the failure count, capped, with failures counted since creation or resume | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| A retry records a failed attempt and a queued next attempt with a not-before time and a stated reason; the Station is given it only after the back-off | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Retry by kind of failure with back-off: exit code, timeout or infrastructure | Improved: a lost Station is retried by default and a failed test is not; one set of back-off curves | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Memory-killed step queued again once with doubled memory when sizing was automatic | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Lost lease recovery with a reaper, a loss limit and the step retry policy | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Lease grace after a server restart so running steps are not marked lost | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Coverage floor failure after success is final; quarantine can flip failures | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run and resume reset failure counts | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Step timeout enforced on the Station: terminate, grace period, then kill, with a hint about network policy | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Separate expiry for input and approval waits | Improved: a slow store never stalls deadlines | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Flight timeout excluding waits for approval, lane and holds and the time between its end and a resume, with a fresh budget on resume, the maximum holding for re-runs and resumes, and exactly one server expiring it | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Launch time limit starting when a Station takes the step | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Installation-wide maximum Flight timeout that pipelines may not exceed, with the upper bound visible | Improved: every limit is a visible setting with its default shown | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Cancel a Flight: refused when finished, safe to repeat, pending and waiting steps canceled at once and running steps told on the next heartbeat | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Cancel of a Flight with an open Launch and abort-on-cancel sends an abort | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| A Launch still open is never abandoned by supersede or lane replace, and Flights holding an open Launch are skipped | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| An assistant that proposes a fix for a failed Flight as a pull request, for people to review and merge, never pushing to a protected branch | Improved: a new capability, offered after the first pipelines run | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Cancel reason recorded when not by hand: superseded, Flight timeout, replaced in lane, skipped because lane busy, policy | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Supersede cancels older queued or running Flights of the same Project, ref and pipeline file in one transaction, with the pull request default switchable off | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Resume a failed or canceled Flight from the steps that did not succeed, resetting failed, canceled and upstream-skipped steps in the same Flight and workspace while it is kept | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Resume refused for rollback Flights, after a Launch opened and over the maximum, retaking its lane, with advice naming an action that works | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Resume gives a timed-out Flight a fresh timeout and restates whether a draft may use secrets | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run as a new Flight linked to the earlier one, with the same commit, graph, library commits and trigger, recording from which steps it ran | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run from one or several steps, reusing earlier outcomes and outputs and recording which Flight and attempt each reused outcome came from | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run failed steps with the smallest start set covering every failure | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run keeps approvals before the start step and asks again for those after it | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run plan preview and dialog offering whole, failed steps or from a step, showing what runs, what is reused and which approvals are asked again | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run reuse by skip kind: condition, not needed and paths reused; upstream, superseded and restricted evaluated again | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run from a step restores skipped steps' outputs or refuses naming the step | Improved: outputs restored | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run advice from one planner-checked function | Improved: advice is always runnable | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run refusals with advice: a deploy step is not reused when unsuccessful or when its Launch parts run again, and rollback Flights cannot be re-run | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run planner supports one matrix combination and shows reused findings and results | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run of a draft states whether secrets are allowed; re-run of a pull request keeps its secret permission | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Reused-steps note on a re-run Flight | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Re-run with debug logging | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Run steps according to the outcome of the previous Flight, including fixed and regressed | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Bisect to find the commit that broke a pipeline, with a draft fix pull request | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |
| Rebuild proof for deterministic builds | Kept | [Pipelines: Retries, timeouts, cancel and re-run](../../architecture/pipelines/index.md#retries-timeouts-cancel-and-re-run) | Planned |

### Lanes and queues

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Lanes: a named group in which one Flight runs at a time, split by ref, pull request or input | Improved: lane keys are escaped so two different inputs never collide | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Lane policy when busy: wait with newest only or all in order, replace the holder, or skip, never combined with supersede | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Flight records the lane it joined, its label, its state of waiting, holding, replaced or skipped, and the Flight on the other side | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Lane holders and waiting Flights kept in order; a lane is released when its holder fails or is canceled, a canceled waiter leaves the line, drafts and re-runs do not join, and a lane with waiters and no live holder recovers by itself | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| List a repository's lanes with the holding Flight and the waiting Flights in start order | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Lane banners for waiting, replaced and skipped Flights, and a lane filter | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Scheduled Flights wait in the lane and state why | Improved: the queued reason is shown | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Separate release lane for deploys with a Kubernetes priority class, off by default, that gets steps first in a pool that asks without starving builds | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Concurrency limits per Project, pipeline, event kind and automation account hold a Flight with a stable reason code, treating automation-started Flights separately | Improved: every limit is a visible setting and every hold shows its reason | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| A push to a protected branch or tag, and the main-branch build, is never held by a queue limit | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| A burst of automation pull requests is held so the main build goes | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Operator hold on a queued Flight is never released by the limits themselves | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Operator actions on a queued Flight: run next, hold and release, refused with a reason when the Flight cannot move | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Queue panel titled Waiting for room showing why each entry waits, which Flights it waits behind and its position | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Queue order: operator bump first, then priority by class, then age, with protected push, push, pull request, schedule, manual and automation last | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Held Flights go by priority and operator action, in arrival order for one instant, and a held Flight wakes only its holder | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Fair share across Organizations by a maximum running count and a weight, so one Organization cannot starve another | Improved: fair share across Organizations is a visible setting per Organization | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Hierarchical fair share across Organization, Project, repository and pipeline weights, with a queue indexed by pool | Improved: fairness extends inside an Organization, with ceilings | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Environment queue policy of newest | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Step-level shared limit, semaphore and named lock across repositories and an Organization | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Loop max-parallel waits shown as a hold | Kept | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |
| Supersede is all or nothing, sparing open Launches and sibling pipelines, and a superseded Flight is canceled with its step states told truthfully | Improved: states are true after cancel | [Pipelines: Lanes and queues](../../architecture/pipelines/index.md#lanes-and-queues) | Planned |

### History and retention

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Keep a Flight, and release it again, so retention never removes it, with a button on the Flight | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Retention policy: days a finished Flight is kept, days audit entries are kept, archive on or off, pruning on or off, with per-Repository and per-Flight overrides | Improved: each limit is a visible setting with its default shown | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Per-pipeline retention and notification settings | Improved: settable for one pipeline, every limit visible | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Preview of what pruning would remove now, or why nothing would be, shown before pruning can be turned on | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Each finished Flight archived as one bundle in blob storage with its digest and a small searchable index, the index row staying after the Flight is removed | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Flight children partitioned by time, with archive and retention by detaching whole partitions | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Protection by reference: a Flight that deploys, pushes an image, is rolled back to, releases, keeps an artifact, saves infrastructure state or proposes work is kept past retention | Improved: protection is shown on the Flight with the reason | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Retention keeps Launch evidence while removing artifacts and images | Improved: Launch evidence protected from pruning | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Pruning runs in chunks and looks again later when a Flight is protected or pruning could not finish | Improved: pruning is a scheduled job from the job queue with a visible reason | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Retention sweeps for path bases, ended caches, Station identities, variable changes, configuration changes, images, deployment timelines, commands, change and incident records, notices and notifications | Improved: every kept table has a retention setting and a sweep | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Find Flights by Repository, status, branch, tag, actor, commit prefix, pipeline file and date range, including archived Flights | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Archived Flight page, read-only, with steps, test summaries, audit entries, log line counts and step logs read from the bundle with search | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Download an archive bundle as line-delimited JSON, with audit entries reduced to ids and hashes unless the caller is an administrator | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Cross-Flight log search streaming matching lines with totals, bounded by days, number of Flights and number of matches | Kept | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |
| Live event stream, log search, history, archive and retention | Improved: logs in storage objects, archives bounded, no cut splitting characters | [Pipelines: History and retention](../../architecture/pipelines/index.md#history-and-retention) | Planned |

### Records

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Hash-chained audit log with export, verification and a stream to standard output | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Side effects around steps: policy gates, test report parsing and quarantine, coverage floors, findings and bills of materials, artifact bookkeeping, cache results | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Side effects around steps: step notes, usage for sizing, estimates, attention facts, notifications, audit, delivery metrics, live publishing | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Debrief report for every Flight with per-step covered-commit records and badges | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Evidence pack and change receipt per production Launch as a by-product | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Software graph per repository and global, showing impact, build order, needs and where each piece runs, with refresh and a requirements proposal | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Trace export of Flights to outside tracing tools, off unless an administrator sets an endpoint, with a sampling ratio, trace id derived from the Flight id, and an allow-list of attributes excluding command lines, environment, tokens, secret names and paths | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Metrics endpoint with counters and gauges in a standard scrape format, a generated catalog and disk usage metrics | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Idempotency keys on write requests | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |
| Published performance target for time to first feedback | Kept | [Pipelines: Records](../../architecture/pipelines/index.md#records) | Planned |

### Interfaces

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Pipelines list with one row per pipeline file showing status, repository and name, ref, commit, stage dots with one dot per step of the latest Flight, duration, started-by and time | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipelines opened as a finder on Mine with search first, a tree of Projects and repositories, stable copyable addresses and a keyboard shortcut to open it | Improved: finder for thousands of pipelines, Projects as folders, never one flat list | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipelines list filters All, Mine, Starred, Failing, Scheduled and By hand with counts, a filter box with state held in the address, group by, sort and show more | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Star a pipeline | Improved: stars follow the person across browsers | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline list actions: open, run with an inputs form, row menu with Flights, ways to run, edit and repository, add buttons and try without saving | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Start a Flight dialog with branch or tag picker, declared inputs drawn as a form with every input type, the server resolving again after each change, a what-will-run preview, variables in effect and library overrides | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline types for utility, CI and release work that change screens, defaults and measures but not rules | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Folders derived from pipeline names such as payments, api and build | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| One pipeline shown in more than one Project, with one home | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Project pipeline navigation with pages for Pipeline, Flights, Tests, Security, Standards, Insights, Caches, Configuration, Variables, Toggles and Code host, and a trend and pass rate | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline page header with status, path at the default branch, trigger summary, problem callout, running-now banner, recent Flights strip with success rate, and tiles for median duration, Flight count and slowest step | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline view modes Live, Text, History and Draw, with a graph, list or text toggle and the validated file shown at the default branch commit | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline Flights tab with filters by branch or tag, mine, failed, running, started-by kind and date range, paging, log link and whole-Flight re-run | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Applications a pipeline launches, with state tiles, search, view and environment filters, grouping, open Launch, rollback control and paging for pipelines launching hundreds | Improved: the server keeps the list of applications a pipeline launched | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline insights tab with duration trend, slowest steps, failure causes and queue wait median | Improved: computed from per-step records | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Ways to run tab listing by hand, triggers from the file with schedules and next due time, webhooks with signing state and copyable address, and command-line, API and MCP snippets, with who may run it | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Called-by-other-pipelines panel, and the pipelines this one calls | Improved: Flights record which pipeline started them | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Test delivery of a webhook trigger | Improved: a test delivery shows what would start | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline start form tab listing the declared inputs | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline settings tab with concurrency, who can run it, environments it may launch to and editing the file | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline editor with branch picker, unsaved-changes pill, tab indent, problem list with jump, live preview with steps, and containers | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Editor variables-in-effect aside and library override editor | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Editor actions to run this draft and to run this branch after saving | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Import wizard: choose files from the repository or paste, pick a source format, side-by-side result with findings anchored to lines, dry toggle, fixes, then commit as a pull request or download | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flights list across the repositories the caller may see, newest first, with needs-attention, in-progress and all pills, list or by-place views, include archived, state chips, filters, search, paging, an events variant and a trend strip | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flights list with a Launch line per row | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page header with Project, pipeline, number, commit title, status including canceling and every wait kind, allowed-failure, draft and library-override badges, live dot, ref and commit chips, sentence line, estimate line and trace link | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight stats band: status, duration, steps, tests and security | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page density toggle between summary and everything, adding lane, timeout countdown, cancel reason and could-not-run steps | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight banners: restricted Flight with run with secrets, rollback with acknowledgement, needs newer server, Station and pool hints, superseded, draft, library override, no pipeline file, started-with, variables in effect, verification waiting, deploy waiting, lane position, failed-but-allowed and cannot be resumed | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight graph with level columns, status markers, badges, group and chain folding, loop collapse, minimap and keyboard navigation, with skip reasons in words | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Live Flight graph, timeline, critical path, replay and value-stream view | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Matrix and loop panel with a grid of members | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Step panel with attempt chips, timing line with usual time and progress, why it waits, reused-from note, Launch link, deployment, verification and AI result | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Step panel with failed-tests callout, cache results, custom step notes, policy block callout, cause, excerpt, explain failure and image result | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Step facts: group or template, needs, when, on failure, retry, secret references, timeout, waited for a Station and outputs | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Per-attempt inputs view with variable, value, source, standard values and script as given, and where memory and CPU sizing came from | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Failure panel naming what went wrong, such as exit, timeout, killed by memory, policy, deploy, infrastructure, could not run or unknown, with advice and actions | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page shows the running command, time since last output, CPU and memory | Improved: quiet steps are visible | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page tabs for steps and logs, graph outline, tests, coverage, reports, images, verification, security, artifacts, Launches, policy, history and pipeline definition with an edit-as-draft action | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page with progress graphic, Clearance card with evidence and the Flight's data: levels, trigger detail, findings, deployments, re-runs, source and draft | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight actions: re-run whole, re-run failed steps, re-run from a step, keep and release a kept Flight, cancel, resume, run next, hold, release and run with secrets | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page live updates through a stream with refetch guards and a running clock | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Failure-first Flight page with a what-failed card showing the last log lines, stage timeline with Clearance gate markers, timing waterfall, critical path and queue time apart from run time | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight page tabs are accessible with correct roles and keyboard use | Improved: accessible | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Launch view with overview, details, logs, history, traffic and object tree | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Launches page, release matrix, what-is-where view and Application record | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Clearances page of everything waiting for a decision, with per-person filtering | Improved: Clearances are filtered per person | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Home in one answer: what needs the person, Flights running now with the person's first, Repositories by Project with health, and favorites | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Attention list: what needs a person with why and what to do, items set aside for the caller only with an optional snooze, brought back singly or together, and failures a newer Flight is already retrying | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Attention rule used everywhere: a failed Flight appears only when nothing newer is running, waiting or has succeeded on its branch or pull request | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Activity page and continue list showing each Flight once, including push-started Flights | Improved: no duplicates and no missing Flights | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Personal activity trail with recent items and their exact addresses, what changed since for a Flight, and record, pause, resume and clear | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Test results tab and debrief summary with an empty state that names the cause | Improved: the cause is named | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Tests and coverage page across Flights | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Build caches page | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Stations and pools settings page | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Policy rules settings page | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Variables pages at Project and installation level | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Library pages for starters, templates and steps with used-by and tabs | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Event sources and events page with the decision per trigger | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Insights pages at installation, group and Flight level | Improved: numbers computed from records | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flights search, log search and audit log pages | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Dependencies page with dependency list and update previews | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Repository page with Overview and Files tabs, branches with trend, tags, about, recent push decisions, badges and links to tests and security | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Repository settings for pipelines: triggers and schedules table, environments allowed, security scanning, webhooks, merge rules, protected tags and badges | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Repositories page by Project | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline Reviews tab, Hosts, Machine images and Traffic pages | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Work boards, backlog, sprints, items and agents pages | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Work-item stream with action, agent assigned, review requested, handed back and state messages | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Explorer trees with favorites, collections, move and new dialogs | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Group list with tabs All, Mine, Starred, Last visited and compliance scope, an organize wizard, and group pages with a stat band, tabs, and move-Projects and move-Flights actions | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| First-run wizard and setup guide with skip and resume | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Wizards for adding a pipeline, Station with a copyable join command and live appearance, environment, health source, model, policy and connecting a repository, each with a check-and-create summary | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Bring-in-repositories wizard importing from another Git server with select all, import count, stop and retry of failed ones | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Guided interface for a beginner | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Home dashboard of widgets with a viewing switch of mine, my groups or everything, a period choice, and banners for repositories without pipelines, no group and a shared layout | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Home customization: drag and keyboard reorder, small, medium and large sizes, edit settings, remove, add from catalog and make a widget | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Home layout saved per user, adopt or follow a shared layout, stop following without losing the view, with a widget cap | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Role default dashboards that administrators set and reset, with a person able to reset to the role default, and sharing a Project's layout | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Placeholder for a widget not in this version | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Needs-attention widget with setup rows and failed, stuck and needs-a-look items, re-run failed steps or see why, set aside and bring back | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Clearances waiting widget with Project, message, who, expiry, quorum and evidence, with clear and hold | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flights in the air widget with status, duration and progress, with cancel | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Finished Flights widget with run again as re-run failed steps with a plan and undo | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Latest Launches widget with rollback actions | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Delivery metrics widget with the four measures, ratings and trend against the previous period | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| My groups widget with Project counts and health words | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Open pull requests widget | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Queue and Stations widget showing the number of Flights waiting and the Stations answering, narrowed by the dashboard view | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Security findings widget with critical and high counts and chips | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Finish setting up widget for administrators | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| My work items widget | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Note widget and pinned-view widget at any level | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Custom widgets as data with title, view, sizes, audience of only me, a Project or everyone, settings and a data source, fed by a list, an insights measure or a step that runs code | Improved: defined as data, with preview | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Widget frame with title, count, view all, skeleton, error with try again, stale banner, row caps with show more, empty line, confirm dialog, toasts with undo, focus handoff, primary row action with more menu and number mode | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Widgets mountable below Home at Project, application, environment, repository and pipeline levels | Improved: every level mounts widgets | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Counts that match across header, card and list | Improved: one computation feeds every place a count appears | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Canceled Flights never shown as passed | Improved: canceled is its own state everywhere | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Load failures shown as errors, not as empty | Improved: a failed load shows an error | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Inbox page of personal notices with open and all filter, mark read and dismiss | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Notification settings with per-kind channel, watches per repository or group with level, quiet hours and time zone, digest hour and mail server test | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Top bar with logo, action bar, inbox with count, theme toggle and help button | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pulse line showing whole-installation health as quiet, running, waiting or failing, announced to screen readers | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Left sidebar grouped as Home, Groups, Repositories, Pipelines, Flights, Clearances, Launches and Artifacts, then Work, Insights, Activity, Library, Access and Settings, collapsible with counts | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Phone tab bar and drawer with Home, Flights, Clearances, Launches and Menu with badges, and one-handed approve | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Phone app with one-tap Clearances | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Breadcrumbs with a per-page override of the last crumb | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Action bar opened by slash or a key chord, searching wizards, actions, pages, Projects, see-why-it-failed and decide-what-is-waiting | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Keyboard shortcuts dialog and tree navigation keys, with single-key shortcuts that can be turned off | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Guide rail on each page saying in plain words where the person is, what they can do and a learn link, with an optional question to a configured model | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| User menu with name and role, search hint, sign out, shortcut toggle, density and theme | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Dark and light theme and density preference, remembered per person | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Skip link, announced page titles, focus management on page change and roles on trees and tabs | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Accessibility rules: no color-only status, no moving primary action, no graph that scrolls only sideways | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Status pill vocabulary of queued, running, passed, failed, waiting for Clearance, canceled, skipped, degraded and unknown, each with shape, color and word | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Page skeleton with breadcrumb, header with title, subtitle, one primary action and status, address-backed tabs, an identical list toolbar and a freshness indicator | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Error boundary per page, tab and widget that resets on navigation | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Footer showing the version | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Banner when no sign-in is configured | Improved: sign-in required from day one | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pages for features not yet built are hidden until they exist, never a button that does not work | Improved: hidden, not placeholder pages | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Server computes one list of available actions per resource with a reason and who may act | Improved: tested both ways, so no button that does not work | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Buttons that change state show a busy state and cannot be submitted twice | Improved: busy state | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Every list has a visible limit and cursor paging, with cost that does not grow with history | Improved: cursor paging, visible limits, no whole-table reads | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| In-app documentation with search, public and bundled, and a Learn app readable without sign-in with a shipped search index and sections Start here, Concepts, Tutorials, How-to, Guide, Reference and Security, with reader paths for developers, operators, security reviewers and decision makers | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Concept, tutorial, guide, how-to and reference documents covering pipelines, Flights, templates, variables, toggles, policies, environments, Clearances, releases, configuration and Stations, with security and the command line | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Page-to-documentation and wizard-to-documentation links, and plain-word explain links for waits, locks, stopped Flights and Clearances | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Explain-a-failure and AI step help | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Public documentation site with an owner | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Built-in documentation and a try-it API explorer | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| One API contract generating documentation, an API explorer and MCP tools | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Built |
| Command-line client with groups for Flights, releases, Launches, repositories, admin, work, toggles, inventory, fleet, doctor and install, generated from the API contract | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Flight commands: start, list, show, logs, cancel, lanes, resume, re-run, queue, trust, answer and form | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Start a Flight through the API with ref, inputs, libraries and an idempotency key | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline commands in the command-line tool and tools for agents over MCP, with parity between interfaces | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| MCP tools to validate, write and import a pipeline, read the reference, start, wait for and retry a Flight, decide a Clearance and diagnose a failure | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Wait for a Flight to finish, or to wait on a Clearance, for a bounded time with progress notifications | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Parity table mapping every operation to its MCP, command-line, API and infrastructure-as-code equivalents, with a ratchet on gaps | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Command-line exit codes distinguishing success, failure, usage error, refused by the server, not found and interrupt, including a second interrupt | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Scriptable Flight read as JSON with allowed failures marked | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Platform operations commands: doctor checks, migrate, install, users, a version command and a self-check | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Command-line client and MCP server refuse to send a credential over plain HTTP to a non-local server | Improved: credentials are never sent in plain text | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Language server, device-code sign-in bridge and editor plugins | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Pipeline SDKs in common languages that generate the pipeline document | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Software development kits and feature evaluation endpoints for applications | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Configuration objects API for environments, Station pools, bindings, policies, health sources, libraries, models, secret stores and groups, with history, revision counter, restore, export, apply and import records | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Infrastructure-as-code provider exposing every configuration kind as a resource | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Status and release badges as images for a Repository, pipeline or environment, off by default, switched on by a Repository administrator or shown when the repository is public, with the Markdown to paste | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| API route for step outputs | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Server info with version, schema and whether sign-in is on, public | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| List Repositories the caller may see and show one | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Public demo of the platform | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| The platform builds itself with its own pipeline | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
| Published, measured parity checklist against the major hosting, CI, delivery and registry platforms | Kept | [Pipelines: Interfaces](../../architecture/pipelines/index.md#interfaces) | Planned |
