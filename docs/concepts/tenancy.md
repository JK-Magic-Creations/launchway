# Multi-tenancy: Organizations and the wall

<Status s="review" />

An **Organization** is the unit that owns data. Everything a customer creates belongs to exactly one Organization, and no Organization can read or change the rows of another. The mechanism that keeps them apart is called **the wall**.

## Why it exists

A platform that serves many customers from one installation has one failure that outweighs most others: one customer seeing another customer's data. Filtering in application code (`WHERE org_id = ...` in every query) fails the first time someone forgets it. The wall moves the guarantee to places where forgetting is not possible: the database itself, the type system, and the quality gates.

## What it guarantees

- **Isolation in the database.** Every table that holds Organization data has row-level security keyed to the Organization the transaction is bound to. The application's database login cannot switch it off.
- **No Organization, no data.** A transaction that is bound to no Organization sees no rows of any walled table.
- **One door.** Application code reaches an Organization's rows only through `tenancy.InOrg`, which binds the transaction before the code runs and checks the binding again before the commit.
- **A lifecycle the database enforces.** An Organization moves along `active`, `suspended`, `deleting`, `deleted`. The database refuses any other step, whoever writes it.
- **Deletion without cascades.** Deleting an Organization is a state change followed by a batched, resumable sweep of its rows.
- **Administration is separate.** The code that can name an arbitrary Organization lives in a small package that modules are not allowed to import.

```mermaid
%% alt: A request is verified and handed a scope. The door binds a transaction to the Organization, the database policy filters every row to that Organization, and a final check confirms the binding before the commit.
flowchart LR
  R["Request<br/>(verified caller)"] --> S["Scope<br/>(an Organization)"]
  S --> D["InOrg<br/>binds the transaction"]
  D --> P["Row-level policy<br/>filters every row"]
  P --> C["Check before commit<br/>binding unchanged"]
  A["Administration<br/>(separate package)"] -.->|"can name any Organization"| S
```

*Figure: the path from a verified request to a row. Application code receives a scope; only the administration package can create one for an arbitrary Organization.*

## What it is not

The wall separates Organizations. It does not decide what a user inside an Organization may do; that is the access part. The limits it stores (running jobs, storage, requests per minute) are settings with visible values: nothing in the tenancy part enforces them yet.

## Go deeper

- [Architecture: components, the request path, the lifecycle, enforcement points and decisions](../architecture/tenancy.md)
- [Internals: schemas, policy SQL, binding, the sweep, limits, errors, the wall suite](../internals/tenancy.md)
- Related: [the data layer](data-layer.md), [the job queue](job-queue.md), [quality gates](quality-gates.md)

::: tip Terms
See the [glossary](../glossary.md) for **Organization**, **row-level security**, **transaction**, **migration** and **gate**.
:::
