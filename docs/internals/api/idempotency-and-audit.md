---
title: "Idempotency and audit: internals"
level: internals
status: exists
question: "How does a key make a request run once, and how does a change leave its entry?"
---

# Idempotency and audit: internals

**Question.** How does a key make a request run once, and how does a change leave its entry?

**Up:** [API framework](../../architecture/api/index.md)  
**Down:** [Limits and cursors](limits-and-cursors.md) · [API contract](../../reference/api-contract.md)

An **idempotency key** is a value the caller sends in the header `Idempotency-Key` so that repeating a request does not repeat its effect. The invariant of this page: a key holds an answer if and only if the effect it names committed.

## Code map

| What | Where |
|---|---|
| Claim, replay, store | `pipe.withKey`, `pipe.runAndStore`, `pipe.replay` in `kernel/api/exec.go` |
| Fingerprint | `pipe.fingerprint`, `fingerprintQuery`, `hashParts` in `exec.go`, `hash.go` |
| Sealed answer | `storedAnswer` in `exec.go`; `crypt.Service.Seal` and `Open` |
| Queries | `ClaimKey`, `GetKey`, `CompleteKey`, `PurgeExpiredKeys` in `kernel/api/queries/idempotency.sql` |
| Table | `kernel.idempotency_keys` in `kernel/data/migrations/0017_idempotency_keys.sql` |
| Purge | `RegisterJobs`, `PurgeExpiredKeys` in `kernel/api/purge.go` |
| Entry of a change | `door.Org` in `kernel/api/internal/door/door.go`; `entry.Recorder.EndCall` |
| Global work | `api.CallPlatform`, `door.Global`, `admin.Global` |
| Denials | `denials` in `kernel/api/denials.go` |
| Hook | `Auditor`, `AuditRecord`, `LogAuditor` in `hooks.go` |

## Algorithm

### Key

The header must match `^[A-Za-z0-9._~-]+$` and be 8 to 128 characters long, or the request is `invalid_request`. An operation that declares `required` is `invalid_request` without the header, before its handler runs. Only an Organization operation that declares `x-launchway-idempotency` as `optional` or `required` takes a key; the lint refuses the header on any other route and refuses a `POST` or `PATCH` Organization route that takes none.

The **fingerprint** of a request is `sha256` over the operation id, the sorted path parameters, the sorted query and the raw body, joined by `NUL` bytes. A key belongs to the pair of caller (`Principal.ID`, stored as `principal_ref`) and Organization, so two callers may use the same text.

### Claim, run, store

```mermaid
%% alt: A request claims its key, runs the handler, stores the sealed answer, writes the entry of the call and commits; a request that finds the key held opens the answer and replays.
sequenceDiagram
  participant R as request
  participant K as kernel.idempotency_keys
  participant H as handler
  participant L as kernel.record_entries
  R->>K: ClaimKey (insert, status 0)
  alt claimed
    R->>H: run
    H-->>R: value (checked against the contract)
    R->>K: CompleteKey (status, sealed answer)
    R->>L: EndCall (one api.call entry)
    R->>R: COMMIT
  else held
    R->>K: GetKey
    K-->>R: row
    R-->>R: same operation, then open the answer: same fingerprint replays; else idempotency_key_reuse
  end
```

*Figure: the claim, the answer and the entry of the call are statements of the one transaction that carries the effect.*

1. `ClaimKey` inserts the row `(org_id, id, principal_ref, idem_key, operation, status 0, expires_at)`. On a conflict with the unique `(org_id, principal_ref, idem_key)` it takes over the existing row only when that row has expired, and clears its answer; otherwise it returns no row.
2. A returned row means the request holds the key. `runAndStore` calls the handler, seals the fingerprint with the body, `ETag` and `Location` as one value under the Organization's key, with the row's id as the row, and `CompleteKey` stores it with the status.
3. No row means the key is held. `GetKey` reads the row if it has not expired. A different operation is `idempotency_key_reuse` without opening anything. Otherwise the answer is opened, and a different fingerprint, compared in constant time, is `idempotency_key_reuse`. A status of 0 or no answer is `internal_error`, because a held row with no answer cannot be committed.
4. A replay answers with the stored status, body, `ETag` and `Location` and the header `Idempotency-Replayed: true`. It does not call the handler, and `door.Org` writes no entry for it.

### What is stored, and its class

Every column of `kernel.idempotency_keys` declares its class in a comment, and the table is as strict as its strictest column.

| Column | Class | Why |
|---|---|---|
| `org_id`, `id` | operational | The scope and the row |
| `principal_ref` | personal, a reference, kept 1 day | The id the identity part gives the caller; never a name or an address |
| `idem_key` | operational | A token the caller makes up to name a retry |
| `operation`, `status` | operational | From the contract and the answer's status |
| `answer_sealed` | customer content, sealed, kept 1 day | The fingerprint of the request and the body, `ETag` and `Location` of its answer |
| `created_at`, `expires_at` | operational | The life of the key |

The table is `personal`. Nothing the caller sent or was answered is stored in the clear: the answer and the fingerprint are one sealed value, so destroying the Organization's keys makes them unreadable before any row is removed. A server that serves an operation that takes a key needs `Config.Crypt`, or it does not start.

