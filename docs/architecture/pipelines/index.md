---
title: "Pipelines"
level: architecture
status: next
question: "How is a pipeline planned, run and recorded, from the start of a Flight to its last step?"
---

# Pipelines

**In short.** The server will read a pipeline file at the Flight's commit, plan it within visible limits, and write the Flight, its step attempts, the queued steps and the ledger entry in one transaction. Stations will claim steps under a lease and a fence, so a result counts only from the live claimant. Every wait, retry, cancel and re-run will be a recorded state with a reason, and a re-run will reuse the recorded commit, definition, library versions and image digests.

::: warning Building
Built: the pipeline record, and the start of a Flight. A signed-in person who holds `pipelines.run` starts a Flight of a pipeline at a ref, and reads it, lists the Flights of a pipeline and lists the steps of a Flight, a page at a time. These routes answer to person sessions now. Tokens, for automated callers, come once bearer support lands, and the routes do not yet declare it, which is owed. The Flight is queued and says it waits for a Station of the pipeline's pool to read the definition; the work for that Station is queued with it. One package holds the statuses of a Flight and of a step attempt and every move between them. Built next: planning. A Station of the pool claims the Flight's plan work, reads where the definition lives (the repository address, the ref, the path, and the credential as a reference, never a value) and reports the commit and the text of the file to the module's own routes. The server checks the text under its limits, keeps it once by its hash, writes a row for each authored step, queues the steps that need nothing and moves the Flight to waiting for a Station; a definition that cannot be read or planned ends the Flight failed, with the problems and their lines and columns. A step is queued when every step it needs succeeded and its condition holds, and skipped, with the reason, when a need did not succeed or the condition is false; the Flight ends when every step has ended. A plan or step item the queue loses fails with the cause `station_lost`. A Station that holds a step item reads exactly what to run (the repository and commit, the clone options, the image, the commands, the environment, the secrets as references, the time limit and the files to keep), which marks the attempt running and starts the Flight, and reports how the step ended with the digest of the image it ran in. In the same transaction, under a lock on the Flight, the server records the end of the attempt, queues each step whose needs all succeeded, skips each step that can no longer run, and ends the Flight when every step has ended. A step that fails ends with the cause the Station reports: `script_exit`, `timeout`, `could_not_run`, `refused`, `secret_unavailable` or `other`. The Station's own side of this (reading the repository, running a step) is not built yet. Planned: everything else on this page, which is the specification the pipeline code is written against. A name in a code span that the data model table does not mark as built is the planned spelling of a key, a table or a message, not an identifier that exists in the repository.
:::

**Up:** [Pipelines](../../concepts/next/pipelines.md) · [Architecture](../index.md)  
**Down:** [Pipeline definition](definition.md) · [Pipeline execution](execution.md) · [Delivery](delivery.md) · [Using pipelines](../../guide/pipelines.md)

## Problem and scope

A **pipeline** is the set of steps a person defines to build, test and deliver the code of a repository. A **Flight** is one run of it. A **step** is a container image plus the commands run in it. The platform has to turn a definition that lives in Git into Flights that run on the customer's side, at a scale of a million pipelines and thousands of Flights at once, and keep a record of what ran.

In scope: where a definition comes from, planning, the life of a Flight and of each step attempt, waits and their reasons, retries, cancel and re-run, lanes and queues, history, the records each action leaves, and the interfaces (web, API, MCP, command line). The definition format is on [Pipeline definition](definition.md). The Station side (claiming, running a step, logs, files, caches, secrets) is on [Pipeline execution](execution.md). Triggers, Clearances, environments, Launches, reports, scans and policies are on [Delivery](delivery.md).

Out of scope: the Git host (on [Git hosting](../git/index.md)), the shared library (on [Shared library](../library/index.md)), and what a step's commands do. The platform runs what the Organization defines; see [your pipeline is yours](../../concepts/your-pipeline-is-yours.md).

The callers are people in the browser, the API and MCP clients, automated agents acting as principals, the trigger intake, and Stations.

### One developer and an enterprise

| Who | What they get |
|---|---|
| One developer | A starter definition chosen from the repository's files, no setup, a Station started from one command, self-approval on by default, every limit at a visible default. |
| An enterprise | The same definition format, with templates from the Organization's library, Organization rules, protected definitions, separation of duties on Clearances, pools of Stations per team, and quotas per Project. |

Nothing an enterprise adds changes the format a developer writes. An enterprise rule is a layer on top of the same pipeline.

## Invariants

