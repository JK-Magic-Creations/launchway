---
title: "Feature ledger: Kernel parts"
level: reference
status: next
question: "Which capabilities does the platform specify in kernel parts, and where is each specified?"
---

# Feature ledger: Kernel parts

**In short.** 45 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Encryption at rest

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Encryption keyring: a root key outside the database wraps installation keys, which wrap data keys per Organization and purpose | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Customer key custody with a per-Organization key-encryption key held by the customer, retired key versions kept | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Building |
| Sealed columns for event source secrets, infrastructure state, outside host secrets and inventory connection settings | Event-source credentials sealed under the Organization's own key | [Encryption at rest](../../concepts/encryption-at-rest.md) | Planned |
| Sealing of data stored in the clear proceeds with progress shown during key rotation | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Planned |
| Show encryption at rest: whether encrypted, who holds the root key and its strength, keys, columns, and how many secrets are sealed or remain | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Planned |
| Take a recovery copy of the root key after re-checking password and second factor, wrapped with a passphrase, and show when one was taken | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Planned |
| Encryption operations from the command line: initialize, status, rotate, rewrap and recover | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Planned |
| A person's second-factor secret is stored sealed and needs a root key; a key can rotate or be revoked mid-step | - | [Encryption at rest](../../concepts/encryption-at-rest.md) | Planned |
| Server refuses to start without a key holder rather than running unencrypted | Refuses to start | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |

### Audit trail

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Audit entry records action, outcome, source (web, API, command line, MCP), target, user, token used and a hash chained to the previous entry | Chained per Organization in the entry ledger and verified on read | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries for pipeline actions: start, draft, save, cancel, resume, re-run, keep, queue, trust, approve, reject, answer, explain, verification override | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries for Launch commands, access sessions, artifact and cache deletes, variable changes, triggers, event sources and replays | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries for change records, incidents, releases, Station joins and revokes, state backend actions, policy waivers, accepted findings, webhooks, toggles and configuration | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Station actions audited under the Station's own identity | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries streamed as structured lines with request id, verifiable and exportable | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Logbook page showing the audit log with filters for administrators | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Verify the audit log's hash chain and name the first entry that breaks it | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Read the audit log newest first with paging, and export it oldest first as line-delimited JSON with each entry's hash, bounded by date | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries protect the Flights they mention from pruning | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Archived audit entries hidden from viewers, retention keeps the chain whole, and the audit stream redacts and never breaks the action it records | - | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit ledger append-only, sealed within minutes and anchored outside the cell, with long searchable and archived retention | - | [Audit trail](../../concepts/audit-trail.md) | Building |

### Records

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Software graph nodes and edges, each of a declared kind, with how each span was established (`how`: observed, declared or rule), its writer, operation and request, and the span it holds from `begun_at` to `ended_at`; history kept, never overwritten, and reads can be as of a time | - | [Software graph](../../architecture/graph/index.md) | Building |
| Software graph kept per Organization | Improved: one graph per Organization, not per installation | [Software graph](../../architecture/graph/index.md) | Building |

### Organizations and isolation

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Organization as a tenant with a wall covering Stations, tokens and repositories, Organization first in every key and row-level separation | - | [Organizations and isolation](../../concepts/tenancy.md) | Built |
| Repository and Project names, Flight numbers, releases and event sources are unique per Organization, so two Organizations may use the same name | Every table is walled per Organization and keys include the Organization | [Organizations and isolation](../../concepts/tenancy.md) | Building |
| Stored bytes and registry blobs deduplicated only inside one Organization, never across Organizations | Content hashes are scoped by Organization | [Organizations and isolation](../../concepts/tenancy.md) | Building |
| Organization lifecycle: create, suspend, export, delete with real shredding, move between cells | - | [Organizations and isolation](../../concepts/tenancy.md) | Building |
| Only the installation operator creates, suspends or deletes an Organization | - | [Organizations and isolation](../../concepts/tenancy.md) | Built |

### Blob storage

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Stored bytes live in S3-compatible object storage, with keys following one convention and no byte chunks kept in database rows | Bytes are never proxied or stored through the database | [Blob storage](../../concepts/blob.md) | Built |
| Per-Organization encrypted objects in blob storage, with blob identity, holds and byte usage | - | [Blob storage](../../concepts/blob.md) | Built |
| Unreferenced stored objects and abandoned uploads are swept automatically | - | [Blob storage](../../concepts/blob.md) | Built |
| Stored bytes deleted after their row is gone are retried, with a sweep for strays | No permanent orphans | [Blob storage](../../concepts/blob.md) | Built |
| Blob copy moves every kind of stored bytes, not only artifacts | All kinds moved | [Blob storage](../../concepts/blob.md) | Building |

### Expression language

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| CEL decides conditions, event filters and policy; typed, no loops or side effects, with a cost limit | - | [Expression language](../../concepts/expressions.md) | Built |
| Expressions checked at save for type and cost; a field declares its language; a missing field is an error | - | [Expression language](../../concepts/expressions.md) | Built |
| Shared context names for Flight, event, inputs, steps and variables in one data model | One context model with steps and variables included | [Expression language](../../concepts/expressions.md) | Built |
| Helper functions with safety limits: bounded regular expressions, list and text helpers, comparisons, glob, join, default, dates, hashes, base64, semantic versions and JSON | Dates, hashes, base64, versions and JSON added | [Expression language](../../concepts/expressions.md) | Built |
| Sandboxed evaluators with no input or output, limits on length, nesting, cost, time and memory | - | [Expression language](../../concepts/expressions.md) | Built |

### Job queue

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Each background job is claimed by one server, with leases and timers on database time and fencing numbers checked on write | - | [Job queue](../../concepts/job-queue.md) | Built |
| Fair queue with weighted round-robin across Organizations, then Projects, claimed without blocking others | Fairness across Organizations and Projects | [Job queue](../../concepts/job-queue.md) | Built |

### Modules

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Every module has a built-in face and a connected face behind one contract | - | [Modules](../../concepts/modules.md) | Building |

### Role servers

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Records of role servers, replicas and join codes, with the enrollment transitions issue, join, confirm and revoke (slice R0) | A join code joins at most its number of replicas and only with proof of the private key it registers | [Server roles and placement: Build order](../../architecture/server-roles.md#build-order) | Built |
| Placements, signed role calls and an item queue that gives each Organization with work a turn (slice R1) | The control plane never opens a connection to a role server | [Server roles and placement: Build order](../../architecture/server-roles.md#build-order) | Planned |
| Reports with numbered events, an outbox that survives a broken link, the manifest and self-check, and agreed protocol versions (slice R2) | A write from a role is applied once, however often it is sent | [Server roles and placement: Build order](../../architecture/server-roles.md#build-order) | Planned |
| The role host for one role: declaration in a module manifest, start setting, in-process transport, credential separation and the role's own wall (slice R3), with the device server skeleton as its integration deliverable | Roles never share credentials | [Server roles and placement: Build order](../../architecture/server-roles.md#build-order) | Planned |
