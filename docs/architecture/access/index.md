---
title: "Operator access"
level: architecture
status: exists
question: "How does an operator of the installation prove who they are, and how is that proof held, renewed and taken back?"
---

# Operator access

**Question.** How does an operator of the installation prove who they are, and how is that proof held, renewed and taken back?

**Up:** [Operator access](../../concepts/operator-access.md)  
**Down:** [Operator access reference](../../reference/operator-access.md) · [First run of an installation](../../development/first-run.md) · [People and Organization operations](people.md) · [Stations: identity and claims](stations.md) · [API tokens](tokens.md) · [Signing in through an identity provider](identity-providers.md)

## Problem and scope

In scope: the identity part `kernel/access` for the installation's **operators**. It holds the host's one-time codes, passkey registration and sign-in (WebAuthn, verified by `kernel/access/webauthn`), sessions held in a cookie, step-up, the feed that ends sessions on every server, and the `Authenticator` and `Authorizer` the [API framework](../api/index.md) calls. Its tables are global and reached only through the directory's door, `kernel/tenancy/directory`.

Out of scope: people, Stations and agents inside an Organization, and their permissions. People are on [People and Organization operations](people.md), Stations on [Stations: identity and claims](stations.md); there the `Authorizer` allows an operator's session only on routes outside every Organization (IAM-24).

