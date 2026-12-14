---
title: "Feature ledger: Kernel parts"
level: reference
status: next
question: "Which capabilities of the original Launchway in the kernel parts does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Kernel parts

**In short.** 101 capabilities of the original in this area: 81 kept, 17 improved, 3 replaced by another capability. Each row carries its own status: this area mixes rows that are built, being built and planned. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Encryption at rest

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Encryption keyring: a root key outside the database wraps installation keys, which wrap data keys per Organization and purpose | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Customer key custody with a per-Organization key-encryption key held by the customer, retired key versions kept | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Sealed columns for event source secrets, infrastructure state, outside host secrets and inventory connection settings | Improved: event-source credentials sealed under the Organization's own key | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Sealing of data stored in the clear proceeds with progress shown during key rotation | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Show encryption at rest: whether encrypted, who holds the root key and its strength, keys, columns, and how many secrets are sealed or remain | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Take a recovery copy of the root key after re-checking password and second factor, wrapped with a passphrase, and show when one was taken | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Encryption operations from the command line: initialize, status, rotate, rewrap and recover | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| A person's second-factor secret is stored sealed and needs a root key; a key can rotate or be revoked mid-step | Kept | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |
| Server refuses to start without a key holder rather than running unencrypted | Improved: refuses to start | [Encryption at rest](../../concepts/encryption-at-rest.md) | Built |

### Audit trail

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Audit entry records action, outcome, source (web, API, command line, MCP), target, user, token used and a hash chained to the previous entry | Improved: chained per Organization in the entry ledger and verified on read | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries for pipeline actions: start, draft, save, cancel, resume, re-run, keep, queue, trust, approve, reject, answer, explain, verification override | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries for Launch commands, access sessions, artifact and cache deletes, variable changes, triggers, event sources and replays | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries for change records, incidents, releases, Station joins and revokes, state backend actions, policy waivers, accepted findings, webhooks, toggles and configuration | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Station actions audited under the Station's own identity | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries streamed as structured lines with request id, verifiable and exportable | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Logbook page showing the audit log with filters for administrators | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Verify the audit log's hash chain and name the first entry that breaks it | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Read the audit log newest first with paging, and export it oldest first as line-delimited JSON with each entry's hash, bounded by date | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit entries protect the Flights they mention from pruning | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Archived audit entries hidden from viewers, retention keeps the chain whole, and the audit stream redacts and never breaks the action it records | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |
| Audit ledger append-only, sealed within minutes and anchored outside the cell, with long searchable and archived retention | Kept | [Audit trail](../../concepts/audit-trail.md) | Building |

### Records

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Software graph items cover repositories, packages, components, pipelines, environments, deployments, machines and owners, with origin, confidence, first and last seen and a removed mark | Kept | [Records](../../concepts/next/records.md) | Planned |
| Software graph edges record source, the commit read at, confidence and a validity span that is closed rather than deleted so as-of questions work | Kept | [Records](../../concepts/next/records.md) | Planned |
| People can override graph edges and order, with a reason | Kept | [Records](../../concepts/next/records.md) | Planned |
| Each graph refresh records the items and edges it saw and closed per source and scope | Kept | [Records](../../concepts/next/records.md) | Planned |
| Software graph page with Explore, What it affects, Build order, What it needs and Where it runs views, focus, expand and path | Kept | [Records](../../concepts/next/records.md) | Planned |
| Software graph page with requirements-file editing by pull request, and corrections | Kept | [Records](../../concepts/next/records.md) | Planned |
| Software graph commands: list, search, item, neighbors, path, impact, where, contents, order, rebuild set, overrides, needs, placement, reach, rescan and rebuild | Kept | [Records](../../concepts/next/records.md) | Planned |
| Software graph kept per Organization | Improved: one graph per Organization, not per installation | [Records](../../concepts/next/records.md) | Planned |
| Software graph with observed workloads, rescans of stored bills of materials and a patch queue | Kept | [Records](../../concepts/next/records.md) | Planned |
| Projects, components, business applications and sync with an outside configuration database for applications, services and dependencies | Kept | [Records](../../concepts/next/records.md) | Planned |
| Inventory keeps business applications above Projects with an owner, configuration-database id and source | Kept | [Records](../../concepts/next/records.md) | Planned |
| A Project records its service facts: owner, support group, business application, configuration-database id and regulated-scope flag | Kept | [Records](../../concepts/next/records.md) | Planned |
| Components (repositories, pipelines, images) have a home Project, source and last-seen time, and belong to Projects manually or by rule | Kept | [Records](../../concepts/next/records.md) | Planned |
| Assignment rules place a component under a Project by configuration-database id, topic or name pattern | Kept | [Records](../../concepts/next/records.md) | Planned |
| List inventory components with their Projects, home, configuration-database id and allowed environments, filtered by unassigned or pending links | Kept | [Records](../../concepts/next/records.md) | Planned |
| Assign a component to a Project, confirm a proposed link, unassign it so rules cannot put it back, and see ranked suggestions with reasons | Kept | [Records](../../concepts/next/records.md) | Planned |
| Allowed-to-deploy rules limit a component to named environments, with none meaning no limit; a Launch to another environment is refused | Kept | [Records](../../concepts/next/records.md) | Planned |
| Tie a change record to a Project and optionally file it in the configuration database in charge | Kept | [Records](../../concepts/next/records.md) | Planned |
| Close an incident kept in the inventory, tie it to a Project, component and causal change, and optionally file it in the configuration database | Kept | [Records](../../concepts/next/records.md) | Planned |
| A connection to an outside configuration database keeps sealed settings and last sync status, counts and error | Kept | [Records](../../concepts/next/records.md) | Planned |
| Field conflicts between this platform and the outside configuration database are recorded with each side's value and marked resolved, never removed | Kept | [Records](../../concepts/next/records.md) | Planned |
| Every state change writes graph, inventory and change records in the same transaction | Kept | [Records](../../concepts/next/records.md) | Planned |

