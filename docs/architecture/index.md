---
title: "Architecture"
level: architecture
status: exists
question: "How is the program put together?"
---

# Architecture

**In short.** Launchway is one server program built in three layers: a kernel of parts every feature needs, modules that build product features on it, and commands that assemble them. Dependencies point one way, and the build refuses an import that breaks the direction. This page maps the parts; each linked page states its invariants, mechanism, failure modes and trade-offs.

**Up:** [Concepts](../concepts/index.md) · [Product model](../concepts/product-model.md)  
**Down:** [Internals](../internals/index.md)

The platform is built in three layers. The **kernel** holds the parts every feature needs: the data layer, isolation between Organizations, the job queue, the expression language and the API. **Modules** build product features on the kernel. **Commands** assemble the kernel and the modules into a running program.

## Layers

| Layer | Directory | Responsibility |
|---|---|---|
| Kernel | `kernel/*` | The parts every module needs. It holds no product feature. |
| Modules | `modules/*` | Product features built on the kernel. |
| Commands | `cmd/*` | The programs. `cmd/server` serves the contract. |

Dependencies point one way, from commands to modules to kernel parts. How the project keeps them so is described in [Layers and import rules](../development/layers.md).

```mermaid
%% alt: Commands wire modules and kernel parts, modules reach the database only through tenancy, and the dotted edges are refused imports.
flowchart LR
  CMD["cmd/server"]
  MOD["modules/*"]
  K["kernel/* (api, jobs, ...)"]
  TEN["kernel/tenancy"]
  DAT["kernel/data"]
  CMD -- "wires" --> MOD
  CMD -- "wires" --> K
  MOD -- "imports" --> K
  K -- "imports" --> TEN
  TEN -- "imports, closed list" --> DAT
  K -. "refused: the kernel never imports a module" .-> MOD
  MOD -. "refused: a module never imports kernel/data" .-> DAT
  MOD -. "refused: nothing imports a command" .-> CMD
```

*Figure: Dependencies point from commands to modules to kernel parts to tenancy to the data layer, and each refused import names its rule.*

## Parts and maturity

The status of each part is the status of its area page. A part that is Building is partly on `main`.

| Part | Status | Branch | What exists |
|---|---|---|---|
| `kernel/data` | Built | `main` | Pool, transactions, four logins, migrations, generated queries, the migration check. |
| `kernel/tenancy` | Built | `main` | Organizations, the wall, the lifecycle, limits, the sweep. |
| `kernel/clock`, `wait`, `proc`, `httpclient`, `spawn`, `invariant` | Built | `main` | The home packages of time, waiting, processes, HTTP clients, goroutines and impossible states. |
| `kernel/module`, `kernel/work` | Built | `main` | The manifest, the start of modules, and the unit of work that refuses a change with no entry. |
| `kernel/expression` | Built | `main` | The expression language. |
| `kernel/jobs` | Built | `main` | The job queue. |
| `kernel/api`, `modules/ping`, `cmd/server` | Built | `main` | The contract, the server, one module, the serving command. |
| `modules/pipelines` | Building | `main` | The [pipeline](pipelines/index.md) records, Flights started by a push or by hand, their planning from the file a Station reads, step attempts, secret grants and ref rules. Logs, artifacts, Clearances and Launches are not built. |
| `modules/git` | Building | `main` | [Git hosting](git/index.md): repository records, clone, fetch and push over HTTPS and SSH, deploy keys, push mirrors, reads of refs and files, and the Git role. Pull requests, protected branches and tag rules are not built. |
| `modules/delivery` | Building | `main` | [Environments](delivery/index.md): tiers, environments in promotion order, protection, windows, freezes and the admission check. Launches, Clearances and rollback are not built. |
| `modules/inventory` | Building | `main` | [Inventory](inventory/index.md): Products, the facts of Projects, stars, the searchable list of Projects, identifier schemes, custom fields and level names. Health, components and relationships are not built. |
| `modules/toggles/eval` | Building | `main` | [Feature toggles](toggles/index.md): the model and the evaluator, a package with no database. |
| `modules/toggles` | Building | `toggles1` | [Feature toggles](toggles/index.md): toggles of an Organization and their state in each environment, with an evaluate operation that answers through the evaluator. Boolean toggles only; segments, SDKs, a served ruleset and a web page are not built. |
| `kernel/projects` | Built | `main` | The folders of each Organization: nesting, paths, moves with old paths, archive, deletion, settings, and the register of modules' resources. |
| `kernel/blob` | Built | `main` | Objects in stores: uploads, sealing, references, holds, lifetimes, quota and the erasure of a deleted Organization's bytes. |
| `kernel/records` | Built | `main` | The ledger of each Organization and the installation's trail, insert only, written in the transaction of the change. |
| `kernel/records/graph` | Building | `main` | The [software graph](graph/index.md) of each Organization: declared kinds of node and edge, kept as spans, written in the transaction of the work that learns them. |
| Web application | Built | `main` | The frame, the page registry, the generated client and the pages that show the server's state and contract. |
| `kernel/keys` | Building | `main` | The [secret reference](keys/index.md): the one type that names where a secret is kept, with no value field. Custody and rotation are next. |
| Vault | Building | `main` | [Vault](vault/index.md): a Station resolves a secret reference from its own stores and masks the value; entries, bindings and connectors are not built. |
| Registry | Planned | none | [Container registry](registry/index.md): the design and its invariants are written; nothing of it is built. |
| `kernel/access` | Built | `main` | People, sessions, passkeys, operator access, API tokens, and Station identity, enrollment and claims. |
| `kernel/observe` | Building | `main` | What keeps secrets and personal data out of what the server logs. |
| `kernel/events`, `kernel/storage` | Planned | none | No package yet. |
| Station | Building | `main` | The program that joins with a code, signs its requests, claims, renews and finishes work, runs a Flight's steps in a container or a Kubernetes pod, pushes mirrors, and ships as an image with a Helm chart. See [Stations](../concepts/next/stations.md). |
| Role servers (Git server, device server) | Building | `main` | The records of role servers, replicas and join codes are built, and the Git role serves repositories. The device server is not built. See [Server roles and placement](server-roles.md). |

