---
title: "Limits and cursors: internals"
level: internals
status: exists
question: "How are rates, load and list positions bounded, in code?"
---

# Limits and cursors: internals

**Question.** How are rates, load and list positions bounded, in code?

**Up:** [API framework](../../architecture/api/index.md)  
**Down:** [Contract checks](contract-checks.md) · [Limits](../../reference/limits.md)

## Code map

| What | Where |
|---|---|
| `RateLimiter`, `StreamLimiter`, `RateKey`, `RateDecision` | `kernel/api/hooks.go` |
| Default limiter: `NewTokenBucket`, `DefaultBuckets`, `BucketConfig` | `kernel/api/limiter.go` |
| Caps on requests in flight: `flight` | `kernel/api/pressure.go` |
| Client address: `forwarded.Network.Client`, `addressOfPeer` | `kernel/forwarded/forwarded.go`, `kernel/api/pressure.go` |
| Cursors: `CursorCodec`, `Call.Page`, `Paginate`, `PageRequest` | `kernel/api/cursor.go` |
| ETags: `ETagOf`, `Call.CheckIfMatch`, `matchesETag` | `kernel/api/etag.go` |
| Page parameters of the contract | `x-launchway-list` in `kernel/api/contract/lint_body.go` |

## Algorithm

### Rate limiter

The default limiter implements the generic cell rate algorithm. For each key it stores one time, the theoretical arrival time `tat`. A key has a rate `PerSecond` and a burst `Burst`, from which `interval = 1 s / PerSecond` and `window = interval x Burst`.

For a call at time `now`:

1. `tat` is the stored time when it is in the future, else `now`.
2. `next = tat + interval`.
3. If `next - now > window`, the call is refused with `RetryAfter = next - now - window`.
4. Otherwise, unless the call is a `Peek`, the key's time becomes `next`.

A key whose time has passed is the same as a key never seen, so forgetting it changes nothing. A `Peek` computes the same answer and stores nothing; the pipeline peeks the refused-credential counts before it calls the `Authenticator`, then counts them only when the credential is refused.

#### Keys

`RateKey` selects one of five tables, each its own set of 64 shards chosen by FNV-1a of the key text, each shard with its own mutex, a map and a list in order of use.

| Table | Key text | Bucket | Rate per second | Burst |
|---|---|---|---|---|
| Refused credential | address and credential fingerprint | `AuthFailure` | 0.5 | 10 |
| Refused address | address | `AuthFailureAddress` | 20 | 500 |
| Address | address | `Address` | 100 | 200 |
| Organization | Organization id | `Organization` | 200 | 400 |
| Caller | `Principal.ID` | `Caller` | 50 | 100 |

A bucket with a rate or a burst of zero allows everything. The address of an IPv6 client is its `/64`.

#### Bounded memory

Each shard holds at most `perMax = ceil(MaxKeys / 64)` keys, which with the default `MaxKeys` of 100,000 is 1,563 for each shard and 100,032 for each kind. When a shard is full and a key that is not known arrives, `makeRoom` looks at the `evictLooks` (8) least recently used keys. The first that owes nothing is forgotten. A key that still owes time is moved to the back. If none owes nothing, the new key is refused with `RetryAfter = min(max(wait, interval), window)`, where `wait` is the shortest time any looked-at key still owes.

Two consequences hold and are tested. A key that was never seen is allowed by a `Peek` whatever the table holds. A full table of one kind never touches another kind.

#### Counted work

`tokenBucket.Work` returns the number of map and list steps of all calls, and `Size` returns the number of keys. The tests assert that `Work` grows by a bounded amount per call whatever `Size` is, and that `Size` never passes the bound.

#### Streams

`AcquireStream` is the interface `StreamLimiter`. It counts open streams in a map by key, for the caller and for the Organization, refuses past `StreamsPerCaller` (8) or `StreamsPerOrganization` (64), and returns a function that gives the slot back once. A cap of zero is no cap.

### Caps on requests in flight

`flight.enter(org)` is a counter under one mutex with a global and a per-Organization cap. It never waits: past a cap it returns false and the request is answered `unavailable` with `Retry-After: 1`. The returned release is wrapped by `flight.once`, so it can be called from any path and counts once. Routes with `Auth: none` are counted apart, after their body is read (health, readiness and the contract are not).

### Client address

`forwarded.Network.Client` returns the peer address of the connection. When the peer is in the first proxy of `Config.TrustedProxies`, it reads `X-Forwarded-For` from the right, reads past one entry for each further proxy when it is in that proxy's networks, and takes the next, whatever it is. A hop that is not an address ends the walk at the peer. IPv6 is cut to its `/64`. An invalid peer is `unknown`.

### Cursors

```mermaid
%% alt: A list request decodes its cursor against its scope, fetches one more row than the page, and encodes a new cursor from the last row of the page.
sequenceDiagram
  participant C as client
  participant H as list handler
  participant K as CursorCodec
  participant Q as query
  C->>H: GET list?limit=50&cursor=T
  H->>K: Call.Page: Decode(scope, T)
  K-->>H: position or invalid_cursor
  H->>Q: ORDER BY sort keys, id, after position, LIMIT Fetch()
  Q-->>H: up to limit+1 rows
  H->>K: Paginate: Encode(scope, last row of page)
  K-->>H: next cursor, or nil on the last page
  H-->>C: items, next_cursor
```

*Figure: a cursor is decoded and verified before the query, and the next one is made from the last row of the page.*

