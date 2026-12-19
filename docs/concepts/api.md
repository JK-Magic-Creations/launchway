---
title: "API"
level: concepts
status: exists
question: "What is the programming interface, and what does every operation guarantee?"
---

# API

**Question.** What is the programming interface, and what does every operation guarantee?

**Up:** [Concepts](index.md)  
**Down:** [API framework](../architecture/api/index.md)

The **API** is the HTTP interface to every operation of the platform. Its source of truth is the **contract**, one OpenAPI 3.1 document made from a core part and one fragment from each module. The server builds its routes from the contract, refuses to start when a handler and the contract disagree, and checks every request and response against it. The framework is in development.

## What it is for

Without one framework, each operation decides for itself how to authenticate and in which Organization it acts. It also decides how to report an error, how to page a list and how to repeat a request without repeating its effect. A decision made many times is made differently once. The framework makes those decisions in one request pipeline, so a module declares an operation in the contract and writes a function that returns a value. The function never sees the raw request, and an Organization route never runs outside a transaction bound to its Organization.

## The model

- An **operation** is declared in the contract with its route class, which sets the body limit and the time limit, and with its Organization scope.
- A request passes the same steps in the same order: limits, authentication, Organization lookup, authorization, then the handler in a bound transaction.
- A **stream** is an operation that holds a long-lived session with declared limits.
- A credential bound to one Organization acts only in it.

```mermaid
%% alt: A client reaches PostgreSQL only through the API, the door and the tenancy part, and each step names what crosses it; a module handler is registered with the API and handed a transaction by it.
flowchart LR
  C["client"] -- "HTTP + credential" --> A["API server"]
  A -- "operation, scope" --> D["door"]
  D -- "scope" --> T["Organizations and isolation"]
  T -- "bound transaction" --> P[("PostgreSQL")]
  M["module handler"] -- "registered by operation" --> A
  A -- "transaction" --> M
```

*Figure: a handler is registered with the server and is handed a transaction by it; only the door opens that transaction.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| A route that is not in the contract does not exist. An operation with no handler, or a handler with no operation, stops the server from starting. | None. | [API invariants](../architecture/api/index.md#invariants) |
| The contract only grows. A change that removes, narrows or newly requires something a client relies on is refused unless a reviewed entry names it. | Checked by a test when Launchway's own code is built; a change made outside that build is not checked. | [API invariants](../architecture/api/index.md#invariants) |
| Limits come first, authentication second, and nothing after authentication runs for an unknown caller. | None. | [API invariants](../architecture/api/index.md#invariants) |
| An Organization route runs in one transaction bound to its Organization. A caller of another Organization and a missing Organization get the same answer. | An authenticator and an authorizer must be configured. | [API invariants](../architecture/api/index.md#invariants) |
| A credential bound to one Organization is refused in every other, unless its principal is an operator. | None. | [API invariants](../architecture/api/index.md#invariants) |
| A request with an idempotency key has a stored answer if and only if its effect committed. | None. | [API invariants](../architecture/api/index.md#invariants) |
| A change and its entry in the Organization's ledger commit together, in the caller's name. A read, a replay and a refused change write none. | Only an operator may make a global change; the installation's trail names that operator. |  [API invariants](../architecture/api/index.md#invariants) |
| Every error is a problem document with a code from a closed catalog and no internal detail. | None. | [API invariants](../architecture/api/index.md#invariants) |
| A list is a keyset walk with no row skipped or repeated. A cursor is bound to its operation, Organization, path, sort and filter, and expires after 24 hours. | None. | [API invariants](../architecture/api/index.md#invariants) |
| Each route class bounds the body and the time of a request. The server answers at once past its caps instead of queueing. | The limiter keeps its counts in the memory of one server, so limits are per server. | [API invariants](../architecture/api/index.md#invariants) |
| A stream has declared heartbeat, idle, re-check and buffer limits and is checked again while open. | None. | [Streams](../architecture/api/streams.md) |

## What it does not do

- It does not identify anyone. Authentication and authorization are interfaces the framework calls; with none configured, every request that needs a credential is refused and nothing is allowed. See [identity and access](next/identity-and-access.md).
- It does not isolate Organizations. The wall of [Organizations and isolation](tenancy.md) does; the framework opens the bound transaction the wall needs.
- It does not keep a ledger of its own. It writes the entry of each change, and of each denial inside an Organization, to the ledger of the [records part](ledger.md), in the change's transaction.
- It does not limit rates across servers.
- It is not read by people in the browser on its own: the [API explorer](api-explorer.md) of the web application reads the contract the server serves and sends an operation with the browser's session.

## Go deeper

- Architecture: [API framework](../architecture/api/index.md), [streams](../architecture/api/streams.md).
- Internals: [request pipeline](../internals/api/pipeline.md), [idempotency and audit](../internals/api/idempotency-and-audit.md).
- Reference: [API contract](../reference/api-contract.md), [errors](../reference/errors.md).
