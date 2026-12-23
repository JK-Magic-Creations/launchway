---
title: "Blob storage mechanisms"
level: internals
status: exists
question: "How do the upload, the sealing, the sweep and the erasure of blob storage work, statement by statement?"
---

# Blob storage mechanisms

**Question.** How do the upload, the sealing, the sweep and the erasure of blob storage work, statement by statement?

**Up:** [Blob storage](../../architecture/blob/index.md)  
**Down:** [Growing objects: mechanisms](growing.md) · [Blob storage reference](../../reference/blob.md)

## Code map

| File in `kernel/blob` | Holds |
|---|---|
| `service.go`, `config.go` | `Service`, `Config`, `Holder`, the job names, `RunJob`, `tx`, `enqueue` |
| `audit.go` | The kinds of ledger entry, `DeclareKinds`, `record` |
| `kinds.go` | `KindDecl`, `DefaultKinds`, `newKinds`, `Policy` |
| `session.go`, `upload.go`, `commit.go`, `plan.go` | The upload: plan, session, part, finalize, commit |
| `layout.go`, `seal.go`, `sealkeys.go`, `clientseal.go` | The cut into parts and chunks, the sealed format, the sealer of an object, the sealer of a client |
| `digest.go` | The sealed digest of an object and its blind index |
| `read.go`, `object.go` | `Open`, `Get`, `List`, references and holds |
| `lifecycle.go` | The policy, `expireDue`, `Restore`, last use, `verifyAsserted`, `FindByContent`, platform holds, `gate` |
| `sweep.go`, `jobs.go`, `reconcile.go` | The jobs, the sweep, the recheck, the reconciliation |
| `participant.go`, `erase.go` | The participant of deletion and the erasure |
| `quota.go` | Reservation, settlement, fold, `syncLimits` |
| `storecheck.go` | The self-check of the stores |
| `queries/blob.sql` | Every statement, generated into `internal/blobdb` |

## Algorithm

### The deletion participant

