---
title: "Streams: architecture"
level: architecture
status: exists
question: "How does a long-lived session stay bounded and authorized?"
---

# Streams: architecture

**Question.** How does a long-lived session stay bounded and authorized?

**Up:** [API framework](index.md)  
**Down:** [Request pipeline](../../internals/api/pipeline.md) · [API contract](../../reference/api-contract.md)

## Problem and scope

A **stream** is an API operation that holds a server-sent-events session open. A request has a deadline and a transaction; a session has neither, so it needs other bounds. These are a time after which a silent connection is found, a time after which an inactive handler ends, and a periodic check that the caller may still hold the session. The others are a bounded buffer and a cap on the sessions one caller or Organization holds.

**In scope.** Operations that declare `x-launchway-stream`, bound with `HandleStream` or `HandleOrgStream`, served by `kernel/api/stream.go`, `stream_run.go`, `slots.go` and `grace.go`. The worked example is `watch` in `modules/ping`.

**Out of scope.** Ordinary requests ([API framework](index.md)). The direction from client to server: it uses ordinary requests that carry a session id and an `Idempotency-Key`, and each is an operation of its own. The [Stations](../../concepts/next/stations.md) design uses the stream route class for its long-lived session.

**Callers.** A client opens a `GET` on the stream path. The handler of the operation receives a `*StreamCall` and a `*Stream` with `Send`, `SendID` and `Touch`.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| STREAM-1 | The credential, the Organization and the authorization are checked at accept and again at the first heartbeat after each `recheck-ms`; a credential that is no longer accepted or is another caller's ends the stream (`identity_revoked`), an Organization that is gone, in another cell or not active ends it (`organization_unavailable`), a denial ends it (`access_revoked`) | `streamRun.recheck` | `TestAnIdentityRevokedMidStreamEndsTheStream`, `TestAnAuthorizationRevokedMidStreamEndsTheStream`, `TestASuspendedOrganizationEndsItsStreams` |
| STREAM-2 | A re-check that cannot be made does not end the stream, but `StreamRecheckFailures` of them in a row, or `StreamUnverifiedMax` without a successful check, close it with `unverified` | `streamRun.verify` | `TestAStreamThatCannotBeCheckedAgainFewTimesInARowGoesOnAndOneThatKeepsFailingIsClosedAsUnverified`, `TestAStreamThatWasNotCheckedForTooLongIsClosedAsUnverifiedWhateverTheNumberOfFailures` |
| STREAM-3 | `Send` never blocks; when the buffer of `buffer-events` is full the stream closes with `slow_reader`, so memory per stream is at most `buffer-events` times `max-event-bytes` | `Stream.send` | `TestAReaderThatDoesNotReadIsDisconnectedAndMemoryStaysBounded` |
| STREAM-4 | Accept refuses an Organization that is not active with `organization_suspended`, and that answer carries no `Retry-After` | `pipe.organization` | `TestAStreamIsRefusedAtAcceptWhenTheOrganizationIsNotActiveAndThatIsNotRetryable` |
| STREAM-5 | A slot for the caller and one for the Organization are taken at accept, given back on every path out of the request, and held until the handler has returned | `slotHold`, `pipe.slots` | `TestACapOnStreamsRefusesTheOneOverIt`, `TestAStreamSlotIsGivenBackWhenTheClientLeavesAtAnyStageOfTheAccept`, `TestAStreamSlotIsGivenBackWhenTheRequestTimesOutAtAnyStageOfTheAccept` |
| STREAM-6 | A handler that has not returned `StreamGrace` after its stream ended is counted as a leak, logged, and its connection closed; its slots stay counted until it returns | `streamRun.awaitHandler`, `graceWaiter` | `TestAHandlerThatIgnoresTheEndOfItsStreamKeepsItsSlotsAndIsCountedAsALeak`, `TestAHandlerThatReturnsInTimeIsNotALeak` |
| STREAM-7 | `Shutdown` sends every open stream `event: reconnect` and closes it with `shutdown`, and refuses a stream opened during the shutdown with `503` | `Server.drain` | `TestShutdownTellsEveryStreamToReconnectAndRefusesNewOnes`, `TestTheRealServerEndsAnOpenStreamWithAReconnectWhenItIsToldToStop` |
| STREAM-8 | `Send` refuses an event name the contract does not declare and event data larger than `max-event-bytes`, and the stream goes on | `Stream.send` | `TestAnEventTheContractDoesNotDeclareOrOfTheWrongSizeIsRefusedAndTheStreamGoesOn` |
| STREAM-9 | A stream request takes no body, chunked or not | `pipe.noBody` | `TestAStreamRouteTakesNoBodyAndTheUsualGatesStillHold`, `TestAStreamRequestWithAChunkedBodyIsRefused` |
| STREAM-10 | A change made through `StreamCall.Work` leaves one `api.call` entry, in the caller's name, in the same transaction; whether it changed something is decided by the end of its unit of work, and work that changes nothing leaves none | `door.Org` (`work.End.Check`) | `TestAStreamsWriteLeavesExactlyOneEntry` |
| STREAM-11 | A handler that panics closes its own stream and nothing else | `spawn.Go` in `Server.stream` | `TestAHandlerThatPanicsClosesItsStreamAndNothingElse` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Stream handler binding | `kernel/api/stream.go` | `HandleStream`, `HandleOrgStream`, `StreamCall`, `Stream`, the `Reason` constants |
| Stream run | `kernel/api/stream_run.go` | Accept steps `noBody` and `slots`, the loop, the re-check, the write with its deadline, `finish` |
| Slots | `kernel/api/slots.go` | `slotHold`: one resource that gives back every slot once, from any path |
| Grace | `kernel/api/grace.go` | The wait for a handler that has not returned after its stream ended |
| Stream limiter | `kernel/api/limiter.go` | `StreamLimiter.AcquireStream` of the default `RateLimiter` |
| Contract | `kernel/api/contract` | `StreamSpec` and the lint rule `stream` |
| Example | `modules/ping` | The operation `watch` and its handler |