The callers are the API server, for every request, and the host's commands `setup-code` and `recovery-code` of `cmd/server`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| IAM-1 | A request is an operator's only through a valid session cookie; the one marker of an operator is `Principal.Kind == entry.ActorOperator`, set only by `Service.Authenticate` | Code (`Authenticate`); type (`Principal.Operator`) | `TestTheFirstOperatorSignsUpWithAHostCodeAndSignsIn`, `TestTheCookieIsReadOnceAndStrictly` |
| IAM-2 | With no operator the API lets nobody in: every route that needs authentication answers 401 | Code (no session exists to find) | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` |
| IAM-3 | A host code is used once, voided by a new code, refused after `CodeLife` (10 minutes), compared in constant time, read in one spelling of its own ASCII alphabet only, and kept only as a sealed verifier. Wrong tries never void it. Each address (as the API counts it: the connection's peer, or the client a trusted proxy names; an IPv6 address as its /64) has `CodeTriesFree` (5) tries, then one each `CodeAddressEvery` (10 seconds), on each server; all addresses together are held to `CodeTriesBurst` (100) compared tries, then one each `CodeTryEvery` (10 milliseconds) since the code was issued. A try beyond either is refused without being compared and is counted with the refused steps, not written to the trail by itself; an address that floods the code does not keep the operator out at another | Code (`addressTries`, `checkCode`, `triesAllowed`, `UseCode`, `parseCode`); database (unique `live` column, `FOR UPDATE` on the code) | `TestAHostCodeIsUsedOnceReplacedByANewCodeEndedByTimeAndSlowedByWrongTries`, `TestAnAddressThatFloodsAHostCodeSlowsOnlyItself`, `TestAllAddressesTogetherAreHeldToACapThatNeverVoidsAHostCode`, `TestAFullMemoryOfCodeTriesForgetsTheOldestAndRefusesNobodyNew`, `TestAHostCodeHasOneSpelling`, `TestAHostCodeIsReadInItsOwnAlphabetOnly`, `TestARecoveryCodeRegistersOnePasskeyHoweverManySetupsItStarts` |
| IAM-4 | A first-operator code is refused once an operator exists; only `recovery-code` (with an operator id and a reason, kept in the trail) issues a code then, and its use removes every passkey the operator had, each removal recorded, and then ends every session of that operator, including one a sign-in in flight with a removed passkey started | Code (`mayIssue`, `checkCode`, `finishSetup`, `recoverOperator`); database (unique index of the first operator) | `TestAHostCodeIsUsedOnceReplacedByANewCodeEndedByTimeAndSlowedByWrongTries`, `TestARecoveryCodeRegistersAPasskeyAndEndsTheOperatorsSessions`, `TestARecoveryEndsASignInInFlightWithTheLostPasskey` |
| IAM-5 | A ceremony is bound to the browser that started it or to the session that started it, is of one kind, lasts `CeremonyLife` (5 minutes) and brings about its effect once. One started before anybody is signed in costs no row: the cookie holds it, sealed for one purpose, one id and this origin, and the finish that verifies writes the row, already used, in the transaction of its effect; a finish that is refused writes none. One bound to a session is used whatever the outcome | Code (`carry`, `uncarry`, `openCeremony`, `spendFunc`, `takeCeremony`, `boundTo`); database (the row's key; `used_at IS NULL` in `GetCeremony` and `UseCeremony`) | `TestACeremonyIsBoundToItsBrowserUsedOnceOfOneKindAndShortLived` |
| IAM-6 | A passkey is accepted only with user verification, for the configured origin exactly and its RP ID, with attestation `none`, a pinned algorithm (ES256, EdDSA, RS256; an Ed25519 key only in its canonical encoding and not of small order) and a credential id registered once, a second registration of it answering `conflict` even when two run at once; a sign-in whose counter does not grow, or whose user handle is not the operator's, is refused | Code (`webauthn.VerifyRegistration`, `VerifyAssertion`, `okpKey`, `assert`, `addPasskey`); database (unique `credential`) | `TestASignInNeedsUserVerificationTheOriginAndAGrowingCounter`, `TestASignInNeedsTheOperatorsUserHandle`, `TestACredentialRegisteredTwiceAtOnceIsAConflict`, `TestAnEd25519KeyIsCanonicalAndNotOfSmallOrder`, `TestAShortCredentialIDIsRefused`, `TestTheSpecificationsRegistrationsStopWhereTheyShould`, `TestTheSpecificationsAuthenticationsStopWhereTheyShould` |
| IAM-7 | The CBOR and authenticator data readers accept only canonical CTAP2 encoding with nothing after it; the client data is read by the exact names of its members, refusing text that is not UTF-8, a member named twice in any case, a member that differs only in case from a checked one, and a `topOrigin` or non-false `crossOrigin` even when null | Code (`decodeAll`, `ParseAuthData`, `members`) | `TestTheClientDataIsReadByTheExactNamesOfItsMembers`, `TestOnlyCanonicalCBORIsRead`, `FuzzCBOR`, `FuzzAuthData`, `TestTheReadersHoldOnMutatedInputs` |
| IAM-8 | A sign-in tells nothing of whether an operator or a passkey exists: the start asks no name, and an unknown passkey is verified against a key nobody holds and refused as a bad signature is. A session id nobody has costs the same work with the directory's key as one that exists, and gets the same answer when the key service cannot be reached | Code (`StartSignIn`, `assert`, `session`) | `TestASignInIsNoOracle`, `TestSignInFailsClosedWhenTheKeyServiceIsUnavailable` |
| IAM-9 | A session ends after `SessionIdle` (1 hour) without a request and `SessionLife` (12 hours) after it started; signing in and stepping up end the session the browser held and start one with a new id | Code (`Authenticate`, `startSession`, `FinishStepUp`) | `TestASessionEndsWhenIdleForAnHourAndAfterTwelveHours`, `TestSigningInEndsTheSessionTheBrowserHeld`, `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession` |
| IAM-10 | The cookies are `__Host-` cookies with `Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/` and no `Domain`; only the identity part's fragment may declare a cookie | Code (`Call.SetCookie`); contract lint; merge (`identityOnly`) | `TestTheSessionCookieIsHostOnlySecureHTTPOnlyAndStrict`, `TestACeremonyReadsAndSetsOnlyItsDeclaredCookiesWithTheServersAttributes`, `TestOnlyTheIdentityFragmentMayDeclareACeremonyOrACookie` |
| IAM-11 | A request that changes something with the session cookie carries the installation's `Origin`, the header `X-Launchway-CSRF: 1`, and no `Sec-Fetch-Site` other than `same-origin`. The contract declares the header on every operation that needs authentication and changes something: required on the identity part's routes, and optional on the routes of an Organization, described as required with a session cookie, so that a credential other than the session need not send it once one exists. With the session cookie the server requires it on every one of these routes; a bearer token (`x-launchway-bearer`) needs neither it nor the `Origin` (IAM-44). The lint holds the routes of an Organization, and every route that accepts a bearer token, to optional; a route outside any Organization that accepts only the session cookie may still declare it either way | Code (`sameOrigin`); contract lint (rule `csrf`) | `TestAChangeWithTheCookieNeedsTheOriginAndTheCSRFHeader`, `TestARouteOfAnOrganizationDeclaresTheHeaderAgainstForgedRequestsAsOptional` |
| IAM-12 | An operation marked `x-launchway-step-up` runs only for a caller whose last passkey assertion is within the mark (300 seconds for the passkey operations); others get `step_up_required`. A step-up takes only a passkey of the session's own operator | Contract lint; code (`pipe.stepUp`, `assert`) | `TestAStepUpOperationRunsOnlyForARecentPasskey`, `TestAStepUpTakesOnlyThatOperatorsPasskey`, `TestTheLintRefusesEachWayACeremonyOrAStepUpLeavesItsShape`, `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession` |
| IAM-13 | Every end of a session writes a row of `kernel.access_feed`, with the id of its transaction, in the same transaction. Every server refuses the session for new requests within 2 seconds of that transaction's commit, however long the transaction lasted or its commit took to become visible; a session the memory holds is also read again from the database once it was read 30 seconds ago (`maxAge`) | Code (`endOne`, `endAll`, `Poll`, `cache.apply`, `cache.put`, `trustedFor`, `maxAge`); database (`txid`) | `TestARevokedSessionIsRefusedOnEveryServerWithinTwoSeconds`, `TestAnEndThatCommitsLateIsReadByEveryServer`, `TestASessionInMemoryIsReadAgainAfterThirtySeconds`, `TestASessionTheFeedEndedIsNotKeptByARead`, `TestASessionOfAnEndedOperatorIsKeptOnlyByAReadThatSawTheEnd`, `TestTheFirstReadOfTheFeedEmptiesTheMemory`, `TestAReadOfTheFeedThatOverflowsEmptiesTheMemory` |
| IAM-14 | A server whose last good read of the feed started 2 seconds ago or more reads every session from the database through at most 16 reads at once, and answers 503 with `Retry-After: 1` when none is free in time; after 5 seconds without a good read it empties its memory | Code (`cache.trustedLocked`, `fallback`, `cache.failed`) | `TestAServerThatCannotReadTheFeedReadsThroughACappedLimiterThenAnswers503` |
| IAM-15 | The `Authorizer` allows an operator only with a session, never with a token, and only outside every Organization, on a route that names a permission | Code (`Authorize`) | `TestTheAuthorizerHoldsAPersonToTheirOrganizationAndRole` |
| IAM-16 | Every sign-in, refused step, code issued, accepted, refused and used, passkey added and removed, session started, ended and revoked, and step-up is an entry of the installation's trail naming the operator (or the system), written in the transaction of the change | Code (`directory.Door.Write`); database (`kernel.refuse_unrecorded` on operators, passkeys and directory keys) | `TestTheFirstOperatorSignsUpWithAHostCodeAndSignsIn`, `TestTheDatabaseRefusesAnUnrecordedChangeToTheOperators` |
| IAM-17 | Refused ceremony steps are entries one by one up to 20 a minute on each server; the rest are one counted entry | Code (`refuse`, `flushRefusals`) | `TestRefusedSignInsAreRecordedWithinABound` |
| IAM-18 | No code, cookie, challenge, credential id, user handle or signature reaches the trail or the log, and every fact is one of a fixed list | Code; test | `TestNoSecretReachesTheTrailOrTheLog` |
| IAM-19 | When the key service cannot unwrap the directory's key, every sign-in and every read of a session from the database fails closed with 503 `unavailable` and `Retry-After: 1`. A session the memory holds is not read from the database, so it keeps answering, still refused at once when revoked, until it is read again (at most `maxAge`, 30 seconds) | Code (`answer`; the API maps an authenticator failure to `unavailable`) | `TestSignInFailsClosedWhenTheKeyServiceIsUnavailable` |
| IAM-20 | No environment variable, flag, header or default credential authenticates anyone | Code (`Authenticate` reads one cookie only); `cmd/server` has no such flag | `TestTheProgramRefusesAConfigurationThatLacksWhatItNeeds` |
| IAM-21 | Removals of one operator's passkeys run one after the other, so an operator is never left with none; the removal of the last is `conflict` | Code (`removePasskey` locks the operator's row) | `TestTwoRemovalsAtOnceLeaveAPasskey`, `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession` |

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
  S->>D: Write: checkCode
  S-->>B: options, Set-Cookie __Host-lw_ceremony
  B->>A: POST /v1/access/setup/finish {credential}
  A->>S: FinishSetup
  S->>D: Touch: takeCeremony (opens the cookie)
  S->>S: VerifyRegistration
  S->>D: Write: SpendCeremony (used once), UseCode, InsertOperator, InsertKey, InsertSession
  S-->>B: 204, Set-Cookie __Host-lw_operator
```

