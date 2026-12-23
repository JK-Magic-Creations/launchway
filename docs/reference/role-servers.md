---
title: "Role server operations"
level: reference
status: exists
question: "Which operations enroll, confirm, revoke and serve the replicas of a role server, who may call each, and what do they answer?"
---

# Role server operations

**Question.** Which operations enroll, confirm, revoke and serve the replicas of a role server, who may call each, and what do they answer?

**Up:** [Server roles and placement](../architecture/server-roles.md)

The operations are in `kernel/access/contract.yaml`, merged into `api/openapi.yaml`. They register a role server, issue the join codes that let its replicas enroll, and let a person confirm each replica by the fingerprint of its key. No replica is served anything until a person has confirmed it. Once a replica is active it calls two operations of its own, with a call it signs: it reads its own state and moves to a new key ([The replica's signed call](#the-replicas-signed-call)). A role server is a server that runs one role (Git hosting, device management) apart from the main server; the page above says why and how.

## Who calls them

The same twelve operations are offered twice.

| Where | Routes | Who | Permission | Where a change is recorded |
|---|---|---|---|---|
| Inside an Organization, for the servers it runs itself | `/v1/organizations/{organization}/role-servers`, `.../role-replicas/{replica}` and `.../role-join-codes/{code}` | A member of the Organization, signed in | `roles.read` to read (maintainer, Owner, auditor); `roles.manage` to change (Owner) | The Organization's ledger, in the request's own transaction |
| Under the installation, for the servers the platform runs | `/v1/installation/role-servers`, `.../role-replicas/{replica}` and `.../role-join-codes/{code}` | An operator, signed in | `roles.operate` | The installation's trail |

A caller who lacks the permission in an Organization gets `not_found`, the answer for an Organization that does not exist. A server, a code or a replica of another owner is `not_found` as well, whatever the caller may do: a server of an Organization is not found under the installation, one of the platform is not found inside an Organization, and one Organization never finds another's. An operation under the installation answers `forbidden` to a caller who is not an operator.

A person's or an operator's signed-in session may call every route. Inside an Organization the routes that ask for no recent passkey also accept an API token, so the command line (`launchway access ...`) has them; the reads are tools of an agent too. A token carries no passkey assertion, so the steps below that need one (join codes, confirming a replica, revoking a server) are refused to a token. The routes under the installation take an operator's session only.

## Operations

`{server}` is the id of a server, `{replica}` of a replica, `{code}` of a join code. Each operation under the installation has the same name with `Installation` after its verb (`createInstallationRoleServer`), the same body and the same answer.

| Operation | Method and path (inside an Organization) | Needs | Step-up | Answers |
|---|---|---|---|---|
| `createRoleServer` | `POST /role-servers` | `roles.manage` | No | 201 the server, pending. `already_exists` for a role and name in use, `unprocessable` past the limits. |
| `listRoleServers` | `GET /role-servers` | `roles.read` | No | A page of servers, revoked ones included. |
| `getRoleServer` | `GET /role-servers/{server}` | `roles.read` | No | The server. |
| `revokeRoleServer` | `POST /role-servers/{server}/revoke` | `roles.manage` | Yes, 300 s | The server, revoked, and every replica of it with it. One that is revoked already is left as it is. |
| `issueRoleJoinCode` | `POST /role-servers/{server}/join-codes` | `roles.manage` | Yes, 300 s | 201 the code, in this answer only. `conflict` for a revoked server, `unprocessable` past the limits. |
| `voidRoleJoinCode` | `DELETE /role-join-codes/{code}` | `roles.manage` | No | 204. The code is refused from then on. |
| `listRoleReplicas` | `GET /role-servers/{server}/replicas` | `roles.read` | No | A page of replicas. |
| `getRoleReplica` | `GET /role-replicas/{replica}` | `roles.read` | No | The replica. |
| `confirmRoleReplica` | `POST /role-replicas/{replica}/confirm` | `roles.manage` | Yes, 300 s | The replica, active. Takes the fingerprint the person read. |
| `rejectRoleReplica` | `POST /role-replicas/{replica}/reject` | `roles.manage` | No | The replica, revoked and never active. `conflict` for one that is active. |
| `rejectPendingRoleReplicas` | `POST /role-servers/{server}/reject-pending` | `roles.manage` | No: it only takes access away | `{"rejected": n}`: every pending replica of the server is refused at once, with one entry that says how many. A leaked code does not oblige the owner to refuse its replicas one by one. |
| `revokeRoleReplica` | `POST /role-replicas/{replica}/revoke` | `roles.manage` | No | The replica, revoked. |
| `joinRole` | `POST /v1/role-servers/join` | None: the code is the credential | No | The replica, pending, and the fingerprint of its key. Every failure is the same `unauthenticated`: no code, a code that does not exist, a voided or expired one, a revoked server, a wrong proof or role, an Organization that is suspended or being deleted (enrollment grants access, and a suspension stops new grants; a confirmation by the Owner is refused with `organization_suspended` meanwhile). |

Issuing and voiding a code, like revoking and refusing, are for the owner's own kinds of caller in the in-process service as well as at the API: an operator or the system for a platform server, a member, service or agent of the Organization for its own. Under the installation the routes are `/v1/installation/role-servers/...`, `/v1/installation/role-replicas/...` and `/v1/installation/role-join-codes/{code}`.

## The replica's signed call

A replica calls its own two operations with `Authorization: Role <assertion>`. The assertion is a compact signed token (`EdDSA`) made with the key the replica enrolled; no secret that anyone could capture and reuse exists. Its claims name the replica (issuer and subject), its server (in the claim that names the Organization for a Station), the version of its key, and bind the one request it is for: the method, the path with the query sorted and percent-encoded, a digest of the body, and the `Idempotency-Key` when there is one. It lives a minute, with two minutes allowed for a clock that is off. A request with any of those changed is refused, and so is an assertion a server has accepted once before, on that server. Every refusal is the same `unauthenticated`, whatever the cause.

What the replica may do is read from the database on every call, so a revocation holds from its commit on, on every server.

| Operation | Method and path | Needs | Answers |
|---|---|---|---|
| `getRoleSelf` | `GET /v1/role/self` | `roles.replica` | The replica's own state, its server's role and state, the version of its key, when the key ends and the last instant it may still rotate. It works while the replica is pending and while its key is past its end within fourteen days; a revoked replica is refused. |
| `rotateRoleKey` | `PUT /v1/role/key` | `roles.replica` | `{"key_version": n}`. The assertion, signed by the current key, names the new key, and the `Role-Key-Proof` header is the new key's signature over that assertion, so each key vouches for the other. `conflict` for a replica that is not active, and while the installation has not been told to record a replica's own acts (see below). |

A key lives 90 days. After its end the replica may still read itself and rotate for fourteen days; after that it is refused everywhere and joins again with a new code. A rotation makes the version one higher and starts the new key's 90 days. The key the replica left is kept, with the time of the rotation: a call signed with it is refused. A call issued no later than the rotation, with the two minutes of skew a clock may have (the replica's own calls in flight, a retry of the rotation, a captured rotation sent to another server), is refused without a record. A call issued after that is a use of a key the replica no longer holds: the first one after each rotation is recorded as `access.role_replica.old_key_used`, and every later one is counted, at most once a minute, with the time of the last, which the operator's tools read, so repeated use stays visible and a thief cannot flood the trail. The assertion of a replica says so in its `typ` claim, and a Station's has none: each kind is refused on the routes of the other, whichever word it is sent under, and a rotation's proof signs a message of its own kind (`launchway-role-rotate`), so a proof made for a Station's rotation proves nothing for a replica's.

An assertion lives a minute. A server accepts it from the skew before it was issued to the skew after it ended, about five minutes in all, and remembers its id that long to accept it once; Stations use the same limits, and the two are kept equal. The memory is apart for each kind of credential, and bounded for each Station or replica: one that fills its share is refused alone, and a full memory refuses and forgets nothing it still accepts.

A replica's own acts are recorded in its name, and a build that does not know that kind of party answers a trail search that meets such an entry with an error. So an installation records none until its operator has said that every instance runs a build that reads them: start the servers with `-role-entries-enabled` once the rollout of the build that adds replicas has finished on every instance, and not before. Without the flag a replica's rotation is refused with `conflict`, the use of a key a replica left is counted but its first use is not entered in the trail, and everything else a replica does is a read that records nothing. The flag goes away when the installation records the build each live instance runs.

How far a replica is let in depends on its standing. A pending replica may read itself and nothing else. A replica whose key ended, within the fourteen days, may read itself and rotate. Every other route needs an active replica with a key within its life, so a route added for replicas is out of reach of the others until the contract and the server both list it as limited. A route names the permission of its kind, `roles.replica.<kind>`, and a replica of another kind of server does not pass it; `roles.replica` is for the routes every replica calls. A route of a replica that changes something names the database gate that makes a replay of it do nothing.

A replica that acts in an Organization's ledger is named there as an actor of the kind `role` that came in the way `role`. The rotation of a replica of a server an Organization runs is in its ledger; one of a server the platform runs is in the installation's trail, which names the system as the actor and the replica in the entry.

The time each replica was last seen is stored by a call that was authenticated and whose body is the one it signed, at most once a minute for each server of the cell and once a minute in all in the database; with N servers a replica's calls cost at most N small writes a minute. The memory that spaces them keeps the replicas used most recently and forgets the one used least. The tools that read it are a later slice.

## Confirming by fingerprint

A replica makes its own key pair and shows the fingerprint of the public key on the role server. The person who confirms reads that fingerprint and sends it in the body of `confirmRoleReplica`, as eight groups of four hexadecimal digits; the dashes and the case do not matter. A fingerprint that is not the replica's key is `unprocessable` and nothing changes, even for a replica that is active already. Only a member of the owning Organization confirms a replica of its server, and only an operator confirms a replica of a platform server.

## Join codes

The code starts with `lwe_` and is shown once, in the answer that issues it: the server keeps a sealed check of its secret and nothing else, and the retry record of an `Idempotency-Key` does not hold it, so a retry is answered with the id and a note, without the code. A code names one server and its role, lives an hour unless the request says otherwise (a minute to a week), and lets at most the given number of replicas join (1 to 256, the most a server holds). `joinRole` takes the code, the replica's public key, a signature over the code made with the matching private key, the role and the versions the replica speaks. Each address has a few tries, then one every ten seconds. The answers are the same for every failure; the time is not promised to be. A code id that exists costs more work than one that does not, which tells only that the id exists. An Organization that is suspended is refused before the secret is compared, so it answers faster than an active one with a wrong secret: someone who holds a code id and its server id, but not the secret, can learn from the time whether the Organization is suspended. What protects a code is its secret of 32 random bytes, which no timing reveals.

## Limits

| What | Limit |
|---|---|
| Servers not revoked, for one owner | 256 |
| Rows of servers held, for one owner, revoked ones included | 1024 |
| Replicas not revoked, for one server | 256 |
| Codes that can still join, for one server | 64 |
| Rows of codes held, for one server | 1024 |
| Uses of one code | 256 |
| A replica that waits to be confirmed | 24 hours, then it is refused a confirmation, takes no place and the sweep removes it |
| Life of one code | 1 minute to 7 days |
| A page | 100 |

A revoked replica is removed 30 days after it was revoked, and an expired code a day after it expired. Past a limit the operation answers `unprocessable`.

## Ledger and trail entries

`access.role_server.registered`, `access.role_server.revoked`, `access.role_code.issued`, `access.role_code.voided`, `access.role_replica.joined`, `access.role_replica.confirmed`, `access.role_replica.rejected`, `access.role_replicas.pending_rejected`, `access.role_replica.revoked`, `access.role_replica.key_rotated` and `access.role_replica.old_key_used`. No entry holds a code or a key.

## Not built yet

A replica can read itself and rotate its key, and nothing else: the move of a server to ready by the self-check of its first replica, the placement of a server for an Organization and the versions a replica supports (`getRoleSelf` does not yet list the supported pairs, and the assertion does not yet carry the versions in use) are later slices of the build order. A shared record of the assertions a server accepted is not kept: the one operation that changes the replica is refused for a key version that is no longer the replica's, so a repeat on another server has no effect. An operation that a repeat would move will need a gate of its own, which the contract makes it name. The installation's trail names the system as the actor of a rotation of a platform replica, with the replica in the entry; it would need an actor kind of its own to name the replica there. Bearer tokens on the enrollment routes wait for the token slices.
