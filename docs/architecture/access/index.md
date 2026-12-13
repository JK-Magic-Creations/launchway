---
title: "Operator access"
level: architecture
status: in-development
branch: access1
question: "How does an operator of the installation prove who they are, and how is that proof held, renewed and taken back?"
---

# Operator access

**Question.** How does an operator of the installation prove who they are, and how is that proof held, renewed and taken back?

**Up:** [Operator access](../../concepts/operator-access.md)  
**Down:** [Operator access reference](../../reference/operator-access.md) · [First run of an installation](../../development/first-run.md)

## Problem and scope

In scope: the identity part `kernel/access` for the installation's **operators**. It holds the host's one-time codes, passkey registration and sign-in (WebAuthn, verified by `kernel/access/webauthn`), sessions held in a cookie, step-up, the feed that ends sessions on every server, and the `Authenticator` and `Authorizer` the [API framework](../api/index.md) calls. Its tables are global and reached only through the directory's door, `kernel/tenancy/directory`.

Out of scope: people, Stations and agents inside an Organization, and their permissions. The `Authorizer` of this part allows an operator's session on routes outside any Organization and refuses every route inside one (IAM-14).

The callers are the API server, for every request, and the host's commands `setup-code` and `recovery-code` of `cmd/server`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-1 | A request is an operator's only through a valid session cookie; the one marker of an operator is `Principal.Kind == entry.ActorOperator`, set only by `Service.Authenticate` | Code (`Authenticate`); type (`Principal.Operator`) | `TestTheFirstOperatorSignsUpWithAHostCodeAndSignsIn`, `TestTheCookieIsReadOnceAndStrictly` |
| IAM-2 | With no operator the API lets nobody in: every route that needs authentication answers 401 | Code (no session exists to find) | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` |
| IAM-3 | A host code is used once, voided by a new code, refused after `CodeLife` (10 minutes), voided by its fifth wrong try (`CodeAttempts`), compared in constant time, read in one spelling only, and kept only as a sealed verifier | Code (`checkCode`, `UseCode`); database (unique `live` column) | `TestAHostCodeIsUsedOnceAndVoidedByANewCodeByTimeAndByWrongTries`, `TestAHostCodeHasOneSpelling` |
| IAM-4 | A first-operator code is refused once an operator exists; only `recovery-code` (with an operator id and a reason, kept in the trail) issues a code then, and its use ends every session of that operator | Code (`mayIssue`, `checkCode`, `finishSetup`); database (unique index of the first operator) | `TestAHostCodeIsUsedOnceAndVoidedByANewCodeByTimeAndByWrongTries`, `TestARecoveryCodeRegistersAPasskeyAndEndsTheOperatorsSessions` |
| IAM-5 | A ceremony is bound to the browser that started it (a sealed verifier of its cookie) or to the session that started it, is of one kind, lasts `CeremonyLife` (5 minutes) and is used once whatever the outcome | Code (`takeCeremony`, `boundTo`); database (`used_at IS NULL` in `GetCeremony` and `UseCeremony`) | `TestACeremonyIsBoundToItsBrowserUsedOnceOfOneKindAndShortLived` |
| IAM-6 | A passkey is accepted only with user verification, for the configured origin and RP ID, with attestation `none`, a pinned algorithm (ES256, EdDSA, RS256) and a credential id registered once; a sign-in whose counter does not grow is refused | Code (`webauthn.VerifyRegistration`, `VerifyAssertion`, `addPasskey`); database (unique `credential`) | `TestASignInNeedsUserVerificationTheOriginAndAGrowingCounter`, `TestAShortCredentialIDIsRefused`, `TestTheSpecificationsRegistrationsStopWhereTheyShould`, `TestTheSpecificationsAuthenticationsStopWhereTheyShould` |
| IAM-7 | The CBOR and authenticator data readers accept only canonical CTAP2 encoding with nothing after it | Code (`decodeAll`, `ParseAuthData`) | `TestOnlyCanonicalCBORIsRead`, `FuzzCBOR`, `FuzzAuthData`, `TestTheReadersHoldOnMutatedInputs` |
| IAM-8 | A sign-in tells nothing of whether an operator or a passkey exists: the start asks no name, and an unknown passkey is verified against a key nobody holds and refused as a bad signature is | Code (`StartSignIn`, `assert`) | `TestASignInIsNoOracle` |
| IAM-9 | A session ends after `SessionIdle` (1 hour) without a request and `SessionLife` (12 hours) after it started; signing in and stepping up end the session the browser held and start one with a new id | Code (`Authenticate`, `startSession`, `FinishStepUp`) | `TestASessionEndsWhenIdleForAnHourAndAfterTwelveHours`, `TestSigningInEndsTheSessionTheBrowserHeld`, `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession` |
| IAM-10 | The cookies are `__Host-` cookies with `Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/` and no `Domain`; only the identity part's fragment may declare a cookie | Code (`Call.SetCookie`); contract lint; merge (`identityOnly`) | `TestTheSessionCookieIsHostOnlySecureHTTPOnlyAndStrict`, `TestACeremonyReadsAndSetsOnlyItsDeclaredCookiesWithTheServersAttributes`, `TestOnlyTheIdentityFragmentMayDeclareACeremonyOrACookie` |
| IAM-11 | A request that changes something with the session cookie carries the installation's `Origin`, the header `X-Launchway-CSRF: 1`, and no `Sec-Fetch-Site` other than `same-origin` | Code (`sameOrigin`) | `TestAChangeWithTheCookieNeedsTheOriginAndTheCSRFHeader` |
| IAM-12 | An operation marked `x-launchway-step-up` runs only for a caller whose last passkey assertion is within the mark (300 seconds for the passkey operations); others get `step_up_required` | Contract lint; code (`pipe.stepUp`) | `TestAStepUpOperationRunsOnlyForARecentPasskey`, `TestTheLintRefusesEachWayACeremonyOrAStepUpLeavesItsShape`, `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession` |
| IAM-13 | Every end of a session writes a row of `kernel.access_feed` in the same transaction; every server refuses the session within 2 seconds | Code (`endOne`, `endAll`, `cache.apply`, `trustedFor`) | `TestARevokedSessionIsRefusedOnEveryServerWithinTwoSeconds` |
| IAM-14 | A server whose last good read of the feed started 2 seconds ago or more reads every session from the database through at most 16 reads at once, and answers 503 with `Retry-After: 1` when none is free in time; after 5 seconds without a good read it empties its memory | Code (`cache.trustedLocked`, `fallback`, `cache.failed`) | `TestAServerThatCannotReadTheFeedReadsThroughACappedLimiterThenAnswers503` |
| IAM-15 | The `Authorizer` allows only an operator's session, and only outside an Organization | Code (`Authorize`) | `TestTheAuthorizerAllowsOnlyAnOperatorsSessionOutsideOrganizations` |
| IAM-16 | Every sign-in, refused step, code issued, accepted, refused and used, passkey added and removed, session started, ended and revoked, and step-up is an entry of the installation's trail naming the operator (or the system), written in the transaction of the change | Code (`directory.Door.Write`); database (`kernel.refuse_unrecorded` on operators, passkeys and directory keys) | `TestTheFirstOperatorSignsUpWithAHostCodeAndSignsIn`, `TestTheDatabaseRefusesAnUnrecordedChangeToTheOperators` |
| IAM-17 | Refused ceremony steps are entries one by one up to 20 a minute on each server; the rest are one counted entry | Code (`refuse`, `flushRefusals`) | `TestRefusedSignInsAreRecordedWithinABound` |
| IAM-18 | No code, cookie, challenge, credential id, user handle or signature reaches the trail or the log, and every fact is one of a fixed list | Code; test | `TestNoSecretReachesTheTrailOrTheLog` |
| IAM-19 | When the key service cannot unwrap the directory's key, every sign-in and every session check fails closed with 503 `unavailable` and `Retry-After: 1` | Code (`answer`; the API maps an authenticator failure to `unavailable`) | `TestSignInFailsClosedWhenTheKeyServiceIsUnavailable` |
| IAM-20 | No environment variable, flag, header or default credential authenticates anyone | Code (`Authenticate` reads one cookie only); `cmd/server` has no such flag | `TestTheProgramRefusesAConfigurationThatLacksWhatItNeeds` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| `Service` | `kernel/access/service.go` | Holds the door, the key service, the relying party and the memory of one server |
| Host codes | `kernel/access/codes.go`, `token.go` | Issue, check and use the one-time codes |
| Ceremonies | `kernel/access/ceremony.go` | Setup, sign-in, step-up and new-passkey ceremonies |
| Sessions | `kernel/access/sessions.go` | Start, end, list and revoke sessions; write the feed |
| Feed and memory | `kernel/access/feed.go` | Read the feed every second, the trust window, the capped reads |
| `Authenticate`, `Authorize` | `kernel/access/authenticator.go` | The API's hooks |
| Handlers | `kernel/access/module.go`, `contract.yaml` | The operations of the contract |
| `webauthn` | `kernel/access/webauthn` | Canonical CBOR, COSE keys, authenticator data, the two verification procedures |
| `directory.Door` | `kernel/tenancy/directory` | Global transactions of at most 5 seconds; `Write` records, `Touch` is bookkeeping |
| Host commands | `cmd/server/host.go` | `setup-code` and `recovery-code` |

```mermaid
%% alt: The API server calls the identity part to authenticate each request and to run its operations; the identity part reaches its tables only through the directory's door and seals its secrets with the key service under the directory's key.
flowchart LR
  API["api.Server"] -- "Authenticate, Authorize, handlers" --> S["access.Service"]
  HOST["setup-code, recovery-code"] -- "IssueSetupCode, IssueRecoveryCode" --> S
  S -- "VerifyRegistration, VerifyAssertion" --> W["webauthn"]
  S -- "Write, Touch, Read" --> D["directory.Door"]
  S -- "SealDirectory, OpenDirectory" --> C["crypt.Service"]
  D -- "global transaction, trail entry" --> DB[("kernel schema")]
  C -- "wrap, unwrap" --> K["key service"]
