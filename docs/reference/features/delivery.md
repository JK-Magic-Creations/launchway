---
title: "Feature ledger: Delivery"
level: reference
status: next
question: "Which capabilities does the platform specify in delivery, and where is each specified?"
---

# Feature ledger: Delivery

**In short.** 859 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Triggers

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Push trigger with branch and tag patterns, path filters and ignored paths | Every branch is expressible | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Tag trigger on name patterns | Tag creation is judged by the same rules as any other push | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pushes to a hosted repository start triggers straight from its own refs, with no token and never from a request body | Covered by direct delivery of push events to triggers | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Polling of watched outside repositories at an interval, for hosts that cannot call back or missed a delivery | Covered by push events; polling remains only as a fallback for outside hosts | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Outside Git host push and pull request webhooks make the platform look at the repository at once | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook signature checks for common outside hosts, with deduplicated deliveries | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Platform accepts the push webhook shape that outside deployment tools send | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A push starts one Flight per moved ref tip; deletions and the first sighting of refs start nothing | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Each change and each pipeline of a push is claimed exactly once, so several servers never start it twice | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A ref is never moved back by a server with an older view | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Follow-up work of a push survives a restart | Follow-up work is a durable job | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Cap on Flights started by one change | The cap is a visible setting | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Flights for a hosted repository match its exact identity, not a path suffix | Exact repository match | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Per-ref record of what a push did (started, ignored, error or skipped by paths) with the reason in words, including pushes from outside hosts | The reason a push did not start a Flight is always shown in words | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Skip marker in the tip commit subject skips a push Flight but not a pull request Flight | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Push may skip commits by author or path | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Each pipeline picks its own triggers from push, pull request, schedule and named webhook | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pipeline tiers: a feature branch runs affected tests only; a pull request runs everything merged with the target | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request trigger running at the pull request head, for any or selected target branches and paths | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request trigger runs only if the default branch pipeline also declares it | The rule and the reason a pull request did not run are shown | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request lifecycle events as triggers: closed, merged, labeled, reviewed, commented, plus issue events | More pull request events | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Draft pull request Flights read the default cache and write none | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull requests from forks, automation accounts and first-time contributors run the default branch pipeline as restricted Flights | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Restricted Flights get no secrets, deploys, cache saves or registry pushes until a maintainer grants running with secrets, with a notice and a button | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A maintainer approves a fork pull request to run, from the interface and the command line | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request Flights get secrets only if the Project allows them | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Named webhook trigger with its own address, a ref and inputs mapped from the JSON body | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook authentication by bearer token or signed body with a time window, a body size limit and a uniform not-found answer | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook deliveries and idempotency keys are remembered for a set time; a repeat gets the answer of the first Flight | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Manual start from the interface, API, command line and MCP with a ref, inputs, library pins and an idempotency key | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Manual Flights with forms and dispatch inputs | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Dispatch trigger from an API call carrying inputs | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Run pipeline button on the repository frame | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result trigger starts a Flight when another repository's Flight ends (any outcome) or its Launch ends, with a filter and mapped inputs | Declared in the pipeline file in Git, with a CEL filter | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Two-sided consent for result triggers: the upstream repository allows or withdraws downstream ones and chooses whether step outputs are shared | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A withdrawn result trigger stays in place and is refused with the reason | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers apply only to results after they exist, and no secret, log or file crosses; only chosen step outputs are shared | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers refuse cycles at save | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Event cursors so a result trigger fires once per upstream result | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers declared in the pipeline file that start other pipelines in the same repository | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Create, list and delete result triggers on other repositories' Flights or Launches, refused when not allowed or when they would loop | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result trigger rules apply to re-runs, and trigger problems and pull request triggers are checked and shown | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers planned from the software graph build order and created for repositories that allowed them | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Graph of result triggers, and a report per upstream repository of whether it has allowed this one, in build order | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Dependency-order triggers: start a pipeline when an upstream pipeline publishes, with build-storm controls and version-skew handling | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pipeline chaining as parent and child, with a mirror or depend strategy for status | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers page per pipeline showing what starts it, what it starts and recent decisions | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers that do more than start a Flight: promote, call a signed webhook, set a toggle, open a pull request, publish a message | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers on release published, promoted or returned | Release and environment events are trigger kinds | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers on registry push, image push and artifact publication | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Deploy trigger that starts a Launch with inputs on a configured ref | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Merge queue and review-app triggers, with an environment created per pull request | - | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |

### Event sources

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Event log of every received event from every source kind, with source name, commit, a sentence, a signature-verified flag and a scrubbed payload | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event payloads keep no credential-looking values, so replay and inspection never expose secrets | Payloads are masked on the Station and server, and credentials are only references | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Every trigger decision on an event (started, held, waiting, filtered, superseded, skipped, duplicate, refused, error) with a sentence a person can act on | Every decision shows its reason in words | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Exactly one start or one recorded reason per event per trigger, claimed in the Flight-creating transaction | A transient database error never becomes a permanent verdict | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Events page with filters by Project, source, decision and verified flag, the body as kept, the reason and the linked Flight | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Show one event with the decisions made on it, hidden when the caller cannot read its repository | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event retention with a default period, longer for events that started Flights, with older events pruned on a schedule | Retention is a visible setting | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event log bounds unverified events, records filtered pushes and manual starts, and holds the source limit under concurrent creation | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replay a verified event to start the Flight again at the same commit and inputs, by an operator of its repository | Re-decided through current rules, never bypassing verification | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replayed events record that they were replayed and from which earlier event | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replay as re-decide or repeat, with per-trigger retry and back-off | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Dead-letter list of undelivered events with retry of one or all, kept for a set time | Every undelivered event is listed with its reason | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Dry-run tester showing what a sample event would start, judging schema, filter, key, mapping and inputs without recording or starting anything | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source with a signed secret, JSON schema, filter, mapping and dedupe key, created per Project | Covered by CEL: filters, keys and mappings are CEL expressions | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source adapters for cron ticks and windows, signed webhooks, queues, object stores and stream brokers | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Schedule sources tick or open and close a window, with time zone and duration | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Queue and bus sources with at-least-once delivery, acknowledged only after filter, key, mapping and trigger have answered | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Message broker and stream adapters for publish-subscribe, log-based, subject-based, queue-protocol and key-value streams, with consumer groups, persistent sessions, client certificates and pending-list recovery | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Object store sources reading notifications and listings by prefix | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| More source kinds: cluster object changes, registry push, toggle change, dependency advisory, review and comment events, cloud message services, object storage keys | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| More source kinds: monitoring alerts, calendar and chat commands | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Standard cloud event formats accepted as triggers | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Adapters read by a Station, connect outward only, show when they fall behind, and keep their position durably | Source position kept durably, not in memory | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Signed incoming calls verified by timestamp and HMAC, valid for a short window and usable once | One signature scheme and one verification path, with replay refusal | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Restricted mode for untrusted origins, with size and rate limits | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Webhook delivery limits per outside host and per source, with a default and maximum body size | Every limit is a visible setting | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Per-source body size limit, rate per minute, optional JSON schema, on and off switch and last-received time | Every limit is a visible setting | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Debounce and batch windows collect events and inputs and fire once when due | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| All-of and any-of conditions across several sources within a window, ordered by a correlation key | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Duplicate events recognized by a dedupe key remembered for a set time, starting nothing | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event deduplication, cancellation and concurrency control, with webhook-first intake and a worker pool | Creating a trigger is safe to repeat | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event intake fans out with no poll per pipeline, with one event model in the database and no broker | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source health: state, last error, last message and counts received, delivered, duplicate and failed | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event sources page: table with health and counts, a new-source form per kind with secret inputs, filter, dedupe key and debounce | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Rotate a source secret (shown once), turn a source off without deleting it, delete it, and try a body against it | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| List the kinds of event source with their settings, marking required and secret ones | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Create, list, change and delete event sources from every interface, with the secret never returned | Every interface can create them | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source credentials and signing secrets are never shown | Credentials are references resolved on the Station or by the connector | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Delivery contract page for event sources | - | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |

### Schedules

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Schedule with a cron list, time zone, ref and inputs, read from the default branch's pipeline file, alongside the push triggers | - | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Several schedules per pipeline, with a limit that is a visible setting | The limit is a visible setting | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Cron time zones with daylight-saving gaps skipped and folds fired once | - | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Each schedule firing is claimed once across servers, with its outcome (started, error, skipped) and recent history kept | No scan by every server | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A schedule fire waits for a free slot instead of being dropped | Schedules are never dropped and show why one is late | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A missed schedule gets one catch-up Flight on recovery, and says so | A missed fire runs once on recovery and says so | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A late start records why | The delay and its cause are recorded | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A schedule never fires for times before it was first seen | - | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Schedule list per repository showing next fire, last fire, recent firings and webhook triggers | Schedules show next fire, last fire and why one is late | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Schedules and triggers table in repository settings | - | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Optional jitter and coalescing of schedule fires | Covered by on-time firing that queues when no slot is free | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A failed scheduled Flight reaches a person | The person is notified | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |

### Status back to Git hosts

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Commit status per pipeline and per failed step written back to outside Git hosts | Written through a Station that can reach the host | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| One pull request summary comment edited in place by later Flights | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Pull request summary and file-and-line annotations produced by ordinary steps | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Flights reported as checks on hosted pull requests | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Public status interface for outside tools to post results that a branch rule can require | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Pull request checks view: per-pipeline status, tests, coverage, findings, policy verdict and deployments for the head commit | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Status badge for a pipeline or release, public by a switch per Flight | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Outside host webhooks created and managed by the platform, with a sealed secret, verify and rekey state and failure counters | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Flights for Projects attached to repositories on outside connections | - | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |

### Clearances

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Approve or reject a waiting approval step with a comment, recorded in the audit trail | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval step with a message, approver groups or people, a count, a timeout and a link to the deployment it guards | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approver count taken from the rule or from the environment's minimum number of approvals | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| The role held on the environment decides who may approve | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval linked to a deployment becomes a guard after the Launch | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Quorum of distinct approvers, showing who has approved and how many are still needed | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Any allowed person may reject, which ends the wait | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval deadline stored on the waiting step with who decided, when and the comment; nobody deciding in time rejects it | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An input step may take its defaults at the deadline instead of being rejected, and after the deadline only expiry decides | No decision race | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Self-approval rule fixed when the Flight is created | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A solo developer approves their own work by default, with a plain note in the record | Solo developers are not blocked, and teams can require separation | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Separation of duties between author, approver and deployer on every Flight however started, as one setting that applies equally to service accounts and agents | One setting for people, service accounts and agents | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Separation of duties for card-data scope, forcing change records in production | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Service accounts and agents may clear only where a rule allows, judged by the same rules as people | Agents judged by the same rules as people | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval checks and decisions are recorded atomically | Check-then-act done in one operation | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An approval nobody may give is detected, shown with a way out and announced | Stated with a reason and a way out | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A second approval gate on a Flight is announced once | Announced | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval steps with approver-provided inputs and a context screen | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval and gate conditions and approver lists computed from data; an approval is skipped when its condition fails | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A waiting approval survives server restarts and changes | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A Clearance given before a re-run's start is kept with its approvers; one given after is asked again | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An approved restricted Flight may read secrets | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Aborting a Flight rejects its linked approval and rolls back | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card on a Flight with who may clear, quorum, the not-the-starter rule and expiry | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card evidence chips for tests, findings, signed image, bill of materials and earlier Launch | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card actions: a comment, Clear for launch and Hold, with a required reason for Hold | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance banner with who, count, timer, change diff, comment, approve, reject and request changes | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval panel inside a step | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearances page with All, For me and Answers views, evidence per card, and links to the change and the Flight | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearances page and approval cards state exactly why someone cannot clear, with an all-clear state | A refusal always carries its reason | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance settings: who may give a Clearance, with allow-self options | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance widget on Home | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Inbox of Clearances waiting on me, ones I requested and history, with deep-link notifications | Filtered to the person | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| One Clearance record for every sign-off, so approvals are one policy outcome with an inbox that does not load per item | One record, not four places | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| List approval steps waiting for a decision in visible repositories | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve a waiting change from outside chat channels, with the same rules and record as the page | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve from the command line, phone or API, with signed decision events | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Signed approvals with passkeys, checked by deployment Stations | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Phone app with one-tap Clearances | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval through the API, and scheduled automatic approval | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Automatic approval by policy for low-risk change, with Clearance by change risk and a board quorum for high risk | The risk gate refuses when it cannot decide | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval by an outside ticketing or callback system, held as a durable wait | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Deployment protection answered by an outside provider that approves or denies | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Dual control for protected secrets, a two-person rule | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Launch waits for the Clearance of its change record | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Give or refuse a Clearance on a change with an optional comment, by the operator role the policy names; the author may refuse | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Each person's Clearance decision on a change is one decision, at the Clearance or change-board stage, kept as evidence with a comment | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance groups require a number of distinct people from a named group, with change-board quorum for high risk | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Organization change policy: weighted risk rules with CEL conditions, editable thresholds, who may give a Clearance, and a board; every condition checked before saving | CEL conditions in every risk rule | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Built |
| A risk rule that cannot be judged counts as fired | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Standard change templates read from Git, pre-approved by a condition; a template that errors does not match | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |

### Environments

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| One lock per environment and service admits one Launch at a time, held from open until every step is done | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Launches waiting for the lock queue; the queue takes the newest or all, and the newest supersedes older waiters | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment and service locks, freezes and history, with rollback never blocked by a lock or freeze | Rollback is never blocked by a lock or freeze | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Deploy windows hold Launches outside them; an emergency Launch proceeds with a recorded reason | Windows never block a rollback | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Freezes per environment or all, per repository or Organization, edited by administrators only, listed as in force, coming and recently over | One freeze mechanism that never blocks a rollback | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Launches and promotions wait while a freeze lasts and go on at once when it lifts; an administrator may override with a reason | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Change calendar: changes by day with each environment's windows and freezes over a date range, narrowed by environment or Project | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Change calendar and overdue changes from the command line | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment protection with a protected flag, minimum approvals and a Project allow-list, checked when the Flight is created | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Wait timers and per-environment branch rules | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Checks that live on the environment, so pipeline authors cannot remove them | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment protection and bindings decided from stored rows within each Organization | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| A Launch is refused when its target does not belong to its environment; rollout commands, inspection and sessions respect the environment | The environment is carried and checked on every job | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment as one thin object with a tier recognized from common names and a change setting of none, record or required | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environments and health sources defined once, not in two places | One definition | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environments page: every service per environment with version, since when, by which Flight, drift callout, verification list, history, protection tooltip, lock holder and rollback | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment state per service: what is deployed, since when, what Stations last observed, and drift between declared and observed state with detail | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment matrix with promote arrows and gates | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment timeline showing Launches and toggle changes together, with revert, and a watch window; a toggle change is not an automatic gate | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment comparison where each difference links to its cause, and making one like the other opens a pull request | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment parity across clusters and promotion flows | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Preview environments per branch or pull request, with an address shown on the pull request and removed when it closes | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |

### Launches

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Deploy step naming an environment (by name or input), service, version and address, with the version defaulting to the short commit | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy steps do not run in draft, pull request or local Flights | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Image pinned by digest at deploy | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy, rollout and rollback timeouts | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Behavior on cancel: leave the Launch or abort it | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy queue with a pickup wait that ends with a named cause when no Station takes the Launch | The wait is a visible setting and ends with a named cause | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Production reached only through the platform's own pipeline, with a server-side production gate | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deploy step names a target, and only Stations serving that target take it | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station pools with targets and required identity, and a target observer reading rollout state through the Kubernetes API | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy targets by in-cluster account or named cluster context, never the current context, with application rules and GitOps repository rules per Project | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch record: environment, service, version and previous version, commit and Git facts, address where it can be seen, observed phase, verdict and failure causes | Image digest recorded | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch verdicts of deployed, failed, rolled back, rollback failed and abandoned | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch timeline of phase changes, with a watch specification for what to watch after the Flight is over | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Detailed Launch phases from unobserved through syncing, progressing, degraded, rollout states, healthy, comparison error, crash looping and leftovers, observed by a deployment Station | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch phase written only by the Flight command | Single writer | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Health judged on what the Launch changed, so a degraded state that existed before it does not fail the Launch | Baseline health recorded before the Launch | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Health judged on the whole application or on selected resources | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment address recorded per Launch | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| List Launches newest first by environment, Project or service, and list environments with what runs in each | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch line on Flight rows with one dot per place from commit to verified, each with state and a one-line reason | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launches overview: what is running where, a needs-a-look list with why, an environments sheet and the emergency-rollback review sheet | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launches page and matrix by Project, with a what-is-where view | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launches model: Project to Application to Environment to instance, with states In step, Launching, Drifting, Failing, Not reported, Not launched and Not allowed | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Applications list and application page with health, sync, drift, rollout steps, history, tabs and terminal and port-forward dialogs | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Application as a stored record with instances and a Project applications tab, with a what-runs-where widget | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Cluster object with health, nodes and quotas, and Kubernetes management views with a perspective switcher | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Per-resource action lists computed by the server for a deployed application | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch page with Overview, Objects, Logs, Traffic and tests, and History tabs | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch overview: rollout steps, what is wrong card, what happens next, traffic split bar and controls to pause, resume, restart and scale | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Emergency abort of a rollout with typed confirmation | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Rollout control buttons from the page: pause, resume, promote, promote fully with a comment, abort with confirmation | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment summary inside a Flight: each Launch with phase, version, observed application, rollout detail, timeline, commands, rollback controls and a table of health calls | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Object tree of what a Launch made, keyboard-navigable, with health, role, replicas, events, what changed, rollout steps and leftovers, with secret data masked | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Live manifest of one object on demand as redacted YAML, refused for objects not in the delivery's tree | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch logs: source select, stable beside canary, follow, earlier container, wrap, time range, search and download | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Read the end of logs of a pod, ReplicaSet, role or Job merged by time with each line tagged, and follow them live | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Log streams are limited per person and per environment | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Merge the events of a delivery's pods by time, warnings only, gated by environment role or an access grant | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Why a pod was killed, could not be scheduled or could not pull its image, shown from merged pod events | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Traffic and tests tab: where requests go, analysis runs, pre-traffic checks, verification and test pods | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A live delivery as its Station sees it: rollout strategy, steps, desired and actual canary weight, pre-traffic address and each ReplicaSet | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch history tab: commands given to the rollout and what the deployment Station saw | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Abort a rollout, promote a paused rollout one step or fully, and retry an aborted rollout | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A rollout command records who gave it, from where, and what it expects, and is applied only if the rollout still matches | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A command result is applied, already applied, not applied, failed or released | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A Station takes a command for a limited time, with counted tries and a retry cap | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Withdraw a Launch command that no deployment Station has taken, and show which commands the caller may give and why not the others | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Rollout step in a pipeline: promote, promote fully, abort or retry, until healthy or paused, with pause behavior of wait, promote or fail | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station protocol separate from builds: watch, observe, commands, configuration jobs, verify, write-back, inspect and access input | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station leases apply and revert work on its targets, and a step between actions holds no lease | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy, rollout and rollback are short idempotent action jobs | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| One deployment Station at a time observes each target, by a soft lease that another takes over when it lapses | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station long-polls for the Launches to watch and reports what the cluster shows | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station waits for people's Launch commands and reports how each went | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy mode of a Station applies and reverts GitOps repositories, runs rollout commands, delivers configuration, inspects and verifies, and never runs scripts | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Observation reduced to a typed snapshot of GitOps controller and rollout state, without manifests or secrets, with the server deciding done, failed and phase | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station asks the server to open or read a write-back pull request, with a credential for that deployment only | The credential is resolved on the Station from a reference | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps write-back commits the new version to a hosted or outside configuration repository, directly or by pull request | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back changes an image tag, a digest or a path in a YAML file | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back makes one commit with a deployment trailer, reverts with a revert trailer, and never force-pushes | The identity is a pipeline token judged like people | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back is safe to repeat across machines and uses a work branch | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back edits YAML-aware, preserving bytes and re-parsing to check, with the same path rules on revert | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back pushes retry transport faults with pauses up to a limit and find their own commit by trailer | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Server refusals of a write-back push fail at once | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back limited by writer rules to a Project, branch and file patterns | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back pushes to its own branch or a deploy branch and opens a pull request, merging automatically unless a person must | Judged by the same rules as people, with signed commits | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy-credential push window and a longer status window | Visible settings | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A revert uses the same rules as the deploy it reverts, and the revert commit is recorded | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Sync controls: request mode (automatic, always, never), resource list, prune, windows wait or fail, refresh, and leftovers report or warn | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Sync through the cluster API without a token or command-line tool, handling sync windows, hard refresh, chart pairing, rights checks and leftover sweeps | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Waiting for a sync window holds no lock | The lock is released while waiting | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Wait for a running controller operation before syncing, and respect app-of-apps pin ordering | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Mixed-render detection with a corrective sync | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps controls inside the platform: sync now or selected, preview, refresh, hard refresh, stop sync and pause automation | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Desired-versus-live diff and sync history for GitOps applications, across multiple clusters | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Application sets, app-of-apps and custom health checks for GitOps controllers | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps rollout tools as first class, without requiring them | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Built-in apply of chart-based and plain Kubernetes manifests at deploy time, with prune and drift, without a GitOps tool | Built-in apply is an option | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Kubernetes manifests validated against their schemas before deploy | Schema check on every object kind | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Chart-based, plain Kubernetes, host and machine-image deploy backends | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment strategies: all at once, rolling, canary, blue-green and drift | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Built-in progressive delivery: replica-weighted, gateway-based and blue-green, with header and mirror routing, analysis and experiments | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Service mesh support and traffic by client type to different pods | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Phase-by-phase rollout templates and zero-downtime strategies with an assistant | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery as library steps over a small mechanism, including a GitOps sync step | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Configuration delivery as an owned configuration object with a restart hash and a drift report | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Application configuration delivery job to a target, and drift look reports | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Workload inspect, exec, forward and debug, gated by Station configuration | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Show what the caller may do with a delivery's pods: view, forward, shell and debug | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Pod access shows whether the target is production, whether a reason is needed and whether sessions are recorded | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Pause, resume, restart or scale a delivery's workload within a bound, with a required reason; applied, already applied, or refused with why | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Describe a pod in words with status, containers, events and its manifest with secrets hidden, gated by role or access grant | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Workload inspector: objects, manifests, logs, events and per-resource actions | Logs redacted, and a Station cannot write another Station's inspect session | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station answers requests to look into a delivery, or says why not | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station streams followed log lines until the viewer leaves | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| An inspect request is pending, taken, done, failed or canceled, and old requests are purged | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Inspect request and response bodies stored as objects | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Inspection never shows secret values, only names and keys, and debug sessions use pinned debug images within a concurrency cap | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Open an interactive exec, debug or port-forward session in a pod with a reason and an optional read-only mode | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Send typed input and terminal resizes to a live session, dropped for a read-only session and accepted only from the person who opened it | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Stream a session's output live with notices, exit code and an added debug container | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station long-polls for what people type in a session it holds, and reports frames and whether to stop | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Record shell and debug sessions as downloadable terminal recordings kept for a set time, readable by administrators with the read audited | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Open a pod's port in the browser through a one-use short-lived link tied to the opener's sign-in | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Port forwarding sets a session cookie and offers a forward origin option | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Access grants for sessions: who, which environments, which permissions and whether a reason is needed, with the limits shown to administrators | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Ask for session access through a Clearance, with break-glass and replay | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| List recent pod sessions for the caller, or everyone's for an administrator, and end one's own | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Host fleet delivery over SSH in rolling batches, with a reachability probe first, drain from a load balancer and return to service | The server schedules fleets inside a Flight, not only a command on a Station | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Per-host health check, with return to base and quarantine for touched hosts on a failed check | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet inventory: hosts of an environment with address, pinned SSH host key, deploy user, group (stable or new) and load balancer member | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet host inventory derived from configuration-management inputs | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Load balancer drain through its runtime API | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Weighted bring-up of a new host group, with verification between steps and automatic weight rollback | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Image-based host delivery: stage an image, drain, reboot, check, and roll back with a reboot and a machine identity check | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet providers include static SSH hosts and a local hypervisor, with every remote action audited | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Cloud provider targets for virtual machines and bare metal | Delivered through extensions with the same Launch model | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| One Launch model for every kind of target, including serverless, hosts and virtual machines launched from a Flight | Every target kind uses the same Launch model | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery of operating system images: build, boot-test in a throwaway virtual machine, promote by digest | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Adopt an existing machine by read-only scan, generate playbooks and prove no change | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Network functions such as firewall, DNS server and VPN as delivery targets | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| DNS records managed as part of a deployment | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database delivery step with a declared database, phases, rehearsal, a schema floor and dry run | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| An in-cluster job step and a health check that judges the database part | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database phases: back up, rehearse on a sealed restored copy, schema change, old application, record; expand and contract | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper verbs for current, pending, verify, preview and apply, with a role check and an advisory lock | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Common migration engines with lint, schema fingerprint, drift probe, a dry-run panel in the pull request, preview databases and masked copies | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper hardening: environment allow-list, URL secret scrubbing, retry only when transactional, refusing superuser roles | Bypass through connection options closed | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper protected from being swapped inside the cluster | Protected | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery plans, shifters, proofs and a watch period | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Tenant dimension: one release to many customer copies of an environment | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Promotion of a product across environments, moving a bundle of artifacts together with verification before it becomes available | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Hosts and machine images areas | Shipped as real pages | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Traffic map with error rates in one pane and protection signals, with protection, reliability and toggles areas | Shipped as real pages | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |

### Verification and rollback

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Verify step with delay, duration, interval, sensitivity, baseline count, and actions on fail and on inconclusive | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verify parameters include deployment facts and query placeholders | Covered by CEL values in queries, with no per-language escaping | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Metric checks with source, query, stable-version query, direction, bounds, stop-on-first-failure, minimum points and step | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Metric statistics with immediate-fail, fixed limits and baseline comparison, with sensitivity and consecutive failing intervals | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification compares with the stable version and requires a minimum number of intervals | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log checks with source, query, error mode and line cap | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log clustering by template that flags unknown templates and unexpected frequency and groups error clusters | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log samples are redacted on the Station before they reach any model | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A log line containing the word error does not make a healthy Launch inconclusive; log level is weighed | Structured signals and log level are weighed | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Baselines taken from earlier passed verifications, recorded per environment and service | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification works with statistics and log clustering alone, without AI | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A model may only make a verification verdict worse, never better; the analysis gate is optional and off by default | Statistics decide, and a model can only add caution | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Optional model explanation of a verification result | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Inconclusive verification pauses for a person and is never a silent pass | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification shows what it watches, its outcome (running, passed, failed, inconclusive) and why, with each interval's readings, queries read, log clusters and explanation | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Mark a running or paused verification passed or failed with a recorded reason, with a check on whether the caller may and why not | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health sources: metrics stores, log stores, column stores, search stores, SQL stores, HTTP endpoints and checks run from the Station | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health sources read only through a statement catalog with read-only enforcement and limits | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| List the health sources a caller's repositories may use, never showing where they are or how they are reached | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification requests connect only to the checked host and name | Host and name checked together | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Built-in health proof by the deployment Station: HTTP or TCP, status, body, JSON path, headers, latency and success rate | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health proof semantics: a local cause fails the Flight by default, an unreachable source does not, and a proof fails with a plain sentence | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification job leased by the deployment Station, which reports each interval's readings while the server judges and says whether to go on | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verify outputs of verdict and summary | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Failed verification fails, aborts, rolls back or opens a draft incident, as the step says | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A canary gated by verification promotes on a verified pass, pauses on inconclusive for a person, and aborts and rolls back on failure | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification by statistics on health sources, pre-traffic tests and a watch period with automatic return | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Watch after deploy, return to stable, toggle revert and preflight, on by default and tunable | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Extension point for a stable-state rollback | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Significance tests, error budgets, a readiness scan and service-level objectives in verification | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Performance testing as a delivery step, and load tests with baselines in verification | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Chaos steps and temporary capacity for tests in environments | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback step reverts a Launch when a Launch was made and a guarding step did not succeed, with an abort-first option | Never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback step trigger matrix over rejection, approval timeout, earlier failure and abort | Does not run on a rejected approval of an earlier stage | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback is a Flight of its own that restores an earlier Launch, recording what, who, why and which Launches it undoes | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| One-tap rollback from the Launch | Also automatic when a verification fails and the pipeline says so | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Show what a service can be rolled back to in an environment: what runs now, the lock holder and the choices | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Roll a service back to a chosen Launch or version, by default the previous successful one, with a required reason and optional queueing | Rollback is never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Return an environment to base through the existing rollback, with a reason and optional queueing | Rollback is never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback with a schema floor rule and a guard naming the release it expects | A rollback that cannot run is known before deploy, and is never blocked | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback across a merge commit | Merge commits are handled and rollback is never blocked | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Emergency rollback on a protected environment needs a later acknowledgement by a reviewer with a comment | The rollback itself is never blocked; only the after-the-fact review is required | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Acknowledge an emergency rollback with a required comment, refused for the person who asked unless self-review is allowed | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Acknowledgement is refused for people the environment leaves out | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| List emergency rollbacks of protected environments that no approver has acknowledged, with whether the caller may acknowledge and why not | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Break-glass rollback needs a reason and review; an unprotected environment needs no review | Never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback after success is a Flight of its own that cannot be resumed or re-run | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback is offered only with a Station, write access and a cause, and is refused for an environment the component may not use | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Facts about rollbacks, reverts and what is in effect, feeding delivery measures | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification rules, risk-rule conditions, routing matches and access rules written in CEL | Covered by CEL; one language for every rule | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Observations, verifications and baselines recorded per Launch | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |

### Releases and change

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Release list with filters and chips, by state (draft, candidate, published, withdrawn), drafts shown only to operators, across every visible repository | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Create a draft release from a branch, tag or commit, with title, notes or generated notes, an adopted tag and a Flight's outputs | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cut a release from the repository page, with an option to publish at once | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Move a draft release to candidate, and publish it by making an annotated tag or adopting the tag at its commit | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Withdraw a candidate or published release with a required reason | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Releases are immutable once published and edits are refused, with release version rules enforced | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Delete a draft release with its files, and edit title and notes of a draft or candidate | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release page: at a glance, editable and regenerated notes, changelog, artifacts and images, install on a phone by code, promotions, Clearances and compare | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Look up one release by version, tag, identifier or latest, showing notes, assets, promotions, Clearances and what the caller may do | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compare two releases: changes, files, deployment configuration changed and image digests of each | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release record of branch, commit, tag object, pre-release flag, previous version, image digests and notes, generated or written | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release records who made it candidate, who published it and who withdrew it and why | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A release template expands with the digests of its build | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release settings per repository: version scheme, tag prefix, changelog file and public downloads | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Version scheme of semantic, calendar, natural or creation order is fixed once a release is a candidate, with no lower version unless allowed | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Propose the next version from changes since the last release, with the reason for each change and an optional pre-release label | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Next version follows conventional commit prefixes and pull request labels: breaking is major, feature is minor, fix is patch | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Pre-release counter | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Generate release notes from merged pull requests and commits grouped as breaking changes, security, features, fixes and dependencies | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Preview generated release notes without saving, and regenerate notes of a draft or candidate | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Propose release notes at the top of the changelog file as a pull request on a new branch, never pushing to the release branch | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Attach a Flight's artifacts and images to a release as assets copied with checksums verified, and remove an asset from a draft or candidate | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release assets with checksum, provenance and source Flight, kept in their own stored copy apart from expiring artifacts | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Upload a release asset with an optional required checksum; an asset is never replaced and a second file of the same name is refused | The size limit is a visible setting | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Add a small file to a draft release through MCP, with larger files uploaded through the API or command line | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Download a release asset with its checksum in a header and range support, so a broken download resumes | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release asset download page, with download counts per asset and last download time | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Public release page and file downloads without sign-in, only when the installation, the repository and the release all allow it | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Allow or forbid public release downloads installation-wide | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Publish a release page with notes and files to an outside Git host after the tag mirrors | Publishing is a background job with visible status, attempts and next try | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Retry or request publishing of a release to an outside host after a failure or after the setting was turned on | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release checklist per environment: required checks, notes, no blocking findings, soak time, number and roles of Clearances, change window and previous environment | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Judge a release for an environment now, each checklist line passing, failing, waiting or skipped, and whether an administrator may override | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Administrator override with reason for a window or freeze, never for an image digest mismatch | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Give a release Clearance for an environment, refused to the person who published the release; Clearances are unique per release, environment and person | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promote a release to an environment by starting the pipeline at the release tag with release, version, environment, commit and image digest inputs | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promotion record: which release went to which environment, with the Flight, exact commit and image digests | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promotion record keeps its planned time, any gate override and who made it | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promote checklist dialog and Return | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release gates, checklists, freezes and windows | One freeze mechanism, not two | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release matrix: for each repository and environment the running version, since when, who started it, health and any Launch in progress | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release matrix shows what the caller may promote, with promote latest and roll back | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release calendar with entries and hold or freeze windows, planned promotions as reminders, and in-progress and done promotions | Rollback is never blocked by a freeze | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release formation: releases from several repositories ordered explicitly or from the software graph and promoted in order | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A formation stops unless every member passes its checklist and refuses unpublished releases | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Formation members stand as waiting, started, launched, failed or not started, and the next member starts when the one before has launched | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release as a plan with members; build and release in dependency order; sync waves; formation rollback; cross-service releases | A read never advances a formation; override escalation is refused | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release sign-offs recorded as Clearances | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Work item delivery view showing a merged change against environments | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Branch-strategy templates and release tracks | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change management pages for freezes, approval rules and tickets | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Patching loop through change management and an advisory campaign across all affected | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Patch promotion by digest | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updater discovers dependencies, reads version sources and a vulnerability index, plans under policy and proposes pull requests | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Found-not-updated lists and a settings preview for the dependency updater | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for module files of compiled languages | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for web package manifests, also updating the lock files of other package managers | All common lock file formats are updated | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for requirement files of scripting languages | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for container image references and image lines, with digest pins | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for pipeline step versions pinned by tag or commit | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| More dependency ecosystems for build tools, packages, chart packages and infrastructure providers | More ecosystems, shown only when supported | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Vulnerability-driven security updates applied at once, not bound to the schedule | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update schedule of daily, weekly or monthly, in a time zone, with cooldown days for non-security updates | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Grouping updates into one pull request | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Limits on open update pull requests per pass and per ecosystem | Every limit is a visible setting | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Ignore ranges and constraints such as staying on a major version | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Opt-in auto-merge by kind or group when checks pass | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update policy layered from installation to a repository file with locks, ignored items recorded, and commit and branch prefixes, labels, reviewers and assignees | Every limit is a visible setting | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update proposals regenerate the lock file in a restricted Flight with no secrets and only allowed registries | Lock regeneration is a restricted Flight with an allow-listed registry | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| The server takes back only the expected files from a lock regeneration | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Read-only preview of what the updater would propose, shared by the dependency view, settings, command line and scheduled run | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Version sources include module proxies, package registries, container tags and host tags, with several version orderings | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Circuit breaker for failing update sources | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggle creation with type (boolean, string, number, JSON), kind, default, safe value, owner, expiry, client visibility and tags; it starts off | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle kinds: release, kill, experiment, operational and permission | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle rules with clauses, segments, semantic version and number comparisons, and set-membership, prefix, suffix, contains and exists operators | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Percentage rollout by a salted hash bucket, with fine weights and monotonic growth | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle segments with included, excluded and rule clauses, reusable at each level, listed, replaced and removed, refused while a rule names one | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle safeguards per environment: reason, approval, approval count, watch minutes and lock, on by default and defaulting to approval in protected environments | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle definition validation | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle detail with a per-environment editor: prerequisites, ordered rules, percentage rollouts, segments, scheduled change, history with revert and usage | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A toggle definition may change but never its key or type | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Set what a toggle does in an environment: on, off value, prerequisites, rules and fallthrough, with a reason and an optional scheduled time | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggles page: list with state per environment, stale callout, owner, expected removal date, changes waiting and inherited toggles, and a new-toggle dialog | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Stale-toggle nudge when an expiry passes or a state has settled for long | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Kill-switch toggles are never held for approval, and a toggle revert is never held | A toggle revert is never held for approval | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle changes waiting for approval with approve, reject and withdraw, a revert saying how many later changes it also undid | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle history: every change newest first with who, when, why, how, before and after, approvals, status, route and what it reverted | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Revert every toggle change made in an environment since a time, with a dry run | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Scheduled toggle changes, listed and canceled before they run, with results recorded | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A scheduled toggle change claimed by a server that dies is recovered | Recovered automatically | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Try an evaluation context against a toggle in every environment without counting or storing anything | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Delete a toggle with a required reason, kept in history so it can be reverted; a toggle referenced in code cannot be deleted | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Lock a toggle shared from a level above its repositories, by an administrator of that level, and unlock it | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle usage: evaluation counts per environment, value, day and reason, with last evaluation time and never who | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A counter per Organization is raised by every toggle change so servers refresh their snapshots | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle file: export toggles and segments as YAML and show how a file differs from live state without changing anything | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Apply a toggle file to make live state match, each change passing safeguards and approval, never removing what the file omits | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Watch breach marks a toggle change | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle SDKs for two languages: server-side local evaluation with server keys and browser remote evaluation with client keys, with shared conformance vectors | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle SDK keys of server or client kind with origins, shown once, listed without secrets, revoked and rotated with an overlap period | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Client keys see only client-visible toggles, never rules, and only from the websites the key names | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve a server key the environment's ruleset with an entity tag and conditional fetch | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| One refusal never says whether a toggle key is unknown, revoked or expired | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Stream ruleset changes to server SDKs as server-sent events with resume from the last event id and keep-alive pings | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Accept aggregated evaluation counts from SDKs with no context | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve flags in the definition format of an open feature-flag standard for file and HTTP sync sources, per zone with an entity tag | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compiled toggle definitions for a flag daemon | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve the open remote flag evaluation protocol: configuration, bulk evaluation with conditional fetch, and single-flag evaluation with defined errors | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Signed rule snapshots and relay mode for toggles | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle code references, hygiene and experiments, and import from outside flag services | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggles with a pipeline switch step, ramps, auto-revert and a clean-up pull request | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration: settings with type, static or live mode, rules and a safe value, layered per environment and zone | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Each configuration value is shown with the rule that decided it | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compare application configuration between two environments and explain why a setting has its value: winning layer, shadowed layers and the rule in one sentence | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration delivery state: where static settings are delivered, whether each is behind, and drift | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A Station's observed hash is compared with the delivered hash, and each environment chooses how it receives settings: runtime, Kubernetes, host or serverless | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A deployment Station asks for configuration to deliver to a target or, with none waiting, to look for drift in a cluster | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration history: who, why, how, before and after, retreat and the change record | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Import application configuration from environment-file or config-map text as a plan or applied, never importing secret-looking names as values | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration keys of server or client kind, with origin refusal for server keys and stored as hashes only | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Configuration keys carry expiry and last use, and are revoked and rotated with an overlap period | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Render static settings as a file in environment, properties, JSON or YAML form with a hash for a step template | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Retreat an application configuration value to its safe or previous value, never held for approval and always recorded | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Remove a setting with a reason, refused while a protected environment has a value; a secret setting holds a reference, never the secret | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Set or unset a setting value per environment and zone, checked against rules, waiting for approval in a protected environment | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Approve, reject, revert or withdraw a waiting application configuration change, where the approver is not the requester and holds the operator role | A solo developer approves own work by default, and the reason is shown when refused | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change record with a type (standard, normal, emergency), summary, why, commit authors and back-out plan | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change record holds the number of Clearances needed and the standard-change template matched, one per Launch | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change moves through draft, assess, awaiting Clearance, awaiting change board, scheduled, implementing, watching, then closes as succeeded, failed, rolled back, canceled or recorded | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change closes with a result and detail: succeeded, failed, rolled back, rejected, canceled, abandoned or caused an incident | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change gets a computed risk level, score and reasons, and a service criticality tier | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Plan destroys count toward change risk, and scans that could not run raise it | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A record-only change is a receipt of what happened, and a linked change keeps an outside change number | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Each change keeps its timeline and its evidence | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List change records newest first with Project, repository, environment, version, type, state, risk and result, and show one with evidence, risk reasons and timeline | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Withdraw a waiting change with a reason, ending its Launch, and withdrawing or refusing a Clearance ends its Launch | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A cleared change still waits for its window or freeze, while low-risk and standard changes do not wait | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Conflicting changes are flagged | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Declare an emergency change that skips waits for Clearance, window or freeze, by administrators only, with a required reason | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| An emergency change gets a follow-up review by someone who did not make it | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List emergency changes nobody reviewed within the policy's period | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incidents opened by a failed verification or a fault after a Launch, or declared by a person | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| An incident stays a draft until a person confirms it or a second signal agrees | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List incidents newest first, filtered by Project, repository, state, draft, open and dates, visible by repository access | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Declare an incident with severity and environment, look for its likely cause at once, and confirm a draft incident | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incident record: severity, source, state (open, mitigated, resolved), times opened, mitigated and resolved, and an outside incident number and provider | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Suggested causal changes for an incident, each with a score, reason and strength, which a person can confirm or reject | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cause suggestion scores changes launched before the incident within a window, closer scoring higher; auto-confirm is opt-in and only for a strong link | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Show an incident with timeline, suggested and linked causal changes, time to restore, and what one tap of rolling back would do | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Link a Launch as the likely cause of an incident, mitigate, resolve with a note, and roll back to the Launch before the cause | Rollback is never blocked by policy, lock or freeze | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Time to restore as mean and median, or no figure when there is no data | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change records and incidents kept in one store with freezes | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cause analysis for failed Launches, with matrix and measures from Launches | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |

### Infrastructure as code

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Readers for infrastructure plan, state and configuration-management output | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State backend over the standard HTTP protocol, returning current state or none, with credentials from a Flight's state credential | State is encrypted at rest and never returned in plain text | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State versions kept per workspace, sealed with the encryption keys and never stored as plain text | Sealed at rest, and the kept-version limit is a visible setting | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Each state version records actor, Flight, source, restored-from version, resource count, size and checksum | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| A state workspace has a lineage, serial and environment | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State locking: a lock records who holds it, the Flight and lock information, and an expired lock is taken over | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Fencing so a stale writer cannot overwrite state | State writes are fenced | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State writes refuse an older serial, another lineage, the same serial with other content and writes under another's lock | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State credential issued to a Station through a signed request, valid for one workspace and one Flight | Issued as a reference resolved on the Station, never a value sent from the server | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State credentials are read-only for pull request and draft Flights and follow the same secret restrictions as other credentials | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State download never reveals secret values | Sensitive values are withheld | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| List state workspaces with serial, version, lock and whether state is sealed at rest | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Show the resources and output names of a state version, sensitive ones marked and never their values | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| List kept state versions with serial, size, resource count, source, who, which Flight and when | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Roll state back to an earlier version as a new higher serial, changing only stored state and refused while locked | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Lock a workspace by hand with a reason for a maintenance window | Force-unlock is fenced | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Force-unlock needs a reason and is refused while the holding Flight is still going | Force-unlock is fenced | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Pull the raw state document with a required, audited reason | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Push a state document as the next version for an import or repair, refused for another lineage unless adopted | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Delete a state workspace and its versions, refused while locked | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State diff, drift and outputs as variables | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Private module and provider registry | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Provider for managing the platform itself as infrastructure code | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan, then Clearance bound to the plan, then apply of the reviewed plan, with state locking and drift | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan summary shows add, change, destroy and replace with attribute differences and sensitive values hidden | The risk gate fails closed | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan risk summary lists destroys first, shows no cost estimate and feeds change risk | The risk gate fails closed | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management report page: hosts-by-plays matrix with changed and drift views and the failed task first | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Report page shows recap, failed and unreachable tasks, per-host changes and hosts to run again | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management and plan reports parsed, redacted and kept one per step attempt and kind, with check-mode flag, recap, environment and commit | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Tasks marked no-log are never stored | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Drift from check mode shown per host and as a summary | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Re-run only the hosts that failed or were unreachable as a new Flight of the same repository and branch | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration page per environment: last apply, last check-mode Flight (drift), last plan and the state workspaces, with a state card | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan-without-state warning and filters on the configuration report page | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management playbook steps run in check mode with reports | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Control center for configuration management with inventories, job templates, surveys and role-based access | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Operating system images, first boot and build-time configuration | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration objects exported and imported with a plan first, each marked as managed by a file | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Per-repository standards file and Git-owned object sets with a propose-this-change action | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Workload description file with import from a common workload spec and declarative onboarding | - | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |

### Test reports

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Test debrief page per Flight: headline, result bar, change against the default branch's last good Flight and failures with expected-versus-actual diff | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief failures show stack, captured output and attachments | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief shows flaky, quarantined and slowest tests, suites, combinations and coverage of changed files with trend, with notes on what was left out | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief report model as versioned JSON for each Flight | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief branding with the installation name and logo | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| List of tests slower than on the base | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Since-a-Flight view of new, fixed and still-failing tests, comparing with the previous Flight of the same ref | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Pass-rate trend over Flights as a chart | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Failure annotations placed at file and line | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Assertion diffs find expected and actual values in messages, with a line diff and inline highlights | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief handles very large numbers of test cases | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Offline HTML export in one file, with no script, working in light and dark and never by color alone | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| PDF export with cover, contents and charts, typeset in-process | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Merged common test report export, annotated with flaky and quarantine status | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| One replaceable pull request comment block with a Markdown summary and line annotations, edited in place by later Flights | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test results explorer with since-Flight compare, filters, ordering, grouping and a per-case view with tries, steps, request and response, and properties | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test attachments full-size viewer, HTTP exchange view, steps and tries, with branch history | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Play and seek test attachments (screenshots, video, trace) through range requests, served as downloads and never as pages | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Tests tab with failed tests first, grouped by suite, with a flaky flag and history | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Tests tab with duration regressions and links from a failure to its log excerpt | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a Flight's test totals by step, its results failures first then slowest, and one result in full with trace and captured output | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Project tests page: results and time charts, failing-most, flaky and slowest lists, coverage over Flights, and single-test history with an every-branch option | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flaky list with score, affected branches, first seen and a suggested quarantine entry to copy, with flaky badges | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-test progress for long test steps | Progress is shown | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| An empty test report is reported as did not run, and an empty test tab names the cause | The cause is named and not read as ran | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test summary per step attempt: total, passed, failed, errored, skipped, flaky, duration and whether anything was truncated or pruned | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Each test result records suite, name, file, variant, tags, status, duration, message, output, retries, steps, attachments and properties, with a stable identity | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Earlier tries of a test kept and capped | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Step-level detail with depth and keywords inside a test case | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| HTTP exchanges per test case with credentials hidden | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test attachments of screenshots, videos and traces bound to cases, embedded when small, with the attachments directory kept as an artifact | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test results pruned by age and by a per-repository cap, whether or not the Flight is kept | Both limits are visible settings | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-test statistics outlive result pruning: first and last Flight, Flight count, failures, average and maximum duration, feeding shard balancing and flaky detection | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A step publishes tests, HTML report folders, coverage, findings and bills of materials through report keys | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Report keys select files by pattern, list or paths and are parsed when the step ends, even after failure or cancel | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| HTML reports published sandboxed as artifacts | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test result files found when no paths are declared; a missing report is not scored as failed | Common outputs are found automatically | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format detection from content, not file name | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Time, memory and depth bounds on hostile report input, with a cut report saying so | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test reports read with no XML entities and with credentials in URLs, headers and properties hidden | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: common XML results including reruns and flaky failures | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: compiled-language test JSON with packages, nested tests and build failures as errors | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: behavior-driven test JSON with steps and tags | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: API test JSON with HTTP exchanges | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: browser end-to-end JSON with projects as variants, retries and attachments | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: script test runner report JSON | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: common test report JSON | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test formats: two XML result formats of managed-language test tools and an assembly result format | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: Test Anything Protocol with skip and todo | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: keyword-driven XML output with keywords as steps | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage tab: totals with change and threshold, failed-under callout, by step, by package and a files table | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-file coverage with line ranges, with search, sort by path, lines or missed, and paging | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a Flight's coverage by step with the previous Flight of its ref and the default branch to compare | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a repository's coverage over its last Flights of a ref, with a coverage trend per Project | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage formats from common tools: two XML formats, a third XML format, line-trace files, a compiled-language profile and a JSON summary | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage merge of several files and formats into one report, with totals recomputed from line data and never trusted from the file | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage of a change computed from patch lines against covered lines | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage floors that fail a step under a lines, branches or functions threshold, overall or per kind | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage retention and pruning, capped per repository | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage files with hostile input are refused | Hostile coverage input refused | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flake detection: a test that passed and failed on the same commit or passed on retry is flaky, else results alternating at least twice | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flake score is the share of commits showing the flake, and consecutive failing commits are a break, not a flake | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantine file read at the tested commit, listing test patterns with a required owner, a required expiry and a reason | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| An expired quarantine entry excuses nothing | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantine limited to a year and scoped to the branch or pull request that carries it, checked against the base | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantined failures are counted and shown but do not fail the Flight | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A quarantined test excuses only its known failure | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Shard splitting by recorded timings with a longest-first balance and stable ties | One split key and no recipe needed | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A test with no history gets the average duration, and the command line offers the split and timings | One split key and no recipe needed | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Split tests into balanced shards for a chosen count, and list each test's typical duration slowest first | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test impact selection that removes tests only when the mapping is fresh and complete | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Re-run only the failed tests | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Weekly flaky-test digest per repository | The digest is sent as a scheduled notification and never dropped | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-report sealed test documents with history | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |

### Security scans and findings

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Flight security tab: finding counts new, existing and fixed against the previous Flight, severity chips, search and filters | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security tab per-finding rows with a rule link, and a bill of materials download | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Project security page: findings per Flight by severity, open findings with filters, and a trend | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security tile showing the newest scanned Flight per pipeline, its age, and new versus backlog findings | Shows the age of the scan | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Accept a risk or mark a finding a false positive with a reason and an expiry at most a year away, and reopen it | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Finding decisions record who decided, the reason, the expiry and who reopened it | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Accept every open finding under a path pattern in one decision, for example test vectors that are not secrets | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings read from one standard static-analysis results format, with other formats adapted to it and a simple native format for connecting any tool | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings held in one model whatever the tool: kind, severity, check, rule, file, lines, package, version, fixed version and advisories | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A finding records a suggested fix, whether vulnerable code is reachable or exploited, and a stable fingerprint | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Rule metadata kept with the findings that refer to it | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings summary per step attempt counting critical, high, medium, low, unknown and suppressed findings and the tools that ran | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Five severities by ordered rule: numeric score bands, then tool severity word or tag, then level | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Secret findings are never rated below high, their snippets are never read, messages are replaced and key-shaped strings are masked | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Linter findings mapped to the right severity, never rated high | Lint is not high severity | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Finding fingerprints stable across Flights so new, existing and fixed can be told apart, with duplicates numbered and placeholders ignored | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings counted once per issue across Flights | One finding per issue | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Repository-relative path normalization for findings | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Hostile-input limits on findings parsing | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A step publishes findings and bills of materials through report keys, from files or an image step | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Bills of materials read in standard formats, with nested components to a depth limit and licenses as identifier, name or expression | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Bill of materials stored per Flight, with a summary of components and licenses | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Each component records name, version, type, package URL and licenses | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Component search across bills of materials showing which Projects use it and which Flights list it, by name and version | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Stored bills of materials re-matched against new advisories | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Portfolio bill of materials with ageing and exploitability statements | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings backlog: default-branch findings recorded once with first and last seen Flight, fixed time, severity and status, and not failing the first Flight | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings export as JSON, CSV or a standard static-analysis results format, with a fingerprint carried for matching | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| The standards profile version is recorded per Flight | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Open findings by day, mean days to fix and the oldest open finding, from a daily rollup per repository | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| List a repository's findings by status, severity, check, text and age with totals, and show one finding with its decision | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show a repository's findings over its last Flights of a ref | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Summarize findings by severity across the newest Flight of each pipeline, narrowed by dashboard filters | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show a Flight's security scan: verdict and sentence, the profile in force, each check and whether it ran, and findings by standing | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image scan that fails before push at a chosen severity | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image vulnerabilities carry package, version and fixed-in version | The fields are present | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image scanning reports every severity with comparable counts | Comparable counts | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Find which Flight built an image digest, the latest image of a repository and tag, or a repository's images | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show the images a Flight's image steps built: digest, tags, platforms, signature, provenance, bill of materials and scan | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image builds with a rootless image builder per build, the builder chosen by trust level | Builder chosen by trust level | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing and provenance attestations made with no setup, including keyless signing | Keyless signing is complete | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Admission verification of image signatures before a Launch | Verified before Launch | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing keys by purpose and people's signing keys | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing keys are removed on every exit path | Never left on disk after a failure | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| An empty scan report is distinct from nothing found | An empty report is flagged | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A skipped analysis step is reported as could not run | Skipped is shown as could-not-run | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A scheduled secret scan reads full history, and a scan that could not read history reports could-not-run | Shallow history never passes a secret scan | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A custom step cannot take the name of a built-in scanner; identity is by kind, not name | Refused | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Scanner data from a local advisory mirror available to steps, with tool images stored by the platform | Scanner data is mirrored and stored, with no silent download | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security and license tools run at pinned versions, never floating | Pinned | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings explain themselves in plain words, with the fix, reachable versus present, and one item per vulnerability | Plain words | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Text audit output of package tools converted to findings | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Triage with baselines, exceptions, exploitability statements, SLA and priority | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Fix proposals, campaigns, pull request annotations and a merge gate | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Software graph of observed workloads with rescans of stored bills of materials and a patch queue | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Dynamic application scanning | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Infrastructure-as-code scanning depth | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Patch-deadline clock, posture scores and auditor reports | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security checklist supporting card-payment and health-data programs | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |

### Policies and standing checks

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Policy rules written in CEL with levels, a save-time check, tests and replay against past Flights | Covered by CEL; one policy language with tests and replay | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Typed delivery policies that warn, require a Clearance or deny, with waivers | CEL is the one policy language | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Optional rule type in an outside policy language, and import of such policies translated to CEL | Covered by CEL policy checks | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy checks at save, start, image push, Launch, Clearance and merge | One policy language rather than a fixed rule list | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule catalog: library versions, required templates, step images, maximum timeout, forbidden secrets, tests and findings | Rules are written as policy | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rules on bill of materials, deployed images, approvals by people other than the starter, refs, allowed failures and image push | Rules are written as policy | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule requiring an approval step before a protected Launch | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule restricting which refs and events may Launch to production | Fails closed on waivers, misspelled environments and tag pushers | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy hook on cache lint warnings | Policy can block on lint warning codes | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Explain and fix text for a failing policy rule | Policy language carries explanations | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy levels where a lower level can only add | A lower level only adds | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy modes of report and enforce, scoped by Project, pipeline, environment, branch and event | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies judged at Flight start, before a step, Launch or rollout promotion, and before an image push, recording policy, input, waivers and time | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gating before a Launch and before an image push, where a blocked Launch starts no verification and report mode changes nothing | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy decisions at Flight and step level recorded on the Flight, with inputs, reproducible and able to be replayed by identifier | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy fails closed when its source cannot be loaded, and an that cannot be loaded source cannot be waived | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies from Git pinned to a tag or commit, with versions and decisions as rows | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies are loaded so every server judges from the same policies, showing load time and fetch errors | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies set in server settings or from Git | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies cannot be opted out of by a pipeline | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Time-limited waivers with role and expiry, audited and role-gated, with history | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A waiver records policy, rule or finding, environment, Flight, reason, who granted it and who revoked it and why | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A policy may refuse all waivers | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Waive one rule of one policy on a repository, list waivers and revoke a waiver, each recorded | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy tab on a Flight: each decision with point, verdict, rules passing, failing or waived, and evidence | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A waive form with reason and expiry shows whether the caller may waive | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy tab scope and revoke, and a banner when policy fails closed | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy settings page: policies set in the platform and from Git, a catalog of rules and recent verdicts | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy settings page lists waivers in force or all, with grant and revoke | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| List the rule catalog, policies in force with their sources and versions, and recent verdicts of visible Flights | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy list, run, grant and revoke from the command line | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Production-evidence policy report that can be enforced | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy contract that records CEL decisions, one contract instead of four approval places | One contract for every approval place | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Change control in the core: risk tier, approval, separation of duties and freeze windows for every operation | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Compliance profiles for common frameworks with evidence packs, and setup profiles with overrides and audit teaching | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Set-up questions that choose a security profile | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Every check the public workflow runs is blocking in the platform's own pipeline | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint rules such as a secret in a pipeline and an unpinned image shown as findings once | Each finding is written once | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint baseline that an update cannot add findings to, refusing incomplete exemptions | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint notices a job that cannot fail on a pending step, and checks charts for the post-rollout job a guard depends on | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standing checks: server-injected inspection steps run in parallel with no secrets, so they run in restricted Flights | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A gate step combines standing check verdicts and can be required by name on a pull request | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standing scans on by default for every repository, changeable at each level; vulnerability, secret, license and language-practice checks | One visible page shows what is added from above | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks covering secrets, dependency vulnerabilities, reachability, static analysis, license and bill of materials | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks covering container files, misconfiguration, Kubernetes practice, shell, pipeline lint and image scan | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks run through tool images pinned by digest, with each license noted | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Static analysis sets for common languages in the standing inspection | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Ecosystem detection from files that decides which checks apply | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Check states of off, advise or block; secret, vulnerability, code and configuration checks may block, while license, inventory and style never block unless asked | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards settings layered at installation, Organization, group, Project and repository file, with broader levels able to lock keys | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Read and replace standards settings at a level with optimistic versioning, a weaker value than a locked one refused with plain problems | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards settings page: coverage matrix, off switch with reason, gate selects, license lists and per-field locks | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards coverage across a level's repositories: whether policies are off, each check's state and open findings by severity | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A repository's effective standards profile: each check, the gate, license lists, exemptions, where every value comes from, locks and what was detected | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Show the repository's standards file as written with its problems, and the file the repository's own settings would make | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Project standards page: found ecosystems, checks table, gates and licenses, exemptions in force, settings file, findings backlog with export and trend | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Show the standards profile: every check with purpose, ecosystem, tool, license, image digest, default state, whether it can block, time budget and needs | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards model: check manifest, profile, floor locks and language profiles, with a profile per ecosystem and a Flight inspection verdict | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gate that blocks on new findings against the target branch by severity, with fail-on and require-fix | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A scan that found something but could not finish still blocks | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Incomplete-policy choice of pass or fail | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| License policy with allow and deny lists | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Ignore decisions with expiry, and accept or reopen decisions | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A scan that cannot run is marked could-not-run with its exit code, counts as not run, and is never a pass | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gate records for each Flight its verdict counts: accepted, blocked, new and existing findings, with a summary | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Daily history of standing-check verdicts | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Adapters turning shell-check, license and native JSON output into findings | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards service with prompt tests | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |

### Notifications

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Inbox and notification settings page with kinds, watches, quiet hours, digest and an email test | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| In-app inbox and mail notices for review requested and submitted, comment, mention, and pull request merged and closed | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notices for Flight failed and fixed, approval waiting, Launch finished and rolled back, release published and credential expiring | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Per-kind delivery in app, mail or off, with per-person preferences, a mute list and one-click unsubscribe | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Watch levels of all, participating or none, per repository or Flight | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Quiet hours with a time zone and an optional daily digest at a chosen hour | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Signed mute link in every notice opening a confirmation page, and a mail program's one-click unsubscribe muting one kind without a session | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Mail for a private repository carries no title, comment or code unless the installation allows private details | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Mail queue with attempts and next try, body emptied once sent or failed for good, and finished mail pruned after a retention time | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Show whether the installation's mail sender works, with messages waiting and the last error, and send a test message to the caller | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification channel for signed webhooks, signed when a secret is set | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification channel for chat channels | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification addresses and keys held only as secret references, never shown and stored in no table | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification rules by event, Project, environment and branch to outgoing webhooks and chat channels | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification events: approval requested, Flight failed, Launch succeeded, failed or rolled back, rollback needs review, a step waiting a long time and release published | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification events: release promoted or returned and freeze started | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Late-commit events produce notices | No skipped or doubled sends | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notifications recorded once per event and channel, sent once even with several servers, retried with attempts and next try | Each notice is delivered once, with no event skipped | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Log of notifications sent or tried with channel, event, status, attempts and why a delivery failed, never storing addresses | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Approval and Flight notices announced in chat with approve and reject replies, and signed one-tap Clearance links on chat and phone channels | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Expiring-credential notices | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Outgoing webhooks panel with a delivery log | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Outbound notifications on trigger events, tied to the triggers page | - | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification text computed from Flight data | Covered by CEL expressions over Flight data | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| One event vocabulary for notifications, triggers and the API | One vocabulary | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification rules match only within their own Organization | Rules are walled per Organization | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |

### Insights and metrics

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Home page as a per-person grid of widgets, reordered by drag or keyboard, with size and settings per widget, and role defaults | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home role layouts edited by administrators, and layouts shared to a Project to copy or follow | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home switch of Mine, My groups and Everything with a period, filtered on the server | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home header sentence counting what needs a person and which Clearances wait | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Row actions inside widgets: cancel, clear, hold, re-run failed, roll back, snooze and set aside, with confirm and undo | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Widgets that declare the level they apply at, such as Project, environment, repository or pipeline | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Card for hosted repositories with no pipeline, offering to add one | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Setup checklist widget showing the next setup step | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Needs-attention list and running-now list, with snooze, set aside and bring back, and an activity feed | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Custom widgets as list, number, chart or table | Widgets are defined as data | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery metric tiles with a rating band and a trend | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Four delivery measures: deployment frequency, lead time, change failure rate and time to restore, computed per change from commit time | Lead time from stored commit time, with one failure definition | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights pages for Project, group and installation with period, branch filter, glance tiles, success rate and duration | Correct buckets and units, with numbers verified against the data | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights show median and tail duration, queue wait, test failure rate and slowest and flakiest steps | Correct buckets and units, with numbers verified against the data | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights measures: Flight outcomes, success rate, first-time success, working time versus wall-clock, waiting for people and waiting for a Station | Waiting time is separated from run time | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights measures: Station time lost to failures, step failure rate and cost, flaky steps, test results, Clearance coverage and self-approved share | Waiting time is separated from run time | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights widgets for measure, findings, outcomes, duration band, time split, failing ranked, flaky, tests and Clearance coverage | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights widgets by environment and by group, with click-through to the underlying list | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights bucketed in the Organization time zone with a previous period and enough-data flags | No data is shown as no data, not zero | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights numbers over a period for a repository, a Project or everything visible, with team or mine views | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights export as CSV, copy chart as image and a table of numbers | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights and delivery metrics read from roll-ups rather than raw Flights, with no cap on history | Roll-ups | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Release report of what shipped and the four delivery measures over a period, as self-contained HTML or JSON | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Release report shows when each release reached each environment, lead time from merge, failures and returns | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery health view from push to feedback, merge and production, with failure rate and recovery time | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Value-stream view from event timings | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cloud cost per Flight, step and environment | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cost and time insight per step | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cost transparency with no per-minute surprises | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Breakdown of where Flight time goes, profiling and comparison with free hosted runners | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace export of Flights over HTTP as JSON, off by default | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace identifier derived from the Flight identifier | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace context headers following a standard format | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace attribute allow-list that cannot carry secrets | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Metrics covering queue, Flights, steps, Stations, cache, deploys, approvals, database and sign-ins, exported in a standard format | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Disk free and total metrics | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Metrics listener never open without a token | A token is required | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Git metrics that count Station clones and SSH correctly | Counted correctly | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Pipeline observability: queue depth, leases and readiness gauges per server | Gauges per cell, readiness not failing on a slow database, and alert rules shipped | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Server in-flight limit answering busy with a retry hint | The limit is a visible setting | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Profiling hooks on server and Station behind a token | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Standing performance programme with published budgets, scale limits, load tests, queue and lease metrics and alert rules | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Roll-ups of Insights and fleet views across cells for the operator | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Dashboard views that never disagree, nothing stays stuck, and empty pages say why | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Hosting price list and support tooling for the hosted service | - | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |

### AI assistance

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| AI is off until an Organization turns it on, and its controls are hidden unless a model is configured | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Explain a failed step with a model from its redacted log tail, failed tests and findings | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An explanation is kept with the Flight, recording who asked, the model, tokens, cost and text | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Errored tests reach the AI failure explanation | Errors are included | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Explain, draft a pipeline and summarize a release in the product | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| MCP tool that diagnoses a failed Flight | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step with a model, instructions, prompt, inputs from outputs or artifacts, JSON schema, token and temperature limits and a timeout | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step outputs of text, model, token counts and schema properties, with the response kept as an artifact | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step answer validated against a JSON schema, and treated as untrusted data | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An AI step is queued only if its model allows the repository, the Flight may read secrets and quotas allow | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An AI step runs on a Station with the AI feature | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI sends nothing unless an operator lists a model with provider, endpoint, key as a secret reference and allowed Projects | The key is resolved on the Station, never at the server | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| A listed model carries input and token limits, a timeout, calls per Flight and tokens per day | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI mode of a Station calls models with keys from the Station's own secret stores | The key is resolved on the Station from a reference | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| The AI step key never enters the step container | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| List configured models the caller may use with limits and use, never endpoints or keys | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Two model provider kinds: a hosted API and a compatible local server with no key | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI usage budgets per Project, model and day, with calls per Flight and tokens per day, recorded per provider with calls, tokens and cost | A budget refuses further calls when spent | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Models trained on the platform's own data and run locally | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI per-call ledger with immutable model versions and eval results | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Agent-based CI that boots its own automation under lease, with MCP and autonomy levels with a kill switch | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI model gateway with provider choice and usage limits | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Tracker connections with a planner agent, with server-enforced refusals for agents | - | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
