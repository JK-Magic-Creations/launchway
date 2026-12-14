---
title: "Modules"
level: concepts
status: in-development
branch: module1
question: "How does a product feature attach to the platform, and what holds its changes to the rules?"
---

# Modules

**Question.** How does a product feature attach to the platform, and what holds its changes to the rules?

**Up:** [Concepts](index.md) · [Product model](product-model.md)  
**Down:** [Modules](../architecture/modules/index.md)

A **module** is a product feature built on the kernel. It declares everything it adds in one value, its **manifest**: its name, the modules it needs, its migrations, its part of the contract, its kinds of entry, of job and of stored object, its settings, its bookkeeping tables, its part in the deletion of an Organization and its health checks. The kernel reads every manifest before anything runs and refuses a server whose modules it cannot hold to the rules. A module never touches an Organization's data except through a **unit of work**, which the kernel makes for each request, stream or job.

## The problem it solves

A feature wired to the core by separate code touches many places, and a reviewer cannot see what it adds. A handler given a bare transaction can change an Organization's rows and leave no entry in the ledger, and nothing notices until an audit finds the gap. A handler that keeps its transaction past the request can write after the request has ended. The manifest makes what a module adds one value that is checked at start. The unit of work makes the record of a change a condition of its commit.

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| A module's tables are the files the check read, applied before the module serves. | `server migrate` applies each module's migrations in its own schema; the server does not start on a database that lacks one or recorded another file under the module's name. | [MOD-20](../architecture/modules/index.md#invariants), [MOD-21](../architecture/modules/index.md#invariants), [MOD-22](../architecture/modules/index.md#invariants) |
| A module the kernel cannot hold to the rules does not start. | A bad name, an undeclared need, a kind of another module, a gap in the migrations, objects or tables with no part in deletion, or a contract that collides with another module's is refused before anything runs. | [MOD-1](../architecture/modules/index.md#invariants) |
| What a module declares is bound, and nothing else. | Every kind of job and health check has its handler after start; a handler of something undeclared is refused. | [MOD-3](../architecture/modules/index.md#invariants), [MOD-4](../architecture/modules/index.md#invariants) |
| A change of an Organization's data is recorded, or it does not commit. | At the end of every unit, a transaction that wrote a row behind the wall, outside a declared bookkeeping table, and recorded no entry is rolled back. | [MOD-5](../architecture/modules/index.md#invariants), [MOD-6](../architecture/modules/index.md#invariants) |
| A unit lives as long as its work. | After the work returns, or its context ends, every use of the unit and of its transaction is refused. | [MOD-9](../architecture/modules/index.md#invariants), [MOD-15](../architecture/modules/index.md#invariants) |
| A module's limits are settings with visible values. | A setting has a type, bounds and a default; the cell's value is the server's configuration, checked before it starts; an Organization's own value is the operator's, recorded, and read by the next unit with no restart; a module reads only its own. | [MOD-23 to MOD-26](../architecture/modules/index.md#invariants) |
| A module reaches only its own data. | Its queries name only its own schema, it records only its own kinds, and it cannot open the raw door of an Organization. | [MOD-10](../architecture/modules/index.md#invariants), [MOD-11](../architecture/modules/index.md#invariants), [MOD-14](../architecture/modules/index.md#invariants) |

## How it fits

```mermaid
%% alt: The server loads the manifests, starts each module with a kit, and the API door and the jobs server hand each handler a unit of work whose end checks the transaction.
flowchart LR
  SRV["cmd/server"]
  LOAD["module.Load"]
  KIT["module.Kit"]
  MOD["a module"]
  DOOR["API door"]
  JOBS["jobs server"]
  UNIT["work.Unit"]
  END["work.End.Check"]
  SRV -- "manifests" --> LOAD
  LOAD -- "a Kit per module, in order" --> KIT
  MOD -- "binds handlers through" --> KIT
  DOOR -- "begins, for a request or stream" --> UNIT
  JOBS -- "begins, for a job" --> UNIT
  UNIT -- "handed to the handler of" --> MOD
  UNIT -- "closed, then checked by" --> END
```

*Figure: A module's handlers receive a unit of work from the kernel path that runs them, and the same path checks the unit's transaction before it commits.*

## What it is not

- It does not turn a module on or off or remove a module from a database: those are not built. A module's settings have values: the cell's from the server's configuration (a restart), an Organization's own from the operator at run time, read by the module typed and checked. The server applies a module's migrations (`server migrate`) and does not start on a database that lacks one.
- It does not declare permissions, items, links, subscriptions to events or web packages; those fields are not in the manifest.
- It does not prove at build time that a unit is never kept past its work in every way: the rule `unit-keep` refuses fields, package variables, channels, goroutines and results that hold one, and the unit refuses every use after its work at run time.
- It is not the wall: the isolation of one Organization's rows from another's is [Organizations and isolation](tenancy.md).

## Go deeper

- Architecture: [invariants, the end check, failure modes and limits](../architecture/modules/index.md).
- Internals: [the unit of work and its end check](../internals/modules/unit-of-work.md).
- Reference: [module API](../reference/module-api.md).
- How-to: [write a module](../development/write-a-module.md).
- Related: [Entry ledger](ledger.md), [API](api.md), [Job queue](job-queue.md).