1. `Refuse(ctx, scope)` runs `AnyActiveHold` through `tx` read-only. A count above zero returns `tenancy.Refused(ErrOrganizationHeld)`.
2. `Erase(ctx, e)` calls `erase`: `noteErasureBegun` runs `MarkErasing` (it changes a row only the first time); `reportOverdueErasure` reads `ErasureDue` (the deadline, and whether the fence and the deadline have passed, both compared with the database's `now()` in that statement; `MarkErasing` wrote the start with it too) and `erasedIn`, logs a warning when the deadline has passed and bytes are left, and says whether the erasure fence has passed since the erasure began (an Organization with no quota row never had a session, so it has no fence); then up to `eraseRounds` (20) calls of `eraseBatchOnce`.
3. `eraseBatchOnce` reads up to `eraseBatch` (50) sessions through `NextSessions`; when there are none, up to 50 objects through `NextObjects`. A session is ended by `cleanStore` (abort the upload, delete the key), `DeleteSessionParts` and `EraseSession`. An object is erased by deleting its key at its store, then `DeleteRefsOfObject`, `DeleteHoldsOfObject` and `EraseObject`, in one transaction through `e.InOrg`. When no session and no object is left, `erasePrefixes` deletes one page of keys, aborts one page of uploads and, at a store that keeps temporary files (`store.TemporaryRemover`, the filesystem), removes one page of them, under `<organization id>/` at every store that can list.
4. `erase` returns done when a batch finds nothing and the fence had passed before that batch began: the pass that found nothing was made after every write that began before the deletion could have landed. Before the fence it returns not done, and the sweep says it waits for `blob`. No step opens a sealed byte or asks the key service.

### The sealed format

1. The header is 48 bytes: the magic `LWB1`, the version byte (1), the log2 of the chunk size (16), a 7-byte nonce prefix derived from the object id, three zero bytes and the 32-byte key commitment.
2. The key of the object and its commitment come from `kernel/crypt`: `Service.ObjectKey` derives them with HKDF-SHA256 from the Organization's active data key and the binding (Organization, object, kind); `ObjectKeyOfVersion` does the same from the version the object row names; `DeriveObjectKey` does it from a root key a client holds. The derivation for an object whose keys are not in memory reads in a short read-only transaction of its own.
3. The commitment is compared in constant time before any chunk opens, so one object cannot be opened under two keys.
4. Each chunk is 64 KiB of plaintext plus a 16-byte tag, sealed with AES-256-GCM. The nonce is the prefix, the index of the chunk (4 bytes) and a byte that is 1 for the last chunk only. The associated data is the binding.
5. A whole read checks the stored size, the plaintext size and the end of the stream; a range read checks the chunks it touches.

### The digest of the content

1. An uploader may declare the SHA-256 of the plaintext. `CreateSession` seals it into `content_digest_sealed` of the session, bound to its table, column and row.
2. At the commit, `carryDigest` opens the digest of the session and seals it again for the object row. When the content was seen whole as one part arrived, the state is `verified`; otherwise `asserted`.
3. With a content scope, the object row also gets `content_digest_bidx`: the blind index of the scope id followed by the digest. The scope is inside the blinded value, so the same digest in two scopes gives two indexes.
4. `FindByContent` asks `BlindCandidates` for the indexes of every live key version, reads the `verified` rows that carry one of them, opens each digest and compares it with `sameDigest`.

### The lifecycle round

`lifecycleRound` runs from `sweep` unless the Organization is suspended: `flushUses` (one `TouchObjects` for the caches read since the last round), `expireDue` (`NextExpired`, then a tombstone, or a push of the end for an object a hold or a retention keeps), `verifyAsserted` (`NextAsserted`, then `VerifyObject` or `QuarantineObject`). `verifyBatch` is 5 objects, each read whole and hashed as plaintext.

## State machine

```mermaid
%% alt: State diagram of a content digest. None stays none. Asserted becomes verified when the verifier reads the same digest, or mismatch with quarantine when it does not.
stateDiagram-v2
  [*] --> none: "no digest given"
  [*] --> asserted: "uploader declared it"
  [*] --> verified: "one part, seen as it arrived"
  asserted --> verified: "VerifyObject"
  asserted --> mismatch: "QuarantineObject (quarantined_at set)"
```

*Figure: a digest is verified as a single part arrives or by `blob.verify`; a mismatch quarantines the object.*

Only what shows damage sets content apart (`damaged` in `damage.go`): bytes that do not authenticate or match, or that end early. `storeReader` turns a read cut off by the store into `store.ErrTemporary`, so it is not taken for a short object. `store.ErrNotFound` counts only when `missingIsLost` finds other bytes of the Organization at the store (other segments of the object, or other objects). A sweep runs every round whatever became of the one before it, and fails with all their errors at its end, to be tried again. `blob.release` reads a quarantined object again an hour later and then daily, and puts back one that reads right and, for an ordinary object, matches the declared digest.

## Transactions and locks

| Step | Transaction | Lock taken | Who else can hold it | Behavior when held |
|---|---|---|---|---|
| `ReserveOneSlice` | Organization, write | one slice row `FOR UPDATE SKIP LOCKED` | another reservation | takes another slice; with every slice held, looks again after short pauses (about a quarter of a second in all), then `ErrBusy` |
| `syncLimits` | Organization, repeatable read, rerun up to 5 | the totals row, by `TouchTotalsForSync` | another sync | the second fails to serialize and runs again |
| `ClaimRemoval` | Organization, write | the object row | another remover | skips it |
| `BeginDeletion` asks `Refuse` | tenancy, global | the Organization's lock, exclusive | every writer | waits for them, then asks; a writer after it sees `tenancy.ErrGone` |
| `eraseObject` | Organization, deleting door | none beyond the rows | none: the Organization is closed | none |

## Concurrent cases

```mermaid
%% alt: Sequence of a hold placed while a deletion begins. The hold request takes the Organization lock shared and commits. The deletion takes the lock exclusive, waits for it, asks Refuse, sees the hold and is refused.
sequenceDiagram
  participant H as Hold request
  participant D as BeginDeletion
  participant P as Participant
  H->>H: "PlaceHold, lock shared"
  D->>D: "lock exclusive: waits"
  H->>H: "commit"
  D->>P: "Refuse"
  P-->>D: "ErrOrganizationHeld"
  D-->>D: "rolled back: the Organization is as it was"
```

*Figure: a hold that commits before the deletion takes its lock is seen by `Refuse`; one that begins after it is refused as gone.*

An upload races an erasure the same way: a session open when the deletion begins cannot commit (`tenancy.ErrGone`), and `Erase` ends it at its store. Bytes the store accepted for it after that are found by `erasePrefixes`, which lists the prefix after the rows are gone, and again after the erasure fence, which outlasts the longest store write that began before the deletion (`TestAStoreWriteInFlightWhenTheDeletionBeginsIsErasedAfterTheFence`).

## Complexity and scale

Every statement of `queries/blob.sql` is served by an index starting with `org_id`. `TestStatementsOverTablesThatGrowAreServedByIndexes` seeds 3,000 rows of each growing table for two Organizations and fails on a sequential scan, or on a scan that discards more than a small multiple of the rows it returns. A batch is bounded: 100 candidates, 50 erased objects, 5 verified objects, 200 reconciled keys.

## Constants

| Constant | Value | Identifier |
|---|---|---|
| Header size | 48 bytes | `HeaderSize` in `layout.go` |
| Chunk size | 64 KiB | `ChunkSize` in `layout.go` |
| Key commitment | 32 bytes | `crypt.ObjectCommitLen` |
| Erase batch, rounds | 50, 20 | `eraseBatch`, `eraseRounds` in `erase.go` |
| Margin of the erasure fence | 7 minutes: `MaxStoreSkew` (a tenth of `MaxGrantTTL`, the store clock skew the self-check accepts) and `serverSkew` (1 minute) | `fenceMargin` in `config.go` |
| Verify batch | 5 | `verifyBatch` in `lifecycle.go` |
| Collect batch | 100 | `collectBatch` in `jobs.go` |
| Reconcile page | 200 keys | `reconcilePage` in `reconcile.go` |
| Busy retry for a removal | 1 minute | `busyRetry` in `jobs.go` |

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| `ErrOrganizationHeld` | `Refuse` finds an active hold. | Lifts the hold, then deletes again. |
| `ErrSuspended` | A write meets a platform hold. | Waits for the platform to lift it. |
| `ErrQuarantined` | A read meets a quarantined object. | Asks a person to decide. |
| `ErrNoAudit` | The ledger entry of a change cannot be written. | Nothing: the change did not happen; try again. |
| `crypt.ErrDestroyed` | A key of a deleted Organization is asked for. | Nothing: the content is gone. |

## Tests

| File | What it proves | Kind |
|---|---|---|
| `deletion_participant_test.go` | The sweep waits for blob, holds refuse, a hold and a deletion in either order. | Integration against PostgreSQL |
| `erasure_test.go` | Keys first, bytes before rows, the prefix emptied, a store that fails, a cell that does not list the part. | Integration |
| `inflight_test.go` | A store write that lands after the first empty listing is erased after the fence; a crash's temporary file is erased; a signed URL used after the erasure began is refused; a server whose clock is ahead does not end the erasure before the fence; `New` refuses an erasure deadline not past the fence. | Integration |
| `policy_test.go` | Lifetimes, undo, last use, verification, scope, holds, dedicated store, sealing. | Integration |
| `crossorg_test.go` | The wall, and one ledger entry for each change, in the Organization that made it. | Integration |
| `concurrency_test.go` | Syncs in parallel, slices, recheck, reconciliation by listing. | Integration |
| `plan_test.go`, `calltable*_test.go` | Index plans, the wall suite call table. | Integration |
| `seal_*_test.go` | The sealed format and its edge cases. | Unit |
| `store/...` | The stores, the S3 adapter, the fake, and the run against a real S3-compatible service. | Unit and conformance |
