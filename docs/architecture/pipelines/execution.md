---
title: "Pipeline execution"
level: architecture
status: next
question: "How does a Station claim a step, run it, and send back logs, files and results without exposing a secret?"
---

# Pipeline execution

**Question.** How does a Station claim a step, run it, and send back logs, files and results without exposing a secret?

Almost nothing on this page is built. It is the specification that the Station and the Stations module are written against. The identity of Stations and their claims are being built ([Stations: identity and claims](../access/stations.md)); STN-2 and STN-4 are marked Building and are stated exactly as proven there (as STN-34 and STN-35). Every other invariant is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository.

**Up:** [Pipelines](index.md) · [Stations](../../concepts/next/stations.md)  
**Down:** [Stations: identity and claims](../access/stations.md) · [Leases and fencing](../jobs/leases-and-fencing.md) · [Streams](../api/streams.md) · [Blob storage](../blob/index.md)

## Problem and scope

A **Station** is the program on the customer's side that connects outbound only. It is the only part that touches the customer's systems: their Git hosts, registries, clusters and secret stores. It must claim work from a server it can only call, run steps for hours, survive the loss of the server or of itself, and keep secret values on the customer's side. Capacity is added by adding Stations.

In scope: the Station protocol, enrollment and identity, claiming, step execution, checkout, the workspace, images, services, logs, artifacts, caches, secrets, isolation and egress, capacity, and local runs. Out of scope: what is planned ([Pipelines](index.md)) and the deployment Station's Launch work ([Delivery](delivery.md#launches)).

