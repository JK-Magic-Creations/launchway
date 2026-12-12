---
title: "Idempotency and audit: internals"
level: internals
status: in-development
branch: api
question: "How does a key make a request run once, and how does a change leave its record?"
---

# Idempotency and audit: internals

**Question.** How does a key make a request run once, and how does a change leave its record?

**Up:** [API framework](../../architecture/api/index.md)  
**Down:** [Limits and cursors](limits-and-cursors.md) · [API contract](../../reference/api-contract.md)

An **idempotency key** is a value the caller sends in the header `Idempotency-Key` so that repeating a request does not repeat its effect. The invariant of this page: a key holds an answer if and only if the effect it names committed.

## Code map

| What | Where |
|---|---|
| Claim, replay, store | `pipe.withKey`, `pipe.runAndStore`, `pipe.replay` in `kernel/api/exec.go` |
| Fingerprint | `pipe.fingerprint`, `fingerprintQuery`, `hashParts` in `exec.go`, `hash.go` |
| Queries | `ClaimKey`, `GetKey`, `CompleteKey`, `PurgeExpiredKeys` in `kernel/api/queries/idempotency.sql` |
| Table | `kernel.idempotency_keys` in `kernel/data/migrations/0005_idempotency_keys.sql` |
| Purge | `Server.startPurge`, `purgePass`, `purgeOrganization` in `kernel/api/purge.go` |
| Audit row | `door.Org`, `InsertRequestAudit` in `kernel/api/internal/door/door.go`, `queries/audit.sql` |
| Audit columns | `kernel/data/migrations/0006_audit_outbox_requests.sql` |
| Global work | `Call.Platform`, `admin.PlatformWork` |
| Hook | `Auditor`, `AuditRecord`, `LogAuditor` in `hooks.go` |

## Algorithm

### Key

The header must match `^[A-Za-z0-9._~-]+$` and be 8 to 128 characters long, or the request is `invalid_request`. Only an Organization operation that declares `x-launchway-idempotency` as `optional` or `required` takes a key; the lint refuses the header on any other route and refuses a `POST` or `PATCH` Organization route that takes none.

The **fingerprint** of a request is `sha256` over the operation id, the sorted path parameters, the sorted query and the raw body, joined by `NUL` bytes. A key belongs to the pair of caller (`Principal.ID`) and Organization, so two callers may use the same text.

### Claim, run, store

```mermaid
%% alt: A request claims its key, runs the handler, stores the answer, writes the audit row and commits; a request that finds the key held replays.
sequenceDiagram
  participant R as request
  participant K as kernel.idempotency_keys
  participant H as handler
  participant A as kernel.audit_outbox
  R->>K: ClaimKey (insert, status 0)
  alt claimed
    R->>H: run
    H-->>R: value (checked against the contract)
    R->>K: CompleteKey (status, body, etag, location)
    R->>A: InsertRequestAudit
    R->>R: COMMIT
  else held
    R->>K: GetKey
    K-->>R: row
    R-->>R: same operation and fingerprint: replay; else idempotency_key_reuse
  end
```

*Figure: the claim, the answer and the audit row are statements of the one transaction that carries the effect.*

1. `ClaimKey` inserts the row `(org_id, id, principal, idem_key, operation, request_hash, status 0, expires_at)`. On a conflict with the unique `(org_id, principal, idem_key)` it takes over the existing row only when that row has expired; otherwise it returns no row.
2. A returned row means the request holds the key. `runAndStore` calls the handler, and `CompleteKey` stores the status, body, `ETag` and `Location`.
3. No row means the key is held. `GetKey` reads the row if it has not expired. A different operation or fingerprint is `idempotency_key_reuse`. A status of 0 is `internal_error`, because a held row with no answer cannot be committed.
4. A replay answers with the stored status, body, `ETag` and `Location` and the header `Idempotency-Replayed: true`. It does not call the handler, and `door.Org` writes no audit row for it.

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

A request that fails after its claim, whether the handler returned an error, the response did not fit the contract, or the connection ended, rolls back its transaction, and the claim goes with it. The caller may retry with the same key and the effect happens once.

### Expiry and purge

A key lives for `IdempotencyTTL` (24 hours). `GetKey` does not return an expired row, and `ClaimKey` takes over an expired row, so an expired key never replays and never blocks. Rows are removed only by the purge task:

- `startPurge` starts it only when `Config.Organizations` implements `OrganizationSweeper`; `CellOrganizations` does.
- Every `Config.PurgeEvery` (5 minutes by default) a pass visits at most `purgeOrgsPerPass` (500) Organizations, in pages of `purgePageSize` (50).
- For each Organization, `PurgeExpiredKeys` deletes at most `purgeBatch` (200) expired rows, oldest first, with `FOR UPDATE SKIP LOCKED`, so it never waits for a request.
- A failure is logged and the next pass tries again. The task ends with the life of the server.

### Audit record

`door.Org` runs a closure that returns `changed`. When it is true, `door.Org` inserts one row into `kernel.audit_outbox` with `InsertRequestAudit` before it commits:

| Column | Value |
|---|---|
| `id` | A new UUIDv7 |
| `recorded_at` | The server clock |
| `cell` | `Config.Cell` |
| `reason` | `api.change` |
| `subject_id` | The Organization |
| `principal` | `Principal.ID` |
| `operation` | The operation id |
| `method` | The HTTP method |
| `request` | The request id |

`changed` is true for a request that succeeded and was not a replay. It is also true for work done through `StreamCall.Work`. A read, a replay, a refused change, and a change that returned an error write no row. Global unsafe work goes through `Call.Platform`, which calls `admin.PlatformWork` with the reason `api.<operation>` and no subject, and writes its row in the transaction of that work.

The hook `Auditor.Record` is a second, separate record. It is called after the answer is written, for each request whose method can change something, with `succeeded`, `rejected` or `failed`; its default, `LogAuditor`, writes to the log. It does not replace the row, which commits with the effect.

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

- The claim, the handler's statements, `CompleteKey` and the audit insert are in one transaction, the one `door.Org` opens. Rollback of any removes all.
- The only lock is the one an `INSERT ... ON CONFLICT` takes on the conflicting index entry. It is released with the first transaction.
- The purge takes row locks with `SKIP LOCKED` in its own short transactions, one for each Organization, and holds none across Organizations.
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
| Purge and requests | Removal is by the task only, never by a request | `TestExpiredKeysAreRemovedByTheBackgroundTaskAndNeverByARequest` |
| Wrong key text | `invalid_request` | `TestAKeyThatIsNotAKeyIsRefused` |
| Replay | The answer comes back with the stored values | `TestAReplayedKeyReturnsTheFirstAnswerAndDoesTheWorkOnce` |
| Queries and the wall | The queries stay inside their Organization | `TestTheIdempotencyQueriesStayInsideTheirOrganization` |

## Complexity and scale

- A claim and a replay are one indexed statement each, on `(org_id, principal, idem_key)`.
- The stored answer is the response body, at most as large as the contract's response allows.
- The table holds one row for each keyed change of the last 24 hours, plus expired rows the purge has not reached. The purge removes at most 200 rows from 500 Organizations in each pass. That is at most 100,000 rows every 5 minutes, and a larger backlog takes several passes.
- `idempotency_keys_org_id_expires_at_idx` serves the purge's scan by expiry.

## Constants

| Name | Value | File |
|---|---|---|
| `IdempotencyTTL` | 24 hours | `exec.go` |
| Key length | 8 to 128 | migration check and contract |
| `purgeBatch` | 200 | `purge.go` |
| `purgePageSize` | 50 | `purge.go` |
| `purgeOrgsPerPass` | 500 | `purge.go` |
| `defaultPurgeEvery` | 5 minutes | `purge.go` |
| `request_hash` | 64 hexadecimal digits | migration check |

## Errors

| Code | When |
|---|---|
| `invalid_request` | The key does not match the pattern or length |
| `idempotency_key_reuse` | The key is held for another operation or fingerprint |
| `unavailable` | The claim waited and ran out of lock time |
| `internal_error` | A held row has no answer |

## Tests

`kernel/api/idempotency_test.go`, `kernel/api/purge_test.go`, `kernel/api/wall_test.go`, `kernel/api/orgwall_test.go` and `kernel/api/internal/door/door_test.go` hold everything above against PostgreSQL. The invariant is held by `TestRequestsWithTheSameKeyAtTheSameTimeDoTheWorkOnce` and `TestAFailedRequestLeavesTheKeyFree`; the audit rule by `TestEveryChangeHasItsAuditRecordInTheSameTransactionAndNothingElseDoes`.
