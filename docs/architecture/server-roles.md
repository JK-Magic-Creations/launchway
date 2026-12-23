---
title: "Server roles and placement"
level: architecture
status: next
question: "How does a part of the platform that faces the internet, holds unusually sensitive keys or has its own load shape run as a separate server, prove who it is to the main server, and stay correct when the link between them breaks?"
---

# Server roles and placement

**In short.** The platform will be one program family. The main server is the **control plane**: records, rules, permissions, the ledger and the software graph. A part that faces the internet, holds unusually sensitive keys or has a load shape very different from the control plane's becomes a **role server** (Git hosting and device management first), and no other part does. A role server joins with a join code, holds its own Ed25519 key, signs every request it makes and only ever dials out: the identity model of a Station, with a narrower scope and stricter enrollment. Records and ledger entries flow to the control plane through its API; content and keys stay on the role server. A small installation runs every role in one process with no setup and a separate credential for each role. Splitting a role out onto its own host or onto the customer's side is a deployment choice that changes no record and no contract. The first milestone is one real role that joins, claims one item and reports one fact through the real unit of work; everything marked Later waits.

::: warning Planned
Built: the record of the Git servers that hold repositories, and the records of role servers, replicas and join codes with their enrollment moves, and the routes that register, enroll, confirm and revoke them (the first slice of the [build order](#build-order), R0; see [Role server operations](../reference/role-servers.md)). Everything else on this page is planned. The primitives this page reuses (signed requests, the item queue and the module runtime) are in development and not merged. A name in a code span is a planned spelling, not an identifier that exists in the repository, unless this paragraph says it is built.
:::

**Up:** [Product model](../concepts/product-model.md) · [Architecture](index.md)

**Down:** [Git servers](git/index.md#git-servers) · [The device server](devices/index.md#the-device-server) · [Pipeline execution](pipelines/execution.md#enrollment-and-identity)

## Problem and scope

Two planned parts do not fit inside the control plane. Git hosting serves clone and push to many clients, in long transfers, over the internet, for code that a customer may need to keep inside its own network. Device management speaks the device management protocols to devices anywhere, in check-in storms, and holds the keys that can command or impersonate every device of an Organization. Putting them in the main server would put an internet endpoint, very sensitive keys and an unusual load beside the records of every Organization. Building each as its own kind of server, with its own way to run, join and talk back, would give two identity models to secure and two ways to fail. Both need one foundation: how a role server runs, how it is identified, and how it talks to the control plane.

In scope: the role test, the catalog of roles, placement, the identity of a role server, the protocol to the control plane, behavior when the link is down, the erasure of an Organization's data on a role server, single-process mode, which data stays where, and the wall inside a role server that serves several Organizations. Out of scope: what each role does with its clients, which is on [Git servers](git/index.md#git-servers) and [The device server](devices/index.md#the-device-server); the Station's steps and claims, on [Pipeline execution](pipelines/execution.md); and the content of storage placement, on [Storage placement](../concepts/next/storage-placement.md). What is not needed for the first role is in [Later](#later).

Terms used exactly. The **control plane** is the main server; it runs no Git program and speaks no device protocol. A **role server** is a server program started in a role: it accepts connections from its own clients, holds data or keys the control plane does not, and speaks one protocol to the control plane. An **agent role** is a role of the Station program that runs on a machine or device and only dials out. A **placement** is the record that says which role servers an Organization may use for a role and which is its default; a module's own record names the **holder** of each object (for Git, of each repository). A **replica** is one running instance of a role server, with its own key. An **item** is a unit of work the control plane queues for a role server to claim. A **grant** is a statement signed by the control plane that one caller may do one thing to one resource on one role server until a time.

| Who | What they get |
|---|---|
| A small installation | One process runs the control plane and every role, with nothing to configure. Each role has its own key, secrets and database login from the first start. |
| An Organization with a hosted main server | A Git server or a device server on its own side that dials out, with the code and the device keys on its own side, chosen role by role. |
| An enterprise or a customer that runs everything | The control plane and each role on separate hosts, with replicas, a placement per Organization and a holder per repository, and the control plane never dialing in. |

## Invariants

Every invariant is planned. The slice column names the slice of the [build order](#build-order) that holds it. Station primitives that a row reuses are prior work in development, not status.

| Id | Property | Will be held by | Test that must fail it | Slice |
|---|---|---|---|---|
| ROLE-1 | The control plane never opens a connection to a role server. Every message in either direction is a request the role server makes, including a claim that waits. | The protocol has only role-initiated requests; the control plane has no client for a role's address, and the build refuses one ([STN-1](pipelines/execution.md#invariants) has the same form). | Run a role server whose address the control plane cannot route to: it joins, claims and reports. | R1 |
| ROLE-2 | Every request of a role server carries an assertion signed by its replica's key that binds the request: method, path, canonical query, a digest of the body the verifier received, and the idempotency key when present, with the role, server, key version, times and an id. A changed request field, an old key version or a revoked replica is refused on every control plane server. A server accepts an assertion once. A check made again while a call waits (a recheck) reads revocation, key version and placement only and never takes the assertion again. | The Station's request authentication with a role scope and the binding below; per-server replay memory; writes deduplicated by ROLE-8. | Change the query or one byte of the body of a captured request: refused. Present one assertion to two control plane servers with the same read: the second acceptance is the stated limit; with a write: one effect. | R1 |
| ROLE-3 | A join code joins at most its number of replicas, only until it expires or is voided, and only with proof of the private key it registers. It names one role and one server record. Every new replica starts `pending` and is activated only when a person with the right confirms its key fingerprint, shown by the role server at join and in the web application. A pending, expired or revoked replica is allowed only the operations of the [state table](#enrollment). | The Station's join code (`UseJoinCode`, `VerifyJoinProof`) extended with the role, the record and the pending state. | Join with a code of another role; join twice with a one-use code; call `claimRoleItems` from a pending replica; enroll a second replica on a server that is already ready and use it before it is confirmed: each refused. | R0 |
| ROLE-4 | A role credential is allowed only the permission of its role, and only for an object whose holder is its server. The kernel asks the object's module for the holder named in the request and refuses a mismatch, so two Git servers serving one Organization each reach only their own repositories. An Organization with no placement for the server is refused first. Both are read on every request. | The authorizer for the credential kind `role`; `kernel.role_placements`; the module's holder lookup for each operation. | A Git server calls a device operation, then an Organization it is not placed for, then a repository held by another Git server of the same Organization: each refused and recorded. | R1 |
| ROLE-5 | Roles never share credentials. Each role has its own key, enrollment, secret scope, store login and settings, and the credential of one role is refused on another's routes. The control plane's code has no handle to a role's secret scope. This separates credentials, not trust: roles in one process share memory, the process's privileges and its executed code, and an installation that must contain the compromise of one part runs that part in its own process. | One `Role` value per role made by the host; separate key encryption keys per role; a login and schema per role; the build refuses an import of a role's secret scope from the control plane. | In one process, ask the control plane's code for the device role's secret scope: refused. Present the Git role's assertion on a device route: refused. | R3 |
| ROLE-6 | Every message of the role protocol has a schema that lists each field with its type, its [data class](classification/index.md) and a maximum size, and refuses an undeclared field. No field has a secret or content class, and none is unbounded text or bytes. A schema cannot recognize secret bytes in a permitted field; the bound and the review of each field are the protection. | The contract's schemas for the credential kind `role`; a check that fails the build on an unbounded or unclassified field. | Add an unbounded field to a role message: the build fails. Send an undeclared field: refused. | R2 |
| ROLE-7 | Every effect of a role call on the control plane, except a claim, a renewal and the time a replica was last seen, is made by an operation a module declared, in the module's unit of work, with its ledger entry in the same transaction naming the role server and replica as the actor. A role writes no table. The three exceptions are bookkeeping, declared as the Station queue declares them. | The [unit of work](modules/index.md); operations declared with the credential kind `role`; a `role` actor in the ledger and the trail. | A role call whose operation writes without an entry: rolled back. A claim and a renewal write no entry; every other write to an item does. | R1 |
| ROLE-8 | A write from a role is applied once, however often it is sent and through whichever control plane server and replica, and independently of the API's 24-hour key memory. A finish, renewal or release is deduplicated by its fence. A report is a run of numbered events of one Organization from one server; the control plane applies event `n` only after `n - 1` and keeps the last applied number with the effect, so a repeat is acknowledged without effect, however old. A role writes an event to its outbox in the same local transaction as the change it reports. The retry contract of every other operation is planned; contract open, see [Open before R2, R4 and R5](#open-before-r2-r4-and-r5). | Per-Organization counters with no gaps in the role's store; `kernel.role_streams` updated in the unit of the report. | Lose the reply to a report, retry it 25 hours later through another replica: one effect. Roll back a local change: its event number is not used. | R2 |
| ROLE-9 | An item is claimed by one replica at a time under a lease and a fence. After the lease ends another replica may claim it under a larger fence, and every renewal, finish and hand-back of the old holder is refused. A finish takes effect once. The revocation of a replica releases its items in the revocation's transaction. | The claim statement of the Station item queue, with the role server in the place of the pool and the claim made inside one Organization at a time. | Pause a replica past its lease, let another finish, then let the first finish: refused. | R1 |
| ROLE-10 | A command that cannot be undone is sent only after a dispatch authorization: one control plane transaction that locks the command and checks the current fence, that it is not canceled, that its hold time has passed, that its Clearance holds and that the caps allow it (counting the authorization against them), and then marks it `dispatching` under its stable dispatch id. Cancellation closes when that transaction commits. A renewal authorizes nothing. What happens when a sender stops after an authorization is planned; contract open, see [Open before R2, R4 and R5](#open-before-r2-r4-and-r5): until it is settled, such a command ends `uncertain` and nothing sends it again by itself. | `authorizeRoleDispatch`; a dispatch log in the role's store written before each step; the driver's capability table. | Race a cancel against the authorization: exactly one wins. Cut the link before, during and after the authorization: nothing is sent unauthorized and a canceled command is never sent. | R5 |
| ROLE-11 | A caller of a role server is served under a grant bound to the role server, the Organization, the action, the resource and the caller's credential, valid for `GrantLife`. A grant is checked with the control plane's grant key, which rolls over only by a key signed by one the role already trusts. An invalidation reaches every replica and, delivered or not, no grant is served after its expiry. | Grants verified against pinned keys; a revocation epoch carried by every response and delivered to every replica. | Present a grant for another server, another Organization or another resource: refused. Revoke with two replicas and a disconnected role: the grant ends by its expiry at the latest. | R5 |
| ROLE-12 | A report is never lost to a broken link. The role server writes it to a durable outbox before it answers its own client, and replays the outbox in order. A full outbox stops the work that needs a report, with the reason in words; it drops nothing. | The outbox in the role's store; a size and age bound that refuses new work. | Cut the link, report a thousand facts, restore it: all arrive once, in order. | R2 |
| ROLE-13 | A role server and the control plane use one agreed pair of versions: the core protocol and the role's protocol, each with a major and a minor number. Messages are validated strictly against the agreed version. An item is offered only to a replica that advertised its topic and version. A replica outside the range is refused with the range in words, and an item no replica advertised is a diagnostic of the server, not a state that stops the server. | `getRoleSelf` returns the supported pairs; the claim carries the replica's topics. | Mix replicas that support different topics: each claims only its own, no item cycles between them, and the compatible replicas keep claiming. Start a replica outside the range: refused with the range, and it recovers when upgraded. | R2 |
| ROLE-14 | Placement and readiness are checked on every call and record: an object is refused on a role server that is not `ready`, or that is not its holder, with the reason in words. Readiness, reachability and compatibility are separate facts: readiness comes from enrollment and the self-check, and only it gates what an authenticated replica may do; reachability and compatibility are diagnostics, and a replica that authenticates may report even when its server was last marked `unreachable`. A suspended Organization's placement refuses writes. | `kernel.role_placements` and the readiness of the server record, read in the unit of the call; the [state table](#enrollment). | Place a repository on a pending server: refused, naming the state. Reconnect a replica with a non-empty outbox to a server marked `unreachable`: its reports are accepted. | R1 |
| ROLE-15 | Inside a role server that serves several Organizations, every path, row and key is per Organization and each request is bound to one Organization when it enters. A function that reads another Organization's data fails the role's wall suite. | The role's `OrgScope` made at entry; a per-Organization key encrypts what the role stores. | The wall suite over every store function of a role server. | R3 |
| ROLE-16 | Planned; contract open, see [Open before R2, R4 and R5](#open-before-r2-r4-and-r5). The direction: when an Organization's deletion begins, every role server that holds its data is recorded as owed an erasure before any placement row is removed, through a path that works after the Organization is `deleting` and authorizes nothing else; the control plane distinguishes **erase requested** from **erase verified**; the sweep waits for a platform-run holder and not for a customer-run one. | The erasure participant of the tenancy part; `kernel.role_erasures`; `listRoleErasures` and `ackRoleErasure`. | Delete an Organization with a populated stream and with holders in each condition of [Verification](#verification). | R4 |
| ROLE-17 | Single-process mode has no shortcut. A role in the control plane's process reaches the control plane through the same authentication, binding, routes, grants and outbox, over an in-process transport. | The transport is the only thing that differs; the same suite runs both ways. | A role in the same process with a revoked key is refused exactly as a remote one is. | R3 |
| ROLE-18 | Moving an object from one holder to another is staged: the new holder is prepared and verified, then one transaction switches the holder and raises its generation, and every later write must carry the generation. The old holder's writes are refused from the switch on. | A holder generation in the module's record, checked by the unit of every write. The generation is fixed at its first value until moves exist, and a grant then verifies the current generation. | Interrupt a move before and after the switch: the old holder serves before it, the new one after it, and the old one cannot write after it. | Later |

### Cell peers are not role servers

ROLE-1 is about role servers, and it stands. Something else exists today and must not be mistaken for it: **cell peers**, servers of one cell that are the same program with the same database and keyring in the same trust zone, where one of them holds a disk the others do not. They ask it. A server with no repositories asks the Git role to read them and to commit to them, on a listener of the Git role that only the cell's servers reach (`-git-peer-listen`, `-git-role-address`; the chart sets both). Both ends prove the cell's peer key, derived from a key of the installation that the key provider keeps wrapped, over TLS 1.3. The Git role decides nothing about people on that listener: the server that asks has made every check, and says who it asks for so the Git role can log it.

This is never used for a role server that joined with a code, whether on a customer's side or anywhere without the database: it has no database and no keyring, so it has no peer key, and the control plane asks it nothing. It dials out, as every role server does. The asking side accepts only the address the operator set and a server that proves the cell's key (`kernel/cellpeer`, whose tests refuse a stranger on either side).

Each server makes its own certificates from the key, good for 30 days, and makes them again after 15. The key itself is changed with `server rotate-peer-key`, run on a host with the server's files. Once the key has been rotated, the command refuses to rotate it again unless it is run with `-servers-restarted`, which says that every server has started since: a server that had not would hold neither of the two newest keys. Servers read the key when they start, so restart every server after it, one at a time: a restarted one and one still waiting accept each other, because each accepts the version before the newest. For the same reason **a key that was taken is refused everywhere only after two rotations, each followed by a restart of every server**.

One Organization may hold at most half of the calls a server has waiting on the Git role, so its slow reads leave room for every other Organization's.


## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Role identity and items | `kernel/access/roles` | Role servers, replicas, join codes, authentication of the credential kind `role`, and the queue of items with its waiting, built from the Station's identity and item code. |
| Role host | `kernel/role` | Starts the roles chosen by a start setting, makes each role's `Role` value and secret scope, runs each role's join, claim loop and outbox, and carries the in-process transport. |
| Role declaration | a field of the module manifest | A module declares a role: its name, its topics and versions, the operations it may call, the holder lookup of each, its own migrations and settings, and its secret scope. |
| Git server | `modules/git/role` | The Git role. See [Git servers](git/index.md#git-servers). |
| Device server (working name) | `modules/devices/role` | The device role. See [The device server](devices/index.md#the-device-server). |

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

Pull requests, permissions, pipeline planning, change control, the software graph and the ledger stay in the control plane. Each one is a decision or a record that must be written in one transaction with its ledger entry, in one consistent database, and none meets a test. Every role costs one more program to run, version and secure; the test keeps the number of roles small.

### Catalog of roles

| Role | Kind | Which test it meets | Holds | Reaches | Status |
|---|---|---|---|---|---|
| Control plane | The main server | Not a role | Records, rules, permissions, ledger, graph, item queue | People, tools, role servers, agent roles | Exists (partly in development) |
| Station | Agent role | Not a server | A workspace cache; secrets by reference, resolved at use | Dials out only | In development (identity and claims) |
| Host agent, device agent | Agent roles of the Station program | Not servers | Local state of one machine or device | Dial out only | Planned |
| Git server | Role server | Internet-facing, sensitive code, load shape | Repository data and a disposable cache | Git clients; dials out to the control plane | The record is built; the role is planned |
| Device server (working name) | Role server | All three | Push credentials, the device certificate authority's keys, check-in state | Devices; dials out to the control plane | Planned |
| Artifact and registry server | Role server | Internet-facing, load shape | Package and image bytes | Registry clients; dials out to the control plane | Likely; not designed |

An agent role never accepts a connection from a client, so it has no clients to authenticate and nothing to expose; a role server does. Both use the identity model below.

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
    RSP["role server, shared, walled per Organization"]
    CPH["control plane, hosted"]
  end
  subgraph ORGB["Organization B side"]
    RSB["role server run by Organization B"]
  end
  subgraph ORGC["Organization C side, self-hosted"]
    RSC["role server, same process or own host"]
    CPC["control plane, self-hosted"]
  end
  RSP -- "A: signed requests, data in A's namespace" --> CPH
  RSB -- "B: outbound link, data and keys stay in B" --> CPH
  RSC -- "C: link inside the installation" --> CPC
```

*Figure: the placement record, not the program, decides where an Organization's data and keys are; the control plane is the same in all three.*

Placement is chosen per role and per Organization, so an Organization may use a platform-run Git server and its own device server. The records:

1. `kernel.role_servers` names each role server once for the installation: its role, name, who runs it and its state. A server's state is the one source of its readiness. A customer-run server names its owner by a plain id with no foreign key: ending the Organization revokes the server and its replicas and keeps the record, so the erasure the Organization is owed can be asked of the server and verified (ROLE-16). Built.
2. `kernel.role_placements`, behind the wall, lists the role servers an Organization may use for a role, with a default for new objects.
3. A module's record names the holder of each object. For Git, `git.repositories.git_server_id` names a Git server record, and a later expand migration adds `git.servers.role_server_id`, a nullable column with no foreign key (a module's tables do not reference the kernel's). The kernel checks, in the unit of the write, that the named role server is placed for the Organization and has the role Git.
4. The check on every call is two reads: the placement for the Organization, and the holder of the exact object. Two Git role servers serving one Organization each reach only their repositories (ROLE-4).

**Git rollout.** The column is record-only at first. A Git server row whose `role_server_id` is empty is unbound and fails closed on every role route: no grant, ref commit or erasure is served for a repository on it. Unbound rows keep working on the module's own paths exactly as they do now. Platform default servers are bound when the platform's Git role server exists, and a customer-run server is bound when its join code is issued. The path that decides whether a repository may be made on a server (`holder`, which reads `git.servers.state`) switches to the live readiness of the bound role server in the first Git role slice, per row, once the row is bound; an unbound row keeps using the column. When every row is bound, a contract migration makes the column required and drops `state`.

A role server an Organization registers waits `pending` until a replica is confirmed and has reported a self-check; an object is refused on a server that is not `ready`.

### Identity of a role server

A role server reuses the Station's identity model: a record, a join code, its own Ed25519 key, a signed request on every call, rotation by the old key, and revocation read on every request. Stations keep their current rules. The stricter rules below apply to role servers only, because a role holds more.

| | Station | Role server |
|---|---|---|
| Joins with | A join code for a pool | A join code for one role server record, naming its role |
| Key | Its own Ed25519 key; the private key never leaves it | The same, one key for each replica |
| Each request | A signed assertion for the method and path, valid once per server | The same, binding query, body digest and idempotency key too (ROLE-2) |
| Key change | The old key signs a request naming the new key | The same, and a key has a life: it expires unless rotated |
| Revocation | The Station's row is read on every request | The same, per replica and per server |
| Active at join | Yes | No: a person confirms every replica's key fingerprint |
| Scope | One Organization; the permission `stations.work` | One role; the objects whose holder is its server; only its role's permission |
| Work it claims | Items of its pool, in its own Organization | Items for its server, in the round of the Organizations it serves |
| Who issues the code | A member who may manage Stations | An Organization's owner for its own role server; the operator for a platform-run one |
| What it exposes | Nothing; it only dials out | Its clients' protocols, with TLS credentials that are never the role key |
| Reaches the control plane | Outbound only | Outbound only (ROLE-1) |

### Enrollment

1. A person with the right issues a join code for a role server record: the role, a name, a number of uses (one by default) and a life. The code is `lwe_` (its own prefix, so it is never read as a Station's code) followed by the server's id, the code's id and a random secret, in one base 62 number with a checksum, as an API token's text is. The control plane stores only a verifier of the secret, sealed under the installation's key for a platform-run server or the Organization's key for its own, and records the issue.
2. The replica's host makes a key pair, keeps the private key readable by itself only, and sends `joinRole`: the code, the public key, a proof (its signature over a digest of the code and the key), the role and its versions. The join code is confidential, used once and sent once over TLS; it is useless after its use or expiry. The control plane's address and the fingerprint of its grant key come in the join bundle, so the role pins them.
3. The control plane takes one use under the row's lock, verifies the proof, checks that the role matches the code and records the replica `pending`. Every failure answers the same way, and the tries of an address are limited.
4. The role server shows the key fingerprint. A person confirms it (`confirmRoleReplica`); the replica becomes `active`, and the control plane writes the confirmation as a ledger entry in the person's name. Every replica, including each added later to a ready server, goes through this.
5. The replica fetches its manifest, runs its self-check (its store answers, its clients' name resolves, its TLS credential is valid, no data of an unknown Organization) and reports it. When the server's first active replica has reported, the server moves from `pending` to `ready`.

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
  C-->>R: replica id, key version 1, supported versions
  R-->>P: show the key fingerprint
  P->>C: confirm the replica
  C->>C: replica active, entry in the ledger
  R->>C: signed manifest request
  C-->>R: placements, settings, limits, grant keys
  R->>C: signed report of the self-check
  C->>C: server record pending to ready
```

*Figure: a replica serves only after a proof of its key, a person's confirmation of its fingerprint and its own report that it can serve.*

What each state allows. Everything not listed is refused with the state in words. Readiness gates the operations; reachability and compatibility do not, and are diagnostics.

| Operation | `pending` replica | `active`, server not `ready` | `active`, server `ready` | Key expired, within `RotateGrace` | Revoked |
|---|---|---|---|---|---|
| `getRoleSelf` (own state, supported versions) | Yes | Yes | Yes | Yes | No |
| `getRoleManifest`, `reportSelfCheck` | No | Yes | Yes | No | No |
| `claimRoleItems`, `renewRoleItem`, `finishRoleItem`, `releaseRoleItem`, `reportRoleEvents`, `decideRoleAccess`, `authorizeRoleDispatch` | No | No | Yes | No | No |
| `listRoleErasures`, `ackRoleErasure` | No | Yes | Yes | No | No |
| `rotateRoleKey` | No | Yes | Yes | Yes | No |

| Separate fact | What it is | What it changes |
|---|---|---|
| Readiness: `pending`, `ready`, `revoked` | Set by enrollment and the self-check | The columns above |
| Reachability: `reachable`, `unreachable` | Derived from the time of the last signed request | Shown on the server's page and checked when a new object is placed; never refuses an authenticated replica, so a replica that reconnects with a full outbox replays it |
| Compatibility of a replica | Its versions against the supported pairs | A replica outside the range may only call `getRoleSelf` and `rotateRoleKey`; its server stays `ready` and other replicas keep working |
| Unsupported topics | Items no replica advertised | A count on the server's page; no state change |

### Requests, rotation and revocation

Every later request carries `Authorization: Role <assertion>`, a compact signed token (`EdDSA`) whose issuer and subject are the replica, with its role, server, key version, times, the versions used and an id used once. It also carries `req`, the SHA-256 of the **canonical request**: the method, the path, the query with its parameters sorted by name then value and percent-encoded, the SHA-256 of the body bytes the verifier received (of the empty string when there is none) and the idempotency key (empty when absent), each on its own line. The verifier recomputes `req` from what it received. No bearer secret of a role server exists, and a captured assertion cannot be used for another request.

The control plane keeps replay memory per server, as for Stations: an assertion is accepted once per server. A replay to another server within the assertion's life is accepted there once for a read; this is a stated limit. A write is safe regardless: its effect is deduplicated by its fence, its event number or its bound idempotency key (ROLE-8), kept by the control plane, so the replica holds no replay state that matters. A long poll rechecks by reading the replica's revocation, key version and placement only; it never takes its assertion again. The Station queue's waiting uses the same recheck.

A key rotates when the old key signs a request that names the new key and the new key signs the same request, as for a Station. A replica rotates on a schedule (`RoleKeyLife`) and on request. After a rotation, a request under the old version is refused and recorded, because it means two holders of one key. After expiry a replica may only rotate, within `RotateGrace`; after that it must join again.

### Scope

A role credential holds one permission, the one its role names (for example `roles.git.serve`), and no person's role holds it. The control plane reads the replica's server, the Organization's placement and the object's holder on every request (ROLE-4). Revoking a placement or a holder therefore ends access at the next request, with no key to rotate.

### The protocol to the control plane

The protocol is ordinary calls of the API contract with the credential kind `role`, in three layers: the identity layer above, a **core** layer the kernel owns, and a **role** layer each module owns for its role.

| Message | Direction | Carries | Never carries |
|---|---|---|---|
| `joinRole` | Role to control plane | The join code (confidential, single use), public key, proof, versions | A private key or a reusable secret |
| `getRoleSelf`, `getRoleManifest` | Role to control plane | Nothing; the answers are the state and supported versions, the placements the server serves, their states, settings, limits and grant keys | |
| `claimRoleItems` | Role to control plane | The replica's topics and versions; the call waits up to `MaxWait` | |
| `renewRoleItem`, `finishRoleItem`, `releaseRoleItem` | Role to control plane | A fence and a result of the record class | Content, keys |
| `reportRoleEvents` | Role to control plane | Numbered events of one Organization with their sources and times | Content, keys |
| `decideRoleAccess`, `authorizeRoleDispatch` | Role to control plane | Later slice: see [grants](#grants) and [dispatch](#dispatch-of-a-command-that-cannot-be-undone) | |
| `listRoleErasures`, `ackRoleErasure` | Role to control plane | The erasure path | |
| `rotateRoleKey` | Role to control plane | The proof of the old and the new key | |

### What flows each way

| Flows to the control plane | Stays on the role server |
|---|---|
| Records: ids, names, states, versions, digests, counts, facts with source and time | Content: repository bytes, device reports in full, files |
| The role's self-check, version and health | Keys: the device certificate authority, push credentials, signing keys |
| Ledger entries are written by the control plane, in the unit of the call | The role's own store and its clients' credentials |

| Flows to the role server | Meaning |
|---|---|
| Items | Work: a topic, the id of a row of the module that queued it, an Organization, a due time and an expiry. The body is fetched by a signed read, through the same authorization. |
| The manifest | Which Organizations the server serves, in what state, with which settings and limits. |
| Grants and invalidations | Later slice: [grants](#grants). |

### How the control plane asks a role to do something

The control plane cannot dial a role (ROLE-1), so a role claims work from a queue. Items are the Station queue's generic items: a topic and the id of a row of the code that queued it, nothing else. A replica sends `claimRoleItems` and the call waits. When a module's unit of work queues an item, its transaction's after-commit step wakes a waiting replica of that server, as it does for Stations; one signal per server per period tells the other control plane servers of the cell. The longest a waiting replica waits for an item it may claim is the Station's: the wake as the commit returns on the same server, one notifier period on another, one sweep period if a signal was lost.

Items are walled rows. A claim walks the Organizations a role serves in the kernel's round, as the job queue does, and claims inside one Organization at a time, so no statement reads two Organizations' rows. The long-poll wait holds no unit's transaction. The claim, lease, fence, finish that takes effect once and release on revocation are the Station queue's (ROLE-9). An item is offered only to a replica that advertised its topic (ROLE-13).

```mermaid
%% alt: A replica's claim is outstanding before a module queues an item; the commit answers the claim with the item under a fence; the replica reads the body, renews the lease while it works, finishes once, and the control plane records the result and the ledger entry in one transaction.
sequenceDiagram
  participant C as Control plane
  participant R as Role replica
  R->>C: claimRoleItems, the call waits
  C->>C: module unit queues an item, ledger entry, commit
  C-->>R: answer the waiting claim: item 41, topic assignment, fence 7, lease 90 seconds
  R->>C: signed read of the item body, Organization named
  C-->>R: ids, versions, due time
  R->>R: do the work on its own data and keys
  R->>C: renewRoleItem while it works
  C-->>R: lease extended
  R->>C: finishRoleItem, fence 7, result
  C->>C: module operation records the result and its entry, once
  C-->>R: accepted, or the same answer if repeated
  R->>C: claimRoleItems, the next wait
```

*Figure: the control plane hands out work by answering a call the role already made, and a result takes effect once because the finish matches the fence.*

### Reports, the outbox and write identity

A role never writes a control plane table. It reports through `reportRoleEvents`: a run of events of one Organization, numbered from a counter with no gaps that the role keeps in its own store and increments in the same local transaction as the change the event reports, so an acknowledged change and its event commit together or not at all. The outbox is in the role's shared store, so a replica that takes over continues the same numbering.

The first slice has one stream for each Organization and role server. Its cost is serialization: the counter row of the role's store is locked while a local transaction holds an allocation, and the control plane's stream row is locked while a report applies, so one busy Organization's events are numbered and applied one run at a time. Two rules keep that short: the number is allocated as the last statement of the local transaction, and events are sent in batches of many events (`ReportBatch`), applied as one run. Splitting a stream by shard or by device is [Later](#later) and is decided by the benchmark in [Verification](#verification), not by estimate.

The control plane applies the run's first event only if its number is one more than the last applied for that Organization and server (`kernel.role_streams`, updated in the unit of the report); a number at or below it is acknowledged without effect, and a number beyond it is refused as a gap and the server is marked. Each event becomes a module operation with its own ledger entry (ROLE-7). The deduplication state is a number, not a time-limited key, so it covers any retry age. The API's 24-hour memory of an idempotency key still protects one-off calls, and the key is bound by the signature.

### Versions and compatibility

The pair of versions in use is the core protocol's and the role protocol's, each a major and a minor number. `getRoleSelf` lists the pairs the control plane supports for the role. The replica uses the highest pair both support and names it in each assertion. Messages are validated strictly against that version: an unknown field is refused, and a minor version adds fields only to messages that name it. A replica advertises its topics and their versions in its claim, and an item is offered only to a replica that advertised it. If no replica of a server advertised a topic, its items stay queued and are not offered again and again; the server's page shows the count, and the server stays `ready` while compatible replicas claim the work they support. A replica outside the range is refused everywhere but `getRoleSelf` and `rotateRoleKey`, reports itself incompatible and recovers when upgraded or downgraded. The control plane is upgraded first. The first version requires the same major; a window of one previous major is [Later](#later).

### When the link is down

The link is down when a role server cannot complete a signed request. The role keeps what its own data and its own authentication allow, refuses what needs a fresh decision, queues what it must report, and catches up when the link returns. The control plane marks the server `unreachable` after `LinkLost` without a signed request, and its page says so; this is a diagnostic and does not stop the server's replicas from reporting when they reconnect.

| What | Behavior with the link down |
|---|---|
| A client the role authenticates itself (an enrolled device) | Served from the last synced records, see [enrolled devices](#enrolled-devices). |
| A client that needs a grant (a Git client) | Served under its unexpired grant; refused after it expires (ROLE-11). |
| A change that must be recorded before it is acknowledged | Refused. A Git push needs its ref update committed in the control plane (GIT-1, GIT-8), so a push is refused; fetch and clone are served from the server's cache with refs as of the last sync, and say so. |
| Reports and facts | Written to the outbox before the client is answered, replayed in order (ROLE-12). |
| An item already claimed | The role keeps working until its lease ends, then starts no effect for it. |
| A command that cannot be undone | Not sent: it needs a dispatch authorization (ROLE-10). One already authorized is finished by the rule of that invariant. |
| New enrollments and new placements | Refused with a retry hint. |
| Settings and limits | The last manifest stays in force. |

When the link returns: the replica fetches the manifest, claims the backlog (items past their expiry are marked `expired`, not run late), replays its outbox in order, and reports the interval of the outage. The control plane records one ledger entry for the outage with its start, its end and the count of events replayed, so an audit sees a gap and not a silence.

```mermaid
%% alt: A role server's readiness is pending after join, ready once a replica is confirmed and has reported a self-check, and revoked only by an explicit revocation; reachability and compatibility are separate diagnostics.
stateDiagram-v2
  [*] --> pending: server registered
  pending --> ready: replica confirmed, self-check reported
  pending --> revoked: explicit revocation
  ready --> revoked: explicit revocation
```

*Figure: readiness is the only state that gates a replica, so a role that was unreachable or behind still replays its reports when it authenticates.*

### Grants

Later slice (R5), needed before a Git server serves clients. A role server never judges what a person may do; it asks, and caches the answer.

- **Request.** `decideRoleAccess` carries a digest of the credential the client presented (the token's hash, or the key's fingerprint with the client's signed challenge), the action and the resource. The control plane judges it with the caller's permissions, scoped to the Project or repository, and answers with a grant.
- **Grant.** A signed statement with the audience (the role server), the Organization, the caller, the action, the resource, the holder generation (fixed at its first value until moves exist, when the grant verifies the current one), a key id, an issue and an expiry (`GrantLife`), and a binding to the presenter's credential digest. It is the role's cache entry, not a token the client holds: the client proves itself to the role with its own credential on every request (the token itself, an SSH signature, a device certificate), and the role serves it only if the digest matches the grant's binding.
- **Rejection.** A grant for another server, Organization, resource, action or credential, or past its expiry, is refused.
- **Grant keys.** The role pins the fingerprint of the control plane's grant key at join. A new key is published in the manifest signed by a key the role already trusts, and both are valid for `GrantKeyOverlap`, which exceeds `GrantLife`. After a suspected compromise the operator issues a new join bundle and the role joins again.
- **Invalidation.** Revocations are numbered by an epoch per server. Every response to a signed call carries the epoch, and a replica that sees a larger one fetches the invalidations since its own before serving from its cache. An invalidation wakes every waiting replica of the server, unlike work, which wakes one. A replica that has not heard from the control plane for `GrantLife` serves no grant at all, so delivery delayed, lost or to a disconnected role ends access by the grant's expiry at the latest.

### Enrolled devices

A device is authenticated by the device server itself: by the device certificate of its Organization's authority, or by the agent key registered at enrollment. It needs no grant. The device's enrollment record, with its state, is synced to the device server through the manifest and items; retiring a device is an invalidation.

Two things differ with the link down. A device **keeps its already-installed configuration** whatever happens: the device enforces it itself. The **server still delivering managed payloads** (assignments, declarations, packages, commands) is bounded: a device whose record was last synced active may check in and is served the last synced payloads for at most `DeviceOfflineLife`, and receives nothing that needs a dispatch authorization. After `DeviceOfflineLife` the device server stops serving managed payloads, answers check-ins without them and queues reports within the outbox bound. A device retired during the outage is served for at most that time, and refused at the first sync after the link returns.

### Dispatch of a command that cannot be undone

Later slice (R5), needed before the first irreversible action (D5 of the [device build order](devices/index.md#build-order)). The queue's fence protects the control plane's record of a finish; it does not protect the external effect. A dispatch authorization does.

```mermaid
%% alt: Before sending an irreversible command the replica logs its intent, asks the control plane for a dispatch authorization, which one transaction grants only if the command is current, not canceled, cleared and within caps; the replica sends with the dispatch id, logs it and finishes; a crash is resolved by the dispatch id.
sequenceDiagram
  participant R as Role replica
  participant C as Control plane
  participant V as Device or vendor
  R->>R: log dispatch D, phase authorizing
  R->>C: authorizeRoleDispatch item 41, fence 7, dispatch id D
  C->>C: one transaction: lock the command, check the fence, not canceled, hold passed, Clearance, caps
  C->>C: count it, state dispatching, ledger entry
  C-->>R: authorized, cancel is closed
  R->>R: log dispatch D, phase sending
  R->>V: send with dispatch id D
  R->>R: log dispatch D, phase sent
  R->>C: finishRoleItem, fence 7, sent
  C->>C: command sent, entry, once
```

*Figure: cancellation and dispatch are ordered by one transaction on the command's row, so a cancel that commits first stops the send and one that commits after is refused.*

1. Each command has a stable **dispatch id** made when it is requested. It is the vendor's command identifier where the protocol takes one.
2. `authorizeRoleDispatch` runs in one transaction that locks the command row. It checks the caller's current fence, that the command is `held`, not canceled, past its hold time by the database's clock, with its Clearance still valid and within the caps (which it counts). It then moves the command to `dispatching` and writes the entry. A cancel is a transaction on the same row, so either it commits first and the authorization is refused, or the authorization commits first and the cancel is refused with "already dispatching". Cancellation closes when the authorization commits.
3. The replica writes its dispatch log (authorizing, sending, sent) in its store before each step. A repeated call with the same dispatch id returns the existing authorization and never counts against the caps again.
4. A replica that crashes after an authorization leaves the command `dispatching`. Until the contract in [Open before R2, R4 and R5](#open-before-r2-r4-and-r5) is settled, the command ends `uncertain`, which a person resolves by a new request and a new Clearance, and nothing sends it again by itself.
5. An authorization is valid for `DispatchWindow`. A `dispatching` command whose window ends with no finish becomes `uncertain`.

### Erasure of an Organization's data

Planned; contract open, see [Open before R2, R4 and R5](#open-before-r2-r4-and-r5). What follows is the intended direction, and none of it is a settled guarantee until the acceptance criteria there are met.

Ordinary role calls stop when an Organization is `deleting`: the tenancy door refuses them, and the sweep removes the walled placements and items. Erasure therefore needs a path of its own.

1. When the sweep first asks the erasure participant of the roles, before any row is removed, the participant takes a **snapshot of every holder**: the role servers placed for the Organization and those that modules name as holding its objects. It writes one `kernel.role_erasures` row for each, with the holder, an opaque Organization id, the time requested and the state `requested`. These rows are installation-wide, not walled, and hold nothing else.
2. A role server finds its rows through `listRoleErasures` and acknowledges each with `ackRoleErasure`, carrying its own statement of what it removed (the namespace, the count of objects, that the Organization's key is destroyed). Both calls authorize by the role's own rows in `kernel.role_erasures`, not by placement, so they work after the Organization is `deleting` and after its rows are gone. They permit nothing else: no claim, report, decision or manifest for that Organization.
3. For a platform-run holder, the participant does not finish until the acknowledgement arrives, so the sweep stops with the rows in place (LIFE-12). An operator may mark a dead platform-run server retired, which records the erasure as `abandoned` in the trail.
4. For a customer-run holder, the sweep does not wait. The row stays `requested` for `EraseOwedLife`. A holder that connects at any time within it, including after the sweep, lists and acknowledges, and the row becomes `verified` and is then removed with an entry in the installation's trail. When the life ends, the row is removed and the trail records the holder as `unverified`.
5. **Requested** means the control plane recorded the notice. **Verified** means the role server acknowledged with its statement; the control plane cannot see the role's disk. The end of the deletion in the trail lists each holder as verified, unverified or abandoned. A role server holds the data of an Organization absent from its manifest as an orphan, reports it in its self-check and erases it only by its owner's act.

This keeps one row per holder about a deleted Organization, which the tenancy page's rule that a deleted Organization holds no row in any table does not yet allow: that rule gains the exception of these rows, which carry no Organization data.

```mermaid
%% alt: Deleting an Organization records an erasure row for each holder before the sweep; the platform-run holder acknowledges and the sweep continues; the customer-run holder is offline, the sweep finishes, and the holder acknowledges later within EraseOwedLife.
sequenceDiagram
  participant C as Control plane
  participant P as Platform-run holder
  participant U as Customer-run holder
  C->>C: deletion begins, the Organization is deleting
  C->>C: sweep asks the participant, snapshot of holders in role_erasures
  P->>C: listRoleErasures
  C-->>P: one erasure
  P->>C: ackRoleErasure with its statement
  C->>C: platform-run acknowledged, the sweep removes the rows
  C->>C: Organization deleted, customer-run row stays requested
  U->>C: listRoleErasures, later
  C-->>U: one erasure
  U->>C: ackRoleErasure
  C->>C: row verified, removed, entry in the trail
```

*Figure: the erasure notice survives the Organization's rows, so a holder that reconnects after the sweep still erases and is recorded as verified.*

### Single-process mode

The default installation runs the control plane and every role in one process, with no setup. A start setting names the roles (planned spelling `-roles control,git,devices`). At first start the host makes, for each role, an internal join code of one use and a short life, a key pair and a secret scope, joins and confirms it itself, and records both in the installation's trail. Nothing is typed by a person.

| What is separate | How |
|---|---|
| The role's key and assertions | One key per role; the credential of one role is refused on another's routes (ROLE-5). |
| The role's secrets | One secret scope per role, under a key encryption key derived for that role. The control plane's code has no handle to it. |
| The role's store | One schema and one database login per role, with rights on that schema and nothing else. |
| The role's settings and limits | Declared by the role's module, read by that role only. |
| Failure | A role's goroutines are contained: a panic in one role stops that role and is reported, not the process. |

What is not separate: memory, the process's privileges and executed code. An attacker who runs code in the process reads every role's secrets. Use separate processes, and separate hosts where the placement requires it, wherever the compromise of one part must not reach another: the device server's certificate authority and push credentials, and any role whose keys a customer holds. The role reaches the control plane over an in-process transport that runs the same authentication, binding and outbox as a remote one (ROLE-17). Moving a role out is then a deployment choice:

1. Issue a join code for a new server record of that role.
2. Start the program on the new host with only that role and the join bundle.
3. Confirm its key fingerprint and wait for `ready`.
4. For each object to move, follow the staged move (ROLE-18, Later): prepare and verify, then switch.
5. Retire the in-process role after an erasure of what it held.

No record and no contract changes. What differs is the transport and the host.

### Which data stays where

| Data | Held by | Why |
|---|---|---|
| Records: repositories, names, devices, profiles, assignments, results, rules, permissions, graph | Control plane | One consistent database, with the ledger in the same transaction |
| The ledger and the installation's trail | Control plane | Insert-only, in the transaction of the change |
| Git ref values and the pack manifest | Control plane (GIT-1, GIT-8) | A push commits all its refs in one transaction |
| Repository content: packs, and the server's cache | The Git holder's placement: the service's store, the customer's store behind a Station, or a connected outside system, as the Organization's [storage placement](../concepts/next/storage-placement.md) says | Content stays where the Organization put it |
| Device certificate authority keys, push credentials, device tokens, check-in state | Device server's own secret scope and store | Unusually sensitive keys (DEV-14) |
| Facts, status reports and results | Cut to the device's control level at the device server, sent to the control plane as records with source and time | A personal device's data is collected only at its level (DEV-7) |
| Credentials a client presents | Verified by the control plane for Git, by the device server for devices | A role keeps no verifier of a person's credential |

### The Organization wall inside a role server

A platform-run role server serves many Organizations, so the wall that the database gives the control plane is reproduced in the role's own store.

1. Each request is bound to one Organization when it enters: the control plane's decision names it for Git, and the Organization's own device certificate authority names it for a device, so one Organization's device certificate is never valid for another.
2. Every path, row and object key starts with the Organization's id. The role's code reaches data only through an `OrgScope` made at that entry.
3. What the role stores is encrypted under a key of the Organization, so a defect that reads another Organization's object finds ciphertext.
4. Each role has its own wall suite, which calls every store function with another Organization's identifiers and fails if any returns data (ROLE-15).

An Organization-run role server serves one Organization and runs the same code.

## Data model

```mermaid
%% alt: A role server has replicas with keys, join codes and placements; a placement ties an Organization to a server; items are walled rows claimed by replicas; a stream row holds the last applied event number; erasure rows outlive the Organization.
erDiagram
  ROLE_SERVERS ||--o{ ROLE_REPLICAS : "one key each"
  ROLE_SERVERS ||--o{ ROLE_JOIN_CODES : "issued for"
  ROLE_SERVERS ||--o{ ROLE_PLACEMENTS : "may serve"
  ROLE_SERVERS ||--o{ ROLE_ERASURES : "owed"
  ROLE_PLACEMENTS ||--o{ ROLE_ITEMS : "work for"
  ROLE_PLACEMENTS ||--|| ROLE_STREAMS : "applied events"
  ROLE_SERVERS {
    uuid id PK
    text role
    text name
    text run_by
    uuid owner_org_id
    text state
    bigint grant_version
    bigint version
    timestamptz revoked_at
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
    uuid id PK
    uuid server_id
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
    timestamptz expires_at
  }
  ROLE_STREAMS {
    uuid org_id PK
    uuid id PK
    uuid server_id
    bigint applied_seq
  }
  ROLE_ERASURES {
    uuid server_id PK
    uuid org_ref PK
    text state
    timestamptz requested_at
    timestamptz expires_at
  }
```

*Figure: servers, replicas, join codes and erasure rows are installation-wide tables, and placements, items and streams are walled per Organization with the `(org_id, id)` key every walled table has, so an erasure notice outlives the Organization's rows and nothing else does.*

| Planned schema | Tables |
|---|---|
| `kernel` | `role_servers`, `role_replicas` (public keys only), `role_join_codes` (sealed verifier), `role_seen` (the time a replica was last seen, written at most once a `SeenEvery`), `role_orgs` (the round of Organizations a server serves), `role_invalidations` (the grant epochs, Later), `role_erasures`: installation-wide. `role_placements`, `role_items`, `role_streams`: walled. |
| Role server's own store (a schema and a login of the role, not the control plane's tables) | The outbox and its counters, the dispatch log, the grant cache, the replay memory, the role's per-Organization data and secret scope |

Each walled table has the primary key `(org_id, id)` with a UUID `id`. `role_placements` has a unique key `(org_id, server_id, role)`, and `role_streams` a unique stream key `(org_id, server_id)`. `role_items` is bookkeeping for claims and renewals, as the Station queue is; every other write to it writes a ledger entry (ROLE-7).

## Failure modes

| Situation | What happens |
|---|---|
| The link between a role server and the control plane is down | The role serves what its own authentication and unexpired grants allow, refuses what needs a fresh decision, queues reports and replays them on return; the control plane marks it `unreachable` after `LinkLost`. |
| A replica stops | Its leases end; another replica claims its items under a larger fence. With no replica left, the server is `unreachable`, and a new object is refused on it with that reason. |
| A replica's key is stolen | The thief may call only the role's permission, for the objects the server holds, with every effect a ledger entry naming the replica. A use of a rotated-away key is refused and recorded. Revocation takes effect on the next request and releases the replica's items. |
| A join code is stolen | The thief may join as a `pending` replica that no person confirms, so it claims nothing. If it joins first, the real server's join is refused because the use is spent, and the person who sees the unexpected pending replica rejects it. |
| A captured assertion is replayed | Another request is refused by the binding. The same read replayed to another control plane server is accepted there once (a stated limit); the same write has no second effect (ROLE-8). |
| The role's clock is off | The call is refused with the control plane's time in the answer, and the role reports itself degraded. |
| The outbox is full | The role stops the work that needs a report and drops nothing (ROLE-12). |
| A reply to a report is lost | The retry, through any replica and at any age, is acknowledged without a second effect (ROLE-8). |
| The role crashes around a dispatch | The dispatch id and the driver's capability decide: sent again, looked up, or `uncertain` (ROLE-10). |
| The control plane is upgraded before a role | A same-major replica keeps working; a replica outside the range is refused, serves what its own data allows and recovers when upgraded (ROLE-13). |
| An Organization is suspended | Its placement refuses writes at the control plane and in the manifest the role fetches; reads continue. |
| An Organization is deleted | Planned direction: each holder is owed an erasure; a platform-run holder blocks the sweep until it acknowledges; a customer-run holder has `EraseOwedLife`. The contract is open (ROLE-16). |
| An object is placed on a server that is not `ready`, or not its holder | The call is refused with the state or the holder in words (ROLE-4, ROLE-14). |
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
| Outbox bound | 1 GiB and 72 hours; above it the role refuses the work that needs a report |
| `DispatchWindow` | 5 minutes |
| `EraseOwedLife` | 90 days |
| `GrantLife`, `GrantKeyOverlap` (Later) | 5 minutes, 1 hour; the overlap exceeds the life |
| `DeviceOfflineLife` | 24 hours |
| `ReportBatch` | 500 events or 1 MiB |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Role servers dial out, and the control plane never dials in. | The control plane calls the role's address. | A customer would open an inbound route to its network for a hosted service, and a taken-over control plane could reach into every customer's role server. | A role is asked through a queue, so a request waits for a wake: the commit on the same server, one notifier period on another. |
| The Station's identity reused, with stricter enrollment for roles only. | A second identity model; one shared secret per role. | Two models are two sets of defects. A shared secret is a bearer secret that can be read back. | Fields a Station's credential does not have: a role, a server, a key life, a confirmation. |
| A signature that binds the request, with replay memory per server. | A server-bound challenge on every request. | The challenge needs a round trip or shared state through the load balancer. The binding stops reuse for another request, and writes need no replay state because of ROLE-8. | A replayed read is accepted once at another server. |
| Writes deduplicated by fence and by numbered events kept at the control plane. | A time-limited idempotency key for everything. | A key memory shorter than the outbox's retry age would apply an old report twice. | A numbered stream per Organization and server, and a gap is an error that needs a person. |
| A dispatch authorization in one transaction. | A recent renewal as proof of freshness. | A cancel can commit between a renewal and the send; a transaction orders them. | An irreversible send needs the control plane at that moment. |
| Long-poll claims first. | A long-lived stream for everything. | The queue and its waiting exist for Stations and work through every proxy; each reconnect re-authenticates. | A stream, with lower latency, is Later. |
| Records flow up; content and keys stay on the role. | Copy content to the control plane. | An Organization that places data on its own side must be able to keep it there. | The control plane shows only records. |
| An erasure notice that outlives the Organization. | Ordinary items for erasure; waiting forever for a customer-run holder. | The door refuses ordinary calls once an Organization is `deleting`; an offline customer's server cannot hold up a deletion without end. | One narrow row per holder after deletion, with a maximum life. |
| Every replica confirmed by a person. | Active at join; only the first replica confirmed. | A role holds more than a Station, and a later replica of a ready server would otherwise serve on a stolen code. | A confirmation for each replica; scale-out by delegation is Later. |
| Credentials separate in one process, with processes advised where isolation matters. | One credential for all roles of a process; claiming isolation. | A taken role would speak as all of them. Shared memory is not hidden by separate keys. | A key and a store login per role, even in the smallest installation. |
| Placement is a record, and the holder is a record of each object. | A role chosen by the program's build; the Organization's placement alone as authority. | Two servers can serve one Organization. | Two keyed reads per call. |
| A role only when a test is met. | A role for every module. | Each role is another program to run, version and secure. | Some parts stay in the control plane and share its load. |

## Verification

Not built. The kernel carries these tests; each module with a role proves its own role against the first role's test.

- The wall suite over `role_placements`, `role_items` and `role_streams`, and each role's own wall suite over its store (ROLE-15).
- Identity tests that mirror the Station's: join by code and proof, a rotation, a revocation, a stolen code and a wrong role; a second enrollment against a server that is already `ready` (ROLE-3); each operation in each state of the state table.
- Binding tests over two control plane servers: change the query, the body or the idempotency key of a captured request and it is refused; replay a read and a write to the second server, and check the stated read limit and the single write effect; a long poll's recheck never takes its assertion again (ROLE-2).
- Holder tests: two Git role servers in one Organization, each refused on the other's repositories (ROLE-4).
- Claim tests for a paused replica, many replicas and a revoked replica, and the Station queue's benchmark run again over the round of Organizations (ROLE-9).
- Report tests: lose a reply, retry after 25 hours through another replica, one effect; roll back a local change, its number is not used; a gap is refused (ROLE-8, ROLE-12).
- A benchmark of the single stream: a hot Organization with concurrent check-ins, and the drain of a backlog, reported as events a second and the wait of the slowest allocation, before any sharding is designed.
- Link tests that cut the connection at each step of a call, an item and a report (ROLE-12).
- Dispatch tests that cut the link or crash a replica before, during and after each step, against drivers of each capability, with a cancel racing the authorization (ROLE-10).
- Grant tests: another server, Organization, resource and caller refused; a key rollover; a revocation with two replicas and a disconnected role (ROLE-11).
- A retired device across an outage: retired while the link is down, served for at most `DeviceOfflineLife`, refused at the first sync after the link returns, and its installed configuration unchanged.
- A version matrix: a mixed-version server whose replicas advertise different topics, one replica outside the range and its recovery, with the server staying `ready` and compatible replicas still claiming (ROLE-13).
- Reconnect with a non-empty outbox to a server last marked `unreachable`: the reports are accepted and applied in order (ROLE-14).
- A schema test that fails on an unbounded or unclassified role message field (ROLE-6).
- Credential-separation tests in one process (ROLE-5), and the same suite run in one process and across two, which must give the same results (ROLE-17).
- Erasure tests, which hold only once the contract in [Open before R2, R4 and R5](#open-before-r2-r4-and-r5) is settled: delete an Organization with a populated stream, and with a platform-run holder (the sweep waits for its acknowledgement), a customer-run holder offline (the sweep finishes and the notice survives), one that reconnects after the sweep (it erases, acknowledges, and is verified), one that reconnects after `EraseOwedLife` (unverified, reported as an orphan), and an erasure path call that tries to claim, report or decide (refused) (ROLE-16).

Not covered by a test: the strength of separation between roles in one process against an attacker who can read the process's memory, and the behavior of a customer's own network.

## Build order

The foundation is built in slices. The first milestone is slices R0 to R3 with one synthetic role, the [device server skeleton](devices/index.md#d1-the-device-server-role-skeleton), which is R3's integration deliverable: it joins, is confirmed, claims one item and reports one fact through the real unit of work, with credential separation and retry correctness.

| Slice | Builds | Waits on | Done proves |
|---|---|---|---|
| R0 | The records: role servers, replicas and join codes, and the enrollment-state transitions: issue, join, confirm and revoke, for replicas and servers. Built as records and a service, and as the routes that call them with a person's or an operator's session ([Role server operations](../reference/role-servers.md)); inside an Organization the routes that ask for no passkey also accept an API token; the rest wait for the token slices | Station identity | The tables hold only installation-wide records and no raw code; the transitions and the state table over every pair; ROLE-3 |
| R1 | Placements, signed role calls with the canonical binding, and the item queue with the round of Organizations. Prerequisites that R1 includes: the API contract accepts a role credential on declared Organization operations; a role permission and the authorizer for it; a `role` actor in the ledger and the trail; a claim that holds no unit's transaction while it waits | R0; the Station claim queue and its recheck ruling | ROLE-1, ROLE-2, ROLE-4, ROLE-7, ROLE-9, ROLE-14 |
| R2 | Reports with numbered events and the outbox, the manifest and self-check, versions | R1; the data classes of message fields; the retry contract of [Open before R2, R4 and R5](#open-before-r2-r4-and-r5) | ROLE-6, ROLE-8, ROLE-12, ROLE-13 |
| R3 | The role host for one role: a role declared in a module manifest, the start setting, the in-process transport, credential separation, the role's wall. Its integration deliverable is [D1](devices/index.md#d1-the-device-server-role-skeleton): one synthetic device role exercising the real signed call, queue, unit of work and outbox | R2; the module runtime (migrations, settings, Kit) | ROLE-5, ROLE-15, ROLE-17, and the first milestone |
| R4 | The reach of deletion, suspension and placement changes to roles; the erasure path. Production gating: no real customer's data is placed on a role before R4 | R3; a reviewed change to the tenancy contracts (see [Open before R2, R4 and R5](#open-before-r2-r4-and-r5)) | ROLE-16 |
| R5 | Grants and the dispatch authorization | R3; scoped permissions for decisions; the Clearance for dispatch; the single-send contract of [Open before R2, R4 and R5](#open-before-r2-r4-and-r5) | ROLE-10, ROLE-11 |

R5's grants are needed before a Git server serves clients, and its dispatch authorization before the first irreversible device action. R4 is needed before any customer data is placed on a role.

## Open before R2, R4 and R5

These contracts are deliberately not designed here. Each is gated on the slice that implements it, and the invariants that depend on it are marked planned with the contract open. The acceptance criteria are what a reviewed design of the contract must meet.

### Erasure contract (before R4; ROLE-16)

R4 depends on a reviewed change to the tenancy contracts. Acceptance criteria:

- The participant `Erase` contract: it adds no rows, and it may run concurrently and repeatedly.
- Global work is not nested inside an Organization's door, and the actors of the installation's trail cover the work.
- The protected allowlist of global tables covers `kernel.role_erasures` and the tables that keep a role's rows, and the sweep's rules for a table are met.
- A durable snapshot of the holders is created once, before any sweep batch, and keeps acknowledgements across repeated sweeps.
- An acknowledgement and an expiry are audited through a narrow path of their own.
- The deletion-completion entry reports each holder's status as of the deletion, and a later acknowledgement is a separate entry.
- A customer-run holder whose key expired has an erase-only recovery identity, or the promise is narrowed to holders that can still authenticate.
- A platform-run holder has independently confirmed cleanup, or an audited abandonment documented as an exception.

### Single external send (before R5; ROLE-10)

Acceptance criteria:

- An atomic, durable send claim shared by every replica, so two replicas cannot both send.
- No automatic resend after an ambiguous lookup.
- A retry only where the receiver guarantees deduplication for the whole retry window.
- Tests for a paused sender and for a takeover.

### Per-operation retry contract (before R2; ROLE-8)

Acceptance criteria:

- A renewal has a fixed deadline or a renewal id.
- A finish and a release are checked by the fence.
- A report is numbered, and a partially overlapping batch skips the applied prefix and commits the new suffix together with the cursor.
- Every other write uses an idempotency key that is bounded in life, correctly scoped and stable across replicas.
- The limit that a read replayed to another control plane server is accepted once stays stated.

## Later

Not needed for the first role; each is designed here only as far as its invariant or table, and not scheduled.

| Item | Why it waits |
|---|---|
| A synchronous `ask` of a role by an API call | The first role needs no question answered inside a request; asks need a bounded reply slot and a deadline. |
| Browser tickets: a signed statement for one person, one action and one resource, presented to a role server on the customer's side | Needs the grant contract and a reachable role address; content must not relay through the control plane. |
| A window of one previous major version | The first version requires the same major. |
| The general role test harness and a link-cutting proxy for every module | The first role's tests are written for that role. |
| A stream transport for wakes | The claim's long poll serves the first role. |
| Sharded or per-device event streams | One stream for each Organization and server serves the first slice; sharding is decided by the benchmark. |
| Enrollment of a replica by delegation from an active replica | Every replica is confirmed by a person first. |
| The staged move of an object between holders (ROLE-18) | No object moves in the first slices. |
| The artifact and registry server | A likely role; decided when the registry is designed, by the role test. |
| Grants, `GrantLife` and `DeviceOfflineLife` as settings | Part of R5. |

## Known limits

Single-process mode separates credentials, secret scopes and logins; it does not separate memory, privileges or code, so code running in the process reads every role's secrets. An installation that must stop that runs the role in its own process.

A read assertion replayed to another control plane server within its life is accepted there once. A report or a finish cannot be applied twice (ROLE-8); the retry contract of other writes is open. The Station form has the same gap for reads.

A report is as trustworthy as the role server that sends it. A taken role server can report false facts, which the ledger records with their source (DEV-5), and cannot change any other record.

Ref names, commit identifiers and pack digests are records in the control plane even when the code is on a customer's side. They show the shape of a repository, not its content.

If the erasure direction holds, an erase is verified only by the role server's own statement, and a customer-run holder that never reconnects within `EraseOwedLife` leaves its data in place and is recorded as unverified.

The role records (R0a, built) have these limits. The cap of 256 servers per owner counts the servers that are not revoked and is checked without a lock on the owner, so registrations made at the very same moment by one owner can pass it by as many as were in flight; the name stays exact. A revoked server stays as a record until the erasure step of a deleted Organization removes it, so an owner holds at most 1024 rows of servers, revoked ones included, and is refused a new server above that. The sweep removes a revoked replica 30 days after its revocation, and after that its public key can enroll again: it needs a new code and a person's confirmation like any other key. The `version` column of a server and of a replica is bumped on every change but nothing compares it yet; the routes of R0b take it as a condition of a change.

Moving what a role holds from one role server to another is a procedure of each role on top of ROLE-18. A role server's own store, replication and backup are on the role's page.