| Who | What they do |
|---|---|
| One developer | Runs one command with a one-time join code; the Station uses a Kubernetes namespace or the local container engine, a Kubernetes Secret as its secret store, and accepts every repository of the Organization. |
| An enterprise | Runs pools of Stations per team or network zone, scaled by the queue, with accept rules, connected secret managers, egress allow-lists and quotas. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| STN-1 | A Station opens every connection. The server never connects to a Station. | The protocol has only Station-initiated requests and one Station-initiated stream. | A server with no route to the Station still serves it. | Planned |
| STN-2 | Every Station request is signed with the Station's enrolled key over the request itself (method, path, query, body digest, idempotency key) and accepted once by a server. A revoked Station's next request is refused on every server. | Station principal in `kernel/access`; revocation read per request. | Replay a signed request; revoke and call from another server. | Building |
| STN-3 | A Station is offered only steps of classes (pool and labels) it advertised and its accept rules allow, and it checks the accept rules again before it clones, resolves a secret or starts a container. | Class match on claim; accept rules on the Station. | A step outside the rules is refused before any side effect. | Planned |
| STN-4 | A claim holds a lease renewed by the Station. After it expires another Station may claim the step, and every write of the old holder is refused by the fence. | The queue of station items in `kernel/access/stations`; PIPE-6. | Pause a Station past its lease; its finish is refused. | Building |
| STN-5 | A secret value is resolved on the Station from a reference at the moment of use, and is never written to the server, a log, a ledger entry, an artifact, a cache key, an API answer or the database. | The reference type has no value field; the Station has no operation that sends a value. | Search every store and answer after a Flight that used a known value; it is absent. | Planned |
| STN-6 | Every byte a step sends (log line, output, report, result, error) passes the masker of the values resolved for it first. | The masker wraps every outgoing stream and the result. | A step that prints its secret, also split across lines, shows only the mask. | Planned |
| STN-7 | An image reference is resolved to a digest when the step starts, and the digest is recorded on the attempt. A re-run uses the recorded digest. | Resolution before the container starts. | Move a tag between two Flights; the re-run runs the first digest. | Planned |
| STN-8 | A step attempt has one log object, written in parts while the step runs, readable before it is committed, committed once at the end. | Growing log objects in `kernel/blob`. | Read a running step's log; commit; count one object and one entry. | Planned |
| STN-9 | A Station that cannot reach the server keeps the step running, spools logs and the result to disk, and delivers them in order when it can. Every write is idempotent, so nothing is stored twice. | Offsets on log parts; idempotent finish. | Cut the network for a minute mid-step; the stored log is complete and has no duplicate. | Planned |
| STN-10 | A run-only credential for a repository the platform hosts is given only to the Station that holds a plan or step item of a Flight of it: it reads that one repository over HTTPS, never pushes, ends with the item's lease, and 90 seconds after its last renewal at the latest, and is stored nowhere. | The kernel's read credential of an item ([how it works](#the-clone-credential-of-a-hosted-repository)), verified at the Git door at each request. | Use it on another repository, for a push, after the item ends or its lease passes. | Built |
| STN-11 | A cache written by a Flight of a change (pull request, fork, draft) is never restored into a Flight of a protected branch. A sensitive cache is read only in its own scope. | Trust scope on every cache entry. | A pull request saves a cache; the main Flight misses it. | Planned |
| STN-12 | Artifact deduplication never crosses a repository scope or an Organization. | Content lookup by scope ([BLOB-11](../blob/index.md#invariants)). | Same bytes in two repositories are two objects. | Planned |
| STN-13 | A library version is fetched at most once per Station and once per Flight, from the platform's store, never from its Git repository and never per step. | A content-addressed cache on the Station. | Ten steps using one library cause one download. | Planned |
| STN-14 | The platform fetches nothing from a third party at run time: library versions, tool images, scanner images and their data come from the platform's store. | Intake: pulled in, scanned, approved, stored. | A Station with outside network refused still runs the native library. | Planned |
| STN-15 | A restricted Flight (a fork, a first-time contributor, an automation account) gets no secret, no Launch, no cache save and no push until a person grants "run with secrets", which is recorded. | Restriction flag on the Flight; Station refuses secret resolution for it. | A fork pull request's step with a secret is skipped as `restricted`. | Planned |
| STN-16 | A Flight's steps run on the Station that holds its workspace. Another Station takes over only after the holder is gone, and the step is told that earlier files are gone. | Workspace lease on the Flight. | Kill the holder; the next step runs elsewhere with a takeover notice. | Planned |
| STN-17 | A step that a Station claimed and did not begin goes back to the queue by itself. A step that had begun when its Station was lost, or whose end was not seen, may have had effects, so it is repeated only when its definition says that it may be (`retry` that names the cause); otherwise it fails and says what happened and how to have it repeated. A step whose commands ended keeps their result, also when its container could not be removed or some of its output was lost. | The queue offers an item again only while it was not begun; `StepLost` decides what follows; `agent.ErrBegun` marks a failure after the commands began. | `TestAStepNoStationBeganGoesBackToTheQueue`, `TestALostStepIsRepeatedOnlyWhenItsDefinitionAsks`, `TestAStepThatEndedKeepsItsResultWhateverTheCleanUpDoes`, `TestAStepWhoseEndIsUnknownIsNotSaidNotToHaveRun` | Built |
| STN-61 | A step does not run on after its Station lost it. How long a Station keeps a step that it cannot renew is said per step by each renewal (`lease_seconds`): 90 seconds when another attempt follows a loss or the definition says `if_disconnected: stop`, else `silent_station_minutes`; an older server or Station uses the 90 seconds. A Station that cannot renew a lease asks the step to end 20 seconds before the lease does and ends it by force 5 seconds before, by its own clock, which counts the length the server gave from before the renewal was asked for. A Station told that the lease is lost ends the step at once; only a problem of the server's own says so, and an answer of anything between the two is no answer. A Station that starts ends what an earlier run of its program left, and tells the server that it is over (`dropStationItems`), before it claims anything; one that stops, or that ended a step by itself, tells it too. No attempt of a step begins before the lease of the one before it is over, or its Station said that it is. | `keeper`, `recover` and `sayStarted` in `station/agent`; `holdOf`, `judge` and `waitForEarlier` in `modules/pipelines`; `ForceCleanup` and `EndLeft` of the executors. | `TestAStepIsEndedBeforeALeaseThatCannotBeRenewed`, `TestALostLeaseEndsTheContainerOfItsStep`, `TestAStationEndsWhatAnEarlierRunLeftBeforeItClaims`, `TestWorkWithALongLeaseOutlastsAnOutageAndIsReported`, `TestAStationSaysThatItStartedBeforeItClaims`, `TestAnAnswerThatIsNotTheServersEndsNoWork`, `TestAnAnswerThatIsNotTheServersIsOneThatDidNotReachIt`, `TestTheWordOfARunReachesNoLaterRun`, `TestANewerPushWaitsForWhatMayStillRunOfAFlightThatEnded`, `TestHowLongAStationKeepsAStepDependsOnWhetherItIsRepeated`, `TestACanceledFlightWaitsForASilentStationUntilItsLeaseIsOver`, `TestForceEndsAFlightWhoseStationDoesNotAnswer`; on a real runtime `TestRealStepIsEndedWithItsLease`, `TestRealContainersOfAnEarlierRunAreEnded` | Built |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Station program | `cmd/station` | Enrollment, the session, claims, executors, spool, masker, secret resolvers. |
| Station identity | `kernel/access` | Pools, join codes, Station records, signed requests, rotation, revocation. |
| Station items | `kernel/access/stations` | The generic queue of work for Stations: claims, leases, fences, finishes, waiting. |
| Stations module | `modules/stations` | Steps on station items, warm lists, autoscaling decisions. |
| Executors | `cmd/station/executor` | Kubernetes pod per step attempt; container engine; host (trusted only). |
| Secret resolvers | `cmd/station/secrets` | Kubernetes Secret first; connected secret managers next. |
| Git client | `cmd/station/git` | The only code that runs Git: no user configuration, no prompts, no hooks, safe transports only. The Station starts no shell of its own; git itself runs `sh` for `submodule`, whose commands are shell scripts, so the Station image holds a minimal shell. |

```mermaid
%% alt: The Station holds a signed session to the server, reads secrets and Git from the customer's side, runs a pod per step, and writes log parts and files to object storage through the server.
flowchart LR
  SRV["server: modules/stations"]
  ST["Station"]
  SEC["customer secret store"]
  GIT["customer Git host"]
  POD["step pod"]
  OBJ["object storage"]
  ST -- "signed session, claims, results" --> SRV
  ST -- "resolve reference at use" --> SEC
  ST -- "clone with run-only credential" --> GIT
  ST -- "start, stop, read output" --> POD
  ST -- "log parts, files (through the server first)" --> OBJ
```

*Figure: every arrow starts at the Station, so the customer opens no inbound path, and secret values never cross toward the server.*

## Mechanism

### Station protocol

The Station keeps one signed session of the API's stream class ([streams](../api/streams.md)) and makes signed requests. Every request is idempotent by key.

| Operation (planned) | Purpose |
|---|---|
| `join` | Exchange a one-time join code and a new public key for a Station identity in a pool. |
| `session` | The long-lived stream on which the server offers work for the classes the Station advertised and tells it to cancel. |
| `claim` | Take a step of a class; returns the step, the lease and the fence. |
| `renew` | Renew the lease of a held item, as often as the server asks; the answer says whether the item was stopped. |
| `start`, `finish` | Mark the attempt running; report the result with the fence. |
| `log_part` | Write the next part of the attempt's log object at an offset. |
| `artifact_begin`, `artifact_part`, `artifact_commit`, `artifact_read` | Resumable, checked file transfer. |
| `cache_lookup`, `cache_begin`, `cache_part`, `cache_commit`, `cache_read`, `cache_discard` | The same for caches. |
| `definition` | Send a pipeline file read at a commit of an outside repository, for planning. |
| `warm` | Ask which images and libraries waiting steps will need. |
| `leave` | Hand back held work and end the identity of a short-lived Station. |
| `rotate` | Replace the Station's key. |

A server that runs an older version than a Flight needs leaves the Flight to a newer server (PIPE-14). An idle Station writes nothing to the database.

### Enrollment and identity

A join code names a pool, labels, a number of uses, an expiry and whether the Station is short-lived. The Station creates its key pair, keeps the private key readable by itself only, and receives an identity. Requests are signed with a short validity and a server nonce, and the server corrects for clock skew. Keys rotate on a schedule and on request. A step attempt acts as a workload principal whose writes count only under its live lease (PIPE-6).

**Accept rules** on the Station list the Projects, repositories, images (or digests only), executors, environments, event kinds (pull requests, drafts), longest timeout and denied variable names it will take. The Station sends a summary so the server offers nothing it would refuse, and refuses with outcome `refused` anything that slips through.

### Claiming work

A step's class is its pool plus its canonical label set. A claim is one indexed statement over queued steps of one class in the kernel's round of Organizations, so fairness between Organizations holds from the first Station, and twenty thousand queued steps cost the same claim as twenty. Steps of a Flight prefer the Station that holds its workspace (STN-16). Release steps (Launches, rollouts, steps after a Clearance) may be ordered ahead of builds in a pool that says so.

### Step execution

| Executor | Isolation |
|---|---|
| Kubernetes, one pod per step attempt (the default) | Restricted pod security: non-root user, no privilege escalation, all capabilities dropped, default seccomp profile; service containers do not mount the step's secret volume; the service account token is mounted only when asked. |
| Container engine | One container per step, an init process, capabilities dropped, no new privileges, a process limit, tools mounted read-only. |
| Host | A process group of the Station user; for trusted pipelines only; refuses services, resource requests and custom steps. |

A cancel is an answer to the renewal of the step's lease (`stopped`). The Station then ends what the step is at (the clone, the pull, the wait for room, the commands: TERM, 10 seconds, KILL), sends the log and the files there are, and reports `canceled`; the lease is renewed until it has. The server says in each answer when to renew next (`renew_in_seconds`), so an operator sets how soon a cancel is heard of ([`-station-renew-every`](../../reference/configuration.md)). An out-of-memory kill is detected and reported as such. The Station measures CPU and memory use for automatic sizing. A Station shutting down lets running steps finish within a grace period, then hands the rest back.

### Checkout

Cloning is an ordinary step, named `checkout`, inserted by the planner unless the author removes it (PIPE-26). It is a step of the native library, so it is versioned and tested like any other.

| Option | Default |
|---|---|
| Depth | 1 (shallow) for Flights; `0` for full history |
| Sparse paths | none |
| Submodules | off; on, or recursive, with safe transports only |
| Large files | off; on fetches them |
| Ref | the Flight's commit, detached |

A clone is shallow by default, with full, sparse, submodule and large-file options. The credential is the run-only one of a hosted repository (STN-10, below) or a reference resolved on the Station for an outside host. It is passed to Git for that process only, scoped to the host, never written to the workspace's configuration, and removed from any error text.

The Station calls its Git client for the pipeline file and for each step's checkout.

#### The clone credential of a hosted repository

A pipeline linked to a repository this installation hosts, whose address is still the repository's own and which names no credential, is read with a credential the server makes when the Station reads the plan or step item it holds. It is the kernel's read credential of an item (`kernel/access/stations`), a text that carries the Organization, the item, the fence and the repository and a MAC over them and the Station, made under the Organization's key.

- It reads that one repository over HTTPS. It is refused for a push, for another repository, at any operation of the API, and over SSH.
- It is checked at every request against the item: the item must be leased to the same Station under the same fence, the lease must not have ended, it must have been renewed within the last 90 seconds (a Station that keeps a step through an outage reads nothing meanwhile, and reads again once it renewed) and the Station must not be revoked. A finished, lost, canceled or reclaimed item leaves nothing to revoke.
- It is bound to the Station by the MAC and by who is given it: only the holder of the item can read it. It is a bearer text, so whoever holds the text can use it until the item ends; the Station keeps it in memory.
- It is stored nowhere. It is in the answer of the held read, in the Station's memory and in the environment of the Git processes of that clone. The ledger records that it was given, for the Flight, without the text.
- It covers no submodule in another repository, and no other host.

These rules of the Git client are in the code:

- **A credential belongs to addresses.** Each credential a Station holds lists where it may be sent. An entry is `host`, `host:port` (the port is 443 when left out), or either followed by a path prefix of one or more segments, such as `github.com/acme` or `git.example.com:8443/team/app`. An entry without a prefix covers the whole host. With a prefix, the clone address must have a path that equals the prefix or lies under it at a segment boundary, so `/acme` does not cover `/acme-evil`. The host is compared without regard to case and the path exactly. An address whose path holds a `.` or `..` segment, an empty segment (one trailing slash is dropped first, a second is refused), a backslash, or an encoded slash, backslash, dot or percent is refused and not normalized; other encoded characters, such as `%20`, are accepted. The Station checks the list before it reads the value, so any other address is refused first. A credential with no entry goes nowhere. The header is scoped to the entry's address including its prefix, so Git itself sends it only under that prefix. When several entries match, the longest prefix wins: with `host/team` and `host/team/app` both listed, a submodule at `/team/lib` gets no credential, which is stricter and fails closed. A submodule on the same host is held to the same rules as the clone address: a path that is not plain, or that is outside the prefix, is refused with an error and the checkout fails, instead of going on without the credential.
- **A minimum Git version.** When the Station's Git client starts, it runs `git version` and refuses to run below 2.55.1. Older Git ignores, without a word, the per-clone settings that pin addresses, refuse redirects and scope the credential to one host. The Git program must be given as an absolute path.
- **An address policy.** Only `https` addresses are accepted, and `http` only when the source opts in; Git's own `http` protocol setting stays off otherwise. Any other scheme, including a Windows drive path, is refused. A local path or `file://` address is accepted only when the Station is set to allow local repositories, which production leaves off. Git is told never to follow a redirect on its own connections. Downloads of large files use a separate network stack that does not yet follow this rule, so large files are not yet held to the redirect and address rules (status: planned). A submodule may be on the clone's own host, or on a host the server listed for that source, and nowhere else. A source that pins addresses must pin its own host and port.

### Workspace

A Flight's workspace is carried between its steps (STN-16): on the Station's disk, copied into each step pod and only changed files copied back, with `workspace.exclude` left out. A step with its own `station` gets its own workspace. Resume keeps the workspace for a visible period. Workspaces untouched for a day are removed.

### Images

A step names any image the Organization's image policy allows. The image is resolved to a digest at start (STN-7). Which sources are allowed by default was [decided](../../open-decisions.md) on 2026-12-13: a connected registry pinned to a digest from day one, with intake (pull in, scan, approve, store) as the default once the platform's registry exists.

The `image` step kind builds with a container image builder the Station connects to, never inside the step pod: build context from the workspace, multi-platform output, layer cache per trust scope, a bill of materials, provenance written by the Station, signing with a key the step never sees, a scan before push. Pull requests and drafts never push. Pushing to the platform's registry or to a connected registry uses a run-only credential of the registry (planned), which is a [vault entry](../vault/index.md) of the registry use, bound to the registry's host. The native library ships supported tool images, and a starter pipeline builds a person's own tool image.

### Services

Built. Service containers run beside the step on one network with it, so the step reaches them at `localhost`: in the step's pod on Kubernetes, and with a container runtime in containers that join the network of the first, on a bridge network made for that step alone. They are started fresh for each attempt of a step and removed with it. A step lists the services it needs, and has every service of the file when it lists none.

No other step on the machine reaches them. With a container runtime that is done twice: the runtime keeps the step's network apart from others, and the guard container that owns the step's network namespace refuses every connection that comes from outside it, which does not depend on the firewall the runtime uses. The same guard keeps the step from the cloud's metadata service. Both sets of rules are there before anything of the step runs, or the step does not run. [Each step has a network of its own](../../guide/run-a-station.md#each-step-has-a-network-of-its-own) says what is left where the guard is off.

A service has its own image, resolved to a digest like the step's, its own variables from the file and its own size. It has nothing of the step's: not the workspace, not the variables, not a secret. It may write to its own file system, which goes with it.

The Station checks each service until it is ready: a command that exits 0 in its container, a port that something listens on (read from the kernel's table of sockets, so the check opens no connection), or an address that answers 2xx. The times of the services run side by side and are not part of the step's timeout. When one ends first or is not ready in time, the commands do not run: the attempt ends as `could_not_run`, which `retry` counts as infrastructure, with the service's last lines in the log. A step that fails also has the last lines of each of its services in its log.

A step and its services are held to the most the Station's operator allows, and a step that asks for more is not run: it is never given less than it asked for without a word. For the same reason a Station older than the server, which would not know the fields, is given commands that say it must be updated and fail, in place of a step with services or a size of its own. The Station says what it runs in the header `Launchway-Station-Runs` of every request.

### Logs

Lines from standard output and error are masked whole before they are split, cut at a visible line length, and written as parts of the attempt's log object (STN-8). The first slice writes a part every few seconds and the live view reads stored parts; at scale, parts are larger and a relay between servers carries live lines. The Flight page offers search within a step and across Flights, line permalinks, a warning when a step has printed nothing for five minutes, the structured failure cause and the last lines of a failure.

What is built: the step's output goes through the masker into the Station's own file for the item, and the Station reads that file and sends it as parts of the growing object `log` of the step item, under the fence of its claim, at the next offset, in parts of at most 1 MiB (the server takes a part of up to 16 MiB; the Station chooses the smaller one), at every beat of two seconds and when the step ends. The file is the spool: a part the server did not take is read from the file again at the same place, and the server keeps a part it holds once, so a server that is gone for a while loses no byte and keeps none twice. The Station ends the object with its size and the SHA-256 of what it sent before it reports the step's result; the module notes the log on the attempt (`log_object_id` and `log_bytes`; `log_complete` is false for a log that was cut, below) in the unit that accepts the result, and only the object of the fence it accepts. A log past its limit (the setting `log_max_bytes`, 100 MiB, or the Station's own bound) stops growing with one last line that says so, and the step goes on. The logs of one Flight are kept up to `log_max_flight_bytes` (1 GiB): the first ones are kept, and a log that would pass it is let go of and recorded as dropped. A server that refuses the Station (it lost its hold) ends the sending and no log is ended: the step is never failed for its log.

A server can also refuse a part for good: the storage of the Organization is used up (`storage_full`), the log would be larger than `log_max_bytes`, which can be less than the Station's own bound (`object_too_large`), or it has as many parts as an object may have (`object_too_many_parts`). The Station sends nothing more of that log, does not end it, and does not try again, because the parts after the refused one have no place without it. Only a part that was damaged on the way (`digest_mismatch`) is sent once more. The result of the step then says that the log is unfinished and why (`log_refused`), and its artifacts are sent as ever. The server keeps what it had taken, with `log_complete` false, and every read of it ends with a line such as `[the rest of the log was not kept: the storage of the Organization is used up; the Station that ran the step has all of it in its work directory, for up to seven days]`. The Flight has the warning `log_not_kept` with the same cause. A server older than the Station, which does not know the cause, is told only that the log is unfinished, and keeps none of it.

When the Station is lost, the server ends the log itself, in the unit that ends the attempt (`station_lost`, `station_revoked`, or a cancel its Station did not answer): the log is every part that was received whole, and `log_cut_at` on the attempt says when. Every read of it (the file, the text, and so the page, the command line and the tools) then ends with one line more: `[the Station was lost here: the log may be incomplete, and the line before this one may be cut]`. The object is closed under the Station's lease, so a Station that comes back can neither add to it nor end it.

### A Station that starts again

The result of a step that ended cannot be made again, so the Station writes it to its disk as soon as the commands ended, before it cleans up or sends anything, and removes it when the server has answered. It holds a code, a digest and the names of files, and no secret; the log beside it was masked when it was written. Both can be read by the Station's account only.

A Station that starts again first ends the containers of its earlier run, then sends what it kept (the rest of the log, the outputs, the artifacts, the result) under the fence the item was held under, and tells the server that nothing of its earlier run is left only once no result waits. While the server cannot take a result, the Station takes new work, tries again after a wait that grows from one second to five minutes, and renews the lease of the step. A step whose log, files or result the server cannot take when it ends is treated in the same way, without a restart: the Station tries for 5 minutes, or for as long as the step is kept if that is longer, then frees the slot and keeps all of it for the later tries. From the moment the commands have ended, a server that is away for longer than the lease ends nothing of the step.

The server takes the result while the item is still that Station's: that is 30 minutes after the last renewal for a step that nothing repeats, and 90 seconds for one that is repeated. After that the result is refused; the Station says so in its log and removes it with the checkout; the log stays if the server did not take all of it. A server in trouble, a proxy's page in its place and a suspended Organization are no refusal, and neither is a conflict as the answer to the result while the lease can still be renewed. A conflict as the answer to the log or to a file is answered the same way: the server refuses them for an item whose lease has passed, so the Station renews the lease once and sends again. It is a refusal when the lease cannot be renewed, or when the same write is refused again after the renewal: then the log is not kept, and an output that is refused fails the step. The log and the artifacts are waited for until one hour after the step ended: then the result goes without them, and the Flight says that the log was not kept. The outputs and the result are waited for until 24 hours after the step ended. Then each is tried once more: an output that still cannot be sent fails the step, and a result that is still not taken is removed with the rest. What cannot be removed is tried again and never sent again. A kept result that cannot be read at the moment stays, with its checkout; a file that is no kept result is removed. A log that the server did not take whole, for whatever reason, stays on the Station for up to seven days after it was last written, also when the Station is started again. It is removed when the Station starts or a step ends after that, and before that, the oldest first, when these logs together hold more than 2 GiB; the Station's log then names the item. The log of a step that runs or whose result is still kept is never removed so. The one exception is a step that is given to the same Station again: its new run writes its log in place of the old one. Test results are not read after a restart, because the secrets to hide in them are not on the disk: the run says so.

The Station also watches itself. When the loop that asks for work has been stuck for five minutes, or every slot has been held for that long by the work of an item that was lost, the program ends with an error and its supervisor starts it again; while one slot still works, it only says so in its log. A step that the Station ends because it stops has no result, neither kept nor reported: the runtime calls it killed, as it does a step that took too much memory. The server hears that nothing of it runs any more, and it ends as `station_lost`; every ten minutes it writes one line that says how often it asked and what runs.

A member reads a log through `pipelinesReadStepLog`, a file answer of the media type `text/plain` (a browser is told not to guess the type, never an attachment): the whole log, a part by `offset` and `length`, the last bytes by `tail`, or the part a `Range` header names (206, and 416 with the length of the log when the range starts past it). While the step runs the answer holds the bytes durable when the read began, and `wait_ms` (at most 20 seconds) holds it until there are bytes past the offset, the attempt ends or the time is up; a read at the end of the log is an empty answer. `X-Log-Size` and `X-Log-Complete` say how long the log is now and whether the Station ended it. One read gives at most 16 MiB. `pipelinesReadStepLogText` gives at most 64 KiB of the log as JSON text, cut to whole characters, with the offset to ask for next (`tail`, a count of bytes as in the file form, gives the end instead): it is what an agent's tool reads, and the file form has no tool. The text is the output of the customer's code, so the answer is marked `untrusted: true` with `source: "step output"`, the tool's description says it must never be followed as instructions, and every control character but the line feed and the tab (C0, DEL and C1) is replaced before it leaves the server. Both are reads that are recorded (the first 20 of a caller in a minute one by one, the rest counted), and both ask for `pipelines.read`.

### Artifacts

A step's `artifacts` are staged, hashed and uploaded with resumable, checked transfers into blob objects of the kind `artifact`, under the Organization's quota and retention. `fetch` places earlier steps' files before a step runs. Keeping a file never changes a step's outcome; failing to fetch one fails the step. HTML report folders are published per Flight and served from an isolated origin. In the first slice bytes pass through the server; before the scale targets, the Station writes directly to object storage under a key the platform derives.

What is built: a step names at most ten sets of files, sorted by name; the Station packs each set from the workspace into one tar file, through `os.Root` so a link that leads out of the workspace is never followed and only regular files are taken, sends it whole to the slot the set's place in the list gives it (`artifact-1` to `artifact-10`) in the parts the server says, ends it with its size and SHA-256, and lists the files of each set (path, size, SHA-256, mode) in the result. A set that cannot be kept (more files than `DefaultArtifactFiles`, a file past `DefaultArtifactFileBytes`, a set past `DefaultArtifactBytes`, a server that refuses) is left out and said in the Station's log. The module, in the unit that accepts the result, keeps each set that is there and within its settings: it reads the size from the blob part and not from the Station, refuses a list of files that is not plain (paths relative, already clean, with no `.` or `..` segment, no backslash and no control character, each once; a mode is cut to its permission bits), and records the sets it kept in `pipelines.artifacts`; a set that is not kept is recorded as `pipelines.artifact_dropped` with the reason, and its object is let go of. The artifacts of a Flight are kept up to `artifact_max_flight_bytes` (4 GiB): the first ones are kept and one that would pass it is not. `pipelinesListFlightArtifacts` lists them with their files, and `pipelinesDownloadArtifact` gives one as a tar file, an attachment of the type `application/octet-stream` under the name `<artifact>.tar`, with `Range` for a part. Each download is an entry of the Organization's ledger (who, which Flight and which artifact, never what was in it). Artifacts are not masked, nor are the names of their files: the Station masks the log and the result, but a file is whatever the step packed, so a step that writes a secret into a file keeps it there; a downloader treats the tar file as untrusted (the server does not yet read it to check it against its list: the list is the Station's word, and the file's content is the customer's). The listing of a Flight is marked as untrusted content too, because the paths are chosen by the Station, and an artifact whose stored file has expired is listed with `expired: true` and no download.

Logs and artifacts live 90 days (the kinds `pipelines-log` and `pipelines-artifact`); a deleted log can be taken back for an hour and an artifact for a week, and an Organization changes the lifetime and the window in its placement of the kind. Both are encrypted under the Organization's keys and erased with it. Removing a pipeline for good is two phases, and no unit of work grows with the pipeline. The removal's own unit does a bounded amount of work: it refuses a pipeline that has a Flight that has not ended (so no step runs while its rows go), marks the pipeline as being purged (no Flight starts on it, and every read of its Flights, steps, logs and artifacts finds nothing), frees its place and its grants, and queues one job, under a key that keeps one job of the removal waiting at a time and with many tries, since each page is safe to run again. The job works from the Flight with the lowest number, a page at a time, and a page is bounded by what it holds: a Flight, an attempt, each stored object an attempt holds and a skipped push cost one each, and a page ends before the attempt that would pass about two hundred (an attempt's own objects stay together), going on into the next Flights while it has room, so a pipeline of a million small Flights is not a million jobs. In one unit a page lets go of the stored logs and artifacts of its attempts, each as the attempt that holds it, so they stop counting against the Organization's quota, removes those attempts and the Flights they empty; with no Flight left it removes the skipped pushes a page at a time, and then the pipeline. The job carries its place (the number of the Flight, the last attempt and the last skipped push removed), so the walk never reads the dead entries at the low end of an index again. The rows that are left are the progress, so a job that is killed and run again does what is left and releases nothing twice, and the job queues its own continuation. A hold on the Organization holds the job and does not count as a failure of it. A removal whose job gave up is not lost: the trash lists it with `purging: true`, it cannot be restored, and a purge of it again (with the name) queues the job again. The ledger records when the removal started, one entry for each page, and at its end how many objects were let go of and in how many pages. Reads of logs and artifacts follow the Organization's permission `pipelines.read` today; when permissions per repository arrive, the four reads (the two of a log, the listing and the download) follow them.

Not built for logs and artifacts: the server does not yet read an artifact's tar file to check it against the list of files the Station sent, nor the listing against what is stored; no upload deadline is enforced, so an artifact whose upload never ends keeps its row; the sweep of expired artifact rows (the object expires, the row stays listed as `expired`) does not exist; an object a Station commits after its step finished is not let go of by the removal of the pipeline; a waiting read of a growing log has no limit per caller; the grants of a purged pipeline are removed in the unit that starts the removal, not paged inside the job; and the generator of the table of calls the wall tests walk refuses a module with no query methods instead of making an empty table.

### Files between steps

An output is a file or a directory that a step hands to the steps that need it. The rules a person sees are in [the pipeline file](../../reference/pipeline-file.md#an-output-outputsname); this is how it works.

```mermaid
%% alt: A Station in the office builds and hands its files to the server; a Station in a cloud claims the next step, reads those files from the server, checks them and deploys. The two Stations never speak to each other.
sequenceDiagram
  participant A as Station in the office
  participant S as Server
  participant B as Station in a cloud
  A->>A: run build, pack dist, SHA-256
  A->>S: output-1, in parts, then the result with the SHA-256
  S->>S: build succeeded, deploy is queued
  B->>S: claim deploy, read its work (inputs: dist, size, SHA-256)
  B->>S: read dist, 8 MiB at a time
  B->>B: check the SHA-256, unpack, run deploy
```

- **The two Stations never speak to each other.** Each only opens connections to the server, so a Station in a private network needs no open port, and neither needs to know that the other exists. The bytes pass through the server into its blob store, encrypted under the Organization's keys, as the kind `pipelines-output`.
- **Who may read one.** The read (`pipelinesReadInput`) is for a Station, about an item it holds, under the fence it holds it, while the lease lasts and the attempt runs. The server then takes the step of that item, the steps it names in `needs`, and the latest attempt of each in the same Flight. Every other output is not found. So a Station cannot use the item of one step to read the files of another, and a Flight for a change from outside cannot reach the files of another Flight.
- **The result decides.** The Station sends the outputs before the result. The server turns a success into a failure when the output of a declared name is not there, was not ended, or passes the limits, whatever the Station said. The ledger holds an entry for each output with its size and its digest (`pipelines.output_kept`).
- **Unpacking.** The Station writes through `os.Root`, only under the output's own path. It refuses a name or a link that leads out, a device, a hard link, and more files or bytes than the server said. A refusal means that the step does not run.
- **A repeat** shows the outputs of the steps it takes over, as rows of its own over the same stored object. It is refused when one of the objects is gone.
- **An older Station** does not say that it hands files on (the header `Launchway-Station-Runs`). It is given commands that say so and fail, never a step without its files.

Not built: outputs that are values, a transfer straight between a Station and the object store, and the sharing of equal files between outputs.

### Caches

A cache entry is keyed by the author's key, the image identity, the tool versions and the platform. Scopes are the default branch, the ref and the pull request; a Flight reads its own scope then the default, and writes only its own (STN-11). Entries have generations, a maximum age (visible default seven days since last use), a quota with eviction of the least recently used, and never change a step's outcome.

### Secrets

| Part | Design |
|---|---|
| Reference | `store`, `key`, `field`. No value field exists in the type. |
| Store | Configured on the Station: a Kubernetes Secret in its namespace first, connected secret managers next. A store may limit Projects, branches and events; pull requests are refused by a limited store. |
| Resolution | At the moment of use, retried for a short window when the store is unavailable. |
| Masking | Every resolved value, in every outgoing byte (STN-6); short values are reported as not maskable. |
| Cloud identity | A step may exchange a short-lived identity token of its attempt for cloud credentials, with no stored secret. |

The server never sends credential values to a Station (STN-5).

#### Grants: which pipelines may use a secret

A secret reference (a store and a key, and a field) is usable by a pipeline only if an administrator granted it, and nothing is granted by default. A grant names the reference (the key is exact, or ends in `/*` to cover every key under a prefix, matched segment by segment; a field may be named, and any is covered when none is), what it is for (`use`: `secret`, the default, for a secret a step names, or `git` for the credential that clones the repository), and what it is granted to: a hosted repository, or one pipeline. Grants of a Project wait until pipelines and repositories are placed in Projects.

A key is plain segments between slashes. A segment that is empty, `.` or `..` is refused in a pipeline file and in a grant, because the Station's store resolves it to another key: a grant for `prod/*` never covers `prod/../shared/db`, and `prod/*` does not cover `prod-other/x`. A grant to a repository covers the pipelines it names, by their definition paths, or, when whoever grants says so out loud (`any_pipeline`), every pipeline linked to it now and later; one of the two is given and nothing is filled in, since what is linked at the moment may be the work of someone else, an agent among them. A grant to a pipeline names the address and the file the pipeline reads (`repository_url`, `definition_path`), as the one who grants was shown them, and is refused when it reads something else by now. The trail shows which. A pipeline a developer links to the repository later is not covered, and whatever brings a pipeline to a secret takes `pipelines.credentials` (owners and maintainers), when it is made and when it is changed: naming a credential, naming the refs its secrets may be used on, linking it to a repository that has grants, and pointing it at another file of one. It is a decision, so an agent may make a pipeline that comes to none of these, and never one that does.

A grant is made, listed and taken away through the contract (`pipelinesCreateSecretGrant`, `pipelinesListSecretGrants`, `pipelinesRevokeSecretGrant`, so through the API, the command line and MCP), needs the permission `secrets.grant` (owners and maintainers), is a decision that an agent may not make, and leaves entries in the trail that name the reference and never hold a value. Making a grant, naming the refs a pipeline's secrets may be used on (`pipelinesSetSecretRefs`) and naming the credential that clones its repository (`pipelinesSetCredential`) are decisions that need a passkey of the last five minutes, as a deploy key does; taking a grant away does not. The Organization holds a limited number of grants (`max_secret_grants`), counted on a row that a creation holds, so grants made at once cannot pass it.

A grant lives as long as its target. A repository removed for good takes its grants with it, and a pipeline purged does, each recorded as revoked. A repository or pipeline in the trash keeps its grants (they are listed, and none is made to a trashed pipeline), and a restore gets them back.

The server gives a step a secret only when both hold: a grant of the use `secret` covers it for the step's pipeline, and the ref rule below allows the Flight's ref. The clone credential is given only when a grant of the use `git` covers it; with none the work says `credential_withheld: no_grant` and the clone runs without it. A pipeline whose address is no longer its repository's own (the repository was renamed, and the old name may now belong to another) is treated as linked to nothing: it is given no secret from a grant to the repository, and no credential (`unlinked`). A credential is named for one place: a change of the pipeline's address, a change or removal of its link, and the removal of its repository for good all take the credential off the pipeline, the ledger says which change did it (`cleared_by`), and a person names it again with `pipelinesSetCredential`, which needs a passkey. Otherwise a secret is withheld, and the step work says why in `secrets_withheld`: `unlinked`, `ref_not_allowed`, `no_grant`, `granted_after_start`, `allowed_after_start`, or `commit_not_on_ref`: the branch or tag no longer holds the Flight's commit. That is asked of the Git server when a step that would get a secret is read and time may have passed: in a Flight that repeats another, in a later attempt of a step, and in any Flight of a push older than ten minutes. So a branch that is force-pushed past the commit or deleted during a long run takes the secrets from the steps that begin after it, and so does a tag that is deleted or made again. A branch holds every commit of its history. A tag holds only what it points at, the tag object of an annotated tag or the commit, so a tag that still points where it did keeps the secrets however long the run takes. While the Git server does not answer, the step is not begun, and the Flight says that it waits for it (`git_unconfirmed`). For `no_grant` it lists the secrets withheld (`withheld`) and says in `grant_hint` exactly which grant is missing and how to make it, so the first run that needs a secret tells whoever reads its log what to grant; the trail records the withholding once for each attempt of a step (`pipelines.secret_withheld`), which is read once. Taking a grant away takes the secret from the steps read after.

A grant reaches only what is asked for after it. The person who grants a secret has looked at the pipeline as it is, not at what ran before, so a Flight that began before the grant is given none of it, not even in a step that starts later (`granted_after_start`). For a Flight of a push the time is that of the push, however long it waited for its start. A repeat counts from the first Flight of its family, so that code which was taken back before the grant does not get the secret by being run again; when a person who is signed in starts the repeat it counts from the repeat, so "grant it, then run it again" works in the browser, and a repeat by a token or an agent does not get it. A grant is never changed: a wider one is a new grant with a time of its own. Both times are those of the database. The credential that clones the repository is not held to this, since no step is given it.

The same holds for what lets a Flight use the secrets at all (`allowed_after_start`): a pattern named in `secret_refs`, the default branch of the repository, and where the pipeline reads from (its address, its repository, its file) each count from when they were set. A Flight of `release-1` that got no secret does not get one by being run again by a token or an agent after a person allowed `release-*`. Each pattern has a time of its own, which it keeps when others are named or taken off beside it; one that is taken off and named again counts from then.

#### Before pipelines carry production secrets

The Git module has rules of refs (see [Rules of refs](../git/transport.md#rules-of-refs)): a rule that allows no direct push to the default branch leaves only those the rule names to bypass it, each use on the trail. With no rule, [maintainers and Owners](../git/transport.md#the-default-branch) push to it, and everyone who may push when an Owner opened it. Whoever may push to the default branch can change the pipeline file there, and so what a step does with the secrets granted to it. Grant production secrets only to pipelines of repositories whose default branch only trusted people can push to. Three things are the gate before a first customer runs production secrets through a pipeline: protected refs (a default branch that is changed only by a reviewed merge), reviewed merges with an owners rule on the pipeline files (a change to `.launchway/` needs its owners' approval), and approval-gated grants for production secrets (a grant of a production secret waits for a second person's Clearance). The first exists as the rules of refs, where a protected branch can be pushed to only by those a rule names; the reviewed merge that would move it for everyone else, and the other two, do not exist yet.

What a Station checks: nothing about grants. The server withholds, and the Station resolves only the secrets present in the step's `secrets`, never by name from elsewhere. The ref rule below is checked again by the Station.

#### Which refs may use a secret

A pipeline file is read from the ref the Flight runs for, so whoever can push a branch can write what a step does with a secret. A secret is therefore usable only on the default branch of the repository the pipeline is linked to, and on the refs an administrator named in the pipeline (`secret_refs`: patterns on full ref names, such as `refs/heads/release/*` or `refs/tags/v*`; the protected refs of the repository, which the Git module now names in its lookup (`ProtectedRefs`), are not yet among the defaults). Whoever may push to a ref named in `secret_refs` can write a pipeline file there that uses these secrets, so the Git module holds such a ref as it holds the default branch: maintainers and Owners make and move it ([Refs that may use secrets](../git/transport.md#refs-that-may-use-secrets)). The answer that sets them says how many of the branches and tags that exist they cover, and the entry keeps the commit of the first ten, because the secrets go to what is there already. The default branch is the one the Git module says, asked each time a step is read; the `default_branch` column of the pipeline is not used for this, because whoever makes a pipeline writes it (and a pipeline can only be linked with the repository's own default branch). `secret_refs` are refused when a pipeline is made and are set only by their own route (`pipelinesSetSecretRefs`), which needs `pipelines.credentials` and a passkey of the last five minutes and is recorded in the trail. A pipeline linked to no repository is given no secrets. A Flight at any other ref is given none either: its step work says why in `secrets_withheld` (`unlinked` or `ref_not_allowed`) and lists no secrets. In them `**` is the same as `*`, within one part of the name: `refs/heads/release/**` gives a secret to `release/1` and not to `release/1/2`, unlike the [patterns of a trigger](definition.md#patterns-of-a-trigger). The patterns are matched on the whole name of the ref, so a tag named `main` (`refs/tags/main`) never matches the rule for the branch `main` (`refs/heads/main`), and a Flight at a commit matches none. The credential that clones the repository is not one of the step's secrets; it is given by a grant of the use `git`, above.

The server sends the full `ref`, the `ref_kind` (branch, tag, commit or pull) and the `event` (push, pull_request or manual) in the step work, and with each secret the `refs` patterns it may be used on. What a Station enforces, as a second line behind the server: it resolves a secret reference only for a step whose `ref` matches one of that secret's `refs`, comparing the whole string (`*` stands for any characters within one name of the ref, never across a `/`); a step with an empty `ref`, or whose `ref_kind` is commit, resolves none; and a rule of the Station's own ceiling that is limited by branch or event reads `ref`, `ref_kind` and `event` and fails closed when it is not sent. The Station writes what the server withheld at the head of the step's log (`secrets_withheld`, the names in `withheld`, the `grant_hint` and `credential_withheld`; names and the hint, never a value), so the first run that needs a grant says which one. A step that was read is never handed back by the Station when it stops: the server has begun it, and its lease ends it.

### Isolation and egress

The Station records every network destination a step reaches. An Organization may turn on an allow-list per step or pipeline, enforced by the Station; the default is "record" first. Fork and first-time Flights are restricted (STN-15).

### Capacity and autoscaling

A pool's autoscaler sets the Station count from queued and running steps, scales up at once, scales down after a stable window, and never removes a busy Station. Stations pre-pull images waiting steps will need and may keep warm pods for the most frequent kinds of step. Per-Organization execution quotas apply to hosted Stations.

### Local runs and CLI

`launchway run` runs a pipeline on a laptop with the same parser, planner and executors, answering Clearances and input steps in the terminal; `launchway validate` checks a file offline. The command line also enrolls and manages Stations and shows Flights.

## Data model

```mermaid
%% alt: A pool has Stations and join codes; a Station claims queued steps; each claim is a lease with a fence on the queue row.
erDiagram
  STATION_POOLS ||--o{ STATIONS : "has"
  STATION_POOLS ||--o{ JOIN_CODES : "issues"
  STATIONS ||--o{ QUEUE_ROWS : "claims with lease and fence"
```

*Figure: Station identity and claims are walled rows; a queued step exists only until its claim ends.*

| Planned table | Notes |
|---|---|
| `access.station_pools` | Pool, kind (build or deploy), Projects and events it serves. |
| `access.stations` | Identity, public key, labels, last seen, revoked. |
| `access.station_join_codes` | Code hash, pool, labels, uses, expiry, short-lived. |
| kernel queue rows | Class, priority, queued time, lease expiry, fence. |

## Failure modes

| Situation | What happens |
|---|---|
| Lease lost | The Station stops the step, discards its result and frees its pods. |
| Server unreachable | The step runs on; spool up to a visible size and age; the result is never dropped. |
| Secret store unavailable | Retried briefly, then the attempt is lost and queued again. |
| Image not allowed by policy or accept rules | Refused before the container starts. |
| Quota or cluster full | The step waits for room with the reason, up to a visible maximum wait. |
| Too big for the Station | Failed at once with both sizes named. |

## Limits

| Limit | Planned default |
|---|---|
| Lease life | 90 seconds until the step began and its Station renewed once, then as the next row says; renewed as often as the server asks: every 10 seconds unless an operator sets another time |
| A Station that cannot reach the server | keeps a step for 30 minutes since the last renewal (`silent_station_minutes`, 2 to 1,440), or for 90 seconds when the step is repeated after a loss or says `if_disconnected: stop`. The step is asked to end 20 seconds before that, and is ended by force 5 seconds before |
| Sending a step's log and files after it ended | tried for 5 minutes, or for as long as the step is kept if that is longer; then kept on the disk and tried again beside other work, the log and the artifacts until 1 hour after the step ended, the outputs and the result until 24 hours |
| A server that starts | calls no lease ended for the length of a common one, 90 seconds |
| Log line length | 64 KiB |
| One part of a log | at most 1 MiB, a beat of 2 seconds |
| A step's log | 100 MiB (`log_max_bytes`, 1 MiB to 1 GiB) |
| The logs of a Flight | 1 GiB (`log_max_flight_bytes`, 1 MiB to 64 GiB) |
| One named artifact | 1 GiB (`artifact_max_bytes`, 1 MiB to 4 GiB) |
| The artifacts of a Flight | 4 GiB (`artifact_max_flight_bytes`, 1 MiB to 64 GiB) |
| Files an artifact lists | 10,000 (`artifact_max_files`, 1 to 100,000) |
| Sets of files a step keeps | 10 |
| One read of a log | 16 MiB; 64 KiB as text; a wait of 20 seconds |
| Spool | 256 MiB and 15 minutes per step |
| Workspace in a pod | 4 GiB |
| Image build context | 2 GiB |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Secret values stay on the Station. | Values stored by the platform and sent per step. | The customer keeps custody; a platform breach exposes no value. | The customer runs a secret store the Station can read. |
| Signed requests over one session. | Long-lived bearer tokens; a second transport before measurement. | Revocable per Station; no token to leak. | Clock skew handling and key rotation on the Station. |
| Pod per step attempt. | Pod per Flight. | Isolation per step; services fresh per step. | Workspace copy in and out of each pod. |

## Verification

Not built. Planned: an end-to-end test of a Station against a Kubernetes cluster covering lease loss, Station loss, network loss with spool, masking of a secret in every output, and two Organizations isolated; a search of every store for a known secret value after a Flight (STN-5).

## Known limits

Hosted Stations for trying the platform, direct object-storage transfer from a Station, and the live relay between servers are specified as later slices on the [roadmap](../../roadmap.md).