*Figure: the ceremony is marked used in the transaction of what it brings about, after the registration is verified, so a finish that is refused writes nothing and only one of several passes.*

1. `IssueSetupCode` provisions the directory's key if there is none, ends the live code (`VoidLiveCodes`) and inserts a new one whose verifier is `SHA-256("launchway access host code" ‖ secret)` sealed under the directory's key. The host prints `lwc_` and 128 random bits in base32 groups.
2. `StartSetup` spends a try of the request's address (`addressTries`, in memory; none left refuses it without comparing), reads the live code `FOR UPDATE`, refuses the try without comparing when the code's tries are spent (`triesAllowed`), else compares verifiers in constant time and counts a wrong try (`CountAttempt`), and seals a `setup` ceremony into the cookie, with a 32-byte challenge, a fresh operator id and a 32-byte user handle, all of them sealed into the cookie.
3. `FinishSetup` opens the ceremony, verifies the registration, marks the ceremony used (`SpendCeremony`), uses the code (`UseCode`), creates the operator, stores the passkey, and starts a session (`startSession`). With a recovery code it instead locks the operator, removes every passkey the operator had (`DeleteOperatorKeys`, one `access.passkey.removed` entry each), then ends every session of the operator, and stores the new passkey. A sign-in in flight holds its passkey's row, so the removal waits for it and the end of the sessions, a later statement, sees the session it started.
4. `StartSignIn` seals a `sign_in` ceremony with an empty `allowCredentials` into the cookie, writing nothing; `FinishSignIn` takes it, verifies the assertion (`assert`) and starts a session, ending the one the browser held.

