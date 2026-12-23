---
title: "Request pipeline: internals"
level: internals
status: exists
question: "In what order does the server handle a request, in code?"
---

# Request pipeline: internals

**Question.** In what order does the server handle a request, in code?

**Up:** [API framework](../../architecture/api/index.md)  
**Down:** [API contract](../../reference/api-contract.md)

## Code map

| Step | Function | File |
|---|---|---|
| Entry | `Server.ServeHTTP` | `kernel/api/serve.go` |
| Request id | `requestID`, `requestIDPattern` | `serve.go` |
| Time and recover | `Server.respond` | `serve.go` |
| Route and early limits | `Server.admit`, `Server.match`, `Server.addressRefusal` | `serve.go` |
| Connection deadlines | `Server.setDeadlines`, `deadlineIn` | `serve.go`, `stream_run.go` |
| Pipeline steps | `Server.pipeline`, then the methods of `pipe` | `run.go` |
| Effect | `pipe.execute`, `pipe.invoke`, `pipe.success`, `pipe.withKey` | `exec.go` |
| Transaction | `door.Org` | `kernel/api/internal/door/door.go` |
| Answer | `response.write`, `Server.problem` | `respond.go` |
| After the answer | `Server.after` | `serve.go` |
| Body | `parseJSON`, `decodeStrict`, `isJSONMedia` | `body.go` |

## Algorithm

`ServeHTTP` builds a `reqState`, calls `respond`, writes the answer and calls `after`. The answer is written once, at the end, from a value of type `response`; no step writes to the connection.

```mermaid
%% alt: A request is refused before its time starts, runs under the class time, and the task result is dropped when the time passes first.
sequenceDiagram
  participant C as client
  participant R as Server.respond
  participant T as task (spawn.Go)
  participant H as handler
  C->>R: request
  R->>R: admit: address, route, size, in-flight cap
  R->>R: context with class time, deadlines
  R->>T: pipeline(ctx)
  T->>H: handler(ctx)
  Note over R,T: class time passes first
  R-->>C: 504 timeout (resp.write)
  H-->>T: returns later
  T-->>T: result dropped
```

*Figure: when the class time passes before the task ends, the answer is `timeout` and the task's result is dropped.*

1. **Request id.** `uuid.NewString()` makes the request's id, which is set on the response, on every log line and on every entry of the ledger and the trail. The header `X-Request-Id`, when it matches `requestIDPattern`, is kept by `correlationID` as the log's `correlation_id` only.
2. **`admit`.**
   - The address is `forwarded.Network.Client(r)`, as `addressOfPeer` writes it.
   - The write deadline is set to `writeTimeout`.
   - `match` finds the route; no route is `404`, a wrong method `405` with `Allow`, a path of more than 2048 bytes or a segment that decodes to a slash, a backslash or a control character `400`. A request that matches no route is counted against its address before it is answered.
   - A route with `Auth: none` is counted against its address with `RateKey{Address}`.
   - `Content-Length` above the class `MaxBodyBytes` is `payload_too_large`.
   - A route with another `Auth` enters the server-wide cap `flight.enter("")`, else `unavailable` with `Retry-After: 1`.
3. **`respond`.** The context gets the class time. `setDeadlines` sets the read deadline to the class time less a quarter of it and, for a route that is not a stream, the write deadline to the class time plus `writeMargin`. The pipeline runs in `spawn.Go` and is waited for with `task.Wait(ctx)`.
4. **Outcome of the wait.**

| Wait ended with | Answer |
|---|---|
| Task returned and a stream was accepted | `Server.stream` takes over the connection |
| Task returned | The response the pipeline made |
| `spawn.PanicError` | Log with the stack; `internal_error` |
| Context deadline | `timeout`: for a change, "The change may still complete."; for a read (GET or HEAD), that it changed nothing, and to narrow it or try again |
| Anything else (connection ended) | `request_timeout` |

5. **Steps of the pipeline.** `Server.pipeline` runs these in order and returns the first `*Error` as a problem. A stream route replaces the last two steps.

