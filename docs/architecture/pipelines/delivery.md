---
title: "Delivery"
level: architecture
status: next
question: "How do triggers start Flights, and how do Clearances, environments, Launches, reports, scans and policies govern what reaches production?"
---

# Delivery

**Question.** How do triggers start Flights, and how do Clearances, environments, Launches, reports, scans and policies govern what reaches production?

Nothing on this page is built. It is the specification that the trigger intake and the delivery modules are written against. Every invariant on it is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository.

**Up:** [Pipelines](index.md)  
**Down:** [Pipeline definition](definition.md) · [Protected pipeline definitions](../../concepts/protected-pipeline-definitions.md) · [Records](../../concepts/next/records.md)

## Problem and scope

Building is half of delivery. The other half decides when a Flight starts, who must agree before something proceeds, where a built version goes, how its health is judged, and what evidence is kept. A **Launch** is a deployment of a built version to an environment. A **Clearance** is an approval the platform requires before a Flight step, a Launch or a change to a protected definition proceeds. An **environment** is a named target with its own rules, lock and history.

In scope: triggers, event sources, schedules, status back to Git hosts, Clearances, environments, Launches, verification and rollback, releases and change records, infrastructure-as-code state, test reports, security scans and findings, policies and standing checks, notifications, insights and AI assistance. Delivery is steps, not modes: a Launch tool is something a step does.

| Who | What they get |
|---|---|
| One developer | A push starts a Flight; Clearances default to self-approval, recorded; one environment named `production` with no lock policy beyond one Launch at a time; test results and scan findings shown on the Flight. |
| An enterprise | Separation of duties, quorum, change windows and freezes, protected environments whose checks authors cannot remove, standing checks injected into every Flight, policies on save and on run, approvals from chat, verification with automatic rollback. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| DLV-1 | Every trigger event yields, for each pipeline it could start, one Flight or one recorded reason it did not. | One event record per delivery; reason codes. | A filtered push records the filter that refused it. | Planned |
| DLV-2 | Deliveries are deduplicated by their delivery id; a repeated delivery starts nothing new. | Unique delivery key per source. | Deliver the same webhook twice. | Planned |
| DLV-3 | A schedule fires at its time. If no slot is free the Flight queues; a firing is never dropped; a late start records why. | Due-time rows with a next-fire index. | Stop every server across a fire time; on restart the Flight starts and records the delay. | Planned |
| DLV-4 | A Clearance is decided only by a principal its rule allows. Where separation of duties is on, the person who started the Flight or authored the change cannot clear it. A solo developer's self-approval is the default and is recorded as such. | Change control evaluated by the core for the operation. | The author approves under separation of duties and is refused. | Planned |
| DLV-5 | A quorum of N needs N distinct approvers; any allowed person may reject, which ends the wait. | Distinct principal check. | One person approves twice; the count stays one. | Planned |
| DLV-6 | Abort, return and rollback are never blocked by a policy, a lock, a freeze or a Clearance requirement. | The delivery paths skip those gates for these actions and record them. | Roll back during a freeze. | Planned |
| DLV-7 | An environment lock admits one Launch per environment and service at a time. | A unique lock row. | Two Launches at once: one waits. | Planned |
| DLV-8 | A Launch outside its window or inside a freeze waits; an emergency Launch proceeds only with a recorded reason and is reviewed afterwards. | Window and freeze checks on the Launch. | Launch in a freeze without a reason is held. | Planned |
| DLV-9 | In verification, a model may only make a verdict worse, never better. | The statistical verdict is computed first; a model input can only lower it. | A model says pass on a failing window; the verdict stays fail. | Planned |
| DLV-10 | A scan that could not run counts as "not run", never as passed. Missing data is never a pass in a policy. | Three-valued results. | Remove the scanner; the gate reports not run and blocks where required. | Planned |
| DLV-11 | A quarantined flaky test has an owner and an expiry; after the expiry it fails Flights again. | Quarantine rows with both columns not null. | An expired entry stops masking its failure. | Planned |
| DLV-12 | Status written back to a Git host is one status per pipeline and per failed step, and at most one comment per pull request, edited in place. | Write-back keyed by commit and pipeline. | Five Flights on one pull request leave one comment. | Planned |
| DLV-13 | An approval given in chat is a Clearance with the same rules and the same record as one given on the page. | Chat replies go through the same operation. | A chat approval by a person the rule refuses is refused. | Planned |
| DLV-14 | Notification channels hold references for their addresses and secrets; a notification never carries a secret value. | Reference types. | Search sent notifications for a known value. | Planned |
| DLV-15 | Infrastructure state is sealed at rest, locked while a plan or apply holds it, and a stale holder's write is refused by its fence. | State objects with a lock and fence. | A second apply during the first is refused. | Planned |
| DLV-16 | Standing checks added by the Organization are shown in the plan and cannot be removed by the change they judge. | The server adds them after expansion; the definition cannot address them. | A change that deletes the check from its file still runs it. | Planned |
| DLV-17 | A required input, an environment's checks and a protected definition's Clearance are evaluated with resolved values, on every path that reaches production (page, API, Git, MCP, command line). | One evaluation in the core operation. | Each path is tried; each is checked. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Trigger intake | `modules/pipelines/triggers` | Push, pull request, tag, manual, API, named webhooks, result triggers; event record and replay. |
| Event sources | `modules/pipelines/sources` | Schedules, inbound webhooks, queues and streams read by a Station. |
| Git connection | `modules/gitconnect` | Webhooks from outside hosts, status and comment write-back through a Station. |
| Launches | `modules/launches` | Environments, locks, windows, Launches, verification, rollback, releases, change records. |
| Test reports | `modules/pipelines` | Test results, flaky tests, steps divided by the times of their tests (built); coverage, the debrief (planned). They belong to a step attempt and go with it, so they are not a module of their own. |
| Findings | `modules/findings` | Scan results, bills of materials, provenance, policies, standing checks. |
| Change control | `kernel/records` | Risk tier, Clearance, separation of duties, freeze, evaluated by the core. |

