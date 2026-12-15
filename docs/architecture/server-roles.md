---
title: "Server roles and placement"
level: architecture
status: next
question: "How does a part of the platform that faces the internet, holds unusually sensitive keys or has its own load shape run as a separate server, prove who it is to the main server, and stay useful when the link between them is down?"
---

# Server roles and placement

**In short.** The platform will be one program family. The main server is the **control plane**: records, rules, permissions, the ledger and the software graph. A part that faces the internet, holds unusually sensitive keys or has a load shape very different from the control plane's becomes a **role server** (Git hosting and device management first), and the control plane never takes a part for any other reason. Every role server joins with a join code, holds its own Ed25519 key, signs every request it makes and only ever dials out, the identity model of a Station reused with a wider scope. Records and ledger entries flow to the control plane through its API; content and keys stay on the role server. A small installation runs every role in one process with no setup, with a separate credential for each role, and splitting a role out onto its own host or onto the customer's side is a deployment choice that changes no record and no contract.

::: warning Planned
Nothing on this page is built. It is the specification that role servers are written against. The identity and claim parts follow the Station form, which is in development on branch `station1`; the record of the Git servers that hold repositories is built on branch `git1`. A name in a code span is a planned spelling, not an identifier that exists in the repository.
:::

**Up:** [Product model](../concepts/product-model.md) · [Architecture](index.md)  
**Down:** [Git servers](git/index.md#git-servers) · [The device server](devices/index.md#the-device-server) · [Pipeline execution](pipelines/execution.md#enrollment-and-identity)

## Problem and scope

Two planned parts do not fit inside the control plane. Git hosting serves clone and push to many clients, in long transfers, over the internet, for code that a customer may need to keep inside its own network. Device management speaks the device management protocols to devices anywhere, in check-in storms, and holds the keys that can command or impersonate every device of an Organization. Putting them in the main server would put an internet endpoint, very sensitive keys and an unusual load beside the records of every Organization. Building each as its own kind of server, with its own way to run, join and talk back, would give two identity models to secure and two ways to fail. Both need one foundation: how a role server runs, how it is identified, and how it talks to the control plane.

In scope: the role test, the catalog of roles, placement, the identity of a role server, the protocol to the control plane, behavior when the link is down, single-process mode, which data stays where, and the wall inside a role server that serves several Organizations. Out of scope: what each role does with its clients, which is on [Git servers](git/index.md#git-servers) and [The device server](devices/index.md#the-device-server); the Station's steps and claims, which are on [Pipeline execution](pipelines/execution.md); and the content of storage placement, which is on [Storage placement](../concepts/next/storage-placement.md).

Terms used exactly. The **control plane** is the main server: it holds records, rules, permissions, the ledger and the software graph, and it runs no Git program and speaks no device protocol. A **role server** is a server program started in a role: it accepts connections from its own clients, holds data or keys the control plane does not, and speaks one protocol to the control plane. An **agent role** is a role of the Station program that runs on a machine or device and only dials out. A **placement** is the record that says which role server holds an Organization's data for a role, and for Git which server holds each repository. A **replica** is one running instance of a role server, with its own key. A **grant** is a short statement signed by the control plane that a caller may do one thing to one resource until a time. An **item** is a unit of work the control plane queues for a role server to claim.

| Who | What they get |
|---|---|
| A small installation | One process runs the control plane and every role, with nothing to configure. Each role has its own key and its own secrets from the first start. |
| An Organization with a hosted main server | A Git server or a device server on its own side that dials out, with the code and the device keys on its own side, chosen role by role. |
| An enterprise or a customer that runs everything | The control plane and each role on separate hosts, each role with replicas, a placement per Organization and per repository, and the control plane never dialing in. |

## Invariants

Every invariant is planned. Where the Station form already exists on branch `station1`, the status is Building and the test names that form.

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| ROLE-1 | The control plane never opens a connection to a role server. Every message in either direction is a request the role server makes, including a claim that waits. | The protocol has only role-initiated requests; the control plane has no client for a role's address, and the build refuses one ([STN-1](pipelines/execution.md#invariants) has the same form). | Run a role server whose address the control plane cannot route to: it joins, claims and reports. | Planned |
| ROLE-2 | Every request of a role server carries an assertion signed by its replica's own key, for the request's method and path, valid for a short life within a clock skew, under the key's current version, naming its role and its server. A server accepts an assertion once. A revoked replica, or one signing under a rotated-away key version, is refused on every server from its next request. No bearer secret of a role server exists. | The Station's request authentication with a role scope; the control plane stores public keys only. | Replay an assertion; use a rotated-away key; use a revoked replica: each refused. | Building |
| ROLE-3 | A join code joins at most its number of replicas, only until it expires or is voided, and only with proof of the private key of the public key it registers. It names one role and one server record. The first replica of a role server becomes active only when a person with the right confirms its key fingerprint, shown by the role server at join and in the web application. | The Station's join code (`UseJoinCode`, `VerifyJoinProof`), extended with the role, the record and a pending state. | Join with a code of another role; join twice with a one-use code; use a joined replica before it is confirmed: each refused. | Building |
| ROLE-4 | A role credential is allowed only the permission of its role, and only for an Organization whose placement record names its server. A call for another Organization, or for another role's operation, is refused and recorded. The set of Organizations is read from records on every request: removing a placement ends access at the next request. | The authorizer for the credential kind `role`; `kernel.role_placements` read per request. | A Git server's credential calls a device operation, then an Organization it is not placed for: both refused. | Planned |
| ROLE-5 | Roles never share credentials. Each role has its own key, its own enrollment, its own secret scope and its own store login. The control plane's code has no handle to a role's secret scope, and one role's credential is refused on another role's routes. All of this holds when the roles run in one process. | One `Role` value per role, made by the host and handed to that role's code only; separate key encryption keys per role; the build refuses an import of a role's secret scope from the control plane. | In one process, ask the control plane's code for the device role's secret scope: refused. Present the Git role's assertion on a device route: refused. | Planned |
| ROLE-6 | A role server sends the control plane records, never content or keys. Every field of every message is of a declared class, and a field of a secret or content class is refused by the message's schema. | Message schemas carry the classes of [data classification](classification/index.md); the contract refuses an undeclared field. | Have a role report a private key or a file's bytes: the call is refused. | Planned |
| ROLE-7 | Every effect of a role's call on the control plane is made by an operation a module declared, in the module's unit of work, with its ledger entry in the same transaction, naming the role server and the replica as the actor. A role writes no table. | The [unit of work](modules/index.md); operations declared with the credential kind `role`. | A role call whose operation writes without an entry: the change is rolled back. | Planned |
| ROLE-8 | A call that changes records carries an idempotency key chosen by the role. A repeated call, including one repeated after a broken connection or to another control plane server, returns the first answer and changes nothing. | The [idempotency key](api/index.md) of the API framework, scoped to the role server. | Repeat a report to another server of the cell: one effect. | Planned |
| ROLE-9 | An item is claimed by one replica at a time under a lease and a fence. After the lease ends another replica may claim it under a larger fence, and every renewal, finish and hand-back of the old holder is refused. A finish takes effect once. The revocation of a replica releases its items in the revocation's transaction. | The claim statement of the item queue (STN-4, STN-21 to STN-24 on branch `station1`), with the role server in the place of the pool. | Pause a replica past its lease, let another finish, then let the first finish: refused. | Building |
| ROLE-10 | An item the control plane marks `needs-fresh` is acted on only when the replica confirmed it with the control plane within `FreshFor` before the effect. With the link down, no such effect happens. | A renewal that returns the item's state; the role checks the time of the last confirmation before the effect. | Cancel an item, cut the link, let its hold time pass: nothing is sent. | Planned |
| ROLE-11 | A caller of a role server is served only under a grant the control plane signed for that caller, that action and that resource, valid for `GrantLife`. With the link up, a revocation reaches the role server as a high-priority item. With the link down, a revoked caller is served for at most `GrantLife` more. | Grants verified with the control plane's grant key pinned at join; a cache keyed by caller, action and resource. | Revoke a token, cut the link, call after `GrantLife`: refused. | Planned |
| ROLE-12 | A report is never lost to a broken link. The role server writes it to a durable outbox before it answers its own client, and replays the outbox in order with the same idempotency keys. A full outbox stops the work that needs a report, with the reason in words; it drops nothing. | The outbox in the role's own store; a size and age bound that refuses new work. | Cut the link, report a thousand facts, restore it: all thousand arrive once, in order. | Planned |
| ROLE-13 | A role server and the control plane agree on a protocol version before work. A role outside the control plane's range is refused with the range in words; it never guesses. An item whose topic the role does not know is handed back as `unsupported`, not failed and not dropped. | `proto_min` and `proto_max` in the manifest; the assertion names the version used. | Start a role one major version behind the window: refused with the range; an unknown topic is handed back. | Planned |
| ROLE-14 | Placement is checked on every call and every record: a repository, a device or an enrollment is refused on a role server that is not ready or is not placed for the Organization, with the reason in words. A suspended Organization's placement refuses writes. | `kernel.role_placements` and the state of the server record, read in the unit of the call. | Place a repository on a pending server: refused, naming the state. | Planned |
| ROLE-15 | Inside a role server that serves several Organizations, every path, row and key is per Organization, and each request is bound to one Organization when it enters. A function that reads another Organization's data fails the role's wall suite. | The role's `OrgScope` made at entry; a per-Organization key encrypts what the role stores. | The wall suite over every store function of a role server. | Planned |
| ROLE-16 | The deletion of an Organization reaches every role server that holds its data: the control plane queues an erase item, and a platform-run role server's confirmation is a participant of the deletion's sweep. | The [deletion participants](tenancy/lifecycle.md#invariants) of the tenancy part; an `erase` topic. | Delete an Organization: its role namespace is empty before its rows are removed. | Planned |
| ROLE-17 | Single-process mode has no shortcut. A role in the control plane's process reaches the control plane through the same authentication, routes, grants and outbox, over an in-process transport. | The transport is the only thing that differs; the same suite runs both ways. | A role in the same process with a revoked key is refused exactly as a remote one is. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Role identity and items | `kernel/access/roles` | Role servers, replicas, join codes, signed-request authentication for the credential kind `role`, and the queue of items with its waiting, built from the Station's identity and item code. |
| Role host | `kernel/role` | Starts the roles chosen by a start setting, makes each role's `Role` value and secret scope, runs each role's join, manifest, claim loop, outbox and grant cache, and carries the in-process transport. |
| Role declaration | a field of the module manifest | A module declares a role: its name, its topics, the operations it may call, its own migrations and settings, and its secret scope. The kernel refuses a role whose topics have no handler. |
| Role test harness | `internal/testlib/role` | A simulated role server for module tests, and a link that can be cut, so each module proves its role's behavior without a network. |
| Git server | `modules/git/role` | The Git role: transport, receive and upload, hooks, browsing, indexing. See [Git servers](git/index.md#git-servers). |
| Device server (working name) | `modules/devices/role` | The device role: the device management protocols, push credentials, the device certificate authority. See [The device server](devices/index.md#the-device-server). |

```mermaid
%% alt: People and tools call the control plane; role servers and agent roles dial out to it with signed requests; Git clients and devices reach the role servers directly; the control plane holds records and the role servers hold data and keys.
flowchart TB
  subgraph EDGE["edge: clients and agents"]
    PE["people, tools, web application"]
    GC["Git clients"]
    DV["phones, tablets, laptops"]
  end
  subgraph ROLES["role servers"]
    GS["Git server"]
    DS["device server"]
    ST["Station, agent roles"]
  end
  subgraph CPL["control plane"]
    CP["records, rules, permissions, ledger, graph, item queue"]
  end
  PE -- "API calls" --> CP
  GC -- "clone, push" --> GS
  DV -- "check in, report" --> DS
  GS -- "signed calls and claims, outbound" --> CP
  DS -- "signed calls and claims, outbound" --> CP
  ST -- "signed calls and claims, outbound" --> CP
```

*Figure: every arrow between a role and the control plane points at the control plane, so the control plane needs no route to any role and no role shares a database with it.*

## Mechanism

A part becomes a role server by a test, is placed by a record, is identified as a Station is, and is served by one protocol to the control plane.

### The role test

A part becomes a role server only if it meets at least one of three tests. A part that meets none stays in the control plane.

| Test | Meaning | Examples that meet it |
|---|---|---|
| Internet-facing | It accepts connections from parties the Organization does not control, from anywhere. | Git clients; devices; clients of a package or image registry. |
| Unusually sensitive keys | It holds keys whose loss lets an attacker act on many other systems. | The device certificate authority's keys and the push credentials of the operating system vendors; the keys that sign code the platform hosts. |
| A very different load shape | Its volume, transfer size or duration differs far from the control plane's short transactions. | Long clones and large pushes; check-in storms from millions of devices; large layer uploads and downloads. |

Pull requests, permissions, pipeline planning, change control, the software graph and the ledger stay in the control plane. Each one is a decision or a record that must be written in one transaction with its ledger entry, in one consistent database, and none meets a test. Every role has a cost: one more program to run, version and secure. The test keeps the number of roles small.

### Catalog of roles

| Role | Kind | Which test it meets | Holds | Reaches | Status |
|---|---|---|---|---|---|
| Control plane | The main server | Not a role | Records, rules, permissions, ledger, graph, item queue | People, tools, role servers, agent roles | Exists (partly in development) |
| Station | Agent role | Not a server | A workspace cache; secrets by reference, resolved at use | Dials out only | In development on branch `station1` (identity and claims) |
| Host agent, device agent | Agent roles of the Station program | Not servers | Local state of one machine or device | Dial out only | Planned |
| Git server | Role server | Internet-facing, sensitive code, load shape | Repository data and a disposable cache | Git clients; dials out to the control plane | Record built on branch `git1`; role planned |
| Device server (working name) | Role server | All three | Push credentials, the device certificate authority's keys, check-in state | Devices; dials out to the control plane | Planned |
| Artifact and registry server | Role server | Internet-facing, load shape | Package and image bytes | Registry clients; dials out to the control plane | Likely; not designed |

An agent role never accepts a connection from a client, so it has no clients to authenticate and nothing to expose; a role server does. Both use the same identity model below. Whether the artifact and registry server is a role is decided when the registry is designed, by the test above.

### Placement

Every role has three placements. The same program, record and contract serve all three, with no special case for either side.

| Placement | Who runs the role server | Where its data and keys are | How it reaches the control plane |
|---|---|---|---|
| Platform-run | The platform, for hosted customers, shared by many Organizations and walled per Organization | On the platform's side, in a namespace and under a key of each Organization | Its own network, signed requests |
| Organization-run | The Organization, on its own premises or in its own cloud, beside a hosted main server | On the Organization's side | Outbound over HTTPS; no inbound route |
| Self-hosted | The customer, who runs the control plane too | On the customer's side | Inside the installation |

```mermaid
%% alt: A shared platform-run role server serves Organization A beside the hosted control plane; Organization B runs its own role server that dials out to the hosted control plane; Organization C runs the control plane and its role server together.
flowchart LR
  subgraph PLAT["platform side"]
    CPH["control plane, hosted"]
    RSP["role server, shared, walled per Organization"]
  end
  subgraph ORGB["Organization B side"]
    RSB["role server run by Organization B"]
  end
  subgraph ORGC["Organization C side, self-hosted"]
    CPC["control plane, self-hosted"]
    RSC["role server, same process or own host"]
  end
  RSP -- "A: signed requests, data in A's namespace" --> CPH
  RSB -- "B: outbound link, data and keys stay in B" --> CPH
  RSC -- "C: link inside the installation" --> CPC
```

*Figure: the placement record, not the program, decides where an Organization's data and keys are; the control plane is the same in all three.*

Placement is chosen per role and per Organization, and for Git per repository, so an Organization may use a platform-run Git server and its own device server. The record is checked on every call (ROLE-14):

1. `kernel.role_servers` names each role server once for the installation: its role, its name, who runs it and its state.
2. `kernel.role_placements`, behind the wall, says which role server an Organization uses for a role and which is its default.
3. A module's own record refines it: `git.repositories.git_server_id` names the Git server of one repository, and a Git server record names its role server.
4. A role server an Organization registers waits in the state `pending` until its first replica connects and a person confirms its key; a call is refused on a server that is not `ready`, with the reason in words.

A platform-run default is made with the Organization's first use of a role, so a person who starts out chooses nothing.

### Identity of a role server

A role server reuses the Station's identity model: a pool-like record, a join code, its own Ed25519 key, a signed request on every call, rotation by the old key, and revocation read on every request. It does not invent a second model.

| | Station | Role server |
|---|---|---|
| Joins with | A join code for a pool | A join code for one role server record, naming its role |
| Key | Its own Ed25519 key; the private key never leaves it | The same, one key for each replica |
| Each request | A signed assertion for the method and path, valid once per server | The same, with the role and the server named |
| Key change | The old key signs a request naming the new key | The same, and a key has a life: it expires unless rotated |
| Revocation | The Station's row is read on every request | The same, per replica and per server |
| Active at join | Yes | No: a person confirms the first replica's key fingerprint |
| Scope | One Organization; the permission `stations.work` | One role; the Organizations its placements name; only the permission of its role |
| Work it claims | Items of its pool, in its own Organization | Items for its server, in the round of the Organizations it serves |
| Who issues the code | A member who may manage Stations | An Organization's owner for its own role server; the operator for a platform-run one |
| What it exposes | Nothing; it only dials out | Its clients' protocols, with TLS credentials that are never the role key |
| Replicas | Many Stations in a pool | Several replicas of one server record, sharing one store |
| Reaches the control plane | Outbound only | Outbound only (ROLE-1) |

A role server holds more than a Station, so two differences follow. Its first replica waits for a person's confirmation of its key fingerprint, so a stolen join code does not give a rogue server an Organization's work. Its keys expire, so an unattended server that stops rotating is refused after `RotateGrace` and must join again.

### Enrollment

1. A person with the right issues a join code for a role server record: the role, a name, a number of uses (one by default) and a life. The code is `lwj_` followed by the record, the code's id and a random secret. The control plane stores only a verifier of the secret, sealed under the installation's key for a platform-run server or the Organization's key for its own, and records the issue in the ledger or the installation's trail.
2. The role server's host makes the role's key pair, keeps the private key readable by itself only, and sends `joinRole`: the code, the public key, a proof (its signature over a digest of the code and the key), the role, its version and the protocol range it speaks. The control plane's address and the fingerprint of its grant key come in the join bundle with the code, so the role pins them before it trusts a grant.
3. The control plane takes one use of the code under the row's lock, verifies the proof, checks that the role matches the code and records a replica in the state `pending`. Every failure answers the same way, and the tries of an address are limited as for every code.
4. The role server shows the key fingerprint. A person confirms it (`confirmRoleReplica`); the replica becomes `active`, and the control plane writes the confirmation as a ledger entry in the person's name.
5. The role server fetches its manifest, runs its self-check (its store answers, its clients' name resolves and its TLS credential is valid) and reports it. The server record moves from `pending` to `ready`.

```mermaid
%% alt: A person issues a join code; the role server starts with it, makes a key pair, joins with a proof, is confirmed by a person, fetches its manifest, runs a self-check and becomes ready.
sequenceDiagram
  participant P as Person
  participant C as Control plane
  participant R as Role server
  P->>C: issue join code for role devices, one use, one hour
  C-->>P: code, control plane address, grant key fingerprint
  P->>R: start the role with the join bundle
  R->>R: make the key pair, keep the private key
  R->>C: joinRole with code, public key, proof, role, versions
  C->>C: take one use, verify the proof, record a pending replica
  C-->>R: replica id, key version 1, protocol range
  R-->>P: show the key fingerprint
  P->>C: confirm the replica
  C->>C: replica active, entry in the ledger
  R->>C: signed manifest request
  C-->>R: placements, settings, limits, grant life
  R->>C: signed report of the self-check
  C->>C: server record pending to ready
```

*Figure: a role server is ready only after a proof of its key, a person's confirmation of the fingerprint and its own report that it can serve.*

### Requests, rotation and revocation

Every later request carries `Authorization: Role <assertion>`, a compact signed token (`EdDSA`) whose issuer and subject are the replica, with its role, its server, its key version, the audience `METHOD path`, its times, the protocol version it uses and an id used once. The control plane reads the replica's row on every request, so a revoked replica and an old key version are refused at once. The control plane stores public keys only: no bearer secret of a role server exists (ROLE-2).

A key rotates when the old key signs a request that names the new key and the new key signs the same request, as for a Station. A replica rotates on a schedule (`RoleKeyLife`) and on request. After a rotation, a request under the old version is refused and recorded, because it means two holders of one key. A replica may rotate within `RotateGrace` after its key expired.

### Scope

A role credential holds one permission, the one its role names (for example `roles.git.serve`). No role of a person holds it. The set of Organizations it may act for is not stored in the credential: the control plane reads the placements of the credential's server on every request (ROLE-4). Revoking a placement therefore ends access for that Organization at the next request, with no key to rotate.

### The protocol to the control plane

The protocol is ordinary calls of the API contract with the credential kind `role`, in three layers: the identity layer above, a **core** layer the kernel owns, and a **role** layer each module owns for its role.

| Message | Direction | Carries | Never carries |
|---|---|---|---|
| `joinRole` | Role to control plane | Code, public key, proof, versions | A secret |
| `getRoleManifest` | Role to control plane | Nothing; the answer is the placements the server serves, their states, settings, limits, the protocol range, the grant key, and the roles' topics | |
| `claimRoleItems` | Role to control plane | The replica's capacity; the call waits up to `MaxWait` | |
| `renewRoleItem`, `finishRoleItem`, `releaseRoleItem` | Role to control plane | A fence, an idempotency key, a result of the record class | Content, keys |
| `decideRoleAccess` | Role to control plane | A digest of the token a client presented, or the client's signed challenge, an action, a resource. The control plane judges it with the caller's permissions, scoped to the Project or repository, and answers with a grant | The token itself |
| `reportRoleEvents` | Role to control plane | A batch of events and facts with their sources and times, each with an idempotency key | Content, keys |
| `rotateRoleKey` | Role to control plane | The proof of the old and the new key | |

### What flows each way

| Flows to the control plane | Stays on the role server |
|---|---|
| Records: ids, names, states, versions, digests, counts, facts with source and time | Content: repository bytes, device reports in full, files |
| Ledger entries, written by the control plane in the unit of the call | Keys: the device certificate authority, push credentials, signing keys |
| The role's self-check, version and health | The role's own store and its clients' credentials |

| Flows to the role server | Meaning |
|---|---|
| Items | Work: a topic, the id of a row of the module that queued it, an Organization, a due time, an expiry and whether it needs a fresh confirmation. The body is fetched by a signed read, through the same authorization. |
| The manifest | Which Organizations the server serves, in what state, with which settings and limits. |
| Grants | A signed statement that a caller may do one thing to one resource until a time. |
| Invalidations | A high-priority item that names credentials or Organizations whose grants end now. |

### How the control plane asks a role to do something

The control plane cannot dial a role (ROLE-1), so a role claims work from a queue. Items are the Station queue's generic items: a topic and the id of a row of the code that queued it, nothing else. A role replica sends `claimRoleItems` and waits. When a module's unit of work queues an item, its transaction's after-commit step wakes a waiting replica of that server, as it does for Stations; one signal per server per period tells the other control plane servers of the cell. The longest a waiting replica waits for an item it may claim is the Station's: the wake as the commit returns on the same server, one notifier period on another, one sweep period if a signal was lost.

Items are walled rows. A claim walks the Organizations a role serves in the kernel's round, as the job queue does, and claims inside one Organization at a time, so no statement reads two Organizations' rows and one Organization's backlog does not delay another's. The claim, the lease, the fence, the finish that takes effect once and the release on revocation are those of the Station queue (ROLE-9).

Two other messages cover what a queue of work does not.

| Need | Mechanism | Bound |
|---|---|---|
| A question the control plane needs answered, such as "which devices does the vendor list" | An **ask**: an item with a reply slot. The role finishes it with an answer of the record class; the waiting API call reads the answer. | `AskWait` 10 seconds, `AskBytes` 64 KiB |
| A person who must read content held on a role server on the customer's side | A **ticket**: the control plane signs a statement for one person, one action and one resource, for the role server as audience; the web application presents it to the role server's own address. | `TicketLife` 2 minutes, used once |

Content never relays through the control plane. Bulk traffic never does either: clients talk to a role server directly, and only the small records about it reach the control plane.

```mermaid
%% alt: A module queues an item and its commit wakes a waiting role replica; the replica claims it under a fence, reads its body, renews the lease while it works, finishes once with an idempotency key, and the control plane records the result and the ledger entry in one transaction.
sequenceDiagram
  participant C as Control plane
  participant R as Role replica
  C->>C: module unit queues an item, ledger entry, commit
  C-->>R: wake the waiting claim
  R->>C: claimRoleItems
  C-->>R: item 41, topic assignment, fence 7, lease 90 seconds
  R->>C: signed read of the item body, Organization named
  C-->>R: ids, versions, due time, needs-fresh
  R->>C: renewRoleItem before the effect
  C-->>R: state still requested, lease extended
  R->>R: do the work on its own data and keys
  R->>C: finishRoleItem, fence 7, idempotency key, result
  C->>C: module operation records the result and its entry, once
  C-->>R: accepted, or the same answer if repeated
  R->>C: claimRoleItems
```

*Figure: the control plane hands out work by being asked, and a result takes effect once because the finish matches the fence and carries an idempotency key.*

### Versions and compatibility

There are two versions, each a major and a minor number: the **core** protocol, which the kernel owns, and each **role** protocol, which the role's module owns. Within a major version a change only adds: a field, an item topic or an operation. The control plane serves its own major version and the one before it for at least `ProtocolWindow` (one release), and says its range in the manifest (`proto_min`, `proto_max`). A role names the version it uses in each assertion and uses the highest both support.

| Case | What happens |
|---|---|
| Same major | Works; unknown fields are ignored, unknown optional operations are not used. |
| Role one major behind | Works within the window; the control plane marks the server `behind` on its page. |
| Role outside the range | Every call but `getRoleManifest` is refused with the range in words; the role keeps serving under unexpired grants and reports itself `incompatible`. |
| Role newer than the control plane | The role uses the highest version the control plane lists; an operation it needs that the control plane lacks is not used, and the role says so in its self-check. |
| An item topic the role does not know | The role hands it back with outcome `unsupported`; the control plane keeps it queued and marks the server `behind`. |

The upgrade order is the control plane first, then the role servers. A role is never required to upgrade in the same step as the control plane.

### When the link is down

The link is down when a role server cannot complete a signed request. The role keeps what its own data and an unexpired grant allow, refuses what needs a fresh decision, queues what it must report, and catches up when the link returns. The control plane marks the server `unreachable` after `LinkLost` without a signed request, and its page and readiness say so.

| What | Behavior with the link down |
|---|---|
| Clients already authorized | Served under their grants until the grants expire (ROLE-11). |
| A client with no grant, or a grant expired | Refused, with the reason in words. |
| A change that must be recorded before it is acknowledged | Refused. A Git push needs its ref update committed in the control plane (GIT-1, GIT-8), so a push is refused; fetch and clone are served from the server's cache with refs as of the last sync, and say so. |
| Reports and facts | Written to the outbox before the client is answered, replayed in order (ROLE-12). |
| An item already claimed | The role keeps working until its lease ends, then stops starting effects for it. An item that needs a fresh confirmation is not acted on (ROLE-10). |
| New enrollments and new placements | Refused with a retry hint; already enrolled devices keep checking in. |
| Settings and limits | The last manifest stays in force. |

When the link returns: the replica fetches the manifest, then claims the backlog (items past their expiry are marked `expired`, not run late), then replays its outbox in order, and finally reports the interval of the outage. The control plane records one ledger entry for the outage with its start, its end and the count of events replayed, so an audit sees a gap, not a silence.

```mermaid
%% alt: A role server is pending after join, ready when it serves, behind or incompatible when versions differ, unreachable when no signed request arrives within LinkLost, and revoked when its replicas are all revoked.
stateDiagram-v2
  [*] --> pending: server registered
  pending --> ready: first replica confirmed, self-check reported
  ready --> unreachable: no signed request within LinkLost
  unreachable --> ready: a signed request, outbox replayed
  ready --> behind: protocol one major behind
  behind --> ready: role upgraded
  ready --> incompatible: protocol outside the range
  incompatible --> ready: role upgraded or downgraded
  ready --> revoked: every replica revoked
  unreachable --> revoked: every replica revoked
```

*Figure: a server's state is derived from what the control plane sees of its signed requests, so a silent role is `unreachable` and never counted as healthy.*

### Single-process mode

The default installation runs the control plane and every role in one process, with no setup. A start setting names the roles (planned spelling `-roles control,git,devices`); a build can serve any set. At first start the host makes, for each role, an internal join code of one use and a short life, a key pair and a secret scope, joins and confirms them itself, and records both in the installation's trail. Nothing is typed by a person.

Credential separation holds in one process because it is made by the host and checked by tests, not left to convention.

| What is separate | How |
|---|---|
| The role's key and assertions | One key per role; one assertion per request; the credential of one role is refused on another's routes (ROLE-5). |
| The role's secrets | One secret scope per role, under a key encryption key derived for that role. The control plane's code has no handle to it, and the build refuses an import of it. |
| The role's store | One schema and one login per role, with rights on that schema and nothing else. |
| The role's settings and limits | Declared by the role's module, read by that role only. |
| Failure | A role's goroutines are contained: a panic in one role stops that role and is reported, not the process. |

The role reaches the control plane over an in-process transport that runs the same authentication, grants, idempotency and outbox as a remote one (ROLE-17). Moving a role out is then a deployment choice:

1. Issue a join code for a new server record of that role.
2. Start the program on the new host with only that role and the join bundle.
3. Confirm its key fingerprint; wait for `ready`.
4. Change the placement, per Organization or per repository.
5. Move what the role holds. For Git, the cache is disposable and rebuilt from the ledger and the packs in storage. For the device server, its keys move by an export and import that needs a second person.
6. Retire the in-process role.

No record and no contract changes. What differs is the transport and the host.

### Which data stays where

| Data | Held by | Why |
|---|---|---|
| Records: repositories, names, devices, profiles, assignments, results, rules, permissions, graph | Control plane | One consistent database, with the ledger in the same transaction |
| The ledger and the installation's trail | Control plane | Insert-only, in the transaction of the change |
| Git ref values and the pack manifest | Control plane (GIT-1, GIT-8) | A push commits all its refs in one transaction |
| Repository content: packs, and the server's cache | The Git server's placement: the service's store, the customer's store behind a Station, or a connected outside system, as the Organization's [storage placement](../concepts/next/storage-placement.md) says | Content stays where the Organization put it |
| Device certificate authority keys, push credentials, device tokens, check-in state | Device server's own secret scope and store | Unusually sensitive keys (DEV-14) |
| Facts, status reports and results | Cut to the device's control level at the device server, sent to the control plane as records with source and time | A personal device's data is collected only at its level (DEV-7) |
| Credentials a client presents | Verified by the control plane for Git; by the device server for devices | A role keeps no verifier of a person's credential |

### The Organization wall inside a role server

A platform-run role server serves many Organizations, so the wall that the database gives the control plane is rebuilt in the role's own store.

1. Each request is bound to one Organization when it enters: the control plane's decision names it for Git, and the Organization's own device certificate authority names it for a device, so one Organization's device certificate is never valid for another.
2. Every path, row and object key starts with the Organization's id. The role's code reaches data only through an `OrgScope` made at that entry.
3. What the role stores is encrypted under a key of the Organization, so a defect that reads another Organization's object finds ciphertext.
4. Each role has its own wall suite, which calls every store function with another Organization's identifiers and fails if any returns data (ROLE-15).

An Organization-run role server serves one Organization and runs the same code.

## Data model

```mermaid
%% alt: A role server has replicas with keys, join codes and placements; a placement ties an Organization to a server; items are walled rows claimed by replicas.
erDiagram
  ROLE_SERVERS ||--o{ ROLE_REPLICAS : "one key each"
  ROLE_SERVERS ||--o{ ROLE_JOIN_CODES : "issued for"
  ROLE_SERVERS ||--o{ ROLE_PLACEMENTS : "serves Organizations"
  ROLE_PLACEMENTS ||--o{ ROLE_ITEMS : "work for"
  ROLE_REPLICAS ||--o{ ROLE_ITEMS : "claims"
  ROLE_SERVERS {
    uuid id PK
    text role
    text name
    text run_by
    uuid owner_org_id
    text state
  }
  ROLE_REPLICAS {
    uuid id PK
    uuid server_id
    bytea public_key
    int4 key_version
    timestamptz key_expires_at
    text state
  }
  ROLE_PLACEMENTS {
    uuid org_id PK
    uuid server_id PK
    text role
    bool is_default
    text state
  }
  ROLE_ITEMS {
    uuid org_id PK
    uuid id PK
    uuid server_id
    text topic
    uuid ref_id
    bigint fence
    bool needs_fresh
    timestamptz expires_at
  }
```

*Figure: the servers, replicas and join codes are installation-wide tables, and placements and items are walled per Organization, so an Organization sees only the servers it is placed on and the work for it.*

| Planned schema | Tables |
|---|---|
| `kernel` | `role_servers` (installation-wide), `role_replicas` (installation-wide, public keys only), `role_join_codes` (installation-wide, sealed verifier), `role_seen` (installation-wide, the time a replica was last seen, written at most once a `SeenEvery`), `role_orgs` (the round of Organizations a server serves), `role_placements` (walled), `role_items` (walled) |
| Role server's own store (not the control plane's database) | The outbox, the grant cache, the replay memory, and the role's per-Organization data and secret scope |

`role_items` is declared bookkeeping for claims and renewals, as the Station queue is: every other write to it, the queuing, the finish, the release and the sweep, writes a ledger entry.

## Failure modes

| Situation | What happens |
|---|---|
| The link between a role server and the control plane is down | The role serves under unexpired grants, refuses what needs a fresh decision, queues reports and replays them on return; the control plane marks it `unreachable` after `LinkLost`. |
| A replica stops | Its leases end; another replica claims its items under a larger fence. With no replica left, the server is `unreachable` and the placement refuses new records. |
| A replica's key is stolen | The thief may call only the role's permission, for the role's Organizations, with every effect a ledger entry naming the replica. A use of a rotated-away key is refused and recorded. Revocation takes effect on the next request and releases the replica's items. |
| A join code is stolen | The thief may join as a `pending` replica that no person confirms, so it claims nothing; if it joins first, the real server's join is refused because the use is spent, and the unexpected pending replica is rejected by the person who sees it. |
| An assertion is replayed to another control plane server | An assertion is accepted once per server, and a record-changing call also carries an idempotency key (ROLE-8), so a replay has no second effect. |
| The role's clock is off | The call is refused with the control plane's time in the answer, and the role reports itself degraded. |
| The outbox is full | The role stops the work that needs a report, with the reason in words, and drops nothing (ROLE-12). |
| The control plane is upgraded before a role | The role keeps working within the window (ROLE-13); one outside it is `incompatible` and serves under grants only. |
| An Organization is suspended | Its placement refuses writes at the control plane and in the manifest the role fetches; reads continue. |
| An Organization is deleted | An `erase` item reaches each role server; a platform-run role's confirmation is part of the sweep (ROLE-16). |
| A role is placed on a server that is not `ready` | The call is refused with the state in words (ROLE-14). |
| One role in a process fails | Its goroutines stop and the failure is reported; the control plane and the other roles continue. |

## Limits

Every limit is a visible setting; a lower value is always allowed.

| Limit | Planned default |
|---|---|
| A join code's life, and its longest life | 1 hour, 7 days |
| Uses of a role join code | 1 |
| A role key's life, and the grace to rotate after it | 90 days, 14 days |
| An assertion's life, and the clock skew allowed | 60 seconds, 2 minutes |
| `MaxWait` of a claim, and `LinkLost` | 30 seconds, 90 seconds |
| `GrantLife`, and the most it may be set to | 5 minutes, 1 hour; 0 asks the control plane on every request |
| `FreshFor` for a `needs-fresh` item | 60 seconds |
| `ManifestEvery` | 30 seconds, and at once on a wake |
| Outbox bound | 1 GiB and 72 hours; above it the role refuses the work that needs a report |
| Events in one report | 500 events or 1 MiB |
| `AskWait`, `AskBytes` | 10 seconds, 64 KiB |
| `TicketLife` | 2 minutes, used once |
| `ProtocolWindow` | One major version |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Role servers dial out, and the control plane never dials in. | The control plane calls the role's address. | A customer would open an inbound route to its network for a hosted service, and a taken-over control plane could reach into every customer's role server. | A role is asked through a queue, so a request waits for a wake: the commit on the same server, one notifier period on another. |
| The Station's identity reused, with a wider scope. | A second identity model for roles; one shared secret per role. | Two models are two sets of defects. A shared secret is a bearer secret that can be read back. | A role's credential has fields a Station's does not: a role, a server, a key life. |
| Signed requests, one per call. | Mutual TLS with a certificate per role. | A proxy that ends TLS in front of a customer's network breaks it; a signed request is checked by the control plane on every request and carries its method and path. | The control plane verifies a signature on every request. |
| Long-poll claims first. | A long-lived stream for everything. | The queue and its waiting exist for Stations and work through every proxy; each reconnect re-authenticates, so a revocation takes at most one poll to be seen. | A stream, with lower latency, is added later for wakes only; items keep the same meaning. |
| Records flow up; content and keys stay on the role. | Copy content to the control plane for convenience. | An Organization that places data on its own side must be able to keep it there; the control plane then holds nothing it could be made to hand over. | The control plane shows only records: counts, states, digests and names. |
| Short grants cached by the role. | Ask the control plane on every request; cache decisions without a limit. | One request per clone would load the control plane, and an unbounded cache would make revocation meaningless. | A revoked caller is served for up to `GrantLife` while the link is down. |
| A person confirms the first replica. | Active at join, as for a Station. | A role holds more than a Station: an Organization's work and the path to its device keys. | One confirmation at setup, and none in single-process mode, where the host makes both sides. |
| Credentials separate in one process. | One credential for all the roles of a process. | A taken role would then speak as all of them; splitting a role out later would change the identity model. | A key and a store login per role, even in the smallest installation. |
| Placement is a record. | A role chosen by the program's build. | The same program must serve a hosted Organization, an Organization with its own server and a self-hosted installation. | Every call reads the placement, which is a keyed read in the call's unit. |
| A role only when a test is met. | A role for every module. | Each role is another program to run, version and secure. | Some parts stay in the control plane and share its load. |

## Verification

Not built. Each module with a role carries a conformance suite against the simulated role of `internal/testlib/role`, and the kernel carries these:

- The wall suite over `role_placements` and `role_items`, and each role's own wall suite over its store (ROLE-15).
- Identity tests that mirror the Station's: join by code and proof, a replay, a rotation, a revocation, a stolen code and a wrong role (ROLE-2, ROLE-3, ROLE-4).
- Claim tests for a paused replica, many replicas and a revoked replica (ROLE-9), and the benchmark of the Station queue, run again over the round of Organizations.
- Link tests that cut the connection at each step of a call, an item and a report, and then check that nothing is lost, doubled or acted on stale (ROLE-8, ROLE-10, ROLE-11, ROLE-12).
- A version matrix of the control plane and the role at N, N-1 and N+1, with an unknown topic (ROLE-13).
- The credential-separation tests in one process (ROLE-5), and the same suite run in one process and across two processes, which must give the same results (ROLE-17).
- A classification test over every message field (ROLE-6), and a deletion test that fails if a role's namespace survives its Organization (ROLE-16).

Not covered by a test: the strength of separation between roles in one process against an attacker who can read the process's memory, and the behavior of a customer's own network.

## Build order

The foundation is built in slices; the devices module's [build order](devices/index.md#build-order) starts its role on the third.

| Slice | Builds | Waits on | Done proves |
|---|---|---|---|
| R0 | The records: role servers, replicas, join codes, placements; the routes a person uses to issue a code, confirm a replica and revoke | The Station identity code (branch `station1`) | The wall suite passes; join, confirm and revoke work; ROLE-3 |
| R1 | Signed role calls and the item queue with the round of Organizations, waiting and the notifier | R0; the Station claim queue; the API contract carrying the credential kind `role` | ROLE-1, ROLE-2, ROLE-4, ROLE-9 |
| R2 | Grants, reports with idempotency keys, the outbox, the manifest and versions | R1; scoped permissions for decisions; data classification of message fields | ROLE-6, ROLE-8, ROLE-10 to ROLE-14 |
| R3 | The role host: a role declared in a module manifest, the start setting, the in-process transport, credential separation, the test harness | R2; the module runtime (branch `module2`): migrations, settings, Kit | ROLE-5, ROLE-15, ROLE-17 |
| R4 | The reach of deletion, suspension and placement changes to roles | R3; the deletion participants of the tenancy part | ROLE-16 |

## Known limits

Single-process mode separates credentials, secret scopes and logins; it does not separate memory, so an attacker who can read the process's memory reads every role's secrets. An installation that must stop that runs the role in its own process.

An assertion is accepted once per control plane server, so a replay to another server within its life is accepted there once. Record-changing calls are protected by their idempotency keys (ROLE-8); reads are not. The Station form has the same gap, to be closed by a server nonce.

A report is as trustworthy as the role server that sends it. A taken role server can report false facts, which the ledger records with their source (DEV-5), and cannot change any other record.

Ref names, commit identifiers and pack digests are records in the control plane even when the code is on a customer's side. They show the shape of a repository, not its content.

A customer-run role server that is offline when its Organization is deleted cannot confirm the erase. The design owes it a record of the erase until it connects, with a longest life, and the record is not designed here.

The reach of a browser to a role server on the customer's side needs that server's address to be reachable from the person's network.

Moving what a role holds from one role server to another is a procedure of each role, not of the foundation. A role server's own store, replication and backup are on the role's page.

The artifact and registry server is a likely role and is not designed. A stream transport for wakes is not part of the first version.