While two versions of the server run side by side (a rolling upgrade from one that kept a row at the start), a ceremony the old one started ends on either, and one the new one started is refused by the old: the person starts again.
5. `Authenticate` reads the one `__Host-lw_operator` cookie, checks `Origin` and `X-Launchway-CSRF` for a change, finds the session in memory or in the database, compares verifiers, and checks the idle and absolute lifetimes. It stores the time of the request at most once a minute (`SeeSession`).
6. `Run` calls `Poll` every second (`wait.EveryOn`), in a loop that does nothing else: the notices, the use of tokens and the sweeps run in a second loop beside it, so their length never delays a read of the feed. One `REPEATABLE READ` transaction reads the lower bound of its snapshot (`pg_snapshot_xmin`) and every feed row whose `txid` is at or above the bound the previous poll read, in pages of 1000 ordered by `txid` and id, and drops the sessions they name. Every transaction that the previous poll's snapshot could not see has an id at or above that bound, so a row is read by the first poll that starts after its commit, whatever the clock or the length of the transaction. Rows already applied are skipped and forgotten once below the bound. More than 10 pages empties the memory. The first poll of a server only takes the bound and empties the memory.
7. A session read from the database carries the bound its read saw; it is not put in memory if a feed row ended it, or ended its operator, in a transaction the read could not see. It stays in memory at most `maxAge` (30 seconds) after it was read.
8. An open stream re-runs `Authenticate` at its first heartbeat after each `recheck-ms` of its operation ([Streams](../api/streams.md), STREAM-1), so a revoked session's stream ends with `identity_revoked` at that check. No operation of this part is a stream yet.

### What the WebAuthn verification implements

Registration, Web Authentication Level 3 §7.1 (`VerifyRegistration`, then `addPasskey`):