A running stream is three tasks started with `spawn.Go`: the handler, a supervisor that reports the handler's result, and a pacer that wakes the loop every `heartbeat-ms`. The request goroutine runs the loop and is the only writer to the connection.

## Mechanism

### Accept

```mermaid
%% alt: A stream passes the steps of an ordinary request up to the Organization limit, then takes a slot for the caller and one for the Organization, and only then opens the answer and starts the handler.
sequenceDiagram
  participant C as client
  participant S as Server
  participant L as StreamLimiter
  participant R as streamRun
  participant H as handler
  C->>S: GET stream path
  S->>S: admit, authenticate, caller limit, parameters
  S->>S: Organization lookup, Authorizer, active check, Organization limit
  S->>S: noBody
  S->>L: AcquireStream(caller)
  S->>L: AcquireStream(Organization)
  S->>R: accepted
  R->>C: 200, retry line, audit open
  R->>H: start handler, supervisor, pacer
  H-->>R: Send(event, data)
  R-->>C: event frames, heartbeat comments
```

*Figure: a stream takes its slots after every check an ordinary request passes, and answers 200 only when it holds them.*

A refusal at any step is an ordinary problem document and releases the slots already taken. The steps are the pipeline of an ordinary request up to the Organization limit, in the same order, and then `noBody` and `slots`; the class time (5 s) bounds them. The slots are refused with `429` and `Retry-After` when a cap is reached, and with `503` and `Retry-After` of `1 + reconnect-ms / 1000` seconds when the server is shutting down. The server then removes the read deadline (the class deadline was for the headers) and writes the response headers, a `retry:` line with `reconnect-ms`, and the audit record `open`.

### Lifecycle

```mermaid
%% alt: A stream is accepted or refused, then open until its loop returns a reason, then closing until the handler returns or the grace passes.
stateDiagram-v2
  [*] --> accepting: Server.respond
  accepting --> refused: a step returns an Error
  refused --> [*]
  accepting --> open: streamRun.open
  open --> closing: loop returns a Reason
  closing --> closed: handler returned within StreamGrace
  closing --> leaked: StreamGrace passed, awaitHandler hijacks and closes
  closed --> [*]
  leaked --> [*]
```

*Figure: every stream ends with a reason, and a handler that ignores the end costs its connection and keeps its slots.*