### Scale model

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Cells as the unit of scale with an operator and control plane | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Operator and custom resources for cells, Station pools and releases; the database stays the source of truth | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| High availability of the control plane with no single controller | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Per-Organization limits cap running Flights and repositories and set a fair-share weight | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Migration safety with compatibility classes, online migrations and schema repair | Improved: online migrations per cell with a ledger | [Scale model](../../concepts/scale-model.md) | Planned |
| Schema version, minimum compatible code version and catalog fingerprint recorded, with each migration recording when it ran, build, compatibility class, duration and checksum | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Online migrations run as leased, cursor-driven steps with fences, retries and heartbeats; operator repair and accept decisions recorded with a reason and audited | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Database upgrades run online with checks per step and a contract check for every migration | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Optimistic append guard so two servers cannot append the same position | Replaced by state in rows with version checks | [Scale model](../../concepts/scale-model.md) | Planned |
| Install chart for high availability, bundled or external PostgreSQL, ingress, Station chart, network policy and security contexts | Improved: chart refuses unsafe values and is tested for probes, limits and disruption budgets | [Scale model](../../concepts/scale-model.md) | Planned |
| Observability: structured logs with trace IDs, metrics, traces, alert rules and dashboards | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Published availability targets and published limits by measurement | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Database connection pool size and connection lifetime are settings | Improved: every limit a visible setting | [Scale model](../../concepts/scale-model.md) | Planned |
| Forwarded-address headers trusted only from configured proxies | Improved: trust list explicit | [Scale model](../../concepts/scale-model.md) | Planned |
| Server in-flight limit answering with a retry-after | Kept | [Scale model](../../concepts/scale-model.md) | Planned |
| Profiling hooks on server and Station on a token-protected loopback listener; metrics listener never open without a token | Kept | [Scale model](../../concepts/scale-model.md) | Planned |

### Organizations and isolation

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Organization as a tenant with a wall covering Stations, tokens and repositories, Organization first in every key and row-level separation | Kept | [Organizations and isolation](../../concepts/tenancy.md) | Built |
| Repository and Project names, Flight numbers, releases and event sources are unique per Organization, so two Organizations may use the same name | Improved: every table is walled per Organization and keys include the Organization | [Organizations and isolation](../../concepts/tenancy.md) | Built |
| Stored bytes and registry blobs deduplicated only inside one Organization, never across Organizations | Improved: content hashes are scoped by Organization | [Organizations and isolation](../../concepts/tenancy.md) | Built |
| Organization lifecycle: create, suspend, export, delete with real shredding, move between cells | Kept | [Organizations and isolation](../../concepts/tenancy.md) | Built |
| Only the installation operator creates, suspends or deletes an Organization | Kept | [Organizations and isolation](../../concepts/tenancy.md) | Built |

