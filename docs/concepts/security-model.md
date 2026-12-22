---
title: "Security model"
level: concepts
status: exists
question: "What does the platform defend against, and where?"
---

# Security model

**Question.** What does the platform defend against, and where?

**Up:** [Concepts](index.md)  
**Down:** [Security](../architecture/security.md)

The **security model** lists the threats the code answers, the layer where each answer is enforced, and the condition under which it holds. A threat appears here only when a control for it exists on the main branch or on a named branch. A threat with a partial control is listed with the gap.

## What it is for

A platform that holds the code, secrets and delivery history of many Organizations has three failures to prevent. One Organization reaches another's data. Content from outside runs in a user's browser. A request reaches past the limits of the program that serves it. Each is prevented in a layer that the layer above it cannot bypass: the database for data, the browser's policy for content, the server framework for requests.

## The model

The layers, from the outside in: the browser, the server, the database logins and the database. The Station, the program on the customer's side, is a further boundary: it runs pipeline steps and calls the server, which never calls it.

```mermaid
%% alt: A request is authenticated and authorized, and what gets through works in a transaction bound to one Organization, where the database policy tests every row.
flowchart TB
  R["request of a person, a token, a key or a Station"] -- "arrives" --> A{"who is it, and may it?"}
  A -- "not known, or not allowed" --> E1["request refused"]
  A -- "allowed in an Organization" --> W["transaction bound to the Organization"]
  W -- "each row is tested" --> P{"row's Organization equals the binding?"}
  P -- "no" --> H["row hidden, write refused"]
  P -- "yes" --> OK["row served"]
```

*Figure: A request is refused unless its caller is known and allowed, and the database policy holds whatever the layers above it decided.*

## Guarantees

| Threat | Guarantee | Condition |
|---|---|---|
| One Organization reads or writes another's rows. | A row-level policy on every table that holds Organization data hides other Organizations' rows from every login that is neither a superuser nor allowed to bypass row-level security, the table owner included. | The application's login is one of those; the data layer refuses a pool that is not. The owner login is held to the same rule: the migration runner refuses an owner that can switch row-level security off, and the wall tests read and write every walled table as the owner. See [Organizations and isolation](tenancy.md). |
| The application's database login has more rights than it needs. | The data layer refuses to open a pool under a login that owns tables, is a superuser, can change the schema or bypasses row-level security. | The server opens its pool through the data layer. The server on the API branch does; the main branch has only a placeholder. See [data layer](data-layer.md). |
| Script injected into the web page. | One sanitizer for text that becomes HTML, a policy with no inline script or style, and an opaque-origin frame without network for the terminal. | The policy is served only by the server of the browser tests; no deployed server sends it. See [web application](web-app.md). |
| An expression exhausts time or memory. | Every evaluation is bounded by declared limits, checked when saved and when run. | None. See [expression language](expressions.md). |
| A paused worker writes after another has taken its job. | Every write of a running job matches its fence. | See [job queue](job-queue.md). |
| Credential guessing and request floods. | Per-address, per-caller and per-Organization limits, caps on requests in flight, and a count of refused credentials. | API, in development. Counts are per server. See [API](api.md). |
| A request from a caller no one has identified. | Every request that needs a credential is refused unless a passkey, an identity provider's sign-in, a token, a key or a Station's signature says who it is, and the caller's role allows it. | Where no authenticator or authorizer is wired, nothing is allowed. See [access](../architecture/access/index.md). |

## What it does not do

- The Station does not restrict a step's network. On Kubernetes the chart's network policy does by default, where the cluster enforces it; for container steps it is the deployment's to limit.
- It does not encrypt Git repositories on disk.
- It encrypts only what [the architecture page](../architecture/security.md) names; the rest rests on the disks and the database of the deployment.
- It does not cover the customer's own systems, which a [Station](next/stations.md) reaches. A secret a step uses is resolved by the Station from the customer's own stores and is not sent to the server.
- It makes no statement on a deployment's network, TLS termination or host hardening.

## Go deeper

- Architecture: [security](../architecture/security.md), with a test for each row.
- Related: [design principles](principles.md), [security policy](../contributing/security.md) for reporting a vulnerability.
