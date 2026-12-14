---
title: "Feature ledger: Pipeline execution"
level: reference
status: next
question: "Which capabilities of the original Launchway in pipeline execution does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Pipeline execution

**In short.** 381 capabilities of the original in this area: 277 kept, 100 improved, 4 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Station protocol

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Station protocol messages cover lease, start, finish, heartbeat, leave, logs, warm, artifacts, caches, Launch work and state credential | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Protocol version and capability exchange between Station and server | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Enrolled-agent principal with an attestation slot, pull and report | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Upgrade path to the next Station protocol version and certificate-based transport with rotation | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Station makes only outbound calls over HTTPS with JSON bodies, idempotency keys on retried calls and trace headers | Improved: encrypted by default | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| One long-lived outbound encrypted stream per Station, resumable, over the standard encrypted port | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station starts a Flight through the protocol | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station reports a step still running and learns whether it was canceled; several failed beats in a row lose the lease | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Start call returns whether to cancel | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Heartbeat kept separate from log flushing | Improved: heartbeat never blocked by a log flush | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Finish call reports how a step ended (succeeded, failed, canceled, lost, refused, waiting) with cause, wait code, memory-killed flag and exit code | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Finish call also carries outputs, failure excerpt, tests, findings, coverage, collected reports, deploy facts, image record, caches, notes, usage and AI results | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A result sent again for a finished lease answers success | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A too-large result is retried without report files | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Write requests carry idempotency keys and the first answer is replayed for a retention period, so a repeated write returns the first result | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Protocol response meanings: nothing or stop, lease lost, too large, conflict and refresh credentials | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Client and response size limits | Improved: every limit a visible setting | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Transient server errors tell the Station to retry rather than that the deployment is gone | Improved: retry signaled, not deletion | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Disk spool holds logs and results while the server is unreachable, flushed with retry back-off, results kept until accepted | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Spool flush tolerates lines older than the maximum age | Improved: no crash | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Config jobs and config-done routes for application configuration delivery | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Verify lease and interval routes for verification Stations | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Pull-request write-back route for GitOps changes | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Rolling-upgrade gate: servers and Stations of different versions coexist and a server leaves a Flight alone until it understands its newest records | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| A Station asks in batches for the state of Flights it holds work for, so it can remove workspaces of finished Flights | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |
| Leave call releases a Station's holds so others take over | Kept | [Pipeline execution: Station protocol](../../architecture/pipelines/execution.md#station-protocol) | Planned |

