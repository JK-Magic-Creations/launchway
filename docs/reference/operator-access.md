---
title: "Operator access reference"
level: reference
status: exists
question: "Which operations, cookies, headers, host commands and constants make up operator access?"
---

# Operator access reference

**Question.** Which operations, cookies, headers, host commands and constants make up operator access?

The tables list the operations of `kernel/access/contract.yaml`, the cookies and headers `kernel/access` reads and sets, the host commands of `cmd/server/host.go` and the constants of `kernel/access`.

**Up:** [Operator access](../architecture/access/index.md)

## Operations

| Operation | Method and path | Authentication | Step-up | Source |
|---|---|---|---|---|
| `finishOperatorPasskey` | `POST /v1/access/passkeys/finish` | session | 300 s | `kernel/access/contract.yaml` |
| `finishOperatorSetup` | `POST /v1/access/setup/finish` | none (ceremony `setup_finish`) | none | `kernel/access/contract.yaml` |
| `finishOperatorSignIn` | `POST /v1/access/sign-in/finish` | none (ceremony `sign_in_finish`) | none | `kernel/access/contract.yaml` |
| `finishOperatorStepUp` | `POST /v1/access/step-up/finish` | session | none | `kernel/access/contract.yaml` |
| `getInstallation` | `GET /v1/access/installation` | session | none | `kernel/access/contract.yaml` |
| `getOperatorMe` | `GET /v1/access/me` | session | none | `kernel/access/contract.yaml` |
| `listOperatorPasskeys` | `GET /v1/access/passkeys` | session | none | `kernel/access/contract.yaml` |
| `listOperatorSessions` | `GET /v1/access/sessions` | session | none | `kernel/access/contract.yaml` |
| `removeOperatorPasskey` | `DELETE /v1/access/passkeys/{passkey}` | session | 300 s | `kernel/access/contract.yaml` |
| `revokeOperatorSession` | `DELETE /v1/access/sessions/{session}` | session | none | `kernel/access/contract.yaml` |
| `signOutOperator` | `POST /v1/access/sign-out` | session | none | `kernel/access/contract.yaml` |
| `startOperatorPasskey` | `POST /v1/access/passkeys/start` | session | 300 s | `kernel/access/contract.yaml` |
| `startOperatorSetup` | `POST /v1/access/setup/start` | none (ceremony `setup_start`) | none | `kernel/access/contract.yaml` |
| `startOperatorSignIn` | `POST /v1/access/sign-in/start` | none (ceremony `sign_in_start`) | none | `kernel/access/contract.yaml` |
| `startOperatorStepUp` | `POST /v1/access/step-up/start` | session | none | `kernel/access/contract.yaml` |

## Cookies and headers

| Name | Kind | Meaning | Source |
|---|---|---|---|
| `__Host-lw_ceremony` | cookie | Holds a setup or sign-in ceremony, sealed, and binds it to the browser; lives 5 minutes | `CeremonyCookie` |
| `__Host-lw_operator` | cookie | The session; 64 characters; lives at most 12 hours | `SessionCookie` |
| `Origin` | header | Must equal `-public-origin` on a request that changes something | `Service.sameOrigin` |
| `Sec-Fetch-Site` | header | When sent, must be `same-origin` on a request that changes something | `Service.sameOrigin` |
| `X-Launchway-CSRF` | header | Must be `1` on a request that changes something with the session cookie, which is the only credential today | `CSRFHeader` |

## Host commands

| Command | Flags | Prints | Refused when | Source |
|---|---|---|---|---|
| `server recovery-code` | `-operator id`, `-reason text`, `-database-url-file`, `-keyring-file`, `-key-ref`, `-public-origin`, `-cell` | One code | The operator does not exist; the reason is empty or over 200 characters | `cmd/server/host.go` |
| `server owner-token` | `-owner-database-url-file`, `-owner-login`, `-organization slug`, `-reason text`, `-life 24h` (24h to 168h; a break-glass token 24h), `-break-glass`, `-keyring-file`, `-key-ref`, `-public-origin`, `-cell` | One token, `lwp_`, of the Owner's grant, named `bootstrap` | The login is not the owner login or owns no schema of the kernel; the Organization is unknown, suspended or deleting; it has no Owner or more than one; its Owner has a live token of the Owner's grant or a passkey and `-break-glass` was not given; the reason is empty or over 200 characters; the life is out of its bounds | `cmd/server/owner_token.go` |
| `server create-organization` | `-owner-database-url-file`, `-owner-login`, `-slug`, `-name`, `-reason text`, `-no-token`, `-life 24h`, `-keyring-file`, `-key-ref`, `-public-origin`, `-cell` | One token, unless `-no-token` | The login is not the owner login; the slug is taken, reserved or not a slug; the name or the reason is empty; the reason is over 200 characters | `cmd/server/create_organization.go` |
| `server setup-code` | `-database-url-file`, `-keyring-file`, `-key-ref`, `-public-origin`, `-cell` | One code | An operator exists | `cmd/server/host.go` |

The owner token is the way in for automation on an installation whose Owner cannot sign in. It is run as the owner login of the database, the login only `migrate` holds, from a file of its address with the same handling as `migrate`'s, so no one who holds only the server's own files (its address file and the keyring, in a pod or through a flaw of the server) can make a token that says the host made it: the command opens the database only as the login that owns the kernel's schema and refuses any other, and the database itself accepts a token marked as the host's from the owner login alone (a trigger on `kernel.tokens`), and lets any other login only revoke one. The Owner's token is refused while the Owner has a live token of the Owner's grant or a passkey; the host's word `-break-glass`, with the written reason every call needs, makes one anyway, for an Owner who lost every way in. A break-glass token lives 24 hours. The installation's trail records every issue in `access.host_token.issued`, with the Organization, the member, the token's id, when it ends, the reason and the purpose (`owner_bootstrap`, or `owner_break_glass` when the Owner had a way in). Its text goes to standard output and nowhere else; the database keeps only its sealed verifier, and the Organization's ledger records the token as any token is, as the system's work. Never run it in a pipeline step: its output is a credential. The Owner revokes it as they revoke any token, and it ends by itself when its life does.

