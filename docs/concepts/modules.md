---
title: "Modules"
level: concepts
status: next
question: "How does a product feature attach to the platform?"
---

# Modules

**Question.** How does a product feature attach to the platform?

Part of this page is built and part is required but not built; each table names which. The mechanism of the required part is not chosen.

**Up:** [Product model](../product-model.md)  
**Down:** [Add an API operation](../../development/add-an-api-operation.md)

A **module** is a product feature built on the platform's core. The core never depends on a feature; a feature attaches to the core.

## What it is for

A feature needs tables, operations, records, screens and documentation. If each is wired to the core by separate code, a feature touches many places, and a reviewer cannot see what one feature adds. A module brings what it adds through one interface.

## What is fixed

| Fixed point | Meaning |
|---|---|
| One interface. | A module contributes contract fragments, record kinds, interface cards and documentation pages through one interface. Only the contract fragment and the migrations are built. |
| A module depends on the core only. | A module never depends on another module or on the data layer. |
| A module's tables are walled. | A module that adds tables must show that no query crosses Organizations; see [Organizations and isolation](../tenancy.md). |

## What is built

| Part | What it does now | Status |
|---|---|---|
| Migrations | A module hands the core the files of its migrations. Its name is the name of the one database schema it owns. | Exists. |
| Contract fragment | A module contributes an OpenAPI fragment and binds its handlers through the API's module interface. The server merges fragments and refuses a name that is taken. | In development. |
| An example module | One module, `modules/ping`, shows a fragment and a handler. | Exists. |

Required and not built: a module also contributes record kinds, interface cards and documentation pages through the same interface that carries its contract fragment.

## What is decided and what is not

Decided: the fixed points above, and that the interface which carries the contract fragment is the one that carries the rest.

Undecided: the form in which a module declares what it contributes, how a module is packaged and distributed, and how one is turned on and off.