### Identity and access

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| First-run setup guide: sign-in, encryption and recovery copy, Station, Git hosting, import, first pipeline and security checklist, with done, skipped and todo states | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Passkeys and step-up sign-in | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Platform as a single sign-on and identity provider for people with its own directory | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Check single sign-in answers against the identity provider and return the settings block | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Role-based access for who runs a pipeline, sees logs and approves | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Projects as folders holding repositories, with labels and a pipeline shown in more than one Project | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Plans, metering, billing, spend caps and a free tier with every feature on every plan | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Sign-up and a vendor console | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Device management | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Every administrator setting, from Repositories and Station pools to role bindings and policies, is a typed configuration object with a version and history | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Configuration objects by kind at Organization, Group, Project and Repository levels: listed, created, read with version, replaced idempotently, checked with every problem listed | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| A configuration object records who manages it (API, file or infrastructure code), who created and last changed it, and its before and after | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Apply many configuration changes all or none, with put, delete and restore actions and optimistic versions | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Delete a configuration object kept for restore, refused while something depends on it or active Flights use it, and restore it as it was | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Validate configuration changes as applying would, without storing, returning every problem so wizards check as people answer | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Check a repository with the server's own credentials before saving, with internal addresses and local paths refused | Improved: the server never holds Git credentials; the check runs from a Station | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Show what applies to a Repository and where each part comes from: Organization, Group, Project or Repository | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Export every configuration object as YAML, and import with a plan, an optional prune and an apply of exactly the planned changes | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Configuration history of every object newest first with who, when, action and changed fields, and the list of past imports | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Each configuration import records actor, digest, origin and summary, including the one-time import at first start | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |
| Servers watch a configuration revision counter per Organization and reload when it changes | Kept | [Identity and access](../../concepts/next/identity-and-access.md) | Planned |

### Blob storage

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Stored bytes live in S3-compatible object storage, with keys following one convention and no byte chunks kept in database rows | Improved: bytes are never proxied or stored through the database | [Blob storage](../../concepts/blob.md) | Building |
| Per-Organization encrypted objects in blob storage, with blob identity, holds and byte usage | Kept | [Blob storage](../../concepts/blob.md) | Building |
| Unreferenced stored objects and abandoned uploads are swept automatically | Kept | [Blob storage](../../concepts/blob.md) | Building |
| Stored bytes deleted after their row is gone are retried, with a sweep for strays | Improved: no permanent orphans | [Blob storage](../../concepts/blob.md) | Building |
| Blob copy moves every kind of stored bytes, not only artifacts | Improved: all kinds moved | [Blob storage](../../concepts/blob.md) | Building |

### Expression language

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| CEL decides conditions, event filters and policy; typed, no loops or side effects, with a cost limit | Kept | [Expression language](../../concepts/expressions.md) | Built |
| Second expression language that produced values (inputs, outputs, mappings, names, text) | Replaced by CEL; one language for deciding and for producing values | [Expression language](../../concepts/expressions.md) | Built |
| Expressions checked at save for type and cost; a field declares its language; a missing field is an error | Kept | [Expression language](../../concepts/expressions.md) | Built |
| Shared context names for Flight, event, inputs, steps and variables in one data model | Improved: one context model with steps and variables included | [Expression language](../../concepts/expressions.md) | Built |
| Helper functions with safety limits: bounded regular expressions, list and text helpers, comparisons, glob, join, default, dates, hashes, base64, semantic versions and JSON | Improved: dates, hashes, base64, versions and JSON added | [Expression language](../../concepts/expressions.md) | Built |
| Sandboxed evaluators with no input or output, limits on length, nesting, cost, time and memory | Kept | [Expression language](../../concepts/expressions.md) | Built |
| Retired language: code SDKs with expandable parts | Replaced by typed step contracts and steps in any language | [Expression language](../../concepts/expressions.md) | Built |

### Job queue

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Each background job is claimed by one server, with leases and timers on database time and fencing numbers checked on write | Kept | [Job queue](../../concepts/job-queue.md) | Built |
| Fair queue with weighted round-robin across Organizations, then Projects, claimed without blocking others | Improved: fairness across Organizations and Projects | [Job queue](../../concepts/job-queue.md) | Built |

### Storage placement

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Code, images, packages, logs and caches placed where the customer chooses; caches never the only copy | Kept | [Storage placement](../../concepts/next/storage-placement.md) | Planned |

### Modules

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Every module has a built-in face and a connected face behind one contract | Kept | [Modules](../../concepts/modules.md) | Building |
