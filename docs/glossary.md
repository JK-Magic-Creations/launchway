---
title: Glossary
level: frame
status: exists
question: What does this term mean exactly?
---

# Glossary

**Question.** What does this term mean exactly?

Platform terms come first, in alphabetical order. Terms that concern only this project's own development come last. Each entry has one definition and a link to the page that describes the term in depth. A definition that begins "In development" describes code that is on a branch; "Next" marks a term for something that is not built.

## Platform terms

### Abandoned transaction

An `InTx` attempt whose function returned while a statement was still running; nothing is committed and the connection is closed after its statement ends or `AbandonGrace` passes.

See [Transactions](architecture/data/transactions.md)

### Admin package

`kernel/tenancy/admin`, the only package that can produce a scope for an arbitrary Organization; modules may not import it, and a build-time rule of this project refuses the import (see [Rules](development/rules.md)).

See [The wall](architecture/tenancy/wall.md)

### API explorer

The page of the web application that lists the operations of the contract the server serves, each at its own address, and sends one with the browser's session.

See [API explorer](concepts/api-explorer.md)

### Application login

The database login the server connects as: row rights on its schemas, no DDL, no ownership, no role membership, checked at start by `CheckApplicationLogin`.

See [Data layer](architecture/data/index.md)

### Binding

The transaction-local setting `launchway.org` that names the Organization a transaction is bound to.

See [The wall](architecture/tenancy/wall.md)

### Bookkeeping table

In development. A walled table whose rows change with no entry in the ledger (a count, a stored answer, the ledger itself), declared by the kernel's own list or by a module's manifest, with a reason; the end of a unit of work does not require an entry for it.

See [Modules](architecture/modules/index.md)

### Cell

One deployment unit of the service with its own PostgreSQL database; every Organization has one home cell, and a cell serves only its own Organizations.

See [Scale](architecture/scale.md)

### Cell entry

`kernel.cell_entries`, an insert-only table of entries about what the cell did, written in the same transaction as the change they record. It replaces the audit outbox of the first migration.

See [Organization lifecycle](architecture/tenancy/lifecycle.md)

### Check before commit

`TxOptions.Check`, a function run in the transaction after the caller's function and before commit; a refusal rolls back with `ErrCheckFailed`.

See [Transactions](architecture/data/transactions.md)

### Clearance

An approval the platform requires before something proceeds: a Flight step, a Launch, or a change to a protected pipeline definition. Named in the web application; no server code exists for it.

See [Product model](concepts/product-model.md)

### Configuration profile

A versioned set of settings, required apps and update rules for a group of devices, kept in the platform or as files in a repository. Next: not built.