### Concurrent keys

```mermaid
%% alt: A second request with the same key waits on the unique index until the first transaction commits, then replays its answer; if the first rolls back, the second claims the key and runs.
sequenceDiagram
  participant R1 as request 1
  participant DB as kernel.idempotency_keys
  participant R2 as request 2
  R1->>DB: ClaimKey (row inserted, uncommitted)
  R2->>DB: ClaimKey (waits on the unique index)
  R1->>R1: handler runs
  alt first commits
    R1->>DB: COMMIT
    DB-->>R2: no row returned
    R2->>DB: GetKey
    DB-->>R2: answer of request 1
    R2-->>R2: replay
  else first fails
    R1->>DB: ROLLBACK
    DB-->>R2: row returned
    R2->>R2: handler runs
  end
```

*Figure: the unique index makes the second request wait; the outcome of the first decides whether the second replays or runs.*

PostgreSQL makes the second `INSERT ... ON CONFLICT` wait for the first transaction to end. If the wait outlasts the lock time of the data layer, the second request is answered `unavailable` and may be retried with the same key.

### Failure leaves the key free

A request that fails after its claim, whether the handler returned an error, the response did not fit the contract, the entry of the call was refused, or the connection ended, rolls back its transaction, and the claim goes with it. The caller may retry with the same key and the effect happens once.

### Expiry and purge

A key lives for `IdempotencyTTL` (24 hours). `GetKey` does not return an expired row, and `ClaimKey` takes over an expired row, so an expired key never replays and never blocks. Rows are removed by a job and by the deletion of the Organization, never by a request:

- `RegisterJobs` registers the job kind `api.idempotency_purge` as a schedule of each Organization, every `DefaultPurgeEvery` (5 minutes) unless the wiring says otherwise.
- The first claim of a key in an Organization subscribes it, in the transaction of the claim (`Config.Jobs`). An Organization that never uses a key has no schedule.
- Each run deletes at most `purgeBatch` (200) expired rows of its Organization, oldest first, with `FOR UPDATE SKIP LOCKED`, so it never waits for a request. The job server runs it as the system actor.
- The table is walled and has the scope column, so the sweep of a deleted Organization removes its rows with the rest; the API part needs no participant of its own.

### Entry of a change

The door puts the caller (`entry.WithActor`) and the call (`entry.WithCall`: operation, method and request id) in the context before it opens the transaction. `door.Org` begins the unit of work of the route's module (`work.Begin`) and runs a closure with it, which returns whether it only replayed a stored answer. When the closure returns, the door closes the unit and checks it (`work.End.Check`): the check refuses a change with no entry of the work's own outside the bookkeeping tables, and says whether the transaction changed something. When the route can change something, the check found a change and the call was not a replay, `door.Org` ends the call with exactly one `EndCall` before it commits. A refused entry fails the transaction, so a change exists if and only if its entry does.

A change is an entry the work wrote or a row of a bookkeeping table, the answer stored under a key included. A read, work that changed nothing, a replay, a refused change, and a change that returned an error write no entry. Work done through `StreamCall.Work` is checked the same way. Global work goes through `Call.Platform`, which calls the recorded door of the tenancy part, `admin.Global`, with the kind `api.<operation in snake case>`; that door writes one entry of the installation's trail in the transaction of the work.

The hook `Auditor.Record` is a feed for logs and metrics, not the record. It is called after the answer is written, for each request whose method can change something, with `succeeded`, `rejected` or `failed`; its default, `LogAuditor`, writes to the log.

### Denials

A caller refused an operation inside an Organization that exists is answered `not_found`, as if the Organization did not exist. The refusal is put on a queue without waiting, so the request does the same work either way, and a task of the server records it in a transaction of its own. The transaction is opened through `admin.Operate`, the kernel's own door that may write to a suspended Organization, so a denial in a suspended Organization is recorded; only the API part's door calls it (rule `global-work`), and it runs only the Recorder's insert:

- The first `DeniedIndividually` (20) denials of one caller, operation and Organization in a minute are each an `api.denied` entry, in the caller's name and the request's.
- The rest of that minute are counted, and the count is one `api.denied_count` entry (facts `count`, `from`, `until`) written when the minute is over, or when the server stops.

The limits of this record:

- The windows are kept in the memory of each server: with several servers, each records its own first 20.
- A full queue (1,024 denials) or a full table of windows (100,000) drops a denial, and the `Metrics` hook says so (`dropped`).
- A crash, or any end without stopping, loses the counts the server holds.
- A denial or a count that is dropped, or that the Recorder refuses, is counted (`Metrics`: `dropped`, `failed`) and reported in one error log line a minute with the numbers and the last refusal, not one line a denial.
- Five kinds of denial are not recorded: of callers who are not authenticated, of Organizations that do not exist, of Organizations being deleted or deleted (`gone`: their ledger takes no entry), on global routes, and the revocation of a stream whose caller lost access.

## State machine

