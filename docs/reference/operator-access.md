---
title: "Operator access reference"
level: reference
status: in-development
branch: access1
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
| `__Host-lw_ceremony` | cookie | Binds a setup or sign-in ceremony to the browser; 64 characters; lives 5 minutes | `CeremonyCookie` |
| `__Host-lw_operator` | cookie | The session; 64 characters; lives at most 12 hours | `SessionCookie` |
| `Origin` | header | Must equal `-public-origin` on a request that changes something | `Service.sameOrigin` |
| `Sec-Fetch-Site` | header | When sent, must be `same-origin` on a request that changes something | `Service.sameOrigin` |
| `X-Launchway-CSRF` | header | Must be `1` on a request that changes something with the session cookie, which is the only credential today | `CSRFHeader` |

## Host commands

| Command | Flags | Prints | Refused when | Source |
|---|---|---|---|---|
| `server recovery-code` | `-operator id`, `-reason text`, `-database-url-file`, `-keyring-file`, `-key-ref`, `-public-origin`, `-cell` | One code | The operator does not exist; the reason is empty or over 200 characters | `cmd/server/host.go` |
| `server setup-code` | `-database-url-file`, `-keyring-file`, `-key-ref`, `-public-origin`, `-cell` | One code | An operator exists | `cmd/server/host.go` |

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