See [Device management](architecture/devices/index.md#configuration-profiles)

### Connection

The object that links an Organization to an outside system, such as an outside Git host; the outside system stays the source of truth. Next: not built.

See [Git access and integration](architecture/git/access.md#connecting-outside-hosts)

### Contract

The OpenAPI 3.1 document built from the core and the module fragments (`api/openapi.yaml`); the server is checked against it.

See [API framework](architecture/api/index.md)

### Control plane

Next. The main server: records, rules, permissions, the ledger and the software graph. It runs no Git program and speaks no device protocol, and it never opens a connection to a role server.

See [Server roles and placement](architecture/server-roles.md)

### Device

A phone, tablet, laptop or desktop workstation that an Organization manages or tracks, recorded as an asset in the software graph. Next: not built.

See [Device management](architecture/devices/index.md)

### Door

The one function through which code reaches Organization rows: `tenancy.InOrg`. The API framework calls it in one place, `kernel/api/internal/door`, for a request.

See [The wall](architecture/tenancy/wall.md)

### Environment

A named target of a [Launch](#launch) with its own services, lock, windows, checks and history. Next: not built.

See [Delivery](architecture/pipelines/delivery.md#environments)

### Fence

`kernel.jobs.fence`, a counter incremented on every claim; every write of a running job matches it, so only the current claimant can change the job.

See [Leases and fencing](architecture/jobs/leases-and-fencing.md)

### Fleet

A named set of virtual machines or physical servers in an [environment](#environment), with groups, a load balancer membership and facts per machine. Next: not built.

See [Machines and fleets](architecture/machines/index.md)

### Flight

One run of a pipeline. Named in the web application; no server code exists for it.

See [Product model](concepts/product-model.md)

### Fold

The task that adds the insert-only count changes (`kernel.job_count_changes`) into the per-Organization counts (`kernel.job_counts`).

See [Fairness](architecture/jobs/fairness.md)

### Idempotency key

A caller-chosen key of 8 to 128 characters that makes a repeated unsafe request return the first answer; stored in `kernel.idempotency_keys` in the effect's transaction.

See [API framework](architecture/api/index.md)

### Image-based operating system

A whole operating system shipped as a container image a machine boots from, which a machine stages, reboots into and can return from, following it by digest. Next: not built.

See [Images](architecture/machines/images.md)

### Invitation

A link an operator issues for an Organization's first Owner: it works once, for 72 hours, and only its sealed verifier is stored.

See [People and Organization operations](architecture/access/people.md)

### Lane

A named group of Flights of which at most one runs at a time; a newcomer waits, replaces the holder or is skipped. Next: not built.

See [Pipelines](architecture/pipelines/index.md#lanes-and-queues)

### Launch

A deployment of a built version to an environment. Named in the web application; no server code exists for it.

See [Product model](concepts/product-model.md)

### Lease

The time until which a claimed job belongs to its claimant (`lease_expires_at`), renewed every third of `Config.Lease`.

See [Leases and fencing](architecture/jobs/leases-and-fencing.md)

### Library

A Git repository that holds steps, shared libraries and templates as one unit; a Git tag publishes an immutable, checked and tested version that the platform stores. Next: not built.

See [Shared library](architecture/library/index.md)

### Machine image

A disk image for a hypervisor, a cloud or bare metal, built by a step, scanned, signed and stored by digest. Next: not built.

See [Images](architecture/machines/images.md)

### Manifest

In development. The one value in which a module declares everything it adds: name, needs, migrations, contract, kinds of entry, job and object, settings, bookkeeping tables, its part in deletion and health checks.

See [Module API](reference/module-api.md)

### Member

A person inside one Organization, known to it by a random id of its own and a role; the person has another member id in each Organization.

See [People and Organization operations](architecture/access/people.md)

### Migration

A numbered SQL file applied once by the owner login and recorded with its SHA-256 checksum in `kernel.schema_migrations`.

See [Migrations](architecture/data/migrations.md)

### Module

A product feature built on the platform's core, declared in one manifest; it never depends on another module or on the data layer, and it changes an Organization's data only through a unit of work.

See [Modules](concepts/modules.md)

### Organization

The unit that owns data; every walled row carries its `org_id`, and no Organization can see another's.

See [The wall](architecture/tenancy/wall.md)

### Owner login

The database login that owns the schemas and runs migrations; nothing else uses it.

See [Data layer](architecture/data/index.md)

### Person

Someone who signs in to Organizations with passkeys. People and their passkeys belong to the installation; only the global table of memberships links a person to a member.

See [People and Organization operations](architecture/access/people.md)

### Pipeline

The steps a person defines to build, test and deliver the code of a repository. The platform offers defaults and does not control what a person puts in their own. Named in the web application; no server code exists for it.

See [Your pipeline is yours](concepts/your-pipeline-is-yours.md)

### Placement

Next. The record that says which role server holds an Organization's data for a role, and for Git which server holds each repository: run by the platform, run by the Organization, or run with everything else by a self-hosting customer.

See [Server roles and placement](architecture/server-roles.md)

### Project

A folder of an Organization. Projects nest; each has a path of names from the top, and every resource a module keeps lives in exactly one. Every Organization has a default Project.

See [Projects](concepts/projects.md)

### Protected pipeline definition

Next. A pipeline or policy file that an Organization has marked as protected; a change that touches it is checked by the definitions on its target branch and needs a Clearance.

See [Protected pipeline definitions](concepts/protected-pipeline-definitions.md)

### Pull request

A proposed change to a repository, reviewed before it is merged. Named in the web application; no server code exists for it.

See [Product model](concepts/product-model.md)

### Read login

The database login with `SELECT` only and `default_transaction_read_only = on`; it is subject to the same row-level policy.

See [Data layer](architecture/data/index.md)

### Repository

One Git repository held by a Project. Named in the web application; no server code exists for it.

See [Product model](concepts/product-model.md)

### Role server

Next. A server program started in a role, such as the Git server or the device server, that accepts connections from its own clients, holds data or keys the control plane does not, and speaks one protocol to the control plane. It joins with a join code, signs every request with its own key and only dials out.

See [Server roles and placement](architecture/server-roles.md)

### Round

`kernel.job_orgs`, one row per Organization with work, walked in id order to give each ready Organization a turn.

See [Fairness](architecture/jobs/fairness.md)

### Route class

The body limit and the time limit of an API operation: `quick`, `default`, `bulk` or `stream`.

See [API framework](architecture/api/index.md)

### Saturated server

A job server whose workers were all busy at two consecutive samples; the other servers take its part of the round.

See [Fairness](architecture/jobs/fairness.md)

### Scope

A value that names one Organization, created only by the kernel; `InOrg` requires it.

See [The wall](architecture/tenancy/wall.md)

### Setup profile

Next. A named set of defaults, from permissive to strict, that an Organization starts from and may override.

See [Your pipeline is yours](concepts/your-pipeline-is-yours.md) and [Setup profiles](architecture/devices/setup-profiles.md)

### Station

Next. The program that runs on the customer's side and connects outbound only. Secret values stay on that side.

See [Stations](concepts/next/stations.md)

### Step

A unit of a [pipeline](#pipeline): a container image plus the commands run in it, or a step of another kind such as a Clearance or a Launch. Next: not built.

See [Pipeline definition](architecture/pipelines/definition.md#steps)

### Stream

An API operation that holds a server-sent-events session with declared heartbeat, idle, re-check and buffer limits.

See [Streams](architecture/api/streams.md)

### Surface

A named place where expressions are written, declaring the values they may read, the result kind and the limits.

See [Expression language](architecture/expressions.md)

### Sweep

The batched deletion of the rows of an Organization in state `deleting`, table by table, with its own row moved to `deleted` last.

See [Organization lifecycle](architecture/tenancy/lifecycle.md)

### Template

A reusable part of a pipeline, published in a [library](#library), with typed inputs and outputs and tests beside it. Next: not built.

See [Shared library](architecture/library/index.md#templates-as-contracts)

### Unit of work

In development. The handle the kernel gives a module's handler for one Organization: it carries the transaction bound to it and records entries, ends with the work, and refuses at its end a transaction that changed a row behind the wall and recorded nothing.

See [The unit of work](internals/modules/unit-of-work.md)

### Wake

An insert-only row in `kernel.job_wakes` that tells the claim path an Organization has work or a slot was freed.

See [Fairness](architecture/jobs/fairness.md)

### Wall

The row-level policy `org_wall` on every table with an `org_id` column, created only by `kernel.wall(...)`.

See [The wall](architecture/tenancy/wall.md)

## Development terms

These terms describe how this project develops its own code. They are not platform concepts and bind no one who uses the platform. See [Developing Launchway](development/index.md).

### Ban

An entry of the project's rules that names a construct refused outside its home packages. A development term.

See [Developing Launchway](development/layers.md)

### Gate

One of the project's own checks of its code, each of which refuses a class of defect. A development term, not a platform concept.

See [Developing Launchway](development/gates/index.md)

### Home

The one package of this project allowed to use a banned construct. A development term.

See [Developing Launchway](development/layers.md)

### Judge

The project's own program that runs the checks of the main branch over a change. It is part of how this project's code is developed, not of the platform.

See [Developing Launchway](development/gates/judge.md)

### Owner

The person or account that may approve a change to a protected path of this project. A development term.

See [Developing Launchway](development/gates/judge.md)

### Protected path

A path of this project's repository whose change needs approval before it is accepted. A development term.

See [Developing Launchway](development/gates/judge-threat-model.md)

### Wall suite

The test this project requires of every module that adds tables, to show that no query crosses Organizations. A development term.

See [Developing Launchway](development/add-a-walled-table.md)

**Up:** [How to read these docs](how-to-read.md)