```mermaid
%% alt: Events from Git hosts, schedules and sources reach the intake, which starts Flights or records why not; Launch steps pass change control and environment locks before a deployment Station acts.
flowchart LR
  EV["push, pull request, webhook, schedule, source"]
  IN["trigger intake"]
  FL["Flight"]
  CC["change control: Clearance, freeze, separation of duties"]
  ENV["environment lock and checks"]
  DS["deployment Station"]
  EV -- "event with delivery id" --> IN
  IN -- "start, or a recorded reason" --> FL
  FL -- "Launch step" --> CC
  CC -- "cleared" --> ENV
  ENV -- "lock held" --> DS
```

*Figure: a Launch reaches a deployment Station only after change control and the environment's lock, and rollback skips both.*

## Mechanism

### Triggers

| Trigger | Keys | Notes |
|---|---|---|
| Push | `on.push.branches`, `on.push.tags`, `paths`, `paths_ignore` | Acts on the tip of each moved ref; a deletion starts nothing; skip markers in the tip commit's subject skip push Flights. |
| Pull request | `on.pull_request`, `into`, `paths`, `paths_ignore` | Runs if the pipeline file of the target branch has `on.pull_request` (PIPE-9); the file of the change runs besides when the change touches it, and counts for nothing. No Flight of it is given a secret. |
| Manual, API, MCP | inputs | The same checks on every path. |
| Named webhook | `on.webhook[].name`, `ref`, `inputs` (body paths to inputs) | Authentication is set in the platform, never in the repository; bearer or signed body, a time window, an idempotency key. |
| Result trigger | a CEL filter over the finished Flight, an allow-list of pipelines | One pipeline's finish starts another. |
| Merge queue | the queue's candidate commit | See [merge queue](../git/review.md#merge-queue). |