| Order | Organization route | Stream route | Does |
|---|---|---|---|
| 1 | `authenticate` | `authenticate` | Peeks the counts for refused credentials, calls `Authenticator.Authenticate` |
| 2 | `limitCaller` | `limitCaller` | `RateKey{Caller}` |
| 3 | `parameters` | `parameters` | Path, query and header values against their schemas; refuses an undeclared or repeated query parameter; `428` for a missing `If-Match` on an `etag` operation |
| 4 | `organization` | `organization` | Looks up and authorizes (global routes: authorizes only) |
| 5 | `limitOrganization` | `limitOrganization` | `RateKey{Organization}` and the Organization's cap on requests in flight (not for a stream) |
| 6 | `readBody` | `noBody` | Reads the body within the class limit; for a stream, refuses any body |
| 7 | `checkBody` | `slots` | Media type and schema; for a stream, takes the stream slots |

6. **`authenticate` in detail.**
   - Before the `Authenticator` is called, `Peek` is asked of `RateKey{Address, Failed, Credential}` and `RateKey{Address, Failed}`, and of `RateKey{Address}` when no credential was sent. A refusal is `rate_limited`.
   - The credential fingerprint is the first 8 bytes of a SHA-256 over the `Authorization`, `Proxy-Authorization`, `Cookie` and `X-Api-Key` headers, as 16 hexadecimal digits.
   - `ErrUnauthenticated` or a zero `Principal` calls `recordRefusal`, which counts the pair and the whole address and fails to `rate_limited` when it cannot count, then counts the address and answers `unauthenticated`. Any other error is `unavailable`.
   - An accepted credential is not counted against its address.
   - A principal the ledger cannot name (a kind that is not a person or a service, or the system, or a way in that is not known) is a fault of the `Authenticator`: the request is `unavailable` and nothing is done in its name.
7. **`organization` in detail.** `Organizations.Organization(slug)` returns the Organization; `ErrNotFound` and `ErrNotHere` give a zero value. `authorize` runs in every case. A denial, a missing Organization and a credential bound to another Organization give the same `not_found`. A denial in an Organization that exists is offered to the record of denials, which never waits: a full queue drops it. A global route that is denied gives `forbidden`. An error from the `Authorizer` gives `unavailable`; any other lookup error is mapped by `asProblem`. A stream on an Organization that is not active gives `organization_suspended`.
8. **`execute`.** For an Organization route, `door.Org` puts the caller and the call in the context (`entry.WithActor`, `entry.WithCall`), opens the transaction, begins the unit of work of the route's module and calls the closure with the transaction and the unit. The closure claims the key when the request has one and calls `invoke`, whose `OrgCall` carries the unit. `success` turns the value into a response: status from `Call.SetStatus` or the operation's lowest 2xx, serialization, response check, `If-None-Match`. The door then closes and checks the unit (`work.End.Check`); when the check found a change and the response is not a replay, `door.Org` ends the call with `EndCall` before commit, which writes one `api.call` entry. A global route calls the handler without a transaction, with the caller and the call in its context.
9. **`after`.** The request is logged at level error for 5xx, debug for the health routes and info otherwise. The line holds the request id, method, operation, status, duration, bytes, principal, Organization and the code of a problem. The body and the credential are never logged. `Metrics.ObserveRequest` is called. For a method that is not `GET`, `HEAD` or `OPTIONS`, and not a stream, the `Auditor` gets an `AuditRecord` with the outcome `succeeded`, `rejected` (4xx) or `failed` (5xx).

## State machine

A request has no stored state. Its phases are the points at which the answer can be decided.

```mermaid
%% alt: A request is refused at admit, answered by a pipeline step, answered by the effect, or answered by the time passing; every path ends in one write.
stateDiagram-v2
  [*] --> received
  received --> refused: admit returns a response
  received --> running: respond starts the task
  running --> refused: a step returns an Error
  running --> effect: all steps pass
  effect --> answered: execute returns a response
  running --> answered: panic, deadline or connection end
  refused --> written
  answered --> written
  written --> [*]: after logs, counts, audits
```

*Figure: every request ends in exactly one `response.write` followed by `after`.*

## Transactions and locks