A cursor is `base64url(payload) "." base64url(signature)`. The payload is JSON `{"p": [position...], "t": issued Unix seconds}`. The signature is an HMAC-SHA256 made with the first configured key, over `launchway-cursor-v2`, the operation id, the Organization, the path parameters (every one of the route, sorted), the sort, the filter and the payload, each followed by a zero byte. `Decode` accepts a signature made by any configured key, requires a non-empty position, and refuses a cursor older than `CursorTTL` or more than a minute in the future. Any failure is `ErrCursor`, which `Call.Page` turns into `invalid_cursor`.

`Call.Page` takes `limit` (default `default-limit`), `sort` (default `default-sort`) and the cursor. The filter is every query parameter except `limit`, `cursor` and `sort`, so a changed filter or sort needs a new walk. `Paginate` returns the page and a cursor for the position of its last row, or nil when the query returned no more than `limit` rows.

### ETags

`ETagOf(parts...)` is `"` + the first 32 hexadecimal digits of the SHA-256 of the parts + `"`. `CheckIfMatch(current)` accepts `*` or any listed tag with the current value, strong or weak (`W/"..."`, which a proxy that transforms an answer makes of a tag); a missing header passes, because the operation's `x-launchway-concurrency: etag` already refused it with `precondition_required` before the handler. A `GET` that sets an ETag is answered `304` when `If-None-Match` matches the same way.

## State machine

A rate-limiter key has three states. A refused call changes none.

```mermaid
%% alt: A key is unknown until a call admits it, owes time while its time is in the future, is idle once that time passes, and is forgotten only when idle.
stateDiagram-v2
  [*] --> unknown
  unknown --> owing: Allow admits it
  owing --> owing: Allow admits it again
  owing --> idle: time passes
  idle --> owing: Allow admits it
  idle --> unknown: makeRoom forgets it
```

*Figure: only an idle key is ever forgotten, so forgetting never returns a burst.*

## Transactions and locks

- The limiter holds one mutex for each of its 320 shards. A call locks one shard.
- `AcquireStream` and its release lock one mutex of the limiter for the map of open streams.
- `flight` holds one mutex.
- None of these hold a lock while calling anything else. The cursor codec has no state.

## Concurrent cases

| Case | Outcome | Test |
|---|---|---|
| Many callers of one Organization | They share the Organization's bucket; each has its own | `TestTheBucketOfAnOrganizationIsSharedByItsCallersAndSeparateFromTheirs` |
| A burst, then the rate | A burst is allowed, then one per interval; the refusal says when to come back | `TestTheTokenBucketGivesABurstThenARateAndSaysWhenToComeBack` |
| A full table of one kind | Another kind is untouched | `TestAFullTableOfOneKindDoesNotTouchAnother` |
| A key never seen on a full table | Not made to wait | `TestAKeyThatWasNeverSeenIsNeverMadeToWaitForOthersWhateverTheKind` |
| Streams per caller and Organization | Counted and given back | `TestStreamsAreCountedPerCallerAndPerOrganizationAndGivenBack` |
| Refused credentials with full tables | Never left uncounted | `TestRefusedCredentialsAreNeverLeftUncountedWhenTheTablesAreFull` |
| Requests past the caps | Shed at once | `TestTheServerShedsRequestsPastTheCapsInsteadOfQueueingThem` |
| Forwarded header | Trusted only from a trusted proxy, read from the right | `TestTheForwardedHeaderIsBelievedOnlyFromATrustedProxyAndReadFromTheRight` |

## Complexity and scale

- A limiter call is O(1): a map lookup and at most `evictLooks` list steps. `TestACallCostsABoundedNumberOfStepsHoweverManyKeysAreTracked` asserts the bound.
- Memory is at most 5 tables of 100,032 keys with the default `MaxKeys`. `BenchmarkTheLimiterAtAMillionKeys` fills the tables from a million keys and times a call (`make bench-api`); no figure is committed.
- A cursor is at most as long as the contract's `cursor` parameter allows, 1024 characters, which bounds the position to what fits.
- A list walk costs one indexed query per page; `Fetch()` makes it limit + 1 rows.

## Constants

| Name | Value | File |
|---|---|---|
| `shardCount` | 64 | `limiter.go` |
| `evictLooks` | 8 | `limiter.go` |
| `MaxKeys` | 100,000 | `limiter.go` |
| `StreamsPerCaller`, `StreamsPerOrganization` | 8, 64 | `limiter.go` |
| `CursorTTL` | 24 hours | `cursor.go` |
| `minCursorKey` | 32 bytes | `cursor.go` |
| Clock skew allowed on a cursor | 1 minute | `cursor.go` |
| `MaxInFlight`, `MaxInFlightPerOrganization` | 4096, 256 | `server.go` |
| List page size | at most 200 | `lint_body.go` |

## Errors

| Code | When |
|---|---|
| `rate_limited` | A limiter refuses; has `Retry-After` of the whole seconds to wait plus one |
| `unavailable` | A cap on requests in flight is reached |
| `invalid_cursor` | The cursor fails its signature, scope or age |
| `invalid_request` | `limit` or `sort` fails the contract's schema |
| `precondition_required`, `precondition_failed` | `If-Match` missing or stale |

## Tests

`kernel/api/limiter_test.go`, `limiter_bench_test.go`, `pressure_test.go`, `cursor_test.go`, `page_test.go` and `pipeline_test.go` hold everything above. Cursor tests: `TestTheCursorCodecRefusesWeakKeysAndRotatesKeys`, `TestATamperedOrExpiredCursorIsRefused`, `TestAListIsReadPageByPageWithNoRowSkippedOrRepeated`, `TestASortAndAFilterAreHonouredAndBoundIntoTheCursor`, `TestThePageSizeAndTheSortAreBoundedByTheContract`.