Every invariant is planned, but for what its row says is built. The "Will be held by" column names the mechanism the code must use; the test column states the test that must fail when the property breaks.

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| PIPE-1 | A Flight runs the definition at the commit it was started for. The definition body is stored once by its content hash, and the Flight records the hash, the commit and every library version and image digest it used. | The planner reads the file at the commit; the hash is a column of the Flight. | Start a Flight, move the branch, check that every step ran the first commit's definition. | Planned |
| PIPE-2 | A definition lives in Git. A browser edit is a commit to the repository. No copy held outside Git starts a Flight, except a draft Flight, which never launches, publishes or writes a shared cache. | The planner accepts only a file read at a commit, or draft text marked as a draft. | Edit in the browser and check that a commit exists; start a draft and check that a Launch step is refused. | Planned |
| PIPE-3 | Planning is bounded. The planner refuses a definition whose expanded steps, matrix members, template depth or expression cost exceed the visible limits, before it writes a row. | Limits checked during expansion; CEL cost checked by [the expression language](../expressions.md). | A definition one over each limit is refused and no row is written. | Planned |
| PIPE-4 | Starting a Flight writes the Flight row, one attempt row for each planned step, the queued ready steps and the ledger entry in one transaction, or none of them. | One unit of work in the module; the kernel's check at commit. | A failure injected after each write leaves no Flight. | Planned |
| PIPE-5 | An event that starts no Flight, a Flight that waits, and a step that waits each carry a recorded reason that the API returns. | A reason column on every waiting state; one event record per trigger. | Each wait kind of [waits and reasons](#waits-and-reasons) returns its reason code. | Planned |
| PIPE-6 | A step's result counts only when it arrives with the live lease and fence of its attempt. | The kernel's fence (see [leases and fencing](../jobs/leases-and-fencing.md)). | A Station whose lease was taken reports and is refused. | Planned |
| PIPE-7 | A value reaches a step's commands only as an environment variable or a file. No input, output or expression result is pasted into the commands text. | The definition has no substitution syntax inside `run`. | A definition that places `${...}` text in `run` gets it verbatim, unexpanded. | Planned |
| PIPE-8 | A re-run uses the recorded commit, definition hash, library versions and image digests of the Flight it re-runs. | The re-run copies them from the earlier Flight. | Publish a new library tag, re-run, check that the old version ran. | Built for the commit, the definition and the images (`TestAFlightRunsAgainAtTheSameCommitInTheSameImages`); libraries are planned |
| PIPE-9 | A pull-request Flight takes its definition from the target branch. A cache written by a Flight of a change is never restored into a Flight of the target branch. | The planner reads the target branch for pull-request events; caches carry a trust scope. | A pull request that edits its own definition runs the target's; a cache it saves is absent from the next main Flight. | Building: the definition is the target's (`TestAPullRequestRunsTheMergeByTheTargetsDefinitionWithoutSecrets`), and a changed one runs beside it and counts for nothing (`TestAChangeOfThePipelineFileRunsBesideTheTargets`); caches are not built |
| PIPE-10 | Each Flight start, Flight finish, Clearance decision, secret use, cancel and Launch is an entry in the Organization's [ledger](../ledger/index.md), written in the transaction of the change. | The module's records declaration and the kernel's check at commit. | A change whose entry cannot be written does not happen. | Planned |
| PIPE-11 | Flights, steps, logs and files of one Organization cannot be read by another. | The [wall](../tenancy/wall.md) on every table; blob keys per Organization. | The wall suite over every pipeline table. | Planned |
| PIPE-12 | At most one Flight holds a lane key at a time. | A unique row per lane key. | Two Flights started at once for one key: one holds, one waits, is replaced or is skipped. | Planned |
| PIPE-13 | Supersede and lane replacement never cancel a Flight that holds an open Launch; the newer Flight waits. | The cancel path checks open Launches. | Supersede a Flight that is launching; it finishes. | Planned |
| PIPE-14 | A server never acts on a Flight whose definition needs a newer format than it understands. It shows the Flight and leaves it alone. | A minimum format version on the Flight row, in every claim and sweep filter. | An older server during a rolling upgrade does not advance a newer Flight. | Planned |
| PIPE-15 | A Flight that a Launch or a release refers to, or that a person kept, is never pruned. Pruning can show what it would remove before it removes anything. | A hold on the Flight's rows and objects. | Prune with a kept Flight present; it stays. | Planned |
| PIPE-16 | A server never reaches the customer's Git host. Only a Station reads a repository outside the platform. | The server has no outbound Git client; reading a definition is a Station task. | The server process with outbound network refused still plans a Flight of an outside repository. | Planned |
| PIPE-31 | A Flight that went on without a step that failed is never taken for a clean success. Whatever lets a change through on a Flight (a merge check, a deployment, a promotion) requires `status` `succeeded` and `allowed_failures` 0, unless its own rule names the steps that may fail. | Every Flight in the API, in a list or alone, carries `allowed_failures` always, and each step `failure_allowed`. | A gate built on a Flight with an allowed failure is refused. | Building: the fields are built (`TestTheAPIShowsAttemptsAndAllowedFailures`); no gate reads Flights yet |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Pipelines module | `modules/pipelines` | Pipelines, definitions, planning, Flights, step attempts, lanes, re-runs, history. |
| Stations module | `modules/stations` | Station pools, enrollment, claims, the Station's operations; see [Pipeline execution](execution.md). |
| Remote claim | `kernel/jobs` | A mode of the job queue in which a Station outside the server claims a job of a class and holds it for hours with fenced renewals. |
| Station and workload principals | `kernel/access` | A Station as a principal with its own key; a step attempt as a workload principal whose writes count only under its live lease. |
| Growing log objects | `kernel/blob` | A blob object of unknown final size, written in parts, readable before it is committed. |
| Secret references | `kernel/keys` | A reference type with no value field. |
| Partition upkeep | `kernel/data` | A job that adds and drops the monthly partitions of module tables. |
| The Station | `cmd/station` | The program on the customer's side. |
| Delivery modules | `modules/launches`, `modules/findings` | Clearances, environments and Launches; scans and policies. Test reports are part of `modules/pipelines`. See [Delivery](delivery.md). |

```mermaid
%% alt: The pipelines module plans and stores Flights through kernel parts, and the Station claims work and sends results back over its own signed session.
flowchart LR
  API["kernel/api"]
  PIPE["modules/pipelines"]
  STN["modules/stations"]
  JOBS["kernel/jobs (remote claim)"]
  BLOB["kernel/blob"]
  LED["kernel/records"]
  ACC["kernel/access"]
  ST["cmd/station"]
  API -- "startFlight, cancel, rerun" --> PIPE
  PIPE -- "enqueue ready steps" --> JOBS
  PIPE -- "ledger entries" --> LED
  STN -- "claim, renew, finish with fence" --> JOBS
  ST -- "signed requests, outbound only" --> STN
  STN -- "Station and workload identity" --> ACC
  ST -- "log parts, files" --> BLOB
```

*Figure: the server plans and records, the queue hands work to Stations by class, and every write a Station makes passes its identity and fence.*

## Mechanism

```mermaid
%% alt: A person starts a Flight; the server plans it in one transaction; a Station claims a step, runs it, streams log parts and finishes with its fence; the server advances the graph.
sequenceDiagram
  participant P as person or trigger
  participant S as server
  participant Q as queue
  participant T as Station
  participant B as object storage
  P->>S: startFlight(pipeline, ref)
  S->>S: plan: expand, check limits
  S->>Q: Flight, attempts, ready steps, entry (one transaction)
  T->>S: claim(class) signed
  S-->>T: step, lease, fence
  T->>T: resolve secret references, run image and commands
  T->>B: log parts while the step runs
  T->>S: finish(result, fence)
  S->>Q: attempt final, entry, next steps queued
```

*Figure: the Flight's state changes only in server transactions, and a Station's report changes it only while its fence is current.*

1. A person, a trigger or an agent calls `startFlight` with a pipeline and a ref. The call is idempotent by key.
2. The planner obtains the definition at the commit: from the platform's own storage for a repository it hosts, or from a Station task for a repository on an outside host (PIPE-16).
3. The planner expands templates from stored library versions, matrices and conditions, checks every limit and expression cost, and resolves no secret (PIPE-3).
4. In one transaction the server writes the Flight, one attempt per step, the queued ready steps and the ledger entry (PIPE-4).
5. A Station that advertised the step's class claims it with a signed request and receives the step, a lease and a fence ([Pipeline execution](execution.md#claiming-work)).
6. The Station resolves secret references locally, runs the step and writes log parts as it runs.
7. The Station reports the result with its fence. In one transaction the server records the attempt, writes the entry, queues the steps whose needs are now met and, when nothing is left, finishes the Flight.

### Planning

The planner is a pure function of the definition, the library versions, the trigger record and the Organization's rules. It produces a step graph with one node per step and matrix member, the skip decisions known at plan time, and the plan of each wait. The same function runs on the server, in the command line's offline `validate`, and for a "plan only" re-run, so a person can see what a Flight will do before it does it.

Each Flight gets a number from a counter row of its pipeline, not of its repository, so Flights of different pipelines never wait on one lock. The planner stores the definition body once by content hash.

### Flight lifecycle

```mermaid
%% alt: A Flight is queued, then running, then succeeded, failed or canceled; resume returns a failed or canceled Flight to running.
stateDiagram-v2
  [*] --> queued: startFlight
  queued --> running: first step claimed or waiting
  running --> succeeded: every step done, none failed
  running --> failed: a step failed and was not allowed to
  queued --> canceled: cancel, supersede, lane replace, timeout
  running --> canceled: cancel, supersede, lane replace, timeout
  failed --> running: resume
  canceled --> running: resume
  succeeded --> [*]
```

*Figure: a Flight has five statuses, and only resume leaves a final status.*

| Object | Statuses (planned) |
|---|---|
| Flight | `queued`, `running`, `succeeded`, `failed`, `canceled`. Shown beside the status: cancel requested and why, replaced by which Flight, lane state, queue hold, restriction, review of an emergency rollback. |
| Step attempt | `pending`, `queued`, `claimed`, `running`, `waiting`, `succeeded`, `failed`, `skipped`, `canceled`. |
| Skip kind | `condition`, `upstream`, `not_needed`, `superseded`, `paths`, `restricted`. |
| Failure cause | `exit`, `timeout`, `infrastructure`, with a structured cause shown to people (script exit, refused by the Station, Station lost, no Station, could not run, and the delivery causes on [Delivery](delivery.md)). |

A step attempt is one row. The current state of a step is its latest attempt. State lives in rows, never in an event log that is folded on read.

### Waits and reasons

Every way a Flight or a step can sit idle has a reason code and a sentence (PIPE-5).

| Wait | Reason shown |
|---|---|
| No Station of the class is connected | which pool and labels are needed, and which Stations of the pool exist |
| Stations busy | the position in the queue and the Stations serving the class |
| Retry pause | the cause and the time of the next attempt |
| Station capacity (quota or cluster full) | which limit the Station reported |
| Queue hold | the limit that held it (Project, pipeline, event kind, automation) or the operator who held it |
| Lane | the Flight that holds the lane |
| Matrix turn | how many members run and the bound |
| Clearance, input step | who may decide and the deadline |
| Environment lock, change Clearance, freeze or window | the holder, the change, the window |
| Restricted Flight | that a person must grant "run with secrets" |
| An event that started nothing | the filter, rule or limit that refused it, with replay |

### Retries, timeouts, cancel and re-run

| Action | Behavior |
|---|---|
| Retry | Built; see [Trying a step again](#trying-a-step-again). Doubling an automatic memory size once after an out-of-memory kill is planned. |
| Allowed failure | Built: with `on_failure: continue` a step that failed for good does not stop the Flight; see [Trying a step again](#trying-a-step-again). |
| Step timeout | Per attempt; enforced by the Station, which stops the step and reports `timeout`. |
| Flight timeout | Counts from creation (the setting `flight_timeout_hours`). A Flight that is open at its deadline is canceled by the platform, in the way a person cancels one, with the cause `deadline`. Leaving out the time spent waiting for a person, a lane or a hold, and an installation ceiling, are planned. |
| Cancel | Built; see [Canceling a Flight](#canceling-a-flight). Aborting open Launches with "abort on cancel" is planned. |
| Resume | A failed or canceled Flight runs its failed, canceled and upstream-skipped steps again in the same workspace while it is kept; succeeded steps keep their results. |
| Re-run | Built; see [Running a Flight again](#running-a-flight-again). Files between steps are reused; Clearances are planned. |
| Supersede | Built for pushes; see [Replacing older Flights](#replacing-older-flights). Built for pull requests too, by their revisions. Never canceling a Flight that holds a Launch (PIPE-13) is planned. |

#### Canceling a Flight

Anyone who may start Flights in the Organization (`pipelines.run`) may cancel one, with a reason of at most 200 characters or none. The Flight then says who canceled it, when, for what and why, and the ledger holds an entry of its own (`pipelines.flight_cancel_requested`) that says a reason was given and not what it says: the reason is a person's text and stays on the Flight.

- What no Station works on ends at once: steps that wait, steps in the queue, and the reading of the definition.
- A step that runs is stopped by its Station. The Station hears of it in the answer to its next renewal, asks the step to end (TERM), gives it 10 seconds, then ends it (KILL), and sends the log and the files there are. Until it has, the Flight is still `running` and has `stopping: true`, and so does the step. The request reaches every process of the step, in containers and in pods, and the step ends when the last of them has: a tool that cleans up after the TERM has its 10 seconds, also when the shell that started it is gone.
- A Station that answers and does not end its step within two minutes is not waited for: the step ends with the cause `station_silent`, and whatever the Station sends later is refused.
- A Station that does not answer cannot be told. It may run the step until its lease ends, so the Flight stays `stopping` until then, or until the Station answers, and the step says since when the Station is silent and until when it may run (`station_silent_since`, `may_run_until`). A person who knows that the machine is gone cancels again with `force: true`: the steps of silent Stations end at once, the ledger says who did it and until when they may still run (`pipelines.flight_stop_forced`), and the same step of a repeat waits for that time. A repeat of the same first Flight that starts while this one is stopping waits as well, until the Station answers or its lease ends. `force` is refused on a Flight that was not canceled, and while the Stations answer and no clean-up is left to stop.
- A Flight that is stopping does not count against the limit of open Flights, and holds up nothing but newer pushes to its own branch where the file says [`supersede`](#replacing-older-flights).
- A step that ended before it was asked to end keeps its result, also when the cancel was already asked for. One that ended after it was asked is `canceled`, with the exit code it ended with, also when that is 0: many tools end with 0 when they are stopped halfway, so 0 does not say that the work was done. A step that reached its timeout is treated the same, and is `failed` with the cause `timeout`. The Flight ends `canceled` when any step was; when none was, it ends as its steps did.
- The steps that run always (`when: always`) are the clean-up. A cancel does not stop them: once everything before them has stopped they run, with the secrets they always get, and are not `stopping`. They have 15 minutes from the cancel, or from the end of the lease of a Station that does not answer and may still run what they clean up after (`pipelines.clean_up_held` in the ledger); what is left of them is then stopped like any step. That time runs on while the server is down: when the server is down for more than about 13 minutes after a cancel, a clean-up that waited for a silent Station is dropped and does not run. A deadline and a newer push leave them the same time. The Flight ends `canceled` when they have ended. A Flight no Station began a step of has nothing to clean up: a cancel, or a newer push that replaces it while it waits, ends all its steps, so its clean-up never runs beside the older Flight it waited for. A person who cancels once more, or forces the end, stops the clean-up at once (`pipelines.clean_up_stopped`); a second cancel by a service account or an agent does not, since a program may only be repeating its request. The answer of a cancel and a read of the Flight say in `clean_up` until when it may run and how to stop it, on every surface.
- A second cancel by a person stops the clean-up, when there is one, and changes nothing else: it answers with who canceled first, and why. A Flight that has ended is not canceled (409, with how it ended).

How soon a running step hears of a cancel is how often its Station renews: every 10 seconds unless the operator sets `-station-renew-every`, between a second and a third of the lease. Each running step costs one renewal in that time, a short write: 10,000 running steps make 1,000 of them a second at 10 seconds, and 333 at 30.

#### Trying a step again

`retry` in a step gives it more attempts after a failure, with a pause (`wait`), a `backoff` that multiplies the pause each time (to an hour at most) and the causes that count (`on`). The [pipeline file reference](../../reference/pipeline-file.md) has the keys and which failure has which cause. Each attempt is a record of its own, with its log, its exit code and its cause, and runs in the image the first one ran in, by its digest.

- **When it is decided.** In the transaction that ends the attempt, under the lock of the Flight. The next attempt is written there: queued at once, or `pending` with the time in `due_at`, when a job queues it. The steps that need it wait meanwhile.
- **What ends it.** The attempts are used up; the cause is not among those named; the Flight was canceled and the step is not part of its clean-up; or the pause would end after the Flight's deadline, so the step fails now and not then.
- **A Station that is lost.** A step that a Station claimed and did not begin changed nothing: it goes back to the queue by itself, whatever the file says. A step that had begun may have changed something, and nobody knows how far it got. It is repeated only when `retry` names the cause `infrastructure` in `on`, which says that the step may be repeated; a plain `retry: 2` does not. Without that it fails, and the step's `explanation` says what happened, whether another attempt followed, and how to have it repeated.
- **An allowed failure.** With `on_failure: continue`, a step that failed after its last attempt counts as done: the steps that need it run, and the Flight can succeed. The step stays `failed` with `failure_allowed`, and the Flight counts them in `allowed_failures`. `status` alone then says `succeeded`, so a gate reads both: see PIPE-31. Do not use it for a security scan or another check that must hold: its failure would pass unless somebody looks. Running the failed steps again leaves them out and takes them over as they are; name such a step to run it again.

#### Steps for a failure, and steps that always run

`when: failed` is for a message or a report on a failure, `when: always` for a clean-up; the [pipeline file reference](../../reference/pipeline-file.md#when) says how they are written.

- **When they are decided.** When everything before them has ended, however far back. A step is skipped as soon as one of its needs did not succeed, while others may still run; a clean-up waits for those too.
- **What they change.** Nothing about the Flight: a failure stays a failure though the clean-up succeeded, and a clean-up that fails fails the Flight unless it has `on_failure: continue`.
- **Nothing failed.** A `when: failed` step is then skipped with the cause `nothing_failed`, which does not stop the steps after it.
- **Secrets.** They get theirs by the same grants and the same rule for the branch as every step, after a cancel too.
- **Run again.** They run again when anything before them does, and are decided anew: a repeat in which nothing fails skips the `failed` ones. Otherwise they are taken over like any step.

#### Running a Flight again

A Flight that ended can be run again by anyone who may start one. The repeat is a new Flight, with the next number, started by the person who asked, that names the first (`rerun_of`), as the first names its repeats. It has the first one's ref, commit, definition and event, so a condition on the event answers as before, and each step runs in the image it ran in, by its digest.

- **What runs.** All of it; `failed: true` for the steps that failed or were canceled; or `steps` by name. Every step that needs one of those runs too. The rest is taken over: the repeat shows how those steps ended, their log and their files, and the Flight they ran in. Only a step that succeeded, was skipped or failed with leave (`on_failure: continue`), and whose files are still there, can be taken over; otherwise the answer names the step to add. A step that ended with 0 after it was asked to stop is among the failed ones and runs again. Someone who knows that its work was done can name the steps to run without it: it is then taken over as `succeeded`, and its cause keeps what stopped it.
- **What would run.** `pipelinesPlanRerun` answers that for the same choice, and starts nothing. Its `notes` say in words what to know before, such as a step that ended with 0 after it was asked to stop.
- **Files.** What is taken over is stored once and goes when it would have gone anyway: each artifact says when (`expires_at`), and [files between steps](execution.md#files-between-steps) are kept for 7 days. The repeat is refused when they are gone, and names the step to add.
- **Secrets.** When a person who is signed in starts the repeat, the grants are those of now, wider or narrower than at the first run. When a token or an agent does, a grant made after the first run is left out (`secrets_withheld: granted_after_start`), and so is a ref or a source of the pipeline that was allowed after it (`allowed_after_start`). The ref must also hold the commit now: a branch holds the commits of its history, a tag only what it points at. If it does not, the repeat runs without secrets and says so (`secrets_withheld: commit_not_on_ref`), so that a commit removed from a protected branch does not get that branch's secrets by being run again. **For a rollback** this means that repeating an old Flight of a tag that has moved since, such as `latest`, runs without secrets. To roll back, push the tag back to the old commit, or run from a ref of that commit's own, such as its version tag. Repeating the old Flight itself gives it secrets again only when the very same tag object is pushed back: a tag with a message that is made anew is another object. If the Git server does not answer, nothing is started. It is asked again when a Station reads a step that would get a secret, so a commit that is taken off while the repeat runs gets none from then on.
- **What cannot be repeated.** A Flight that is open, one its definition did not want (`not_triggered`), and one that ended before its commit was known: start a new Flight on the ref. One that ended before its definition was read, at a commit that is known, has it read again at that commit. If a push started it, the file must want the push, as at the first time.

A repeat counts as an open Flight of its pipeline.

**After an upgrade.** Running a Flight again is offered once no server of a release without it is left: such a server would answer the Stations too, and it would give a repeat the secrets it must not get and run its steps in whatever image a tag names now. The operator of the installation has to say so, by running the [removing migrations](../../reference/run-the-server.md) after the rollout (`0024_contract_reruns.sql` and `0025_contract_validate_reruns.sql`): neither the server nor the chart runs them unasked. With the chart it is one more upgrade with `migrate.removing.run` set; without it, `server migrate ... -removing -older-builds-stopped`. The build that brought them serves without them and answers 409 to a repeat until they have run. The build that adds [trying a failed step again](execution.md) needs them: its own migrations come after (`0026_retry.sql`), so it does not start before they have run, and its refusal names them. Before that run, going back to the earlier release needs nothing: there are no repeats. After it, the earlier release refuses to start on the database, so going back means restoring the backup made before that run.

#### Replacing older Flights

A newer change to a pull request replaces the Flight of the one before unless the file says `supersede: false`: the merge of an older change is what the target will never hold. With `supersede: true` in the pipeline file, the Flight of a newer push to a branch cancels the Flights that older pushes to that branch started and that are still open, once its own definition was read and wanted the push. They end with the cause `replaced` and name the Flight that took their place. The newer Flight starts its steps once they have ended, and says that it waits for them (`older_stopping`). It also waits while a Station that did not say that it stopped may still run a step of one that ended: after `force`, after the Station was revoked, and when the Station answered and did not stop. The default branch is left alone unless the file says `supersede: { default_branch: true }`, and tags always are. It is off unless the file says it, because a Flight that is stopped halfway may have been deploying. Flights that a person started or ran again are never replaced. Which push is newer is decided by the order in which the pushes were recorded, so one that comes after a newer one, because its start had to wait or its definition was read late, ends as replaced before any step of it is queued, when the file of the newer push says `supersede`: the newer push decides.

### Lanes and queues

A **lane** is a named group in which at most one Flight runs at a time (PIPE-12). `lane.per` splits it by ref, pull request or input. When the lane is busy a Flight waits (newest only, or all in order), replaces the holder, or is skipped. Queues apply visible limits per Project, pipeline, event kind and automation account; a push to a protected branch or tag is never held by a queue limit. Operators can move a Flight to the front, hold it and release it. Fairness between Organizations is the queue's (see [fairness](../jobs/fairness.md)); fairness inside an Organization, by Project, repository and pipeline, is planned with ceilings and a separate lane for Launches.

### History and retention

Flights, attempts and log objects are kept for the Organization's retention, with a visible default. A person may keep a Flight. A Flight used by a Launch or a release is kept as long as that record (PIPE-15). Retention drops whole monthly partitions and expires objects by kind; it never deletes row by row. Before a policy change takes effect, the page shows what it would remove.

### Records

Each action fills records as a side effect, in the transaction of the action (PIPE-10):

| Record | Written when |
|---|---|
| Ledger entry | Flight start and finish, Clearance decision, secret use (the reference, never the value), cancel, Launch, policy decision. Step attempts are rows of the module's own partitioned tables, not ledger entries; the granularity is an [open decision](../../open-decisions.md). |
| Software graph | A built artifact or image becomes an item linked to the commit, the Flight and the pipeline that made it. |
| Inventory | Environments, services and their running versions. |
| Delivery metrics | Lead time, deployment frequency, change failure rate and time to restore, from Flights and Launches. |

See [records](../../concepts/next/records.md).

### Interfaces

Every operation is in the [API contract](../../concepts/api.md), so the same operation is reachable from the web application, the command line and the MCP server, with the same permission check.

Six operations exist so that a page of a pipeline and a page of one Flight need no workaround:

- **A Flight by its number.** `pipelinesGetFlightByNumber` reads `/pipelines/{pipeline}/flights/by-number/{number}`, the number a person sees and a link carries, in the form the read by id gives and with the same permission, `pipelines.read`. The unique index on the Organization, the pipeline and the number finds it. A number no Flight of the pipeline has and a pipeline of another Organization are the same `not_found`.
- **Who started a Flight, and how.** Every Flight, in a list or read alone, carries `started_by` (the kind and the id of the principal) and `trigger`: `push` when a push to the repository the pipeline is linked to started it, `manual` when a person, a service account or an agent asked for it. The cause is read from the row's own push event, so no read costs a query for each Flight, and no Flight is guessed: one a push started has its push event, any other was asked for. The platform keeps no name for a person (a member is known by an id and nothing else), so `started_by` shows the id and no name; a page that wants one asks for the name of a service account or a token of the Organization.
- **May I start a run.** A pipeline answer carries `can.run`, true when the start would not be refused for who asks: the caller holds `pipelines.run`, came in a way the start takes, the Organization is active and the pipeline is not archived. It is asked as the start is decided, so a page can hide or explain the action before a refusal. The trash does not carry it. The pattern, and its limits, are on the [API page](../api/index.md#what-the-caller-may-do).
- **Check a pipeline file without running it.** `pipelinesValidateDefinition` takes the text of a file (and, if wanted, the path it would have and the pipeline's name) and answers the problems the planner would report, with line, column, key path and a message in plain words, and, when the text has no error, the graph a Flight would run: the steps in the order a Flight makes them, the clone step the planner adds, what each step needs, its stage (the steps of one stage never wait for each other), and what starts a Flight. It calls the very parser and the very planner a Flight uses, runs no step, reads no repository, resolves no image or secret and keeps nothing. The text is held to the longest file a Flight reads (256 KiB; one byte more is answered with a `limit_exceeded` problem) and to the parser's limits of depth, values and problems, so a check costs a bounded time; it is a POST, rate limited and recorded in no ledger, takes `pipelines.read`, and refuses an `Idempotency-Key` because a stored answer would be replayed after the rules changed.
- **The file, wherever the repository is.** `pipelinesGetPipelineFile` reads `/pipelines/{pipeline}/file`: the text of the definition file as a Station read it, with the ref, the commit, the time and the Flight it was read for, if there was one, and what the planner makes of it, in the form of the check above. The server never reaches a repository that is hosted elsewhere, so this is the file as it was at that commit. It takes a ref or the number of a Flight; with a ref it is the file read last there, with neither the one read last at the default branch, or at any ref when none was read there. Of a ref the newest 1000 Flights are looked at. `pipelines.read` is enough: no right on the repository is asked for. A file with a mistake is kept and shown with its problems. It is shown as it is, so what is typed into it is seen by whoever holds `pipelines.read`, and the text stays until the pipeline is removed, also when a repository hosted here was deleted. A text without `steps` is not a pipeline file and is not kept. Another definition path on a pipeline that names a credential counts as coming to a secret: it takes `pipelines.credentials`, which no agent has, and a passkey of the last five minutes. A file that was read before the repository, the file or the default branch of the pipeline was changed (`read_source` of the Flight, `source` of the read) is not shown: it is not the file of this pipeline now, and who may read the pipeline may have no right to the repository of before. A Flight planned before texts were kept answers its normalized definition, marked `normalized`. When no file was read the `not_found` says why: nothing asked for it yet, a Station has not read it yet, or what kept the Station from reading.
- **The file, now.** `pipelinesAskFileRead` (`POST /pipelines/{pipeline}/file-reads`) has a Station of the pipeline's pool read the file at a ref without a Flight; it takes `pipelines.run`, as it gives a Station work. The work is the plan item of a Flight whose subject is a row of `file_reads`, so a Station does it as it always did: with the pipeline's credential only under a grant for Git, or with the clone credential of a repository hosted here. `pipelinesGetFileRead` says how it stands, and the file comes with `pipelinesGetPipelineFile`. One read of a ref waits at a time, one done in the last ten seconds is given again, 20 wait at once in an Organization, and a pipeline keeps its newest 50. After two minutes a read is given up, as `no_station` when no Station of the pool is there and as `not_taken` when one is. The pool must take the work of the pipeline as for a Flight started by hand, when the read is asked for (else the request is refused) and when a Station takes it (else the read ends as `pool_not_allowed`); a pipeline pointed elsewhere in between ends it as `pipeline_changed`. It is not tried again by itself: whoever asked is there to ask again.
- **Following a log as text.** The text form of a step's log takes the `wait_ms` the bytes form takes, with the same cap of 20 seconds, and answers `next_offset` and `complete` (whether the Station ended the log). A follower asks again from `next_offset` until `complete` is true and `next_offset` equals `size`: a piece holds at most 64 KiB, so a log can be ended before all of it has been read. While the log grows, the first bytes of a character not yet finished are held back. Before the first byte there is nothing to be woken by, so a read that waits is held for at most a second. The wait ends when bytes come, when the log ends, when the time is up or when the caller goes away, and holds no transaction while it waits; both forms share the one piece of code that waits.

Every operation is in the [API contract](../../concepts/api.md), so the same operation is reachable from the web application, the command line and the MCP server, with the same permission check. The web pages planned for pipelines are: the pipelines finder (Projects as folders, never one flat list), one pipeline, the definition editor with preview, the Flight page (graph, steps, logs, files, tests, findings, Clearances), the queue, Stations and pools, caches, schedules, and triggers with the events that did or did not start a Flight. Status badges and Home widgets are defined as data.

## Data model

```mermaid
%% alt: A pipeline has definitions by hash and Flights; a Flight has step attempts, each with one log object and its files; all tables are walled.
erDiagram
  PIPELINES ||--o{ DEFINITIONS : "body by hash"
  PIPELINES ||--o{ FLIGHTS : "runs"
  FLIGHTS ||--o{ STEP_ATTEMPTS : "one per attempt"
  STEP_ATTEMPTS ||--o| LOG_OBJECT : "one growing object"
  STEP_ATTEMPTS ||--o{ ARTIFACTS : "uploads"
  PIPELINES ||--|| FLIGHT_COUNTERS : "numbers"
```

*Figure: every table carries the Organization and is walled; partitioning of Flights, attempts and files by month is planned.*

| Table | Key columns | Partitioned | Notes |
|---|---|---|---|
| `pipelines.pipelines` | `org_id`, `id`, `name`, `repository_url`, `credential_store`, `credential_key`, `credential_field`, `default_branch`, `definition_path`, `settings`, `version`, `is_archived`, `state` | no | Built in P1. One row per pipeline of an Organization: where its definition is read from. The create operation makes it; planning does not. |
| `pipelines.definitions` | `org_id`, `id`, `sha256`, `body`, `schema_version` | no | Built. The body, stored once for each Organization by the SHA-256 of its canonical form. Written when a Station reports a definition, once for each distinct text. |
| `pipelines.definition_files` | `org_id`, `id`, `pipeline_id`, `sha256`, `body` | no | Built. The text of a definition file as a Station read it, each text once for its pipeline, at most 256 KiB. A Flight names its text in `file_id` and the time in `file_read_at`. Removed with the pipeline, after its Flights. |
| `pipelines.flights` | `org_id`, `id`, `pipeline_id`, `number`, `status`, `wait_reason`, `ref`, `revision`, `definition_id`, `ref_kind`, `cause`, `problems`, `started_by_kind`, `started_by`, `deadline_at` | no | Built. One row per Flight; the start writes it queued with the reason `definition_pending`. Planning fills the commit, the definition, the kind of ref, and, for a Flight that failed before a step ran, the `cause` and at most a hundred `problems`. Plain for now; monthly partitions are planned before the scale targets are measured. |
| `pipelines.step_attempts` | `org_id`, `id`, `flight_id`, `step`, `attempt`, `status`, `needs`, `image_reference`, `exit_code`, `cause`, `skip_kind`, `log_object_id` | no | Built. Current state is the latest attempt. One row for each step of a Flight when it is planned (the clone step is not a row); a queued row names its queue item. |
| `pipelines.flight_counters` | `org_id`, `pipeline_id`, `next_number` | no | Built. One row lock per pipeline. |
| `pipelines.outputs` | `org_id`, `flight_id`, `attempt_id`, `step`, `name`, `object_id`, `sha256` | none | Built. What a step handed to the steps that need it. |
| `pipelines.test_reports` | `org_id`, `attempt_id`, `ran_attempt_id`, `revision`, the counts, `object_id`, `is_complete`, `problems` | no | Built. One row for each attempt whose step names test results. |
| `pipelines.test_failures` | `org_id`, `attempt_id`, `test_key`, `suite`, `name`, `status`, `message_sealed`, `is_flaky` | no | Built. One row for each test that did not simply pass. |
| `pipelines.artifacts` | `org_id`, `flight_id`, `name`, `object_id` | monthly | Planned. Bytes are blob objects. |

The pipeline, definition, Flight, step attempt and Flight number tables are built; the artifact table is planned. A pipeline also names the pool of Stations that run its Flights, in `pool_id`.

Queued steps are rows of the kernel queue in its remote-claim mode, deleted when the claim ends. Logs are blob objects, never rows.

## Failure modes

| Situation | What happens | Planned error or reason |
|---|---|---|
| The definition does not parse | No Flight; the event records the problems with file, line and column. | `definition_invalid` |
| The Git server does not answer when a Station reads the definition | The Flight stays queued and waits (`wait_reason: git_unreachable`). The read is asked for again after 10 seconds, then after twice the pause before, eight times in about 40 minutes, by the rule that also repeats a step. After the last the Flight fails. | `git_unreachable` |
| The Git server does not say whether the commit is still on its ref when a Station reads a step with secrets and it is asked again (a repeat, a later attempt, or the first of a Flight whose push is more than ten minutes old) | The step is not begun and the Station is told to try again. The Flight, queued or running, says why (`wait_reason: git_unconfirmed`) until a step of it is begun; the ledger has a `pipelines.step_held` entry each time the Flight comes to be held, not one for each read. | `git_unconfirmed` |
| A limit is exceeded at planning | No Flight; the limit and the value are named. | `limit_exceeded` |
| No Station of the class exists | The step waits with the reason. | `no_station` |
| A Station stops renewing | A step that had not begun goes back to the queue when its lease of 90 seconds ends. One that had begun and that nothing repeats goes on at the Station, shows as silent, and is waited for up to `silent_station_minutes` (30): a report that comes until something replaced the attempt counts, once. One that is repeated when its Station is lost, or that says `if_disconnected: stop`, has the 90 seconds only: the Station ends it before that (STN-61), and the next attempt begins after it. | `station_lost`, `lease_lost` |
| The server is unreachable from a Station | The step keeps running; the Station spools and delivers later. | none |
| A secret reference cannot be resolved | Retried for a short window, then the attempt is lost (unavailable) or failed (missing or denied). | `secret_unavailable`, `secret_denied` |
| A newer definition format during an upgrade | The older server shows the Flight and does not act on it. | `needs_newer_server` |

## Limits

Every limit is a visible setting with a default; none is a code constant. The defaults below are the starting point.

| Limit | Planned default |
|---|---|
| Definition file size | 256 KiB |
| Steps written in a file, and steps after expansion | 500 each |
| Template nesting depth | 4 |
| Matrix members per step | 64, raisable to 500 |
| Step timeout | 1 hour, at most 24 hours |
| Flight timeout | at most 30 days, waits excluded |
| Retries per step | 10 |
| Pipelines per repository | 50 |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| State in rows; one row per attempt. | An event log folded on every command. | Folding cost grows with the Flight and serialized every write. | History of a Flight is read from attempts and ledger entries, not replayed. |
| Definitions only from Git. | Definitions held by the platform first, then synced. | Two homes drift; a sync engine is a second source of truth. | The first slice needs a repository even for a one-step pipeline. |
| The server never reaches the customer's Git. | The server fetches from outside hosts. | The customer opens no path to the server; credentials stay on the customer's side. | Reading a definition from an outside host costs a Station task before planning. |
| Logs as objects in parts. | A row per log line. | Row-per-line logging does not survive thousands of running steps. | Live view lags by the part interval until the live relay exists. |

## Verification

The pipeline record and the start of a Flight are built, and their tests are in `modules/pipelines`, with the start through the real server in `cmd/server`. They include every pair of statuses of the state machine, concurrent starts that must take distinct numbers, and the wall suite over every table. For the rest, no test exists yet. When it is built, the invariants above are held by integration tests against PostgreSQL in `modules/pipelines` and `modules/stations`, by the wall suite over their tables, and by an end-to-end test that runs a Station against a Kubernetes cluster. Plan tests at the scale targets must show that claiming costs the same with twenty or twenty thousand queued steps.

## Known limits

The design does not yet fix the granularity of ledger entries for step attempts, the live relay between servers, fairness inside an Organization, or direct transfer of bytes from a Station to object storage; each is listed on the [roadmap](../../roadmap.md) or the [decisions](../../open-decisions.md). The granularity of ledger entries was decided on 2026-12-13: one entry per Flight start and finish and per security-relevant event, with step attempts in the module's own tables.
