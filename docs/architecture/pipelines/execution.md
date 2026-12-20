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
| STN-10 | A run-only credential (a clone token for a hosted repository, a registry credential) is given to the step that needs it, is usable only for that repository or registry, and expires with the Flight. | Credentials minted per attempt; mounted into one container. | A later step of the same Flight, and a later Flight, cannot use it. | Planned |
| STN-11 | A cache written by a Flight of a change (pull request, fork, draft) is never restored into a Flight of a protected branch. A sensitive cache is read only in its own scope. | Trust scope on every cache entry. | A pull request saves a cache; the main Flight misses it. | Planned |
| STN-12 | Artifact deduplication never crosses a repository scope or an Organization. | Content lookup by scope ([BLOB-11](../blob/index.md#invariants)). | Same bytes in two repositories are two objects. | Planned |
| STN-13 | A library version is fetched at most once per Station and once per Flight, from the platform's store, never from its Git repository and never per step. | A content-addressed cache on the Station. | Ten steps using one library cause one download. | Planned |
| STN-14 | The platform fetches nothing from a third party at run time: library versions, tool images, scanner images and their data come from the platform's store. | Intake: pulled in, scanned, approved, stored. | A Station with outside network refused still runs the native library. | Planned |
| STN-15 | A restricted Flight (a fork, a first-time contributor, an automation account) gets no secret, no Launch, no cache save and no push until a person grants "run with secrets", which is recorded. | Restriction flag on the Flight; Station refuses secret resolution for it. | A fork pull request's step with a secret is skipped as `restricted`. | Planned |
| STN-16 | A Flight's steps run on the Station that holds its workspace. Another Station takes over only after the holder is gone, and the step is told that earlier files are gone. | Workspace lease on the Flight. | Kill the holder; the next step runs elsewhere with a takeover notice. | Planned |
| STN-17 | A step lost with its Station is queued again at most the visible number of times, counted apart from `retry`. | Loss budget on the attempt. | Lose a Station repeatedly; the step fails with cause `infrastructure`. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Station program | `cmd/station` | Enrollment, the session, claims, executors, spool, masker, secret resolvers. |
| Station identity | `kernel/access` | Pools, join codes, Station records, signed requests, rotation, revocation. |
| Station items | `kernel/access/stations` | The generic queue of work for Stations: claims, leases, fences, finishes, waiting. |
| Stations module | `modules/stations` | Steps on station items, warm lists, autoscaling decisions. |
| Executors | `cmd/station/executor` | Kubernetes pod per step attempt; container engine; host (trusted only). |
| Secret resolvers | `cmd/station/secrets` | Kubernetes Secret first; connected secret managers next. |
| Git client | `cmd/station/git` | The only code that runs Git: no shell, no user configuration, no prompts, safe transports only. |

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
| `renew` | Renew every lease the Station holds in one call, only past half of their life. |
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

Cancel stops the step (terminate, a grace period, then kill) and reports `canceled`. An out-of-memory kill is detected and reported as such. The Station measures CPU and memory use for automatic sizing. A Station shutting down lets running steps finish within a grace period, then hands the rest back.

### Checkout

Cloning is an ordinary step, named `checkout`, inserted by the planner unless the author removes it (PIPE-26). It is a step of the native library, so it is versioned and tested like any other.

| Option | Default |
|---|---|
| Depth | 1 (shallow) for Flights; `0` for full history |
| Sparse paths | none |
| Submodules | off; on, or recursive, with safe transports only |
| Large files | off; on fetches them |
| Ref | the Flight's commit, detached |

A clone is shallow by default, with full, sparse, submodule and large-file options. The credential is the run-only token for a hosted repository (STN-10) or a reference resolved on the Station for an outside host. It is passed to Git for that process only, scoped to the host, never written to the workspace's configuration, and removed from any error text.

The Git client on the Station is written and tested, and the Station does not call it yet (status: building). These rules are in the code:

- **A credential belongs to addresses.** Each credential a Station holds lists where it may be sent. An entry is `host`, `host:port` (the port is 443 when left out), or either followed by a path prefix of one or more segments, such as `github.com/acme` or `git.example.com:8443/team/app`. An entry without a prefix covers the whole host. With a prefix, the clone address must have a path that equals the prefix or lies under it at a segment boundary, so `/acme` does not cover `/acme-evil`. The host is compared without regard to case and the path exactly. An address whose path holds a `.` or `..` segment, an empty segment (one trailing slash is dropped first, a second is refused), a backslash, or an encoded slash, backslash, dot or percent is refused and not normalized; other encoded characters, such as `%20`, are accepted. The Station checks the list before it reads the value, so any other address is refused first. A credential with no entry goes nowhere. The header is scoped to the entry's address including its prefix, so Git itself sends it only under that prefix. When several entries match, the longest prefix wins: with `host/team` and `host/team/app` both listed, a submodule at `/team/lib` gets no credential, which is stricter and fails closed. A submodule on the same host is held to the same rules as the clone address: a path that is not plain, or that is outside the prefix, is refused with an error and the checkout fails, instead of going on without the credential.
- **A minimum Git version.** When the Station's Git client starts, it runs `git version` and refuses to run below 2.55.1. Older Git ignores, without a word, the per-clone settings that pin addresses, refuse redirects and scope the credential to one host. The Git program must be given as an absolute path.
- **An address policy.** Only `https` addresses are accepted, and `http` only when the source opts in; Git's own `http` protocol setting stays off otherwise. Any other scheme, including a Windows drive path, is refused. A local path or `file://` address is accepted only when the Station is set to allow local repositories, which production leaves off. Git is told never to follow a redirect on its own connections. Downloads of large files use a separate network stack that does not yet follow this rule, so large files are not yet held to the redirect and address rules (status: planned). A submodule may be on the clone's own host, or on a host the server listed for that source, and nowhere else. A source that pins addresses must pin its own host and port.

### Workspace

A Flight's workspace is carried between its steps (STN-16): on the Station's disk, copied into each step pod and only changed files copied back, with `workspace.exclude` left out. A step with its own `station` gets its own workspace. Resume keeps the workspace for a visible period. Workspaces untouched for a day are removed.

### Images

A step names any image the Organization's image policy allows. The image is resolved to a digest at start (STN-7). Which sources are allowed by default was [decided](../../open-decisions.md) on 2026-12-13: a connected registry pinned to a digest from day one, with intake (pull in, scan, approve, store) as the default once the platform's registry exists.

The `image` step kind builds with a container image builder the Station connects to, never inside the step pod: build context from the workspace, multi-platform output, layer cache per trust scope, a bill of materials, provenance written by the Station, signing with a key the step never sees, a scan before push. Pull requests and drafts never push. Pushing to the platform's registry or to a connected registry uses a run-only credential (STN-10), which is a [vault entry](../vault/index.md) of the registry use, bound to the registry's host. The native library ships supported tool images, and a starter pipeline builds a person's own tool image.

### Services

Service containers run in the step pod (or the container engine's pod) beside the step, started fresh per step, with readiness checks. A step lists the services it needs.

### Logs

Lines from standard output and error are masked whole before they are split, cut at a visible line length, and written as parts of the attempt's log object (STN-8). The first slice writes a part every few seconds and the live view reads stored parts; at scale, parts are larger and a relay between servers carries live lines. The Flight page offers search within a step and across Flights, line permalinks, a warning when a step has printed nothing for five minutes, the structured failure cause and the last lines of a failure.

What is built: the step's output goes through the masker into the Station's own file for the item, and the Station reads that file and sends it as parts of the growing object `log` of the step item, under the fence of its claim, at the next offset, in parts of at most 1 MiB, at every beat of two seconds and when the step ends. The file is the spool: a part the server did not take is read from the file again at the same place, and the server keeps a part it holds once, so a server that is gone for a while loses no byte and keeps none twice. The Station ends the object with its size and the SHA-256 of what it sent before it reports the step's result; the module notes the log on the attempt (`log_object_id`, `log_bytes`, `log_complete`) in the unit that accepts the result, and only the object of the fence it accepts. A log past its limit (the setting `log_max_bytes`, 100 MiB, or the Station's own bound) stops growing with one last line that says so, and the step goes on. A server that refuses the Station (it lost its hold) ends the sending and no log is ended: the step is never failed for its log.

A member reads a log through `pipelinesReadStepLog`, a file answer of the media type `text/plain` (nosniff, never an attachment): the whole log, a part by `offset` and `length`, the last bytes by `tail`, or the part a `Range` header names (206, and 416 with the length of the log when the range starts past it). While the step runs the answer holds the bytes durable when the read began, and `wait_ms` (at most 20 seconds) holds it until there are bytes past the offset, the attempt ends or the time is up; a read at the end of the log is an empty answer. `X-Log-Size` and `X-Log-Complete` say how long the log is now and whether the Station ended it. One read gives at most 16 MiB. `pipelinesReadStepLogText` gives at most 64 KiB of the log as JSON text, cut to whole characters, with the offset to ask for next: it is what an agent's tool reads, and the file form has no tool. Both are reads that are recorded (the first 20 of a caller in a minute one by one, the rest counted), and both ask for `pipelines.read`.

### Artifacts

A step's `artifacts` are staged, hashed and uploaded with resumable, checked transfers into blob objects of the kind `artifact`, under the Organization's quota and retention. `fetch` places earlier steps' files before a step runs. Keeping a file never changes a step's outcome; failing to fetch one fails the step. HTML report folders are published per Flight and served from an isolated origin. In the first slice bytes pass through the server; before the scale targets, the Station writes directly to object storage under a key the platform derives.

What is built: a step names at most ten sets of files, sorted by name; the Station packs each set from the workspace into one tar file, through `os.Root` so a link that leads out of the workspace is never followed and only regular files are taken, sends it whole to the slot the set's place in the list gives it (`artifact-1` to `artifact-10`) in the parts the server says, ends it with its size and SHA-256, and lists the files of each set (path, size, SHA-256, mode) in the result. A set that cannot be kept (more files than `DefaultArtifactFiles`, a file past `DefaultArtifactFileBytes`, a set past `DefaultArtifactBytes`, a server that refuses) is left out and said in the Station's log. The module, in the unit that accepts the result, keeps each set that is there and within its settings: it reads the size from the blob part and not from the Station, refuses a list of files that is not plain (paths relative and inside the workspace, each once), and records the sets it kept in `pipelines.artifacts`; a set that is not kept is recorded as `pipelines.artifact_dropped` with the reason, and its object is let go of. The artifacts of a Flight are kept up to `artifact_max_flight_bytes` (4 GiB): the first ones are kept and one that would pass it is not. `pipelinesListFlightArtifacts` lists them with their files, and `pipelinesDownloadArtifact` gives one as a tar file, an attachment of the type `application/octet-stream` under the name `<artifact>.tar`, with `Range` for a part. Each download is an entry of the Organization's ledger (who, which Flight and which artifact, never what was in it).

Logs and artifacts live 90 days (the kinds `pipelines-log` and `pipelines-artifact`); a deleted log can be taken back for an hour and an artifact for a week, and an Organization changes the lifetime and the window in its placement of the kind. Both are encrypted under the Organization's keys and erased with it.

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
| Lease life | 90 seconds, renewed past half |
| Station-loss budget | 3 |
| Log line length | 64 KiB |
| One part of a log | at most 1 MiB, a beat of 2 seconds |
| A step's log | 100 MiB (`log_max_bytes`, 1 MiB to 1 GiB) |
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