| Step | Implemented as |
|---|---|
| 1–4 | The browser's part; the options require a resident key, user verification `required`, attestation `none`, algorithms -8, -7, -257 |
| 5–6 | `clientData`: at most 4096 bytes, valid UTF-8 and JSON, an object read by the exact names of its members: no member twice in any case, none that differs only in case from a checked one |
| 7 | `type` is `webauthn.create` |
| 8 | `challenge` is strict base64url and equals the ceremony's, in constant time |
| 9 | `origin` equals the configured origin exactly; the configured origin is `https`, a lower-case DNS name whose last label starts with a letter (no IP address, no trailing dot), and no port or one of 1 to 65535 without leading zeros other than 443 (`NewRelyingParty`); `https://localhost` with a port serves local development |
| 10 | `crossOrigin` is absent or `false` and `topOrigin` is absent; `null` is neither |
| 11 | Not needed: attestation `none` signs nothing over the hash |
| 12 | `attestationObject`: canonical CBOR map of exactly `fmt`, `attStmt`, `authData`, nothing after it |
| 13 | `rpIdHash` equals SHA-256 of the RP ID |
| 14 | UP set |
| 15 | UV set (always required) |
| 16–17 | BS without BE refused; BE and BS stored |
| 18 | Extensions: an ED map must be canonical CBOR; no extension is asked for or read |
| 19 | The COSE key is one of the three pinned algorithms with exactly its key set; an Ed25519 key in a non-canonical encoding or of small order is refused, and its signatures are verified by `crypto/ed25519`, which refuses a non-canonical `S` and compares `R` by its encoding |
| 20 | No client extension is asked for |
| 21–23 | `fmt` is `none` and `attStmt` is the empty map |
| 24–25 | Do not apply: no attestation is trusted; the AAGUID is stored unverified |
| 26 | Credential id at most 1023 bytes (`ParseAuthData`) and at least 16 (`addPasskey`; check `operator_passkeys_credential_check`) |
| 27 | Credential id not registered (`GetKeyByID`, unique constraint `operator_passkeys_credential_key`); both answer `conflict` |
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
| `kernel.host_codes` | secret | unique `live` (one live code); `attempts >= 0` |
| `kernel.ceremonies` | secret | `kind`; a registration holds a sealed handle |
| `kernel.sessions` | secret | `end_reason` set exactly when `ended_at` is |
| `kernel.access_feed` | operational | a row names a session or an operator; `txid` is the id of the transaction that wrote it, indexed with the row's id |
| `kernel.directory_keys` | secret | `key_wrapped` wrapped; trigger `directory_keys_recorded` |
| `kernel.peer_keys` | secret | `key_wrapped` wrapped; one active version; trigger `peer_keys_recorded` |

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| Wrong, used, replaced or expired code, or a try beyond the code's allowance | 401, one shape | `errRefused` → `unauthenticated` | `TestAHostCodeIsUsedOnceReplacedByANewCodeEndedByTimeAndSlowedByWrongTries` |
| Too many refused steps from one address | 429 | `rate_limited` | `TestACeremonyThatFailsIsCountedAsARefusedCredential` |
| Key service unreachable | 503, `Retry-After: 1` | `crypt.ErrKeyUnavailable` → `unavailable` | `TestSignInFailsClosedWhenTheKeyServiceIsUnavailable` |
| Feed not read for 2 seconds and no read place | 503, `Retry-After: 1` | `ErrBusy` → `unavailable` | `TestAServerThatCannotReadTheFeedReadsThroughACappedLimiterThenAnswers503` |
| Removing the last passkey, also when two removals race | 409 | `ErrLastPasskey` → `conflict` | `TestPasskeyChangesNeedARecentStepUpWhichRotatesTheSession`, `TestTwoRemovalsAtOnceLeaveAPasskey` |
| A credential registered already, also by a registration at the same time | 409 | `ErrCredentialRegistered` → `conflict` | `TestACredentialRegisteredTwiceAtOnceIsAConflict` |
| A change bypassing the trail | Refused by the database | trigger `kernel.refuse_unrecorded` | `TestTheDatabaseRefusesAnUnrecordedChangeToTheOperators` |
| A directory transaction over 5 seconds | Ended by the database | `data.ErrTransactionTimeout` | `TestEveryTransactionOfTheDoorIsHeldToItsLongestDuration` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Session idle | 1 hour | `SessionIdle` |
| Session absolute | 12 hours | `SessionLife` |
| Ceremony | 5 minutes | `CeremonyLife` |
| Host code life; tries of one address; tries compared in all | 10 minutes; 5, then 1 each 10 seconds, on each server; 100, then 1 each 10 milliseconds since issue (at most 60 100 in its life) | `CodeLife`; `CodeTriesFree`, `CodeAddressEvery`; `CodeTriesBurst`, `CodeTryEvery` |
| Addresses remembered for code tries | 4096 per server; when every place holds a slowed address, a new one is refused | `codeAddresses` |
| Step-up window | 300 seconds | `x-launchway-step-up` in `contract.yaml` |
| Feed read | every 1 second | `pollEvery` |
| Trust window, stale | 2 seconds, 5 seconds | `trustedFor`, `staleAfter` |
| Session in memory | read again after 30 seconds | `maxAge` |
| Feed rows a poll reads | 10 pages of 1000 | `feedPages`, `feedPage` |
| Reads of sessions at once, wait | 16, 100 milliseconds | `fallbackPlaces`, `Config.FallbackWait` |
| Refusals one by one | 20 a minute per server | `refusalsEach` |
| Client data, CBOR | 4096 bytes; 16 KiB, depth 6, 64 items | `maxClientData`; `maxBytes`, `maxDepth`, `maxItems` |
| Lists | 100 sessions, 100 passkeys | `ListSessions`, `ListKeys` |