The headless first run, with no browser and no operator, is these steps on a fresh installation, each of them built:

1. `server migrate` makes the schema, as the owner login.
2. `server create-organization -slug acme -name Acme -reason "first run"` is run as the owner login, from a file of its address. It does what an operator's creation does (the Organization's row, recorded in the installation's trail; the notice of its creation for its own ledger; its keys; its name) and makes the Organization's first Owner as a person and a member with no sign-in method: no passkey, no invitation and no session, and the origin `host`. The database takes such a member from the owner login alone, and lets no other login change it or link a person to it (triggers on `kernel.members` and `kernel.memberships`), as it takes a token the host made. The command is run again with the same slug if it stopped after the Organization and before its Owner (within a day of the first run): it goes on from there, and once the Owner exists a run is refused. The installation's trail records the request and its reason (`access.host_owner.asked`), before anything is made, and the Organization's ledger records the member as the system's work.
3. In the same command it makes the Owner's token (the one `owner-token` makes, with the purpose `owner_bootstrap`, named `bootstrap`, living 24 hours unless `-life` says up to 7 days) and prints it once to standard output. `-no-token` leaves it out, and `server owner-token -organization acme -reason text` makes it afterwards, with no word needed because the Owner has neither a token nor a passkey.
4. The token is a bearer credential: with it the Owner makes repositories, reads the members and does what the Owner's role allows. While it lives, `owner-token` is refused without `-break-glass`.

The Owner the host made can sign in with a passkey only when an invitation or a set-up link reaches them, and neither exists for a member who has no sign-in method: the invitation of a first Owner is refused once the Organization has a member, and the member routes for a passkey need a session. A way for the Owner, or for a token's holder with the right, to give such a member a one-time set-up link for a passkey is planned and is not built; until it is, the Owner of a headless Organization acts by token. The command takes no name or address for the Owner, because the installation keeps none of a person.

What the database keeps, and what it does not: what is marked as the host's (a token or a member whose origin says the host made it) needs the owner login, which is held by the host and by no running server. That is host provenance, and it is the whole of the guarantee. The server's own login still makes the tokens of Owners who are signed in, and a compromised one can do inside the walls whatever the walls allow, such as acting as any member of any Organization it can bind; the installation treats a compromised server login as having that power, and the owner login's guarantee is that it cannot also write that the host did it, or start an Organization from nothing.

An Organization an operator made in a browser has an Owner who accepted an invitation and so has a passkey: `owner-token` for it is a break-glass call.

## Constants

| Name | Value | Source |
|---|---|---|
| `CeremonyLife` | 5 minutes | `kernel/access/service.go` |
| `CodeLife` | 10 minutes | `kernel/access/service.go` |
| `CodeAddressEvery` | 10 seconds | `kernel/access/service.go` |
| `codeAddresses` | 4096 | `kernel/access/codetries.go` |
| `CodeTriesBurst` | 100 | `kernel/access/service.go` |
| `CodeTriesFree` | 5 | `kernel/access/service.go` |
| `CodeTryEvery` | 10 milliseconds | `kernel/access/service.go` |
| `fallbackPlaces` | 16 | `kernel/access/feed.go` |
| `feedPage` | 1000 rows | `kernel/access/feed.go` |
| `feedPages` | 10 | `kernel/access/feed.go` |
| `maxAge` | 30 seconds | `kernel/access/feed.go` |
| `pollEvery` | 1 second | `kernel/access/feed.go` |
| `refusalsEach` | 20 a minute | `kernel/access/trail.go` |
| `SessionIdle` | 1 hour | `kernel/access/service.go` |
| `SessionLife` | 12 hours | `kernel/access/service.go` |
| `staleAfter` | 5 seconds | `kernel/access/feed.go` |
| `trustedFor` | 2 seconds | `kernel/access/feed.go` |

## Entry kinds

| Kind | Source |
|---|---|
| `access.directory_key.rewrapped` | `KindKeysRewrapped` | `server rewrap-keys` ran: the root key it moved to, and how many keys of the installation and of Organizations it moved (one entry for each run) |
| `access.directory_key.rewrap_started` | `KindRewrapStarted` | `server rewrap-keys` began, with the root key it moves to; a run that was killed leaves this one only |
| `access.directory_key.made` | `KindKeyMade` |
| `access.host_code.accepted` | `KindCodeAccepted` |
| `access.host_code.issued` | `KindCodeIssued` |
| `access.host_code.refused` | `KindCodeRefused` |
| `access.host_code.used` | `KindCodeUsed` |
| `access.operator.created` | `KindOperatorCreated` |
| `access.passkey.added` | `KindPasskeyAdded` |
| `access.passkey.removed` | `KindPasskeyRemoved` |
| `access.session.ended` | `KindSessionEnded` |
| `access.session.revoked` | `KindSessionRevoked` |
| `access.session.started` | `KindSessionStarted` |
| `access.session.stepped_up` | `KindSteppedUp` |
| `access.sign_in.refusals_counted` | `KindRefusalsCounted` |
| `access.sign_in.refused` | `KindSignInRefused` |
| `access.sign_in.succeeded` | `KindSignedIn` |