The loop ends with one reason. The client is told with a final `event: close` and `data: {"reason": ...}` when it can still hear; for `client_gone` and `write_timeout` nothing is written.

| Reason | Cause |
|---|---|
| `completed` | The handler returned without error |
| `handler_failed` | The handler returned an error or panicked |
| `slow_reader` | More events waited than `buffer-events` |
| `write_timeout` | One write took longer than `write-timeout-ms` |
| `client_gone` | The client closed the connection |
| `idle` | `idle-ms` passed with no `Send` and no `Touch` |
| `identity_revoked` | The credential is no longer accepted, or is another caller's |
| `organization_unavailable` | The Organization is gone, not here or not active |
| `access_revoked` | The `Authorizer` denies what it allowed at accept |
| `unverified` | The caller could not be checked again for too long |
| `shutdown` | The server is shutting down |

### Re-check

```mermaid
%% alt: At each tick the stream ends when idle, checks the credential then the Organization then the authorization when recheck-ms has passed, and sends a heartbeat when quiet.
sequenceDiagram
  participant P as pacer
  participant R as streamRun
  participant A as Authenticator
  participant O as Organizations
  participant Z as Authorizer
  P->>R: tick every heartbeat-ms
  R->>R: idle-ms passed with no Send or Touch
  R->>A: Authenticate(request headers)
  R->>O: Organization(slug)
  R->>Z: Authorize
  R->>R: verify counts failures to ask
  R-->>R: heartbeat comment when quiet
```

*Figure: the questions asked at accept are asked again in the same order, and a failure to ask is counted and not treated as a denial.*

An answer of "no" ends the stream with the matching reason. A failure to ask (the identity service is down) is logged and counted. `verify` closes the stream with `unverified` after `StreamRecheckFailures` consecutive unmade checks (default 3). It also closes it when `StreamUnverifiedMax` (default 5 minutes) has passed since the last successful check. The client may reconnect at once; the new stream is checked at accept.

### Back-pressure

`Send` writes a frame to a channel of `buffer-events` frames and never waits. When the channel is full it cancels the stream with `slow_reader` and returns `ErrSlowReader`. The loop writes each frame with a write deadline of `write-timeout-ms` taken in real time; a write that exceeds it ends the stream with `write_timeout`.

### Shutdown

`Shutdown` closes the `drain` channel. Each open stream writes `retry: <ms>`, `event: reconnect` and `data: {"reason":"shutdown","retry_ms":<ms>}` and closes with `shutdown`. A stream that arrives while draining is refused. `Shutdown` then waits for requests in flight until the context ends and closes what is left.

### The other direction

A stream carries events from the server. A client that has something to say sends it as an ordinary operation. That is a `POST` that carries the session id from the first event and an `Idempotency-Key`, with the contract, rate limits and ledger entry of any other operation. The module routes it to the stream's handler, which calls `Touch` so the session is not idle.

## Data model

None. A stream has no table. The records of its life, `open` and `close`, go to the `Auditor` hook, which logs by default; they are not in the ledger. A change made through `StreamCall.Work` writes one `api.call` entry of the Organization's ledger in its own transaction.

## Failure modes

