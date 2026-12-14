---
title: "Feature ledger: Delivery"
level: reference
status: next
question: "Which capabilities of the original Launchway in delivery does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Delivery

**In short.** 860 capabilities of the original in this area: 693 kept, 156 improved, 11 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Triggers

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Push trigger with branch and tag patterns, path filters and ignored paths | Improved: every branch is expressible | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Tag trigger on name patterns | Improved: tag creation is judged by the same rules as any other push | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pushes to a hosted repository start triggers straight from its own refs, with no token and never from a request body | Replaced by direct delivery of push events to triggers | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Polling of watched outside repositories at an interval, for hosts that cannot call back or missed a delivery | Replaced by push events; polling remains only as a fallback for outside hosts | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Outside Git host push and pull request webhooks make the platform look at the repository at once | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook signature checks for common outside hosts, with deduplicated deliveries | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Platform accepts the push webhook shape that outside deployment tools send | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A push starts one Flight per moved ref tip; deletions and the first sighting of refs start nothing | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Each change and each pipeline of a push is claimed exactly once, so several servers never start it twice | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A ref is never moved back by a server with an older view | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Follow-up work of a push survives a restart | Improved: follow-up work is a durable job | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Cap on Flights started by one change | Improved: the cap is a visible setting | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Flights for a hosted repository match its exact identity, not a path suffix | Improved: exact repository match | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Per-ref record of what a push did (started, ignored, error or skipped by paths) with the reason in words, including pushes from outside hosts | Improved: the reason a push did not start a Flight is always shown in words | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Skip marker in the tip commit subject skips a push Flight but not a pull request Flight | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Push may skip commits by author or path | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Each pipeline picks its own triggers from push, pull request, schedule and named webhook | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pipeline tiers: a feature branch runs affected tests only; a pull request runs everything merged with the target | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request trigger running at the pull request head, for any or selected target branches and paths | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request trigger runs only if the default branch pipeline also declares it | Improved: the rule and the reason a pull request did not run are shown | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request lifecycle events as triggers: closed, merged, labeled, reviewed, commented, plus issue events | Improved: more pull request events | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Draft pull request Flights read the default cache and write none | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull requests from forks, automation accounts and first-time contributors run the default branch pipeline as restricted Flights | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Restricted Flights get no secrets, deploys, cache saves or registry pushes until a maintainer grants running with secrets, with a notice and a button | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A maintainer approves a fork pull request to run, from the interface and the command line | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pull request Flights get secrets only if the Project allows them | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Named webhook trigger with its own address, a ref and inputs mapped from the JSON body | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook authentication by bearer token or signed body with a time window, a body size limit and a uniform not-found answer | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Webhook deliveries and idempotency keys are remembered for a set time; a repeat gets the answer of the first Flight | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Manual start from the interface, API, command line and MCP with a ref, inputs, library pins and an idempotency key | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Manual Flights with forms and dispatch inputs | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Dispatch trigger from an API call carrying inputs | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Run pipeline button on the repository frame | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result trigger starts a Flight when another repository's Flight ends (any outcome) or its Launch ends, with a filter and mapped inputs | Improved: declared in the pipeline file in Git, with a CEL filter | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Two-sided consent for result triggers: the upstream repository allows or withdraws downstream ones and chooses whether step outputs are shared | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| A withdrawn result trigger stays in place and is refused with the reason | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers apply only to results after they exist, and no secret, log or file crosses; only chosen step outputs are shared | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers refuse cycles at save | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Event cursors so a result trigger fires once per upstream result | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers declared in the pipeline file that start other pipelines in the same repository | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Create, list and delete result triggers on other repositories' Flights or Launches, refused when not allowed or when they would loop | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result trigger rules apply to re-runs, and trigger problems and pull request triggers are checked and shown | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Result triggers planned from the software graph build order and created for repositories that allowed them | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Graph of result triggers, and a report per upstream repository of whether it has allowed this one, in build order | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Dependency-order triggers: start a pipeline when an upstream pipeline publishes, with build-storm controls and version-skew handling | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Pipeline chaining as parent and child, with a mirror or depend strategy for status | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers page per pipeline showing what starts it, what it starts and recent decisions | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers that do more than start a Flight: promote, call a signed webhook, set a toggle, open a pull request, publish a message | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers on release published, promoted or returned | Improved: release and environment events are trigger kinds | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Triggers on registry push, image push and artifact publication | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Deploy trigger that starts a Launch with inputs on a configured ref | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |
| Merge queue and review-app triggers, with an environment created per pull request | Kept | [Delivery: Triggers](../../architecture/pipelines/delivery.md#triggers) | Planned |

### Event sources

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Event log of every received event from every source kind, with source name, commit, a sentence, a signature-verified flag and a scrubbed payload | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event payloads keep no credential-looking values, so replay and inspection never expose secrets | Improved: payloads are masked on the Station and server, and credentials are only references | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Every trigger decision on an event (started, held, waiting, filtered, superseded, skipped, duplicate, refused, error) with a sentence a person can act on | Improved: every decision shows its reason in words | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Exactly one start or one recorded reason per event per trigger, claimed in the Flight-creating transaction | Improved: a transient database error never becomes a permanent verdict | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Events page with filters by Project, source, decision and verified flag, the body as kept, the reason and the linked Flight | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Show one event with the decisions made on it, hidden when the caller cannot read its repository | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event retention with a default period, longer for events that started Flights, with older events pruned on a schedule | Improved: retention is a visible setting | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event log bounds unverified events, records filtered pushes and manual starts, and holds the source limit under concurrent creation | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replay a verified event to start the Flight again at the same commit and inputs, by an operator of its repository | Improved: re-decided through current rules, never bypassing verification | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replayed events record that they were replayed and from which earlier event | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Replay as re-decide or repeat, with per-trigger retry and back-off | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Dead-letter list of undelivered events with retry of one or all, kept for a set time | Improved: every undelivered event is listed with its reason | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Dry-run tester showing what a sample event would start, judging schema, filter, key, mapping and inputs without recording or starting anything | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source with a signed secret, JSON schema, filter, mapping and dedupe key, created per Project | Replaced by CEL: filters, keys and mappings are CEL expressions | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event filters, mappings and dedupe keys written in one expression language, with legacy filters converted and checked for equivalence | Replaced by CEL; the second expression language and the legacy event language are retired | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Built |
| Event source adapters for cron ticks and windows, signed webhooks, queues, object stores and stream brokers | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Schedule sources tick or open and close a window, with time zone and duration | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Queue and bus sources with at-least-once delivery, acknowledged only after filter, key, mapping and trigger have answered | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Message broker and stream adapters for publish-subscribe, log-based, subject-based, queue-protocol and key-value streams, with consumer groups, persistent sessions, client certificates and pending-list recovery | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Object store sources reading notifications and listings by prefix | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| More source kinds: cluster object changes, registry push, toggle change, dependency advisory, review and comment events, cloud message services, object storage keys | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| More source kinds: monitoring alerts, calendar and chat commands | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Standard cloud event formats accepted as triggers | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Adapters read by a Station, connect outward only, show when they fall behind, and keep their position durably | Improved: source position kept durably, not in memory | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Signed incoming calls verified by timestamp and HMAC, valid for a short window and usable once | Improved: one signature scheme and one verification path, with replay refusal | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Restricted mode for untrusted origins, with size and rate limits | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Webhook delivery limits per outside host and per source, with a default and maximum body size | Improved: every limit is a visible setting | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Per-source body size limit, rate per minute, optional JSON schema, on and off switch and last-received time | Improved: every limit is a visible setting | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Debounce and batch windows collect events and inputs and fire once when due | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| All-of and any-of conditions across several sources within a window, ordered by a correlation key | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Duplicate events recognized by a dedupe key remembered for a set time, starting nothing | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event deduplication, cancellation and concurrency control, with webhook-first intake and a worker pool | Improved: creating a trigger is safe to repeat | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event intake fans out with no poll per pipeline, with one event model in the database and no broker | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source health: state, last error, last message and counts received, delivered, duplicate and failed | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event sources page: table with health and counts, a new-source form per kind with secret inputs, filter, dedupe key and debounce | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Rotate a source secret (shown once), turn a source off without deleting it, delete it, and try a body against it | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| List the kinds of event source with their settings, marking required and secret ones | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Create, list, change and delete event sources from every interface, with the secret never returned | Improved: every interface can create them | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Event source credentials and signing secrets are never shown | Improved: credentials are references resolved on the Station or by the connector | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |
| Delivery contract page for event sources | Kept | [Delivery: Event sources](../../architecture/pipelines/delivery.md#event-sources) | Planned |

### Schedules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Schedule with a cron list, time zone, ref and inputs, read from the default branch's pipeline file, alongside the push triggers | Kept | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Several schedules per pipeline, with a limit that is a visible setting | Improved: the limit is a visible setting | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Cron time zones with daylight-saving gaps skipped and folds fired once | Kept | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Each schedule firing is claimed once across servers, with its outcome (started, error, skipped) and recent history kept | Improved: no scan by every server | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A schedule fire waits for a free slot instead of being dropped | Improved: schedules are never dropped and show why one is late | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A missed schedule gets one catch-up Flight on recovery, and says so | Improved: a missed fire runs once on recovery and says so | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A late start records why | Improved: the delay and its cause are recorded | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A schedule never fires for times before it was first seen | Kept | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Schedule list per repository showing next fire, last fire, recent firings and webhook triggers | Improved: schedules show next fire, last fire and why one is late | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Schedules and triggers table in repository settings | Kept | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| Optional jitter and coalescing of schedule fires | Replaced by on-time firing that queues when no slot is free | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |
| A failed scheduled Flight reaches a person | Improved: the person is notified | [Delivery: Schedules](../../architecture/pipelines/delivery.md#schedules) | Planned |

### Status back to Git hosts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Commit status per pipeline and per failed step written back to outside Git hosts | Improved: written through a Station that can reach the host | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| One pull request summary comment edited in place by later Flights | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Pull request summary and file-and-line annotations produced by ordinary steps | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Flights reported as checks on hosted pull requests | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Public status interface for outside tools to post results that a branch rule can require | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Pull request checks view: per-pipeline status, tests, coverage, findings, policy verdict and deployments for the head commit | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Status badge for a pipeline or release, public by a switch per Flight | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Outside host webhooks created and managed by the platform, with a sealed secret, verify and rekey state and failure counters | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |
| Flights for Projects attached to repositories on outside connections | Kept | [Delivery: Status back to Git hosts](../../architecture/pipelines/delivery.md#status-back-to-git-hosts) | Planned |

### Clearances

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Approve or reject a waiting approval step with a comment, recorded in the audit trail | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval step with a message, approver groups or people, a count, a timeout and a link to the deployment it guards | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approver count taken from the rule or from the environment's minimum number of approvals | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| The role held on the environment decides who may approve | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval linked to a deployment becomes a guard after the Launch | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Quorum of distinct approvers, showing who has approved and how many are still needed | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Any allowed person may reject, which ends the wait | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval deadline stored on the waiting step with who decided, when and the comment; nobody deciding in time rejects it | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An input step may take its defaults at the deadline instead of being rejected, and after the deadline only expiry decides | Improved: no decision race | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Self-approval rule fixed when the Flight is created | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A solo developer approves their own work by default, with a plain note in the record | Improved: solo developers are not blocked, and teams can require separation | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Separation of duties between author, approver and deployer on every Flight however started, as one setting that applies equally to service accounts and agents | Improved: one setting for people, service accounts and agents | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Separation of duties for card-data scope, forcing change records in production | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Service accounts and agents may clear only where a rule allows, judged by the same rules as people | Improved: agents judged by the same rules as people | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval checks and decisions are recorded atomically | Improved: check-then-act done in one operation | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An approval nobody may give is detected, shown with a way out and announced | Improved: stated with a reason and a way out | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A second approval gate on a Flight is announced once | Improved: announced | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval steps with approver-provided inputs and a context screen | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval and gate conditions and approver lists computed from data; an approval is skipped when its condition fails | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A waiting approval survives server restarts and changes | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| A Clearance given before a re-run's start is kept with its approvers; one given after is asked again | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An approved restricted Flight may read secrets | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Aborting a Flight rejects its linked approval and rolls back | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card on a Flight with who may clear, quorum, the not-the-starter rule and expiry | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card evidence chips for tests, findings, signed image, bill of materials and earlier Launch | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance card actions: a comment, Clear for launch and Hold, with a required reason for Hold | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance banner with who, count, timer, change diff, comment, approve, reject and request changes | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval panel inside a step | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearances page with All, For me and Answers views, evidence per card, and links to the change and the Flight | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearances page and approval cards state exactly why someone cannot clear, with an all-clear state | Improved: a refusal always carries its reason | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance settings: who may give a Clearance, with allow-self options | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance widget on Home | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Inbox of Clearances waiting on me, ones I requested and history, with deep-link notifications | Improved: filtered to the person | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| One Clearance record for every sign-off, so approvals are one policy outcome with an inbox that does not load per item | Improved: one record, not four places | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| List approval steps waiting for a decision in visible repositories | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve a waiting change from outside chat channels, with the same rules and record as the page | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve from the command line, phone or API, with signed decision events | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Signed approvals with passkeys, checked by deployment Stations | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Phone app with one-tap Clearances | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval through the API, and scheduled automatic approval | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Automatic approval by policy for low-risk change, with Clearance by change risk and a board quorum for high risk | Improved: the risk gate refuses when it cannot decide | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approval by an outside ticketing or callback system, held as a durable wait | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Deployment protection answered by an outside provider that approves or denies | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Dual control for protected secrets, a two-person rule | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Launch waits for the Clearance of its change record | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Give or refuse a Clearance on a change with an optional comment, by the operator role the policy names; the author may refuse | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Each person's Clearance decision on a change is one decision, at the Clearance or change-board stage, kept as evidence with a comment | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Clearance groups require a number of distinct people from a named group, with change-board quorum for high risk | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Organization change policy: weighted risk rules with CEL conditions, editable thresholds, who may give a Clearance, and a board; every condition checked before saving | Replaced by CEL conditions; the legacy event language no longer appears in risk rules | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Built |
| A risk rule that cannot be judged counts as fired | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Standard change templates read from Git, pre-approved by a condition; a template that errors does not match | Kept | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |

### Environments

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| One lock per environment and service admits one Launch at a time, held from open until every step is done | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Launches waiting for the lock queue; the queue takes the newest or all, and the newest supersedes older waiters | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment and service locks, freezes and history, with rollback never blocked by a lock or freeze | Improved: rollback is never blocked by a lock or freeze | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Deploy windows hold Launches outside them; an emergency Launch proceeds with a recorded reason | Improved: windows never block a rollback | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Freezes per environment or all, per repository or Organization, edited by administrators only, listed as in force, coming and recently over | Improved: one freeze mechanism that never blocks a rollback | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Launches and promotions wait while a freeze lasts and go on at once when it lifts; an administrator may override with a reason | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Change calendar: changes by day with each environment's windows and freezes over a date range, narrowed by environment or Project | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Change calendar and overdue changes from the command line | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment protection with a protected flag, minimum approvals and a Project allow-list, checked when the Flight is created | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Wait timers and per-environment branch rules | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Checks that live on the environment, so pipeline authors cannot remove them | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment protection and bindings decided from stored rows within each Organization | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| A Launch is refused when its target does not belong to its environment; rollout commands, inspection and sessions respect the environment | Improved: the environment is carried and checked on every job | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment as one thin object with a tier recognized from common names and a change setting of none, record or required | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environments and health sources defined once, not in two places | Improved: one definition | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environments page: every service per environment with version, since when, by which Flight, drift callout, verification list, history, protection tooltip, lock holder and rollback | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment state per service: what is deployed, since when, what Stations last observed, and drift between declared and observed state with detail | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment matrix with promote arrows and gates | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment timeline showing Launches and toggle changes together, with revert, and a watch window; a toggle change is not an automatic gate | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment comparison where each difference links to its cause, and making one like the other opens a pull request | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Environment parity across clusters and promotion flows | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Preview environments per branch or pull request, with an address shown on the pull request and removed when it closes | Kept | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |

### Launches

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Deploy step naming an environment (by name or input), service, version and address, with the version defaulting to the short commit | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy steps do not run in draft, pull request or local Flights | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Image pinned by digest at deploy | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy, rollout and rollback timeouts | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Behavior on cancel: leave the Launch or abort it | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy queue with a pickup wait that ends with a named cause when no Station takes the Launch | Improved: the wait is a visible setting and ends with a named cause | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Production reached only through the platform's own pipeline, with a server-side production gate | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deploy step names a target, and only Stations serving that target take it | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station pools with targets and required identity, and a target observer reading rollout state through the Kubernetes API | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy targets by in-cluster account or named cluster context, never the current context, with application rules and GitOps repository rules per Project | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch record: environment, service, version and previous version, commit and Git facts, address where it can be seen, observed phase, verdict and failure causes | Improved: image digest recorded | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch verdicts of deployed, failed, rolled back, rollback failed and abandoned | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch timeline of phase changes, with a watch specification for what to watch after the Flight is over | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Detailed Launch phases from unobserved through syncing, progressing, degraded, rollout states, healthy, comparison error, crash looping and leftovers, observed by a deployment Station | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch phase written only by the Flight command | Improved: single writer | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Health judged on what the Launch changed, so a degraded state that existed before it does not fail the Launch | Improved: baseline health recorded before the Launch | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Health judged on the whole application or on selected resources | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment address recorded per Launch | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| List Launches newest first by environment, Project or service, and list environments with what runs in each | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch line on Flight rows with one dot per place from commit to verified, each with state and a one-line reason | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launches overview: what is running where, a needs-a-look list with why, an environments sheet and the emergency-rollback review sheet | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launches page and matrix by Project, with a what-is-where view | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launches model: Project to Application to Environment to instance, with states In step, Launching, Drifting, Failing, Not reported, Not launched and Not allowed | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Applications list and application page with health, sync, drift, rollout steps, history, tabs and terminal and port-forward dialogs | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Application as a stored record with instances and a Project applications tab, with a what-runs-where widget | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Cluster object with health, nodes and quotas, and Kubernetes management views with a perspective switcher | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Per-resource action lists computed by the server for a deployed application | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch page with Overview, Objects, Logs, Traffic and tests, and History tabs | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch overview: rollout steps, what is wrong card, what happens next, traffic split bar and controls to pause, resume, restart and scale | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Emergency abort of a rollout with typed confirmation | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Rollout control buttons from the page: pause, resume, promote, promote fully with a comment, abort with confirmation | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment summary inside a Flight: each Launch with phase, version, observed application, rollout detail, timeline, commands, rollback controls and a table of health calls | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Object tree of what a Launch made, keyboard-navigable, with health, role, replicas, events, what changed, rollout steps and leftovers, with secret data masked | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Live manifest of one object on demand as redacted YAML, refused for objects not in the delivery's tree | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch logs: source select, stable beside canary, follow, earlier container, wrap, time range, search and download | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Read the end of logs of a pod, ReplicaSet, role or Job merged by time with each line tagged, and follow them live | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Log streams are limited per person and per environment | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Merge the events of a delivery's pods by time, warnings only, gated by environment role or an access grant | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Why a pod was killed, could not be scheduled or could not pull its image, shown from merged pod events | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Traffic and tests tab: where requests go, analysis runs, pre-traffic checks, verification and test pods | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A live delivery as its Station sees it: rollout strategy, steps, desired and actual canary weight, pre-traffic address and each ReplicaSet | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Launch history tab: commands given to the rollout and what the deployment Station saw | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Abort a rollout, promote a paused rollout one step or fully, and retry an aborted rollout | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A rollout command records who gave it, from where, and what it expects, and is applied only if the rollout still matches | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A command result is applied, already applied, not applied, failed or released | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A Station takes a command for a limited time, with counted tries and a retry cap | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Withdraw a Launch command that no deployment Station has taken, and show which commands the caller may give and why not the others | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Rollout step in a pipeline: promote, promote fully, abort or retry, until healthy or paused, with pause behavior of wait, promote or fail | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station protocol separate from builds: watch, observe, commands, configuration jobs, verify, write-back, inspect and access input | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment Station leases apply and revert work on its targets, and a step between actions holds no lease | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy, rollout and rollback are short idempotent action jobs | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| One deployment Station at a time observes each target, by a soft lease that another takes over when it lapses | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station long-polls for the Launches to watch and reports what the cluster shows | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station waits for people's Launch commands and reports how each went | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy mode of a Station applies and reverts GitOps repositories, runs rollout commands, delivers configuration, inspects and verifies, and never runs scripts | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Observation reduced to a typed snapshot of GitOps controller and rollout state, without manifests or secrets, with the server deciding done, failed and phase | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station asks the server to open or read a write-back pull request, with a credential for that deployment only | Improved: the credential is resolved on the Station from a reference | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps write-back commits the new version to a hosted or outside configuration repository, directly or by pull request | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back changes an image tag, a digest or a path in a YAML file | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back makes one commit with a deployment trailer, reverts with a revert trailer, and never force-pushes | Improved: the identity is a pipeline token judged like people | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back is safe to repeat across machines and uses a work branch | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back edits YAML-aware, preserving bytes and re-parsing to check, with the same path rules on revert | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back pushes retry transport faults with pauses up to a limit and find their own commit by trailer | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Server refusals of a write-back push fail at once | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back limited by writer rules to a Project, branch and file patterns | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Write-back pushes to its own branch or a deploy branch and opens a pull request, merging automatically unless a person must | Improved: judged by the same rules as people, with signed commits | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deploy-credential push window and a longer status window | Improved: visible settings | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A revert uses the same rules as the original deploy, and the revert commit is recorded | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Sync controls: request mode (automatic, always, never), resource list, prune, windows wait or fail, refresh, and leftovers report or warn | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Sync through the cluster API without a token or command-line tool, handling sync windows, hard refresh, chart pairing, rights checks and leftover sweeps | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Waiting for a sync window holds no lock | Improved: the lock is released while waiting | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Wait for a running controller operation before syncing, and respect app-of-apps pin ordering | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Mixed-render detection with a corrective sync | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps controls inside the platform: sync now or selected, preview, refresh, hard refresh, stop sync and pause automation | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Desired-versus-live diff and sync history for GitOps applications, across multiple clusters | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Application sets, app-of-apps and custom health checks for GitOps controllers | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps rollout tools as first class, without requiring them | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Built-in apply of chart-based and plain Kubernetes manifests at deploy time, with prune and drift, without a GitOps tool | Improved: built-in apply is an option | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Kubernetes manifests validated against their schemas before deploy | Improved: schema check on every object kind | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Chart-based, plain Kubernetes, host and machine-image deploy backends | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Deployment strategies: all at once, rolling, canary, blue-green and drift | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Built-in progressive delivery: replica-weighted, gateway-based and blue-green, with header and mirror routing, analysis and experiments | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Service mesh support and traffic by client type to different pods | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Phase-by-phase rollout templates and zero-downtime strategies with an assistant | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery as library steps over a small mechanism, including a GitOps sync step | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Configuration delivery as an owned configuration object with a restart hash and a drift report | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Application configuration delivery job to a target, and drift look reports | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Workload inspect, exec, forward and debug, gated by Station configuration | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Show what the caller may do with a delivery's pods: view, forward, shell and debug | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Pod access shows whether the target is production, whether a reason is needed and whether sessions are recorded | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Pause, resume, restart or scale a delivery's workload within a bound, with a required reason; applied, already applied, or refused with why | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Describe a pod in words with status, containers, events and its manifest with secrets hidden, gated by role or access grant | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Workload inspector: objects, manifests, logs, events and per-resource actions | Improved: logs redacted, and a Station cannot write another Station's inspect session | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station answers requests to look into a delivery, or says why not | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station streams followed log lines until the viewer leaves | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| An inspect request is pending, taken, done, failed or canceled, and old requests are purged | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Inspect request and response bodies stored as objects | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Inspection never shows secret values, only names and keys, and debug sessions use pinned debug images within a concurrency cap | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Open an interactive exec, debug or port-forward session in a pod with a reason and an optional read-only mode | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Send typed input and terminal resizes to a live session, dropped for a read-only session and accepted only from the person who opened it | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Stream a session's output live with notices, exit code and an added debug container | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A deployment Station long-polls for what people type in a session it holds, and reports frames and whether to stop | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Record shell and debug sessions as downloadable terminal recordings kept for a set time, readable by administrators with the read audited | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Open a pod's port in the browser through a one-use short-lived link tied to the opener's sign-in | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Port forwarding sets a session cookie and offers a forward origin option | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Access grants for sessions: who, which environments, which permissions and whether a reason is needed, with the limits shown to administrators | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Ask for session access through a Clearance, with break-glass and replay | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| List recent pod sessions for the caller, or everyone's for an administrator, and end one's own | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Host fleet delivery over SSH in rolling batches, with a reachability probe first, drain from a load balancer and return to service | Improved: the server schedules fleets inside a Flight, not only a command on a Station | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Per-host health check, with return to base and quarantine for touched hosts on a failed check | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet inventory: hosts of an environment with address, pinned SSH host key, deploy user, group (stable or new) and load balancer member | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet host inventory derived from configuration-management inputs | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Load balancer drain through its runtime API | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Weighted bring-up of a new host group, with verification between steps and automatic weight rollback | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Image-based host delivery: stage an image, drain, reboot, check, and roll back with a reboot and a machine identity check | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Fleet providers include static SSH hosts and a local hypervisor, with every remote action audited | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Cloud provider targets for virtual machines and bare metal | Improved: delivered through extensions with the same Launch model | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| One Launch model for every kind of target, including serverless, hosts and virtual machines launched from a Flight | Improved: every target kind uses the same Launch model | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery of operating system images: build, boot-test in a throwaway virtual machine, promote by digest | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Adopt an existing machine by read-only scan, generate playbooks and prove no change | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Network functions such as firewall, DNS server and VPN as delivery targets | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| DNS records managed as part of a deployment | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database delivery step with a declared database, phases, rehearsal, a schema floor and dry run | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| An in-cluster job step and a health check that judges the database part | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database phases: back up, rehearse on a sealed restored copy, schema change, old application, record; expand and contract | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper verbs for current, pending, verify, preview and apply, with a role check and an advisory lock | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Common migration engines with lint, schema fingerprint, drift probe, a dry-run panel in the pull request, preview databases and masked copies | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper hardening: environment allow-list, URL secret scrubbing, retry only when transactional, refusing superuser roles | Improved: bypass through connection options closed | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Database helper protected from being swapped inside the cluster | Improved: protected | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Delivery plans, shifters, proofs and a watch period | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Tenant dimension: one release to many customer copies of an environment | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Promotion of a product across environments, moving a bundle of artifacts together with verification before it becomes available | Kept | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Hosts and machine images areas | Improved: shipped as real pages | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Traffic map with error rates in one pane and protection signals, with protection, reliability and toggles areas | Improved: shipped as real pages | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |

### Verification and rollback

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Verify step with delay, duration, interval, sensitivity, baseline count, and actions on fail and on inconclusive | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verify parameters include deployment facts and query placeholders | Replaced by CEL values in queries, with no per-language escaping | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Metric checks with source, query, stable-version query, direction, bounds, stop-on-first-failure, minimum points and step | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Metric statistics with immediate-fail, fixed limits and baseline comparison, with sensitivity and consecutive failing intervals | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification compares with the stable version and requires a minimum number of intervals | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log checks with source, query, error mode and line cap | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log clustering by template that flags unknown templates and unexpected frequency and groups error clusters | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Log samples are redacted on the Station before they reach any model | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A log line containing the word error does not make a healthy Launch inconclusive; log level is weighed | Improved: structured signals and log level are weighed | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Baselines taken from earlier passed verifications, recorded per environment and service | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification works with statistics and log clustering alone, without AI | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A model may only make a verification verdict worse, never better; the analysis gate is optional and off by default | Improved: statistics decide, and a model can only add caution | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Optional model explanation of a verification result | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Inconclusive verification pauses for a person and is never a silent pass | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification shows what it watches, its outcome (running, passed, failed, inconclusive) and why, with each interval's readings, queries read, log clusters and explanation | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Mark a running or paused verification passed or failed with a recorded reason, with a check on whether the caller may and why not | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health sources: metrics stores, log stores, column stores, search stores, SQL stores, HTTP endpoints and checks run from the Station | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health sources read only through a statement catalog with read-only enforcement and limits | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| List the health sources a caller's repositories may use, never showing where they are or how they are reached | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification requests connect only to the checked host and name | Improved: host and name checked together | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Built-in health proof by the deployment Station: HTTP or TCP, status, body, JSON path, headers, latency and success rate | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Health proof semantics: a local cause fails the Flight by default, an unreachable source does not, and a proof fails with a plain sentence | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification job leased by the deployment Station, which reports each interval's readings while the server judges and says whether to go on | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verify outputs of verdict and summary | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Failed verification fails, aborts, rolls back or opens a draft incident, as the step says | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A canary gated by verification promotes on a verified pass, pauses on inconclusive for a person, and aborts and rolls back on failure | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification by statistics on health sources, pre-traffic tests and a watch period with automatic return | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Watch after deploy, return to stable, toggle revert and preflight, on by default and tunable | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Extension point for a stable-state rollback | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Significance tests, error budgets, a readiness scan and service-level objectives in verification | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Performance testing as a delivery step, and load tests with baselines in verification | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Chaos steps and temporary capacity for tests in environments | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback step reverts a Launch when a Launch was made and a guarding step did not succeed, with an abort-first option | Improved: never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback step trigger matrix over rejection, approval timeout, earlier failure and abort | Improved: does not run on a rejected approval of an earlier stage | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback is a Flight of its own that restores an earlier Launch, recording what, who, why and which Launches it undoes | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| One-tap rollback from the Launch | Improved: also automatic when a verification fails and the pipeline says so | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Show what a service can be rolled back to in an environment: what runs now, the lock holder and the choices | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Roll a service back to a chosen Launch or version, by default the previous successful one, with a required reason and optional queueing | Improved: rollback is never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Return an environment to base through the existing rollback, with a reason and optional queueing | Improved: rollback is never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback with a schema floor rule and a guard naming the release it expects | Improved: a rollback that cannot run is known before deploy, and is never blocked | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback across a merge commit | Improved: merge commits are handled and rollback is never blocked | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Emergency rollback on a protected environment needs a later acknowledgement by a reviewer with a comment | Improved: the rollback itself is never blocked; only the after-the-fact review is required | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Acknowledge an emergency rollback with a required comment, refused for the person who asked unless self-review is allowed | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Acknowledgement is refused for people the environment leaves out | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| List emergency rollbacks of protected environments that no approver has acknowledged, with whether the caller may acknowledge and why not | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Break-glass rollback needs a reason and review; an unprotected environment needs no review | Improved: never blocked by policy, lock or freeze | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback after success is a Flight of its own that cannot be resumed or re-run | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A rollback is offered only with a Station, write access and a cause, and is refused for an environment the component may not use | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Facts about rollbacks, reverts and what is in effect, feeding delivery measures | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Verification rules, risk-rule conditions, routing matches and access rules written in CEL | Replaced by CEL; one language for every rule | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Observations, verifications and baselines recorded per Launch | Kept | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |

### Releases and change

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Release list with filters and chips, by state (draft, candidate, published, withdrawn), drafts shown only to operators, across every visible repository | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Create a draft release from a branch, tag or commit, with title, notes or generated notes, an adopted tag and a Flight's outputs | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cut a release from the repository page, with an option to publish at once | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Move a draft release to candidate, and publish it by making an annotated tag or adopting the tag at its commit | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Withdraw a candidate or published release with a required reason | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Releases are immutable once published and edits are refused, with release version rules enforced | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Delete a draft release with its files, and edit title and notes of a draft or candidate | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release page: at a glance, editable and regenerated notes, changelog, artifacts and images, install on a phone by code, promotions, Clearances and compare | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Look up one release by version, tag, identifier or latest, showing notes, assets, promotions, Clearances and what the caller may do | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compare two releases: changes, files, deployment configuration changed and image digests of each | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release record of branch, commit, tag object, pre-release flag, previous version, image digests and notes, generated or written | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release records who made it candidate, who published it and who withdrew it and why | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A release template expands with the digests of its build | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release settings per repository: version scheme, tag prefix, changelog file and public downloads | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Version scheme of semantic, calendar, natural or creation order is fixed once a release is a candidate, with no lower version unless allowed | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Propose the next version from changes since the last release, with the reason for each change and an optional pre-release label | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Next version follows conventional commit prefixes and pull request labels: breaking is major, feature is minor, fix is patch | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Pre-release counter | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Generate release notes from merged pull requests and commits grouped as breaking changes, security, features, fixes and dependencies | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Preview generated release notes without saving, and regenerate notes of a draft or candidate | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Propose release notes at the top of the changelog file as a pull request on a new branch, never pushing to the release branch | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Attach a Flight's artifacts and images to a release as assets copied with checksums verified, and remove an asset from a draft or candidate | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release assets with checksum, provenance and source Flight, kept in their own stored copy apart from expiring artifacts | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Upload a release asset with an optional required checksum; an asset is never replaced and a second file of the same name is refused | Improved: the size limit is a visible setting | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Add a small file to a draft release through MCP, with larger files uploaded through the API or command line | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Download a release asset with its checksum in a header and range support, so a broken download resumes | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release asset download page, with download counts per asset and last download time | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Public release page and file downloads without sign-in, only when the installation, the repository and the release all allow it | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Allow or forbid public release downloads installation-wide | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Publish a release page with notes and files to an outside Git host after the tag mirrors | Improved: publishing is a background job with visible status, attempts and next try | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Retry or request publishing of a release to an outside host after a failure or after the setting was turned on | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release checklist per environment: required checks, notes, no blocking findings, soak time, number and roles of Clearances, change window and previous environment | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Judge a release for an environment now, each checklist line passing, failing, waiting or skipped, and whether an administrator may override | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Administrator override with reason for a window or freeze, never for an image digest mismatch | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Give a release Clearance for an environment, refused to the person who published the release; Clearances are unique per release, environment and person | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promote a release to an environment by starting the pipeline at the release tag with release, version, environment, commit and image digest inputs | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promotion record: which release went to which environment, with the Flight, exact commit and image digests | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promotion record keeps its planned time, any gate override and who made it | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Promote checklist dialog and Return | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release gates, checklists, freezes and windows | Improved: one freeze mechanism, not two | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release matrix: for each repository and environment the running version, since when, who started it, health and any Launch in progress | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release matrix shows what the caller may promote, with promote latest and roll back | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release calendar with entries and hold or freeze windows, planned promotions as reminders, and in-progress and done promotions | Improved: rollback is never blocked by a freeze | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release formation: releases from several repositories ordered explicitly or from the software graph and promoted in order | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A formation stops unless every member passes its checklist and refuses unpublished releases | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Formation members stand as waiting, started, launched, failed or not started, and the next member starts when the one before has launched | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release as a plan with members; build and release in dependency order; sync waves; formation rollback; cross-service releases | Improved: a read never advances a formation; override escalation is refused | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Release sign-offs recorded as Clearances | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Work item delivery view showing a merged change against environments | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Branch-strategy templates and release tracks | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change management pages for freezes, approval rules and tickets | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Patching loop through change management and an advisory campaign across all affected | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Patch promotion by digest | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updater discovers dependencies, reads version sources and a vulnerability index, plans under policy and proposes pull requests | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Found-not-updated lists and a settings preview for the dependency updater | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for module files of compiled languages | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for web package manifests, also updating the lock files of other package managers | Improved: all common lock file formats are updated | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for requirement files of scripting languages | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for container image references and image lines, with digest pins | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Dependency updates for pipeline step versions pinned by tag or commit | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| More dependency ecosystems for build tools, packages, chart packages and infrastructure providers | Improved: more ecosystems, shown only when supported | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Vulnerability-driven security updates applied at once, not bound to the schedule | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update schedule of daily, weekly or monthly, in a time zone, with cooldown days for non-security updates | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Grouping updates into one pull request | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Limits on open update pull requests per pass and per ecosystem | Improved: every limit is a visible setting | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Ignore ranges and constraints such as staying on a major version | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Opt-in auto-merge by kind or group when checks pass | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update policy layered from installation to a repository file with locks, ignored items recorded, and commit and branch prefixes, labels, reviewers and assignees | Improved: every limit is a visible setting | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Update proposals regenerate the lock file in a restricted Flight with no secrets and only allowed registries | Improved: lock regeneration is a restricted Flight with an allow-listed registry | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| The server takes back only the expected files from a lock regeneration | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Read-only preview of what the updater would propose, shared by the dependency view, settings, command line and scheduled run | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Version sources include module proxies, package registries, container tags and host tags, with several version orderings | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Circuit breaker for failing update sources | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggle creation with type (boolean, string, number, JSON), kind, default, safe value, owner, expiry, client visibility and tags; it starts off | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle kinds: release, kill, experiment, operational and permission | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle rules with clauses, segments, semantic version and number comparisons, and set-membership, prefix, suffix, contains and exists operators | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Percentage rollout by a salted hash bucket, with fine weights and monotonic growth | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle segments with included, excluded and rule clauses, reusable at each level, listed, replaced and removed, refused while a rule names one | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle safeguards per environment: reason, approval, approval count, watch minutes and lock, on by default and defaulting to approval in protected environments | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle definition validation | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle detail with a per-environment editor: prerequisites, ordered rules, percentage rollouts, segments, scheduled change, history with revert and usage | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A toggle definition may change but never its key or type | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Set what a toggle does in an environment: on, off value, prerequisites, rules and fallthrough, with a reason and an optional scheduled time | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggles page: list with state per environment, stale callout, owner, expected removal date, changes waiting and inherited toggles, and a new-toggle dialog | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Stale-toggle nudge when an expiry passes or a state has settled for long | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Kill-switch toggles are never held for approval, and a toggle revert is never held | Improved: a toggle revert is never held for approval | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle changes waiting for approval with approve, reject and withdraw, a revert saying how many later changes it also undid | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle history: every change newest first with who, when, why, how, before and after, approvals, status, route and what it reverted | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Revert every toggle change made in an environment since a time, with a dry run | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Scheduled toggle changes, listed and canceled before they run, with results recorded | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A scheduled toggle change claimed by a server that dies is recovered | Improved: recovered automatically | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Try an evaluation context against a toggle in every environment without counting or storing anything | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Delete a toggle with a required reason, kept in history so it can be reverted; a toggle referenced in code cannot be deleted | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Lock a toggle shared from a level above its repositories, by an administrator of that level, and unlock it | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle usage: evaluation counts per environment, value, day and reason, with last evaluation time and never who | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A counter per Organization is raised by every toggle change so servers refresh their snapshots | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle file: export toggles and segments as YAML and show how a file differs from live state without changing anything | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Apply a toggle file to make live state match, each change passing safeguards and approval, never removing what the file omits | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Watch breach marks a toggle change | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle SDKs for two languages: server-side local evaluation with server keys and browser remote evaluation with client keys, with shared conformance vectors | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle SDK keys of server or client kind with origins, shown once, listed without secrets, revoked and rotated with an overlap period | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Client keys see only client-visible toggles, never rules, and only from the websites the key names | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve a server key the environment's ruleset with an entity tag and conditional fetch | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| One refusal never says whether a toggle key is unknown, revoked or expired | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Stream ruleset changes to server SDKs as server-sent events with resume from the last event id and keep-alive pings | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Accept aggregated evaluation counts from SDKs with no context | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve flags in the definition format of an open feature-flag standard for file and HTTP sync sources, per zone with an entity tag | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compiled toggle definitions for a flag daemon | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Serve the open remote flag evaluation protocol: configuration, bulk evaluation with conditional fetch, and single-flag evaluation with defined errors | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Signed rule snapshots and relay mode for toggles | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Toggle code references, hygiene and experiments, and import from outside flag services | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Feature toggles with a pipeline switch step, ramps, auto-revert and a clean-up pull request | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration: settings with type, static or live mode, rules and a safe value, layered per environment and zone | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Each configuration value is shown with the rule that decided it | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Compare application configuration between two environments and explain why a setting has its value: winning layer, shadowed layers and the rule in one sentence | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration delivery state: where static settings are delivered, whether each is behind, and drift | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A Station's observed hash is compared with the delivered hash, and each environment chooses how it receives settings: runtime, Kubernetes, host or serverless | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A deployment Station asks for configuration to deliver to a target or, with none waiting, to look for drift in a cluster | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration history: who, why, how, before and after, retreat and the change record | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Import application configuration from environment-file or config-map text as a plan or applied, never importing secret-looking names as values | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Application configuration keys of server or client kind, with origin refusal for server keys and stored as hashes only | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Configuration keys carry expiry and last use, and are revoked and rotated with an overlap period | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Render static settings as a file in environment, properties, JSON or YAML form with a hash for a step template | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Retreat an application configuration value to its safe or previous value, never held for approval and always recorded | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Remove a setting with a reason, refused while a protected environment has a value; a secret setting holds a reference, never the secret | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Set or unset a setting value per environment and zone, checked against rules, waiting for approval in a protected environment | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Approve, reject, revert or withdraw a waiting application configuration change, where the approver is not the requester and holds the operator role | Improved: a solo developer approves own work by default, and the reason is shown when refused | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change record with a type (standard, normal, emergency), summary, why, commit authors and back-out plan | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change record holds the number of Clearances needed and the standard-change template matched, one per Launch | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change moves through draft, assess, awaiting Clearance, awaiting change board, scheduled, implementing, watching, then closes as succeeded, failed, rolled back, canceled or recorded | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change closes with a result and detail: succeeded, failed, rolled back, rejected, canceled, abandoned or caused an incident | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A change gets a computed risk level, score and reasons, and a service criticality tier | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Plan destroys count toward change risk, and scans that could not run raise it | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A record-only change is a receipt of what happened, and a linked change keeps an outside change number | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Each change keeps its timeline and its evidence | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List change records newest first with Project, repository, environment, version, type, state, risk and result, and show one with evidence, risk reasons and timeline | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Withdraw a waiting change with a reason, ending its Launch, and withdrawing or refusing a Clearance ends its Launch | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A cleared change still waits for its window or freeze, while low-risk and standard changes do not wait | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Conflicting changes are flagged | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Declare an emergency change that skips waits for Clearance, window or freeze, by administrators only, with a required reason | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| An emergency change gets a follow-up review by someone who did not make it | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List emergency changes nobody reviewed within the policy's period | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incidents opened by a failed verification or a fault after a Launch, or declared by a person | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| An incident stays a draft until a person confirms it or a second signal agrees | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| List incidents newest first, filtered by Project, repository, state, draft, open and dates, visible by repository access | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Declare an incident with severity and environment, look for its likely cause at once, and confirm a draft incident | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incident record: severity, source, state (open, mitigated, resolved), times opened, mitigated and resolved, and an outside incident number and provider | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Suggested causal changes for an incident, each with a score, reason and strength, which a person can confirm or reject | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cause suggestion scores changes launched before the incident within a window, closer scoring higher; auto-confirm is opt-in and only for a strong link | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Show an incident with timeline, suggested and linked causal changes, time to restore, and what one tap of rolling back would do | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Link a Launch as the likely cause of an incident, mitigate, resolve with a note, and roll back to the Launch before the cause | Improved: rollback is never blocked by policy, lock or freeze | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Time to restore as mean and median, or no figure when there is no data | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change records and incidents kept in one store with freezes | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Cause analysis for failed Launches, with matrix and measures from Launches | Kept | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |

### Infrastructure as code

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Readers for infrastructure plan, state and configuration-management output | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State backend over the standard HTTP protocol, returning current state or none, with credentials from a Flight's state credential | Improved: state is encrypted at rest and never returned in plain text | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State versions kept per workspace, sealed with the encryption keys and never stored as plain text | Improved: sealed at rest, and the kept-version limit is a visible setting | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Each state version records actor, Flight, source, restored-from version, resource count, size and checksum | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| A state workspace has a lineage, serial and environment | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State locking: a lock records who holds it, the Flight and lock information, and an expired lock is taken over | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Fencing so a stale writer cannot overwrite state | Improved: state writes are fenced | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State writes refuse an older serial, another lineage, the same serial with other content and writes under another's lock | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State credential issued to a Station through a signed request, valid for one workspace and one Flight | Improved: issued as a reference resolved on the Station, never a value sent from the server | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State credentials are read-only for pull request and draft Flights and follow the same secret restrictions as other credentials | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State download never reveals secret values | Improved: sensitive values are withheld | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| List state workspaces with serial, version, lock and whether state is sealed at rest | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Show the resources and output names of a state version, sensitive ones marked and never their values | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| List kept state versions with serial, size, resource count, source, who, which Flight and when | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Roll state back to an earlier version as a new higher serial, changing only stored state and refused while locked | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Lock a workspace by hand with a reason for a maintenance window | Improved: force-unlock is fenced | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Force-unlock needs a reason and is refused while the holding Flight is still going | Improved: force-unlock is fenced | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Pull the raw state document with a required, audited reason | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Push a state document as the next version for an import or repair, refused for another lineage unless adopted | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Delete a state workspace and its versions, refused while locked | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| State diff, drift and outputs as variables | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Private module and provider registry | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Provider for managing the platform itself as infrastructure code | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan, then Clearance bound to the plan, then apply of the reviewed plan, with state locking and drift | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan summary shows add, change, destroy and replace with attribute differences and sensitive values hidden | Improved: the risk gate fails closed | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan risk summary lists destroys first, shows no cost estimate and feeds change risk | Improved: the risk gate fails closed | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management report page: hosts-by-plays matrix with changed and drift views and the failed task first | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Report page shows recap, failed and unreachable tasks, per-host changes and hosts to run again | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management and plan reports parsed, redacted and kept one per step attempt and kind, with check-mode flag, recap, environment and commit | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Tasks marked no-log are never stored | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Drift from check mode shown per host and as a summary | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Re-run only the hosts that failed or were unreachable as a new Flight of the same repository and branch | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration page per environment: last apply, last check-mode Flight (drift), last plan and the state workspaces, with a state card | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Plan-without-state warning and filters on the configuration report page | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration-management playbook steps run in check mode with reports | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Control center for configuration management with inventories, job templates, surveys and role-based access | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Operating system images, first boot and build-time configuration | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Configuration objects exported and imported with a plan first, each marked as managed by a file | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Per-repository standards file and Git-owned object sets with a propose-this-change action | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |
| Workload description file with import from a common workload spec and declarative onboarding | Kept | [Delivery: Infrastructure as code](../../architecture/pipelines/delivery.md#infrastructure-as-code) | Planned |

### Test reports

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Test debrief page per Flight: headline, result bar, change against the default branch's last good Flight and failures with expected-versus-actual diff | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief failures show stack, captured output and attachments | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief shows flaky, quarantined and slowest tests, suites, combinations and coverage of changed files with trend, with notes on what was left out | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief report model as versioned JSON for each Flight | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief branding with the installation name and logo | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| List of tests slower than on the base | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Since-a-Flight view of new, fixed and still-failing tests, comparing with the previous Flight of the same ref | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Pass-rate trend over Flights as a chart | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Failure annotations placed at file and line | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Assertion diffs find expected and actual values in messages, with a line diff and inline highlights | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Debrief handles very large numbers of test cases | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Offline HTML export in one file, with no script, working in light and dark and never by color alone | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| PDF export with cover, contents and charts, typeset in-process | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Merged common test report export, annotated with flaky and quarantine status | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| One replaceable pull request comment block with a Markdown summary and line annotations, edited in place by later Flights | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test results explorer with since-Flight compare, filters, ordering, grouping and a per-case view with tries, steps, request and response, and properties | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test attachments full-size viewer, HTTP exchange view, steps and tries, with branch history | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Play and seek test attachments (screenshots, video, trace) through range requests, served as downloads and never as pages | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Tests tab with failed tests first, grouped by suite, with a flaky flag and history | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Tests tab with duration regressions and links from a failure to its log excerpt | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a Flight's test totals by step, its results failures first then slowest, and one result in full with trace and captured output | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Project tests page: results and time charts, failing-most, flaky and slowest lists, coverage over Flights, and single-test history with an every-branch option | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flaky list with score, affected branches, first seen and a suggested quarantine entry to copy, with flaky badges | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-test progress for long test steps | Improved: progress is shown | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| An empty test report is reported as did not run, and an empty test tab names the cause | Improved: the cause is named and not read as ran | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test summary per step attempt: total, passed, failed, errored, skipped, flaky, duration and whether anything was truncated or pruned | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Each test result records suite, name, file, variant, tags, status, duration, message, output, retries, steps, attachments and properties, with a stable identity | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Earlier tries of a test kept and capped | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Step-level detail with depth and keywords inside a test case | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| HTTP exchanges per test case with credentials hidden | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test attachments of screenshots, videos and traces bound to cases, embedded when small, with the attachments directory kept as an artifact | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test results pruned by age and by a per-repository cap, whether or not the Flight is kept | Improved: both limits are visible settings | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-test statistics outlive result pruning: first and last Flight, Flight count, failures, average and maximum duration, feeding shard balancing and flaky detection | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A step publishes tests, HTML report folders, coverage, findings and bills of materials through report keys | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Report keys select files by pattern, list or paths and are parsed when the step ends, even after failure or cancel | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| HTML reports published sandboxed as artifacts | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test result files found when no paths are declared; a missing report is not scored as failed | Improved: common outputs are found automatically | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format detection from content, not file name | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Time, memory and depth bounds on hostile report input, with a cut report saying so | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test reports read with no XML entities and with credentials in URLs, headers and properties hidden | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: common XML results including reruns and flaky failures | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: compiled-language test JSON with packages, nested tests and build failures as errors | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: behavior-driven test JSON with steps and tags | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: API test JSON with HTTP exchanges | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: browser end-to-end JSON with projects as variants, retries and attachments | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: script test runner report JSON | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: common test report JSON | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test formats: two XML result formats of managed-language test tools and an assembly result format | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: Test Anything Protocol with skip and todo | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test format: keyword-driven XML output with keywords as steps | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage tab: totals with change and threshold, failed-under callout, by step, by package and a files table | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-file coverage with line ranges, with search, sort by path, lines or missed, and paging | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a Flight's coverage by step with the previous Flight of its ref and the default branch to compare | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Show a repository's coverage over its last Flights of a ref, with a coverage trend per Project | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage formats from common tools: two XML formats, a third XML format, line-trace files, a compiled-language profile and a JSON summary | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage merge of several files and formats into one report, with totals recomputed from line data and never trusted from the file | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage of a change computed from patch lines against covered lines | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage floors that fail a step under a lines, branches or functions threshold, overall or per kind | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage retention and pruning, capped per repository | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage files with hostile input are refused | Improved: hostile coverage input refused | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flake detection: a test that passed and failed on the same commit or passed on retry is flaky, else results alternating at least twice | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Flake score is the share of commits showing the flake, and consecutive failing commits are a break, not a flake | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantine file read at the tested commit, listing test patterns with a required owner, a required expiry and a reason | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| An expired quarantine entry excuses nothing | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantine limited to a year and scoped to the branch or pull request that carries it, checked against the base | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Quarantined failures are counted and shown but do not fail the Flight | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A quarantined test excuses only its known failure | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Shard splitting by recorded timings with a longest-first balance and stable ties | Improved: one split key and no recipe needed | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A test with no history gets the average duration, and the command line offers the split and timings | Improved: one split key and no recipe needed | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Split tests into balanced shards for a chosen count, and list each test's typical duration slowest first | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Test impact selection that removes tests only when the mapping is fresh and complete | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Re-run only the failed tests | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Weekly flaky-test digest per repository | Improved: the digest is sent as a scheduled notification and never dropped | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Per-report sealed test documents with history | Kept | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |

### Security scans and findings

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Flight security tab: finding counts new, existing and fixed against the previous Flight, severity chips, search and filters | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security tab per-finding rows with a rule link, and a bill of materials download | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Project security page: findings per Flight by severity, open findings with filters, and a trend | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security tile showing the newest scanned Flight per pipeline, its age, and new versus backlog findings | Improved: shows the age of the scan | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Accept a risk or mark a finding a false positive with a reason and an expiry at most a year away, and reopen it | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Finding decisions record who decided, the reason, the expiry and who reopened it | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Accept every open finding under a path pattern in one decision, for example test vectors that are not secrets | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings read from one standard static-analysis results format, with other formats adapted to it and a simple native format for connecting any tool | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings held in one model whatever the tool: kind, severity, check, rule, file, lines, package, version, fixed version and advisories | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A finding records a suggested fix, whether vulnerable code is reachable or exploited, and a stable fingerprint | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Rule metadata kept with the findings that refer to it | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings summary per step attempt counting critical, high, medium, low, unknown and suppressed findings and the tools that ran | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Five severities by ordered rule: numeric score bands, then tool severity word or tag, then level | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Secret findings are never rated below high, their snippets are never read, messages are replaced and key-shaped strings are masked | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Linter findings mapped to the right severity, never rated high | Improved: lint is not high severity | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Finding fingerprints stable across Flights so new, existing and fixed can be told apart, with duplicates numbered and placeholders ignored | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings counted once per issue across Flights | Improved: one finding per issue | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Repository-relative path normalization for findings | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Hostile-input limits on findings parsing | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A step publishes findings and bills of materials through report keys, from files or an image step | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Bills of materials read in standard formats, with nested components to a depth limit and licenses as identifier, name or expression | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Bill of materials stored per Flight, with a summary of components and licenses | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Each component records name, version, type, package URL and licenses | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Component search across bills of materials showing which Projects use it and which Flights list it, by name and version | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Stored bills of materials re-matched against new advisories | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Portfolio bill of materials with ageing and exploitability statements | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings backlog: default-branch findings recorded once with first and last seen Flight, fixed time, severity and status, and not failing the first Flight | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings export as JSON, CSV or a standard static-analysis results format, with a fingerprint carried for matching | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| The standards profile version is recorded per Flight | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Open findings by day, mean days to fix and the oldest open finding, from a daily rollup per repository | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| List a repository's findings by status, severity, check, text and age with totals, and show one finding with its decision | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show a repository's findings over its last Flights of a ref | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Summarize findings by severity across the newest Flight of each pipeline, narrowed by dashboard filters | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show a Flight's security scan: verdict and sentence, the profile in force, each check and whether it ran, and findings by standing | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image scan that fails before push at a chosen severity | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image vulnerabilities carry package, version and fixed-in version | Improved: the fields are present | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image scanning reports every severity with comparable counts | Improved: comparable counts | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Find which Flight built an image digest, the latest image of a repository and tag, or a repository's images | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Show the images a Flight's image steps built: digest, tags, platforms, signature, provenance, bill of materials and scan | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Image builds with a rootless image builder per build, the builder chosen by trust level | Improved: builder chosen by trust level | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing and provenance attestations made with no setup, including keyless signing | Improved: keyless signing is complete | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Admission verification of image signatures before a Launch | Improved: verified before Launch | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing keys by purpose and people's signing keys | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Signing keys are removed on every exit path | Improved: never left on disk after a failure | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| An empty scan report is distinct from nothing found | Improved: an empty report is flagged | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A skipped analysis step is reported as could not run | Improved: skipped is shown as could-not-run | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A scheduled secret scan reads full history, and a scan that could not read history reports could-not-run | Improved: shallow history never passes a secret scan | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A custom step cannot take the name of a built-in scanner; identity is by kind, not name | Improved: refused | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Scanner data from a local advisory mirror available to steps, with tool images stored by the platform | Improved: scanner data is mirrored and stored, with no silent download | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security and license tools run at pinned versions, never floating | Improved: pinned | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Findings explain themselves in plain words, with the fix, reachable versus present, and one item per vulnerability | Improved: plain words | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Text audit output of package tools converted to findings | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Triage with baselines, exceptions, exploitability statements, SLA and priority | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Fix proposals, campaigns, pull request annotations and a merge gate | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Software graph of observed workloads with rescans of stored bills of materials and a patch queue | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Dynamic application scanning | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Infrastructure-as-code scanning depth | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Patch-deadline clock, posture scores and auditor reports | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Security checklist supporting card-payment and health-data programs | Kept | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |

### Policies and standing checks

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Policy rules written in CEL with levels, a save-time check, tests and replay against past Flights | Replaced by CEL; one policy language with tests and replay | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Typed delivery policies that warn, require a Clearance or deny, with waivers | Improved: a CEL policy language replaces the retired policy language | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Optional rule type in an outside policy language, and import of such policies translated to CEL | Replaced by CEL policy checks | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy checks at save, start, image push, Launch, Clearance and merge | Improved: the policy language replaces a fixed rule list | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule catalog: library versions, required templates, step images, maximum timeout, forbidden secrets, tests and findings | Improved: rules are written as policy | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rules on bill of materials, deployed images, approvals by people other than the starter, refs, allowed failures and image push | Improved: rules are written as policy | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule requiring an approval step before a protected Launch | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy rule restricting which refs and events may Launch to production | Improved: fails closed on waivers, misspelled environments and tag pushers | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy hook on cache lint warnings | Improved: policy can block on lint warning codes | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Explain and fix text for a failing policy rule | Improved: policy language carries explanations | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy levels where a lower level can only add | Improved: a lower level only adds | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy modes of report and enforce, scoped by Project, pipeline, environment, branch and event | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies judged at Flight start, before a step, Launch or rollout promotion, and before an image push, recording policy, input, waivers and time | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gating before a Launch and before an image push, where a blocked Launch starts no verification and report mode changes nothing | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy decisions at Flight and step level recorded on the Flight, with inputs, reproducible and able to be replayed by identifier | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy fails closed when its source cannot be loaded, and an that cannot be loaded source cannot be waived | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies from Git pinned to a tag or commit, with versions and decisions as rows | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies are loaded so every server judges from the same policies, showing load time and fetch errors | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies set in server settings or from Git | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policies cannot be opted out of by a pipeline | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Time-limited waivers with role and expiry, audited and role-gated, with history | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A waiver records policy, rule or finding, environment, Flight, reason, who granted it and who revoked it and why | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A policy may refuse all waivers | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Waive one rule of one policy on a repository, list waivers and revoke a waiver, each recorded | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy tab on a Flight: each decision with point, verdict, rules passing, failing or waived, and evidence | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A waive form with reason and expiry shows whether the caller may waive | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy tab scope and revoke, and a banner when policy fails closed | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy settings page: policies set in the platform and from Git, a catalog of rules and recent verdicts | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy settings page lists waivers in force or all, with grant and revoke | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| List the rule catalog, policies in force with their sources and versions, and recent verdicts of visible Flights | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy list, run, grant and revoke from the command line | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Production-evidence policy report that can be enforced | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Policy contract that records CEL decisions, one contract instead of four approval places | Improved: one contract for every approval place | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Change control in the core: risk tier, approval, separation of duties and freeze windows for every operation | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Compliance profiles for common frameworks with evidence packs, and setup profiles with overrides and audit teaching | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Set-up questions that choose a security profile | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Every check the public workflow runs is blocking in the platform's own pipeline | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint rules such as a secret in a pipeline and an unpinned image shown as findings once | Improved: each finding is written once | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint baseline that an update cannot add findings to, refusing incomplete exemptions | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Pipeline lint notices a job that cannot fail on a pending step, and checks charts for the post-rollout job a guard depends on | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standing checks: server-injected inspection steps run in parallel with no secrets, so they run in restricted Flights | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A gate step combines standing check verdicts and can be required by name on a pull request | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standing scans on by default for every repository, changeable at each level; vulnerability, secret, license and language-practice checks | Improved: one visible page shows what is added from above | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks covering secrets, dependency vulnerabilities, reachability, static analysis, license and bill of materials | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks covering container files, misconfiguration, Kubernetes practice, shell, pipeline lint and image scan | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standard checks run through tool images pinned by digest, with each license noted | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Static analysis sets for common languages in the standing inspection | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Ecosystem detection from files that decides which checks apply | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Check states of off, advise or block; secret, vulnerability, code and configuration checks may block, while license, inventory and style never block unless asked | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards settings layered at installation, Organization, group, Project and repository file, with broader levels able to lock keys | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Read and replace standards settings at a level with optimistic versioning, a weaker value than a locked one refused with plain problems | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards settings page: coverage matrix, off switch with reason, gate selects, license lists and per-field locks | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards coverage across a level's repositories: whether policies are off, each check's state and open findings by severity | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A repository's effective standards profile: each check, the gate, license lists, exemptions, where every value comes from, locks and what was detected | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Show the repository's standards file as written with its problems, and the file the repository's own settings would make | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Project standards page: found ecosystems, checks table, gates and licenses, exemptions in force, settings file, findings backlog with export and trend | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Show the standards profile: every check with purpose, ecosystem, tool, license, image digest, default state, whether it can block, time budget and needs | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards model: check manifest, profile, floor locks and language profiles, with a profile per ecosystem and a Flight inspection verdict | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gate that blocks on new findings against the target branch by severity, with fail-on and require-fix | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A scan that found something but could not finish still blocks | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Incomplete-policy choice of pass or fail | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| License policy with allow and deny lists | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Ignore decisions with expiry, and accept or reopen decisions | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| A scan that cannot run is marked could-not-run with its exit code, counts as not run, and is never a pass | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Gate records for each Flight its verdict counts: accepted, blocked, new and existing findings, with a summary | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Daily history of standing-check verdicts | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Adapters turning shell-check, license and native JSON output into findings | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Standards service with prompt tests | Kept | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |

### Notifications

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Inbox and notification settings page with kinds, watches, quiet hours, digest and an email test | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| In-app inbox and mail notices for review requested and submitted, comment, mention, and pull request merged and closed | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notices for Flight failed and fixed, approval waiting, Launch finished and rolled back, release published and credential expiring | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Per-kind delivery in app, mail or off, with per-person preferences, a mute list and one-click unsubscribe | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Watch levels of all, participating or none, per repository or Flight | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Quiet hours with a time zone and an optional daily digest at a chosen hour | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Signed mute link in every notice opening a confirmation page, and a mail program's one-click unsubscribe muting one kind without a session | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Mail for a private repository carries no title, comment or code unless the installation allows private details | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Mail queue with attempts and next try, body emptied once sent or failed for good, and finished mail pruned after a retention time | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Show whether the installation's mail sender works, with messages waiting and the last error, and send a test message to the caller | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification channel for signed webhooks, signed when a secret is set | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification channel for chat channels | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification addresses and keys held only as secret references, never shown and stored in no table | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification rules by event, Project, environment and branch to outgoing webhooks and chat channels | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification events: approval requested, Flight failed, Launch succeeded, failed or rolled back, rollback needs review, a step waiting a long time and release published | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification events: release promoted or returned and freeze started | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Late-commit events produce notices | Improved: no skipped or doubled sends | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notifications recorded once per event and channel, sent once even with several servers, retried with attempts and next try | Improved: each notice is delivered once, with no event skipped | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Log of notifications sent or tried with channel, event, status, attempts and why a delivery failed, never storing addresses | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Approval and Flight notices announced in chat with approve and reject replies, and signed one-tap Clearance links on chat and phone channels | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Expiring-credential notices | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Outgoing webhooks panel with a delivery log | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Outbound notifications on trigger events, tied to the triggers page | Kept | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification text computed from Flight data | Replaced by CEL expressions over Flight data | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| One event vocabulary for notifications, triggers and the API | Improved: one vocabulary | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |
| Notification rules match only within their own Organization | Improved: rules are walled per Organization | [Delivery: Notifications](../../architecture/pipelines/delivery.md#notifications) | Planned |

### Insights and metrics

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Home page as a per-person grid of widgets, reordered by drag or keyboard, with size and settings per widget, and role defaults | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home role layouts edited by administrators, and layouts shared to a Project to copy or follow | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home switch of Mine, My groups and Everything with a period, filtered on the server | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Home header sentence counting what needs a person and which Clearances wait | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Row actions inside widgets: cancel, clear, hold, re-run failed, roll back, snooze and set aside, with confirm and undo | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Widgets that declare the level they apply at, such as Project, environment, repository or pipeline | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Card for hosted repositories with no pipeline, offering to add one | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Setup checklist widget showing the next setup step | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Needs-attention list and running-now list, with snooze, set aside and bring back, and an activity feed | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Custom widgets as list, number, chart or table | Improved: widgets are defined as data | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery metric tiles with a rating band and a trend | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Four delivery measures: deployment frequency, lead time, change failure rate and time to restore, computed per change from commit time | Improved: lead time from stored commit time, with one failure definition | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights pages for Project, group and installation with period, branch filter, glance tiles, success rate and duration | Improved: correct buckets and units, with numbers verified against the data | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights show median and tail duration, queue wait, test failure rate and slowest and flakiest steps | Improved: correct buckets and units, with numbers verified against the data | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights measures: Flight outcomes, success rate, first-time success, working time versus wall-clock, waiting for people and waiting for a Station | Improved: waiting time is separated from run time | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights measures: Station time lost to failures, step failure rate and cost, flaky steps, test results, Clearance coverage and self-approved share | Improved: waiting time is separated from run time | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights widgets for measure, findings, outcomes, duration band, time split, failing ranked, flaky, tests and Clearance coverage | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights widgets by environment and by group, with click-through to the underlying list | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights bucketed in the Organization time zone with a previous period and enough-data flags | Improved: no data is shown as no data, not zero | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights numbers over a period for a repository, a Project or everything visible, with team or mine views | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights export as CSV, copy chart as image and a table of numbers | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Insights and delivery metrics read from roll-ups rather than raw Flights, with no cap on history | Improved: roll-ups | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Release report of what shipped and the four delivery measures over a period, as self-contained HTML or JSON | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Release report shows when each release reached each environment, lead time from merge, failures and returns | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Delivery health view from push to feedback, merge and production, with failure rate and recovery time | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Value-stream view from event timings | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cloud cost per Flight, step and environment | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cost and time insight per step | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Cost transparency with no per-minute surprises | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Breakdown of where Flight time goes, profiling and comparison with free hosted runners | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace export of Flights over HTTP as JSON, off by default | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace identifier derived from the Flight identifier | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace context headers following a standard format | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Trace attribute allow-list that cannot carry secrets | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Metrics covering queue, Flights, steps, Stations, cache, deploys, approvals, database and sign-ins, exported in a standard format | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Disk free and total metrics | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Metrics listener never open without a token | Improved: a token is required | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Git metrics that count Station clones and SSH correctly | Improved: counted correctly | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Pipeline observability: queue depth, leases and readiness gauges per server | Improved: gauges per cell, readiness not failing on a slow database, and alert rules shipped | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Server in-flight limit answering busy with a retry hint | Improved: the limit is a visible setting | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Profiling hooks on server and Station behind a token | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Standing performance programme with published budgets, scale limits, load tests, queue and lease metrics and alert rules | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Roll-ups of Insights and fleet views across cells for the operator | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Dashboard views that never disagree, nothing stays stuck, and empty pages say why | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |
| Hosting price list and support tooling for the hosted service | Kept | [Delivery: Insights and metrics](../../architecture/pipelines/delivery.md#insights-and-metrics) | Planned |

### AI assistance

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| AI is off until an Organization turns it on, and its controls are hidden unless a model is configured | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Explain a failed step with a model from its redacted log tail, failed tests and findings | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An explanation is kept with the Flight, recording who asked, the model, tokens, cost and text | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Errored tests reach the AI failure explanation | Improved: errors are included | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Explain, draft a pipeline and summarize a release in the product | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| MCP tool that diagnoses a failed Flight | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step with a model, instructions, prompt, inputs from outputs or artifacts, JSON schema, token and temperature limits and a timeout | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step outputs of text, model, token counts and schema properties, with the response kept as an artifact | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI step answer validated against a JSON schema, and treated as untrusted data | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An AI step is queued only if its model allows the repository, the Flight may read secrets and quotas allow | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| An AI step runs on a Station with the AI feature | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI sends nothing unless an operator lists a model with provider, endpoint, key as a secret reference and allowed Projects | Improved: the key is resolved on the Station, never at the server | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| A listed model carries input and token limits, a timeout, calls per Flight and tokens per day | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI mode of a Station calls models with keys from the Station's own secret stores | Improved: the key is resolved on the Station from a reference | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| The AI step key never enters the step container | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| List configured models the caller may use with limits and use, never endpoints or keys | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Two model provider kinds: a hosted API and a compatible local server with no key | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI usage budgets per Project, model and day, with calls per Flight and tokens per day, recorded per provider with calls, tokens and cost | Improved: a budget refuses further calls when spent | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Models trained on the platform's own data and run locally | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI per-call ledger with immutable model versions and eval results | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Agent-based CI that boots its own automation under lease, with MCP and autonomy levels with a kill switch | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| AI model gateway with provider choice and usage limits | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
| Tracker connections with a planner agent, with server-enforced refusals for agents | Kept | [Delivery: AI assistance](../../architecture/pipelines/delivery.md#ai-assistance) | Planned |