## Trade-offs

- **Standard library WebAuthn.** Rejected: a WebAuthn library, which would enter only through dependency intake and brings attestation formats this part refuses. Cost: the part owns the parser, held by the specification's examples, canonical-only decoding and two fuzz targets.
- **Attestation `none` only.** Rejected: verifying attestation chains. An operator chooses their authenticator; the platform does not keep a list of trusted makers. Cost: the AAGUID is a claim, not a fact.
- **Sealed SHA-256 verifiers.** Rejected: storing a hash in the clear, or a slow password hash. The secrets are 128 or 256 random bits, so a fast hash suffices, and sealing makes a copy of the table useless without the key service. Cost: every check needs the directory's key, so a key outage stops sign-in (IAM-19).
- **Trust window of 2 seconds.** Rejected: trusting memory up to 5 seconds, which would let a revoked session in for up to 5 seconds. Cost: a server whose feed reads fail reads every session from the database after 2 seconds.
- **The feed read by transaction id.** Rejected: reading the rows written after the last read's time less a margin, with the writer's transaction held to a longest duration. A transaction's time is taken at its start, its longest duration is counted only from the statement that sets it, and the wait for a commit to become visible is not counted at all, so a late commit could fall behind the margin and its row never be read. The snapshot's lower bound needs no clock and no duration. Cost: a poll may read rows again, which it skips by id.
- **Wrong tries slow a host code, never void it.** Rejected: voiding a code after a few wrong tries, which lets anyone who reaches the server destroy the setup or recovery code. Tries are slowed address by address, so a flood from one address slows only that address; the cap on all addresses together only bounds guessing: 128 random bits make it hopeless, at most 60 100 compared tries in the code's 10 minutes against 2^128 codes being a chance below 2 in 10^34. Cost: a code stays usable while it is attacked, until it is used, replaced or expires; an attacker with thousands of addresses can still use up the cap on all of them together, and must then keep doing so for the code's whole life. The compared tries are in the trail; the others are counted.
- **CSRF by Origin and a header.** Rejected: a token in the page. `SameSite=Strict`, the exact `Origin` and a header a form cannot send are three independent checks.

## Verification

Integration tests against PostgreSQL: `kernel/access/access_test.go`, `feed_test.go`, `secrets_test.go`, `kernel/tenancy/directory/directory_test.go`, `cmd/server/first_run_test.go`. Unit tests: `kernel/access/webauthn` (examples, canonical CBOR, mutated inputs), `kernel/api/access_test.go` (step-up and cookies in the API), `kernel/api/contract/lint_access_test.go`. Fuzz targets: `FuzzCBOR`, `FuzzAuthData` (`make fuzz-webauthn`). Gates: `arch` (rules `directory-door`, `door-context`), `migrations` (global tables, the `directory` query kind and its table list).

Not tested: timing of the constant-time comparisons and of the work for a session id nobody has, and a real browser.

## Known limits

- The directory's key is made, wrapped and opened by the same envelope, provider and reference policy as an Organization's, but it has no rotation, rewrap or shredding path: `crypt.Service` rotates Organization keys only.
- A server that holds the directory's key in memory keeps working for up to `crypt.DefaultCacheTTL` (5 minutes) after the key service becomes unreachable; a server that does not hold it fails closed at once, except for the sessions its memory holds, each until it is read again (at most 30 seconds).
- The 2-second bound of a revoke runs from the commit of the transaction that ended the session, for requests whose read of the session began after that commit; a request whose read began before it may still be answered with the session it read. The bound assumes a server's clock runs while it waits: the monotonic clock does not advance while the host or virtual machine is suspended, so a server just resumed may answer from memory until its next read of the feed (at most a second). It also assumes the directory's reads reach the primary: they open read-only transactions on the write login, and a proxy that sends read-only transactions to a replica delays every read of the feed by the replica's lag, which the bound does not cover.
- An open stream of a revoked session ends at its next re-check, up to its `recheck-ms` later, not within 2 seconds.
- The trail records ceremony refusals per server: with N servers the bound is 20 × N a minute.
- Operators are never suspended or removed in this part; `operators.state` holds only `active`.
- The routes of an Organization refuse operators until members and roles exist.
- The constant-time comparisons are not measured; a session id nobody has reads the database while a session the memory holds is answered from memory.
