---
title: "Organizations and isolation"
level: concepts
status: exists
question: "How does the platform keep one Organization from seeing another?"
---

# Organizations and isolation

**Question.** How does the platform keep one Organization from seeing another?

**Up:** [Concepts](index.md)  
**Down:** [The wall](../architecture/tenancy/wall.md) · [Organization lifecycle](../architecture/tenancy/lifecycle.md)

An **Organization** is the unit that owns data: every row a customer stores carries the identifier of the Organization it belongs to. The **wall** is the rule that keeps Organizations apart, and it is enforced by the database.

## What it is for

A filter written in application code, one that adds the Organization to every query, fails when one query leaves it out. The platform puts the rule where code cannot leave it out. Each table that holds an Organization's rows carries a row-level policy in PostgreSQL. The policy shows a transaction only the rows of the Organization the transaction is bound to, and it refuses a write that names another.

## The model

- An Organization has one of four states: active, suspended, deleting and deleted. The database allows only the steps between them.
- Every unit of work on an Organization's data runs in a transaction **bound** to that Organization. The one function that opens such a transaction needs a **scope**, a value that names one Organization and that only the platform's own code can make for an arbitrary Organization.
- A transaction bound to no Organization sees no row of a table that holds Organization data.
- Deleting an Organization changes its state and then removes its rows in batches. The Organization's own record stays, so its address is never reused.

```mermaid
%% alt: A feature passes the scope it was given to the one door; the door binds a transaction on the data layer; the database policy filters rows; only platform code makes a scope for an arbitrary Organization.
flowchart LR
  F["feature code"] -- "scope it was given" --> D["the door"]
  D -- "transaction, checked before commit" --> L["data layer"]
  L -- "application login" --> PG[("PostgreSQL: row-level policy")]
  K["platform code"] -- "makes a scope for any Organization" --> F
  F -. "may not make a scope" .-> K
```

*Figure: a feature receives a scope and passes it to the door; the policy in the database, not the feature, decides which rows are visible.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| A bound transaction reads and writes only the rows of its Organization. | The application connects as a login that is neither a superuser nor allowed to bypass row-level security. The data layer refuses to open a pool under such a login, but the server on the main branch does not open a pool; the server on the API branch opens it through the data layer. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| A transaction bound to no Organization sees no row and inserts none. | Same. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| A row cannot be inserted with another Organization's identifier, and cannot be moved to another. | Same. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| Every table that holds Organization data has the policy, enabled and forced, so the table's owner login is also subject to it. | The migration check runs when Launchway's own code is built, not when a migration is applied. A migration that did not pass that build is not checked. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| Feature code cannot reach an Organization's rows except through the door, and cannot make a scope for an Organization it was not given. | The door needs a scope, which the compiler enforces. The rule that keeps features from the admin code is a check run when Launchway's own code is built; it does not cover code compiled outside that build. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| The owner login, which owns the tables, reads and writes only the rows of the Organization it is bound to, and none when it is bound to none. | The migration runner refuses an owner login that can switch row-level security off, whether the right is its own or reached through a role. That stops a migration from reading or writing across Organizations by accident. It is not a limit on schema changes: the migration check refuses a migration that touches the policy. | [Wall invariants](../architecture/tenancy/wall.md#invariants), [Migration invariants](../architecture/data/migrations.md#invariants) |
| A transaction that rebinds itself to another Organization is rolled back. | The binding is checked again before every commit. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| After the start of a deletion returns, no write for that Organization commits. | Tested at read committed, repeatable read and serializable. After a suspension returns, the same is tested at read committed only. | [Wall invariants](../architecture/tenancy/wall.md#invariants) |
| An Organization moves only along its four states, and the database refuses any other step, whoever writes it. | None. | [Lifecycle invariants](../architecture/tenancy/lifecycle.md#invariants) |
| The deletion sweep removes only the bound Organization's rows, only while it is deleting, and finds its tables from the database catalog. | It leaves the tables that only grow, so a deleted Organization still holds its ledger entries, which nobody reads through the door; nothing removes them yet. | [Lifecycle invariants](../architecture/tenancy/lifecycle.md#invariants) |

## What it does not do

- It separates Organizations. It does not decide what a person inside an Organization may do. That is [identity and access](next/identity-and-access.md), which is not built.
- A limit stored for an Organization is a number with a default. Nothing in this part enforces a limit; the part that uses the resource decides.
- No request path reaches the lifecycle steps. Who may ask for one is not decided.
- Moving an Organization between cells and routing a request to its cell are not built; see [the scale model](scale-model.md).

## Go deeper

- Architecture: [the wall](../architecture/tenancy/wall.md), [Organization lifecycle](../architecture/tenancy/lifecycle.md).
- Internals: [binding](../internals/tenancy/binding.md), [sweep](../internals/tenancy/sweep.md).
- Reference: [tenancy API](../reference/tenancy-api.md), [schema](../reference/schema.md).
- Related: [data layer](data-layer.md), [product model](product-model.md).