```mermaid
%% alt: A key is absent, claimed within a transaction, held with an answer once committed, and absent again after expiry and purge.
stateDiagram-v2
  [*] --> absent
  absent --> claimed: ClaimKey inserts
  claimed --> absent: ROLLBACK
  claimed --> held: CompleteKey and COMMIT
  held --> held: GetKey replays
  held --> expired: expires_at passes
  expired --> claimed: ClaimKey takes over the row
  expired --> absent: PurgeExpiredKeys
```

*Figure: a key is visible to other transactions only as `held` or `expired`; `claimed` exists inside one uncommitted transaction.*

## Transactions and locks

- The claim, the handler's statements, `CompleteKey` and the entry of the call are in one transaction, the one `door.Org` opens. Rollback of any removes all.
- The only lock is the one an `INSERT ... ON CONFLICT` takes on the conflicting index entry. It is released with the first transaction.
- The purge job takes row locks with `SKIP LOCKED` in the transaction of one run, for one Organization, and holds none across Organizations.
- The queries are bound to the Organization by the wall; a request of another Organization cannot see or take the row.

## Concurrent cases

| Case | Outcome | Test |
|---|---|---|
| Eight requests, one key, one body | One handler run, seven replays, identical answers | `TestRequestsWithTheSameKeyAtTheSameTimeDoTheWorkOnce` |
| Six requests, one key, two bodies | One handler run; the rest are `idempotency_key_reuse` or replays | `TestConflictingRequestsWithTheSameKeyAtTheSameTimeLetOneWin` |
| Failure after the claim | The key is free | `TestAFailedRequestLeavesTheKeyFree` |
| Same key, another body or route | `idempotency_key_reuse` | `TestTheSameKeyWithAnotherBodyOrAnotherRouteIsRefused` |
| Same key, another caller or Organization | A separate key | `TestAKeyBelongsToTheCallerAndTheOrganization` |
| Key past its life | Does not replay; the next claim takes its row | `TestAnExpiredKeyNeverReplaysAndTheNextClaimTakesItsRow` |
| Purge and requests | Removal is by the job only, never by a request | `TestExpiredKeysAreRemovedByTheJobAndNeverByARequest` |
| First key of an Organization | Starts its purge schedule once | `TestTheFirstKeyOfAnOrganizationStartsItsPurgeSchedule` |
| The stored answer | Sealed; no column holds it in the clear | `TestTheStoredAnswerOfAKeyIsSealed` |
| Deleted Organization | No key is left | `TestADeletedOrganizationKeepsNoIdempotencyKey` |
| Wrong key text | `invalid_request` | `TestAKeyThatIsNotAKeyIsRefused` |
| Replay | The answer comes back with the stored values | `TestAReplayedKeyReturnsTheFirstAnswerAndDoesTheWorkOnce` |
| Queries and the wall | The queries stay inside their Organization | `TestTheWallSuitePassesTheIdempotencyKeys` |
| Denials | The first 20 a minute one by one, then a count | `TestTheFirstDenialsOfAMinuteAreRecordedAndTheRestCounted` |

## Complexity and scale

- A claim and a replay are one indexed statement each, on `(org_id, principal_ref, idem_key)`. A replay also opens one sealed value with the Organization's key, which the key service holds in memory.
- The stored answer is the response body with its fingerprint and headers, sealed; the sealed value may hold at most `crypt.MaxPlaintext` (4 MiB).
- The table holds one row for each keyed change of the last 24 hours, plus expired rows the purge has not reached. Each Organization that uses keys has its own purge job, which removes at most 200 rows a run, every 5 minutes; a larger backlog takes several runs.
- `idempotency_keys_org_id_expires_at_idx` serves the purge's scan by expiry.

## Constants

| Name | Value | File |
|---|---|---|
| `IdempotencyTTL` | 24 hours | `exec.go` |
| Key length | 8 to 128 | migration check and contract |
| `purgeBatch` | 200 | `purge.go` |
| `DefaultPurgeEvery` | 5 minutes | `purge.go` |
| `DeniedIndividually` | 20 a minute | `denials.go` |
| Denial queue, windows | 1,024 and 100,000 | `denials.go` |

## Errors

| Code | When |
|---|---|
| `invalid_request` | The key does not match the pattern or length |
| `idempotency_key_reuse` | The key is held for another operation or fingerprint |
| `unavailable` | The claim waited and ran out of lock time |
| `internal_error` | A held row has no answer, or the entry of the call was refused |

## Tests

`kernel/api/idempotency_test.go`, `purge_test.go`, `wall_test.go`, `orgwall_test.go`, `denials_test.go`, `caller_test.go`, `deleted_test.go` and `kernel/api/internal/door/door_test.go` hold everything above against PostgreSQL, with the in-memory recorder `Memory` of `internal/testlib/recordtest` as the recorder. The invariant is held by `TestRequestsWithTheSameKeyAtTheSameTimeDoTheWorkOnce` and `TestAFailedRequestLeavesTheKeyFree`; the entry of a change by `TestEveryChangeHasItsEntryInTheSameTransactionAndNothingElseDoes`, `TestAChangeWhoseEntryIsRefusedIsNotCommitted` and `TestOrgEndsTheCallInItsTransactionAndOnlyThen`.
