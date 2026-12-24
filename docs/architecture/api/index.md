---
title: "API framework"
level: architecture
status: exists
question: "How does a request become a committed effect?"
---

# API framework

**Question.** How does a request become a committed effect?

**Up:** [API framework](../../concepts/api.md)  
**Down:** [Streams](streams.md) · [Request pipeline](../../internals/api/pipeline.md)

## Problem and scope

The framework turns an HTTP request into one of three outcomes: a refusal that names a code of a closed catalog, a committed effect with its answer, or a stored answer replayed. It covers the operations of the contract, the request pipeline, the error model, paging, idempotency, optimistic concurrency, rate limiting, timeouts and the trusted-proxy rule. [Streams](streams.md) have their own page.

**In scope.** `kernel/api`, `kernel/api/contract`, `kernel/api/internal/door`, the core contract `kernel/api/core.yaml`, the committed contract files in `api/`, the server command `cmd/server` and the example module `modules/ping`.

**Out of scope.** Identity and access: `Authenticator`, `Authorizer` and `Principal` are the seams of the framework, and no implementation of the first two exists. The ledger belongs to the [records part](../ledger/index.md); the framework writes to it through the `entry.Recorder` it is given. The row-level wall belongs to the [tenancy part](../tenancy/wall.md).

**Callers.** `cmd/server` builds a `Server` from a `Config` and serves it. A module supplies a `Module` (`Name`, `Contract`, `Register`) and its handlers.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| API-1 | Every operation of the contract has a handler of the same scope and stream kind, every handler has an operation, and every example of the contract is read by the handler's Go types; otherwise `NewServer` returns a `MismatchError` and the server does not start | `Registry.verify` | `TestTheServerDoesNotStartWhenTheContractAndTheHandlersDisagree` |
| API-2 | `api/openapi.yaml` is what the code builds; the built contract breaks no promise of `api/released.yaml` unless `api/approved-breaks.json` names the break with a reason; an entry that allows nothing fails | `contract.Breaking`, `contract.Unreviewed` | `TestTheCommittedContractIsTheOneTheCodeBuilds`, `TestTheContractHasBrokenNoPromiseOfTheReleasedOne` |
| API-3 | The merged contract passes `Document.Lint` at server start and in tests | `Document.Lint` in `buildContract` | `TestTheBuiltContractIsGoodEnoughToBuildAnExplorerOn`, `TestLintRefusesEachWayTheDocumentIsNotGoodEnough` |
| API-4 | Address and refused-credential limits are asked before the `Authenticator`, and no step after authentication runs for a caller who is not known | `Server.admit`, `pipe.authenticate` | `TestRequestsFromOneAddressAreLimitedBeforeAnyoneIsKnown`, `TestAnAddressWhoseCredentialsAreRefusedTooOftenIsNotAskedAgain`, `TestWithNoAuthenticatorEveryRequestThatNeedsOneIsRefused` |
| API-5 | The `Authorizer` is asked for every Organization route whether or not the Organization exists; a missing Organization, one in another cell and a denial are one answer, `not_found`, after the same work | `pipe.organization`, `pipe.authorize` | `TestACallerOfAnotherOrganizationAndAMissingOrganizationAreTheSameAnswer`, `TestWithNoAuthorizerNothingIsAllowed` |
| API-6 | A credential bound to one Organization (`Principal.Organization`) is refused in every other with `not_found`, unless the principal is an `Operator` | `Principal.boundElsewhere` | `TestACredentialBoundToAnOrganizationActsOnlyInIt` |
| API-7 | The handler of an Organization route runs in the transaction `door.Org` opens for the route's Organization, read-only for a safe method; in the API part only `kernel/api/internal/door` calls `tenancy.InOrg` and puts the actor and the call in the context; a row of another Organization is not visible | `door.Org`, rule `actor-context`, the wall | `TestAnOrganizationRouteIsServedToAMemberInsideTheBoundTransaction`, `TestTheWallHoldsForStoredObjectsOfTwoOrganizations` |
| API-8 | An idempotency key holds an answer if and only if the effect committed | claim and answer in the transaction of the effect | `TestRequestsWithTheSameKeyAtTheSameTimeDoTheWorkOnce`, `TestAFailedRequestLeavesTheKeyFree` |
| API-9 | A change and its one `api.call` entry in the ledger commit together, in the caller's name; whether the call changed something is decided by the end of its unit of work (an entry of the work, or a row of a bookkeeping table such as the stored answer of a key), never by the handler; a read, work that changed nothing, a replay and a refused change write none; a change with no entry of the work's own is refused unless it touched only bookkeeping ([MOD-5](../modules/index.md#invariants)); a refused entry fails the change; a global change leaves one entry of the installation's trail | `door.Org` (`work.End.Check`, `EndCall`), `door.Global` (`admin.Global`), rules `actor-context` and `global-work` | `TestEveryChangeHasItsEntryInTheSameTransactionAndNothingElseDoes`, `TestAChangeWhoseEntryIsRefusedIsNotCommitted`, `TestOrgEndsTheCallInItsTransactionAndOnlyThen`, `TestAStreamsWriteLeavesExactlyOneEntry`, `TestAGlobalWriteIsRecordedInTheNameOfTheOperatorWhoAskedForIt` |
| API-18 | A principal the ledger cannot name (no known kind, the system, or no known way in) is not served | `pipe.authenticate`, `Principal.valid` | `TestAPrincipalTheLedgerCannotNameIsNotServed` |
| API-19 | The stored answer of an idempotency key and the fingerprint of its request are sealed under the Organization's key; no column holds them in the clear | `pipe.runAndStore`, `crypt.Service.Seal` | `TestTheStoredAnswerOfAKeyIsSealed` |
| API-20 | A denial inside an Organization is recorded: the first 20 of a caller, operation and Organization in a minute one by one, the rest as one count | `denials` | `TestTheFirstDenialsOfAMinuteAreRecordedAndTheRestCounted`, `TestStoppingTheServerWritesTheCountsItHolds` |
| API-10 | A response that does not fit its contract is answered `internal_error` and the transaction rolls back | `pipe.checkResponse` | `TestAResponseWithAFieldTheContractLacksIsRefusedAndTheChangeIsRolledBack` |
| API-11 | The route class bounds the request body and the time of the request; a handler that ignores cancellation is answered when the time is up | `Server.admit`, `pipe.readBody`, `Server.respond` | `TestABodyLargerThanTheClassAllowsIsRefusedWhateverHowItIsSent`, `TestAHandlerThatIgnoresCancellationIsAnsweredWhenTheTimeIsUp`, `TestEveryRouteHasATimeToReadAndATimeToWrite` |
| API-12 | Every error answer is a problem document whose code is in the catalog and is declared by the operation or universal, and holds no internal detail | `Server.problem` | `TestEveryErrorIsAProblemDocumentThatNamesNoInternals` |
| API-13 | A cursor is accepted only for the operation, Organization, path, sort and filter it was made for, and only within 24 hours; a list walk skips and repeats no row | `CursorCodec.Decode` | `TestATamperedOrExpiredCursorIsRefused`, `TestAListIsReadPageByPageWithNoRowSkippedOrRepeated`, `TestASortAndAFilterAreHonouredAndBoundIntoTheCursor` |
| API-14 | A refused credential is always counted; when it cannot be counted the attempt is answered `429`, not `401` | `pipe.recordRefusal` | `TestRefusedCredentialsAreNeverLeftUncountedWhenTheTablesAreFull` |
| API-15 | The server answers at once past its caps instead of queueing; the limiter holds a bounded number of keys and spends a bounded number of steps per call | `flight.enter`, `shard.makeRoom` | `TestTheServerShedsRequestsPastTheCapsInsteadOfQueueingThem`, `TestOnlyAKeyThatOwesNothingIsForgottenAndTheTableIsBounded`, `TestACallCostsABoundedNumberOfStepsHoweverManyKeysAreTracked` |
| API-16 | `X-Forwarded-For` is read only when the peer is the first of `Config.TrustedProxies`, from the right, past one entry for each further proxy named and no more | `forwarded.Network.Client` | `TestTheVisitorBehindTwoProxiesIsBelievedAndAForgedHopIsNot`, `TestTheForwardedHeaderIsBelievedOnlyFromATrustedProxyAndReadFromTheRight` |
| API-17 | An operation declared `x-launchway-concurrency: etag` is refused without `If-Match`, and a stale `If-Match` is refused | `pipe.parameters`, `Call.CheckIfMatch` | `TestAnUpdateNeedsTheVersionItChanges` (missing and stale `If-Match`) |
| API-21 | A caller who loses a right after their request was let in changes nothing with it, and neither does one whose session ended or whose step-up ran out: once the body is read, the `Authenticator` is asked whether the credential still holds, the `Authorizer` what the caller may do, and the step-up is measured again; the transaction of the change asks all of it once more and holds the answer to its end. A stored answer is given to nobody who may no longer ask | `pipe.stillAllowed`, `CredentialRechecker`, `pipe.holdCaller`, `CallerHolder`, `StillProved` | `TestTheCredentialIsAskedAboutAgainOnceTheBodyIsRead`, `TestABodyThatComesAfterTheOperatorsSessionEndedChangesNothing`, `TestTheCallerIsAskedAboutAgainOnceTheBodyIsRead`, `TestTheCallerOfAChangeIsHeldInItsTransaction`, `TestABodyThatComesAfterTheCallerLostTheRightChangesNothing`, `TestEveryChangeAMemberMakesHoldsItsCaller` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Server | `kernel/api/server.go`, `serve.go`, `run.go`, `exec.go`, `respond.go` | Builds routes from the contract, runs the pipeline, writes the answer once |
| Contract model | `kernel/api/contract` | Merges fragments, validates values against schemas, lints, compares with the released contract |
| Core contract | `kernel/api/core.yaml` | Route classes, the error catalog, shared schemas and parameters, the operations `getHealth`, `getReadiness` and `getContract` |
| Registry | `kernel/api/registry.go` | Binds handlers to operation ids with `Handle`, `HandleOrg`, `HandlePart` (kernel parts only), `HandleStream` and `HandleOrgStream`; proves they agree with the contract |
| Hooks | `kernel/api/hooks.go` | The interfaces `Authenticator`, `Authorizer`, `RateLimiter`, `StreamLimiter`, `Auditor` and `Metrics` |
| Door | `kernel/api/internal/door` | The one place that says who is acting, opens a transaction for a request, and ends the call with its entry in it |
| Limiter and caps | `kernel/api/limiter.go`, `pressure.go` | The default `RateLimiter`, the caps on requests in flight, the client address |
| Cursors and ETags | `kernel/api/cursor.go`, `etag.go` | Signed cursors, paging helpers, `ETagOf`, `If-Match` |
| Idempotency | `kernel/api/queries`, `kernel/api/internal/apidb`, `purge.go` | Generated queries for `kernel.idempotency_keys`, and the purge job |
| Denials | `kernel/api/denials.go` | The record of refusals inside an Organization, off the path of the request |
| Streams | `kernel/api/stream.go`, `stream_run.go`, `slots.go`, `grace.go` | Long-lived sessions ([Streams](streams.md)) |
| Committed contract | `api/openapi.yaml`, `api/released.yaml`, `api/approved-breaks.json` | The built document, the last released document, the reviewed breaks |
| Server command | `cmd/server` | Wires a cell, the database and the modules; `server contract` writes the document |
| Example module | `modules/ping` | Operations `ping`, `whoami`, `echo` and the stream `watch` |

```mermaid
%% alt: Only the door calls InOrg for a request, and a module reaches the framework through registration and never reaches the admin part.
flowchart LR
  S["cmd/server"] -- "Config, Modules" --> A["kernel/api"]
  M["modules/ping"] -- "api.Handle, Contract" --> A
  A -- "door.Org" --> D["kernel/api/internal/door"]
  D -- "InOrg, actor and call in the context" --> T["kernel/tenancy"]
  A -- "Organization, Scope" --> AD["kernel/tenancy/admin"]
  M -. "refused by rule tenancy-admin" .-> AD
```

*Figure: the framework opens transactions only in the door, and modules cannot import the part that names any Organization.*

### Route classes

A class sets the largest body and the time of a request. The classes are declared in `core.yaml` (`x-launchway-classes`), and the lint refuses an operation that names an undeclared class.

| Class | Largest body | Time | Used by (committed contract) |
|---|---|---|---|
| `quick` | 0 bytes | 5 s | `getHealth`, `getReadiness`, `getContract`, `ping` |
| `default` | 1,048,576 bytes | 15 s | `whoami`, `echo` |
| `bulk` | 8,388,608 bytes | 60 s | no operation |
| `stream` | 0 bytes | 5 s, the time to accept | `watch` |

The scope of an operation, `organization` or `global`, and whether it is a stream decide what its handler is given. An `organization` route gets an `OrgCall` with the unit of work of the call (`OrgCall.Unit`), whose guarded transaction is the handler's only way to the database. A kernel part that serves operations inside an Organization (the identity part) binds them with `HandlePart` instead, and its handler gets a `PartCall`: the same call and unit, with the unit's transaction and the Organization's `Scope` handed out for the part's own functions (rule `part-call`: only `kernel/api` and `kernel/access` name it, never a module). Both are checked at commit alike. A `global` route gets a `Call` with no scope and no transaction. A global route that changes something calls `api.CallPlatform` (a function of the kernel, rule `call-platform`), which runs `fn` through the recorded door of the tenancy part, `admin.Global`, in a transaction bound to no Organization that also writes one entry of the installation's trail (`Config.Platform`; rule `global-work`). The entry names the caller: an operator by its id, with the operation and the request id in its facts. The trail names only the system or an operator, so a global change asked for by any other caller is refused as `forbidden` and leaves no entry. A stream of an Organization has no transaction and opens one for each piece of work with `StreamCall.Work`; a global stream cannot.

## Mechanism

### Request pipeline

The order is fixed. Limits that need no identity come first, and nothing that costs work runs for a caller the server cannot place.

```mermaid
%% alt: Limits and the credential check come before the Organization and the body, and the response is checked before the sealed answer of the key and the entry of the call are written in the same transaction.
sequenceDiagram
  participant C as client
  participant S as Server
  participant L as RateLimiter
  participant A as Authenticator
  participant Z as Authorizer
  participant D as door.Org
  participant H as handler
  C->>S: request
  S->>L: address limit (no credential routes), in-flight cap
  S->>L: peek refused credential counts
  S->>A: Authenticate
  S->>L: Allow(caller)
  S->>S: parameters against the contract
  S->>Z: Organization lookup then Authorize, always
  S->>L: Allow(Organization), Organization in-flight cap
  S->>S: read body, check against schema
  S->>D: Org(scope, readOnly)
  D->>D: BEGIN bound, claim key if sent
  D->>H: handler(OrgCall)
  H-->>D: value
  D->>D: check response, store sealed answer, EndCall, COMMIT
  D-->>S: response
  S-->>C: answer, then log, Metrics, Auditor
```

*Figure: the transaction opens after every check on the request, and the answer, the key and the entry of the call commit together.*

1. **Request id.** The server makes a new UUID for every request: it is the id of the answer, the logs, the ledger and the installation's trail. A caller's `X-Request-Id` that matches `^[A-Za-z0-9._-]{8,64}$` is logged as `correlation_id` and is never the request's id, so a caller cannot give two requests one id.
2. **Route.** The escaped path is matched against the contract segment by segment. No match is `404`; a match for another method is `405` with `Allow`; a segment that decodes to a slash, a backslash or a control character is `400`.
3. **Size and load.** A route that needs no credential is first counted against its address. Then a declared `Content-Length` above the class limit is `413`, before anything is read. Then a route that needs a credential is counted against the server-wide cap on requests in flight (`503` at the cap).
4. **Task.** The remaining steps run in a task under the class time with a recover. A panic is one uniform `500`.
5. **Authentication.** The counts of refused credentials are peeked, then the `Authenticator` is asked. An unauthenticated request is counted and answered `401`.
6. **Caller limit, then parameters.** Path, query and header parameters are checked against their schemas; an undeclared or repeated query parameter is refused; an `etag` operation without `If-Match` is `428`.
7. **Organization and authorization.** The Organization is looked up, the `Authorizer` is asked whatever the lookup found, and a credential bound elsewhere is refused. A denial in an Organization that exists is put on the queue of the record of denials, without waiting. Then the Organization limit and its in-flight cap apply.
8. **Body.** The body is read within the class limit, must be `application/json`, must have no repeated name, and must fit the schema; unknown fields are refused. Whoever sends a body decides how long that takes, so the `Authorizer` is asked again as soon as it is read, before anything is said of it.
9. **Effect.** `door.Org` puts the caller and the call in the context and opens the bound transaction. For an operation that changes something, the `Authorizer` first reads what the caller may do in that transaction and holds it to the end (`CallerHolder`): a removal or a change of role beside it either waits, and then ends what was made, or came first, and the caller is refused. When the request carries an `Idempotency-Key` the key is claimed first, then the handler runs.
10. **Response check, key answer, entry.** The value is serialized and checked against the response schema of its status. The answer is sealed and stored under the key, the call is ended with its entry (`EndCall`), and the transaction commits.
11. **After the answer.** The answer is written once. The request is logged without bodies or credentials, counted by `Metrics`, and, for a method that can change something, passed to the `Auditor`.

### Contract first and compatibility

The contract is built from `core.yaml` and one fragment per module (`Module.Contract`). A fragment may set only `paths`, `components.schemas`, `components.parameters`, `x-launchway-errors` and `tags`; a name another fragment holds is refused, so the result does not depend on module order.

`NewServer` refuses to start in these cases:

- The fragments do not merge, or `Lint` reports a finding.
- The handlers and the contract disagree (`MismatchError`: no handler, no operation, scope, stream, request example, response example).
- A global operation with an unsafe method has no `Platform`, or an Organization operation has no `Organizations`.
- `Config` lacks a `Logger`, a `Clock`, a cursor key of at least 32 bytes, or a cell name of lower-case words joined by hyphens.

`api/openapi.yaml` is the committed output of `server contract` and is served at `/v1/openapi.json`. `api/released.yaml` is the contract as last released, read as `main` has it, and both it and `api/approved-breaks.json` change only with the owner's approval (see [Developing Launchway](../../development/gates/judge.md)). The comparison is `contract.Breaking`. [Contract checks](../../internals/api/contract-checks.md) lists every rule.

### Error model

Every error answer is a problem document (RFC 9457) with `type`, `title`, `status`, `detail`, `code`, `request_id` and, for a request that did not fit, `violations`. The catalog is closed and declared in the contract; [Errors](../../reference/errors.md#http-problem-catalog) lists every code with its status and the condition that raises it. A handler returns an `*api.Error` made with `api.NewError(code, detail)`. `asProblem` maps the errors of the tenancy part and the data layer to codes. Anything else is `internal_error`, and its text goes to the log only.

### Lists and cursors

A list is a keyset walk; there is no offset. The operation declares `x-launchway-list` (sorts, default sort, default and maximum page size, at most 200) and the parameters `limit`, `cursor` and `sort`. The handler asks the query for `PageRequest.Fetch()` rows, one more than the page, and `Paginate` cuts the page and makes the next cursor. A cursor holds the position after the last row, the time it was made and an HMAC-SHA256 signature. The signature covers the version tag `launchway-cursor-v2`, the operation id, the Organization, the path parameters (every one of the route, sorted), the sort, the filter (every query parameter except `limit`, `cursor` and `sort`, sorted, each name and value escaped) and the payload. The first key signs and every key verifies, so a key rotates without breaking pages being read.

### Idempotency and audit

An unsafe Organization operation may declare `x-launchway-idempotency` as `optional` or `required` (a request without a key is then `invalid_request`) and takes the header `Idempotency-Key` (8 to 128 characters of `A-Za-z0-9._~-`). The key belongs to the caller and the Organization, is remembered for 24 hours, and its answer is stored in the transaction of the effect.

```mermaid
%% alt: Two requests with one key do the work once because the second claim waits on the unique index until the first transaction ends.
sequenceDiagram
  participant R1 as request 1
  participant DB as kernel.idempotency_keys
  participant R2 as request 2
  R1->>DB: ClaimKey (inserts row, status 0)
  R2->>DB: ClaimKey (waits on the unique index)
  R1->>R1: run handler
  R1->>DB: CompleteKey (status, body)
  R1->>DB: COMMIT
  DB-->>R2: no row returned
  R2->>DB: GetKey
  DB-->>R2: first answer
  R2-->>R2: replay, Idempotency-Replayed true
```

*Figure: a concurrent duplicate waits for the first request and replays its stored answer; the handler runs once.*

If the first request fails, its claim rolls back with its transaction, the second claim inserts the row, and the second request runs. The same key with another operation, path, query or body is `idempotency_key_reuse`. The record of a change is one `api.call` entry of the Organization's ledger for an Organization route and a stream, and one entry of the installation's trail of kind `api.<operation in snake case>` for a global route. [Idempotency and audit](../../internals/api/idempotency-and-audit.md) holds the statements.

### A change made outside the database

Some changes are made where no transaction of the database reaches: a ref of a Git repository is moved by Git. The handler of such an operation must not hold its transaction while that happens, and the change must not be left without its record. The operation runs in three steps (`api.LaterUnit`):

1. The unit of the request decides, writes down what is about to be done, queues a job that will look whether it was done, and commits.
2. The server asks again what may have changed since the first unit, such as the right of the caller, and does the work, with no transaction open. The API itself asks first whether the session or token of the call still stands, because the first unit let go of it when it committed: a sign-out that was answered leaves nothing to come. An error here is the answer. When the work is known not to be done, the third step can take back what the first one wrote and answer the error (`api.KeepAndRefuse`), so that no job looks for it.
3. The server records what was done in a second unit, of the same Organization, principal and request, and answers.

The permission of the request stands for the third step and is not asked for again, since what was done is to be recorded whoever may do it now. Once the second step is done the caller's leaving ends nothing: the second unit runs to its end, for ten seconds at most. It is still not a promise: a server may stop between the steps, and an Organization may be suspended there. The job of the first step alone is therefore enough: it finds out whether the work was done and does all that the second unit does, and the first of the two to run ends the other's. Such an operation takes no `Idempotency-Key`, since its answer is not known in the unit that would keep it; it has to know a repeated request by what it finds.

### Optimistic concurrency

A resource that can be updated carries an ETag, set with `call.SetETag(api.ETagOf(parts...))`: a quoted prefix of 32 hexadecimal digits of a SHA-256 over the parts. An operation declared `x-launchway-concurrency: etag` is answered `precondition_required` without `If-Match`, and its handler calls `call.CheckIfMatch(current)`, which answers `precondition_failed` for a stale version. `If-Match` accepts `*`, the current tag, and its weak form (`W/"..."`): a tag names a version of the object, not the bytes of an answer, and a proxy that transforms an answer marks its tag weak. A `GET` that sets an ETag is answered `304` without a body when `If-None-Match` names it, compared the same way.

### What the caller may do

An answer that a page turns into an action (a button, a menu entry) may carry a read-only `can` object that says, for the caller who asked, whether the operation behind the action would be allowed. It is how a page hides or explains an action before a `403`, not a second place where the decision is made: the module declares which operation its answer speaks of (`api.AlsoAsks`) and reads the answer in the handler (`api.May`). The server decides it as the door would decide that operation, from the operation's own declaration: false for a caller with a token when the operation takes none (`x-launchway-bearer`), false for a change in an Organization that is not active, and otherwise what the Authorizer says of its permission. It is asked before the unit of work opens, never inside it: the Authorizer may need a database connection of its own (while its memory of the rights is not trusted), and a handler holding one while it waits for another stops every request once the pool is full. A question answered no is not a refusal and is recorded nowhere. The operation still checks again when it is called. A field of `can` is true or false and never an error: a caller who may not do it is shown false. It describes the caller, so it is left out of an answer a caller cannot act on (the trash), it adds no read of its own to a list (one question is asked for the whole page, since the permission is the Organization's), and it says nothing of what a request would be refused for besides the permission, such as a pipeline that names no pool of Stations. A handler whose operation sometimes does what the asked one does holds its caller to the asked operation's step-up with `api.SteppedUp`, which is the door's own check. The first field is `can.run` of a pipeline, for starting a Flight. A new field is added with its operation, its test that a caller without the permission is shown false, and a line here.

### Rate limiting and shedding

The default `RateLimiter` is the generic cell rate algorithm with one table for each kind of key, in 64 shards each. [Limits and cursors](../../internals/api/limits-and-cursors.md) describes the algorithm; the numbers are below.

| Kind of key | Counted for | Rate | Burst |
|---|---|---|---|
| Address | A request from nobody known: a route that needs no credential, no credential, a refused credential, no route | 100 per second | 200 |
| Site | The same requests of one IPv6 `/48` together, asked once the address is within its own limit; IPv4 has none | 500 per second | 1000 |
| Refused credential | One address and one credential fingerprint | 0.5 per second | 10 |
| Refused address | All refused credentials of one address | 20 per second | 500 |
| Caller | One `Principal.ID` | 50 per second | 100 |
| Organization | All callers of one Organization | 200 per second | 400 |

An accepted credential is never counted against its address, because callers behind one address often share it, and one accepted in the last ten minutes is still looked at when its address has had too many others refused. A signed request (a Station's, a role server's) is a new credential each time, so the signer it names takes the fingerprint's place (held to the larger limit of the address, because a signature cannot be guessed), and the refused signed requests of an address are counted apart from its other refused credentials: bad tokens from an office do not stop its Stations, forged signatures under ever new names are still bounded, and a signer accepted in the last ten minutes is not held to them. A step of a passkey ceremony is held to the ceremonies that failed from its address, and to nothing else refused there. Past `MaxKeys` (100,000 for each kind, rounded up to the shards) the limiter forgets only a key that owes nothing, looking at no more than eight least recently used keys of the full shard. A shard that holds only keys that still owe time refuses a key it has not seen. The refusal lasts as long as the soonest of the looked-at keys still owes: at least one interval of the new key and never longer than its window. Caps on requests in flight, `MaxInFlight` (4096) and `MaxInFlightPerOrganization` (256), answer `503` with `Retry-After` at once. Requests that need no credential, health, readiness and the contract apart, have a cap of their own, `MaxAnonymousInFlight` (the server program sets it below the database pool), of which one address may have two thirds. A place is taken once the body is in, just before the handler, and waited for up to 100 ms; bodies being read are held apart (4096, 64 of one address, 256 of one IPv6 `/48`) and given 2 seconds; where there is no room, the body that has waited longest of whoever holds the most is dropped, so a newcomer is never refused because of what others send.

### Timeouts

| Time | Value | Source |
|---|---|---|
| Headers | 10 s | `readHeaderTimeout` in `server.go` |
| Whole request | 30 s | `readTimeout` |
| Idle connection | 60 s | `idleTimeout` |
| Answer of a route that matched nothing | 30 s | `writeTimeout` |
| Answer of a matched route | class time plus 5 s | `writeMargin` |
| Read deadline of a matched route | class time less a quarter of it | `setDeadlines` |
| Readiness answer reused | 2 s | `ReadyCacheFor` |
| Graceful shutdown | 20 s | `shutdownGrace` in `cmd/server` |

### Trusted proxies

The client address is the peer of the connection. The header `X-Forwarded-For` is read only when the peer is the first proxy of `Config.TrustedProxies`: from the right, one entry is read past for each further proxy named, when it is in that proxy's networks, and the next is the client (`forwarded.Network`). Credentials read at the database are few at a time, below the pool, with half the places kept for ids lately found good, and a code of the host or a recovery carries its row's id, so only tries that name it count against it. A ceremony started before anybody is signed in keeps nothing on the server, so there is no count of ceremonies for anybody to fill.

## Data model

```mermaid
%% alt: The key table is walled by org_id; the caller is a reference and the answer is sealed.
erDiagram
  IDEMPOTENCY_KEYS {
    uuid org_id PK
    uuid id PK
    uuid principal_ref
    text idem_key
    text operation
    int status
    bytea answer_sealed
    timestamptz created_at
    timestamptz expires_at
  }
```

*Figure: `kernel.idempotency_keys` is walled and unique on `(org_id, principal_ref, idem_key)`; the answer and the request's fingerprint are one sealed value.*

`kernel.idempotency_keys` (migration `0017_idempotency_keys.sql`) has the constraints `idempotency_keys_org_id_principal_ref_idem_key_key` (unique), `idempotency_keys_idem_key_check` (length 8 to 128), `idempotency_keys_operation_check` (length 1 to 100), `idempotency_keys_status_check` (0, or 200 to 299) and `idempotency_keys_answer_sealed_check` (a sealed envelope), and the index `idempotency_keys_org_id_expires_at_idx`. It is walled by `kernel.wall('kernel.idempotency_keys')`. The class of each column is in [Idempotency and audit](../../internals/api/idempotency-and-audit.md#what-is-stored-and-its-class). The entries of changes and denials are rows of the ledger, `kernel.record_entries`, owned by the [records part](../ledger/index.md).

## Failure modes

| Situation | What happens | Error | Test |
|---|---|---|---|
| Handler and contract disagree | The server does not start | `MismatchError` | `TestTheServerDoesNotStartWhenTheContractAndTheHandlersDisagree` |
| No authenticator configured | Every request that needs a credential is refused | `unauthenticated` | `TestWithNoAuthenticatorEveryRequestThatNeedsOneIsRefused` |
| No authorizer configured | Nothing is allowed | `not_found` (Organization), `forbidden` (global) | `TestWithNoAuthorizerNothingIsAllowed` |
| Authenticator or Authorizer fails | The request is refused, not allowed | `unavailable` with `Retry-After: 1` | none |
| Handler panics | One uniform answer; the server continues | `internal_error` | `TestAHandlerThatPanicsDoesNotTakeTheServerDown` |
| Handler ignores cancellation | Answered when the class time is up; its result is dropped | `timeout` | `TestAHandlerThatIgnoresCancellationIsAnsweredWhenTheTimeIsUp` |
| Response does not fit the contract | Rolled back | `internal_error` | `TestAResponseWithAFieldTheContractLacksIsRefusedAndTheChangeIsRolledBack` |
| Claim waits and runs out of lock time | Retry with the same key | `unavailable` | none |
| Commit outcome unknown | The caller reads before retrying | `outcome_unknown` | none |
| The ledger refuses the entry of a change | Rolled back | `internal_error` | `TestAChangeWhoseEntryIsRefusedIsNotCommitted` |
| The authenticator names a principal the ledger cannot | Not served | `unavailable` | `TestAPrincipalTheLedgerCannotNameIsNotServed` |
| Server past a cap | Answered at once | `unavailable` | `TestTheServerShedsRequestsPastTheCapsInsteadOfQueueingThem` |
| Client sends the body slowly | Cut off; the handler never runs | `request_timeout` | `TestASlowClientIsCutOffAndTheHandlerIsNeverRun` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Route class bodies and times | See [Route classes](#route-classes) | `core.yaml` `x-launchway-classes` |
| Path length | 2048 bytes | `maxPath` in `serve.go` |
| Header bytes | 16 KiB | `MaxHeaderBytes` in `server.go` |
| JSON nesting | 64 levels | `maxJSONDepth` in `body.go` |
| Violations in one answer | 20 | `maxViolations` in `contract/schema.go` |
| Request id length | 8 to 64 characters | `requestIDPattern` in `serve.go` |
| List page size | at most 200 | `Lint`, rule `list` |
| Cursor lifetime | 24 hours | `CursorTTL` in `cursor.go` |
| Cursor key | at least 32 bytes | `minCursorKey` in `cursor.go` |
| Idempotency key lifetime | 24 hours | `IdempotencyTTL` in `exec.go` |
| Requests in flight | 4096 for the server, 256 for one Organization | `withDefaults` in `server.go` |
| Streams open | 8 for a caller, 64 for an Organization | `DefaultBuckets` in `limiter.go` |

## Trade-offs

**Server-sent events, not WebSocket.**
- *Rejected:* a WebSocket transport; a full-duplex streaming `POST`.
- *Why:* server-sent events need nothing beyond the standard library, pass through ordinary HTTP proxies, authenticate with the headers of every other route, and reconnect with `Last-Event-ID`. A WebSocket transport adds a dependency outside the standard library.
- *Cost accepted:* a stream flows one way; what a client has to say goes in ordinary requests that carry a session id and an `Idempotency-Key`.

**A per-server limiter.**
- *Rejected:* a limiter shared through the database or another store.
- *Why:* a shared limiter puts a network round trip and a shared failure point on every request, including the requests that are refused for lack of a credential.
- *Cost accepted:* behind a load balancer a caller may make as many requests as the limit times the number of servers.

**One transaction door.**
- *Rejected:* letting a handler open its own transaction.
- *Why:* a handler that opened its own transaction would change data without the entry that says who did it; the door writes both together. The rule `org-door` refuses `tenancy.InOrg` in a module, and the handler's unit of work refuses a change with no entry ([Modules](../modules/index.md)).
- *Cost accepted:* a handler cannot choose its own isolation or retry policy.

**Response validation at run time.**
- *Rejected:* trusting the handler's types to match the contract.
- *Why:* a field the contract lacks is an information leak; checking the body in the transaction makes the contract and the answer one fact.
- *Cost accepted:* each response is serialized, parsed and validated; `Config.UncheckedResponses` switches it off.

## Verification

| Gate or test file | Holds |
|---|---|
| `kernel/api/pipeline_test.go`, `hostile_test.go`, `strict_test.go`, `pressure_test.go` | API-4, API-5, API-10, API-11, API-12, API-14, API-15, API-16 against an in-memory world |
| `kernel/api/orgwall_test.go`, `wall_test.go`, `internal/door/door_test.go`, `caller_test.go`, `denials_test.go`, `deleted_test.go` | API-6, API-7, API-9, API-18, API-19, API-20 against PostgreSQL, with the in-memory recorder `Memory` of `internal/testlib/recordtest` as the recorder |
| `kernel/api/idempotency_test.go`, `purge_test.go` | API-8 against PostgreSQL |
| `kernel/api/page_test.go`, `cursor_test.go` | API-13 |
| `kernel/api/limiter_test.go`, `limiter_bench_test.go` | API-15; the benchmark runs the limiter at a million keys (`make bench-api`) |
| `cmd/server/contract_test.go`, `serve_test.go` | API-1, API-2, API-3; what `cmd/server` builds and refuses |
| `kernel/api/contract/*_test.go` | Lint, merge and breaking-change rules |
| Rules `actor-context`, `global-work`, `tenancy-admin`, `org-door`, `work-mint` in `quality/rules.json` | API-7, API-9 at build time (`arch` gate) |

Not tested: throughput of the server, the latency of a request, and the behavior of several servers behind one address.

## Known limits

- **No authenticator or authorizer exists.** `cmd/server` runs with the refuse-all and deny-all defaults, so it answers only the routes that need no credential: `getHealth`, `getReadiness`, `getContract` and `ping`.
- **No explorer.** The lint requires each operation to carry the texts and examples an explorer needs; no explorer is built.
- **No WebSocket transport.**
- **The limiter is per server.** Its counts are in the memory of one server, and they are lost at a restart.
- **The `Auditor` hook logs.** The default `Auditor` writes a line for each request to the log; the durable record is the entry in the ledger.
- **Only an operator may make a global change.** The installation's trail names the system or an operator; a global write by a person, a service or any other actor is refused.
- **The record of denials is per server and in memory.** The windows that count denials are in the memory of each server, so each server records its own first 20 a minute. When the queue or the table of windows is full, a denial is dropped. A crash loses the counts the server holds. The denials dropped or refused are counted (`Metrics`) and reported in one log line a minute. A denial in a suspended Organization is recorded. Five kinds of denial are not recorded: of unauthenticated callers, of Organizations that do not exist, of Organizations being deleted or deleted (whose ledger takes no entry), on global routes, and the revocation of a stream whose caller lost access.
- **A stream's opening and closing are not in the ledger.** Only the changes it makes through `StreamCall.Work` are.
- **A stream holds a place of `MaxInFlight`.** A stream is counted against the server-wide cap on requests in flight until it ends, and against no per-Organization in-flight cap; its own caps are the stream caps.
- **A POST that only reads counts as a change.** The contract language allows `x-launchway-safety: read` on a GET or a HEAD only. An operation that takes its question in the body, such as `togglesEvaluate`, is therefore marked `change`: it runs in a transaction that may write, and it holds its caller's row as every change does. The hold is shared, so evaluations do not wait for one another, only for a removal or a change of role of the same caller. What is missing is a mark for a POST that reads, with the reason for the POST, which the lint, the choice of a read-only transaction and the hold all follow.
- **The web application does not call the framework.** The application's API modules address `/api/v1/` paths and the framework serves `/v1/` paths.