```mermaid
%% alt: The parts that exist, are in development or are next, joined by what crosses between them; dashed boxes are not built.
flowchart LR
  WEB["web (in development)"]
  API["kernel/api (in development)"]
  MODS["modules/ping (in development)"]
  TEN["kernel/tenancy"]
  JOBS["kernel/jobs"]
  DATA["kernel/data"]
  PG[("PostgreSQL")]
  EXPR["kernel/expression"]
  ST["Station (next)"]
  ID["kernel/access (next)"]
  REC["kernel/events (next)"]
  LED["kernel/records (in development)"]
  STO["kernel/storage (next)"]
  WEB -- "HTTP" --> API
  MODS -- "Contract, Register" --> API
  API -- "InOrg" --> TEN
  JOBS -- "InOrg, admin.Global, admin.Housekeep" --> TEN
  LED -- "InOrg" --> TEN
  TEN -- "InTx" --> DATA
  DATA -- "application login" --> PG
  MODS -- "Check, Eval (next)" --> EXPR
  ST -- "outbound session (next)" --> API
  ID -- "Authenticator, Authorizer (next)" --> API
  REC -- "reads the ledger and the trail (next)" --> LED
  MODS -- "bytes (next)" --> STO
  classDef next stroke-dasharray: 5 5
  class ST,ID,REC,STO next
```

*Figure: The parts that carry a request exist or are in development, and the parts next to them (Station, access, events, storage) are not built.*

## The request path

The path below is the order of a request that changes data in an Organization. Steps 1 to 3, 6 and the response check of step 7 are in the API framework. Steps 4, 5 and the `Check` of step 7 are in the tenancy part.

```mermaid
%% alt: A request is authenticated and authorized by the API, enters the Organization through the door, runs generated queries in a bound transaction, writes its ledger entry, and commits.
sequenceDiagram
  participant C as client
  participant A as kernel/api
  participant D as door
  participant T as tenancy.InOrg
  participant X as data.InTx
  participant P as PostgreSQL
  C->>A: request
  A->>A: authenticate, limit, check parameters, authorize
  A->>D: handler of an Organization route
  D->>T: InOrg(scope)
  T->>X: InTx with Check
  X->>P: begin, bind launchway.org
  D->>P: generated queries, idempotency key, ledger entry
  A->>A: response checked against the contract, a mismatch rolls back
  X->>P: Check, commit
  A-->>C: response
```

*Figure: The idempotency key, the effect and the ledger entry share one transaction that is bound to one Organization.*

1. The client sends a request. The server matches it to an operation of the contract (`kernel/api/serve.go`).
2. The server authenticates the caller, applies the rate limit, checks the parameters and asks the `Authorizer`, in that order and before any body is read.
3. For an Organization route, `kernel/api/internal/door` is the one caller of `tenancy.InOrg` in the API part, and the one place that puts the caller and the call in the context.
4. `InOrg` reads the Organization's row, refuses an Organization of another cell, a suspended one for a write, and a deleting one, and passes a `Scope` to `InTx`.
5. `InTx` begins the transaction with the pool's three timeouts and binds `launchway.org`. The generated queries run under the `org_wall` policy.
6. The handler's effect, the idempotency key and the entry of the Organization's ledger (`kernel.record_entries`, from the [entry ledger](ledger/index.md)) are written in the same transaction.
7. The response is checked against the contract inside the transaction, and a mismatch rolls the change back (`TestAResponseWithAFieldTheContractLacksIsRefusedAndTheChangeIsRolledBack`). `InTx` then runs the `Check`, which compares the binding with the `Scope`, and commits.

## Where each invariant lives

| Area | Invariants and failure modes |
|---|---|
| Data layer | [Data layer](data/index.md), [Transactions](data/transactions.md), [Migrations](data/migrations.md) |
| Tenancy | [Wall](tenancy/wall.md), [Organization lifecycle](tenancy/lifecycle.md) |
| Expressions | [Expressions](expressions.md) |
| Delivery | [Environments](delivery/index.md) |
| Inventory | [Inventory](inventory/index.md) |
| Vault | [Vault](vault/index.md) |
| Container registry | [Container registry](registry/index.md) |
| Software graph | [Software graph](graph/index.md) |
| Feature toggles | [Feature toggles](toggles/index.md) |
| Job queue | [Jobs](jobs/index.md), [Leases and fencing](jobs/leases-and-fencing.md), [Fairness](jobs/fairness.md) |
| Blob storage | [Blob storage](blob/index.md), [Growing objects](blob/growing.md) |
| API framework | [API](api/index.md), [Streams](api/streams.md) |
| Web application | [Web](web/index.md), [Web security](web/security.md) |
| Server roles and placement | [Server roles and placement](server-roles.md) |
| Threats and trust boundaries | [Security](security.md) |
| Bounds and what is asserted | [Scale](scale.md) |