```

*Figure: the identity part is the only importer of the directory's door besides the server's wiring (rule `directory-door`), so no other part reads an operator's table.*

## Mechanism

```mermaid
%% alt: The browser starts a setup with the host's code, gets options and a ceremony cookie, the authenticator makes a passkey, the browser finishes with the registration, and the server stores the passkey and starts a session.
sequenceDiagram
  participant B as browser
  participant A as api.Server
  participant S as access.Service
  participant D as directory.Door
  B->>A: POST /v1/access/setup/start {code}
  A->>S: StartSetup
  S->>D: Write: checkCode, InsertCeremony
  S-->>B: options, Set-Cookie __Host-lw_ceremony
  B->>A: POST /v1/access/setup/finish {credential}
  A->>S: FinishSetup
  S->>D: Touch: takeCeremony (used once)
  S->>S: VerifyRegistration
  S->>D: Write: UseCode, InsertOperator, InsertKey, InsertSession
  S-->>B: 204, Set-Cookie __Host-lw_operator
```

*Figure: the ceremony is used in its own transaction before the registration is verified, so a second try with the same cookie finds nothing.*

1. `IssueSetupCode` provisions the directory's key if there is none, voids the live code (`VoidLiveCodes`) and inserts a new one whose verifier is `SHA-256("launchway access host code" ‖ secret)` sealed under the directory's key. The host prints `lwc_` and 128 random bits in base32 groups.
2. `StartSetup` reads the live code `FOR UPDATE`, compares verifiers in constant time, counts a wrong try (`CountAttempt`, `VoidCode` at the fifth), and starts a `setup` ceremony with a 32-byte challenge, a fresh operator id and a 32-byte user handle, both sealed in the ceremony row.
3. `FinishSetup` takes the ceremony (`GetCeremony`, `UseCeremony`), verifies the registration, uses the code (`UseCode`), creates the operator, stores the passkey, and starts a session (`startSession`).
4. `StartSignIn` starts a `sign_in` ceremony with an empty `allowCredentials`; `FinishSignIn` takes it, verifies the assertion (`assert`) and starts a session, ending the one the browser held.
5. `Authenticate` reads the one `__Host-lw_operator` cookie, checks `Origin` and `X-Launchway-CSRF` for a change, finds the session in memory or in the database, compares verifiers, and checks the idle and absolute lifetimes. It stores the time of the request at most once a minute (`SeeSession`).
6. `Run` calls `Poll` every second (`wait.EveryOn`): one read-only transaction reads `now()` and the feed rows written after the last read's time less 6 seconds, and drops the sessions they name.

### What the WebAuthn verification implements

Registration, Web Authentication Level 3 §7.1 (`VerifyRegistration`, then `addPasskey`):

| Step | Implemented as |
|---|---|
| 1–4 | The browser's part; the options require a resident key, user verification `required`, attestation `none`, algorithms -8, -7, -257 |
| 5–6 | `clientData`: at most 4096 bytes, valid JSON, no member twice |
| 7 | `type` is `webauthn.create` |
| 8 | `challenge` is strict base64url and equals the ceremony's, in constant time |
| 9 | `origin` equals the configured origin exactly |
| 10 | `crossOrigin` is absent or false and `topOrigin` is absent |
| 11 | Not needed: attestation `none` signs nothing over the hash |
| 12 | `attestationObject`: canonical CBOR map of exactly `fmt`, `attStmt`, `authData`, nothing after it |
| 13 | `rpIdHash` equals SHA-256 of the RP ID |
| 14 | UP set |
| 15 | UV set (always required) |
| 16–17 | BS without BE refused; BE and BS stored |
| 18 | Extensions: an ED map must be canonical CBOR; no extension is asked for or read |
| 19 | The COSE key is one of the three pinned algorithms with exactly its key set |
| 20 | No client extension is asked for |
| 21–23 | `fmt` is `none` and `attStmt` is the empty map |
| 24–25 | Do not apply: no attestation is trusted; the AAGUID is stored unverified |
| 26 | Credential id at most 1023 bytes (`ParseAuthData`) and at least 16 (`addPasskey`; check `operator_passkeys_credential_check`) |
| 27 | Credential id not registered (`GetKeyByID`, unique constraint `operator_passkeys_credential_key`) |
| 28 | `InsertKey` |

Assertion, §7.2 (`assert`, `VerifyAssertion`):

| Step | Implemented as |
|---|---|
| 1–4 | The browser's part; `userVerification: required` |
| 5 | The credential is found by its id; an unknown one is verified against a key nobody holds |
| 6 | The user handle equals the operator's (sealed in `operators.handle_sealed`), in constant time |
| 7 | The stored COSE key |
| 8–9 | `authenticatorData` is read strictly; it carries no attested credential data |
| 10–14 | Client data as in registration, with `type` `webauthn.get` |
| 15 | `rpIdHash` |
| 16–17 | UP and UV set |
| 18 | BE equals the stored value; BS without BE refused |
| 19 | No extension is read |
| 20–21 | The signature verifies over `authenticatorData ‖ SHA-256(clientDataJSON)` |
| 22 | The counter grows, unless the stored and the new counter are both 0; `UseKey` updates only if the counter is unchanged since it was read |
| 23 | The session starts |

The package uses the Go standard library only; no WebAuthn or CBOR library is imported. It is checked against the nine examples of §16 of the specification (`testdata/vectors.json`) and fuzzed (`make fuzz-webauthn`).

## Data model

```mermaid
%% alt: Operators own passkeys and sessions; a ceremony may name a host code, an operator and a session; the feed names sessions or operators; the directory keys seal the sealed columns. All tables are global, none is walled.
erDiagram
  operators ||--o{ operator_passkeys : "operator_id"
  operators ||--o{ sessions : "operator_id"
  operators ||--o{ host_codes : "operator_id (recovery)"
  host_codes ||--o{ ceremonies : "host_code_id"
  sessions ||--o{ ceremonies : "session_id (step-up, new passkey)"
  sessions ||--o{ access_feed : "session_id"
  directory_keys ||--o{ sessions : "seals verifier_sealed"
```

*Figure: every table of the part is global (in `migrations.global_tables`), so the wall does not hide them, and the directory's door is the only code path to them.*

| Table | Class | Constraint that carries an invariant |
|---|---|---|
| `kernel.operators` | personal | unique index `operators_origin_first_key` (one first operator); trigger `operators_recorded` |
| `kernel.operator_passkeys` | operational | unique `credential`; `algorithm IN (-7, -8, -257)`; trigger `operator_passkeys_recorded` |
| `kernel.host_codes` | secret | unique `live` (one live code) |
| `kernel.ceremonies` | secret | `kind`; a registration holds a sealed handle |
| `kernel.sessions` | secret | `end_reason` set exactly when `ended_at` is |
| `kernel.access_feed` | operational | a row names a session or an operator |
| `kernel.directory_keys` | secret | `key_wrapped` wrapped; trigger `directory_keys_recorded` |

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| Wrong, used, voided or expired code | 401, one shape | `errRefused` → `unauthenticated` | `TestAHostCodeIsUsedOnceAndVoidedByANewCodeByTimeAndByWrongTries` |
| Too many refused steps from one address | 429 | `rate_limited` | `TestACeremonyThatFailsIsCountedAsARefusedCredential` |
| Key service unreachable | 503, `Retry-After: 1` | `crypt.ErrKeyUnavailable` → `unavailable` | `TestSignInFailsClosedWhenTheKeyServiceIsUnavailable` |
| Feed not read for 2 seconds and no read place | 503, `Retry-After: 1` | `ErrBusy` → `unavailable` | `TestAServerThatCannotReadTheFeedReadsThroughACappedLimiterThenAnswers503` |
| Removing the last passkey | 409 | `ErrLastPasskey` → `conflict` | `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession` |
| A change bypassing the trail | Refused by the database | trigger `kernel.refuse_unrecorded` | `TestTheDatabaseRefusesAnUnrecordedChangeToTheOperators` |
| A directory transaction over 5 seconds | Ended by the database | `data.ErrTransactionTimeout` | `TestEveryTransactionOfTheDoorIsHeldToItsLongestDuration` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Session idle | 1 hour | `SessionIdle` |
| Session absolute | 12 hours | `SessionLife` |
| Ceremony | 5 minutes | `CeremonyLife` |
| Host code life, wrong tries | 10 minutes, 5 | `CodeLife`, `CodeAttempts` |
| Step-up window | 300 seconds | `x-launchway-step-up` in `contract.yaml` |
| Feed read | every 1 second | `pollEvery` |
| Trust window, stale | 2 seconds, 5 seconds | `trustedFor`, `staleAfter` |
| Reads of sessions at once, wait | 16, 100 milliseconds | `fallbackPlaces`, `Config.FallbackWait` |
| Refusals one by one | 20 a minute per server | `refusalsEach` |
| Client data, CBOR | 4096 bytes; 16 KiB, depth 6, 64 items | `maxClientData`; `maxBytes`, `maxDepth`, `maxItems` |
| Lists | 100 sessions, 100 passkeys | `ListSessions`, `ListKeys` |

## Trade-offs

- **Standard library WebAuthn.** Rejected: a WebAuthn library, which would enter only through dependency intake and brings attestation formats this part refuses. Cost: the part owns the parser, held by the specification's examples, canonical-only decoding and two fuzz targets.
- **Attestation `none` only.** Rejected: verifying attestation chains. An operator chooses their authenticator; the platform does not keep a list of trusted makers. Cost: the AAGUID is a claim, not a fact.
- **Sealed SHA-256 verifiers.** Rejected: storing a hash in the clear, or a slow password hash. The secrets are 128 or 256 random bits, so a fast hash suffices, and sealing makes a copy of the table useless without the key service. Cost: every check needs the directory's key, so a key outage stops sign-in (IAM-19).
- **Trust window of 2 seconds.** Rejected: trusting memory up to 5 seconds, which would let a revoked session in for up to 5 seconds. Cost: a server whose feed reads fail reads every session from the database after 2 seconds.
- **CSRF by Origin and a header.** Rejected: a token in the page. `SameSite=Strict`, the exact `Origin` and a header a form cannot send are three independent checks.

## Verification

Integration tests against PostgreSQL: `kernel/access/access_test.go`, `feed_test.go`, `secrets_test.go`, `kernel/tenancy/directory/directory_test.go`, `cmd/server/first_run_test.go`. Unit tests: `kernel/access/webauthn` (examples, canonical CBOR, mutated inputs), `kernel/api/access_test.go` (step-up and cookies in the API), `kernel/api/contract/lint_access_test.go`. Fuzz targets: `FuzzCBOR`, `FuzzAuthData` (`make fuzz-webauthn`). Gates: `arch` (rules `directory-door`, `door-context`), `migrations` (global tables, the `directory` query kind and its table list).

Not tested: timing of the constant-time comparisons, and a real browser.

## Known limits

- The directory's key is made, wrapped and opened by the same envelope, provider and reference policy as an Organization's, but it has no rotation, rewrap or shredding path: `crypt.Service` rotates Organization keys only.
- A server that holds the directory's key in memory keeps working for up to `crypt.DefaultCacheTTL` (5 minutes) after the key service becomes unreachable; a server that does not hold it fails closed at once.
- The trail records ceremony refusals per server: with N servers the bound is 20 × N a minute.
- Operators are never suspended or removed in this part; `operators.state` holds only `active`.
- The routes of an Organization refuse operators until members and roles exist.
- The constant-time comparisons are not measured; a request for an unknown session reads the database while a known one may be answered from memory.