#### How a push starts a Flight

A push is a signal of the Git module (`git.ref_updated`, one for each ref the push moved), sent in the unit that records the push's entry, so a push and its signal exist together or not at all. The signal's id is made from the push and the ref, never from the move, so a tag deleted and made again at the same commit, or a branch that goes from A to B to A to B, starts a Flight each time. It carries who pushed and which permissions the door found that they hold (`pipelines.run`).

The pipelines module subscribes with a job that queues, for each live pipeline (not archived) linked to the repository by its `repository_id`, a job of its own that starts that pipeline's Flight, so each is started in a unit of its own, is retried alone and none stalls another. A push from before the pipeline was linked starts nothing. That is told by number, not by clock: the Git module numbers the pushes of an Organization, a link keeps the number of the last one at that moment (`linked_push_order`, asked with the lookup `git.repository`), and only a push with a larger number starts the pipeline, however late its signal arrives. A pipeline linked anew counts from its new link. A pipeline an earlier release linked has no number, and every push starts it. The Flight runs as the one who pushed, and starts only if they hold `pipelines.run`: the right to push is not the right to run what a pushed file names, secrets included. A push by one who does not is skipped and recorded once for the pipeline and the push (`pipelines.trigger_decided`, reason `pusher_may_not_run`), however often the job is delivered. The Flight is started once however often the signal is delivered. A ref that is neither a branch nor a tag, and a ref the push deleted, start nothing; a pipeline that names no pool starts nothing and records why.