### Enrollment and identity

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Join code names a pool, labels, uses, lifetime, ephemeral flag and description; stored only as a hash and shown once | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| List unexpired join codes without values, create one with labels, limited uses, bounded lifetime and an ephemeral option, and revoke one | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Join codes shown with copy commands for each platform | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Join proof signed over the join code and public key, with a per-address failure limit on joining | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Outbound-only Station enrollment with a join code and key proof, no inbound port, returning identity, pool, kind and labels | Improved: Station keys and signed requests replace shared runner tokens | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Requests signed with a short validity and a server nonce so no signed assertion is accepted twice by any server | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Short-lived access tokens exchanged for signed assertions | Replaced by signed requests from the Station key, with no long-lived bearer token | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Shared Station tokens, pool tokens and three credential kinds, with an option to require identity | Replaced by Station keys and signed requests for every Station | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Deploy pool credential limited to Launch work and the pool's targets | Replaced by Station keys and signed requests scoped to the pool | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station identity record keeps public key, key age, who enrolled it, the code used, revoke reason and rotation request; revoked rather than deleted | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Key rotation on a schedule or on administrator request, new key written beside the old, crash-safe | Improved: signed handover proving both keys | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Clock-skew tolerance with server time reported so the Station corrects its offset | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Revocation checked on every request by any server; revoke takes the Station's leases and queues its held steps again | Improved: immediate across the cell | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Server-set fields never taken from the Station: Organization, pool, kind, authentication and identity | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Enrolled Station is the only caller who may act on its lease or claim its id | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Ephemeral Stations that revoke themselves on leave | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Token prefixes that secret scanners recognize | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Accept rules checked before anything runs: Projects, repositories, images and digests, executors, environments, pull requests, drafts, maximum timeout and denied environment names | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Accept list lives in the Station's own file and the server cannot change it | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Accept rules reported to the server so it avoids offering refused work | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Refusal is an outcome that is audited and shows its reason | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station labels from configuration and join code; a pipeline selector needs all labels; a step selector gives its own Station and workspace | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station features such as image building and AI so a Flight waits for a capable Station | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Live Station roster with kind, executor, operating system, architecture, version, pool, labels, targets, features and accept rules, pruned when stale | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Stations page listing online, offline and revoked state, pool, labels, key fingerprint and age, accepts, running work, last seen, pool autoscaler status and summary | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Rotate key and revoke with a reason from the Stations page, with a pools table | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Add-Station wizard that polls for the first appearance | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| A Station that never connects shows a reason rather than an endless spinner | Improved: reason shown | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| A Station reports a permanent refusal differently from a network error | Improved: distinct readiness message | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station pools of kind build or deploy with Projects, events, targets, labels, system selectors, require-identity and release-first settings; a default pool always exists | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station pools for macOS, Windows, GPU and mobile builds | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station on Linux, macOS and Windows with no Kubernetes needed | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Customer-side site agent: outbound only, relaying, with local stores, the one program touching customer systems | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Deploy Station pool with deploy rights and a target observer | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| One-command join of a Station on a laptop or server, with a service unit | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station doctor command that checks its own setup | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station command-line options: enroll with a join code, concurrency, executor, labels, Kubernetes, secrets, health and metrics listeners, profiling, tracing, ephemeral cleanup and host-executor guard | Improved: join codes and keys only; shared bearer tokens are gone | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Admin commands to list, join, revoke and rotate Stations | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station configuration from flags, environment, file and defaults in that order; unknown keys refused with the line; relative paths relative to the file | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station settings for spool, warm images, proxy, accept rules, Kubernetes, secrets, reports, images, deploy and health sources | Improved: every limit a visible setting | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station packaged as a system package, service unit, install script and chart | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station self-update from a signed channel with version window, waves, atomic swap and rollback | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station auto-update on hosted pools; expiry published as API data; notice to self-hosted owners | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Station pool update policy | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Customer-held job-policy hook on a Station | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |
| Role for managing Stations | Kept | [Pipeline execution: Enrollment and identity](../../architecture/pipelines/execution.md#enrollment-and-identity) | Planned |

### Claiming work

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Hand back a leased step that has not started so another Station can take it, also when a Station disconnects, same attempt | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Pool and label hints on a Flight steer its steps to matching Stations | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Step goes only to Stations with the needed feature | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Long-poll lease request: first poll immediate, then long waits up to a cap, waiters grouped by pool, labels, features and accept rules | Improved: one signed stream on which the server offers work | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Fair wake: one waiter per queued step, longest-waiting first, matching Stations only, idle Stations found among busy ones, fruitless wakes passed on | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Periodic sweep so steps queued on other servers are found | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Idle Stations preferred over busy ones for new Flights | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Flight affinity sends all steps of a Flight to the Station holding its workspace | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Takeover by another Station only after the holder is silent, from a fresh workspace with a warning, logged with where the Flight moved | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Restarted Station does not adopt a running step: the lease is gone and the step runs again once | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Leases with time-to-live, heartbeat renewal and a fencing token | Improved: fenced, time from the database clock | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Lease grant carries lease id, Station, inputs and, for deploy kinds, a deadline | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Heartbeat and log appends both renew the lease and mark the Station seen | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Lost lease, unrequested cancel, lost outcome, retry, memory retry and capacity wait return the step to the queue with a not-before time | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Reaper on every server expires leases, approval and Launch deadlines and Flight time limits, recovers lanes and queues, and dispatches locks | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Expired lease deleted conditionally so exactly one server wins, the step requeued within a lost-attempt budget separate from retry | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Server restart gives every lease a fresh period so a working Station carries on and a gone one expires | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| A Station that learns its lease is lost stops the step and discards its result; late writes are refused | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Draining server answers nothing; a disconnect during a lease releases it | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Urgent release lane for deploys, rollouts and steps after a Clearance, ordered first in pools that say so | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Credentials for registry push and outside-host write-back minted only at lease time | Improved: resolved on the Station from a reference | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Job contents cover step, image, script, environment, timeout, source, containers, sizing, workspace, library, reports, artifacts, cache and deploy, with secret references only | Improved: references only | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| A Station says when a step has started and when it is leaving | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Placement by free CPU and memory; a personal machine holds back | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Cache-aware placement and a Git-cache role for a site Station | Kept | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |
| Step queue claimed in a short indexed transaction without scanning every queued step | Improved: indexed claim | [Pipeline execution: Claiming work](../../architecture/pipelines/execution.md#claiming-work) | Planned |

### Step execution

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Executors: host, rootless container sandbox, Kubernetes pod and a lightweight wrapper | Improved: one execution path; option injection in image names closed; deadlines on API calls | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Host executor runs a process group with a minimal environment for trusted pipelines only, refusing services, resource asks and custom steps | Improved: isolation stated on the Flight; limits enforced or the step refused | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Container executor: one container per step with workspace and step files mounted, services as sibling containers in a pod, resource flags and graceful stop | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Container executor detects the engine on its own and samples usage from control groups | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Kubernetes executor: one pod per step attempt with step, helper, service and optional init containers, reserving only what the step needs | Improved: reservation per step, not per Flight or stage | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Restricted pod security by default: non-root, no privilege escalation, all capabilities dropped, runtime-default seccomp, private home | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Passwd entry overlay through an init container so any user ID works | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Crash-looping pods and bad images fail the step with their own reason | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Workspace handed into a pod and only changed files handed back, with size caps | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Quota-aware start waits for room, fails at once with both numbers when a step can never fit, and names the cause | Improved: cause shown | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Pod reaper removes leaked pods of finished, unknown, orphaned, overage or lease-lost Flights and keeps failed pods for debugging | Improved: removes only its own Station's pods | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Pod priority classes for build and urgent release-lane work | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Out-of-memory detection that reports a memory-killed cause | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Out-of-memory kill retried once with doubled memory | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Tools setting places helper tools read-only in the step container, checked at start, refused on the host executor | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Image-build, deploy, AI and verify step modes | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Cancel path: server flag, heartbeat, step cancel, executor stop, outcome canceled; a lost lease stops without a report; shutdown hands work back | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Graceful shutdown with a grace period that hands work back | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Health endpoints for liveness and readiness on a Station | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Vitals watchdog that exits a stalled Station, including one whose lease loop is stuck | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Metrics, profiling and tracing listeners on a Station | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Proxy and custom certificate authority support in the Station HTTP client | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |
| Trace context propagated from the Flight to the Station and back | Kept | [Pipeline execution: Step execution](../../architecture/pipelines/execution.md#step-execution) | Planned |

### Checkout

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Shallow checkout of the exact commit by default for Flights | Improved: shallow default; the original only did full clones | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Full-history, sparse, partial, submodule and large-file checkout options, and no checkout, set by a checkout control key | Improved: added to the original's full clones | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| A step can tell whether its checkout is shallow or has full history | Improved: exposed | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Detached checkout with tags available for describe | Kept | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Fork and pull request heads reachable for a Flight clone | Improved: pull refs fetched explicitly when needed | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Read-only per-Flight credential for clones of hosted repositories | Improved: judged by the same rules as people, resolved on the Station from a reference | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credential for an outside host scoped to its origin, with resolved addresses pinned, never sent to other hosts | Improved: resolved on the Station from a reference; ambient server credentials never used | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credential set for one process only and never written to the workspace | Improved: resolved on the Station from a reference | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Clone credentials for an outside host never handed to restricted or fork Flights | Improved: withheld | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Library repositories hosted here get their own read credentials | Improved: resolved on the Station from a reference | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Git hardening on the Station: argument lists never shell, environment allow-list, no system or user config, no prompts, dangerous settings overridden | Kept | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Git hardening on the Station: safe transports only, process group killed on timeout, output and memory ceilings, credentials redacted | Kept | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Per-Station bare mirror per repository so clones fetch only new objects, with partial and sparse checkout | Improved: reference mirror and filtered fetch | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |
| Directory source for local runs refused on remote Stations | Kept | [Pipeline execution: Checkout](../../architecture/pipelines/execution.md#checkout) | Planned |

### Workspace

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Workspace carried between steps on the Station's disk or as an archive of changed files, with size limits and merging of concurrent steps | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace content-addressed so steps do not re-clone | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace exclusion list for what carries between steps | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace moves with a Flight when another Station takes over: new workspace id, fresh checkout | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace layout on the Station: per-Flight workspace, step files, spool, identity, copies, library mirrors and staging, with a per-Flight lock | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Libraries mirrored into the workspace per address, one fetch at a time, commit-pinned, executable bits kept and size-limited | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Workspace garbage collection removes workspaces older than a day | Improved: never removes a workspace in use | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Resume keeps the workspace for a limited time, refused after a deployment opened; a re-run uses a fresh checkout | Kept | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |
| Path joins in a shared workspace resist symlink swaps | Improved: path checks and use are one step | [Pipeline execution: Workspace](../../architecture/pipelines/execution.md#workspace) | Planned |

### Images

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Image identity resolved to a digest, so one tag is never two meanings in cache keys | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image build through a rootless container image builder per build, never inside the step pod | Improved: builder chosen by trust level; multi-tag push safe | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Builder daemon run by the operator over mutual TLS, one builder per platform allowed, permitted by the executor accept list | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image-build mode of a Station: no script, builder client | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Multi-platform image output as an OCI layout pushed by the Station, with multi-architecture index and digest outputs | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Build context from the workspace with multi-stage target and platform list; paths cannot escape the workspace | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Build context ignore rules, size and file count limits, an error naming the biggest kept directories, and refusal of expansion bombs and hostile archives | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Build arguments from literals, Flight id, step output or input | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Build secrets passed to the image builder by reference, passing only over the builder session, never into pods, layers, logs, events or the database | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image tags across several registries including the built-in one; a tag naming none uses the built-in registry | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Pull requests and drafts never push images or write build cache | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image names that look like options are refused | Improved: option injection closed | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image scan inside the builder with fail threshold and report or enforce mode, failing before push, and a bill of materials | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Scanner image pinned and vulnerability databases mirrored; scan steps never taken from build cache | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image signing with the Station's own key that steps never see, or a secret-store key, with signatures and attestations | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Keyless image signing | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Build provenance written by the Station as a signed statement; bill of materials and provenance kept as artifacts | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image build cache per trust scope, with a protected scope written only by default-branch pushes and fork pull requests importing only their own | Improved: one tag per scope, not a single mutable tag | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image build cache kept in a registry repository, named separately from step caches | Improved: renamed to build cache | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Station accept rule that refuses images not on its list or, when set, not named by digest | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image pull policy chosen per step with tag drift refreshed, and private registry pull secrets | Improved: per-step policy with tag refresh | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry push credential verified when a Station starts, and registry-to-project mismatch caught at configuration time | Improved: caught early | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Built-in registry credential issued per Flight | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Live build progress output | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image step outputs and record: digest, image, tags, whether pushed and whether signed | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image names, tags, digests and platforms recorded per build so the Flight that built a digest is found; records outlive the Flight | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| A step can run in the image the same Flight built | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Images tab on a Flight: digest, size, platforms, tags, signature, build, vulnerabilities and download | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image detail: where it came from, base images, signature and bill of materials, findings by severity and where it is deployed | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Image lookup by digest, reference, tag or component, with a latest-image card and the Flight that built each | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Mobile builds for Android, iOS and macOS | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Built-in OCI registry with push and pull, holding images and chart packages, needing no configuration | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry page: push and pull instructions, repositories with quota meters, image delete and the policy in force with where each part comes from | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| List a repository's images newest first with digest, tags, size, platforms, creator, Flight, signature, bill of materials and vulnerability counts; inspect a manifest | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Inspect an image or OCI artifact by tag or digest with attachments, platforms and pull reference | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Delete an image or only a tag, by a Repository administrator, refused for an immutable tag or protected image | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry policy at installation, Group or Repository level: quota, retention and immutable tags; a Repository administrator may lower but not raise the quota | Improved: caps are visible settings | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Retention rules by untagged days, keep last N and keep tags, with a preview showing the reason for each deletion candidate before running | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Tags per repository capped by default; untagged manifests stay until an opt-in retention policy removes them; expired uploads removed; uploads resumable on any server | Improved: caps and retention are visible settings | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry status: on or off, address, host to write before a repository, plain HTTP or not, blob store, limits and repository count | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry blobs encrypted at rest with keys held per Organization | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Built |
| Registry blobs shared inside one Organization only, so deduplication never crosses Organizations | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| A registry manifest records the Flight that pushed it, protecting that Flight from pruning, with artifact type, annotations and a subject for attachments | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry garbage collection with a dry run listing blobs, bytes and strays, one server at a time, and the last report shown | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry replication, outside-registry connections, copy by digest and pull-through | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Named outside registries with credentials from a secret store, pull credentials for listed Projects, certificate authority file and per-registry push rules | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Registry push rules and robot credentials per Project | Kept | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |

### Services

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Service containers run beside a step as sidecars with command, environment, CPU and memory, in the step pod or the container engine's pod | Kept | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Planned |
| Service readiness by command, TCP or HTTP; the first step starts only when all its services are ready, with clear mistakes reported | Kept | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Planned |
| A step lists the services it needs; only those start, fresh for each step | Kept | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Planned |
| Service container logs streamed to the Flight | Kept | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Planned |
| Warning when many steps use the same service | Kept | [Pipeline execution: Services](../../architecture/pipelines/execution.md#services) | Planned |

### Logs

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Station batches log lines by time and buffer size and slows the sender when the server is behind | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Logs stored as growing compressed objects in storage, with a manifest and live relay, on customer storage where chosen | Improved: no log rows in the database | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Log append with an offset so repeated writes are skipped and gaps answered with what was received | Improved: growing objects in storage | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Line batch and line size caps with a truncation marker; lines cut only on character boundaries | Improved: cuts respect characters | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Per-step log size limit is a visible setting, and an over-limit Flight is still archived and pruned | Improved: logs bounded and always archived | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Partial lines from progress output held until complete or idle, unless their tail could be a secret prefix | Improved: partial lines joined | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Read a step's log with paging, a stream filter, tail, head or after a sequence number, never all at once | Improved: growing objects in storage | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Live event stream of a Flight to the interface | Replaced by the job queue and a push channel from the cell | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Live Flight and Launch updates carry the Organization and are filtered by it | Improved: walled per Organization | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| A failed log fetch shows an error, not an empty No output | Improved: error shown | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Inspect bodies stored in object storage | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| A failed step keeps the last lines of its masked output as an excerpt, plus a sentence on why it failed or was skipped | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Structured step cause: analysis, rollout or sync failed, timeout, script exit, refused, Station lost, no Station, command failed, could not run, other | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Attempt failure cause (exit, timeout or infrastructure) derived from what the Station reports, with custom-step notes | Improved: structured cause from the Station | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Flight page shows the running command, time since the last output line, CPU and memory | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Warning when a step has printed nothing for five minutes | Improved: shows the reason it is quiet | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Log viewer with colored terminal output and collapsible groups, folding by section, with the failed step open | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Log viewer toolbar: find with previous and next, regex and case toggles, timestamps, wrap, follow with jump to live, raw view and raw download | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Log viewer for very large logs: virtualized window, load older, jump to latest, screen-reader live announcement | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Error-first view with error gutter markers | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Highlight of lines absent from the last good Flight | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Secrets shown as masked with a lock chip, and an explanation when a log has expired | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Dropped-lines notice | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Line permalinks and copy link to a line or line range | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Search within one Flight's logs, case-insensitive, across every step's newest attempt, streamed so hits open the step at the line | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |
| Cross-Flight log search page with text, Project, branch and days back, streamed matches and stop | Kept | [Pipeline execution: Logs](../../architecture/pipelines/execution.md#logs) | Planned |

### Artifacts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| A step keeps artifacts by name, paths, retention and when to keep (success, failure or always) | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Keeping an artifact never changes a step's outcome | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts have a name, kind (ordinary, bill of materials, provenance, HTML report, test attachments), size, retention and a state of uploading, kept or ended | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact files keep path, size, checksum and mode; files kept twice are stored once by content within one Organization | Improved: deduplication stays inside one Organization | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact retention runs from upload completion; an artifact ends by expiry, deletion, Flight pruning or quota, with the reason recorded | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact retention and a per-Repository byte quota with usage shown | Improved: retention and quota are visible settings, with the reason a store is full | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact limits per file, per step and per Flight, with retention default and maximum, all visible settings | Improved: every limit visible | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Resumable chunked upload with begin, chunk and commit, checksum verification, restart after mismatch and already-kept files skipped, continuing on any server | Improved: bytes go straight to storage with signed addresses | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact bytes stored in S3-compatible object storage | Improved: never in or through the database | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Building |
| Move stored artifact bytes between stores, resumable | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Typed and file outputs stored as blobs | Improved: stored in blob storage | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Fetch artifacts of earlier steps, including transitive needs, by name, destination and loop member, checksum verified; a failed fetch fails the step | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| File or directory outputs replace fetch for hand-off between steps | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Fetch a file of an earlier artifact for a step's fetch setting | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Step-level test results and artifacts passed across stages | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts tab per step with state chips, a file table with size and checksum, download of one file or all as an archive | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Download as a zip archive or one file with range requests, ETag and checksum header | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Delete a Flight's kept artifact with confirmation; list kept artifacts with their files | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Read part of an artifact file as text by offset and byte limit | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifacts tree with size, checksum, preview and retention; annotations as Markdown cards | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Show where the artifact store keeps artifacts and how full it is, with a storage meter | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Report collection of tests, findings, coverage and bill of materials after a step | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Reports collected even when the step failed, timed out or was canceled, but not when the lease was lost | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Hosted HTML reports behind freshly signed short-lived links scoped to one report, with an optional separate origin and a sandboxing content policy | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Reports tab shows HTML reports in a sandboxed frame with signed addresses relinked on a timer | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Hosted HTML reports served with size and concurrency limits | Improved: limits visible | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Artifact catalog with search, formats, build info, download rights and promotion with a Clearance | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Package stores for common language ecosystems and generic files, with proxy and group repositories | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Placement of logs, artifacts, caches and images per customer, with visible retention and an undo window | Kept | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Step output files and streams are streamed, never read whole into memory | Improved: streamed | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |
| Publishing is one step with a short-lived credential | Improved: short-lived credential | [Pipeline execution: Artifacts](../../architecture/pipelines/execution.md#artifacts) | Planned |

### Caches

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Step cache entries with name, paths, key from files, text or tool versions, fallback, save mode, sensitive flag, share flag and maximum age | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache key built from author inputs, image identity, tool versions, operating system, architecture and cache name | Improved: versions and image in the key | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache key derived from declared inputs and checked again on save against the key used on restore | Improved: key from declared inputs, checked | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache restore before the script and save after | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Immutable cache entries stored as archives in blob storage with name, key, platform, size, content digest and hit count | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache generations: a newer one is saved when cached paths changed, restore takes the newest, and a maximum age restarts the chain | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache growth capped; eviction never deletes an entry in use | Improved: growth capped | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache scope (default, branch, pull request) worked out by the server and never stated by a Station, with per-pipeline isolation | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| A Flight reads its own scope then the default and writes only its own; pull request and draft Flights never write default scopes | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Trust scopes (protected, branch, pull request, fork, draft) that never write upward | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Default-scope cache not readable by pull request code; credential-named files refused | Improved: trust scopes | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Sensitive caches read only from the scope that wrote them | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| A cache is shared between pipelines or steps only when named shared, so a lint pipeline cannot seed a release pipeline | Improved: explicit sharing | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache lookup: exact key in the Flight's scope then the default, or the newest entry of the name and platform; restore from an offset | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Fallback keys are bounded and never grow forever; restore is a seed with the resolution recorded | Improved: bounded | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Secrets in cached paths refused; cache commands never run with step secrets | Improved: cache commands never run with step secrets | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Git directory refused as a cached path | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache keys prefixed per Organization so caches never cross Organizations | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache quota per Repository with least-recently-used eviction, pull request entries first, idle pruning and cleanup of stalled uploads | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache policy for installation and per Repository: enabled flag, entry size, byte quota, idle days and maximum age, showing whether default or set | Improved: every limit a visible setting showing where its value comes from | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Override or clear the cache policy for one Repository | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache usage counts and hit counting with last-used time | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| What the Flight restored from cache: entry key, age and generation, shown on the Flight | Improved: shown on the Flight | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache never changes a step's outcome; cache results are recorded | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache rules: never silently older than asked, only speeds up and never changes a result, says where it is not guaranteed | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache recipes per build tool, so keys come from the recipe, not the author | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Immutable versus mutable-reference classification per tool recipe; mutable references re-resolved every build, and an exact hit never serves stale | Improved: freshness rule enforced | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Signed and encrypted cache entries | Improved: entries encrypted at rest | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache integrity: checksum per chunk and whole entry, regular files only, safe placement of hostile archives | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache restores keep modification times, symlinks and permissions | Improved: preserved | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Upload cache entries in chunks with begin, commit and download, declaring name, key, platform, size and checksum; entries never change | Improved: bytes go to object storage, not through the database | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Discard a cache entry a Station proved damaged so the next Flight saves a good one | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Build caches page with quota meter, entries table (scope, platform, size, last used, hits, writer) and per-entry or per-cache delete | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Per-step cache results showing restored, expired and key composition | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache section on the Flight page, cache warnings as findings, and cache settings with locks | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| End one cache entry, or every entry of a named cache in all scopes and keys | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache list, delete and policy through command line, API and MCP | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache lint warnings: build outputs, whole tool home, key without lock file, fallback without maximum age, credential path, save always, dependency folders | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache bytes placed by the customer on the Station side; hosted side holds counters only; default retention counts from last use | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Existing cache keys keep working through a migration | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Hosted remote build caches speaking common build-tool protocols, including for monorepo build tools | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Registry pull-through cache for images and packages that never serves a stale mutable version | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Container layer caching and remote caches for build tools | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Site cache next to Stations | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Step-result reuse across Flights | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Automatic inference of caching for common tools | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Build intelligence that learns from past Flights, with a content-addressed operation cache | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |
| Cache self-test | Kept | [Pipeline execution: Caches](../../architecture/pipelines/execution.md#caches) | Planned |

### Secrets

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Secret references name store, key and field and are resolved on the Station immediately before the step; the server holds references only | Improved: no value ever reaches the server | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Secret references shown per step as store, key and field, never as values | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Secret variable type whose values are never shown | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Station secret stores: Kubernetes Secret in its namespace, environment, file directory and outside secret managers with several login methods | Improved: resolved on the Station from a reference | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Built-in sealed store for user secrets | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Stored secrets sealed in columns by a keyring | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Built |
| Secret store outage retried with doubling pause, then outcome lost for re-run; missing or denied is a failure and not retried | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Limited stores usable only on push events and named branches, with allow-lists by Project, key, branch and event | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| A limited store must list all three allow-lists or the Station refuses to start | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Pull requests always refused by a limited store | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Limited store used only by exactly one helper call with plain arguments | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Secret release rules by branch and Flight kind; a project secret is not readable by any branch's build step | Improved: release rules enforced per branch and Flight kind | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Which secrets a Project may read is decided by server-side records, not a Station file | Improved: server decides | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Pull request and draft steps with secrets fail before reaching a Station unless the server allows | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Secrets masked in logs and results: every resolved value and values added by custom steps, before line splitting, with partial secrets held back | Improved: masking also covers artifacts and build arguments | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Short secret values are not masked and are flagged | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Masking in outputs by key and value | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Transformed and encoded forms of secrets masked in stored logs | Improved: encoded forms masked | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| One shared set of secret-masking patterns for logs, audit and events, applied on the server, on local runs and on the command line | Improved: same masking everywhere | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| A step's secret never appears in spans or metrics | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Per-step cloud identity through short-lived workload tokens, with no stored keys | Improved: steps receive short-lived cloud identity tokens without stored keys | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Per-step workload identity issuer with credential modes identity, ambient, secret and none | Improved: per-Organization issuer keys with a key set | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Short-lived state credential for a step under a lease to use the built-in infrastructure state backend | Improved: resolved on the Station from a reference | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Organization secrets and per-Organization token keys | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |
| Secret rotation as a gated plan | Kept | [Pipeline execution: Secrets](../../architecture/pipelines/execution.md#secrets) | Planned |

### Isolation and egress

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Server-side egress guard for every fetch of a user-supplied address: blocks loopback, link-local, metadata and private ranges unless listed, at connect time | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Egress allow-list scoped per Organization and per repository, not installation-wide | Improved: scoped allow-list | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Every outbound call from a Station, including AI calls, passes egress control | Improved: no bypass | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| URL redaction removing credentials from text | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Log forging guard that escapes control characters | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Custom-step sandbox: network off unless hosts listed, read-only root, writable only on listed paths, dropped capabilities | Improved: host and path rules enforced by name on every executor | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Container isolation: init process, read-only tools, read-only root and tmpfs for sandboxed custom steps, all capabilities dropped, no new privileges, process cap | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Container isolation: network off unless hosts listed | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Kubernetes isolation: per-step pod, service containers without the step's secrets volume or environment file, network-policy label, service account only when set | Improved: file protected from services | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Step pods use a step-specific service account with no service links, no cross-project pull secrets, and an egress rule for the platform API | Improved: per-step identity and egress rules on every step pod | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Station service unit sandbox: dedicated user, state directory, umask, graceful stop | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Restricted Flight for fork and automation-account pull requests and drafts: no secrets, Launches, saved caches or registry pushes until a maintainer trusts it | Improved: restriction is the default for forks, with the reason shown on the Flight page | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| A first-time contributor's pull request waits for approval | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| A maintainer chooses Run with secrets on a restricted Flight, with a recorded comment, so steps not yet started may read secrets and launch | Improved: a person's decision that an agent cannot give | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Sandboxed hosted Stations in a strong isolation tier, with own namespaces, default-deny network, quotas and abuse controls | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |
| Builds never take capacity from the platform: separate namespace and quotas | Kept | [Pipeline execution: Isolation and egress](../../architecture/pipelines/execution.md#isolation-and-egress) | Planned |

### Capacity and autoscaling

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| CPU and memory requests and limits on step containers, merged with defaults, with explicit asks failing and defaults lowered when they do not fit | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Tool parallelism taken from the memory granted | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| CPU request defaults as a fraction of the limit with a floor for small clusters | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Defaults per step kind and installation maxima, including memory per thread, validated, with named sizes | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Server works out CPU and memory per container from step, container and installation defaults, showing the sizing source: declared, learned, default or raised | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Learned sizing from recent measured Flights with headroom, never overriding declared memory; a memory kill raises it once and says so | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Automatic memory and CPU right-sizing from recorded peaks, with a per-Organization switch and advice | Improved: out-of-memory detected from the exit signal; estimates never shared between Organizations | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Each attempt records CPU time, peak CPU and memory, and whether it was memory-killed, for sizing and shown in a log line | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Station-reported real resource numbers and a time-and-capacity breakdown page | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Customer cost and time insight per step | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Disk limits for workspaces, with a per-step disk limit | Improved: per-step disk limit added | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Waiting for room re-queues the step with back-off | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Pool autoscaler sets Station counts from queued steps and busy Stations: up at once, down after a stable window, never below busy | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Pod deletion cost protects busy Stations from scale-down | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Station chart with horizontal and queue-driven scaling, network policy, priority classes and deploy Station templates | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Warm images: the server lists images waiting steps need; Stations pre-pull them honoring accept rules, evicting least-recently-used within a byte cap | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Warm pods: opt-in idle pods claimed by exact match, removed after one step, replaced in the background, never crossing Flights; leaked ones reaped | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Warm pods carry the network-policy label from creation | Improved: label at creation | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Pipelines start without waiting for a pod to connect back | Kept | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |
| Hundreds of pipelines start at once; a pipeline is parsed once per content digest; limits published | Improved: limits published and load-tested | [Pipeline execution: Capacity and autoscaling](../../architecture/pipelines/execution.md#capacity-and-autoscaling) | Planned |

### Local runs and CLI

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Run a pipeline locally without a server from a file, with inputs, secrets, libraries and image settings; steps without a sandbox need a flag | Improved: PostgreSQL-free local engine | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Local run answers approvals and inputs in the terminal; Ctrl-C cancels | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Local run with parity: whole pipeline on a laptop, deploy steps dry, strict mode | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Run one step alone with cached inputs, replay of a recorded event and a CI-like mode, locally or in a Flight | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Following a started Flight from the command line, with a second Ctrl-C ending the local run | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Every required pipeline check can be run locally with one command before pushing | Improved: local equivalent for every required check | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Explain command that previews whether a push event will start each pipeline, with the reason | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Doctor, self-check and graph commands | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Draft Flight of unsaved pipeline text against a branch, with secrets by opt-in | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Run a draft from the editor with per-Flight library version overrides | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Start a draft through the API | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| A draft keeps the hash of its text, runs with secrets restricted, cannot deploy, never joins a lane and never satisfies a required check | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Replay a Flight with edited pipeline text | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Playground page to try a pipeline without saving | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Pipeline debugger: shell into a failed step, held for debugging, time-boxed, audited, with no extra secrets and off for restricted Flights | Improved: a held failed step opens a shell | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Debugger with breakpoints and step-through that never satisfies a required check | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Shell, debug and port-forward sessions fail closed when their sign-in record cannot be read | Improved: fails closed | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Developer access to running workloads: shell, debug and port forward for Kubernetes | Kept | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
| Pipeline editor with problem markers, highlighting, completion and a format command; graph preview includes loops, lanes and caches | Improved: highlighting, completion and format | [Pipeline execution: Local runs and CLI](../../architecture/pipelines/execution.md#local-runs-and-cli) | Planned |