- **Transaction.** An Organization route runs inside `door.Org`, which calls `tenancy.InOrg` with the route's scope and the read-only flag of a safe method. The transaction is bound to the Organization and holds its row-level wall.
- **Time.** The transaction lives inside the task, so it ends when the handler returns or its context ends. A handler that ignores its context keeps the transaction until it returns, while the client has its `504`.
- **Lock.** The only lock the framework takes is on `kernel.idempotency_keys`: a claim waits on the unique index for a concurrent claim of the same key (see [Idempotency and audit](idempotency-and-audit.md)). The wait ends with the other transaction or with the lock timeout of the data layer, which is `unavailable`.
- **Entry.** `door.Org` calls `EndCall` once in the same transaction, after the closure returns and before commit; a refused entry rolls the change back.
- **No transaction.** A global route holds none. `api.CallPlatform` opens one for the unsafe global work that needs it, through `admin.Global` with the kind `api.<operation in snake case>`, which writes one entry of the installation's trail.

## Concurrent cases

| Case | Outcome | Test |
|---|---|---|
| Two requests, one idempotency key | One handler run; the other replays | `TestRequestsWithTheSameKeyAtTheSameTimeDoTheWorkOnce` |
| Past the server's or the Organization's cap | `unavailable` at once, never queued | `TestTheServerShedsRequestsPastTheCapsInsteadOfQueueingThem` |
| Time passes while the handler runs | `timeout`; the handler's result is dropped | `TestAHandlerThatIgnoresCancellationIsAnsweredWhenTheTimeIsUp` |
| Handler panics while others run | `internal_error` for it; others unaffected | `TestAHandlerThatPanicsDoesNotTakeTheServerDown` |
| A client sends bytes slowly | Read deadline passes, handler never runs | `TestASlowClientIsCutOffAndTheHandlerIsNeverRun` |
| Readiness asked many times at once | One check, answer reused for 2 s | `TestReadinessReusesItsAnswerForAShortTimeAndLivenessAsksNothing` |

## Complexity and scale

- Matching a route compares the path with each route that has the same number of segments, so the work grows with the number of such routes and with the length of the path, which is at most 2048 bytes.
- A request costs a fixed number of limiter calls: at most six (a refused request with no credential; an accepted one makes four), each a hash lookup in one shard plus at most eight list steps ([Limits and cursors](limits-and-cursors.md)).
- Memory per request is the body, at most the class limit (8 MiB for `bulk`), plus its parsed form, which is held until the answer is made.
- Violations are capped at 20 and schema depth at 48, so a hostile body cannot make the check unbounded.
- Nothing in the pipeline is proportional to the number of Organizations.

## Constants

| Name | Value | File |
|---|---|---|
| `readHeaderTimeout` | 10 s | `server.go` |
| `readTimeout` | 30 s | `server.go` |
| `idleTimeout` | 60 s | `server.go` |
| `writeTimeout` | 30 s | `server.go` |
| `writeMargin` | 5 s | `server.go` |
| `maxJSONDepth` | 64 | `body.go` |
| Path | at most 2048 bytes | `serve.go` |
| `Config.MaxInFlight` | 4096 | `server.go` |
| `Config.MaxInFlightPerOrganization` | 256 | `server.go` |
| `Config.ReadyCacheFor` | 2 s | `server.go` |

## Errors

Each step returns `*Error` values with a code of the [catalog](../../reference/errors.md#http-problem-catalog). A code that the operation does not declare and that is not universal is logged as `undeclared_code` and answered `internal_error`. The detail of a problem never holds the value that failed a schema; a violation names the field and the rule.

## Tests

| File | Holds |
|---|---|
| `kernel/api/pipeline_test.go` | Order, authentication defaults, Organization answers, problem documents, audit, readiness, ETag, create status |
| `kernel/api/hostile_test.go` | Bodies, paths, methods, request ids, panics, slow clients |
| `kernel/api/pressure_test.go` | Address limits, refused credentials, caps, forwarded addresses, timeouts |
| `kernel/api/strict_test.go` | The response check and rollback |
| `kernel/api/shutdown_test.go` | A request in flight finishes during shutdown |
