---
title: "Feature ledger: Pipeline execution"
level: reference
status: next
question: "Which capabilities does the platform specify in pipeline execution, and where is each specified?"
---

# Feature ledger: Pipeline execution

**In short.** 81 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Station protocol

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Station protocol messages cover lease, start, finish, heartbeat, leave, logs, warm, artifacts, caches, Launch work and state credential | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Protocol version and capability exchange between Station and server | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Station makes only outbound calls over HTTPS with JSON bodies, idempotency keys on retried calls and trace headers | Encrypted by default | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station reports a step still running and learns whether it was canceled; several failed beats in a row lose the lease | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Heartbeat kept separate from log flushing | Heartbeat never blocked by a log flush | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Finish call reports how a step ended (succeeded, failed, canceled, lost, refused, waiting) with cause, wait code, memory-killed flag and exit code | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A result sent again for a finished lease answers success | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Write requests carry idempotency keys and the first answer is replayed for a retention period, so a repeated write returns the first result | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Protocol response meanings: nothing or stop, lease lost, too large, conflict and refresh credentials | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Client and response size limits | Every limit a visible setting | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Transient server errors tell the Station to retry rather than that the deployment is gone | Retry signaled, not deletion | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Disk spool holds logs and results while the server is unreachable, flushed with retry back-off, results kept until accepted | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Leave call releases a Station's holds so others take over | - | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |

### Enrollment and identity

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Join code names a pool, labels, uses, lifetime, ephemeral flag and description; stored only as a hash and shown once | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Building |
| List unexpired join codes without values, create one with labels, limited uses, bounded lifetime and an ephemeral option, and revoke one | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Building |
| Join codes shown with copy commands for each platform | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Join proof signed over the join code and public key, with a per-address failure limit on joining | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Built |
| Outbound-only Station enrollment with a join code and key proof, no inbound port, returning identity, pool, kind and labels | Station keys and signed requests; no shared tokens | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Building |
| Requests signed with a short validity and a server nonce so no signed assertion is accepted twice by any server | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Building |
| Station identity record keeps public key, key age, who enrolled it, the code used, revoke reason and rotation request; revoked rather than deleted | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Building |
| Revocation checked on every request by any server; revoke takes the Station's leases and queues its held steps again | Immediate across the cell | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Built |
| Server-set fields never taken from the Station: Organization, pool, kind, authentication and identity | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Built |
| Enrolled Station is the only caller who may act on its lease or claim its id | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Built |
| Station on Linux, macOS and Windows with no Kubernetes needed | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| One-command join of a Station on a laptop or server, with a service unit | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station command-line options: enroll with a join code, concurrency, executor, labels, Kubernetes, secrets, health and metrics listeners, profiling, tracing, ephemeral cleanup and host-executor guard | Join codes and keys only; shared bearer tokens are gone | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station configuration from flags, environment, file and defaults in that order; unknown keys refused with the line; relative paths relative to the file | - | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |

### Claiming work

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Hand back a leased step that has not started so another Station can take it, also when a Station disconnects, same attempt | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Building |
| Long-poll lease request: first poll immediate, then long waits up to a cap, waiters grouped by pool, labels, features and accept rules | One signed stream on which the server offers work | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Fair wake: one waiter per queued step, longest-waiting first, matching Stations only, idle Stations found among busy ones, fruitless wakes passed on | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Building |
| Leases with time-to-live, heartbeat renewal and a fencing token | Fenced, time from the database clock | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Building |
| Lease grant carries lease id, Station, inputs and, for deploy kinds, a deadline | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Heartbeat and log appends both renew the lease and mark the Station seen | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Lost lease, unrequested cancel, lost outcome, retry, memory retry and capacity wait return the step to the queue with a not-before time | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Reaper on every server expires leases, approval and Launch deadlines and Flight time limits, recovers lanes and queues, and dispatches locks | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Expired lease deleted conditionally so exactly one server wins, the step requeued within a lost-attempt budget separate from retry | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Server restart gives every lease a fresh period so a working Station carries on and a gone one expires | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| A Station that learns its lease is lost stops the step and discards its result; late writes are refused | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Credentials for registry push and outside-host write-back minted only at lease time | Resolved on the Station from a reference | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Job contents cover step, image, script, environment, timeout, source, containers, sizing, workspace, library, reports, artifacts, cache and deploy, with secret references only | References only | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| A Station says when a step has started and when it is leaving | - | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Step queue claimed in a short indexed transaction without scanning every queued step | Indexed claim | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |

### Step execution

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Executors: host, rootless container sandbox, Kubernetes pod and a lightweight wrapper | One execution path; option injection in image names closed; deadlines on API calls | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Container executor: one container per step with workspace and step files mounted, services as sibling containers in a pod, resource flags and graceful stop | - | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Container executor detects the engine on its own and samples usage from control groups | - | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Cancel path: server flag, heartbeat, step cancel, executor stop, outcome canceled; a lost lease stops without a report; shutdown hands work back | - | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |

### Checkout

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Shallow checkout of the exact commit by default for Flights | Shallow by default | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Building |
| Detached checkout with tags available for describe | - | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Read-only per-Flight credential for clones of hosted repositories | Judged by the same rules as people, resolved on the Station from a reference | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credential for an outside host scoped to its origin, with resolved addresses pinned, never sent to other hosts | Resolved on the Station from a reference; ambient server credentials never used | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Built |
| Clone credential set for one process only and never written to the workspace | Resolved on the Station from a reference | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Built |
| Git hardening on the Station: argument lists never shell, environment allow-list, no system or user config, no prompts, dangerous settings overridden | - | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Built |
| Git hardening on the Station: safe transports only, process group killed on timeout, output and memory ceilings, credentials redacted | - | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Built |

### Workspace

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Workspace carried between steps on the Station's disk or as an archive of changed files, with size limits and merging of concurrent steps | - | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace layout on the Station: per-Flight workspace, step files, spool, identity, copies, library mirrors and staging, with a per-Flight lock | - | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |

### Images

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Image identity resolved to a digest, so one tag is never two meanings in cache keys | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image pull policy chosen per step with tag drift refreshed, and private registry pull secrets | Per-step policy with tag refresh | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry push credential verified when a Station starts, and registry-to-project mismatch caught at configuration time | Caught early | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry blobs encrypted at rest with keys held per Organization | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Built |
| Named outside registries with credentials from a secret store, pull credentials for listed Projects, certificate authority file and per-registry push rules | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |

### Logs

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Station batches log lines by time and buffer size and slows the sender when the server is behind | - | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Logs stored as growing compressed objects in storage, with a manifest and live relay, on customer storage where chosen | No log rows in the database | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Log append with an offset so repeated writes are skipped and gaps answered with what was received | Growing objects in storage | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Line batch and line size caps with a truncation marker; lines cut only on character boundaries | Cuts respect characters | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Per-step log size limit is a visible setting, and an over-limit Flight is still archived and pruned | Logs bounded and always archived | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Read a step's log with paging, a stream filter, tail, head or after a sequence number, never all at once | Growing objects in storage | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Live event stream of a Flight to the interface | Covered by the job queue and a push channel from the cell | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Live Flight and Launch updates carry the Organization and are filtered by it | Walled per Organization | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| A failed log fetch shows an error, not an empty No output | Error shown | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| A failed step keeps the last lines of its masked output as an excerpt, plus a sentence on why it failed or was skipped | - | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |

### Artifacts

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A step keeps artifacts by name, paths, retention and when to keep (success, failure or always) | - | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Keeping an artifact never changes a step's outcome | - | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts have a name, kind (ordinary, bill of materials, provenance, HTML report, test attachments), size, retention and a state of uploading, kept or ended | - | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact files keep path, size, checksum and mode; files kept twice are stored once by content within one Organization | Deduplication stays inside one Organization | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact limits per file, per step and per Flight, with retention default and maximum, all visible settings | Every limit visible | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Resumable chunked upload with begin, chunk and commit, checksum verification, restart after mismatch and already-kept files skipped, continuing on any server | Bytes go straight to storage with signed addresses | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact bytes stored in S3-compatible object storage | Never in or through the database | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Building |
| Download as a zip archive or one file with range requests, ETag and checksum header | - | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Step output files and streams are streamed, never read whole into memory | Streamed | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |

### Secrets

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Stored secrets sealed in columns by a keyring | - | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Built |
| A Station resolves a secret reference at the moment of use, with a size bound and a time limit, failing with one of a few typed causes that carry no text from the store, and hides the value from everything it writes | Resolved on the Station; the value never reaches the platform | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Built |