Flights that wait for their definition after a push are not open Flights, so pushes the file does not want cannot crowd out the pushes it does: they have a cap of their own for the repository (`max_waiting_pushes`), a newer push to the same ref replaces an older one that still waits (the older ends canceled with the cause `superseded`), where newer is by the number the push was given in its Organization, taken in the unit that recorded the push and so never by a clock of a server, so the order the jobs arrive in does not matter: a push that is older than one that waits is skipped and says so. A start that finds the cap or the pipeline's open Flights at its limit takes no Flight number and is queued again, after a wait that grows to five minutes, for `push_retry_hours`; a wait at a limit uses none of the attempts the job has for failures. A start that is held ends no older Flight: the one that waits keeps its place until the newer push can take it. A held start of a branch or a pull request is skipped (`superseded`) when a newer push to it started a Flight in the meantime, open or ended, that the file wanted and nobody canceled, so that an old commit does not run after a newer one; a tag's push is not. After that time it is given up and the skip is recorded with the reason `gave_up`. Flights that end `not_triggered` or `superseded` are left out of the default list of Flights; `include_skipped=true` lists them. A pipeline is linked only to a repository of its Organization that exists and that the actor may read (`git.read`, asked through the module's authorizer), by exactly the address the server writes for it (its `-git-public-url`, then the Organization and the name; a server that does not know its address links nothing), and with the repository's own default branch. A pipeline that is made, or moved, with such an address and neither a link nor a credential is linked by the server itself on the same terms, and refused with the reason when the address leads to no repository the actor may read, since no Station could read it. It is unlinked, with a recorded reason, when the repository is removed for good.

The definition of a pipeline is in its repository, so the push cannot be weighed against `on.push` until a Station has read it. The Flight waits for the Station like any other; the Station is told to read at the pushed commit, and the Flight must be planned from that commit. When the definition is read, `on.push` decides: a branch push is wanted when the file lists no branch and no tag, or lists a pattern the branch matches; a tag push, when a listed tag pattern matches. On a branch, `paths` need one changed path to match, and `paths_ignore` need one changed path that does not. A push that is not wanted ends the Flight canceled with the cause `not_triggered`; either way one `pipelines.trigger_decided` entry records the decision and its reason in words. When the file cannot be read at all, the definition of the pipeline's newest planned Flight decides instead: a push to a ref that one does not run on ends `not_triggered` and is no failure. Patterns are the definition's own: see [patterns of a trigger](definition.md#patterns-of-a-trigger).

The paths a push changed are read by the Git server when the ref moves (`git diff-tree` between the old and the new commit, at most `MaxChangedPaths` files and `MaxChangedBytes` of names for a ref, within `ChangedPathsTimeout` for the push). A ref the push made, or a list past a limit, is told as unknown, never as the part that was read; a filter on paths takes an unknown list as matching every path, which starts the Flight and says so in the reason.

Tiers are the author's choice and a starter's default: a branch push runs the affected steps (path rules against each step's last covered commit); a pull request runs everything on the branch merged with the target; the target does not run again for a tree that was already tested.

#### How a pull request starts a Flight

A run of a pull request tests what the target branch will hold, not the change alone. When a pull request is opened or reopened, and at each push to its branch, the Git module merges the change with the target, keeps the merge under `refs/launchway/pull/<number>/merge`, a ref nobody can push to, and says so in a signal (`git.pull_request_test_merge`): the pull request's number, the commit merged, the target branch and its commit, the merge, the paths the pull request changes, and who acted, with the permissions they hold. A change that has conflicts makes no merge and so no signal and no Flight; the pull request names the conflict. A server that cannot make the merge now (it is making as many as it will, or the server that has the repository does not answer) puts it off, at no cost of an attempt, after a wait that grows to five minutes; after a day it says so in the entries (`git.pull_test_ended`) and leaves it. These merges leave one of the places for commits free, so a person's merge is not refused for them.

The pipelines module starts a Flight of each live pipeline linked to the repository, as for a push, with `flight.event` `pull_request`. The Station reads the definition at the target's commit (PIPE-9), the planner decides by its `on.pull_request`, and the steps check out the merge. The Flight names no branch, and no step is given a secret (`secrets_withheld`: `pull_request`), nor is any in a repeat of it, in a later attempt or in a clean-up step. This follows from what kind of run it is and from nothing else: no grant and no pattern of refs changes it. The Station is not given the credential the pipeline names to clone with either, but one of the run's own that reads this repository alone. A Flight cannot be started by hand at the ref of a pull request. The ref the merge is kept under orders the Flights of one pull request by its revisions, so a newer revision replaces an older Flight as a newer push to a branch does, `supersede` included. The Flight keeps the commit of the target it was merged with: when the target moves on, the result is old, and nothing starts again by itself: `gitTestPullRequest` asks for a new merge and new Flights.

A change that touches the pipeline file starts a **second Flight**, marked `proposed`, that reads the file of the change. So does one whose paths are not known. It is given no secret either. Its result is shown beside the other and satisfies no required check, so a change cannot loosen its own test by its pipeline file, and its author still sees whether the new file works. In a repository whose target has no pipeline file yet, this is the only Flight; the file counts once the pull request is merged. Each Flight tells the pull request what it came to when it starts and when it ends (`git.pull_check`), with its steps at the end ([Required checks](../git/review.md#built-so-far)).

What this does not protect: the **scripts** a file calls come from the merge, so from the change. A step that runs `./scripts/test.sh` runs the script as the change has it, and a change that empties the script passes. A reviewer reads such a script as they read the pipeline file; an owners rule on it is the place to ask for one.

When the target's file cannot be read (Git failed, the Station was refused, the server did not answer), the Flight fails and so does its check. It is never judged by a file that was read before.

**After an upgrade** from a release without pull request runs, none starts until no server of that release is left: such a server would have the pipeline file read at the change. The operator says so by running the [removing migrations](../../reference/run-the-server.md) after the rollout (`0045_contract_pull_secrets.sql` and `0046_contract_validate_pull_secrets.sql`). A pull request opened or pushed to meanwhile waits and is looked at again every five minutes, so its test starts soon after. Do these in order:

1. Roll out the release, and run the removing migrations when every server is new.
2. Look at your pools. A pool whose list of starts is empty takes any start, and from now on that includes pull requests: **changes that nobody has merged or approved run on its Stations**, without secrets. Name the starts it takes (`push`, `manual`) where that is not wanted.
3. Only then name required checks in a rule of refs. A server of the older release does not know them and would merge without them.

### Event sources

Sources are schedules, inbound webhooks, object-store notifications, message brokers and streams. Brokers and streams are read by a Station, never by the server (PIPE-16). Each source has a CEL filter, a deduplication key, windows that group events, a replay of a past event, and a dry-run tester that shows what an event would start. Every event is kept with its decision (DLV-1).

### Schedules

`on.schedule[]` takes `cron` (five fields or a named period), `timezone` (daylight-saving gaps skipped, folds fired once), `ref` and `inputs`. Schedules are read from the default branch's definition. They fire on time and queue when there is no slot (DLV-3). Jitter and coalescing are not policy.

### Status back to Git hosts

For a hosted repository, Flights are checks of the pull request, which is built. For an outside host, the connection writes a commit status per pipeline and per failed step, one pull-request comment edited in place, and releases, through a Station (DLV-12). Outside tools may post results that a branch rule can require (see [required checks](../git/review.md#required-checks)). A badge shows a pipeline's or a release's status.

### Clearances

| Part | Design |
|---|---|
| Rule | `approvers` (groups, people, count), a message, a timeout and, for a Launch, the linked deployment. |
| Defaults | A solo developer may clear their own work, recorded (DLV-4). Setup asks once whether to require separation of duties. |
| Quorum | Distinct approvers (DLV-5); rejection by any allowed person. |
| Expiry | "Nobody decided within the time" rejects; an input step may take its defaults instead. |
| Where | The Flight page, the approvals list, the API, MCP, and chat replies (DLV-13). |
| Change Clearance | A change record with a risk tier needs its Clearance before the Launch; standard changes that match a CEL rule are pre-cleared. |
| Re-run | A Clearance before the re-run's start is kept with its approvers; one after it is asked again. |

### Environments

An environment has a name, services, a lock per service (DLV-7) with a queue that takes the newest or all, a minimum number of approvals, windows and freezes (DLV-8), checks that live on the environment so pipeline authors cannot remove them, and a history of what ran there and its state. Preview environments for pull requests have an address shown on the pull request and are removed when it closes.

### Launches

A `deploy` step records the version, the service and the address, takes the environment lock, and hands the work to a deployment Station of a pool that serves the target. Kinds of work a deployment Station does:

| Work | Design |
|---|---|
| GitOps write-back | Commit the new version into a configuration repository (image tag, digest, or a path in a YAML file), directly or by pull request; the write is judged by the same branch rules as any writer (see [GIT-6](../git/index.md#invariants)). |
| Sync and watch | Ask the GitOps controller to sync (automatic, always or never; selected resources; prune), respect its windows, watch application and rollout health, and report phases. |
| Progressive rollout | Watch, promote, promote fully, abort or retry, applied only if the rollout is still in the expected state. |
| Fleet delivery | Hosts over SSH in rolling batches or weighted traffic steps, drained from the load balancer, with health checks and return to the previous version on failure. |
| Configuration delivery | Owned configuration objects with a restart on change and a drift report. |
| Inspection | Read the object tree, manifests and logs (masked); pause, resume, restart, scale within a bound; recorded shell, port-forward and debug sessions. |

A Launch ends as `deployed`, `failed`, `rolled_back`, `rollback_failed` or `abandoned`. "Abort on cancel" aborts it when its Flight is canceled.

### Verification and rollback

A `verify` step watches metrics, logs and checks from connected sources for a window, compares with earlier passing verifications, and gives `pass`, `fail` or `inconclusive` by statistics; log lines are clustered and new clusters flagged; a model may lower the verdict (DLV-9). On failure it fails, aborts or rolls back; on inconclusive it fails, passes or waits for a person. A `rollback` step reverts a Launch when a guarding step did not succeed; rollback is never blocked (DLV-6). Promotion carries one built artifact from environment to environment, each with its recorded verification, for containers and for virtual machines.

### Releases and change

A release names versions of services, is cut from a Flight, notes its changes, and is published to connected hosts. A change record links a Launch to its risk tier, Clearance and outcome. Feature toggles are served to running applications through a standard evaluation protocol, with targeting rules and a history. A dependency updater proposes update pull requests with a preview of which pipelines they affect.

### Infrastructure as code

The platform stores infrastructure-as-code state with locks and fencing over the standard HTTP state protocol (DLV-15), sealed and classified as secret. Plan output is parsed into a report of what would change, with a risk gate that fails closed. Configuration-management runs report changed, failed and unreachable hosts.

### Test reports

`reports.tests` reads the common XML test report formats and structured test output; `reports.coverage` reads the common coverage formats, with a floor that fails the step. The platform keeps each test's history, detects flaky tests by a rule, keeps a quarantine file with owner and expiry (DLV-11), plans shards by recorded timings, offers failed-tests-only re-runs, exports results, and keeps one pull-request comment up to date. Attachments are kept as artifacts.

What is built: `reports.tests` names files of the workspace. When the commands of the step have ended, passed or failed, the Station reads them itself, outside the step's container: JUnit XML in its dialects, `go test -json`, Cucumber, Karate, Playwright, mochawesome, TestNG, NUnit, xUnit.net, TRX, TAP, Robot Framework and CTRF, told apart by their content. It hides the values of the step's secrets, sends the counts and at most 500 tests that did not simply pass with the result of the step, and writes the list of every test as one stored object. What a report says never changes the outcome of the step: its commands decide that. A file that cannot be read is a problem of the report, and a step that names results and wrote none says so on the Flight.

The server counts nothing again and trusts nothing: counts that do not add up are refused, and text is cut and cleaned. It keeps one row of counts for each attempt and one row for each test that failed, could not run, or passed only when its tool tried it again, so the rows grow with what goes wrong and not with every run. The message of a test is the output of the customer's code and is sealed under the Organization's key. A test that failed is **flaky** when another run of the same step at the same commit says that it did not fail there, whichever came first. Such a run has to name every test that did not succeed, to have run at least as many tests and to have skipped no more: a test that was merely left out proves nothing.

Four reads show them: the reports of a Flight, its tests that failed, the failures of a pipeline (all, one test by its key, by a text, or only the flaky ones), and the download of the full list, which the ledger records. The same reports time the items of a [divided step](../../reference/pipeline-file.md#split): the Station matches each item with the package, file or suite of the tests and sends how long it took, and the next Flight deals the items by it. Not built: coverage, quarantine, running only the failed tests again, the comment on the pull request, attachments, and counting how often a test ran without failing.

### Security scans and findings

`reports.findings` reads the standard static-analysis result format; `reports.sbom` reads a standard bill-of-materials format; the `image` step scans before push. Findings are deduplicated across Flights, shown on the diff of a pull request, assigned and tracked to a fix. Provenance and signatures are made with no setup and verified at Launch. The scanner images and their databases are pulled in, scanned and stored by the platform (STN-14).

### Policies and standing checks

An Organization may require **standing checks**: security and quality steps the server adds to every Flight of the Projects it names, plus a gate that combines their verdicts (DLV-16). Policies are CEL rules evaluated on save, on start and before a step or a Launch proceeds, with resolved values (DLV-17), and with an evaluate-only mode that records what would be blocked. A policy never blocks rollback (DLV-6). Protected definitions are on [protected pipeline definitions](../../concepts/protected-pipeline-definitions.md).

### Notifications

Rules select events (Flight finished, failed, waiting for a Clearance, Launch outcome, finding) and send them to channels: signed webhooks, e-mail, the inbox, and chat channels with approve and reject replies (DLV-13). A person sets channels per kind, watch levels, quiet hours and a daily digest.

### Insights and metrics

Duration, success rate, queue time, step usage, flaky tests, the four delivery metrics, and an attention list of what needs a person. They are read from rollups, never from a scan of all Flights. Metrics are exported in a standard format.

### AI assistance

An `ai` step makes one model call with typed outputs, with the key from the Station's own secret store. The platform can explain a failed step and propose a fix as a pull request. AI is off until an Organization turns it on, with a budget that refuses when spent; agents act as principals with their own identity and limits.

## Data model

```mermaid
%% alt: An environment has locks, windows and Launches; a Launch belongs to a Flight step and may have verifications and a rollback; all tables are walled.
erDiagram
  ENVIRONMENTS ||--o{ ENVIRONMENT_LOCKS : "one per service"
  ENVIRONMENTS ||--o{ LAUNCHES : "history"
  LAUNCHES ||--o{ VERIFICATIONS : "windows"
  LAUNCHES ||--o| CHANGE_RECORDS : "risk and Clearance"
  FLIGHTS ||--o{ LAUNCHES : "made by a step"
```

*Figure: a Launch always names the Flight step that made it, so every version in an environment traces back to a commit.*

| Planned schema | Tables |
|---|---|
| `launches` | `environments`, `environment_locks`, `windows`, `launches`, `verifications`, `change_records`, `releases`, `toggles` |
| `pipelines` | `events`, `event_dedupe`, `schedules` (with `next_fire_at`), `result_triggers` |
| `pipelines`, for tests | `quarantine`, `coverage` (`test_reports` and `test_failures` are built) |
| `findings` | `findings`, `sboms`, `policies`, `policy_decisions` |

## Failure modes

| Situation | What happens |
|---|---|
| No deployment Station picks up a Launch | It waits with the reason up to a visible pickup time, then fails with cause `no_station`. |
| The GitOps controller refuses to sync in its window | The step waits or fails as `sync.windows` says; windows are never overridden. |
| A verification source is unreachable | The interval is inconclusive, never a pass (DLV-10). |
| A schedule's server set is down at fire time | The schedule fires on recovery and records the delay (DLV-3). |

## Limits

| Limit | Planned default |
|---|---|
| Schedules per pipeline | 20 |
| Named webhooks per pipeline | 20 |
| Approvers needed | 1 to 5 |
| Clearance timeout | 24 hours, at most 30 days |
| Verification window | 10 minutes, at most 6 hours |
| HTML reports per step | 5 |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Rollback is never blocked. | Freezes and policies that block every action. | A freeze that stops a rollback makes an outage longer. | A rollback in a freeze is recorded and reviewed, not prevented. |
| Statistics decide verification. | A model decides. | A model may be wrong in either direction; a false pass reaches users. | A model can only add caution. |
| Write-back through a Station. | The server calls outside hosts. | The server does not reach the customer's systems. | A connection needs a Station that can reach its host. |

## Verification

Not built. Each delivery module carries its wall suite and integration tests for its invariants; DLV-6 is held by a test that tries every blocking mechanism against a rollback.

## Known limits

- A push is weighed against `on.push` only after a Station has read the definition, so a push the file does not want still costs a Flight number and a read of the file; the Flight ends canceled with the cause `not_triggered`. A pipeline is linked to a hosted repository by its id with no check that the repository exists: a link to none never matches a push.
- The changed paths of a push are read at receive time and kept on the Flight; a push that made its ref has none, and the event is signaled as unknown rather than read against the empty tree.

Package stores for every protocol, the platform's own container registry, and intake of upstream images are specified on [Shared library](../library/index.md#native-library) and the [roadmap](../../roadmap.md), not here.