| Situation | What happens | Reason or error | Test |
|---|---|---|---|
| The caller is over a cap | Refused at accept | `rate_limited` with `Retry-After` | `TestACapOnStreamsRefusesTheOneOverIt` |
| The client does not read | The stream is closed, memory stays bounded | `slow_reader` | `TestAReaderThatDoesNotReadIsDisconnectedAndMemoryStaysBounded` |
| The client leaves | Handler canceled, slots released | `client_gone` | `TestAClientThatLeavesEndsTheStreamAndItsHandler` |
| The handler sends nothing and never calls `Touch` | The stream ends | `idle` | `TestAQuietStreamGetsHeartbeatsAndAnIdleOneEnds` |
| `Touch` is called | The idle time starts again | none | `TestATouchKeepsAStreamFromBeingIdle` |
| The credential is revoked | The stream ends | `identity_revoked` | `TestAnIdentityRevokedMidStreamEndsTheStream` |
| The Organization is suspended | The stream ends | `organization_unavailable` | `TestASuspendedOrganizationEndsItsStreams` |
| The identity service is down | The stream goes on until the bounds of STREAM-2 | `unverified` | `TestAStreamThatCannotBeCheckedAgainFewTimesInARowGoesOnAndOneThatKeepsFailingIsClosedAsUnverified` |
| The handler ignores the end | Counted, logged, connection closed | leak | `TestAHandlerThatIgnoresTheEndOfItsStreamKeepsItsSlotsAndIsCountedAsALeak` |
| The server shuts down | Reconnect event, then close | `shutdown` | `TestShutdownTellsEveryStreamToReconnectAndRefusesNewOnes` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Declared per stream | `events`, `heartbeat-ms`, `idle-ms`, `recheck-ms`, `write-timeout-ms`, `buffer-events`, `max-event-bytes`, `reconnect-ms`, all required | `contract.StreamSpec` |
| Lint bounds | `heartbeat-ms` at least 1; `idle-ms` above `heartbeat-ms`; `recheck-ms` at least `heartbeat-ms`; `write-timeout-ms` and `reconnect-ms` at least 1; `buffer-events` 1 to 10,000; `max-event-bytes` 1 to 1,048,576 | `lint_body.go`, `streamLimits` |
| Values of `watch` | 15,000; 300,000; 30,000; 10,000; 64; 4,096; 2,000 in the order above | `modules/ping/contract.yaml` |
| Streams open | 8 for a caller, 64 for an Organization | `DefaultBuckets` |
| Grace for a handler that ignores the end | 5 s | `Config.StreamGrace` |
| Consecutive unmade re-checks | 3 | `Config.StreamRecheckFailures` |
| Longest time without a successful re-check | 5 minutes | `Config.StreamUnverifiedMax` |
| Class time | 5 s, the time to accept | `core.yaml`, class `stream` |

## Trade-offs

**Re-check at the heartbeat, not on a timer of its own.**
- *Rejected:* a second timer per stream.
- *Why:* one pacer wakes the loop, and the loop decides what is due; the re-check, the idle check and the heartbeat share one clock.
- *Cost accepted:* a re-check runs at the first tick after `recheck-ms`, so its period is `recheck-ms` rounded up to `heartbeat-ms`.

**An unmade re-check does not end the stream.**
- *Rejected:* closing every stream when the identity service is down.
- *Why:* the stream was allowed when it opened, and an outage must not disconnect every session.
- *Cost accepted:* a revoked caller can stay connected for up to five minutes while the identity service is down, which `StreamUnverifiedMax` bounds.

**Slots held until the handler returns.**
- *Rejected:* releasing the slots when the connection ends.
- *Why:* a handler that ignores the end of its stream still occupies what it was counted for.
- *Cost accepted:* a leaking handler keeps its caller's slot for as long as it runs.

## Verification

| Test file | Holds |
|---|---|
| `kernel/api/stream_test.go` | STREAM-1, STREAM-3, STREAM-7, STREAM-8, STREAM-9, STREAM-11 and the heartbeat, idle and cap behavior |
| `kernel/api/stream_bound_test.go` | STREAM-2, STREAM-4 |
| `kernel/api/stream_leak_test.go` | STREAM-6 |
| `kernel/api/slots_test.go` | STREAM-5 |
| `kernel/api/orgwall_test.go` | STREAM-10 |
| `modules/ping/watch_test.go` | The example stream |
| `cmd/server/serve_test.go` | STREAM-7 against the real server |

The tests run the clock and the pause of the server under their own control (`Config.Clock`, `Config.Pause`), so none depends on how long anything takes. The throughput of a stream and the memory of many streams are not tested.

## Known limits

- The default limiter caps streams in the memory of one server; with several servers the caps are per server. A limiter that does not implement `StreamLimiter` puts no cap on streams.
- A stream is counted against the server-wide `MaxInFlight` for as long as it is open.
- Only server-sent events are built. A WebSocket transport and a full-duplex streaming `POST` are not.
- The opening and the closing of a stream are not entries of the ledger; only the `Auditor` hook sees them. The close record is made with the context of the request, which is already done when the client has left.
- A stream ended because its caller lost access to the Organization is not recorded as a denial.
